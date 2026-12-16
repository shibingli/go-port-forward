package models

import (
	"errors"
	"testing"

	"github.com/shibingli/ydx/json"
)

// validGroupRequest builds a minimal HTTP group create request.
// validGroupRequest 构建最小 HTTP 群组创建请求。
func validGroupRequest() *CreateRuleRequest {
	return &CreateRuleRequest{
		Name:       "group",
		ListenAddr: "127.0.0.1",
		ListenPort: 0,
		Protocol:   ProtocolHTTP,
		Backends: []Backend{
			{Address: "10.0.0.1", Port: 8080, Weight: 1, Enabled: true},
			{Address: "10.0.0.2", Port: 8080, Weight: 2, Enabled: true},
		},
		LoadBalance: LBLeastConn,
		HealthCheck: &HealthCheck{
			Enabled: true,
			Type:    HealthCheckHTTP,
			Path:    "/healthz",
		},
		HTTPRoutes: []HTTPRoute{{
			Name:           "mobile",
			Priority:       10,
			MatchType:      HTTPRouteUserAgent,
			MatchPattern:   `(?i)mobile`,
			BackendIndexes: []int{1},
		}},
	}
}

// TestBackendEnabledDefault verifies omitted enabled defaults to true and explicit false is preserved.
// TestBackendEnabledDefault 校验 enabled 缺省为 true、显式 false 被保留。
func TestBackendEnabledDefault(t *testing.T) {
	var omitted Backend
	if err := json.Unmarshal([]byte(`{"address":"10.0.0.1","port":80}`), &omitted); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if !omitted.Enabled {
		t.Fatal("omitted enabled = false, want true")
	}
	var explicit Backend
	if err := json.Unmarshal([]byte(`{"address":"10.0.0.1","port":80,"enabled":false}`), &explicit); err != nil {
		t.Fatalf("Unmarshal: %v", err)
	}
	if explicit.Enabled {
		t.Fatal("explicit enabled=false was lost")
	}
}

// TestOptionalHealthCheckNull verifies null clears and omission preserves.
// TestOptionalHealthCheckNull 校验 null 清除、缺省保留。
func TestOptionalHealthCheckNull(t *testing.T) {
	var cleared UpdateRuleRequest
	if err := json.Unmarshal([]byte(`{"health_check":null}`), &cleared); err != nil {
		t.Fatalf("Unmarshal null: %v", err)
	}
	if !cleared.HealthCheck.Present || cleared.HealthCheck.Value != nil {
		t.Fatalf("null health_check = %+v, want present nil", cleared.HealthCheck)
	}
	var omitted UpdateRuleRequest
	if err := json.Unmarshal([]byte(`{}`), &omitted); err != nil {
		t.Fatalf("Unmarshal empty: %v", err)
	}
	if omitted.HealthCheck.Present {
		t.Fatalf("omitted health_check marked present: %+v", omitted.HealthCheck)
	}
}

// TestValidateGroupRequest verifies normalization of groups, health, and routes.
// TestValidateGroupRequest 校验群组、健康检查与路由归一化。
func TestValidateGroupRequest(t *testing.T) {
	request := validGroupRequest()
	if err := ValidateCreateRuleRequest(request); err != nil {
		t.Fatalf("ValidateCreateRuleRequest() unexpected error: %v", err)
	}
	if len(request.HTTPRoutes) != 1 || len(request.HTTPRoutes[0].BackendIDs) != 1 {
		t.Fatalf("route backend IDs = %+v, want resolved index", request.HTTPRoutes)
	}
	if request.HTTPRoutes[0].BackendIDs[0] != request.Backends[1].ID {
		t.Fatalf("route backend = %q, want %q", request.HTTPRoutes[0].BackendIDs[0], request.Backends[1].ID)
	}
	if request.HTTPRoutes[0].BackendIndexes != nil {
		t.Fatalf("BackendIndexes = %v, want cleared", request.HTTPRoutes[0].BackendIndexes)
	}
	request.HTTPRoutes = nil
	if request.ListenPort != 0 {
		t.Fatalf("ListenPort = %d, want 0 for later allocation", request.ListenPort)
	}
	if request.TargetAddr != "" || request.TargetPort != 0 {
		t.Fatalf("target fields = %q/%d, want cleared for group", request.TargetAddr, request.TargetPort)
	}
	if request.LoadBalance != LBLeastConn {
		t.Fatalf("LoadBalance = %q, want least_conn", request.LoadBalance)
	}
	if request.HealthCheck == nil || request.HealthCheck.IntervalSeconds != 10 ||
		request.HealthCheck.TimeoutSeconds != 3 || request.HealthCheck.Method != "HEAD" ||
		len(request.HealthCheck.ExpectedStatus) != 1 || request.HealthCheck.ExpectedStatus[0] != 200 {
		t.Fatalf("health check defaults = %+v", request.HealthCheck)
	}
	for index, backend := range request.Backends {
		if backend.ID == "" || !ValidID(backend.ID) {
			t.Fatalf("backend[%d].ID = %q, want generated ULID", index, backend.ID)
		}
	}
}

// TestValidateGroupRejectsInvalid verifies group boundary validation.
// TestValidateGroupRejectsInvalid 校验群组边界校验。
func TestValidateGroupRejectsInvalid(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*CreateRuleRequest)
	}{
		{name: "duplicate backend", mutate: func(r *CreateRuleRequest) {
			r.Backends[1].Address = r.Backends[0].Address
			r.Backends[1].Port = r.Backends[0].Port
		}},
		{name: "no enabled backend", mutate: func(r *CreateRuleRequest) {
			for index := range r.Backends {
				r.Backends[index].Enabled = false
			}
		}},
		{name: "L4 HTTP route", mutate: func(r *CreateRuleRequest) {
			r.Protocol = ProtocolTCP
			r.HTTPRoutes = []HTTPRoute{{MatchType: HTTPRoutePath, MatchPattern: "/", BackendIDs: []string{"x"}}}
		}},
		{name: "L4 HTTP health", mutate: func(r *CreateRuleRequest) {
			r.Protocol = ProtocolTCP
			r.HealthCheck = &HealthCheck{Enabled: true, Type: HealthCheckHTTP}
		}},
		{name: "bad regex", mutate: func(r *CreateRuleRequest) {
			r.HTTPRoutes = []HTTPRoute{{MatchType: HTTPRoutePath, MatchPattern: "(", BackendIDs: []string{"x"}}}
		}},
		{name: "missing header name", mutate: func(r *CreateRuleRequest) {
			r.HTTPRoutes = []HTTPRoute{{MatchType: HTTPRouteHeader, MatchPattern: "x", BackendIDs: []string{"x"}}}
		}},
		{name: "bad weight", mutate: func(r *CreateRuleRequest) {
			r.Backends[0].Weight = MaxBackendWeight + 1
		}},
	}
	for _, testCase := range tests {
		t.Run(testCase.name, func(t *testing.T) {
			request := validGroupRequest()
			request.HTTPRoutes = nil
			testCase.mutate(request)
			if err := ValidateCreateRuleRequest(request); !errors.Is(err, BackendGroupError) {
				t.Fatalf("ValidateCreateRuleRequest() error = %v, want BackendGroupError", err)
			}
		})
	}
}

// TestGroupRejectsSelfLoop verifies group backends cannot target their own listener.
// TestGroupRejectsSelfLoop 校验群组后端不能指向自身监听端点。
func TestGroupRejectsSelfLoop(t *testing.T) {
	rule := &ForwardRule{
		ID:         NewID(),
		Name:       "loop",
		ListenAddr: "127.0.0.1",
		ListenPort: 19090,
		Protocol:   ProtocolTCP,
		Enabled:    true,
		Backends: []Backend{
			{ID: NewID(), Address: "127.0.0.1", Port: 19090, Weight: 1, Enabled: true},
		},
	}
	if err := ValidateForwardRule(rule); !errors.Is(err, ErrLoop) {
		t.Fatalf("ValidateForwardRule(self-loop) error = %v, want ErrLoop", err)
	}
	wildcard := &ForwardRule{
		ID:         NewID(),
		Name:       "wildcard-loop",
		ListenAddr: "0.0.0.0",
		ListenPort: 19091,
		Protocol:   ProtocolTCP,
		Enabled:    true,
		Backends: []Backend{
			{ID: NewID(), Address: "127.0.0.1", Port: 19091, Weight: 1, Enabled: true},
		},
	}
	if err := ValidateForwardRule(wildcard); !errors.Is(err, ErrLoop) {
		t.Fatalf("ValidateForwardRule(wildcard loop) error = %v, want ErrLoop", err)
	}
}

// TestGroupRejectsL7Zone verifies L7 group backends reject IPv6 zones.
// TestGroupRejectsL7Zone 校验七层群组后端拒绝 IPv6 区域标识。
func TestGroupRejectsL7Zone(t *testing.T) {
	rule := &ForwardRule{
		ID:         NewID(),
		Name:       "zone",
		ListenAddr: "127.0.0.1",
		ListenPort: 19092,
		Protocol:   ProtocolHTTP,
		Enabled:    true,
		Backends: []Backend{
			{ID: NewID(), Address: "fe80::1%eth0", Port: 8080, Weight: 1, Enabled: true},
		},
	}
	if err := ValidateForwardRule(rule); !errors.Is(err, BackendGroupError) {
		t.Fatalf("ValidateForwardRule(zone) error = %v, want BackendGroupError", err)
	}
}

// TestDisabledHealthCheckClears verifies disabled health policies are normalized to nil.
// TestDisabledHealthCheckClears 校验关闭的健康策略归一化为 nil。
func TestDisabledHealthCheckClears(t *testing.T) {
	rule := &ForwardRule{
		ID:         NewID(),
		Name:       "health-off",
		ListenAddr: "127.0.0.1",
		ListenPort: 19093,
		Protocol:   ProtocolTCP,
		Enabled:    true,
		HealthCheck: &HealthCheck{
			Enabled: false,
			Type:    HealthCheckHTTP,
		},
		Backends: []Backend{
			{ID: NewID(), Address: "127.0.0.1", Port: 9000, Weight: 1, Enabled: true},
		},
	}
	if err := ValidateForwardRule(rule); err != nil {
		t.Fatalf("ValidateForwardRule: %v", err)
	}
	if rule.HealthCheck != nil {
		t.Fatalf("HealthCheck = %+v, want nil", rule.HealthCheck)
	}
}

// TestGroupRejectsUnknownFields verifies nested custom decoders stay strict.
// TestGroupRejectsUnknownFields 校验嵌套自定义解码器仍拒绝未知字段。
func TestGroupRejectsUnknownFields(t *testing.T) {
	var request CreateRuleRequest
	body := `{"name":"g","protocol":"tcp","backends":[{"address":"127.0.0.1","port":9000,"wieght":5}]}`
	if err := json.Unmarshal([]byte(body), &request); err == nil {
		t.Fatal("unknown backend field was accepted")
	}
}

// TestValidateGroupRouting verifies a route referencing generated backend IDs.
// TestValidateGroupRouting 校验引用已生成后端 ID 的路由。
func TestValidateGroupRouting(t *testing.T) {
	request := validGroupRequest()
	request.HTTPRoutes = nil
	if err := ValidateCreateRuleRequest(request); err != nil {
		t.Fatalf("initial validation: %v", err)
	}
	request.HTTPRoutes = []HTTPRoute{{
		Name:         "api",
		Priority:     5,
		MatchType:    HTTPRouteHeader,
		MatchName:    "X-Tenant",
		MatchPattern: `^acme$`,
		BackendIDs:   []string{request.Backends[1].ID},
	}}
	if err := ValidateCreateRuleRequest(request); err != nil {
		t.Fatalf("route validation: %v", err)
	}
}
