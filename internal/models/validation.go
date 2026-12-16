package models

import (
	"net/netip"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/shibingli/ydx/errs"
	"github.com/shibingli/ydx/regexpx"
)

// Validation and lookup errors.
// 校验与查找错误。
var (
	// ErrValidation indicates invalid rule input. | ErrValidation 表示无效的规则输入。
	ErrValidation = errs.New("invalid forwarding rule | 无效的转发规则")
	// ErrRuleNotFound indicates the rule does not exist. | ErrRuleNotFound 表示规则不存在。
	ErrRuleNotFound = errs.New("forwarding rule not found | 转发规则不存在")
	// ErrPortConflict indicates overlapping listen endpoints. | ErrPortConflict 表示监听端点重叠。
	ErrPortConflict = errs.New("listen endpoint conflict | 监听端点冲突")
	// ErrLoop indicates a rule that forwards to its own listen endpoint. | ErrLoop 表示规则转发到自身监听端点。
	ErrLoop = errs.New("forwarding rule would create a loop | 转发规则会形成环回")
)

const (
	// MaxNameLen is the maximum rule name length in runes. | MaxNameLen 是规则名称最大字符数。
	MaxNameLen = 64
	// MaxCommentLen is the maximum comment length in runes. | MaxCommentLen 是备注最大字符数。
	MaxCommentLen = 256
	// MaxHostLen is the maximum host name length in bytes. | MaxHostLen 是主机名最大字节数。
	MaxHostLen = 253
)

// hostnamePattern validates RFC 1123 host names.
// hostnamePattern 校验 RFC 1123 主机名。
var hostnamePattern = regexpx.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?)*$`)

// NormalizeProtocol lowercases and trims a protocol value.
// NormalizeProtocol 将协议值转为小写并去除空白。
func NormalizeProtocol(p Protocol) Protocol {
	return Protocol(strings.ToLower(strings.TrimSpace(string(p))))
}

// ValidProtocol reports whether p is tcp, udp, or both.
// ValidProtocol 报告 p 是否为 tcp、udp 或 both。
func ValidProtocol(p Protocol) bool {
	switch NormalizeProtocol(p) {
	case ProtocolTCP, ProtocolUDP, ProtocolBoth, ProtocolHTTP, ProtocolHTTPS:
		return true
	default:
		return false
	}
}

// IsL7Protocol reports whether p is HTTP or HTTPS forwarding.
// IsL7Protocol 报告 p 是否为 HTTP 或 HTTPS 转发。
func IsL7Protocol(p Protocol) bool {
	p = NormalizeProtocol(p)
	return p == ProtocolHTTP || p == ProtocolHTTPS
}

// transportOf maps a selection to its TCP/UDP transport membership.
// transportOf 把协议选择映射到 TCP/UDP 传输层成员关系。
func transportOf(p Protocol) (tcp, udp bool) {
	switch NormalizeProtocol(p) {
	case ProtocolTCP, ProtocolHTTP, ProtocolHTTPS:
		return true, false
	case ProtocolUDP:
		return false, true
	case ProtocolBoth:
		return true, true
	default:
		return false, false
	}
}

// ProtocolsOverlap reports whether two protocol selections share a transport.
// ProtocolsOverlap 报告两个协议选择是否共享传输层。
func ProtocolsOverlap(a, b Protocol) bool {
	aTCP, aUDP := transportOf(a)
	bTCP, bUDP := transportOf(b)
	return (aTCP && bTCP) || (aUDP && bUDP)
}

// IncludesProtocol reports whether selection includes transport.
// IncludesProtocol 报告协议选择是否包含指定传输层。
func IncludesProtocol(selection, transport Protocol) bool {
	selectionTCP, selectionUDP := transportOf(selection)
	switch NormalizeProtocol(transport) {
	case ProtocolTCP:
		return selectionTCP
	case ProtocolUDP:
		return selectionUDP
	default:
		return false
	}
}

// NormalizeListenAddr normalizes a bind address.
// NormalizeListenAddr 归一化绑定地址。
//
// An empty value, "*", or "0.0.0.0" means all IPv4 interfaces; "::" means all IPv6
// interfaces. Brackets around IPv6 literals are removed.
// 空值、"*" 或 "0.0.0.0" 表示所有 IPv4 接口；"::" 表示所有 IPv6 接口。IPv6 字面量两侧
// 的方括号会被移除。
func NormalizeListenAddr(addr string) (string, error) {
	return normalizeHost(addr, true)
}

// NormalizeTargetAddr normalizes an upstream address.
// NormalizeTargetAddr 归一化上游地址。
func NormalizeTargetAddr(addr string) (string, error) {
	host, err := normalizeHost(addr, false)
	if err != nil {
		return "", err
	}
	if isUnspecifiedHost(host) {
		return "", validationError("target address must not be unspecified | 目标地址不能为未指定地址")
	}
	return host, nil
}

// normalizeHost validates and canonicalizes a host or IP literal.
// normalizeHost 校验并规范化主机或 IP 字面量。
func normalizeHost(raw string, allowWildcard bool) (string, error) {
	addr := strings.TrimSpace(raw)
	if addr == "" {
		if allowWildcard {
			return "0.0.0.0", nil
		}
		return "", validationError("address is required | 地址不能为空")
	}
	if addr == "*" {
		if allowWildcard {
			return "0.0.0.0", nil
		}
		return "", validationError("wildcard address is not allowed | 不允许通配地址")
	}
	// Accept bracketed IPv6 literals such as "[::1]". | 接受 "[::1]" 这类带方括号的 IPv6 字面量。
	if len(addr) >= 2 && addr[0] == '[' && addr[len(addr)-1] == ']' {
		addr = addr[1 : len(addr)-1]
	}
	if addr == "" || len(addr) > MaxHostLen {
		return "", validationError("address length is out of range | 地址长度超出范围")
	}
	for _, r := range addr {
		if unicode.IsControl(r) || unicode.IsSpace(r) {
			return "", validationError("address contains whitespace or control characters | 地址包含空白或控制字符")
		}
	}
	if strings.ContainsAny(addr, "/\\") {
		return "", validationError("address must not contain path separators | 地址不能包含路径分隔符")
	}
	if ip, err := netip.ParseAddr(addr); err == nil {
		return ip.String(), nil
	}
	if !hostnamePattern.MatchString(addr) {
		return "", validationError("address %q is not a valid IP or host name | 地址 %q 不是有效的 IP 或主机名", raw, raw)
	}
	return strings.ToLower(addr), nil
}

// isUnspecifiedHost reports whether host is a wildcard/unspecified address.
// isUnspecifiedHost 报告 host 是否为通配/未指定地址。
func isUnspecifiedHost(host string) bool {
	if host == "0.0.0.0" || host == "::" {
		return true
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.IsUnspecified()
	}
	return false
}

// isLoopbackHost reports whether host names this machine.
// isLoopbackHost 报告 host 是否指向本机。
func isLoopbackHost(host string) bool {
	if strings.EqualFold(host, "localhost") {
		return true
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		return ip.IsLoopback()
	}
	return false
}

// ValidateCreateRuleRequest normalizes and validates a create request.
// ValidateCreateRuleRequest 归一化并校验创建请求。
func ValidateCreateRuleRequest(req *CreateRuleRequest) error {
	if req == nil {
		return validationError("request is required | 请求不能为空")
	}
	req.Name = strings.TrimSpace(req.Name)
	req.Comment = strings.TrimSpace(req.Comment)
	req.Protocol = NormalizeProtocol(req.Protocol)
	if req.Protocol == "" {
		req.Protocol = ProtocolTCP
	}
	listenAddr, err := NormalizeListenAddr(req.ListenAddr)
	if err != nil {
		return err
	}
	req.ListenAddr = listenAddr
	groupRule := ForwardRule{
		Protocol:    req.Protocol,
		Backends:    req.Backends,
		LoadBalance: req.LoadBalance,
		HealthCheck: req.HealthCheck,
		HTTPRoutes:  req.HTTPRoutes,
	}
	isGroup, err := NormalizeAndValidateGroup(&groupRule)
	if err != nil {
		return err
	}
	req.Backends = groupRule.Backends
	req.LoadBalance = groupRule.LoadBalance
	req.HealthCheck = groupRule.HealthCheck
	req.HTTPRoutes = groupRule.HTTPRoutes
	if isGroup {
		// Group members supply the targets. | 群组成员提供目标。
		req.TargetAddr = ""
		req.TargetPort = 0
	} else {
		targetAddr, targetErr := NormalizeTargetAddr(req.TargetAddr)
		if targetErr != nil {
			return targetErr
		}
		req.TargetAddr = targetAddr
		if IsL7Protocol(req.Protocol) && strings.Contains(targetAddr, "%") {
			// net/url cannot encode an IPv6 zone in a URL authority. | net/url 无法在 URL authority 中编码 IPv6 zone。
			return validationError("HTTP/HTTPS target must not contain an IPv6 zone | HTTP/HTTPS 目标不能包含 IPv6 区域标识")
		}
	}

	if err := validateName(req.Name); err != nil {
		return err
	}
	if err := validateComment(req.Comment); err != nil {
		return err
	}
	if req.ListenPort != 0 {
		if err := validatePort("listen_port", req.ListenPort); err != nil {
			return err
		}
	}
	if !isGroup {
		if err := validatePort("target_port", req.TargetPort); err != nil {
			return err
		}
	}
	if !ValidProtocol(req.Protocol) {
		return validationError("protocol must be tcp, udp, both, http, or https | 协议必须为 tcp、udp、both、http 或 https")
	}
	if err := normalizeL7Options(req.Protocol, &req.TargetScheme, &req.TLSCertFile, &req.TLSKeyFile,
		&req.UpstreamRootCAFile, &req.UpstreamServerName, &req.WAFEnabled, &req.WAFMode, &req.WAFRuleFiles,
		&req.WAFDirectives, &req.WAFExcludePaths, &req.WAFRequestBodyLimit, &req.WAFResponseBodyAccess); err != nil {
		return err
	}
	if err := normalizeACMEOptions(req.Protocol, &req.ACMEEnabled, &req.ACMEDomains, &req.ACMEEmail,
		&req.ACMEDirectory, &req.ACMECertCacheDir, &req.TLSCertFile, &req.TLSKeyFile); err != nil {
		return err
	}
	if !isGroup {
		if err := validateNoLoop(req.ListenAddr, req.ListenPort, req.TargetAddr, req.TargetPort, req.Protocol); err != nil {
			return err
		}
	}
	return nil
}

// ValidateForwardRule normalizes and validates a persisted rule in place.
// ValidateForwardRule 就地归一化并校验持久化规则。
func ValidateForwardRule(rule *ForwardRule) error {
	if rule == nil {
		return validationError("rule is required | 规则不能为空")
	}
	rule.Name = strings.TrimSpace(rule.Name)
	rule.Comment = strings.TrimSpace(rule.Comment)
	rule.Protocol = NormalizeProtocol(rule.Protocol)
	if rule.Protocol == "" {
		rule.Protocol = ProtocolTCP
	}
	listenAddr, err := NormalizeListenAddr(rule.ListenAddr)
	if err != nil {
		return err
	}
	rule.ListenAddr = listenAddr
	isGroup, err := NormalizeAndValidateGroup(rule)
	if err != nil {
		return err
	}
	if isGroup {
		rule.TargetAddr = ""
		rule.TargetPort = 0
	} else {
		targetAddr, targetErr := NormalizeTargetAddr(rule.TargetAddr)
		if targetErr != nil {
			return targetErr
		}
		rule.TargetAddr = targetAddr
		if IsL7Protocol(rule.Protocol) && strings.Contains(targetAddr, "%") {
			return validationError("HTTP/HTTPS target must not contain an IPv6 zone | HTTP/HTTPS 目标不能包含 IPv6 区域标识")
		}
	}

	if err := validateRuleID(rule.ID); err != nil {
		return err
	}
	if err := validateName(rule.Name); err != nil {
		return err
	}
	if err := validateComment(rule.Comment); err != nil {
		return err
	}
	if err := validatePort("listen_port", rule.ListenPort); err != nil {
		return err
	}
	if !isGroup {
		if err := validatePort("target_port", rule.TargetPort); err != nil {
			return err
		}
	}
	if !ValidProtocol(rule.Protocol) {
		return validationError("protocol must be tcp, udp, both, http, or https | 协议必须为 tcp、udp、both、http 或 https")
	}
	if err := normalizeL7Options(rule.Protocol, &rule.TargetScheme, &rule.TLSCertFile, &rule.TLSKeyFile,
		&rule.UpstreamRootCAFile, &rule.UpstreamServerName, &rule.WAFEnabled, &rule.WAFMode, &rule.WAFRuleFiles,
		&rule.WAFDirectives, &rule.WAFExcludePaths, &rule.WAFRequestBodyLimit, &rule.WAFResponseBodyAccess); err != nil {
		return err
	}
	if err := normalizeACMEOptions(rule.Protocol, &rule.ACMEEnabled, &rule.ACMEDomains, &rule.ACMEEmail,
		&rule.ACMEDirectory, &rule.ACMECertCacheDir, &rule.TLSCertFile, &rule.TLSKeyFile); err != nil {
		return err
	}
	if !isGroup {
		if err := validateNoLoop(rule.ListenAddr, rule.ListenPort, rule.TargetAddr, rule.TargetPort, rule.Protocol); err != nil {
			return err
		}
	}
	return nil
}

// validateRuleID accepts canonical ULIDs and legacy persisted identifiers.
// validateRuleID 接受规范 ULID 与旧版已持久化标识符。
func validateRuleID(id string) error {
	if id == "" {
		return validationError("rule id is required | 规则 ID 不能为空")
	}
	if ValidID(id) {
		return nil
	}
	// Legacy UUID identifiers must remain loadable after the ULID migration. | ULID 迁移后旧 UUID 标识符仍须可加载。
	if len(id) > 64 {
		return errs.Detail(ErrInvalidID, "%q | %q", id, id)
	}
	for _, r := range id {
		if !(r >= 'a' && r <= 'z') && !(r >= 'A' && r <= 'Z') && !(r >= '0' && r <= '9') && r != '-' && r != '_' {
			return errs.Detail(ErrInvalidID, "%q | %q", id, id)
		}
	}
	return nil
}

// EnabledValue returns the normalized enabled flag, defaulting to true.
// EnabledValue 返回归一化后的启用标志，默认 true。
func (r *CreateRuleRequest) EnabledValue() bool {
	if r == nil || r.Enabled == nil {
		return true
	}
	return *r.Enabled
}

// FirewallValue returns the normalized firewall flag, defaulting to false.
// FirewallValue 返回归一化后的防火墙标志，默认 false。
func (r *CreateRuleRequest) FirewallValue() bool {
	if r == nil || r.AddFirewall == nil {
		return false
	}
	return *r.AddFirewall
}

// validateName checks the rule name.
// validateName 校验规则名称。
func validateName(name string) error {
	if name == "" {
		return validationError("name is required | 规则名称不能为空")
	}
	if utf8.RuneCountInString(name) > MaxNameLen {
		return validationError("name must be at most %d characters | 规则名称不能超过 %d 个字符", MaxNameLen, MaxNameLen)
	}
	for _, r := range name {
		if unicode.IsControl(r) || r == '/' || r == '\\' {
			return validationError("name must not contain control characters or path separators | 规则名称不能包含控制字符或路径分隔符")
		}
	}
	return nil
}

// validateComment checks the optional comment.
// validateComment 校验可选备注。
func validateComment(comment string) error {
	if utf8.RuneCountInString(comment) > MaxCommentLen {
		return validationError("comment must be at most %d characters | 备注不能超过 %d 个字符", MaxCommentLen, MaxCommentLen)
	}
	for _, r := range comment {
		if unicode.IsControl(r) {
			return validationError("comment must not contain control characters | 备注不能包含控制字符")
		}
	}
	return nil
}

// validatePort checks a TCP/UDP port number.
// validatePort 校验 TCP/UDP 端口号。
func validatePort(field string, port int) error {
	if port < 1 || port > 65535 {
		return validationError("%s must be between 1 and 65535 | %s 必须在 1 到 65535 之间", field, field)
	}
	return nil
}

// validateNoLoop rejects a rule whose target is its own listen endpoint.
// validateNoLoop 拒绝目标为自身监听端点的规则。
func validateNoLoop(listenAddr string, listenPort int, targetAddr string, targetPort int, proto Protocol) error {
	if listenPort != targetPort {
		return nil
	}
	sameHost := strings.EqualFold(listenAddr, targetAddr)
	wildcardToLoopback := isUnspecifiedHost(listenAddr) && isLoopbackHost(targetAddr)
	loopbackToLoopback := isLoopbackHost(listenAddr) && isLoopbackHost(targetAddr)
	if !sameHost && !wildcardToLoopback && !loopbackToLoopback {
		return nil
	}
	return errs.Detail(ErrLoop, "%s:%d -> %s:%d (%s) | %s:%d -> %s:%d (%s)",
		listenAddr, listenPort, targetAddr, targetPort, proto,
		listenAddr, listenPort, targetAddr, targetPort, proto)
}

// validationError builds a detailed ErrValidation error with a bilingual message.
// validationError 构建带双语详情的 ErrValidation 错误。
func validationError(format string, args ...any) error {
	return errs.Detail(ErrValidation, format, args...)
}

// WAF modes accepted by HTTP/HTTPS rules.
// HTTP/HTTPS 规则接受的 WAF 模式。
const (
	// WAFModeOff disables WAF inspection. | WAFModeOff 关闭 WAF 检测。
	WAFModeOff = "off"
	// WAFModeDetect records matches without blocking. | WAFModeDetect 记录命中但不拦截。
	WAFModeDetect = "detect"
	// WAFModeBlock blocks matching requests. | WAFModeBlock 拦截命中的请求。
	WAFModeBlock = "block"
)

// normalizeL7Options validates and normalizes HTTP/HTTPS, TLS, and WAF options.
// normalizeL7Options 校验并归一化 HTTP/HTTPS、TLS 与 WAF 选项。
func normalizeL7Options(protocol Protocol, targetScheme, certFile, keyFile, rootCA, serverName *string,
	wafEnabled *bool, wafMode *string, wafRuleFiles, wafDirectives, wafExcludePaths *[]string,
	wafBodyLimit *int, wafResponseAccess *bool) error {
	if !IsL7Protocol(protocol) {
		return nil
	}
	scheme := strings.ToLower(strings.TrimSpace(*targetScheme))
	if scheme == "" {
		scheme = string(ProtocolHTTP)
	}
	if scheme != string(ProtocolHTTP) && scheme != string(ProtocolHTTPS) {
		return validationError("target_scheme must be http or https | target_scheme 必须为 http 或 https")
	}
	*targetScheme = scheme
	for name, value := range map[string]string{
		"tls_cert_file":         *certFile,
		"tls_key_file":          *keyFile,
		"upstream_root_ca_file": *rootCA,
		"upstream_server_name":  *serverName,
	} {
		value = strings.TrimSpace(value)
		if len(value) > 1024 || strings.ContainsAny(value, "\x00\r\n") {
			return validationError("%s is invalid | %s 无效", name, name)
		}
	}
	*certFile = strings.TrimSpace(*certFile)
	*keyFile = strings.TrimSpace(*keyFile)
	*rootCA = strings.TrimSpace(*rootCA)
	*serverName = strings.TrimSpace(*serverName)

	mode := strings.ToLower(strings.TrimSpace(*wafMode))
	if *wafEnabled {
		if mode == "" {
			mode = WAFModeBlock
		}
		if mode != WAFModeDetect && mode != WAFModeBlock {
			return validationError("waf_mode must be detect or block when WAF is enabled | 启用 WAF 时 waf_mode 必须为 detect 或 block")
		}
	} else {
		if mode == "" {
			mode = WAFModeOff
		}
		if mode != WAFModeOff && mode != WAFModeDetect && mode != WAFModeBlock {
			return validationError("waf_mode must be off, detect, or block | waf_mode 必须为 off、detect 或 block")
		}
	}
	*wafMode = mode

	if wafRuleFiles != nil {
		if len(*wafRuleFiles) > 64 {
			return validationError("at most 64 WAF rule files are allowed | 最多允许 64 个 WAF 规则文件")
		}
		for i, file := range *wafRuleFiles {
			file = strings.TrimSpace(file)
			if file == "" || len(file) > 1024 {
				return validationError("waf_rule_files[%d] is invalid | waf_rule_files[%d] 无效", i, i)
			}
			(*wafRuleFiles)[i] = file
		}
	}
	if wafDirectives != nil {
		if len(*wafDirectives) > 512 {
			return validationError("at most 512 WAF directives are allowed | 最多允许 512 条 WAF 指令")
		}
		for i, directive := range *wafDirectives {
			directive = strings.TrimSpace(directive)
			if len(directive) > 64<<10 {
				return validationError("waf_directives[%d] is too long | waf_directives[%d] 过长", i, i)
			}
			(*wafDirectives)[i] = directive
		}
	}
	if wafExcludePaths != nil {
		if len(*wafExcludePaths) > 64 {
			return validationError("at most 64 WAF exclude paths are allowed | 最多允许 64 个 WAF 排除路径")
		}
		for i, path := range *wafExcludePaths {
			path = strings.TrimSpace(path)
			if !strings.HasPrefix(path, "/") || len(path) > 256 {
				return validationError("waf_exclude_paths[%d] must start with / | waf_exclude_paths[%d] 必须以 / 开头", i, i)
			}
			(*wafExcludePaths)[i] = path
		}
	}
	if wafBodyLimit != nil {
		if *wafBodyLimit != 0 && (*wafBodyLimit < 1024 || *wafBodyLimit > 64<<20) {
			return validationError("waf_request_body_limit must be 0 or between 1 KiB and 64 MiB | waf_request_body_limit 必须为 0 或 1 KiB 到 64 MiB")
		}
	}
	if wafEnabled != nil && !*wafEnabled && wafMode != nil {
		*wafMode = WAFModeOff
	}
	_ = wafResponseAccess
	return nil
}

// normalizeACMEOptions validates ACME and HTTPS listener certificate settings.
// normalizeACMEOptions 校验 ACME 与 HTTPS 监听证书设置。
func normalizeACMEOptions(protocol Protocol, enabled *bool, domains *[]string, email, directory, cacheDir, certFile, keyFile *string) error {
	if protocol != ProtocolHTTPS {
		return nil
	}
	if !*enabled {
		if strings.TrimSpace(*certFile) == "" || strings.TrimSpace(*keyFile) == "" {
			return validationError("tls_cert_file and tls_key_file are required when ACME is disabled | 未启用 ACME 时必须提供 tls_cert_file 与 tls_key_file")
		}
		return nil
	}
	if domains == nil || len(*domains) == 0 {
		return validationError("acme_domains is required when ACME is enabled | 启用 ACME 时 acme_domains 不能为空")
	}
	if len(*domains) > 16 {
		return validationError("at most 16 ACME domains are allowed | 最多允许 16 个 ACME 域名")
	}
	seen := make(map[string]struct{}, len(*domains))
	for index, raw := range *domains {
		host := strings.ToLower(strings.TrimSpace(raw))
		host = strings.TrimSuffix(host, ".")
		if strings.Contains(host, "*") {
			return validationError("acme_domains[%d] must not be a wildcard | acme_domains[%d] 不能是通配域名", index, index)
		}
		if _, err := netip.ParseAddr(host); err == nil {
			return validationError("acme_domains[%d] must be a DNS name, not an IP | acme_domains[%d] 必须是 DNS 名称而不是 IP", index, index)
		}
		if !hostnamePattern.MatchString(host) {
			return validationError("acme_domains[%d] is invalid | acme_domains[%d] 无效", index, index)
		}
		if _, duplicate := seen[host]; duplicate {
			return validationError("acme_domains contains duplicate %q | acme_domains 包含重复的 %q", host, host)
		}
		seen[host] = struct{}{}
		(*domains)[index] = host
	}
	*email = strings.TrimSpace(*email)
	if *email != "" {
		if len(*email) > 254 || strings.ContainsAny(*email, " \t\r\n") || !strings.Contains(*email, "@") {
			return validationError("acme_email is invalid | acme_email 无效")
		}
	}
	*directory = strings.ToLower(strings.TrimSpace(*directory))
	switch {
	case *directory == "", *directory == "production":
		*directory = "production"
	case *directory == "staging":
	case strings.HasPrefix(*directory, "https://"), strings.HasPrefix(*directory, "http://"):
		if len(*directory) > 512 {
			return validationError("acme_directory is too long | acme_directory 过长")
		}
		parsed, parseErr := url.Parse(*directory)
		if parseErr != nil || parsed.Host == "" || parsed.User != nil || parsed.RawQuery != "" || parsed.Fragment != "" {
			return validationError("acme_directory is invalid | acme_directory 无效")
		}
		if parsed.Scheme == string(ProtocolHTTP) {
			// Plain HTTP ACME directories are allowed only for loopback tests. |
			// 仅允许回环测试使用明文 HTTP ACME 目录。
			host := parsed.Hostname()
			if !strings.EqualFold(host, "localhost") && host != "127.0.0.1" && host != "::1" {
				return validationError("acme_directory must use https unless it is loopback | 非回环 ACME 目录必须使用 https")
			}
		}
	default:
		return validationError("acme_directory must be production, staging, or an ACME URL | acme_directory 必须为 production、staging 或 ACME URL")
	}
	*cacheDir = strings.TrimSpace(*cacheDir)
	if len(*cacheDir) > 1024 || strings.ContainsAny(*cacheDir, "\x00\r\n") {
		return validationError("acme_cache_dir is invalid | acme_cache_dir 无效")
	}
	return nil
}
