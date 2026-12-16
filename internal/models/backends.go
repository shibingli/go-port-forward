package models

import (
	"bytes"
	"strings"
	"unicode"

	"github.com/shibingli/ydx/errs"
	"github.com/shibingli/ydx/json"
	"github.com/shibingli/ydx/regexpx"
)

// LBAlgorithm is a backend load-balancing strategy.
// LBAlgorithm 是后端负载均衡策略。
type LBAlgorithm string

const (
	// LBRoundRobin rotates through healthy backends. | LBRoundRobin 在健康后端间轮询。
	LBRoundRobin LBAlgorithm = "round_robin"
	// LBWeightedRoundRobin rotates using backend weights. | LBWeightedRoundRobin 按后端权重轮询。
	LBWeightedRoundRobin LBAlgorithm = "weighted_round_robin"
	// LBLeastConn selects the backend with the fewest in-flight connections or requests. | LBLeastConn 选择在途连接/请求最少的后端。
	LBLeastConn LBAlgorithm = "least_conn"
	// LBRandom selects a healthy backend uniformly at random. | LBRandom 在健康后端中均匀随机选择。
	LBRandom LBAlgorithm = "random"
	// LBIPHash selects by a stable hash of the client IP. | LBIPHash 按客户端 IP 的稳定哈希选择。
	LBIPHash LBAlgorithm = "ip_hash"
	// LBURIHash selects by a stable hash of the request URI; L4 falls back to IP hash. | LBURIHash 按请求 URI 的稳定哈希选择；四层回退到 IP 哈希。
	LBURIHash LBAlgorithm = "uri_hash"
)

// NormalizeLBAlgorithm canonicalizes a load-balancing strategy.
// NormalizeLBAlgorithm 规范化负载均衡策略。
func NormalizeLBAlgorithm(value LBAlgorithm) LBAlgorithm {
	normalized := LBAlgorithm(strings.ToLower(strings.TrimSpace(string(value))))
	switch normalized {
	case "", "round-robin", "rr":
		return LBRoundRobin
	case "weighted-round-robin", "weighted", "wrr":
		return LBWeightedRoundRobin
	case "least-conn", "least-connections", "least":
		return LBLeastConn
	case "random":
		return LBRandom
	case "ip-hash", "source-hash", "iphash":
		return LBIPHash
	case "uri-hash", "url-hash", "urihash":
		return LBURIHash
	default:
		return normalized
	}
}

// ValidLBAlgorithm reports whether value is supported.
// ValidLBAlgorithm 报告 value 是否受支持。
func ValidLBAlgorithm(value LBAlgorithm) bool {
	switch NormalizeLBAlgorithm(value) {
	case LBRoundRobin, LBWeightedRoundRobin, LBLeastConn, LBRandom, LBIPHash, LBURIHash:
		return true
	default:
		return false
	}
}

// HealthCheckType is the active backend health probe type.
// HealthCheckType 是主动后端健康探测类型。
type HealthCheckType string

const (
	// HealthCheckTCP opens a TCP connection to the backend port. | HealthCheckTCP 向后端端口建立 TCP 连接。
	HealthCheckTCP HealthCheckType = "tcp"
	// HealthCheckHTTP sends an HTTP request and checks the status code. | HealthCheckHTTP 发送 HTTP 请求并检查状态码。
	HealthCheckHTTP HealthCheckType = "http"
	// HealthCheckHTTPS sends an HTTPS request and checks the status code. | HealthCheckHTTPS 发送 HTTPS 请求并检查状态码。
	HealthCheckHTTPS HealthCheckType = "https"
)

// NormalizeHealthCheckType canonicalizes a health probe type.
// NormalizeHealthCheckType 规范化健康探测类型。
func NormalizeHealthCheckType(value HealthCheckType) HealthCheckType {
	switch HealthCheckType(strings.ToLower(strings.TrimSpace(string(value)))) {
	case "", HealthCheckTCP:
		return HealthCheckTCP
	case HealthCheckHTTP:
		return HealthCheckHTTP
	case HealthCheckHTTPS:
		return HealthCheckHTTPS
	default:
		return HealthCheckType(strings.ToLower(strings.TrimSpace(string(value))))
	}
}

// Backend is one upstream member of a forwarding group.
// Backend 是转发群组中的一个上游成员。
type Backend struct {
	// ID is the stable backend identifier. | ID 是稳定的后端标识。
	ID string `json:"id"`
	// Name is an optional display name. | Name 是可选显示名称。
	Name string `json:"name,omitempty"`
	// Address is the backend host or IP. | Address 是后端主机或 IP。
	Address string `json:"address"`
	// Port is the backend port. | Port 是后端端口。
	Port int `json:"port"`
	// Weight is the weighted-round-robin weight. | Weight 是加权轮询权重。
	Weight int `json:"weight"`
	// Enabled excludes the backend from selection when false. | Enabled 为 false 时后端不参与选择。
	Enabled bool `json:"enabled"`
}

// UnmarshalJSON defaults an omitted enabled field to true while preserving an
// explicit false, so request and stored documents share one type.
// UnmarshalJSON 在 enabled 缺省时默认为 true，同时保留显式 false，使请求与持久化共用同一类型。
func (b *Backend) UnmarshalJSON(data []byte) error {
	if b == nil {
		return nil
	}
	var decoded struct {
		ID      string `json:"id"`
		Name    string `json:"name"`
		Address string `json:"address"`
		Port    int    `json:"port"`
		Weight  int    `json:"weight"`
		Enabled *bool  `json:"enabled"`
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&decoded); err != nil {
		return err
	}
	b.ID = decoded.ID
	b.Name = decoded.Name
	b.Address = decoded.Address
	b.Port = decoded.Port
	b.Weight = decoded.Weight
	b.Enabled = true
	if decoded.Enabled != nil {
		b.Enabled = *decoded.Enabled
	}
	return nil
}

// HealthCheck configures active backend health checking.
// HealthCheck 配置主动后端健康检查。
type HealthCheck struct {
	// Enabled turns active probes on. | Enabled 开启主动探测。
	Enabled bool `json:"enabled"`
	// Type is tcp, http, or https. | Type 为 tcp、http 或 https。
	Type HealthCheckType `json:"type,omitempty"`
	// Path is the HTTP probe path. | Path 是 HTTP 探测路径。
	Path string `json:"path,omitempty"`
	// Method is the HTTP probe method. | Method 是 HTTP 探测方法。
	Method string `json:"method,omitempty"`
	// Host overrides the probe Host header. | Host 覆盖探测 Host 头。
	Host string `json:"host,omitempty"`
	// ExpectedStatus lists accepted HTTP statuses; empty defaults to 200. | ExpectedStatus 列出接受的 HTTP 状态码；空值默认 200。
	ExpectedStatus []int `json:"expected_status,omitempty"`
	// IntervalSeconds is the normal probe interval. | IntervalSeconds 是正常探测间隔。
	IntervalSeconds int `json:"interval_seconds,omitempty"`
	// TimeoutSeconds bounds one probe. | TimeoutSeconds 限制单次探测。
	TimeoutSeconds int `json:"timeout_seconds,omitempty"`
	// FailThreshold is the consecutive failure count that marks a backend down. | FailThreshold 是标记后端下线的连续失败数。
	FailThreshold int `json:"fail_threshold,omitempty"`
	// RiseThreshold is the consecutive success count that marks a backend up. | RiseThreshold 是标记后端恢复的连续成功数。
	RiseThreshold int `json:"rise_threshold,omitempty"`
}

// OptionalHealthCheck distinguishes an omitted field from an explicit null.
// OptionalHealthCheck 区分字段缺省与显式 null。
type OptionalHealthCheck struct {
	// Present reports whether the request field was supplied. | Present 表示请求中是否出现该字段。
	Present bool
	// Value is the health policy; nil clears it. | Value 是健康策略；nil 表示清除。
	Value *HealthCheck
}

// UnmarshalJSON records presence and decodes the optional policy.
// UnmarshalJSON 记录字段存在性并解码可选策略。
func (o *OptionalHealthCheck) UnmarshalJSON(data []byte) error {
	if o == nil {
		return nil
	}
	o.Present = true
	if bytes.Equal(bytes.TrimSpace(data), []byte("null")) {
		o.Value = nil
		return nil
	}
	var value HealthCheck
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&value); err != nil {
		return err
	}
	o.Value = &value
	return nil
}

// HTTPRouteMatchType selects the request attribute matched by an HTTP route.
// HTTPRouteMatchType 选择 HTTP 路由匹配的请求属性。
type HTTPRouteMatchType string

const (
	// HTTPRouteHeader matches one request header value. | HTTPRouteHeader 匹配单个请求头值。
	HTTPRouteHeader HTTPRouteMatchType = "header"
	// HTTPRouteQuery matches one URL query value. | HTTPRouteQuery 匹配单个 URL 查询参数值。
	HTTPRouteQuery HTTPRouteMatchType = "query"
	// HTTPRouteUserAgent matches the User-Agent header. | HTTPRouteUserAgent 匹配 User-Agent 头。
	HTTPRouteUserAgent HTTPRouteMatchType = "user_agent"
	// HTTPRoutePath matches the request path. | HTTPRoutePath 匹配请求路径。
	HTTPRoutePath HTTPRouteMatchType = "path"
	// HTTPRoutePathQuery matches the path plus query string. | HTTPRoutePathQuery 匹配路径与查询串。
	HTTPRoutePathQuery HTTPRouteMatchType = "path_query"
)

// NormalizeHTTPRouteMatchType canonicalizes an HTTP route match type.
// NormalizeHTTPRouteMatchType 规范化 HTTP 路由匹配类型。
func NormalizeHTTPRouteMatchType(value HTTPRouteMatchType) HTTPRouteMatchType {
	return HTTPRouteMatchType(strings.ToLower(strings.TrimSpace(string(value))))
}

// ValidHTTPRouteMatchType reports whether value is supported.
// ValidHTTPRouteMatchType 报告 value 是否受支持。
func ValidHTTPRouteMatchType(value HTTPRouteMatchType) bool {
	switch NormalizeHTTPRouteMatchType(value) {
	case HTTPRouteHeader, HTTPRouteQuery, HTTPRouteUserAgent, HTTPRoutePath, HTTPRoutePathQuery:
		return true
	default:
		return false
	}
}

// HTTPRoute sends matching HTTP requests to a subset of group backends.
// Routes are evaluated by Priority ascending, then by array order.
// HTTPRoute 把命中的 HTTP 请求转发到群组后端子集。
// 路由按 Priority 升序、再按数组顺序求值。
type HTTPRoute struct {
	// ID is the stable route identifier. | ID 是稳定的路由标识。
	ID string `json:"id"`
	// Name is an optional display name. | Name 是可选显示名称。
	Name string `json:"name,omitempty"`
	// Priority orders routes; lower values run first. | Priority 决定路由顺序；数值越小越先执行。
	Priority int `json:"priority"`
	// MatchType selects header, query, user_agent, path, or path_query. | MatchType 选择 header、query、user_agent、path 或 path_query。
	MatchType HTTPRouteMatchType `json:"match_type"`
	// MatchName is the header or query key; ignored for the other types. | MatchName 是请求头或查询参数名；其它类型忽略。
	MatchName string `json:"match_name,omitempty"`
	// MatchPattern is a regular expression matched against the selected value. | MatchPattern 是与所选值匹配的正则表达式。
	MatchPattern string `json:"match_pattern"`
	// BackendIDs lists the backends eligible for this route. | BackendIDs 列出该路由可选的后端。
	BackendIDs []string `json:"backend_ids"`
	// BackendIndexes is a create-time convenience that resolves to BackendIDs.
	// It is cleared after validation and never persisted.
	// BackendIndexes 是创建时解析为 BackendIDs 的便捷字段；校验后清空，绝不持久化。
	BackendIndexes []int `json:"backend_indexes,omitempty"`
}

// BackendGroupError indicates invalid group configuration. | BackendGroupError 表示群组配置无效。
var BackendGroupError = errs.New("invalid forwarding group | 转发群组配置无效")

const (
	// MaxBackendsPerRule caps group members. | MaxBackendsPerRule 限制群组成员数。
	MaxBackendsPerRule = 64
	// MaxHTTPRoutesPerRule caps HTTP routes. | MaxHTTPRoutesPerRule 限制 HTTP 路由数。
	MaxHTTPRoutesPerRule = 64
	// MaxBackendWeight caps one backend weight. | MaxBackendWeight 限制单后端权重。
	MaxBackendWeight = 1000
	// MaxHTTPRoutePatternLen caps one route regular expression in runes. | MaxHTTPRoutePatternLen 限制单条路由正则的字符数。
	MaxHTTPRoutePatternLen = 2048
	// MaxHTTPRouteMatchNameLen caps a header or query key. | MaxHTTPRouteMatchNameLen 限制请求头或查询参数名长度。
	MaxHTTPRouteMatchNameLen = 128
)

// NormalizeAndValidateGroup normalizes backends, load balancing, health checks, and HTTP routes.
// It returns whether the rule is a group rule and whether existing target fields are required.
// NormalizeAndValidateGroup 归一化后端、负载均衡、健康检查与 HTTP 路由。
// 它返回该规则是否为群组规则，以及是否仍需要目标字段。
func NormalizeAndValidateGroup(rule *ForwardRule) (bool, error) {
	if rule == nil {
		return false, errs.Detail(BackendGroupError, "rule is nil | 规则为空")
	}
	rule.LoadBalance = NormalizeLBAlgorithm(rule.LoadBalance)
	if rule.LoadBalance == "" {
		rule.LoadBalance = LBRoundRobin
	}
	if !ValidLBAlgorithm(rule.LoadBalance) {
		return false, errs.Detail(BackendGroupError, "unsupported load balance %q | 不支持的负载均衡策略 %q", rule.LoadBalance, rule.LoadBalance)
	}
	isGroup := len(rule.Backends) > 0
	if !isGroup {
		if len(rule.HTTPRoutes) > 0 {
			return false, errs.Detail(BackendGroupError, "HTTP routes require group backends | HTTP 路由需要群组后端")
		}
		if rule.HealthCheck != nil && rule.HealthCheck.Enabled {
			return false, errs.Detail(BackendGroupError, "health checks require group backends | 健康检查需要群组后端")
		}
		rule.HealthCheck = nil
		return false, nil
	}
	if len(rule.Backends) > MaxBackendsPerRule {
		return false, errs.Detail(BackendGroupError, "too many backends: %d | 后端过多：%d", len(rule.Backends), len(rule.Backends))
	}
	seenIDs := make(map[string]struct{}, len(rule.Backends))
	seenAddrs := make(map[string]struct{}, len(rule.Backends))
	enabled := 0
	for index := range rule.Backends {
		backend := &rule.Backends[index]
		backend.ID = strings.TrimSpace(backend.ID)
		if backend.ID == "" {
			backend.ID = NewID()
		}
		if !ValidID(backend.ID) {
			return false, errs.Detail(BackendGroupError, "invalid backend id %q | 无效后端 ID %q", backend.ID, backend.ID)
		}
		if _, exists := seenIDs[backend.ID]; exists {
			return false, errs.Detail(BackendGroupError, "duplicate backend id %q | 重复后端 ID %q", backend.ID, backend.ID)
		}
		seenIDs[backend.ID] = struct{}{}
		backend.Name = strings.TrimSpace(backend.Name)
		if len([]rune(backend.Name)) > MaxHostNameLen {
			return false, errs.Detail(BackendGroupError, "backend name is too long | 后端名称过长")
		}
		if containsControlRune(backend.Name) {
			return false, errs.Detail(BackendGroupError, "backend name contains control characters | 后端名称包含控制字符")
		}
		address, err := NormalizeTargetAddr(backend.Address)
		if err != nil {
			return false, errs.WrapDetail(err, BackendGroupError, "backend %s address | 后端 %s 地址", backend.ID, backend.ID)
		}
		backend.Address = address
		if IsL7Protocol(rule.Protocol) && strings.Contains(address, "%") {
			return false, errs.Detail(BackendGroupError, "HTTP/HTTPS backend %s must not contain an IPv6 zone | HTTP/HTTPS 后端 %s 不能包含 IPv6 区域标识", backend.ID, backend.ID)
		}
		if backend.Port < 1 || backend.Port > 65535 {
			return false, errs.Detail(BackendGroupError, "backend %s port must be between 1 and 65535 | 后端 %s 端口必须在 1 到 65535 之间", backend.ID, backend.ID)
		}
		if backend.Weight == 0 {
			backend.Weight = 1
		}
		if backend.Weight < 1 || backend.Weight > MaxBackendWeight {
			return false, errs.Detail(BackendGroupError, "backend %s weight must be 1-%d | 后端 %s 权重必须为 1-%d", backend.ID, MaxBackendWeight, backend.ID, MaxBackendWeight)
		}
		key := strings.ToLower(address) + ":" + itoa(backend.Port)
		if _, exists := seenAddrs[key]; exists {
			return false, errs.Detail(BackendGroupError, "duplicate backend address %s | 重复后端地址 %s", key, key)
		}
		seenAddrs[key] = struct{}{}
		if backend.Enabled {
			enabled++
		}
	}
	if enabled == 0 {
		return false, errs.Detail(BackendGroupError, "at least one backend must be enabled | 至少需要启用一个后端")
	}
	if rule.ListenPort > 0 {
		for _, backend := range rule.Backends {
			if !backend.Enabled {
				continue
			}
			if err := validateNoLoop(rule.ListenAddr, rule.ListenPort, backend.Address, backend.Port, rule.Protocol); err != nil {
				return false, err
			}
		}
	}

	if rule.HealthCheck != nil && rule.HealthCheck.Enabled {
		if err := normalizeHealthCheck(rule.HealthCheck, IsL7Protocol(rule.Protocol)); err != nil {
			return false, err
		}
	} else {
		rule.HealthCheck = nil
	}

	if len(rule.HTTPRoutes) > MaxHTTPRoutesPerRule {
		return false, errs.Detail(BackendGroupError, "too many HTTP routes: %d | HTTP 路由过多：%d", len(rule.HTTPRoutes), len(rule.HTTPRoutes))
	}
	if len(rule.HTTPRoutes) > 0 && !IsL7Protocol(rule.Protocol) {
		return false, errs.Detail(BackendGroupError, "HTTP routes are only valid for HTTP/HTTPS rules | HTTP 路由仅适用于 HTTP/HTTPS 规则")
	}
	seenRoutes := make(map[string]struct{}, len(rule.HTTPRoutes))
	for index := range rule.HTTPRoutes {
		route := &rule.HTTPRoutes[index]
		route.ID = strings.TrimSpace(route.ID)
		if route.ID == "" {
			route.ID = NewID()
		}
		if !ValidID(route.ID) {
			return false, errs.Detail(BackendGroupError, "invalid HTTP route id %q | 无效 HTTP 路由 ID %q", route.ID, route.ID)
		}
		if _, exists := seenRoutes[route.ID]; exists {
			return false, errs.Detail(BackendGroupError, "duplicate HTTP route id %q | 重复 HTTP 路由 ID %q", route.ID, route.ID)
		}
		seenRoutes[route.ID] = struct{}{}
		route.Name = strings.TrimSpace(route.Name)
		if len([]rune(route.Name)) > MaxAccessRuleNameLen {
			return false, errs.Detail(BackendGroupError, "HTTP route name is too long | HTTP 路由名称过长")
		}
		if containsControlRune(route.Name) {
			return false, errs.Detail(BackendGroupError, "HTTP route name contains control characters | HTTP 路由名称包含控制字符")
		}
		route.MatchType = NormalizeHTTPRouteMatchType(route.MatchType)
		if !ValidHTTPRouteMatchType(route.MatchType) {
			return false, errs.Detail(BackendGroupError, "unsupported HTTP route match type %q | 不支持的 HTTP 路由匹配类型 %q", route.MatchType, route.MatchType)
		}
		route.MatchName = strings.TrimSpace(route.MatchName)
		if (route.MatchType == HTTPRouteHeader || route.MatchType == HTTPRouteQuery) && route.MatchName == "" {
			return false, errs.Detail(BackendGroupError, "HTTP route %s requires a header or query name | HTTP 路由 %s 需要请求头或查询参数名", route.ID, route.ID)
		}
		if len([]rune(route.MatchName)) > MaxHTTPRouteMatchNameLen || containsControlRune(route.MatchName) {
			return false, errs.Detail(BackendGroupError, "HTTP route %s match name is invalid | HTTP 路由 %s 匹配名称非法", route.ID, route.ID)
		}
		route.MatchPattern = strings.TrimSpace(route.MatchPattern)
		if route.MatchPattern == "" {
			return false, errs.Detail(BackendGroupError, "HTTP route %s pattern is required | HTTP 路由 %s 匹配模式不能为空", route.ID, route.ID)
		}
		if len([]rune(route.MatchPattern)) > MaxHTTPRoutePatternLen || containsControlRune(route.MatchPattern) {
			return false, errs.Detail(BackendGroupError, "HTTP route %s pattern is too long or contains control characters | HTTP 路由 %s 匹配模式过长或包含控制字符", route.ID, route.ID)
		}
		if _, err := regexpx.Compile(route.MatchPattern); err != nil {
			return false, errs.WrapDetail(err, BackendGroupError, "HTTP route %s pattern | HTTP 路由 %s 匹配模式", route.ID, route.ID)
		}
		if route.Priority < 0 || route.Priority > MaxAccessPriority {
			return false, errs.Detail(BackendGroupError, "HTTP route %s priority must be 0-%d | HTTP 路由 %s 优先级必须为 0-%d", route.ID, MaxAccessPriority, route.ID, MaxAccessPriority)
		}
		if len(route.BackendIDs) == 0 {
			if len(route.BackendIndexes) > 0 {
				for _, index := range route.BackendIndexes {
					if index < 0 || index >= len(rule.Backends) {
						return false, errs.Detail(BackendGroupError, "HTTP route %s backend index %d is out of range | HTTP 路由 %s 后端索引 %d 越界", route.ID, index, route.ID, index)
					}
					route.BackendIDs = append(route.BackendIDs, rule.Backends[index].ID)
				}
			} else {
				for _, backend := range rule.Backends {
					route.BackendIDs = append(route.BackendIDs, backend.ID)
				}
			}
		}
		route.BackendIndexes = nil
		normalizedIDs := make([]string, 0, len(route.BackendIDs))
		seenBackends := make(map[string]struct{}, len(route.BackendIDs))
		for _, rawID := range route.BackendIDs {
			backendID := strings.TrimSpace(rawID)
			if _, ok := seenIDs[backendID]; !ok {
				return false, errs.Detail(BackendGroupError, "HTTP route %s references unknown backend %q | HTTP 路由 %s 引用了未知后端 %q", route.ID, backendID, route.ID, backendID)
			}
			if _, duplicate := seenBackends[backendID]; duplicate {
				return false, errs.Detail(BackendGroupError, "HTTP route %s repeats backend %q | HTTP 路由 %s 重复后端 %q", route.ID, backendID, route.ID, backendID)
			}
			seenBackends[backendID] = struct{}{}
			normalizedIDs = append(normalizedIDs, backendID)
		}
		route.BackendIDs = normalizedIDs
	}
	return true, nil
}

// normalizeHealthCheck validates and defaults a health policy.
// normalizeHealthCheck 校验并填充健康策略默认值。
func normalizeHealthCheck(check *HealthCheck, l7 bool) error {
	check.Type = NormalizeHealthCheckType(check.Type)
	if !l7 && check.Type != HealthCheckTCP {
		return errs.Detail(BackendGroupError, "L4 health checks must use tcp | 四层健康检查必须使用 tcp")
	}
	switch check.Type {
	case HealthCheckTCP, HealthCheckHTTP, HealthCheckHTTPS:
	default:
		return errs.Detail(BackendGroupError, "unsupported health check type %q | 不支持的健康检查类型 %q", check.Type, check.Type)
	}
	if check.IntervalSeconds == 0 {
		check.IntervalSeconds = 10
	}
	if check.TimeoutSeconds == 0 {
		check.TimeoutSeconds = 3
	}
	if check.FailThreshold == 0 {
		check.FailThreshold = 3
	}
	if check.RiseThreshold == 0 {
		check.RiseThreshold = 2
	}
	if check.IntervalSeconds < 1 || check.IntervalSeconds > 3600 {
		return errs.Detail(BackendGroupError, "health interval must be 1-3600 seconds | 健康检查间隔必须为 1-3600 秒")
	}
	if check.TimeoutSeconds < 1 || check.TimeoutSeconds > 60 {
		return errs.Detail(BackendGroupError, "health timeout must be 1-60 seconds | 健康检查超时必须为 1-60 秒")
	}
	if check.FailThreshold < 1 || check.FailThreshold > 100 || check.RiseThreshold < 1 || check.RiseThreshold > 100 {
		return errs.Detail(BackendGroupError, "health thresholds must be 1-100 | 健康检查阈值必须为 1-100")
	}
	if check.Type == HealthCheckHTTP || check.Type == HealthCheckHTTPS {
		check.Path = strings.TrimSpace(check.Path)
		if check.Path == "" {
			check.Path = "/"
		}
		if !strings.HasPrefix(check.Path, "/") || len([]rune(check.Path)) > 1024 || containsControlRune(check.Path) {
			return errs.Detail(BackendGroupError, "health path must start with / and contain no control characters | 健康检查路径必须以 / 开头且不能包含控制字符")
		}
		check.Host = strings.TrimSpace(check.Host)
		if len(check.Host) > 255 || containsControlRune(check.Host) || strings.ContainsAny(check.Host, " \t/\\") {
			return errs.Detail(BackendGroupError, "health host header is invalid | 健康检查 Host 头非法")
		}
		check.Method = strings.ToUpper(strings.TrimSpace(check.Method))
		if check.Method == "" {
			check.Method = "HEAD"
		}
		switch check.Method {
		case "HEAD", "GET":
		default:
			return errs.Detail(BackendGroupError, "health method must be HEAD or GET | 健康检查方法必须为 HEAD 或 GET")
		}
		if len(check.ExpectedStatus) == 0 {
			check.ExpectedStatus = []int{200}
		}
		for _, status := range check.ExpectedStatus {
			if status < 100 || status > 599 {
				return errs.Detail(BackendGroupError, "health expected status must be 100-599 | 健康检查期望状态码必须为 100-599")
			}
		}
	} else {
		check.Path = ""
		check.Method = ""
		check.Host = ""
		check.ExpectedStatus = nil
	}
	return nil
}

// containsControlRune reports whether text contains control characters.
// containsControlRune 报告文本是否包含控制字符。
func containsControlRune(text string) bool {
	for _, r := range text {
		if unicode.IsControl(r) {
			return true
		}
	}
	return false
}

// itoa formats a non-negative int without importing strconv in hot validation.
// itoa 在不引入 strconv 的情况下格式化非负整数。
func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	var buffer [20]byte
	position := len(buffer)
	for value > 0 {
		position--
		buffer[position] = byte('0' + value%10)
		value /= 10
	}
	return string(buffer[position:])
}

// ClearRuntimeBackends clears live-only backend state; group configuration is persisted.
// ClearRuntimeBackends 清理仅运行期后端状态；群组配置会被持久化。
func ClearRuntimeBackends(_ *ForwardRule) {
	// Backend health is stored outside ForwardRule. | 后端健康状态存放于 ForwardRule 之外。
}
