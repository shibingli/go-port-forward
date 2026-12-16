package models

import (
	"errors"
	"strings"
	"testing"
)

// validCreateRequest returns a valid create-rule fixture.
// validCreateRequest 返回有效的创建规则夹具。
func validCreateRequest() *CreateRuleRequest {
	return &CreateRuleRequest{
		Name:       "web",
		Protocol:   ProtocolTCP,
		TargetAddr: "10.0.0.10",
		ListenPort: 18080,
		TargetPort: 9000,
	}
}

// validForwardRule returns a valid persisted-rule fixture.
// validForwardRule 返回有效的持久化规则夹具。
func validForwardRule() *ForwardRule {
	return &ForwardRule{
		ID:         NewID(),
		Name:       "rule",
		Protocol:   ProtocolTCP,
		TargetAddr: "10.0.0.10",
		ListenPort: 18080,
		TargetPort: 9000,
		Enabled:    true,
	}
}

// validHTTPCreateRequest returns a valid HTTP create-rule fixture.
// validHTTPCreateRequest 返回有效的 HTTP 创建规则夹具。
func validHTTPCreateRequest() *CreateRuleRequest {
	return &CreateRuleRequest{
		Name:       "http-rule",
		Protocol:   ProtocolHTTP,
		ListenAddr: "127.0.0.1",
		TargetAddr: "example.com",
		ListenPort: 18080,
		TargetPort: 9000,
	}
}

// TestNormalizeProtocol verifies protocol lowercase and trim normalization.
// TestNormalizeProtocol 验证协议小写与去空白归一化。
func TestNormalizeProtocol(t *testing.T) {
	tests := []struct {
		name     string
		protocol Protocol
		want     Protocol
	}{
		{name: "lowercase", protocol: ProtocolTCP, want: ProtocolTCP},
		{name: "uppercase and spaces", protocol: " TCP ", want: ProtocolTCP},
		{name: "mixed case both", protocol: "Both", want: ProtocolBoth},
		{name: "http uppercase", protocol: "HTTP", want: ProtocolHTTP},
		{name: "empty", protocol: "", want: ""},
		{name: "whitespace only", protocol: "  ", want: ""},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := NormalizeProtocol(tc.protocol); got != tc.want {
				t.Fatalf("NormalizeProtocol(%q) = %q, want %q", tc.protocol, got, tc.want)
			}
		})
	}
}

// TestValidProtocol verifies accepted and rejected protocol selections.
// TestValidProtocol 验证协议选择的接受与拒绝。
func TestValidProtocol(t *testing.T) {
	tests := []struct {
		name     string
		protocol Protocol
		want     bool
	}{
		{name: "tcp", protocol: ProtocolTCP, want: true},
		{name: "udp", protocol: ProtocolUDP, want: true},
		{name: "both", protocol: ProtocolBoth, want: true},
		{name: "http", protocol: ProtocolHTTP, want: true},
		{name: "https", protocol: ProtocolHTTPS, want: true},
		{name: "uppercase tcp", protocol: " TCP ", want: true},
		{name: "empty", protocol: "", want: false},
		{name: "unknown", protocol: "sctp", want: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := ValidProtocol(tc.protocol); got != tc.want {
				t.Fatalf("ValidProtocol(%q) = %v, want %v", tc.protocol, got, tc.want)
			}
		})
	}
}

// TestIsL7Protocol verifies HTTP/HTTPS classification.
// TestIsL7Protocol 验证 HTTP/HTTPS 分类。
func TestIsL7Protocol(t *testing.T) {
	tests := []struct {
		name     string
		protocol Protocol
		want     bool
	}{
		{name: "http", protocol: ProtocolHTTP, want: true},
		{name: "https uppercase", protocol: "HTTPS", want: true},
		{name: "tcp", protocol: ProtocolTCP, want: false},
		{name: "both", protocol: ProtocolBoth, want: false},
		{name: "empty", protocol: "", want: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := IsL7Protocol(tc.protocol); got != tc.want {
				t.Fatalf("IsL7Protocol(%q) = %v, want %v", tc.protocol, got, tc.want)
			}
		})
	}
}

// TestProtocolsOverlap verifies transport overlap semantics.
// TestProtocolsOverlap 验证传输层重叠语义。
func TestProtocolsOverlap(t *testing.T) {
	tests := []struct {
		name string
		a    Protocol
		b    Protocol
		want bool
	}{
		{name: "tcp tcp", a: ProtocolTCP, b: ProtocolTCP, want: true},
		{name: "tcp udp", a: ProtocolTCP, b: ProtocolUDP, want: false},
		{name: "both udp", a: ProtocolBoth, b: ProtocolUDP, want: true},
		{name: "http tcp", a: ProtocolHTTP, b: ProtocolTCP, want: true},
		{name: "https both", a: ProtocolHTTPS, b: ProtocolBoth, want: true},
		{name: "udp http", a: ProtocolUDP, b: ProtocolHTTP, want: false},
		{name: "invalid tcp", a: "sctp", b: ProtocolTCP, want: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := ProtocolsOverlap(tc.a, tc.b); got != tc.want {
				t.Fatalf("ProtocolsOverlap(%q, %q) = %v, want %v", tc.a, tc.b, got, tc.want)
			}
		})
	}
}

// TestIncludesProtocol verifies transport membership checks.
// TestIncludesProtocol 验证传输层成员关系检查。
func TestIncludesProtocol(t *testing.T) {
	tests := []struct {
		name      string
		selection Protocol
		transport Protocol
		want      bool
	}{
		{name: "tcp includes tcp", selection: ProtocolTCP, transport: ProtocolTCP, want: true},
		{name: "tcp excludes udp", selection: ProtocolTCP, transport: ProtocolUDP, want: false},
		{name: "both includes tcp", selection: ProtocolBoth, transport: ProtocolTCP, want: true},
		{name: "both includes udp", selection: ProtocolBoth, transport: ProtocolUDP, want: true},
		{name: "http includes tcp", selection: ProtocolHTTP, transport: ProtocolTCP, want: true},
		{name: "udp excludes http", selection: ProtocolUDP, transport: ProtocolHTTP, want: false},
		{name: "invalid selection", selection: "sctp", transport: ProtocolTCP, want: false},
		{name: "selection normalization", selection: " BOTH ", transport: " UDP ", want: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := IncludesProtocol(tc.selection, tc.transport); got != tc.want {
				t.Fatalf("IncludesProtocol(%q, %q) = %v, want %v", tc.selection, tc.transport, got, tc.want)
			}
		})
	}
}

// TestNormalizeListenAddr verifies bind address canonicalization.
// TestNormalizeListenAddr 验证绑定地址规范化。
func TestNormalizeListenAddr(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    string
		wantErr bool
	}{
		{name: "empty defaults to wildcard", input: "", want: "0.0.0.0"},
		{name: "blank defaults to wildcard", input: "   ", want: "0.0.0.0"},
		{name: "star defaults to wildcard", input: " * ", want: "0.0.0.0"},
		{name: "ipv4 literal trimmed", input: " 127.0.0.1 ", want: "127.0.0.1"},
		{name: "ipv6 any", input: "::", want: "::"},
		{name: "bracketed ipv6 loopback", input: "[::1]", want: "::1"},
		{name: "bracketed ipv6 canonicalized", input: "[2001:0DB8::1]", want: "2001:db8::1"},
		{name: "host lowercased", input: "Example.COM", want: "example.com"},
		{name: "hostname with hyphen", input: "web-01.example.com", want: "web-01.example.com"},
		{name: "space inside", input: "bad host", wantErr: true},
		{name: "forward slash", input: "bad/host", wantErr: true},
		{name: "backslash", input: "bad\\host", wantErr: true},
		{name: "control character", input: "bad\x00host", wantErr: true},
		{name: "wildcard hostname", input: "*.example.com", wantErr: true},
		{name: "overlong host", input: strings.Repeat("a", MaxHostLen+1), wantErr: true},
		{name: "leading hyphen label", input: "-bad.example.com", wantErr: true},
		{name: "trailing hyphen label", input: "bad-.example.com", wantErr: true},
		{name: "empty label", input: "bad..example.com", wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := NormalizeListenAddr(tc.input)
			if tc.wantErr {
				if !errors.Is(err, ErrValidation) {
					t.Fatalf("NormalizeListenAddr(%q) error = %v, want ErrValidation", tc.input, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("NormalizeListenAddr(%q) unexpected error: %v", tc.input, err)
			}
			if got != tc.want {
				t.Fatalf("NormalizeListenAddr(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

// TestNormalizeTargetAddr verifies upstream address canonicalization.
// TestNormalizeTargetAddr 验证上游地址规范化。
func TestNormalizeTargetAddr(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    string
		wantErr bool
	}{
		{name: "hostname lowercased", input: "Example.COM", want: "example.com"},
		{name: "ipv4 trimmed", input: " 10.0.0.1 ", want: "10.0.0.1"},
		{name: "ipv6 loopback", input: "::1", want: "::1"},
		{name: "empty", input: "", wantErr: true},
		{name: "wildcard", input: "*", wantErr: true},
		{name: "ipv4 unspecified", input: "0.0.0.0", wantErr: true},
		{name: "ipv6 unspecified", input: "::", wantErr: true},
		{name: "bracketed ipv6 unspecified", input: "[::]", wantErr: true},
		{name: "space inside", input: "bad host", wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := NormalizeTargetAddr(tc.input)
			if tc.wantErr {
				if !errors.Is(err, ErrValidation) {
					t.Fatalf("NormalizeTargetAddr(%q) error = %v, want ErrValidation", tc.input, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("NormalizeTargetAddr(%q) unexpected error: %v", tc.input, err)
			}
			if got != tc.want {
				t.Fatalf("NormalizeTargetAddr(%q) = %q, want %q", tc.input, got, tc.want)
			}
		})
	}
}

// TestValidateCreateRuleRequestNormalizes verifies defaults and field normalization.
// TestValidateCreateRuleRequestNormalizes 验证默认值与字段归一化。
func TestValidateCreateRuleRequestNormalizes(t *testing.T) {
	req := &CreateRuleRequest{
		Name:       "  web  ",
		Comment:    "  note  ",
		ListenAddr: " * ",
		Protocol:   " TCP ",
		TargetAddr: " Example.COM ",
		ListenPort: 1,
		TargetPort: 65535,
	}

	if err := ValidateCreateRuleRequest(req); err != nil {
		t.Fatalf("ValidateCreateRuleRequest() unexpected error: %v", err)
	}
	if req.Name != "web" {
		t.Fatalf("Name = %q, want %q", req.Name, "web")
	}
	if req.Comment != "note" {
		t.Fatalf("Comment = %q, want %q", req.Comment, "note")
	}
	if req.ListenAddr != "0.0.0.0" {
		t.Fatalf("ListenAddr = %q, want %q", req.ListenAddr, "0.0.0.0")
	}
	if req.Protocol != ProtocolTCP {
		t.Fatalf("Protocol = %q, want %q", req.Protocol, ProtocolTCP)
	}
	if req.TargetAddr != "example.com" {
		t.Fatalf("TargetAddr = %q, want %q", req.TargetAddr, "example.com")
	}
	if !req.EnabledValue() {
		t.Fatal("EnabledValue() = false, want default true")
	}
	if req.FirewallValue() {
		t.Fatal("FirewallValue() = true, want default false")
	}

	req.Protocol = ""
	if err := ValidateCreateRuleRequest(req); err != nil {
		t.Fatalf("ValidateCreateRuleRequest() with empty protocol unexpected error: %v", err)
	}
	if req.Protocol != ProtocolTCP {
		t.Fatalf("Protocol after empty default = %q, want %q", req.Protocol, ProtocolTCP)
	}
}

// TestValidateCreateRuleRequestRejects verifies invalid create-rule input.
// TestValidateCreateRuleRequestRejects 验证无效创建规则输入。
func TestValidateCreateRuleRequestRejects(t *testing.T) {
	tests := []struct {
		name string
		req  func() *CreateRuleRequest
		want error
	}{
		{name: "nil request", req: func() *CreateRuleRequest { return nil }, want: ErrValidation},
		{name: "empty name", req: func() *CreateRuleRequest {
			r := validCreateRequest()
			r.Name = "   "
			return r
		}, want: ErrValidation},
		{name: "overlong name", req: func() *CreateRuleRequest {
			r := validCreateRequest()
			r.Name = strings.Repeat("x", MaxNameLen+1)
			return r
		}, want: ErrValidation},
		{name: "name with path separator", req: func() *CreateRuleRequest {
			r := validCreateRequest()
			r.Name = "web/ui"
			return r
		}, want: ErrValidation},
		{name: "name with control character", req: func() *CreateRuleRequest {
			r := validCreateRequest()
			r.Name = "web\tui"
			return r
		}, want: ErrValidation},
		{name: "overlong comment", req: func() *CreateRuleRequest {
			r := validCreateRequest()
			r.Comment = strings.Repeat("x", MaxCommentLen+1)
			return r
		}, want: ErrValidation},
		{name: "comment with control character", req: func() *CreateRuleRequest {
			r := validCreateRequest()
			r.Comment = "note\x01"
			return r
		}, want: ErrValidation},
		{name: "listen port negative", req: func() *CreateRuleRequest {
			r := validCreateRequest()
			r.ListenPort = -1
			return r
		}, want: ErrValidation},
		{name: "listen port too large", req: func() *CreateRuleRequest {
			r := validCreateRequest()
			r.ListenPort = 65536
			return r
		}, want: ErrValidation},
		{name: "target port zero", req: func() *CreateRuleRequest {
			r := validCreateRequest()
			r.TargetPort = 0
			return r
		}, want: ErrValidation},
		{name: "target port too large", req: func() *CreateRuleRequest {
			r := validCreateRequest()
			r.TargetPort = 65536
			return r
		}, want: ErrValidation},
		{name: "invalid protocol", req: func() *CreateRuleRequest {
			r := validCreateRequest()
			r.Protocol = "icmp"
			return r
		}, want: ErrValidation},
		{name: "empty target", req: func() *CreateRuleRequest {
			r := validCreateRequest()
			r.TargetAddr = ""
			return r
		}, want: ErrValidation},
		{name: "wildcard target", req: func() *CreateRuleRequest {
			r := validCreateRequest()
			r.TargetAddr = "*"
			return r
		}, want: ErrValidation},
		{name: "unspecified target", req: func() *CreateRuleRequest {
			r := validCreateRequest()
			r.TargetAddr = "0.0.0.0"
			return r
		}, want: ErrValidation},
		{name: "invalid listen address", req: func() *CreateRuleRequest {
			r := validCreateRequest()
			r.ListenAddr = "bad host"
			return r
		}, want: ErrValidation},
		{name: "loop same address", req: func() *CreateRuleRequest {
			r := validCreateRequest()
			r.ListenAddr = "127.0.0.1"
			r.TargetAddr = "127.0.0.1"
			r.ListenPort = 8080
			r.TargetPort = 8080
			return r
		}, want: ErrLoop},
		{name: "loop wildcard to loopback", req: func() *CreateRuleRequest {
			r := validCreateRequest()
			r.ListenAddr = ""
			r.TargetAddr = "localhost"
			r.ListenPort = 8080
			r.TargetPort = 8080
			return r
		}, want: ErrLoop},
		{name: "loop loopback pair", req: func() *CreateRuleRequest {
			r := validCreateRequest()
			r.ListenAddr = "127.0.0.1"
			r.TargetAddr = "127.0.0.2"
			r.ListenPort = 8080
			r.TargetPort = 8080
			return r
		}, want: ErrLoop},
		{name: "loop ipv6 wildcard", req: func() *CreateRuleRequest {
			r := validCreateRequest()
			r.ListenAddr = "::"
			r.TargetAddr = "::1"
			r.ListenPort = 8080
			r.TargetPort = 8080
			return r
		}, want: ErrLoop},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateCreateRuleRequest(tc.req())
			if !errors.Is(err, tc.want) {
				t.Fatalf("ValidateCreateRuleRequest() error = %v, want %v", err, tc.want)
			}
		})
	}
}

// TestValidateCreateRuleRequestAllowsNonLoop verifies accepted non-loop combinations.
// TestValidateCreateRuleRequestAllowsNonLoop 验证允许的非环回组合。
func TestValidateCreateRuleRequestAllowsNonLoop(t *testing.T) {
	tests := []struct {
		name       string
		listenAddr string
		targetAddr string
		listenPort int
		targetPort int
	}{
		{name: "wildcard listen to remote target", listenAddr: "", targetAddr: "192.168.1.10", listenPort: 8080, targetPort: 8080},
		{name: "loopback with different port", listenAddr: "127.0.0.1", targetAddr: "127.0.0.1", listenPort: 8080, targetPort: 8081},
		{name: "loopback pair different port", listenAddr: "127.0.0.1", targetAddr: "127.0.0.2", listenPort: 8080, targetPort: 8081},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := validCreateRequest()
			req.ListenAddr = tc.listenAddr
			req.TargetAddr = tc.targetAddr
			req.ListenPort = tc.listenPort
			req.TargetPort = tc.targetPort
			if err := ValidateCreateRuleRequest(req); err != nil {
				t.Fatalf("ValidateCreateRuleRequest() unexpected error: %v", err)
			}
		})
	}
}

// TestValidateForwardRuleNormalizes verifies persisted-rule normalization.
// TestValidateForwardRuleNormalizes 验证持久化规则归一化。
func TestValidateForwardRuleNormalizes(t *testing.T) {
	rule := validForwardRule()
	rule.Name = " rule "
	rule.Comment = " note "
	rule.ListenAddr = " * "
	rule.Protocol = " UDP "
	rule.TargetAddr = " Example.COM "
	rule.Status = StatusActive
	rule.ErrorMsg = "boom"
	rule.BytesIn = 10
	rule.BytesOut = 20
	rule.ActiveConns = 3
	rule.TotalConns = 4
	rule.RejectedConns = 5
	rule.DroppedPackets = 6

	if err := ValidateForwardRule(rule); err != nil {
		t.Fatalf("ValidateForwardRule() unexpected error: %v", err)
	}
	if rule.Name != "rule" || rule.Comment != "note" {
		t.Fatalf("name/comment = %q/%q, want rule/note", rule.Name, rule.Comment)
	}
	if rule.ListenAddr != "0.0.0.0" {
		t.Fatalf("ListenAddr = %q, want %q", rule.ListenAddr, "0.0.0.0")
	}
	if rule.Protocol != ProtocolUDP {
		t.Fatalf("Protocol = %q, want %q", rule.Protocol, ProtocolUDP)
	}
	if rule.TargetAddr != "example.com" {
		t.Fatalf("TargetAddr = %q, want %q", rule.TargetAddr, "example.com")
	}
	if rule.Status != StatusActive || rule.ErrorMsg != "boom" || rule.BytesIn != 10 {
		t.Fatal("ValidateForwardRule modified runtime fields")
	}

	legacy := validForwardRule()
	legacy.ID = "550e8400-e29b-41d4-a716-446655440000"
	if err := ValidateForwardRule(legacy); err != nil {
		t.Fatalf("ValidateForwardRule() legacy UUID unexpected error: %v", err)
	}
}

// TestValidateForwardRuleRejects verifies invalid persisted rules.
// TestValidateForwardRuleRejects 验证无效持久化规则。
func TestValidateForwardRuleRejects(t *testing.T) {
	tests := []struct {
		name string
		rule func() *ForwardRule
		want error
	}{
		{name: "nil rule", rule: func() *ForwardRule { return nil }, want: ErrValidation},
		{name: "empty id", rule: func() *ForwardRule {
			r := validForwardRule()
			r.ID = ""
			return r
		}, want: ErrValidation},
		{name: "invalid id character", rule: func() *ForwardRule {
			r := validForwardRule()
			r.ID = "bad$id"
			return r
		}, want: ErrInvalidID},
		{name: "overlong id", rule: func() *ForwardRule {
			r := validForwardRule()
			r.ID = strings.Repeat("A", 65)
			return r
		}, want: ErrInvalidID},
		{name: "id with space", rule: func() *ForwardRule {
			r := validForwardRule()
			r.ID = "bad id"
			return r
		}, want: ErrInvalidID},
		{name: "loop", rule: func() *ForwardRule {
			r := validForwardRule()
			r.ListenAddr = "127.0.0.1"
			r.TargetAddr = "127.0.0.1"
			r.ListenPort = 8080
			r.TargetPort = 8080
			return r
		}, want: ErrLoop},
		{name: "invalid target", rule: func() *ForwardRule {
			r := validForwardRule()
			r.TargetAddr = "::"
			return r
		}, want: ErrValidation},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateForwardRule(tc.rule())
			if !errors.Is(err, tc.want) {
				t.Fatalf("ValidateForwardRule() error = %v, want %v", err, tc.want)
			}
		})
	}
}

// TestCreateRuleRequestFlagValues verifies nil-default flag accessors.
// TestCreateRuleRequestFlagValues 验证 nil 默认标志访问器。
func TestCreateRuleRequestFlagValues(t *testing.T) {
	enabled := false
	firewall := true

	tests := []struct {
		name         string
		req          *CreateRuleRequest
		wantEnabled  bool
		wantFirewall bool
	}{
		{name: "nil request", req: nil, wantEnabled: true, wantFirewall: false},
		{name: "nil flags", req: &CreateRuleRequest{}, wantEnabled: true, wantFirewall: false},
		{name: "explicit flags", req: &CreateRuleRequest{Enabled: &enabled, AddFirewall: &firewall}, wantEnabled: false, wantFirewall: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.req.EnabledValue(); got != tc.wantEnabled {
				t.Fatalf("EnabledValue() = %v, want %v", got, tc.wantEnabled)
			}
			if got := tc.req.FirewallValue(); got != tc.wantFirewall {
				t.Fatalf("FirewallValue() = %v, want %v", got, tc.wantFirewall)
			}
		})
	}
}

// TestNormalizeL7Defaults verifies HTTP/HTTPS defaults and WAF mode normalization.
// TestNormalizeL7Defaults 验证 HTTP/HTTPS 默认值与 WAF 模式归一化。
func TestNormalizeL7Defaults(t *testing.T) {
	req := validHTTPCreateRequest()
	if err := ValidateCreateRuleRequest(req); err != nil {
		t.Fatalf("ValidateCreateRuleRequest() unexpected error: %v", err)
	}
	if req.TargetScheme != string(ProtocolHTTP) {
		t.Fatalf("TargetScheme = %q, want %q", req.TargetScheme, ProtocolHTTP)
	}
	if req.WAFMode != WAFModeOff {
		t.Fatalf("WAFMode = %q, want %q", req.WAFMode, WAFModeOff)
	}

	upstream := validHTTPCreateRequest()
	upstream.TargetScheme = " HTTPS "
	if err := ValidateCreateRuleRequest(upstream); err != nil {
		t.Fatalf("ValidateCreateRuleRequest() https upstream unexpected error: %v", err)
	}
	if upstream.TargetScheme != string(ProtocolHTTPS) {
		t.Fatalf("TargetScheme = %q, want %q", upstream.TargetScheme, ProtocolHTTPS)
	}

	wafModes := []struct {
		name     string
		enabled  bool
		mode     string
		wantMode string
	}{
		{name: "enabled default block", enabled: true, mode: "", wantMode: WAFModeBlock},
		{name: "enabled detect trimmed", enabled: true, mode: " DETECT ", wantMode: WAFModeDetect},
		{name: "disabled default off", enabled: false, mode: "", wantMode: WAFModeOff},
		{name: "disabled block becomes off", enabled: false, mode: "block", wantMode: WAFModeOff},
		{name: "disabled detect becomes off", enabled: false, mode: "detect", wantMode: WAFModeOff},
	}

	for _, tc := range wafModes {
		t.Run(tc.name, func(t *testing.T) {
			r := validHTTPCreateRequest()
			r.WAFEnabled = tc.enabled
			r.WAFMode = tc.mode
			if err := ValidateCreateRuleRequest(r); err != nil {
				t.Fatalf("ValidateCreateRuleRequest() unexpected error: %v", err)
			}
			if r.WAFMode != tc.wantMode {
				t.Fatalf("WAFMode = %q, want %q", r.WAFMode, tc.wantMode)
			}
		})
	}
}

// TestNormalizeL7Rejects verifies invalid HTTP/HTTPS, TLS, and WAF options.
// TestNormalizeL7Rejects 验证无效 HTTP/HTTPS、TLS 与 WAF 选项。
func TestNormalizeL7Rejects(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*CreateRuleRequest)
	}{
		{name: "https listener without certificates", mutate: func(r *CreateRuleRequest) {
			r.Protocol = ProtocolHTTPS
		}},
		{name: "https listener without key", mutate: func(r *CreateRuleRequest) {
			r.Protocol = ProtocolHTTPS
			r.TLSCertFile = "/certs/server.pem"
		}},
		{name: "invalid target scheme", mutate: func(r *CreateRuleRequest) {
			r.TargetScheme = "ftp"
		}},
		{name: "certificate control character", mutate: func(r *CreateRuleRequest) {
			r.TLSCertFile = "cert\x00.pem"
		}},
		{name: "certificate path too long", mutate: func(r *CreateRuleRequest) {
			r.TLSCertFile = strings.Repeat("a", 1025)
		}},
		{name: "waf enabled with off mode", mutate: func(r *CreateRuleRequest) {
			r.WAFEnabled = true
			r.WAFMode = WAFModeOff
		}},
		{name: "waf enabled with unknown mode", mutate: func(r *CreateRuleRequest) {
			r.WAFEnabled = true
			r.WAFMode = "monitor"
		}},
		{name: "waf disabled with unknown mode", mutate: func(r *CreateRuleRequest) {
			r.WAFMode = "monitor"
		}},
		{name: "empty waf rule file", mutate: func(r *CreateRuleRequest) {
			r.WAFRuleFiles = []string{"  "}
		}},
		{name: "too many waf rule files", mutate: func(r *CreateRuleRequest) {
			r.WAFRuleFiles = make([]string, 65)
			for i := range r.WAFRuleFiles {
				r.WAFRuleFiles[i] = "rules.conf"
			}
		}},
		{name: "waf rule file too long", mutate: func(r *CreateRuleRequest) {
			r.WAFRuleFiles = []string{strings.Repeat("a", 1025)}
		}},
		{name: "too many waf directives", mutate: func(r *CreateRuleRequest) {
			r.WAFDirectives = make([]string, 513)
		}},
		{name: "waf directive too long", mutate: func(r *CreateRuleRequest) {
			r.WAFDirectives = []string{strings.Repeat("a", (64<<10)+1)}
		}},
		{name: "waf exclude path without slash", mutate: func(r *CreateRuleRequest) {
			r.WAFExcludePaths = []string{"admin"}
		}},
		{name: "too many waf exclude paths", mutate: func(r *CreateRuleRequest) {
			r.WAFExcludePaths = make([]string, 65)
			for i := range r.WAFExcludePaths {
				r.WAFExcludePaths[i] = "/admin"
			}
		}},
		{name: "waf exclude path too long", mutate: func(r *CreateRuleRequest) {
			r.WAFExcludePaths = []string{strings.Repeat("/a", 129)}
		}},
		{name: "waf body limit below minimum", mutate: func(r *CreateRuleRequest) {
			r.WAFRequestBodyLimit = 1023
		}},
		{name: "waf body limit above maximum", mutate: func(r *CreateRuleRequest) {
			r.WAFRequestBodyLimit = (64 << 20) + 1
		}},
		{name: "waf body limit negative", mutate: func(r *CreateRuleRequest) {
			r.WAFRequestBodyLimit = -1
		}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			req := validHTTPCreateRequest()
			tc.mutate(req)
			if err := ValidateCreateRuleRequest(req); !errors.Is(err, ErrValidation) {
				t.Fatalf("ValidateCreateRuleRequest() error = %v, want ErrValidation", err)
			}
		})
	}

	t.Run("valid https listener and waf options", func(t *testing.T) {
		req := validHTTPCreateRequest()
		req.Protocol = ProtocolHTTPS
		req.TLSCertFile = " /certs/server.pem "
		req.TLSKeyFile = " /certs/server.key "
		req.UpstreamRootCAFile = " /certs/root.pem "
		req.UpstreamServerName = " upstream.example.com "
		req.WAFEnabled = true
		req.WAFRuleFiles = []string{" /rules/a.conf "}
		req.WAFDirectives = []string{" SecRuleEngine On ", ""}
		req.WAFExcludePaths = []string{" /health "}
		req.WAFRequestBodyLimit = 1024
		if err := ValidateCreateRuleRequest(req); err != nil {
			t.Fatalf("ValidateCreateRuleRequest() unexpected error: %v", err)
		}
		if req.TLSCertFile != "/certs/server.pem" || req.TLSKeyFile != "/certs/server.key" {
			t.Fatalf("TLS paths not trimmed: %q/%q", req.TLSCertFile, req.TLSKeyFile)
		}
		if req.UpstreamRootCAFile != "/certs/root.pem" || req.UpstreamServerName != "upstream.example.com" {
			t.Fatalf("upstream options not trimmed: %q/%q", req.UpstreamRootCAFile, req.UpstreamServerName)
		}
		if req.WAFMode != WAFModeBlock {
			t.Fatalf("WAFMode = %q, want %q", req.WAFMode, WAFModeBlock)
		}
		if req.WAFRuleFiles[0] != "/rules/a.conf" || req.WAFExcludePaths[0] != "/health" {
			t.Fatalf("WAF lists not trimmed: %#v/%#v", req.WAFRuleFiles, req.WAFExcludePaths)
		}
	})

	t.Run("upper body limit accepted", func(t *testing.T) {
		req := validHTTPCreateRequest()
		req.WAFRequestBodyLimit = 64 << 20
		if err := ValidateCreateRuleRequest(req); err != nil {
			t.Fatalf("ValidateCreateRuleRequest() unexpected error: %v", err)
		}
	})
}

// TestNormalizeL7IgnoresL4Options verifies L7 options are untouched for tcp/udp.
// TestNormalizeL7IgnoresL4Options 验证 tcp/udp 不处理 L7 选项。
func TestNormalizeL7IgnoresL4Options(t *testing.T) {
	req := validCreateRequest()
	req.TargetScheme = "ftp"
	req.TLSCertFile = strings.Repeat("x", 2000)
	req.WAFEnabled = true
	req.WAFMode = "monitor"

	if err := ValidateCreateRuleRequest(req); err != nil {
		t.Fatalf("ValidateCreateRuleRequest() unexpected error: %v", err)
	}
	if req.TargetScheme != "ftp" {
		t.Fatalf("TargetScheme = %q, want untouched ftp", req.TargetScheme)
	}
	if req.WAFMode != "monitor" {
		t.Fatalf("WAFMode = %q, want untouched monitor", req.WAFMode)
	}
}

// TestClearRuntimeAndApplyRuntime verifies runtime field isolation.
// TestClearRuntimeAndApplyRuntime 验证运行期字段隔离。
func TestClearRuntimeAndApplyRuntime(t *testing.T) {
	rule := &ForwardRule{
		Status:         StatusActive,
		ErrorMsg:       "boom",
		BytesIn:        1,
		BytesOut:       2,
		ActiveConns:    3,
		TotalConns:     4,
		RejectedConns:  5,
		DroppedPackets: 6,
	}
	rule.ClearRuntime()
	if rule.Status != "" || rule.ErrorMsg != "" || rule.BytesIn != 0 || rule.BytesOut != 0 ||
		rule.ActiveConns != 0 || rule.TotalConns != 0 || rule.RejectedConns != 0 || rule.DroppedPackets != 0 {
		t.Fatalf("ClearRuntime left runtime fields: %+v", rule)
	}

	var nilRule *ForwardRule
	nilRule.ClearRuntime()
	nilRule.ApplyRuntime(RuntimeFields{})

	rule.ApplyRuntime(RuntimeFields{
		Status:         StatusError,
		ErrorMsg:       "failed",
		BytesIn:        10,
		BytesOut:       20,
		ActiveConns:    30,
		TotalConns:     40,
		RejectedConns:  50,
		DroppedPackets: 60,
	})
	if rule.Status != StatusError || rule.ErrorMsg != "failed" || rule.BytesIn != 10 || rule.BytesOut != 20 ||
		rule.ActiveConns != 30 || rule.TotalConns != 40 || rule.RejectedConns != 50 || rule.DroppedPackets != 60 {
		t.Fatalf("ApplyRuntime copied wrong values: %+v", rule)
	}
}
