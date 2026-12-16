package access

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/shibingli/go-port-forward/internal/models"
)

// mustController builds a controller or fails the test.
// mustController 构建控制器或在失败时终止测试。
func mustController(t *testing.T, opts Options) *Controller {
	t.Helper()
	controller, err := New(opts)
	if err != nil {
		t.Fatalf("New() unexpected error: %v", err)
	}
	return controller
}

// netipMustParse parses an address or fails the test.
// netipMustParse 解析地址或在失败时终止测试。
func netipMustParse(t *testing.T, raw string) netip.Addr {
	t.Helper()
	addr, err := netip.ParseAddr(raw)
	if err != nil {
		t.Fatalf("netip.ParseAddr(%q) unexpected error: %v", raw, err)
	}
	return addr
}

// newAccessRule builds a compiled-rule fixture.
// newAccessRule 构建编译规则夹具。
func newAccessRule(id string, action models.AccessAction, ruleType models.AccessRuleType, value string) *models.AccessRule {
	return &models.AccessRule{
		ID:       id,
		Name:     id,
		Action:   action,
		Type:     ruleType,
		Value:    value,
		Priority: models.DefaultAccessPriority,
		Enabled:  true,
	}
}

// allowRule builds an enabled allow rule.
// allowRule 构建启用的放行规则。
func allowRule(id string, ruleType models.AccessRuleType, value string) *models.AccessRule {
	return newAccessRule(id, models.AccessAllow, ruleType, value)
}

// denyRule builds an enabled deny rule.
// denyRule 构建启用的拒绝规则。
func denyRule(id string, ruleType models.AccessRuleType, value string) *models.AccessRule {
	return newAccessRule(id, models.AccessDeny, ruleType, value)
}

// installRules replaces the controller snapshot or fails the test.
// installRules 替换控制器快照或在失败时终止测试。
func installRules(t *testing.T, controller *Controller, rules ...*models.AccessRule) {
	t.Helper()
	if err := controller.Replace(rules); err != nil {
		t.Fatalf("Replace() unexpected error: %v", err)
	}
}

// TestEvaluateDisabled verifies nil and disabled controllers allow everything.
// TestEvaluateDisabled 验证 nil 与禁用控制器全部放行。
func TestEvaluateDisabled(t *testing.T) {
	var nilController *Controller
	if decision := nilController.Evaluate(RequestInfo{}); !decision.Allowed || decision.Matched {
		t.Fatalf("nil controller decision = %+v, want allowed without match", decision)
	}
	if nilController.Enabled() {
		t.Fatal("nil controller Enabled() = true, want false")
	}

	controller := mustController(t, Options{Enabled: false, DefaultAction: "deny"})
	installRules(t, controller, denyRule("deny-all", models.AccessTypeSubnet, "0.0.0.0/0"))
	decision := controller.Evaluate(RequestInfo{ClientIP: netip.MustParseAddr("203.0.113.7")})
	if !decision.Allowed || decision.Matched {
		t.Fatalf("disabled controller decision = %+v, want allowed without match", decision)
	}
}

// TestEvaluateFirstMatch verifies first-hit-wins evaluation order.
// TestEvaluateFirstMatch 验证首个命中优先的求值顺序。
func TestEvaluateFirstMatch(t *testing.T) {
	allow := allowRule("allow-ip", models.AccessTypeIP, "10.0.0.1")
	deny := denyRule("deny-ip", models.AccessTypeIP, "10.0.0.1")
	controller := mustController(t, Options{Enabled: true, DefaultAction: "allow"})

	installRules(t, controller, allow, deny)
	decision := controller.AllowIP(netip.MustParseAddr("10.0.0.1"))
	if !decision.Matched || !decision.Allowed || decision.RuleID != "allow-ip" || decision.RuleName != "allow-ip" {
		t.Fatalf("first rule decision = %+v, want allow-ip allowed", decision)
	}
	if !strings.Contains(decision.Reason, "allow") {
		t.Fatalf("Reason = %q, want action text", decision.Reason)
	}

	installRules(t, controller, deny, allow)
	decision = controller.AllowIP(netip.MustParseAddr("10.0.0.1"))
	if !decision.Matched || decision.Allowed || decision.RuleID != "deny-ip" {
		t.Fatalf("reversed rules decision = %+v, want deny-ip denied", decision)
	}

	disabled := denyRule("disabled-deny", models.AccessTypeIP, "10.0.0.1")
	disabled.Enabled = false
	installRules(t, controller, disabled, deny)
	decision = controller.AllowIP(netip.MustParseAddr("10.0.0.1"))
	if !decision.Matched || decision.Allowed || decision.RuleID != "deny-ip" {
		t.Fatalf("disabled rule decision = %+v, want deny-ip denied", decision)
	}

	installRules(t, controller, denyRule("other-ip", models.AccessTypeIP, "10.0.0.2"))
	decision = controller.AllowIP(netip.MustParseAddr("10.0.0.1"))
	if decision.Matched || !decision.Allowed {
		t.Fatalf("non-matching rule decision = %+v, want default allow", decision)
	}
}

// TestEvaluateDefaultAction verifies the no-match default.
// TestEvaluateDefaultAction 验证无命中默认动作。
func TestEvaluateDefaultAction(t *testing.T) {
	tests := []struct {
		name          string
		defaultAction string
		wantAllowed   bool
	}{
		{name: "empty defaults to allow", defaultAction: "", wantAllowed: true},
		{name: "explicit allow", defaultAction: "allow", wantAllowed: true},
		{name: "allow with spaces and case", defaultAction: " ALLOW ", wantAllowed: true},
		{name: "explicit deny", defaultAction: "deny", wantAllowed: false},
		{name: "deny with spaces and case", defaultAction: " DENY ", wantAllowed: false},
		{name: "unknown defaults to allow", defaultAction: "drop", wantAllowed: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			controller := mustController(t, Options{Enabled: true, DefaultAction: tc.defaultAction})
			decision := controller.Evaluate(RequestInfo{ClientIP: netip.MustParseAddr("203.0.113.7")})
			if decision.Matched {
				t.Fatalf("default decision matched a rule: %+v", decision)
			}
			if decision.Allowed != tc.wantAllowed {
				t.Fatalf("Allowed = %v, want %v", decision.Allowed, tc.wantAllowed)
			}
		})
	}
}

// TestEvaluateMatchers verifies every matcher type and field.
// TestEvaluateMatchers 验证所有匹配器类型与字段。
func TestEvaluateMatchers(t *testing.T) {
	invalidAddr := netip.Addr{}

	tests := []struct {
		name        string
		rule        *models.AccessRule
		info        RequestInfo
		wantMatched bool
	}{
		{name: "ip exact", rule: denyRule("ip", models.AccessTypeIP, "203.0.113.9"), info: RequestInfo{ClientIP: netip.MustParseAddr("203.0.113.9")}, wantMatched: true},
		{name: "ip other", rule: denyRule("ip", models.AccessTypeIP, "203.0.113.9"), info: RequestInfo{ClientIP: netip.MustParseAddr("203.0.113.10")}},
		{name: "ipv4-mapped", rule: denyRule("ip", models.AccessTypeIP, "203.0.113.9"), info: RequestInfo{ClientIP: netip.MustParseAddr("::ffff:203.0.113.9")}, wantMatched: true},
		{name: "subnet inside", rule: denyRule("subnet", models.AccessTypeSubnet, "10.0.0.0/8"), info: RequestInfo{ClientIP: netip.MustParseAddr("10.1.2.3")}, wantMatched: true},
		{name: "subnet outside", rule: denyRule("subnet", models.AccessTypeSubnet, "10.0.0.0/8"), info: RequestInfo{ClientIP: netip.MustParseAddr("11.1.2.3")}},
		{name: "domain exact", rule: denyRule("domain", models.AccessTypeDomain, "example.com"), info: RequestInfo{Host: "example.com", IsHTTP: true}, wantMatched: true},
		{name: "domain subdomain is not exact", rule: denyRule("domain", models.AccessTypeDomain, "example.com"), info: RequestInfo{Host: "sub.example.com", IsHTTP: true}},
		{name: "domain requires http", rule: denyRule("domain", models.AccessTypeDomain, "example.com"), info: RequestInfo{Host: "example.com"}},
		{name: "domain wildcard subdomain", rule: denyRule("domain", models.AccessTypeDomain, "*.example.com"), info: RequestInfo{Host: "sub.example.com", IsHTTP: true}, wantMatched: true},
		{name: "domain wildcard apex", rule: denyRule("domain", models.AccessTypeDomain, "*.example.com"), info: RequestInfo{Host: "example.com", IsHTTP: true}},
		{name: "domain wildcard suffix trap", rule: denyRule("domain", models.AccessTypeDomain, "*.example.com"), info: RequestInfo{Host: "notexample.com", IsHTTP: true}},
		{name: "regex host", rule: withField(denyRule("regex", models.AccessTypeRegex, `^api\.`), models.FieldHost), info: RequestInfo{Host: "api.example.com", IsHTTP: true}, wantMatched: true},
		{name: "regex path", rule: withField(denyRule("regex", models.AccessTypeRegex, `^/admin`), models.FieldPath), info: RequestInfo{Path: "/admin/users", IsHTTP: true}, wantMatched: true},
		{name: "regex user agent", rule: withField(denyRule("regex", models.AccessTypeRegex, `^BadBot/`), models.FieldUserAgent), info: RequestInfo{UserAgent: "BadBot/1.0", IsHTTP: true}, wantMatched: true},
		{name: "regex method", rule: withField(denyRule("regex", models.AccessTypeRegex, `^POST$`), models.FieldMethod), info: RequestInfo{Method: "POST", IsHTTP: true}, wantMatched: true},
		{name: "regex ip", rule: withField(denyRule("regex", models.AccessTypeRegex, `^10\.`), models.FieldIP), info: RequestInfo{ClientIP: netip.MustParseAddr("10.1.2.3")}, wantMatched: true},
		{name: "regex ip without client address", rule: withField(denyRule("regex", models.AccessTypeRegex, `^10\.`), models.FieldIP), info: RequestInfo{ClientIP: invalidAddr}},
		{name: "regex http field requires http", rule: withField(denyRule("regex", models.AccessTypeRegex, `^/admin`), models.FieldPath), info: RequestInfo{Path: "/admin"}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			controller := mustController(t, Options{Enabled: true, DefaultAction: "allow"})
			installRules(t, controller, tc.rule)
			decision := controller.Evaluate(tc.info)
			if decision.Matched != tc.wantMatched {
				t.Fatalf("Matched = %v, want %v (decision %+v)", decision.Matched, tc.wantMatched, decision)
			}
			if decision.Err != nil {
				t.Fatalf("unexpected evaluation error: %v", decision.Err)
			}
			if tc.wantMatched && decision.Allowed {
				t.Fatalf("deny rule allowed the request: %+v", decision)
			}
			if !tc.wantMatched && !decision.Allowed {
				t.Fatalf("default action did not allow: %+v", decision)
			}
		})
	}
}

// withField assigns the regex target field.
// withField 设置正则目标字段。
func withField(rule *models.AccessRule, field models.AccessField) *models.AccessRule {
	rule.Field = field
	return rule
}

// TestEvaluateGeo verifies geo lookup and most-specific-prefix selection.
// TestEvaluateGeo 验证 GEO 查找与最长前缀选择。
func TestEvaluateGeo(t *testing.T) {
	geoPath := filepath.Join(t.TempDir(), "geo.json")
	content := `{"CN":["1.0.0.0/8"],"US":["1.2.0.0/16"],"ZZ":["2001:db8::/32"],"TOOLONG":["9.9.9.0/24"],"XX":["not-a-prefix"]}`
	if err := os.WriteFile(geoPath, []byte(content), 0o600); err != nil {
		t.Fatalf("write geo file: %v", err)
	}

	controller := mustController(t, Options{Enabled: true, DefaultAction: "allow", GeoFiles: []string{geoPath}})
	installRules(t, controller,
		allowRule("geo-cn", models.AccessTypeGeo, "CN"),
		denyRule("geo-us", models.AccessTypeGeo, "US"),
		allowRule("geo-zz", models.AccessTypeGeo, "ZZ"),
	)

	tests := []struct {
		name      string
		ip        string
		wantID    string
		wantAllow bool
	}{
		{name: "country prefix", ip: "1.3.0.1", wantID: "geo-cn", wantAllow: true},
		{name: "most specific prefix wins", ip: "1.2.3.4", wantID: "geo-us", wantAllow: false},
		{name: "ipv6 prefix", ip: "2001:db8::1", wantID: "geo-zz", wantAllow: true},
		{name: "unknown country", ip: "9.9.9.9"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			decision := controller.AllowIP(netip.MustParseAddr(tc.ip))
			if tc.wantID == "" {
				if decision.Matched || !decision.Allowed {
					t.Fatalf("decision = %+v, want default allow without match", decision)
				}
				return
			}
			if !decision.Matched || decision.RuleID != tc.wantID || decision.Allowed != tc.wantAllow {
				t.Fatalf("decision = %+v, want rule %s allowed=%v", decision, tc.wantID, tc.wantAllow)
			}
		})
	}

	status := controller.Status()
	if !status.Enabled || !status.GeoConfigured || !status.GeoLoaded {
		t.Fatalf("status = %+v, want enabled with geo configured and loaded", status)
	}
	if status.RuleCount != 3 {
		t.Fatalf("RuleCount = %d, want 3", status.RuleCount)
	}
	wantCountries := []string{"CN", "US", "ZZ"}
	if !slices.Equal(status.GeoCountries, wantCountries) {
		t.Fatalf("GeoCountries = %v, want %v", status.GeoCountries, wantCountries)
	}
	if status.DefaultAction != models.AccessAllow {
		t.Fatalf("DefaultAction = %q, want allow", status.DefaultAction)
	}
}

// TestEvaluateGeoUnavailable verifies fail-closed behavior without geo data.
// TestEvaluateGeoUnavailable 验证缺少 GEO 数据时的失败关闭行为。
func TestEvaluateGeoUnavailable(t *testing.T) {
	controller := mustController(t, Options{Enabled: true, DefaultAction: "allow"})
	// A GEO rule without loaded GEO data must be rejected at install time,
	// which is stronger than failing every evaluation at runtime.
	// 缺少 GEO 数据时，GEO 规则必须在安装阶段被拒绝，这比运行期每次求值失败更强。
	if err := controller.Replace([]*models.AccessRule{allowRule("geo-cn", models.AccessTypeGeo, "CN")}); !errors.Is(err, ErrGeoData) {
		t.Fatalf("Replace() error = %v, want ErrGeoData", err)
	}

	// Simulate a corrupted snapshot whose GEO index disappeared after install.
	// 模拟安装后 GEO 索引丢失的损坏快照。
	controller.mu.Lock()
	controller.rules = []compiledRule{{
		model:      *allowRule("geo-cn", models.AccessTypeGeo, "CN"),
		geoCountry: "CN",
	}}
	controller.geoConfigured = true
	controller.mu.Unlock()

	decision := controller.AllowIP(netip.MustParseAddr("1.2.3.4"))
	if !errors.Is(decision.Err, models.ErrGeoUnavailable) {
		t.Fatalf("Err = %v, want models.ErrGeoUnavailable", decision.Err)
	}
	if decision.Allowed || decision.Matched {
		t.Fatalf("decision = %+v, want fail-closed without match", decision)
	}
	if decision.Reason == "" {
		t.Fatal("Reason is empty, want evaluation error text")
	}

	decision = controller.AllowIP(netip.Addr{})
	if decision.Err != nil || !decision.Allowed || decision.Matched {
		t.Fatalf("invalid client decision = %+v, want default allow without error", decision)
	}

	status := controller.Status()
	if !status.GeoConfigured || status.GeoLoaded {
		t.Fatalf("status = %+v, want geo configured but not loaded", status)
	}
}

// TestNewOptionValidation verifies controller construction errors and normalization.
// TestNewOptionValidation 验证控制器构建错误与归一化。
func TestNewOptionValidation(t *testing.T) {
	if _, err := New(Options{TrustedProxies: []string{"10.0.0.0/33"}}); !errors.Is(err, ErrInvalidTrustedProxy) {
		t.Fatalf("invalid trusted proxy error = %v, want ErrInvalidTrustedProxy", err)
	}

	missing := filepath.Join(t.TempDir(), "missing.json")
	if _, err := New(Options{GeoFiles: []string{missing}}); !errors.Is(err, ErrGeoData) {
		t.Fatalf("missing geo file error = %v, want ErrGeoData", err)
	}

	badJSON := filepath.Join(t.TempDir(), "bad.json")
	if err := os.WriteFile(badJSON, []byte("{"), 0o600); err != nil {
		t.Fatalf("write bad geo file: %v", err)
	}
	if _, err := New(Options{GeoFiles: []string{badJSON}}); !errors.Is(err, ErrGeoData) {
		t.Fatalf("invalid geo JSON error = %v, want ErrGeoData", err)
	}

	controller := mustController(t, Options{
		TrustedProxies: []string{" 127.0.0.1/8 ", "::1/128"},
		DefaultAction:  " DENY ",
	})
	status := controller.Status()
	if status.DefaultAction != models.AccessDeny {
		t.Fatalf("DefaultAction = %q, want deny", status.DefaultAction)
	}
	if status.Enabled {
		t.Fatal("Enabled = true, want false")
	}
}

// TestLoadGeoFiles verifies geo file merging, trimming, and invalid entries.
// TestLoadGeoFiles 验证 GEO 文件合并、去空白与无效条目。
func TestLoadGeoFiles(t *testing.T) {
	dir := t.TempDir()
	first := filepath.Join(dir, "first.json")
	second := filepath.Join(dir, "second.json")
	firstContent := `{"cn":["10.0.0.0/8"],"US":["bad","192.0.2.0/24"]}`
	secondContent := `{"CN":["10.1.0.0/16"],"GERMANY":["172.16.0.0/12"]}`
	if err := os.WriteFile(first, []byte(firstContent), 0o600); err != nil {
		t.Fatalf("write first geo file: %v", err)
	}
	if err := os.WriteFile(second, []byte(secondContent), 0o600); err != nil {
		t.Fatalf("write second geo file: %v", err)
	}

	index, err := loadGeoFiles([]string{first, second})
	if err != nil {
		t.Fatalf("loadGeoFiles() unexpected error: %v", err)
	}
	tests := []struct {
		name    string
		address string
		country string
		ok      bool
	}{
		{name: "longest prefix", address: "10.1.2.3", country: "CN", ok: true},
		{name: "shorter prefix", address: "10.2.3.4", country: "CN", ok: true},
		{name: "other country", address: "192.0.2.5", country: "US", ok: true},
		{name: "invalid country key skipped", address: "172.16.0.1"},
		{name: "unknown prefix", address: "203.0.113.1"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			country, ok := index.lookup(netip.MustParseAddr(tc.address))
			if ok != tc.ok || country != tc.country {
				t.Fatalf("lookup(%s) = %q/%v, want %q/%v", tc.address, country, ok, tc.country, tc.ok)
			}
		})
	}

	var nilIndex *geoIndex
	if _, ok := nilIndex.lookup(netip.MustParseAddr("10.0.0.1")); ok {
		t.Fatal("nil geo index matched")
	}
	if _, ok := index.lookup(netip.Addr{}); ok {
		t.Fatal("invalid address matched")
	}
}

// TestClientIP verifies trusted-proxy client address resolution.
// TestClientIP 验证可信代理客户端地址解析。
func TestClientIP(t *testing.T) {
	controller := mustController(t, Options{TrustedProxies: []string{"127.0.0.0/8", "::1/128"}})

	tests := []struct {
		name      string
		remote    string
		forwarded []string
		realIP    string
		want      string
		wantValid bool
	}{
		{name: "untrusted peer ignores headers", remote: "203.0.113.10:4000", forwarded: []string{"198.51.100.7"}, realIP: "198.51.100.8", want: "203.0.113.10", wantValid: true},
		{name: "trusted peer without headers", remote: "127.0.0.1:4000", want: "127.0.0.1", wantValid: true},
		{name: "rightmost untrusted hop", remote: "127.0.0.1:4000", forwarded: []string{"203.0.113.7, 127.0.0.2"}, want: "203.0.113.7", wantValid: true},
		{name: "rightmost across header lines", remote: "127.0.0.1:4000", forwarded: []string{"203.0.113.7", "127.0.0.3, 198.51.100.9"}, want: "198.51.100.9", wantValid: true},
		{name: "invalid hops skipped", remote: "127.0.0.1:4000", forwarded: []string{"garbage, 203.0.113.7"}, want: "203.0.113.7", wantValid: true},
		{name: "all hops trusted uses real ip", remote: "127.0.0.1:4000", forwarded: []string{"127.0.0.2, 127.0.0.3"}, realIP: "198.51.100.20", want: "198.51.100.20", wantValid: true},
		{name: "all hops trusted falls back to peer", remote: "127.0.0.1:4000", forwarded: []string{"127.0.0.2, 127.0.0.3"}, want: "127.0.0.1", wantValid: true},
		{name: "invalid real ip falls back to peer", remote: "127.0.0.1:4000", forwarded: []string{"127.0.0.2"}, realIP: "not-an-ip", want: "127.0.0.1", wantValid: true},
		{name: "trusted ipv6 peer", remote: "[::1]:9999", forwarded: []string{"2001:db8::5"}, want: "2001:db8::5", wantValid: true},
		{name: "untrusted ipv6 peer ignores headers", remote: "[2001:db8::9]:80", forwarded: []string{"198.51.100.1"}, want: "2001:db8::9", wantValid: true},
		{name: "host only remote", remote: "192.0.2.44", forwarded: []string{"198.51.100.1"}, want: "192.0.2.44", wantValid: true},
		{name: "malformed remote", remote: "not-an-address", forwarded: []string{"198.51.100.1"}, wantValid: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "http://example.com/", nil)
			req.RemoteAddr = tc.remote
			for _, value := range tc.forwarded {
				req.Header.Add("X-Forwarded-For", value)
			}
			if tc.realIP != "" {
				req.Header.Set("X-Real-Ip", tc.realIP)
			}

			addr := controller.ClientIP(req)
			if !tc.wantValid {
				if addr.IsValid() {
					t.Fatalf("ClientIP() = %s, want invalid", addr)
				}
				return
			}
			if !addr.IsValid() {
				t.Fatal("ClientIP() is invalid, want a valid address")
			}
			if addr.String() != tc.want {
				t.Fatalf("ClientIP() = %s, want %s", addr, tc.want)
			}
		})
	}

	var nilController *Controller
	req := httptest.NewRequest(http.MethodGet, "http://example.com/", nil)
	req.RemoteAddr = "192.0.2.10:1234"
	if got := nilController.ClientIP(req); got.String() != "192.0.2.10" {
		t.Fatalf("nil controller ClientIP() = %s, want 192.0.2.10", got)
	}
	if got := controller.ClientIP(nil); got.IsValid() {
		t.Fatalf("nil request ClientIP() = %s, want invalid", got)
	}
}

// TestEvaluateRequestHTTP verifies normalized HTTP fields.
// TestEvaluateRequestHTTP 验证归一化后的 HTTP 字段。
func TestEvaluateRequestHTTP(t *testing.T) {
	controller := mustController(t, Options{Enabled: true, DefaultAction: "allow"})
	hostV6 := withField(denyRule("host-v6", models.AccessTypeRegex, `^::1$`), models.FieldHost)
	installRules(t, controller,
		denyRule("domain", models.AccessTypeDomain, "example.com"),
		withField(denyRule("path", models.AccessTypeRegex, `^/private`), models.FieldPath),
		withField(denyRule("ua", models.AccessTypeRegex, `^BadBot/`), models.FieldUserAgent),
		withField(denyRule("method", models.AccessTypeRegex, `^TRACE$`), models.FieldMethod),
		hostV6,
	)

	tests := []struct {
		name       string
		host       string
		method     string
		target     string
		userAgent  string
		wantRuleID string
		wantAllow  bool
	}{
		{name: "host normalized with port", host: "Example.COM:8443", method: http.MethodGet, target: "http://example.com/", wantRuleID: "domain", wantAllow: false},
		{name: "path", host: "other.test", method: http.MethodGet, target: "http://other.test/private/data", wantRuleID: "path", wantAllow: false},
		{name: "user agent", host: "other.test", method: http.MethodGet, target: "http://other.test/", userAgent: "BadBot/1.0", wantRuleID: "ua", wantAllow: false},
		{name: "method", host: "other.test", method: http.MethodTrace, target: "http://other.test/", wantRuleID: "method", wantAllow: false},
		{name: "ipv6 host", host: "[::1]:8080", method: http.MethodGet, target: "http://[::1]/", wantRuleID: "host-v6", wantAllow: false},
		{name: "no match", host: "other.test", method: http.MethodGet, target: "http://other.test/", userAgent: "Mozilla/5.0", wantAllow: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(tc.method, tc.target, nil)
			req.Host = tc.host
			if tc.userAgent != "" {
				req.Header.Set("User-Agent", tc.userAgent)
			}
			decision := controller.EvaluateRequest(req)
			if decision.Err != nil {
				t.Fatalf("EvaluateRequest() unexpected error: %v", decision.Err)
			}
			if decision.Allowed != tc.wantAllow || decision.RuleID != tc.wantRuleID {
				t.Fatalf("decision = %+v, want rule %q allowed=%v", decision, tc.wantRuleID, tc.wantAllow)
			}
			if tc.wantRuleID == "" && decision.Matched {
				t.Fatalf("decision = %+v, want no match", decision)
			}
		})
	}
}

// TestStatus verifies the display snapshot.
// TestStatus 验证展示快照。
func TestStatus(t *testing.T) {
	var nilController *Controller
	status := nilController.Status()
	if status.DefaultAction != models.AccessAllow || status.Enabled || status.RuleCount != 0 || status.GeoLoaded || status.GeoConfigured {
		t.Fatalf("nil controller status = %+v, want allow defaults", status)
	}

	controller := mustController(t, Options{Enabled: true, DefaultAction: " DENY "})
	disabled := denyRule("disabled", models.AccessTypeIP, "10.0.0.1")
	disabled.Enabled = false
	installRules(t, controller, allowRule("enabled", models.AccessTypeIP, "10.0.0.1"), disabled)

	status = controller.Status()
	if !status.Enabled || status.DefaultAction != models.AccessDeny || status.RuleCount != 1 {
		t.Fatalf("status = %+v, want enabled deny with one rule", status)
	}
	if status.GeoLoaded || status.GeoConfigured {
		t.Fatalf("status = %+v, want geo disabled", status)
	}
}

// TestMiddleware verifies HTTP middleware decisions.
// TestMiddleware 验证 HTTP 中间件决定。
func TestMiddleware(t *testing.T) {
	t.Run("nil controller passes through", func(t *testing.T) {
		var controller *Controller
		called := false
		handler := controller.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			called = true
			w.WriteHeader(http.StatusNoContent)
		}))
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "http://example.com/", nil))
		if !called || recorder.Code != http.StatusNoContent {
			t.Fatalf("called = %v code = %d, want passthrough", called, recorder.Code)
		}
	})

	t.Run("disabled controller passes through", func(t *testing.T) {
		controller := mustController(t, Options{Enabled: false, DefaultAction: "deny"})
		called := false
		handler := controller.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			called = true
		}))
		handler.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "http://example.com/", nil))
		if !called {
			t.Fatal("disabled controller blocked request")
		}
	})

	t.Run("denied request", func(t *testing.T) {
		controller := mustController(t, Options{Enabled: true, DefaultAction: "deny"})
		called := false
		handler := controller.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			called = true
		}))
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "http://example.com/", nil))
		if called {
			t.Fatal("denied request reached the next handler")
		}
		if recorder.Code != http.StatusForbidden {
			t.Fatalf("status = %d, want %d", recorder.Code, http.StatusForbidden)
		}
		if !strings.Contains(recorder.Body.String(), "forbidden") {
			t.Fatalf("body = %q, want forbidden message", recorder.Body.String())
		}
	})

	t.Run("allowed request", func(t *testing.T) {
		controller := mustController(t, Options{Enabled: true, DefaultAction: "allow"})
		called := false
		handler := controller.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			called = true
			w.WriteHeader(http.StatusNoContent)
		}))
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "http://example.com/", nil))
		if !called || recorder.Code != http.StatusNoContent {
			t.Fatalf("called = %v code = %d, want passthrough", called, recorder.Code)
		}
	})

	t.Run("evaluation error fails closed", func(t *testing.T) {
		controller := mustController(t, Options{Enabled: true, DefaultAction: "allow"})
		// Install a GEO matcher without a GEO index to exercise the runtime
		// fail-closed path; Replace now rejects this configuration up front.
		// 安装没有 GEO 索引的 GEO 匹配器以覆盖运行期失败关闭路径；Replace 现已在入口拒绝该配置。
		controller.mu.Lock()
		controller.rules = []compiledRule{{
			model:      *allowRule("geo", models.AccessTypeGeo, "CN"),
			geoCountry: "CN",
		}}
		controller.mu.Unlock()
		called := false
		handler := controller.Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			called = true
		}))
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "http://example.com/", nil))
		if called {
			t.Fatal("failed evaluation reached the next handler")
		}
		if recorder.Code != http.StatusServiceUnavailable {
			t.Fatalf("status = %d, want %d", recorder.Code, http.StatusServiceUnavailable)
		}
		if !strings.Contains(recorder.Body.String(), "service unavailable") {
			t.Fatalf("body = %q, want service unavailable message", recorder.Body.String())
		}
	})
}

// TestReplaceRejectsInvalidRules verifies snapshot compilation errors.
// TestReplaceRejectsInvalidRules 验证快照编译错误。
func TestReplaceRejectsInvalidRules(t *testing.T) {
	controller := mustController(t, Options{Enabled: true, DefaultAction: "deny"})
	installRules(t, controller, denyRule("valid", models.AccessTypeIP, "10.0.0.1"))

	tests := []struct {
		name string
		rule *models.AccessRule
	}{
		{name: "unknown type", rule: &models.AccessRule{ID: "bad", Enabled: true, Type: "mystery", Value: "x"}},
		{name: "invalid ip", rule: denyRule("bad", models.AccessTypeIP, "not-an-ip")},
		{name: "invalid subnet", rule: denyRule("bad", models.AccessTypeSubnet, "10.0.0.0/33")},
		{name: "invalid regex", rule: denyRule("bad", models.AccessTypeRegex, "(")},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := controller.Replace([]*models.AccessRule{tc.rule})
			if !errors.Is(err, models.ErrInvalidAccessRule) {
				t.Fatalf("Replace() error = %v, want models.ErrInvalidAccessRule", err)
			}
			decision := controller.AllowIP(netip.MustParseAddr("10.0.0.1"))
			if !decision.Matched || decision.Allowed {
				t.Fatalf("failed Replace() damaged the previous snapshot: %+v", decision)
			}
		})
	}

	disabledInvalid := denyRule("disabled", models.AccessTypeIP, "not-an-ip")
	disabledInvalid.Enabled = false
	if err := controller.Replace([]*models.AccessRule{nil, disabledInvalid}); err != nil {
		t.Fatalf("Replace() with skipped rules unexpected error: %v", err)
	}
	if decision := controller.AllowIP(netip.MustParseAddr("10.0.0.1")); decision.Matched {
		t.Fatalf("skipped rules were compiled: %+v", decision)
	}
}

// TestNormalizeHostHeader verifies Host header normalization.
// TestNormalizeHostHeader 验证 Host 头归一化。
func TestNormalizeHostHeader(t *testing.T) {
	tests := []struct {
		name string
		host string
		want string
	}{
		{name: "empty", host: "", want: ""},
		{name: "whitespace", host: "   ", want: ""},
		{name: "host and port", host: "Example.COM:8080", want: "example.com"},
		{name: "trailing dot", host: "example.com.", want: "example.com"},
		{name: "ipv4 and port", host: "192.0.2.1:53", want: "192.0.2.1"},
		{name: "bracketed ipv6 and port", host: "[2001:DB8::1]:8080", want: "2001:db8::1"},
		{name: "bracketed ipv6 without port", host: "[::1]", want: "::1"},
		{name: "plain host", host: "localhost", want: "localhost"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := normalizeHostHeader(tc.host); got != tc.want {
				t.Fatalf("normalizeHostHeader(%q) = %q, want %q", tc.host, got, tc.want)
			}
		})
	}
}

// TestParseRemoteAddr verifies remote address parsing.
// TestParseRemoteAddr 验证远端地址解析。
func TestParseRemoteAddr(t *testing.T) {
	tests := []struct {
		name  string
		input string
		want  string
		valid bool
	}{
		{name: "ipv4 and port", input: "192.0.2.1:80", want: "192.0.2.1", valid: true},
		{name: "ipv6 and port", input: "[2001:db8::1]:443", want: "2001:db8::1", valid: true},
		{name: "ipv4 only", input: "192.0.2.1", want: "192.0.2.1", valid: true},
		{name: "ipv6 only", input: "2001:db8::1", want: "2001:db8::1", valid: true},
		{name: "non-numeric port", input: "192.0.2.1:badport", want: "192.0.2.1", valid: true},
		{name: "empty", input: "", valid: false},
		{name: "whitespace", input: "   ", valid: false},
		{name: "hostname", input: "hostname:80", valid: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			addr := parseRemoteAddr(tc.input)
			if addr.IsValid() != tc.valid {
				t.Fatalf("parseRemoteAddr(%q) valid = %v, want %v", tc.input, addr.IsValid(), tc.valid)
			}
			if tc.valid && addr.String() != tc.want {
				t.Fatalf("parseRemoteAddr(%q) = %s, want %s", tc.input, addr, tc.want)
			}
		})
	}
}

// TestMatchDomain verifies exact and wildcard domain semantics.
// TestMatchDomain 验证精确与通配域名语义。
func TestMatchDomain(t *testing.T) {
	tests := []struct {
		name     string
		host     string
		domain   string
		wildcard bool
		want     bool
	}{
		{name: "exact match", host: "example.com", domain: "example.com", want: true},
		{name: "exact does not match subdomain", host: "sub.example.com", domain: "example.com", want: false},
		{name: "wildcard matches subdomain", host: "sub.example.com", domain: "example.com", wildcard: true, want: true},
		{name: "wildcard matches deeper subdomain", host: "a.b.example.com", domain: "example.com", wildcard: true, want: true},
		{name: "wildcard excludes apex", host: "example.com", domain: "example.com", wildcard: true, want: false},
		{name: "wildcard suffix trap", host: "notexample.com", domain: "example.com", wildcard: true, want: false},
		{name: "different domain", host: "other.test", domain: "example.com", want: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := matchDomain(tc.host, tc.domain, tc.wildcard); got != tc.want {
				t.Fatalf("matchDomain(%q, %q, %v) = %v, want %v", tc.host, tc.domain, tc.wildcard, got, tc.want)
			}
		})
	}
}

// TestConcurrentEvaluateAndReplace verifies snapshot replacement under load.
// TestConcurrentEvaluateAndReplace 验证并发负载下的快照替换。
func TestConcurrentEvaluateAndReplace(t *testing.T) {
	controller := mustController(t, Options{Enabled: true, DefaultAction: "allow"})
	installRules(t, controller, denyRule("deny-10", models.AccessTypeSubnet, "10.0.0.0/8"))
	address := netip.MustParseAddr("10.1.2.3")

	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				decision := controller.AllowIP(address)
				if decision.Err != nil {
					t.Errorf("Evaluate() unexpected error: %v", decision.Err)
					return
				}
			}
		}()
	}
	wg.Add(2)
	go func() {
		defer wg.Done()
		rules := []*models.AccessRule{denyRule("deny-10", models.AccessTypeSubnet, "10.0.0.0/8")}
		for j := 0; j < 200; j++ {
			if err := controller.Replace(rules); err != nil {
				t.Errorf("Replace() unexpected error: %v", err)
				return
			}
		}
	}()
	go func() {
		defer wg.Done()
		for j := 0; j < 200; j++ {
			_ = controller.Status()
		}
	}()
	wg.Wait()

	decision := controller.AllowIP(address)
	if !decision.Matched || decision.Allowed {
		t.Fatalf("final decision = %+v, want denied", decision)
	}
}

// TestEvaluateGeoMultipleFilesLastWins verifies file order and IPv6 loading.
// TestEvaluateGeoMultipleFilesLastWins 验证多文件顺序与 IPv6 加载。
func TestEvaluateGeoMultipleFilesLastWins(t *testing.T) {
	dir := t.TempDir()
	first := filepath.Join(dir, "geo-1.json")
	second := filepath.Join(dir, "geo-2.json")
	if err := os.WriteFile(first, []byte(`{"CN":["198.51.100.0/24"]}`), 0o600); err != nil {
		t.Fatalf("write first geo file: %v", err)
	}
	if err := os.WriteFile(second, []byte(`{"US":["198.51.100.0/24"],"ZZ":["2001:db8:200::/48"]}`), 0o600); err != nil {
		t.Fatalf("write second geo file: %v", err)
	}
	controller := mustController(t, Options{Enabled: true, DefaultAction: "allow", GeoFiles: []string{first, second}})
	installRules(t, controller,
		allowRule("geo-cn", models.AccessTypeGeo, "CN"),
		denyRule("geo-us", models.AccessTypeGeo, "US"),
		allowRule("geo-zz", models.AccessTypeGeo, "ZZ"),
	)
	if decision := controller.AllowIP(netip.MustParseAddr("198.51.100.7")); decision.RuleID != "geo-us" || decision.Allowed {
		t.Fatalf("overlap decision = %+v, want last file US deny", decision)
	}
	if decision := controller.AllowIP(netip.MustParseAddr("2001:db8:200::1")); decision.RuleID != "geo-zz" || !decision.Allowed {
		t.Fatalf("IPv6 decision = %+v, want ZZ allow", decision)
	}
}

// TestLoadGeoFilesRejectsEmptyIndex verifies all-invalid GEO data fails closed.
// TestLoadGeoFilesRejectsEmptyIndex 验证全部无效的 GEO 数据失败关闭。
func TestLoadGeoFilesRejectsEmptyIndex(t *testing.T) {
	path := filepath.Join(t.TempDir(), "bad-geo.json")
	if err := os.WriteFile(path, []byte(`{"C":["not-a-prefix"],"TOOLONG":["198.51.100.0/24"]}`), 0o600); err != nil {
		t.Fatalf("write geo file: %v", err)
	}
	if _, err := New(Options{GeoFiles: []string{path}}); !errors.Is(err, ErrGeoData) {
		t.Fatalf("New() error = %v, want ErrGeoData", err)
	}
}
