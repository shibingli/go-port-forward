package forward

import (
	"context"
	"net/netip"
	"runtime"
	"sort"
	"sync"
	"time"

	"github.com/shibingli/ydx/errs"
	"github.com/shibingli/ydx/log"
	"github.com/shibingli/ydx/pool"

	"github.com/shibingli/go-port-forward/internal/access"
	"github.com/shibingli/go-port-forward/internal/config"
	"github.com/shibingli/go-port-forward/internal/models"
	"github.com/shibingli/go-port-forward/internal/storage"
)

// forwarderSet is the pair of live forwarders for one rule.
// forwarderSet 是一条规则的活动转发器对。
type forwarderSet struct {
	// tcp is the TCP forwarder, nil when the rule is UDP-only. | tcp 是 TCP 转发器，UDP-only 规则为 nil。
	tcp *TCPForwarder
	// udp is the UDP forwarder, nil when the rule is TCP-only. | udp 是 UDP 转发器，TCP-only 规则为 nil。
	udp *UDPForwarder
	// http is the HTTP/HTTPS forwarder, nil for L4 rules. | http 是 HTTP/HTTPS 转发器，L4 规则为 nil。
	http *HTTPForwarder
	// group is the shared backend group, nil for single-target rules. | group 是共享后端群组，单目标规则为 nil。
	group *backendGroup
	// healthCancel stops the health scheduler. | healthCancel 停止健康调度器。
	healthCancel context.CancelFunc
}

// stop stops both forwarders.
// stop 停止两个转发器。
func (s *forwarderSet) stop() {
	if s == nil {
		return
	}
	if s.healthCancel != nil {
		s.healthCancel()
	}
	if s.group != nil {
		s.group.close()
	}
	if s.tcp != nil {
		s.tcp.Stop()
	}
	if s.udp != nil {
		s.udp.Stop()
	}
	if s.http != nil {
		s.http.Stop()
	}
}

// stats merges the counters of both forwarders.
// stats 合并两个转发器的计数器。
func (s *forwarderSet) stats() (bytesIn, bytesOut, active, total, rejected, dropped int64) {
	if s == nil {
		return 0, 0, 0, 0, 0, 0
	}
	if s.tcp != nil {
		bi, bo, a, t, r, d := s.tcp.statsSnapshot()
		bytesIn += bi
		bytesOut += bo
		active += a
		total += t
		rejected += r
		dropped += d
	}
	if s.udp != nil {
		bi, bo, a, t, r, d := s.udp.statsSnapshot()
		bytesIn += bi
		bytesOut += bo
		active += a
		total += t
		rejected += r
		dropped += d
	}
	if s.http != nil {
		bi, bo, a, t, r, d := s.http.statsSnapshot()
		bytesIn += bi
		bytesOut += bo
		active += a
		total += t
		rejected += r
		dropped += d
	}
	return bytesIn, bytesOut, active, total, rejected, dropped
}

// Manager owns the lifecycle of all forwarding rules and their live forwarders.
// It persists configuration, not runtime statistics.
// Manager 拥有全部转发规则及其活动转发器的生命周期。
// 它持久化配置，而不是运行期统计。
type Manager struct {
	// store persists rules. | store 持久化规则。
	store storage.Store
	// cfg is the forwarding tuning policy. | cfg 是转发调优策略。
	cfg config.ForwardConfig
	// logger records lifecycle and forwarding events. | logger 记录生命周期与转发事件。
	logger *log.Logger
	// udpPool is the shared bounded UDP packet worker pool. | udpPool 是共享的有界 UDP 包 worker 池。
	udpPool *pool.ParamPool[udpPacketTask, struct{}]
	// healthPool is the shared bounded backend health-check pool. | healthPool 是共享的有界后端健康检查池。
	healthPool *pool.ParamPool[healthTask, struct{}]
	// access evaluates global external access rules. | access 求值全局外部访问规则。
	access *access.Controller
	// connLimiter caps concurrent TCP connections across all rules. | connLimiter 限制所有规则的并发 TCP 连接总数。
	connLimiter *concurrencyLimiter
	// httpLimiter caps concurrent HTTP requests independently of TCP, so slow
	// SSE streams or downloads cannot starve plain TCP forwarding.
	// httpLimiter 独立限制并发 HTTP 请求，避免慢 SSE 或下载耗尽普通 TCP 转发的配额。
	httpLimiter *concurrencyLimiter
	// udpLimiter caps concurrent UDP sessions across all rules. | udpLimiter 限制所有规则的并发 UDP 会话总数。
	udpLimiter *concurrencyLimiter
	// opsMu serializes rule mutations. | opsMu 串行化规则变更。
	opsMu sync.Mutex
	// mu guards rules, active, status maps, and closed. | mu 保护 rules、active、状态映射与 closed。
	mu sync.RWMutex
	// rules is the in-memory rule cache. | rules 是内存规则缓存。
	rules map[string]*models.ForwardRule
	// active maps rule IDs to live forwarders. | active 把规则 ID 映射到活动转发器。
	active map[string]*forwarderSet
	// errors holds current start/bind errors. | errors 保存当前启动或绑定错误。
	errors map[string]string
	// lastErrors holds the most recent error per rule. | lastErrors 保存每规则最近错误。
	lastErrors map[string]string
	// errorTimes holds the most recent error time per rule. | errorTimes 保存每规则最近错误时间。
	errorTimes map[string]time.Time
	// errorCounts holds cumulative error counts per rule. | errorCounts 保存每规则累计错误次数。
	errorCounts map[string]int64
	// statuses holds the last recorded status per rule. | statuses 保存每规则最近记录的状态。
	statuses map[string]models.RuleStatus
	// statusChangedAt holds the last status transition time per rule. | statusChangedAt 保存每规则最近状态变化时间。
	statusChangedAt map[string]time.Time
	// closed marks the manager as shutting down. | closed 标记管理器正在关闭。
	closed bool
}

// NewManager loads persisted rules and starts enabled ones.
// NewManager 加载持久化规则并启动已启用规则。
func NewManager(ctx context.Context, store storage.Store, cfg config.ForwardConfig, accessController *access.Controller, logger *log.Logger) (*Manager, error) {
	if store == nil {
		return nil, errs.Detail(ErrStart, "storage is required | 存储不能为空")
	}
	workers := cfg.UDPWorkers
	if workers <= 0 {
		workers = runtime.GOMAXPROCS(0) * 4
		if workers < 8 {
			workers = 8
		}
		if workers > 256 {
			workers = 256
		}
	}
	udpPool := pool.NewParamPool(handleUDPPacket,
		pool.WithWorkers(workers),
		pool.WithQueueSize(cfg.UDPQueue),
		pool.WithNonblocking(),
		pool.WithPanicHandler(func(info pool.PanicInfo) {
			if logger != nil {
				logger.Error("UDP worker panicked | UDP worker 发生 panic",
					log.Str("value", safePanicValue(info.Value)),
				)
			}
		}),
		pool.WithErrorHandler(func(err error) {
			if logger != nil {
				logger.Warn("UDP worker error | UDP worker 错误", log.Err(err))
			}
		}),
	)
	totalConns := cfg.MaxConnsTotal
	if totalConns <= 0 {
		totalConns = 8192
	}
	totalUDPSessions := cfg.MaxUDPSessionsTotal
	if totalUDPSessions <= 0 {
		totalUDPSessions = 8192
	}
	healthWorkers := runtime.GOMAXPROCS(0) * 2
	if healthWorkers < 4 {
		healthWorkers = 4
	}
	if healthWorkers > 32 {
		healthWorkers = 32
	}
	healthPool := pool.NewParamPool(handleHealthTask,
		pool.WithWorkers(healthWorkers),
		pool.WithQueueSize(1024),
		pool.WithNonblocking(),
	)
	m := &Manager{
		store:           store,
		cfg:             cfg,
		logger:          logger,
		udpPool:         udpPool,
		healthPool:      healthPool,
		access:          accessController,
		connLimiter:     newConcurrencyLimiter(totalConns),
		httpLimiter:     newConcurrencyLimiter(totalConns),
		udpLimiter:      newConcurrencyLimiter(totalUDPSessions),
		rules:           make(map[string]*models.ForwardRule),
		active:          make(map[string]*forwarderSet),
		errors:          make(map[string]string),
		lastErrors:      make(map[string]string),
		errorTimes:      make(map[string]time.Time),
		errorCounts:     make(map[string]int64),
		statuses:        make(map[string]models.RuleStatus),
		statusChangedAt: make(map[string]time.Time),
	}
	if ctx == nil {
		ctx = context.Background()
	}
	rules, err := store.ListRules(ctx)
	if err != nil {
		udpPool.Close()
		healthPool.Close()
		return nil, err
	}
	for _, rule := range rules {
		if rule == nil {
			continue
		}
		if err := models.ValidateForwardRule(rule); err != nil {
			m.rules[rule.ID] = cloneRule(rule)
			m.setRuleError(rule.ID, err.Error())
			if logger != nil {
				logger.Warn("persisted rule is invalid | 持久化规则无效",
					log.Str("rule_id", rule.ID),
					log.Err(err),
				)
			}
			continue
		}
		m.rules[rule.ID] = cloneRule(rule)
		if !rule.Enabled {
			m.recordRuleStatus(rule.ID, models.StatusInactive, statusAnchorTime(rule))
			continue
		}
		if err := m.startForwarders(rule); err != nil {
			m.setRuleError(rule.ID, err.Error())
			if logger != nil {
				logger.Warn("failed to start rule at boot | 启动时启动规则失败",
					log.Str("rule_id", rule.ID),
					log.Str("name", rule.Name),
					log.Err(err),
				)
			}
			continue
		}
		m.recordRuleStatus(rule.ID, models.StatusActive, time.Now())
	}
	return m, nil
}

// ListRules returns all rules with live runtime fields.
// ListRules 返回带实时运行字段的全部规则。
func (m *Manager) ListRules(ctx context.Context) ([]*models.ForwardRule, error) {
	if err := m.ready(ctx); err != nil {
		return nil, err
	}
	rules, _, err := m.snapshot()
	return rules, err
}

// GetRule returns one rule with live runtime fields.
// GetRule 返回一条带实时运行字段的规则。
func (m *Manager) GetRule(ctx context.Context, id string) (*models.ForwardRule, error) {
	if err := m.ready(ctx); err != nil {
		return nil, err
	}
	m.mu.RLock()
	rule, ok := m.rules[id]
	if !ok {
		m.mu.RUnlock()
		return nil, errs.Detail(models.ErrRuleNotFound, "%s | %s", id, id)
	}
	clone := cloneRule(rule)
	m.applyRuntimeStateLocked(clone)
	m.mu.RUnlock()
	return clone, nil
}

// AddRule validates, persists, and optionally starts a new rule.
// AddRule 校验、持久化并按需启动新规则。
func (m *Manager) AddRule(ctx context.Context, req *models.CreateRuleRequest) (*models.ForwardRule, error) {
	if req == nil {
		return nil, errs.Detail(models.ErrValidation, "request is required | 请求不能为空")
	}
	m.opsMu.Lock()
	defer m.opsMu.Unlock()
	if err := m.ready(ctx); err != nil {
		return nil, err
	}
	normalized := *req
	if err := models.ValidateCreateRuleRequest(&normalized); err != nil {
		return nil, errs.Wrap(err, ErrInvalidRule)
	}
	if normalized.ListenPort == 0 {
		var lastErr error
		for attempt := 0; attempt < 16; attempt++ {
			port, allocErr := allocateListenPort(normalized.ListenAddr, normalized.Protocol)
			if allocErr != nil {
				return nil, allocErr
			}
			normalized.ListenPort = port
			if lastErr = m.checkPortConflict(normalized.ListenAddr, normalized.ListenPort, normalized.Protocol, ""); lastErr == nil {
				break
			}
			normalized.ListenPort = 0
		}
		if normalized.ListenPort == 0 {
			return nil, lastErr
		}
	} else if err := m.checkPortConflict(normalized.ListenAddr, normalized.ListenPort, normalized.Protocol, ""); err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	rule := &models.ForwardRule{
		ID:                    models.NewID(),
		Name:                  normalized.Name,
		ListenAddr:            normalized.ListenAddr,
		ListenPort:            normalized.ListenPort,
		Protocol:              normalized.Protocol,
		TargetAddr:            normalized.TargetAddr,
		TargetPort:            normalized.TargetPort,
		Comment:               normalized.Comment,
		Enabled:               normalized.EnabledValue(),
		AddFirewall:           normalized.FirewallValue(),
		TargetScheme:          normalized.TargetScheme,
		TLSCertFile:           normalized.TLSCertFile,
		TLSKeyFile:            normalized.TLSKeyFile,
		ACMEEnabled:           normalized.ACMEEnabled,
		ACMEDomains:           append([]string(nil), normalized.ACMEDomains...),
		ACMEEmail:             normalized.ACMEEmail,
		ACMEDirectory:         normalized.ACMEDirectory,
		ACMECertCacheDir:      normalized.ACMECertCacheDir,
		UpstreamRootCAFile:    normalized.UpstreamRootCAFile,
		UpstreamServerName:    normalized.UpstreamServerName,
		PreserveHost:          normalized.PreserveHost,
		WebSocketEnabled:      cloneBoolPtr(normalized.WebSocketEnabled),
		SSEEnabled:            cloneBoolPtr(normalized.SSEEnabled),
		HeaderForwarding:      cloneBoolPtr(normalized.HeaderForwarding),
		WAFEnabled:            normalized.WAFEnabled,
		WAFMode:               normalized.WAFMode,
		WAFRuleFiles:          normalized.WAFRuleFiles,
		WAFDirectives:         normalized.WAFDirectives,
		WAFExcludePaths:       normalized.WAFExcludePaths,
		WAFRequestBodyLimit:   normalized.WAFRequestBodyLimit,
		WAFResponseBodyAccess: normalized.WAFResponseBodyAccess,
		Backends:              cloneBackends(normalized.Backends),
		LoadBalance:           normalized.LoadBalance,
		HealthCheck:           cloneHealthCheck(normalized.HealthCheck),
		HTTPRoutes:            cloneHTTPRoutes(normalized.HTTPRoutes),
		CreatedAt:             now,
		UpdatedAt:             now,
	}
	// Revalidate the persisted rule after port allocation; group rules also
	// reject backends that point at their own listener.
	// 端口分配后重新校验持久化规则；群组同时拒绝指向自身监听端点的后端。
	if err := models.ValidateForwardRule(rule); err != nil {
		return nil, errs.Wrap(err, ErrInvalidRule)
	}
	if err := m.store.SaveRule(ctx, rule); err != nil {
		return nil, err
	}
	m.mu.Lock()
	m.rules[rule.ID] = cloneRule(rule)
	m.mu.Unlock()

	if rule.Enabled {
		if err := m.startForwarders(rule); err != nil {
			m.setRuleError(rule.ID, err.Error())
		} else {
			m.clearRuleError(rule.ID)
			m.recordRuleStatus(rule.ID, models.StatusActive, now)
		}
	} else {
		m.recordRuleStatus(rule.ID, models.StatusInactive, now)
	}
	return m.decorateRule(rule.ID)
}

// UpdateRule applies a partial update and restarts forwarders when needed.
// UpdateRule 应用局部更新，并在需要时重启转发器。
func (m *Manager) UpdateRule(ctx context.Context, id string, req *models.UpdateRuleRequest) (*models.ForwardRule, error) {
	if req == nil {
		return nil, errs.Detail(models.ErrValidation, "request is required | 请求不能为空")
	}
	m.opsMu.Lock()
	defer m.opsMu.Unlock()
	if err := m.ready(ctx); err != nil {
		return nil, err
	}
	current, err := m.ruleFromCache(id)
	if err != nil {
		return nil, err
	}
	next := cloneRule(current)
	applyUpdate(next, req)
	next.UpdatedAt = time.Now().UTC()
	if err := models.ValidateForwardRule(next); err != nil {
		return nil, errs.Wrap(err, ErrInvalidRule)
	}
	if err := m.checkPortConflict(next.ListenAddr, next.ListenPort, next.Protocol, id); err != nil {
		return nil, err
	}
	if err := m.store.SaveRule(ctx, next); err != nil {
		return nil, err
	}
	m.mu.Lock()
	m.rules[id] = cloneRule(next)
	m.mu.Unlock()

	if !requiresForwarderRestart(current, next) {
		return m.decorateRule(id)
	}
	m.stopForwarders(id)
	startedAt := time.Now().UTC()
	if next.Enabled {
		if err := m.startForwarders(next); err != nil {
			m.setRuleError(id, err.Error())
		} else {
			m.clearRuleError(id)
			m.recordRuleStatus(id, models.StatusActive, startedAt)
		}
	} else {
		m.clearRuleError(id)
		m.recordRuleStatus(id, models.StatusInactive, startedAt)
	}
	return m.decorateRule(id)
}

// DeleteRule stops and permanently removes a rule.
// DeleteRule 停止并永久删除规则。
func (m *Manager) DeleteRule(ctx context.Context, id string) error {
	m.opsMu.Lock()
	defer m.opsMu.Unlock()
	if err := m.ready(ctx); err != nil {
		return err
	}
	if _, err := m.ruleFromCache(id); err != nil {
		return err
	}
	if err := m.store.DeleteRule(ctx, id); err != nil {
		return err
	}
	m.stopForwarders(id)
	m.mu.Lock()
	delete(m.rules, id)
	delete(m.errors, id)
	delete(m.lastErrors, id)
	delete(m.errorTimes, id)
	delete(m.errorCounts, id)
	delete(m.statuses, id)
	delete(m.statusChangedAt, id)
	m.mu.Unlock()
	return nil
}

// ToggleRule enables or disables a rule.
// ToggleRule 启用或禁用规则。
func (m *Manager) ToggleRule(ctx context.Context, id string, enabled bool) (*models.ForwardRule, error) {
	return m.UpdateRule(ctx, id, &models.UpdateRuleRequest{Enabled: &enabled})
}

// ReplaceCertificate installs a temporary certificate on a live HTTPS rule.
// ReplaceCertificate 在活动 HTTPS 规则上安装临时证书。
func (m *Manager) ReplaceCertificate(ctx context.Context, id, certPEM, keyPEM string) (*models.ForwardRule, error) {
	// Serialize with update/delete/shutdown so a certificate cannot land on a
	// forwarder that is being replaced or closed.
	// 与更新/删除/关闭串行化，避免证书落到正被替换或关闭的转发器上。
	m.opsMu.Lock()
	defer m.opsMu.Unlock()
	if err := m.ready(ctx); err != nil {
		return nil, err
	}
	m.mu.RLock()
	set := m.active[id]
	m.mu.RUnlock()
	if set == nil || set.http == nil {
		return nil, errs.Detail(ErrNotHTTPS, "%s | %s", id, id)
	}
	if err := set.http.ReplaceCertificate(certPEM, keyPEM); err != nil {
		return nil, err
	}
	return m.decorateRule(id)
}

// ClearCertificate removes a temporary certificate from a live HTTPS rule.
// ClearCertificate 从活动 HTTPS 规则移除临时证书。
func (m *Manager) ClearCertificate(ctx context.Context, id string) (*models.ForwardRule, error) {
	// Serialize with update/delete/shutdown, matching ReplaceCertificate.
	// 与更新/删除/关闭串行化，与 ReplaceCertificate 一致。
	m.opsMu.Lock()
	defer m.opsMu.Unlock()
	if err := m.ready(ctx); err != nil {
		return nil, err
	}
	m.mu.RLock()
	set := m.active[id]
	m.mu.RUnlock()
	if set == nil || set.http == nil {
		return nil, errs.Detail(ErrNotHTTPS, "%s | %s", id, id)
	}
	set.http.ClearCertificate()
	return m.decorateRule(id)
}

// Snapshot returns rules and aggregated statistics from the same snapshot.
// Snapshot 从同一快照返回规则与聚合统计。
func (m *Manager) Snapshot(ctx context.Context) ([]*models.ForwardRule, *models.Stats, error) {
	if err := m.ready(ctx); err != nil {
		return nil, nil, err
	}
	return m.snapshot()
}

// snapshot builds a consistent rule and stats snapshot.
// snapshot 构建一致的规则与统计快照。
func (m *Manager) snapshot() ([]*models.ForwardRule, *models.Stats, error) {
	m.mu.RLock()
	rules := make([]*models.ForwardRule, 0, len(m.rules))
	for _, rule := range m.rules {
		if rule == nil {
			continue
		}
		clone := cloneRule(rule)
		m.applyRuntimeStateLocked(clone)
		rules = append(rules, clone)
	}
	m.mu.RUnlock()
	sort.Slice(rules, func(i, j int) bool {
		if !rules[i].CreatedAt.Equal(rules[j].CreatedAt) {
			return rules[i].CreatedAt.Before(rules[j].CreatedAt)
		}
		if rules[i].Name != rules[j].Name {
			return rules[i].Name < rules[j].Name
		}
		return rules[i].ID < rules[j].ID
	})
	return rules, buildStats(rules), nil
}

// Diagnostics returns a lightweight operational snapshot.
// Diagnostics 返回轻量运行诊断快照。
func (m *Manager) Diagnostics(ctx context.Context) (*models.ManagerDiagnostics, error) {
	if err := m.ready(ctx); err != nil {
		return nil, err
	}
	rules, stats, err := m.Snapshot(ctx)
	if err != nil {
		return nil, err
	}
	m.mu.RLock()
	lastErrors := cloneStringMap(m.lastErrors)
	errorTimes := cloneTimeMap(m.errorTimes)
	errorCounts := cloneInt64Map(m.errorCounts)
	statusChangedAt := cloneTimeMap(m.statusChangedAt)
	activeSets := make([]*forwarderSet, 0, len(m.active))
	for _, set := range m.active {
		activeSets = append(activeSets, set)
	}
	ruleNames := make(map[string]string, len(m.rules))
	for id, rule := range m.rules {
		if rule != nil {
			ruleNames[id] = rule.Name
		}
	}
	activeCount := len(m.active)
	m.mu.RUnlock()

	diagnostics := &models.ManagerDiagnostics{
		Stats:            stats,
		HotRules:         make([]models.RuleTrafficSummary, 0),
		TopActiveRules:   make([]models.RuleTrafficSummary, 0),
		TopTrafficRules:  make([]models.RuleTrafficSummary, 0),
		TopErrorRules:    make([]models.RuleErrorSummary, 0),
		ActiveForwarders: activeCount,
		CachedRules:      len(rules),
	}
	for _, set := range activeSets {
		if set.tcp != nil {
			bi, bo, a, t, _, _ := set.tcp.statsSnapshot()
			accumulateProtocol(&diagnostics.Protocols.TCP, bi, bo, a, t)
		}
		if set.udp != nil {
			bi, bo, a, t, _, _ := set.udp.statsSnapshot()
			accumulateProtocol(&diagnostics.Protocols.UDP, bi, bo, a, t)
		}
		if set.http != nil {
			bi, bo, a, t, _, _ := set.http.statsSnapshot()
			if models.NormalizeProtocol(set.http.rule.Protocol) == models.ProtocolHTTPS {
				accumulateProtocol(&diagnostics.Protocols.HTTPS, bi, bo, a, t)
			} else {
				accumulateProtocol(&diagnostics.Protocols.HTTP, bi, bo, a, t)
			}
		}
		if set.group != nil {
			backends := set.group.diagnostics()
			for index := range backends {
				if name := ruleNames[backends[index].RuleID]; name != "" {
					backends[index].RuleName = name
				}
			}
			diagnostics.Backends = append(diagnostics.Backends, backends...)
		}
	}
	sort.Slice(diagnostics.Backends, func(i, j int) bool {
		left, right := diagnostics.Backends[i], diagnostics.Backends[j]
		if left.RuleName != right.RuleName {
			return left.RuleName < right.RuleName
		}
		if left.RuleID != right.RuleID {
			return left.RuleID < right.RuleID
		}
		if left.Name != right.Name {
			return left.Name < right.Name
		}
		return left.Address+left.BackendID < right.Address+right.BackendID
	})

	hot := make([]models.RuleTrafficSummary, 0, len(rules))
	topActive := make([]models.RuleTrafficSummary, 0, len(rules))
	topTraffic := make([]models.RuleTrafficSummary, 0, len(rules))
	errorRules := make([]models.RuleErrorSummary, 0, len(rules))
	for _, rule := range rules {
		addConfiguredProtocol(&diagnostics.Protocols, rule.Protocol)
		summary := buildTrafficSummary(rule, statusChangedAt[rule.ID], errorTimes[rule.ID])
		if rule.Status == models.StatusActive || summary.TotalBytes > 0 || summary.TotalConns > 0 || summary.ActiveConns > 0 {
			hot = append(hot, summary)
			topActive = append(topActive, summary)
			topTraffic = append(topTraffic, summary)
		}
		switch rule.Status {
		case models.StatusActive:
			diagnostics.RuleHealth.Active++
		case models.StatusInactive:
			diagnostics.RuleHealth.Inactive++
		case models.StatusError:
			diagnostics.RuleHealth.Error++
			if rule.ErrorMsg != "" {
				diagnostics.Errors = append(diagnostics.Errors,
					buildErrorSummary(rule, rule.ErrorMsg, errorCounts[rule.ID], statusChangedAt[rule.ID], errorTimes[rule.ID]))
			}
		}
		if errorCounts[rule.ID] > 0 || !errorTimes[rule.ID].IsZero() || lastErrors[rule.ID] != "" {
			errorRules = append(errorRules, buildErrorSummary(rule, lastErrors[rule.ID], errorCounts[rule.ID], statusChangedAt[rule.ID], errorTimes[rule.ID]))
		}
	}
	diagnostics.ErrorRules = diagnostics.RuleHealth.Error
	diagnostics.DroppedPackets = stats.DroppedPackets
	diagnostics.RejectedConns = stats.RejectedConns
	sortTraffic(hot, func(a, b models.RuleTrafficSummary) bool {
		if a.ActiveConns != b.ActiveConns {
			return a.ActiveConns > b.ActiveConns
		}
		if a.TotalBytes != b.TotalBytes {
			return a.TotalBytes > b.TotalBytes
		}
		return a.TotalConns > b.TotalConns
	})
	sortTraffic(topActive, func(a, b models.RuleTrafficSummary) bool {
		if a.ActiveConns != b.ActiveConns {
			return a.ActiveConns > b.ActiveConns
		}
		return a.TotalConns > b.TotalConns
	})
	sortTraffic(topTraffic, func(a, b models.RuleTrafficSummary) bool {
		if a.TotalBytes != b.TotalBytes {
			return a.TotalBytes > b.TotalBytes
		}
		return a.ActiveConns > b.ActiveConns
	})
	sort.Slice(errorRules, func(i, j int) bool {
		if errorRules[i].ErrorCount != errorRules[j].ErrorCount {
			return errorRules[i].ErrorCount > errorRules[j].ErrorCount
		}
		if !errorRules[i].LastErrorAt.Equal(errorRules[j].LastErrorAt) {
			return errorRules[i].LastErrorAt.After(errorRules[j].LastErrorAt)
		}
		return errorRules[i].Name < errorRules[j].Name
	})
	sort.Slice(diagnostics.Errors, func(i, j int) bool {
		if !diagnostics.Errors[i].LastErrorAt.Equal(diagnostics.Errors[j].LastErrorAt) {
			return diagnostics.Errors[i].LastErrorAt.After(diagnostics.Errors[j].LastErrorAt)
		}
		return diagnostics.Errors[i].ErrorCount > diagnostics.Errors[j].ErrorCount
	})
	diagnostics.HotRules = topN(hot, 5)
	diagnostics.TopActiveRules = topN(topActive, 5)
	diagnostics.TopTrafficRules = topN(topTraffic, 5)
	diagnostics.TopErrorRules = topN(errorRules, 5)
	return diagnostics, nil
}

// PoolStats returns the shared UDP worker pool snapshot.
// PoolStats 返回共享 UDP worker 池快照。
func (m *Manager) PoolStats() models.PoolDiagnostics {
	if m == nil || m.udpPool == nil {
		return models.PoolDiagnostics{}
	}
	stats := m.udpPool.Stats()
	return models.PoolDiagnostics{
		Running:  stats.Running,
		Free:     stats.Workers - stats.Running,
		Cap:      stats.Workers,
		Queued:   stats.Queued,
		Rejected: stats.Rejected,
		Dropped:  stats.Discarded,
	}
}

// Health verifies the manager and storage are usable.
// Health 校验管理器与存储可用。
func (m *Manager) Health(ctx context.Context) error {
	if m == nil {
		return errs.Detail(ErrClosed, "manager is nil | 管理器为空")
	}
	if err := m.ready(ctx); err != nil {
		return err
	}
	return m.store.Health(ctx)
}

// Shutdown stops all forwarders and drains the UDP worker pool.
// Shutdown 停止全部转发器并排空 UDP worker 池。
func (m *Manager) Shutdown(ctx context.Context) error {
	if m == nil {
		return nil
	}
	m.opsMu.Lock()
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		m.opsMu.Unlock()
		return nil
	}
	m.closed = true
	sets := make([]*forwarderSet, 0, len(m.active))
	for _, set := range m.active {
		sets = append(sets, set)
	}
	m.active = make(map[string]*forwarderSet)
	m.mu.Unlock()
	m.opsMu.Unlock()

	var wg sync.WaitGroup
	for _, set := range sets {
		wg.Add(1)
		go func(set *forwarderSet) {
			defer wg.Done()
			set.stop()
		}(set)
	}
	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()
	if ctx == nil {
		ctx = context.Background()
	}
	select {
	case <-done:
	case <-ctx.Done():
		return ctx.Err()
	}
	udpErr := m.udpPool.Shutdown(ctx)
	healthErr := m.healthPool.Shutdown(ctx)
	if udpErr != nil {
		return udpErr
	}
	return healthErr
}

// ready rejects operations during shutdown.
// ready 在关闭期间拒绝操作。
func (m *Manager) ready(ctx context.Context) error {
	if m == nil {
		return ErrClosed
	}
	m.mu.RLock()
	closed := m.closed
	m.mu.RUnlock()
	if closed {
		return ErrClosed
	}
	if ctx != nil {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
	}
	return nil
}

// ruleFromCache returns a clone of the cached rule.
// ruleFromCache 返回缓存规则的副本。
func (m *Manager) ruleFromCache(id string) (*models.ForwardRule, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	rule, ok := m.rules[id]
	if !ok {
		return nil, errs.Detail(models.ErrRuleNotFound, "%s | %s", id, id)
	}
	return cloneRule(rule), nil
}

// startForwarders creates and starts the forwarders for a rule.
// startForwarders 为规则创建并启动转发器。
func (m *Manager) startForwarders(rule *models.ForwardRule) error {
	set := &forwarderSet{}
	group := newBackendGroup(rule)
	if group != nil {
		set.group = group
		healthCtx, healthCancel := context.WithCancel(context.Background())
		set.healthCancel = healthCancel
		group.startHealth(healthCtx, func(task healthTask) error {
			return m.healthPool.Go(task)
		}, m.logger)
		if models.IncludesProtocol(rule.Protocol, models.ProtocolUDP) {
			group.prepareUDP(m.logger)
		}
	}
	startedOK := false
	defer func() {
		if startedOK || group == nil {
			return
		}
		if set.healthCancel != nil {
			set.healthCancel()
		}
		group.close()
	}()
	if models.IsL7Protocol(rule.Protocol) {
		httpForwarder := newHTTPForwarder(rule, httpForwardConfig{
			logger:        m.logger,
			access:        m.access,
			timeout:       time.Duration(m.cfg.HTTPTimeoutSeconds) * time.Second,
			maxBodyBytes:  m.cfg.HTTPMaxBodyBytes,
			flushInterval: time.Duration(m.cfg.HTTPFlushIntervalMS) * time.Millisecond,
			acmeBaseDir:   m.cfg.BaseDir,
			secretKeyFile: m.cfg.SecretKeyFile,
			maxConns:      m.cfg.MaxConnsPerRule,
			globalLimiter: m.httpLimiter,
			group:         group,
		})
		if err := httpForwarder.Start(); err != nil {
			return err
		}
		set.http = httpForwarder
	} else if models.IncludesProtocol(rule.Protocol, models.ProtocolTCP) {
		tcpForwarder := newTCPForwarder(rule, tcpConfig{
			dial: dialConfig{
				timeout: time.Duration(m.cfg.DialTimeoutSeconds) * time.Second,
				retries: m.cfg.DialRetries,
			},
			bufferSize:    m.cfg.BufferSize,
			idleTimeout:   time.Duration(m.cfg.TCPIdleTimeoutSeconds) * time.Second,
			maxConns:      m.cfg.MaxConnsPerRule,
			globalLimiter: m.connLimiter,
			access:        m.access,
			group:         group,
		}, m.logger)
		if err := tcpForwarder.Start(); err != nil {
			return err
		}
		set.tcp = tcpForwarder
	}
	if models.IncludesProtocol(rule.Protocol, models.ProtocolUDP) {
		udpForwarder := newUDPForwarder(rule, udpConfig{
			idleTimeout:   time.Duration(m.cfg.UDPTimeoutSeconds) * time.Second,
			maxSessions:   m.cfg.MaxUDPSessionsPerRule,
			pool:          m.udpPool,
			globalLimiter: m.udpLimiter,
			access:        m.access,
			group:         group,
		}, m.logger)
		if err := udpForwarder.Start(); err != nil {
			if set.tcp != nil {
				set.tcp.Stop()
			}
			return err
		}
		set.udp = udpForwarder
	}
	m.mu.Lock()
	if m.closed {
		m.mu.Unlock()
		set.stop()
		return ErrClosed
	}
	// A replaced set is stopped after the lock is released. | 被替换的集合在释放锁后停止。
	previous := m.active[rule.ID]
	m.active[rule.ID] = set
	m.mu.Unlock()
	if previous != nil {
		previous.stop()
	}
	startedOK = true
	return nil
}

// stopForwarders stops and removes the forwarder set for a rule.
// stopForwarders 停止并移除规则的转发器集合。
func (m *Manager) stopForwarders(id string) {
	m.mu.Lock()
	set := m.active[id]
	delete(m.active, id)
	m.mu.Unlock()
	if set != nil {
		set.stop()
	}
}

// decorateRule returns a runtime-decorated clone of a rule.
// decorateRule 返回带运行期信息的规则副本。
func (m *Manager) decorateRule(id string) (*models.ForwardRule, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	rule, ok := m.rules[id]
	if !ok {
		return nil, errs.Detail(models.ErrRuleNotFound, "%s | %s", id, id)
	}
	clone := cloneRule(rule)
	m.applyRuntimeStateLocked(clone)
	return clone, nil
}

// applyRuntimeStateLocked fills live fields; m.mu must be held.
// applyRuntimeStateLocked 填充运行期字段；调用方必须持有 m.mu。
func (m *Manager) applyRuntimeStateLocked(rule *models.ForwardRule) {
	if rule == nil {
		return
	}
	// Discard any stale runtime values before deriving the current state. |
	// 在推导当前状态前丢弃任何陈旧运行期值。
	rule.ClearRuntime()
	if set, ok := m.active[rule.ID]; ok && set != nil {
		rule.Status = models.StatusActive
		rule.ErrorMsg = ""
		if set.http != nil {
			rule.TLSState, rule.TLSExpiresAt = set.http.TLSState()
		}
		bytesIn, bytesOut, active, total, rejected, dropped := set.stats()
		rule.BytesIn = bytesIn
		rule.BytesOut = bytesOut
		rule.ActiveConns = active
		rule.TotalConns = total
		rule.RejectedConns = rejected
		rule.DroppedPackets = dropped
		return
	}
	if rule.Enabled {
		rule.Status = models.StatusError
		if msg := m.errors[rule.ID]; msg != "" {
			rule.ErrorMsg = msg
		} else {
			rule.ErrorMsg = "forwarder is not running | 转发器未运行"
		}
		return
	}
	rule.Status = models.StatusInactive
	rule.ErrorMsg = ""
}

// setRuleError records a current and cumulative rule error.
// setRuleError 记录当前及累计规则错误。
func (m *Manager) setRuleError(id, message string) {
	now := time.Now().UTC()
	m.mu.Lock()
	m.errors[id] = message
	m.lastErrors[id] = message
	m.errorTimes[id] = now
	m.errorCounts[id]++
	m.recordRuleStatusLocked(id, models.StatusError, now)
	m.mu.Unlock()
}

// clearRuleError clears the current error.
// clearRuleError 清除当前错误。
func (m *Manager) clearRuleError(id string) {
	m.mu.Lock()
	delete(m.errors, id)
	m.mu.Unlock()
}

// recordRuleStatus records a status transition time.
// recordRuleStatus 记录状态变化时间。
func (m *Manager) recordRuleStatus(id string, status models.RuleStatus, at time.Time) {
	m.mu.Lock()
	m.recordRuleStatusLocked(id, status, at)
	m.mu.Unlock()
}

// recordRuleStatusLocked records a status transition; m.mu must be held.
// recordRuleStatusLocked 记录状态变化；调用方必须持有 m.mu。
func (m *Manager) recordRuleStatusLocked(id string, status models.RuleStatus, at time.Time) {
	if at.IsZero() {
		at = time.Now().UTC()
	}
	if previous, ok := m.statuses[id]; !ok || previous != status {
		m.statuses[id] = status
		m.statusChangedAt[id] = at
		return
	}
	if _, ok := m.statusChangedAt[id]; !ok {
		m.statusChangedAt[id] = at
	}
}

// checkPortConflict rejects overlapping listen endpoints.
// checkPortConflict 拒绝重叠的监听端点。
func (m *Manager) checkPortConflict(listenAddr string, listenPort int, protocol models.Protocol, excludeID string) error {
	normalizedAddr, err := models.NormalizeListenAddr(listenAddr)
	if err != nil {
		return err
	}
	protocol = models.NormalizeProtocol(protocol)
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, rule := range m.rules {
		if rule == nil || rule.ID == excludeID {
			continue
		}
		if rule.ListenPort != listenPort {
			continue
		}
		if !models.ProtocolsOverlap(protocol, rule.Protocol) {
			continue
		}
		if !listenHostsOverlap(normalizedAddr, rule.ListenAddr) {
			continue
		}
		return errs.Detail(models.ErrPortConflict,
			"%s:%d/%s is already used by %q | %s:%d/%s 已被规则 %q 占用",
			normalizedAddr, listenPort, protocol, rule.Name,
			normalizedAddr, listenPort, protocol, rule.Name)
	}
	return nil
}

// listenHostsOverlap reports whether two bind hosts can conflict.
// listenHostsOverlap 报告两个绑定主机是否可能冲突。
func listenHostsOverlap(a, b string) bool {
	if a == b {
		return true
	}
	if isWildcardListenHost(a) || isWildcardListenHost(b) {
		return true
	}
	// Loopback spellings of the same family overlap with each other. | 同一地址族的回环写法彼此重叠。
	if isLoopbackListenHost(a) && isLoopbackListenHost(b) {
		return true
	}
	return false
}

// isWildcardListenHost reports whether host binds every interface.
// isWildcardListenHost 报告 host 是否绑定所有接口。
func isWildcardListenHost(host string) bool {
	if host == "0.0.0.0" || host == "::" || host == "" {
		return true
	}
	ip, err := netip.ParseAddr(host)
	return err == nil && ip.IsUnspecified()
}

// isLoopbackListenHost reports whether host is a loopback spelling.
// isLoopbackListenHost 报告 host 是否为回环写法。
func isLoopbackListenHost(host string) bool {
	if host == "localhost" {
		return true
	}
	ip, err := netip.ParseAddr(host)
	return err == nil && ip.IsLoopback()
}

// buildStats aggregates rule statistics.
// buildStats 聚合规则统计。
func buildStats(rules []*models.ForwardRule) *models.Stats {
	stats := &models.Stats{TotalRules: len(rules)}
	for _, rule := range rules {
		if rule.Enabled {
			stats.EnabledRules++
		}
		switch rule.Status {
		case models.StatusActive:
			stats.ActiveRules++
		case models.StatusError:
			stats.ErrorRules++
		}
		stats.TotalBytesIn += rule.BytesIn
		stats.TotalBytesOut += rule.BytesOut
		stats.TotalConns += rule.TotalConns
		stats.ActiveConns += rule.ActiveConns
		stats.RejectedConns += rule.RejectedConns
		stats.DroppedPackets += rule.DroppedPackets
	}
	return stats
}

// buildTrafficSummary converts a rule to a traffic summary.
// buildTrafficSummary 把规则转换为流量摘要。
func buildTrafficSummary(rule *models.ForwardRule, lastStatusChange, lastError time.Time) models.RuleTrafficSummary {
	return models.RuleTrafficSummary{
		ID:                 rule.ID,
		Name:               rule.Name,
		Protocol:           rule.Protocol,
		Status:             rule.Status,
		ListenAddr:         rule.ListenAddr,
		ListenPort:         rule.ListenPort,
		BytesIn:            rule.BytesIn,
		BytesOut:           rule.BytesOut,
		TotalBytes:         rule.BytesIn + rule.BytesOut,
		ActiveConns:        rule.ActiveConns,
		TotalConns:         rule.TotalConns,
		UpdatedAt:          rule.UpdatedAt,
		LastErrorAt:        lastError,
		LastStatusChangeAt: lastStatusChange,
	}
}

// buildErrorSummary converts a rule to an error summary.
// buildErrorSummary 把规则转换为错误摘要。
func buildErrorSummary(rule *models.ForwardRule, message string, count int64, lastStatusChange, lastError time.Time) models.RuleErrorSummary {
	return models.RuleErrorSummary{
		ID:                 rule.ID,
		Name:               rule.Name,
		Protocol:           rule.Protocol,
		Status:             rule.Status,
		ListenAddr:         rule.ListenAddr,
		ListenPort:         rule.ListenPort,
		Error:              message,
		ErrorCount:         count,
		UpdatedAt:          rule.UpdatedAt,
		LastErrorAt:        lastError,
		LastStatusChangeAt: lastStatusChange,
	}
}

// accumulateProtocol adds forwarder counters to a protocol section.
// accumulateProtocol 把转发器计数器累加到协议分区。
func accumulateProtocol(section *models.ProtocolTrafficDiagnostics, bytesIn, bytesOut, active, total int64) {
	section.ActiveForwarders++
	section.BytesIn += bytesIn
	section.BytesOut += bytesOut
	section.ActiveConns += active
	section.TotalConns += total
}

// addConfiguredProtocol counts a rule under its configured protocols.
// addConfiguredProtocol 按配置协议统计规则。
func addConfiguredProtocol(sections *models.ProtocolBreakdownDiagnostics, protocol models.Protocol) {
	switch models.NormalizeProtocol(protocol) {
	case models.ProtocolTCP:
		sections.TCP.ConfiguredRules++
	case models.ProtocolUDP:
		sections.UDP.ConfiguredRules++
	case models.ProtocolBoth:
		sections.TCP.ConfiguredRules++
		sections.UDP.ConfiguredRules++
	case models.ProtocolHTTP:
		sections.HTTP.ConfiguredRules++
	case models.ProtocolHTTPS:
		sections.HTTPS.ConfiguredRules++
	}
}

// sortTraffic sorts traffic summaries with a stable name/ID tie-breaker.
// sortTraffic 使用稳定的名称/ID 次序排序流量摘要。
func sortTraffic(items []models.RuleTrafficSummary, less func(a, b models.RuleTrafficSummary) bool) {
	sort.Slice(items, func(i, j int) bool {
		if less(items[i], items[j]) {
			return true
		}
		if less(items[j], items[i]) {
			return false
		}
		if items[i].Name != items[j].Name {
			return items[i].Name < items[j].Name
		}
		return items[i].ID < items[j].ID
	})
}

// topN returns at most n items.
// topN 返回至多 n 项。
func topN[T any](items []T, n int) []T {
	if len(items) > n {
		return items[:n]
	}
	return items
}

// cloneRule copies a rule value.
// cloneRule 复制规则值。
func cloneRule(rule *models.ForwardRule) *models.ForwardRule {
	if rule == nil {
		return nil
	}
	clone := *rule
	// Copy every slice so callers cannot mutate the cached rule or forwarder copy.
	// 复制所有切片，避免调用方修改缓存规则或转发器副本。
	clone.ACMEDomains = append([]string(nil), rule.ACMEDomains...)
	clone.WAFRuleFiles = append([]string(nil), rule.WAFRuleFiles...)
	clone.WAFDirectives = append([]string(nil), rule.WAFDirectives...)
	clone.WAFExcludePaths = append([]string(nil), rule.WAFExcludePaths...)
	clone.WebSocketEnabled = cloneBoolPtr(rule.WebSocketEnabled)
	clone.SSEEnabled = cloneBoolPtr(rule.SSEEnabled)
	clone.HeaderForwarding = cloneBoolPtr(rule.HeaderForwarding)
	clone.Backends = cloneBackends(rule.Backends)
	clone.HealthCheck = cloneHealthCheck(rule.HealthCheck)
	clone.HTTPRoutes = cloneHTTPRoutes(rule.HTTPRoutes)
	return &clone
}

// cloneBackends copies group members. | cloneBackends 复制群组成员。
func cloneBackends(backends []models.Backend) []models.Backend {
	if backends == nil {
		return nil
	}
	return append([]models.Backend(nil), backends...)
}

// cloneHealthCheck copies a health policy. | cloneHealthCheck 复制健康策略。
func cloneHealthCheck(check *models.HealthCheck) *models.HealthCheck {
	if check == nil {
		return nil
	}
	clone := *check
	clone.ExpectedStatus = append([]int(nil), check.ExpectedStatus...)
	return &clone
}

// cloneHTTPRoutes copies route and backend ID slices. | cloneHTTPRoutes 复制路由与后端 ID 切片。
func cloneHTTPRoutes(routes []models.HTTPRoute) []models.HTTPRoute {
	if routes == nil {
		return nil
	}
	cloned := make([]models.HTTPRoute, len(routes))
	for index, route := range routes {
		cloned[index] = route
		cloned[index].BackendIDs = append([]string(nil), route.BackendIDs...)
	}
	return cloned
}

// cloneStringMap copies a string map.
// cloneStringMap 复制字符串映射。
func cloneStringMap(source map[string]string) map[string]string {
	clone := make(map[string]string, len(source))
	for key, value := range source {
		clone[key] = value
	}
	return clone
}

// cloneTimeMap copies a time map.
// cloneTimeMap 复制时间映射。
func cloneTimeMap(source map[string]time.Time) map[string]time.Time {
	clone := make(map[string]time.Time, len(source))
	for key, value := range source {
		clone[key] = value
	}
	return clone
}

// cloneInt64Map copies an int64 map.
// cloneInt64Map 复制 int64 映射。
func cloneInt64Map(source map[string]int64) map[string]int64 {
	clone := make(map[string]int64, len(source))
	for key, value := range source {
		clone[key] = value
	}
	return clone
}

// applyUpdate applies pointer fields from an update request.
// applyUpdate 应用更新请求中的指针字段。
func applyUpdate(rule *models.ForwardRule, req *models.UpdateRuleRequest) {
	if req.Name != nil {
		rule.Name = *req.Name
	}
	if req.ListenAddr != nil {
		rule.ListenAddr = *req.ListenAddr
	}
	if req.ListenPort != nil {
		rule.ListenPort = *req.ListenPort
	}
	if req.Protocol != nil {
		rule.Protocol = *req.Protocol
	}
	if req.TargetAddr != nil {
		rule.TargetAddr = *req.TargetAddr
	}
	if req.TargetPort != nil {
		rule.TargetPort = *req.TargetPort
	}
	if req.AddFirewall != nil {
		rule.AddFirewall = *req.AddFirewall
	}
	if req.Comment != nil {
		rule.Comment = *req.Comment
	}
	if req.Enabled != nil {
		rule.Enabled = *req.Enabled
	}
	if req.TargetScheme != nil {
		rule.TargetScheme = *req.TargetScheme
	}
	if req.TLSCertFile != nil {
		rule.TLSCertFile = *req.TLSCertFile
	}
	if req.TLSKeyFile != nil {
		rule.TLSKeyFile = *req.TLSKeyFile
	}
	if req.ACMEEnabled != nil {
		rule.ACMEEnabled = *req.ACMEEnabled
	}
	if req.ACMEDomains != nil {
		rule.ACMEDomains = append([]string(nil), (*req.ACMEDomains)...)
	}
	if req.ACMEEmail != nil {
		rule.ACMEEmail = *req.ACMEEmail
	}
	if req.ACMEDirectory != nil {
		rule.ACMEDirectory = *req.ACMEDirectory
	}
	if req.ACMECertCacheDir != nil {
		rule.ACMECertCacheDir = *req.ACMECertCacheDir
	}
	if req.UpstreamRootCAFile != nil {
		rule.UpstreamRootCAFile = *req.UpstreamRootCAFile
	}
	if req.UpstreamServerName != nil {
		rule.UpstreamServerName = *req.UpstreamServerName
	}
	if req.PreserveHost != nil {
		rule.PreserveHost = *req.PreserveHost
	}
	if req.WebSocketEnabled != nil {
		rule.WebSocketEnabled = cloneBoolPtr(req.WebSocketEnabled)
	}
	if req.SSEEnabled != nil {
		rule.SSEEnabled = cloneBoolPtr(req.SSEEnabled)
	}
	if req.HeaderForwarding != nil {
		rule.HeaderForwarding = cloneBoolPtr(req.HeaderForwarding)
	}
	if req.WAFEnabled != nil {
		rule.WAFEnabled = *req.WAFEnabled
	}
	if req.WAFMode != nil {
		rule.WAFMode = *req.WAFMode
	}
	if req.WAFRuleFiles != nil {
		rule.WAFRuleFiles = append([]string(nil), (*req.WAFRuleFiles)...)
	}
	if req.WAFDirectives != nil {
		rule.WAFDirectives = append([]string(nil), (*req.WAFDirectives)...)
	}
	if req.WAFExcludePaths != nil {
		rule.WAFExcludePaths = append([]string(nil), (*req.WAFExcludePaths)...)
	}
	if req.WAFRequestBodyLimit != nil {
		rule.WAFRequestBodyLimit = *req.WAFRequestBodyLimit
	}
	if req.WAFResponseBodyAccess != nil {
		rule.WAFResponseBodyAccess = *req.WAFResponseBodyAccess
	}
	if req.Backends != nil {
		rule.Backends = cloneBackends(*req.Backends)
	}
	if req.LoadBalance != nil {
		rule.LoadBalance = *req.LoadBalance
	}
	if req.HealthCheck.Present {
		rule.HealthCheck = cloneHealthCheck(req.HealthCheck.Value)
	}
	if req.HTTPRoutes != nil {
		rule.HTTPRoutes = cloneHTTPRoutes(*req.HTTPRoutes)
	}
}

// requiresForwarderRestart reports whether an update changes live forwarding.
// requiresForwarderRestart 报告更新是否改变实时转发配置。
func requiresForwarderRestart(before, after *models.ForwardRule) bool {
	if before == nil || after == nil {
		return true
	}
	return before.Enabled != after.Enabled ||
		before.ListenAddr != after.ListenAddr ||
		before.ListenPort != after.ListenPort ||
		models.NormalizeProtocol(before.Protocol) != models.NormalizeProtocol(after.Protocol) ||
		before.TargetAddr != after.TargetAddr ||
		before.TargetPort != after.TargetPort ||
		before.TargetScheme != after.TargetScheme ||
		before.TLSCertFile != after.TLSCertFile ||
		before.TLSKeyFile != after.TLSKeyFile ||
		before.ACMEEnabled != after.ACMEEnabled ||
		before.ACMEEmail != after.ACMEEmail ||
		before.ACMEDirectory != after.ACMEDirectory ||
		before.ACMECertCacheDir != after.ACMECertCacheDir ||
		!equalStrings(before.ACMEDomains, after.ACMEDomains) ||
		before.UpstreamRootCAFile != after.UpstreamRootCAFile ||
		before.UpstreamServerName != after.UpstreamServerName ||
		before.PreserveHost != after.PreserveHost ||
		!equalBoolPtr(before.WebSocketEnabled, after.WebSocketEnabled) ||
		!equalBoolPtr(before.SSEEnabled, after.SSEEnabled) ||
		!equalBoolPtr(before.HeaderForwarding, after.HeaderForwarding) ||
		before.WAFEnabled != after.WAFEnabled ||
		before.WAFMode != after.WAFMode ||
		before.WAFRequestBodyLimit != after.WAFRequestBodyLimit ||
		before.WAFResponseBodyAccess != after.WAFResponseBodyAccess ||
		!equalStrings(before.WAFRuleFiles, after.WAFRuleFiles) ||
		!equalStrings(before.WAFDirectives, after.WAFDirectives) ||
		!equalStrings(before.WAFExcludePaths, after.WAFExcludePaths) ||
		before.LoadBalance != after.LoadBalance ||
		!equalBackends(before.Backends, after.Backends) ||
		!equalHealthChecks(before.HealthCheck, after.HealthCheck) ||
		!equalHTTPRoutes(before.HTTPRoutes, after.HTTPRoutes)
}

// equalBackends compares group members including order.
// equalBackends 比较群组成员（含顺序）。
func equalBackends(a, b []models.Backend) bool {
	if len(a) != len(b) {
		return false
	}
	for index := range a {
		if a[index] != b[index] {
			return false
		}
	}
	return true
}

// equalHealthChecks compares health policies.
// equalHealthChecks 比较健康策略。
func equalHealthChecks(a, b *models.HealthCheck) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	if a.Enabled != b.Enabled || a.Type != b.Type || a.Path != b.Path || a.Method != b.Method ||
		a.Host != b.Host || a.IntervalSeconds != b.IntervalSeconds || a.TimeoutSeconds != b.TimeoutSeconds ||
		a.FailThreshold != b.FailThreshold || a.RiseThreshold != b.RiseThreshold ||
		len(a.ExpectedStatus) != len(b.ExpectedStatus) {
		return false
	}
	for index := range a.ExpectedStatus {
		if a.ExpectedStatus[index] != b.ExpectedStatus[index] {
			return false
		}
	}
	return true
}

// equalHTTPRoutes compares HTTP routes.
// equalHTTPRoutes 比较 HTTP 路由。
func equalHTTPRoutes(a, b []models.HTTPRoute) bool {
	if len(a) != len(b) {
		return false
	}
	for index := range a {
		left, right := a[index], b[index]
		if left.ID != right.ID || left.Name != right.Name || left.Priority != right.Priority ||
			left.MatchType != right.MatchType || left.MatchName != right.MatchName ||
			left.MatchPattern != right.MatchPattern || !equalStrings(left.BackendIDs, right.BackendIDs) {
			return false
		}
	}
	return true
}

// cloneBoolPtr copies an optional bool. | cloneBoolPtr 复制可选布尔值。
func cloneBoolPtr(value *bool) *bool {
	if value == nil {
		return nil
	}
	cloned := *value
	return &cloned
}

// equalBoolPtr compares two optional bools. | equalBoolPtr 比较可选布尔值。
func equalBoolPtr(a, b *bool) bool {
	// nil and true are behaviorally identical for tri-state L7 flags.
	// 对三态 L7 开关而言，nil 与 true 行为相同。
	aEnabled := a == nil || *a
	bEnabled := b == nil || *b
	return aEnabled == bEnabled
}

// equalStrings compares two string slices.
// equalStrings 比较两个字符串切片。
func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// statusAnchorTime returns the best available status anchor time.
// statusAnchorTime 返回可用的状态锚点时间。
func statusAnchorTime(rule *models.ForwardRule) time.Time {
	if rule == nil {
		return time.Time{}
	}
	if !rule.UpdatedAt.IsZero() {
		return rule.UpdatedAt
	}
	return rule.CreatedAt
}

// safePanicValue formats a recovered panic value without risking a second panic.
// safePanicValue 格式化恢复的 panic 值，避免二次 panic。
func safePanicValue(value any) (text string) {
	defer func() {
		if recover() != nil {
			text = "<panic while formatting panic value>"
		}
	}()
	if value == nil {
		return ""
	}
	if err, ok := value.(error); ok {
		return err.Error()
	}
	if stringer, ok := value.(interface{ String() string }); ok {
		return stringer.String()
	}
	return "non-string panic value"
}
