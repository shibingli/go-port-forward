package forward

import (
	"context"
	"crypto/tls"
	"math/rand/v2"
	"net"
	"net/http"
	"net/netip"
	"sort"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/shibingli/ydx/errs"
	"github.com/shibingli/ydx/log"
	"github.com/shibingli/ydx/regexpx"

	"github.com/shibingli/go-port-forward/internal/models"
)

// ErrNoHealthyBackend indicates that every backend in a group is disabled or down.
// ErrNoHealthyBackend 表示群组中所有后端都已禁用或下线。
var ErrNoHealthyBackend = errs.New("no healthy backend is available | 没有可用的健康后端")

// backendEntry is the live state of one group member.
// backendEntry 是一个群组成员的实时状态。
type backendEntry struct {
	// model is the persisted backend configuration. | model 是持久化后端配置。
	model models.Backend
	// healthy reports whether the active health check considers it usable. | healthy 表示主动健康检查是否认为它可用。
	healthy atomic.Bool
	// failures counts consecutive failed probes. | failures 统计连续探测失败次数。
	failures atomic.Int32
	// rises counts consecutive successful probes. | rises 统计连续探测成功次数。
	rises atomic.Int32
	// inflight counts active TCP connections, UDP sessions, or HTTP requests. | inflight 统计活动 TCP 连接、UDP 会话或 HTTP 请求。
	inflight atomic.Int64
	// nextCheck is the next probe time in Unix nanoseconds. | nextCheck 是下次探测时间（Unix 纳秒）。
	nextCheck atomic.Int64
	// lastCheck is the last probe time in Unix nanoseconds. | lastCheck 是最近探测时间（Unix 纳秒）。
	lastCheck atomic.Int64
	// probing prevents overlapping probes for one backend. | probing 防止单个后端叠加探测。
	probing atomic.Bool
	// udpAddr caches the resolved UDP target. | udpAddr 缓存解析后的 UDP 目标。
	udpAddr atomic.Pointer[net.UDPAddr]
	// currentWeight is the smooth weighted round-robin state; guarded by balanceMu.
	// currentWeight 是平滑加权轮询状态；由 balanceMu 保护。
	currentWeight int64
	// lastError stores the last probe error. | lastError 保存最近探测错误。
	lastError atomic.Pointer[string]
}

// setError records a probe error for diagnostics.
// setError 记录探测错误以供诊断。
func (e *backendEntry) setError(err error) {
	if e == nil {
		return
	}
	if err == nil {
		e.lastError.Store(nil)
		return
	}
	message := err.Error()
	e.lastError.Store(&message)
}

// compiledHTTPRoute is one validated HTTP route.
// compiledHTTPRoute 是一条已校验的 HTTP 路由。
type compiledHTTPRoute struct {
	// model is the persisted route. | model 是持久化路由。
	model models.HTTPRoute
	// matcher matches the selected request attribute. | matcher 匹配所选请求属性。
	matcher *regexpx.Regexp
	// backends is the eligible backend subset. | backends 是可选后端子集。
	backends []*backendEntry
}

// backendGroup owns backend selection and health state for one rule.
// backendGroup 拥有单条规则的后端选择与健康状态。
type backendGroup struct {
	// ruleID is the owning rule. | ruleID 是所属规则。
	ruleID string
	// ruleName is the owning rule name. | ruleName 是所属规则名称。
	ruleName string
	// entries lists all configured members. | entries 列出所有配置成员。
	entries []*backendEntry
	// byID maps IDs to entries. | byID 把 ID 映射到条目。
	byID map[string]*backendEntry
	// algorithm is the selection strategy. | algorithm 是选择策略。
	algorithm models.LBAlgorithm
	// health is the active probe policy. | health 是主动探测策略。
	health models.HealthCheck
	// routes lists compiled HTTP routes in priority order. | routes 按优先级列出已编译 HTTP 路由。
	routes []compiledHTTPRoute
	// roundRobin counts selections. | roundRobin 统计选择次数。
	roundRobin atomic.Uint64
	// balanceMu guards smooth weighted state. | balanceMu 保护平滑加权状态。
	balanceMu sync.Mutex
	// leastCounter rotates least-conn ties lock-free. | leastCounter 无锁轮转最少连接平局。
	leastCounter atomic.Uint64
	// transport performs HTTP health probes. | transport 执行 HTTP 健康探测。
	transport *http.Transport
	// healthClient reuses the probe transport without redirects. | healthClient 复用探测传输且不跟随重定向。
	healthClient *http.Client
}

// newBackendGroup builds runtime state for a group rule.
// newBackendGroup 为群组规则构建运行期状态。
func newBackendGroup(rule *models.ForwardRule) *backendGroup {
	if rule == nil || len(rule.Backends) == 0 {
		return nil
	}
	group := &backendGroup{
		ruleID:    rule.ID,
		ruleName:  rule.Name,
		algorithm: models.NormalizeLBAlgorithm(rule.LoadBalance),
		byID:      make(map[string]*backendEntry, len(rule.Backends)),
	}
	if group.algorithm == "" {
		group.algorithm = models.LBRoundRobin
	}
	if rule.HealthCheck != nil && rule.HealthCheck.Enabled {
		group.health = *rule.HealthCheck
	}
	if group.health.Type == models.HealthCheckHTTP || group.health.Type == models.HealthCheckHTTPS {
		group.transport = newHealthTransport()
		group.healthClient = &http.Client{
			Transport: group.transport,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		}
	}
	for index := range rule.Backends {
		entry := &backendEntry{model: rule.Backends[index]}
		entry.healthy.Store(true)
		group.entries = append(group.entries, entry)
		group.byID[entry.model.ID] = entry
	}
	for _, route := range rule.HTTPRoutes {
		matcher, err := regexpx.Compile(route.MatchPattern)
		if err != nil {
			continue
		}
		compiled := compiledHTTPRoute{model: route, matcher: matcher}
		for _, backendID := range route.BackendIDs {
			if entry := group.byID[backendID]; entry != nil {
				compiled.backends = append(compiled.backends, entry)
			}
		}
		group.routes = append(group.routes, compiled)
	}
	sort.SliceStable(group.routes, func(i, j int) bool {
		return group.routes[i].model.Priority < group.routes[j].model.Priority
	})
	return group
}

// newHealthTransport builds a bounded HTTP transport for active probes.
// newHealthTransport 构建用于主动探测的有界 HTTP 传输。
func newHealthTransport() *http.Transport {
	return &http.Transport{
		Proxy:               nil,
		DialContext:         (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		TLSHandshakeTimeout: 5 * time.Second,
		MaxIdleConns:        32,
		MaxIdleConnsPerHost: 4,
		IdleConnTimeout:     60 * time.Second,
		ForceAttemptHTTP2:   true,
		TLSClientConfig:     &tls.Config{MinVersion: tls.VersionTLS12},
	}
}

// close releases health transports.
// close 释放健康探测传输。
func (g *backendGroup) close() {
	if g != nil && g.transport != nil {
		g.transport.CloseIdleConnections()
	}
}

// matchRoute returns the first route matching the request.
// matchRoute 返回首个匹配请求的路由。
func (g *backendGroup) matchRoute(request *http.Request) *compiledHTTPRoute {
	if g == nil || request == nil || len(g.routes) == 0 {
		return nil
	}
	for index := range g.routes {
		route := &g.routes[index]
		var value string
		switch route.model.MatchType {
		case models.HTTPRouteHeader:
			value = request.Header.Get(route.model.MatchName)
		case models.HTTPRouteQuery:
			value = request.URL.Query().Get(route.model.MatchName)
		case models.HTTPRouteUserAgent:
			value = request.UserAgent()
		case models.HTTPRoutePath:
			value = request.URL.Path
		case models.HTTPRoutePathQuery:
			value = request.URL.RequestURI()
		default:
			continue
		}
		if route.matcher != nil && route.matcher.MatchString(value) {
			return route
		}
	}
	return nil
}

// candidates returns the usable backend subset for a request.
// candidates 返回请求可用的后端子集。
func (g *backendGroup) candidates(request *http.Request) ([]*backendEntry, string) {
	if g == nil {
		return nil, ""
	}
	pool := g.entries
	routeName := ""
	if route := g.matchRoute(request); route != nil {
		pool = route.backends
		routeName = route.model.Name
	}
	allUsable := true
	for _, entry := range pool {
		if !entry.model.Enabled || !entry.healthy.Load() {
			allUsable = false
			break
		}
	}
	if allUsable {
		// Hot path: avoid a per-request allocation when every member is healthy.
		// 热路径：所有成员健康时避免每请求分配。
		return pool, routeName
	}
	usable := make([]*backendEntry, 0, len(pool))
	for _, entry := range pool {
		if entry.model.Enabled && entry.healthy.Load() {
			usable = append(usable, entry)
		}
	}
	return usable, routeName
}

// selectBackend chooses one healthy backend and increments its in-flight count.
// selectBackend 选择一个健康后端并增加其活动计数。
func (g *backendGroup) selectBackend(clientIP netip.Addr, request *http.Request) (*backendEntry, error) {
	if g == nil {
		return nil, ErrNoHealthyBackend
	}
	candidates, routeName := g.candidates(request)
	if len(candidates) == 0 {
		if routeName != "" {
			return nil, errs.Detail(ErrNoHealthyBackend, "route %s | 路由 %s", routeName, routeName)
		}
		return nil, ErrNoHealthyBackend
	}
	var selected *backendEntry
	switch g.algorithm {
	case models.LBWeightedRoundRobin:
		selected = g.selectWeighted(candidates)
	case models.LBLeastConn:
		selected = g.selectLeast(candidates)
	case models.LBRandom:
		selected = candidates[rand.IntN(len(candidates))]
	case models.LBIPHash:
		selected = candidates[hashKey(clientIP, "")%uint64(len(candidates))]
	case models.LBURIHash:
		key := ""
		if request != nil {
			key = request.URL.RequestURI()
		}
		selected = candidates[hashKey(clientIP, key)%uint64(len(candidates))]
	default:
		selected = candidates[int((g.roundRobin.Add(1)-1)%uint64(len(candidates)))]
	}
	if selected == nil {
		selected = candidates[0]
	}
	selected.inflight.Add(1)
	return selected, nil
}

// release decrements a backend in-flight count.
// release 减少后端活动计数。
func (g *backendGroup) release(entry *backendEntry) {
	if entry == nil {
		return
	}
	entry.inflight.Add(-1)
}

// prepareUDP resolves group UDP targets once so the read loop never blocks on DNS.
// prepareUDP 只解析一次群组 UDP 目标，避免读循环阻塞在 DNS 上。
func (g *backendGroup) prepareUDP(logger *log.Logger) {
	if g == nil {
		return
	}
	for _, entry := range g.entries {
		if !entry.model.Enabled {
			continue
		}
		target := net.JoinHostPort(entry.model.Address, strconv.Itoa(entry.model.Port))
		resolved, err := net.ResolveUDPAddr("udp", target)
		if err != nil {
			entry.healthy.Store(false)
			entry.setError(err)
			if logger != nil {
				logger.Warn("UDP backend resolve failed | UDP 后端解析失败",
					log.Str("backend_id", entry.model.ID),
					log.Str("target", target),
					log.Err(err),
				)
			}
			continue
		}
		entry.udpAddr.Store(resolved)
	}
}

// selectWeighted performs smooth weighted round-robin over the current
// candidate subset. Filtered or unhealthy members do not consume weight slots.
// selectWeighted 在当前候选子集上执行平滑加权轮询；被过滤或下线的成员不消耗权重槽位。
func (g *backendGroup) selectWeighted(candidates []*backendEntry) *backendEntry {
	if len(candidates) == 0 {
		return nil
	}
	g.balanceMu.Lock()
	defer g.balanceMu.Unlock()
	var selected *backendEntry
	total := int64(0)
	for _, entry := range candidates {
		weight := int64(entry.model.Weight)
		if weight <= 0 {
			weight = 1
		}
		entry.currentWeight += weight
		total += weight
		if selected == nil || entry.currentWeight > selected.currentWeight {
			selected = entry
		}
	}
	if selected != nil {
		selected.currentWeight -= total
	}
	return selected
}

// selectLeast chooses the candidate with the fewest in-flight operations and
// rotates ties so serial traffic does not pin the first backend.
// selectLeast 选择活动操作最少的候选，并轮转平局，避免串行流量固定命中第一个后端。
func (g *backendGroup) selectLeast(candidates []*backendEntry) *backendEntry {
	if len(candidates) == 0 {
		return nil
	}
	least := candidates[0].inflight.Load()
	ties := make([]*backendEntry, 0, len(candidates))
	for _, entry := range candidates {
		current := entry.inflight.Load()
		switch {
		case current < least:
			least = current
			ties = ties[:0]
			ties = append(ties, entry)
		case current == least:
			ties = append(ties, entry)
		}
	}
	if len(ties) == 0 {
		return candidates[0]
	}
	selected := ties[g.leastCounter.Add(1)%uint64(len(ties))]
	return selected
}

// hashKey derives a stable FNV-1a hash from a client IP and optional URI.
// hashKey 从客户端 IP 与可选 URI 推导稳定的 FNV-1a 哈希。
func hashKey(clientIP netip.Addr, uri string) uint64 {
	const offset = uint64(14695981039346656037)
	const prime = uint64(1099511628211)
	hash := offset
	if clientIP.IsValid() {
		for _, b := range []byte(clientIP.Unmap().String()) {
			hash ^= uint64(b)
			hash *= prime
		}
	}
	hash ^= 0
	hash *= prime
	for i := 0; i < len(uri); i++ {
		hash ^= uint64(uri[i])
		hash *= prime
	}
	return hash
}

// healthTask is one queued backend probe.
// healthTask 是一个排队中的后端探测任务。
type healthTask struct {
	// group owns the backend state. | group 拥有后端状态。
	group *backendGroup
	// entry is the probed backend. | entry 是被探测后端。
	entry *backendEntry
}

// handleHealthTask executes one probe and updates health counters.
// handleHealthTask 执行一次探测并更新健康计数。
func handleHealthTask(ctx context.Context, task healthTask) (struct{}, error) {
	if task.group == nil || task.entry == nil {
		return struct{}{}, nil
	}
	defer task.entry.probing.Store(false)
	task.entry.lastCheck.Store(time.Now().UnixNano())
	err := task.group.probe(ctx, task.entry)
	task.entry.setError(err)
	check := task.group.health
	interval := time.Duration(check.IntervalSeconds) * time.Second
	if interval <= 0 {
		interval = 10 * time.Second
	}
	now := time.Now()
	if err != nil {
		failures := task.entry.failures.Add(1)
		task.entry.rises.Store(0)
		backoff := interval
		if int(failures) >= check.FailThreshold {
			task.entry.healthy.Store(false)
			// Back off only after the backend is marked down; before that,
			// keep the normal interval so FailThreshold is reached predictably.
			// 仅在后端下线后指数退避；达到阈值前保持正常间隔，确保下线时间可预期。
			shift := failures - int32(check.FailThreshold)
			if shift > 4 {
				shift = 4
			}
			backoff <<= shift
		}
		task.entry.nextCheck.Store(now.Add(backoff).UnixNano())
		return struct{}{}, nil
	}
	rises := task.entry.rises.Add(1)
	task.entry.failures.Store(0)
	if int(rises) >= check.RiseThreshold {
		task.entry.healthy.Store(true)
	}
	task.entry.nextCheck.Store(now.Add(interval).UnixNano())
	return struct{}{}, nil
}

// probe performs one TCP or HTTP health check.
// probe 执行一次 TCP 或 HTTP 健康检查。
func (g *backendGroup) probe(ctx context.Context, entry *backendEntry) error {
	check := g.health
	timeout := time.Duration(check.TimeoutSeconds) * time.Second
	if timeout <= 0 {
		timeout = 3 * time.Second
	}
	probeCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	target := net.JoinHostPort(entry.model.Address, strconv.Itoa(entry.model.Port))
	if check.Type == models.HealthCheckHTTP || check.Type == models.HealthCheckHTTPS {
		return g.probeHTTP(probeCtx, target, entry.model)
	}
	dialer := &net.Dialer{Timeout: timeout}
	conn, err := dialer.DialContext(probeCtx, "tcp", target)
	if err != nil {
		return errs.WrapDetail(err, ErrDial, "health probe %s | 健康探测 %s", target, target)
	}
	_ = conn.Close()
	return nil
}

// probeHTTP performs one HTTP status health check.
// probeHTTP 执行一次 HTTP 状态健康检查。
func (g *backendGroup) probeHTTP(ctx context.Context, target string, backend models.Backend) error {
	if g == nil || g.healthClient == nil {
		return errs.Detail(ErrDial, "HTTP health client is not initialized | HTTP 健康客户端未初始化")
	}
	scheme := "http"
	if g.health.Type == models.HealthCheckHTTPS {
		scheme = "https"
	}
	path := g.health.Path
	if path == "" {
		path = "/"
	}
	url := scheme + "://" + target + path
	method := g.health.Method
	if method == "" {
		method = http.MethodHead
	}
	request, err := http.NewRequestWithContext(ctx, method, url, nil)
	if err != nil {
		return errs.WrapDetail(err, ErrDial, "health request %s | 健康请求 %s", url, url)
	}
	if g.health.Host != "" {
		request.Host = g.health.Host
	}
	response, err := g.healthClient.Do(request)
	if err != nil {
		return errs.WrapDetail(err, ErrDial, "health request %s | 健康请求 %s", url, url)
	}
	defer func() { _ = response.Body.Close() }()
	for _, status := range g.health.ExpectedStatus {
		if response.StatusCode == status {
			return nil
		}
	}
	return errs.Detail(ErrDial, "health status %d from %s | 健康状态码 %d，来自 %s",
		response.StatusCode, target, response.StatusCode, target)
}

// startHealth starts the per-group probe scheduler.
// startHealth 启动按群组的探测调度器。
func (g *backendGroup) startHealth(ctx context.Context, submit func(healthTask) error, logger *log.Logger) {
	if g == nil || !g.health.Enabled || g.health.Type == "" || submit == nil {
		return
	}
	go func() {
		ticker := time.NewTicker(500 * time.Millisecond)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				nanos := now.UnixNano()
				for _, entry := range g.entries {
					if !entry.model.Enabled {
						continue
					}
					if entry.nextCheck.Load() > nanos {
						continue
					}
					if !entry.probing.CompareAndSwap(false, true) {
						continue
					}
					interval := time.Duration(g.health.IntervalSeconds) * time.Second
					if interval <= 0 {
						interval = 10 * time.Second
					}
					entry.nextCheck.Store(now.Add(interval).UnixNano())
					if err := submit(healthTask{group: g, entry: entry}); err != nil {
						// A rejected probe must not consume the backend's in-flight
						// slot or wait a full interval.
						// 被拒绝的探测不得占用后端在途标记，也不应等待完整间隔。
						entry.probing.Store(false)
						entry.nextCheck.Store(now.Add(time.Second).UnixNano())
						if logger != nil {
							logger.Warn("backend health task rejected | 后端健康任务被拒绝",
								log.Str("backend_id", entry.model.ID),
								log.Err(err),
							)
						}
					}
				}
			}
		}
	}()
}

// backendHealthSnapshot is a diagnostic view of one backend.
// backendHealthSnapshot 是单个后端的诊断视图。
type backendHealthSnapshot struct {
	ID        string
	Name      string
	Address   string
	Port      int
	Weight    int
	Enabled   bool
	Healthy   bool
	Inflight  int64
	Failures  int32
	Rises     int32
	LastError string
	LastCheck time.Time
}

// diagnostics converts the group snapshot into the API model.
// diagnostics 把群组快照转换为 API 模型。
func (g *backendGroup) diagnostics() []models.BackendDiagnostics {
	snapshot := g.snapshot()
	result := make([]models.BackendDiagnostics, 0, len(snapshot))
	for _, item := range snapshot {
		result = append(result, models.BackendDiagnostics{
			RuleID:    g.ruleID,
			RuleName:  g.ruleName,
			BackendID: item.ID,
			Name:      item.Name,
			Address:   item.Address,
			Port:      item.Port,
			Weight:    item.Weight,
			Enabled:   item.Enabled,
			Healthy:   item.Healthy,
			Inflight:  item.Inflight,
			Failures:  item.Failures,
			Rises:     item.Rises,
			LastError: item.LastError,
			LastCheck: item.LastCheck,
		})
	}
	return result
}

// snapshot returns a race-free diagnostic view.
// snapshot 返回无竞态的诊断视图。
func (g *backendGroup) snapshot() []backendHealthSnapshot {
	if g == nil {
		return nil
	}
	result := make([]backendHealthSnapshot, 0, len(g.entries))
	for _, entry := range g.entries {
		item := backendHealthSnapshot{
			ID:       entry.model.ID,
			Name:     entry.model.Name,
			Address:  entry.model.Address,
			Port:     entry.model.Port,
			Weight:   entry.model.Weight,
			Enabled:  entry.model.Enabled,
			Healthy:  entry.healthy.Load(),
			Inflight: entry.inflight.Load(),
			Failures: entry.failures.Load(),
			Rises:    entry.rises.Load(),
		}
		if value := entry.lastError.Load(); value != nil {
			item.LastError = *value
		}
		if nanos := entry.lastCheck.Load(); nanos > 0 {
			item.LastCheck = time.Unix(0, nanos)
		}
		result = append(result, item)
	}
	return result
}
