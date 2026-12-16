// Package access evaluates ordered external access rules for forwarded and
// management traffic: IP, subnet, domain, GEO country, and regex matchers.
// It does not persist rules or terminate network connections.
// Package access 为转发与管理流量求值有序外部访问规则：IP、子网、域名、GEO 国家与正则匹配。
// 它不持久化规则，也不终止网络连接。
package access

import (
	"net"
	"net/http"
	"net/netip"
	"os"
	"sort"
	"strings"
	"sync"
	"sync/atomic"

	"github.com/shibingli/ydx/errs"
	"github.com/shibingli/ydx/json"
	"github.com/shibingli/ydx/log"
	"github.com/shibingli/ydx/regexpx"

	"github.com/shibingli/go-port-forward/internal/models"
)

// Access errors.
// 访问控制错误。
var (
	// ErrGeoData indicates geo files could not be loaded. | ErrGeoData 表示 GEO 文件无法加载。
	ErrGeoData = errs.New("load geo database failed | 加载 GEO 数据库失败")
	// ErrInvalidTrustedProxy indicates an invalid trusted proxy CIDR. | ErrInvalidTrustedProxy 表示无效的可信代理 CIDR。
	ErrInvalidTrustedProxy = errs.New("invalid trusted proxy CIDR | 无效的可信代理 CIDR")
)

// Options configures a Controller.
// Options 配置 Controller。
type Options struct {
	// Logger records evaluation errors. | Logger 记录求值错误。
	Logger *log.Logger
	// GeoFiles lists JSON files mapping country codes to CIDR lists. | GeoFiles 列出国家代码到 CIDR 列表的 JSON 文件。
	GeoFiles []string
	// TrustedProxies lists CIDRs whose forwarded client headers are trusted. | TrustedProxies 列出可信代理 CIDR。
	TrustedProxies []string
	// DefaultAction is allow or deny when no rule matches. | DefaultAction 是无规则命中时的 allow 或 deny。
	DefaultAction string
	// Enabled turns evaluation on. | Enabled 开启求值。
	Enabled bool
}

// RequestInfo is the normalized request data used by access rules.
// RequestInfo 是访问规则使用的归一化请求数据。
type RequestInfo struct {
	// ClientIP is the resolved client address. | ClientIP 是解析后的客户端地址。
	ClientIP netip.Addr
	// Host is the HTTP Host header without port. | Host 是不含端口的 HTTP Host 头。
	Host string
	// Path is the HTTP request path. | Path 是 HTTP 请求路径。
	Path string
	// UserAgent is the User-Agent header. | UserAgent 是 User-Agent 头。
	UserAgent string
	// Method is the HTTP method. | Method 是 HTTP 方法。
	Method string
	// IsHTTP reports whether HTTP fields are populated. | IsHTTP 表示 HTTP 字段是否可用。
	IsHTTP bool
}

// Decision is the outcome of one access evaluation.
// Decision 是一次访问求值的结果。
type Decision struct {
	// Err is a fail-closed evaluation error. | Err 是失败关闭的求值错误。
	Err error
	// RuleID is the matched rule ID. | RuleID 是命中的规则 ID。
	RuleID string
	// RuleName is the matched rule name. | RuleName 是命中的规则名称。
	RuleName string
	// Reason is a bilingual explanation for logs. | Reason 是用于日志的双语说明。
	Reason string
	// Allowed reports whether the request may proceed. | Allowed 表示请求是否可继续。
	Allowed bool
	// Matched reports whether a rule matched. | Matched 表示是否有规则命中。
	Matched bool
}

// compiledRule is one enabled access rule in evaluation order.
// compiledRule 是求值顺序中的一条启用访问规则。
type compiledRule struct {
	// model is the persisted rule. | model 是持久化规则。
	model models.AccessRule
	// addr is the parsed single address for ip rules. | addr 是 ip 规则解析后的单地址。
	addr netip.Addr
	// prefix is the parsed prefix for subnet rules. | prefix 是 subnet 规则解析后的前缀。
	prefix netip.Prefix
	// domain is the lower-case domain for domain rules. | domain 是 domain 规则的小写域名。
	domain string
	// wildcard reports whether the domain rule matches subdomains only. | wildcard 表示域名规则是否仅匹配子域。
	wildcard bool
	// geoCountry is the upper-case country code for geo rules. | geoCountry 是 geo 规则的大写国家代码。
	geoCountry string
	// pattern is the compiled regex for regex rules. | pattern 是 regex 规则编译后的正则。
	pattern *regexpx.Regexp
}

// geoIndex maps CIDRs to country codes with prefix-length lookup.
// geoIndex 以 CIDR 映射国家代码，并按前缀长度查找。
type geoIndex struct {
	// byPrefix maps masked prefixes to country codes. | byPrefix 把掩码后的前缀映射到国家代码。
	byPrefix map[netip.Prefix]string
	// lengths lists present prefix lengths from longest to shortest. | lengths 从长到短列出存在的前缀长度。
	lengths []int
}

// lookup returns the most specific country for addr.
// lookup 返回 addr 最具体的国家代码。
func (g *geoIndex) lookup(addr netip.Addr) (string, bool) {
	if g == nil || !addr.IsValid() {
		return "", false
	}
	addr = addr.Unmap()
	for _, bits := range g.lengths {
		if bits > addr.BitLen() {
			continue
		}
		prefix, err := addr.Prefix(bits)
		if err != nil {
			continue
		}
		if country, ok := g.byPrefix[prefix]; ok {
			return country, true
		}
	}
	return "", false
}

// Controller evaluates access rules against a stable immutable snapshot.
// Controller 对稳定不可变快照求值访问规则。
type Controller struct {
	// logger records evaluation errors. | logger 记录求值错误。
	logger *log.Logger
	// geo is the loaded GEO index. | geo 是已加载的 GEO 索引。
	geo *geoIndex
	// generation increments on every installed snapshot so long-lived sessions can
	// detect rule changes without evaluating every packet.
	// generation 在每次安装快照时递增，使长连接/会话无需逐包求值即可发现规则变化。
	generation atomic.Uint64
	// mu guards the fields below. | mu 保护以下字段。
	mu sync.RWMutex
	// rules is the ordered compiled rule snapshot. | rules 是有序编译规则快照。
	rules []compiledRule
	// trusted is the trusted proxy prefix list. | trusted 是可信代理前缀列表。
	trusted []netip.Prefix
	// defaultAllow is the no-match decision. | defaultAllow 是无命中决定。
	defaultAllow bool
	// enabled reports whether evaluation is active. | enabled 表示求值是否启用。
	enabled bool
	// geoConfigured reports whether any geo rule exists. | geoConfigured 表示是否存在 geo 规则。
	geoConfigured bool
}

// New builds a Controller and loads geo data.
// New 构建 Controller 并加载 GEO 数据。
func New(opts Options) (*Controller, error) {
	controller := &Controller{
		logger:       opts.Logger,
		defaultAllow: strings.ToLower(strings.TrimSpace(opts.DefaultAction)) != string(models.AccessDeny),
		enabled:      opts.Enabled,
	}
	if len(opts.GeoFiles) > 0 {
		index, err := loadGeoFiles(opts.GeoFiles)
		if err != nil {
			return nil, err
		}
		controller.geo = index
	}
	for _, raw := range opts.TrustedProxies {
		prefix, err := netip.ParsePrefix(strings.TrimSpace(raw))
		if err != nil {
			return nil, errs.WrapDetail(err, ErrInvalidTrustedProxy, "%q | %q", raw, raw)
		}
		controller.trusted = append(controller.trusted, prefix.Masked())
	}
	return controller, nil
}

// Enabled reports whether access control is active.
// Enabled 报告访问控制是否启用。
func (c *Controller) Enabled() bool {
	if c == nil {
		return false
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.enabled
}

// Validate compiles a prospective rule set without installing it.
// Validate 编译候选规则集但不安装。
func (c *Controller) Validate(rules []*models.AccessRule) error {
	_, _, err := c.compile(rules)
	return err
}

// Replace compiles and installs a new ordered rule snapshot.
// Replace 编译并安装新的有序规则快照。
func (c *Controller) Replace(rules []*models.AccessRule) error {
	compiled, geoConfigured, err := c.compile(rules)
	if err != nil {
		return err
	}
	c.mu.Lock()
	c.rules = compiled
	c.geoConfigured = geoConfigured
	c.mu.Unlock()
	c.generation.Add(1)
	return nil
}

// Generation returns the current snapshot generation.
// Generation 返回当前快照代数。
func (c *Controller) Generation() uint64 {
	if c == nil {
		return 0
	}
	return c.generation.Load()
}

// compile turns access rules into immutable matchers.
// It refuses enabled GEO rules when no usable GEO prefixes were loaded.
// compile 把访问规则编译为不可变匹配器。
// 没有可用 GEO 前缀时，它拒绝启用中的 GEO 规则。
func (c *Controller) compile(rules []*models.AccessRule) ([]compiledRule, bool, error) {
	compiled := make([]compiledRule, 0, len(rules))
	geoConfigured := false
	for _, rule := range rules {
		if rule == nil || !rule.Enabled {
			continue
		}
		item := compiledRule{model: *rule}
		switch rule.Type {
		case models.AccessTypeIP:
			addr, err := netip.ParseAddr(rule.Value)
			if err != nil {
				return nil, false, errs.WrapDetail(err, models.ErrInvalidAccessRule, "rule %s | 规则 %s", rule.ID, rule.ID)
			}
			item.addr = addr
		case models.AccessTypeSubnet:
			prefix, err := netip.ParsePrefix(rule.Value)
			if err != nil {
				return nil, false, errs.WrapDetail(err, models.ErrInvalidAccessRule, "rule %s | 规则 %s", rule.ID, rule.ID)
			}
			if prefix.Addr().Is4In6() {
				// Normalize ::ffff:a.b.c.d/n to IPv4 so deny rules cannot be bypassed
				// by clients appearing as both mapped and unmapped addresses.
				// 把 ::ffff:a.b.c.d/n 归一化为 IPv4，避免客户端以映射/非映射地址绕过拦截规则。
				if prefix.Bits() < 96 {
					return nil, false, errs.Detail(models.ErrInvalidAccessRule, "rule %s | 规则 %s", rule.ID, rule.ID)
				}
				prefix = netip.PrefixFrom(prefix.Addr().Unmap(), prefix.Bits()-96)
			}
			item.prefix = prefix.Masked()
		case models.AccessTypeDomain:
			value := strings.ToLower(strings.TrimSpace(rule.Value))
			if strings.HasPrefix(value, "*.") {
				item.wildcard = true
				value = value[2:]
			}
			item.domain = value
		case models.AccessTypeGeo:
			item.geoCountry = strings.ToUpper(strings.TrimSpace(rule.Value))
			geoConfigured = true
		case models.AccessTypeRegex:
			pattern, err := regexpx.Compile(rule.Value)
			if err != nil {
				return nil, false, errs.WrapDetail(err, models.ErrInvalidAccessRule, "rule %s | 规则 %s", rule.ID, rule.ID)
			}
			item.pattern = pattern
		default:
			return nil, false, errs.Detail(models.ErrInvalidAccessRule, "rule %s | 规则 %s", rule.ID, rule.ID)
		}
		compiled = append(compiled, item)
	}
	if geoConfigured && (c.geo == nil || len(c.geo.byPrefix) == 0) {
		return nil, false, errs.Detail(ErrGeoData, "geo rules require a non-empty geo database | GEO 规则要求非空 GEO 数据库")
	}
	return compiled, geoConfigured, nil
}

// Evaluate evaluates one request against the current rule snapshot.
// Evaluate 对当前规则快照求值一次请求。
func (c *Controller) Evaluate(info RequestInfo) Decision {
	if c == nil {
		return Decision{Allowed: true}
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	if !c.enabled {
		return Decision{Allowed: true}
	}
	for i := range c.rules {
		rule := &c.rules[i]
		matched, evalErr := c.match(rule, info)
		if evalErr != nil {
			return Decision{Allowed: false, Matched: false, Err: evalErr, Reason: evalErr.Error()}
		}
		if !matched {
			continue
		}
		return Decision{
			Allowed:  rule.model.Action == models.AccessAllow,
			Matched:  true,
			RuleID:   rule.model.ID,
			RuleName: rule.model.Name,
			Reason:   rule.model.Name + " (" + string(rule.model.Action) + ")",
		}
	}
	return Decision{Allowed: c.defaultAllow}
}

// AllowIP evaluates a raw TCP/UDP client address.
// AllowIP 对原始 TCP/UDP 客户端地址求值。
func (c *Controller) AllowIP(addr netip.Addr) Decision {
	return c.Evaluate(RequestInfo{ClientIP: addr})
}

// EvaluateRequest evaluates one HTTP request using trusted proxy resolution.
// EvaluateRequest 使用可信代理解析对一次 HTTP 请求求值。
func (c *Controller) EvaluateRequest(r *http.Request) Decision {
	if c == nil || r == nil {
		return Decision{Allowed: true}
	}
	return c.Evaluate(RequestInfo{
		ClientIP:  c.ClientIP(r),
		Host:      normalizeHostHeader(r.Host),
		Path:      r.URL.Path,
		UserAgent: r.UserAgent(),
		Method:    r.Method,
		IsHTTP:    true,
	})
}

// ClientIP resolves the client IP, trusting proxy headers only from configured proxies.
// ClientIP 解析客户端 IP，仅信任已配置代理转发的头。
func (c *Controller) ClientIP(r *http.Request) netip.Addr {
	if r == nil {
		return netip.Addr{}
	}
	peer := parseRemoteAddr(r.RemoteAddr)
	if c == nil || !c.trustedHost(peer) {
		return peer
	}
	var forwarded []string
	for _, header := range r.Header.Values("X-Forwarded-For") {
		for _, part := range strings.Split(header, ",") {
			if part = strings.TrimSpace(part); part != "" {
				forwarded = append(forwarded, part)
			}
		}
	}
	// Rightmost untrusted hop is the closest verifiable client. | 最右侧非可信跳点是最接近的可验证客户端。
	for i := len(forwarded) - 1; i >= 0; i-- {
		addr, err := netip.ParseAddr(forwarded[i])
		if err != nil {
			continue
		}
		if !c.trustedHost(addr) {
			return addr
		}
	}
	if real := strings.TrimSpace(r.Header.Get("X-Real-Ip")); real != "" {
		if addr, err := netip.ParseAddr(real); err == nil {
			return addr
		}
	}
	return peer
}

// trustedHost reports whether addr is a configured trusted proxy.
// trustedHost 报告 addr 是否为已配置的可信代理。
func (c *Controller) trustedHost(addr netip.Addr) bool {
	if c == nil || !addr.IsValid() {
		return false
	}
	for _, prefix := range c.trusted {
		if prefix.Contains(addr) {
			return true
		}
	}
	return false
}

// Middleware guards an http.Handler with the current access snapshot.
// Middleware 使用当前访问快照保护 http.Handler。
func (c *Controller) Middleware(next http.Handler) http.Handler {
	if c == nil || !c.Enabled() {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		decision := c.EvaluateRequest(r)
		if decision.Err != nil {
			if c.logger != nil {
				c.logger.Error("access control evaluation failed | 访问控制求值失败",
					log.Str("client_ip", c.ClientIP(r).String()),
					log.Err(decision.Err),
				)
			}
			http.Error(w, "service unavailable | 服务暂不可用", http.StatusServiceUnavailable)
			return
		}
		if !decision.Allowed {
			if c.logger != nil {
				c.logger.Info("access denied | 访问已拒绝",
					log.Str("client_ip", c.ClientIP(r).String()),
					log.Str("host", normalizeHostHeader(r.Host)),
					log.Str("path", r.URL.Path),
					log.Str("rule_id", decision.RuleID),
				)
			}
			http.Error(w, "forbidden | 禁止访问", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// Status returns a display-friendly snapshot for the API.
// Status 返回供 API 展示的快照。
func (c *Controller) Status() Status {
	if c == nil {
		return Status{DefaultAction: models.AccessAllow}
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	countries := make([]string, 0)
	if c.geo != nil {
		seen := make(map[string]struct{}, len(c.geo.byPrefix))
		for _, country := range c.geo.byPrefix {
			if _, ok := seen[country]; !ok {
				seen[country] = struct{}{}
				countries = append(countries, country)
			}
		}
	}
	sort.Strings(countries)
	action := models.AccessDeny
	if c.defaultAllow {
		action = models.AccessAllow
	}
	return Status{
		Enabled:       c.enabled,
		DefaultAction: action,
		RuleCount:     len(c.rules),
		GeoCountries:  countries,
		GeoConfigured: c.geoConfigured,
		GeoLoaded:     c.geo != nil,
	}
}

// Status is the access control status payload.
// Status 是访问控制状态载荷。
type Status struct {
	// DefaultAction is the no-match decision. | DefaultAction 是无命中决定。
	DefaultAction models.AccessAction `json:"default_action"`
	// GeoCountries lists loaded country codes. | GeoCountries 列出已加载国家代码。
	GeoCountries []string `json:"geo_countries,omitempty"`
	// RuleCount is the number of compiled enabled rules. | RuleCount 是已编译启用规则数。
	RuleCount int `json:"rule_count"`
	// Enabled reports whether access control is active. | Enabled 表示访问控制是否启用。
	Enabled bool `json:"enabled"`
	// GeoConfigured reports whether a geo rule exists. | GeoConfigured 表示是否存在 geo 规则。
	GeoConfigured bool `json:"geo_configured"`
	// GeoLoaded reports whether geo data is available. | GeoLoaded 表示 GEO 数据是否可用。
	GeoLoaded bool `json:"geo_loaded"`
}

// match evaluates one compiled rule.
// match 求值一条编译规则。
func (c *Controller) match(rule *compiledRule, info RequestInfo) (bool, error) {
	switch rule.model.Type {
	case models.AccessTypeIP:
		return info.ClientIP.IsValid() && info.ClientIP.Unmap() == rule.addr.Unmap(), nil
	case models.AccessTypeSubnet:
		return info.ClientIP.IsValid() && rule.prefix.Contains(info.ClientIP.Unmap()), nil
	case models.AccessTypeGeo:
		if !info.ClientIP.IsValid() {
			return false, nil
		}
		if c.geo == nil {
			return false, errs.Detail(models.ErrGeoUnavailable, "geo rule %s has no data | GEO 规则 %s 缺少数据", rule.model.ID, rule.model.ID)
		}
		country, ok := c.geo.lookup(info.ClientIP)
		return ok && country == rule.geoCountry, nil
	case models.AccessTypeDomain:
		if !info.IsHTTP || info.Host == "" {
			return false, nil
		}
		return matchDomain(info.Host, rule.domain, rule.wildcard), nil
	case models.AccessTypeRegex:
		value, ok := regexFieldValue(rule.model.Field, info)
		if !ok {
			return false, nil
		}
		return rule.pattern.MatchString(value), nil
	default:
		return false, nil
	}
}

// matchDomain matches an exact host or a subdomain-only wildcard.
// matchDomain 匹配精确主机或仅子域通配。
func matchDomain(host, domain string, wildcard bool) bool {
	if host == domain {
		return !wildcard
	}
	return wildcard && strings.HasSuffix(host, "."+domain)
}

// regexFieldValue returns the selected regex field value.
// regexFieldValue 返回选定的正则字段值。
func regexFieldValue(field models.AccessField, info RequestInfo) (string, bool) {
	switch field {
	case models.FieldIP:
		if !info.ClientIP.IsValid() {
			return "", false
		}
		return info.ClientIP.String(), true
	case models.FieldHost:
		return info.Host, info.IsHTTP
	case models.FieldPath:
		return info.Path, info.IsHTTP
	case models.FieldUserAgent:
		return info.UserAgent, info.IsHTTP
	case models.FieldMethod:
		return info.Method, info.IsHTTP
	default:
		return "", false
	}
}

// normalizeHostHeader strips the port and trailing dot from a Host header.
// normalizeHostHeader 去除 Host 头中的端口与末尾点号。
func normalizeHostHeader(host string) string {
	host = strings.TrimSpace(strings.ToLower(host))
	if host == "" {
		return ""
	}
	if parsed, err := netip.ParseAddrPort(host); err == nil {
		return parsed.Addr().String()
	}
	if strings.HasPrefix(host, "[") {
		if end := strings.IndexByte(host, ']'); end > 0 {
			return strings.Trim(host[1:end], " ")
		}
	}
	if colon := strings.LastIndexByte(host, ':'); colon > 0 {
		host = host[:colon]
	}
	return strings.TrimSuffix(host, ".")
}

// parseRemoteAddr extracts the IP from a host:port address.
// parseRemoteAddr 从 host:port 地址提取 IP。
func parseRemoteAddr(remote string) netip.Addr {
	remote = strings.TrimSpace(remote)
	if remote == "" {
		return netip.Addr{}
	}
	if addrPort, err := netip.ParseAddrPort(remote); err == nil {
		return addrPort.Addr()
	}
	if host, _, err := net.SplitHostPort(remote); err == nil {
		if addr, parseErr := netip.ParseAddr(host); parseErr == nil {
			return addr
		}
	}
	if addr, err := netip.ParseAddr(remote); err == nil {
		return addr
	}
	return netip.Addr{}
}

// loadGeoFiles loads country-to-CIDR JSON files.
// loadGeoFiles 加载国家到 CIDR 的 JSON 文件。
func loadGeoFiles(paths []string) (*geoIndex, error) {
	byPrefix := make(map[netip.Prefix]string)
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, errs.WrapDetail(err, ErrGeoData, "%s | %s", path, path)
		}
		var countries map[string][]string
		if err := json.Unmarshal(data, &countries); err != nil {
			return nil, errs.WrapDetail(err, ErrGeoData, "decode %s | 解码 %s 失败", path, path)
		}
		for country, prefixes := range countries {
			country = strings.ToUpper(strings.TrimSpace(country))
			if len(country) != 2 {
				continue
			}
			for _, raw := range prefixes {
				prefix, parseErr := netip.ParsePrefix(strings.TrimSpace(raw))
				if parseErr != nil {
					continue
				}
				byPrefix[prefix.Masked()] = country
			}
		}
	}
	if len(byPrefix) == 0 {
		// An empty index would silently disable every GEO deny rule. | 空索引会静默使所有 GEO 拦截规则失效。
		return nil, errs.Detail(ErrGeoData, "geo files contain no valid prefix | GEO 文件不包含有效前缀")
	}
	lengthSet := make(map[int]struct{}, 8)
	for prefix := range byPrefix {
		lengthSet[prefix.Bits()] = struct{}{}
	}
	lengths := make([]int, 0, len(lengthSet))
	for bits := range lengthSet {
		lengths = append(lengths, bits)
	}
	// Longest prefix first so the most specific country wins. | 最长前缀优先，使最具体的国家胜出。
	sort.Sort(sort.Reverse(sort.IntSlice(lengths)))
	return &geoIndex{byPrefix: byPrefix, lengths: lengths}, nil
}
