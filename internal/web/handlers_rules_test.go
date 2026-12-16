package web

import (
	"context"
	"net/http"
	"strings"
	"sync"
	"testing"

	ydxjson "github.com/shibingli/ydx/json"

	"github.com/shibingli/go-port-forward/internal/forward"
	"github.com/shibingli/go-port-forward/internal/models"
)

// TestCreateRuleBodyValidation verifies malformed bodies never reach the rule service.
// TestCreateRuleBodyValidation 校验非法请求体永远不会到达规则服务。
func TestCreateRuleBodyValidation(t *testing.T) {
	counting := &countingRuleService{fake: &fakeRuleService{}}
	server := newWebTestServer(t, testWebConfig(), counting, nil)
	client := newWebTestClient()

	cases := []struct {
		name string
		body string
	}{
		{name: "empty body", body: ""},
		{name: "unknown field", body: `{"name":"x","unknown_field":true}`},
		{name: "multiple objects", body: `{"name":"x"}{"name":"x"}`},
		{name: "array body", body: `[{"name":"x"}]`},
		{name: "invalid field type", body: `{"listen_port":"not-a-number"}`},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			response := doJSONRequest(t, client, http.MethodPost, server.URL+"/api/v1/rules", testCase.body)
			if response.Status < 400 || response.Status > 599 {
				t.Fatalf("status = %d, want a 4xx/5xx rejection (body %q)", response.Status, response.Body)
			}
			envelope := decodeEnvelope(t, response)
			if envelope.Success {
				t.Fatal("envelope.Success = true, want false")
			}
			if envelope.Code == CodeOK {
				t.Fatalf("envelope.Code = %q, want a failure code", envelope.Code)
			}
		})
	}
	if calls := counting.count(); calls != 0 {
		t.Fatalf("AddRule calls for rejected bodies = %d, want 0", calls)
	}

	wrongContentType := doWebRequest(t, client, http.MethodPost, server.URL+"/api/v1/rules",
		`{"name":"x"}`, map[string]string{"Content-Type": "text/plain"})
	if wrongContentType.Status < 400 {
		t.Fatalf("non-JSON content type status = %d, want rejection", wrongContentType.Status)
	}

	smallLimitConfig := testWebConfig()
	smallLimitConfig.MaxBodyBytes = 64
	limitedCounting := &countingRuleService{fake: &fakeRuleService{}}
	limited := newWebTestServer(t, smallLimitConfig, limitedCounting, nil)
	oversizedBody := `{"name":"` + strings.Repeat("a", 256) + `"}`
	oversized := doJSONRequest(t, client, http.MethodPost, limited.URL+"/api/v1/rules", oversizedBody)
	if oversized.Status < 400 || oversized.Status > 599 {
		t.Fatalf("oversized body status = %d, want a 4xx/5xx rejection", oversized.Status)
	}
	if calls := limitedCounting.count(); calls != 0 {
		t.Fatalf("AddRule calls for oversized body = %d, want 0", calls)
	}

	validBody := `{"name":"valid","listen_addr":"127.0.0.1","listen_port":18081,"protocol":"tcp","target_addr":"127.0.0.1","target_port":18082}`
	valid := doJSONRequest(t, client, http.MethodPost, server.URL+"/api/v1/rules", validBody)
	if valid.Status != http.StatusCreated {
		t.Fatalf("valid create status = %d, want 201 (body %q)", valid.Status, valid.Body)
	}
	envelope := decodeEnvelope(t, valid)
	if !envelope.Success || envelope.Code != CodeOK {
		t.Fatalf("valid create envelope = {success:%v code:%q}, want {true %q}", envelope.Success, envelope.Code, CodeOK)
	}
	if id, _ := dataMap(t, envelope)["id"].(string); id == "" {
		t.Fatal("valid create data.id is empty")
	}
	if calls := counting.count(); calls != 1 {
		t.Fatalf("AddRule calls after valid create = %d, want 1", calls)
	}
}

// TestRuleRoutesAndAPIAlias verifies the main CRUD routes on both prefixes.
// TestRuleRoutesAndAPIAlias 校验两个前缀上的主要 CRUD 路由。
func TestRuleRoutesAndAPIAlias(t *testing.T) {
	rule := &models.ForwardRule{
		ID:         "rule-1",
		Name:       "first",
		Protocol:   models.ProtocolTCP,
		ListenAddr: "127.0.0.1",
		ListenPort: 18080,
		TargetAddr: "127.0.0.1",
		TargetPort: 9000,
		Status:     models.StatusActive,
	}
	var (
		mu            sync.Mutex
		listCalls     int
		deleteCalls   int
		updateID      string
		updateName    string
		toggleID      string
		toggleEnabled bool
	)
	rules := &fakeRuleService{
		listRulesFn: func(context.Context) ([]*models.ForwardRule, error) {
			mu.Lock()
			listCalls++
			mu.Unlock()
			clone := *rule
			return []*models.ForwardRule{&clone}, nil
		},
		getRuleFn: func(_ context.Context, id string) (*models.ForwardRule, error) {
			if id != rule.ID {
				return nil, models.ErrRuleNotFound
			}
			clone := *rule
			return &clone, nil
		},
		updateRuleFn: func(_ context.Context, id string, request *models.UpdateRuleRequest) (*models.ForwardRule, error) {
			mu.Lock()
			updateID = id
			if request.Name != nil {
				updateName = *request.Name
			}
			mu.Unlock()
			clone := *rule
			if request.Name != nil {
				clone.Name = *request.Name
			}
			return &clone, nil
		},
		toggleRuleFn: func(_ context.Context, id string, enabled bool) (*models.ForwardRule, error) {
			mu.Lock()
			toggleID = id
			toggleEnabled = enabled
			mu.Unlock()
			clone := *rule
			clone.Enabled = enabled
			return &clone, nil
		},
		deleteRuleFn: func(_ context.Context, id string) error {
			mu.Lock()
			deleteCalls++
			mu.Unlock()
			if id != rule.ID {
				return models.ErrRuleNotFound
			}
			return nil
		},
	}
	server := newWebTestServer(t, testWebConfig(), rules, nil)
	client := newWebTestClient()

	listV1 := doWebRequest(t, client, http.MethodGet, server.URL+"/api/v1/rules", "", nil)
	if listV1.Status != http.StatusOK {
		t.Fatalf("GET /api/v1/rules status = %d, want 200", listV1.Status)
	}
	if items := dataSlice(t, decodeEnvelope(t, listV1)); len(items) != 1 {
		t.Fatalf("GET /api/v1/rules data length = %d, want 1", len(items))
	}

	listAlias := doWebRequest(t, client, http.MethodGet, server.URL+"/api/rules", "", nil)
	if listAlias.Status != http.StatusOK {
		t.Fatalf("GET /api/rules status = %d, want 200", listAlias.Status)
	}
	mu.Lock()
	callsAfterList := listCalls
	mu.Unlock()
	if callsAfterList != 2 {
		t.Fatalf("ListRules calls = %d, want 2", callsAfterList)
	}

	getV1 := doWebRequest(t, client, http.MethodGet, server.URL+"/api/v1/rules/"+rule.ID, "", nil)
	if getV1.Status != http.StatusOK {
		t.Fatalf("GET /api/v1/rules/:id status = %d, want 200", getV1.Status)
	}
	if id, _ := dataMap(t, decodeEnvelope(t, getV1))["id"].(string); id != rule.ID {
		t.Fatalf("GET /api/v1/rules/:id data.id = %q, want %q", id, rule.ID)
	}

	getAlias := doWebRequest(t, client, http.MethodGet, server.URL+"/api/rules/"+rule.ID, "", nil)
	if getAlias.Status != http.StatusOK {
		t.Fatalf("GET /api/rules/:id status = %d, want 200", getAlias.Status)
	}

	getMissing := doWebRequest(t, client, http.MethodGet, server.URL+"/api/v1/rules/missing", "", nil)
	if getMissing.Status != http.StatusNotFound {
		t.Fatalf("GET missing rule status = %d, want 404", getMissing.Status)
	}

	update := doJSONRequest(t, client, http.MethodPut, server.URL+"/api/v1/rules/"+rule.ID, `{"name":"renamed"}`)
	if update.Status != http.StatusOK {
		t.Fatalf("PUT /api/v1/rules/:id status = %d, want 200 (body %q)", update.Status, update.Body)
	}
	mu.Lock()
	gotUpdateID, gotUpdateName := updateID, updateName
	mu.Unlock()
	if gotUpdateID != rule.ID || gotUpdateName != "renamed" {
		t.Fatalf("UpdateRule call = {%q %q}, want {%q %q}", gotUpdateID, gotUpdateName, rule.ID, "renamed")
	}
	if name, _ := dataMap(t, decodeEnvelope(t, update))["name"].(string); name != "renamed" {
		t.Fatalf("PUT response data.name = %q, want renamed", name)
	}

	updateMissing := doJSONRequest(t, client, http.MethodPut, server.URL+"/api/v1/rules/missing", `{"name":"renamed"}`)
	if updateMissing.Status != http.StatusNotFound {
		t.Fatalf("PUT missing rule status = %d, want 404", updateMissing.Status)
	}

	toggle := doJSONRequest(t, client, http.MethodPut, server.URL+"/api/rules/"+rule.ID+"/toggle", `{"enabled":false}`)
	if toggle.Status != http.StatusOK {
		t.Fatalf("PUT toggle status = %d, want 200 (body %q)", toggle.Status, toggle.Body)
	}
	mu.Lock()
	gotToggleID, gotToggle := toggleID, toggleEnabled
	mu.Unlock()
	if gotToggleID != rule.ID || gotToggle {
		t.Fatalf("ToggleRule call = {%q %v}, want {%q false}", gotToggleID, gotToggle, rule.ID)
	}

	toggleWithoutEnabled := doJSONRequest(t, client, http.MethodPut, server.URL+"/api/v1/rules/"+rule.ID+"/toggle", `{}`)
	if toggleWithoutEnabled.Status != http.StatusBadRequest {
		t.Fatalf("toggle without enabled status = %d, want 400", toggleWithoutEnabled.Status)
	}

	deleteV1 := doWebRequest(t, client, http.MethodDelete, server.URL+"/api/v1/rules/"+rule.ID, "", nil)
	if deleteV1.Status != http.StatusOK {
		t.Fatalf("DELETE /api/v1/rules/:id status = %d, want 200", deleteV1.Status)
	}
	deletedEnvelope := decodeEnvelope(t, deleteV1)
	if deleted, _ := dataMap(t, deletedEnvelope)["deleted"].(bool); !deleted {
		t.Fatalf("DELETE response deleted = %v, want true", dataMap(t, deletedEnvelope)["deleted"])
	}

	deleteAlias := doWebRequest(t, client, http.MethodDelete, server.URL+"/api/rules/"+rule.ID, "", nil)
	if deleteAlias.Status != http.StatusOK {
		t.Fatalf("DELETE /api/rules/:id status = %d, want 200", deleteAlias.Status)
	}
	mu.Lock()
	callsAfterDelete := deleteCalls
	mu.Unlock()
	if callsAfterDelete != 2 {
		t.Fatalf("DeleteRule calls = %d, want 2", callsAfterDelete)
	}

	deleteMissing := doWebRequest(t, client, http.MethodDelete, server.URL+"/api/v1/rules/missing", "", nil)
	if deleteMissing.Status != http.StatusNotFound {
		t.Fatalf("DELETE missing rule status = %d, want 404", deleteMissing.Status)
	}
}

// TestTLSCertificateEndpoints verifies TLS route validation and error mapping.
// TestTLSCertificateEndpoints 校验 TLS 路由校验与错误映射。
func TestTLSCertificateEndpoints(t *testing.T) {
	rules := &fakeRuleService{
		replaceCertificateFn: func(_ context.Context, id, _, _ string) (*models.ForwardRule, error) {
			if id == "missing" {
				return nil, models.ErrRuleNotFound
			}
			return nil, forward.ErrNotHTTPS
		},
		clearCertificateFn: func(_ context.Context, id string) (*models.ForwardRule, error) {
			if id == "missing" {
				return nil, models.ErrRuleNotFound
			}
			return nil, forward.ErrNotHTTPS
		},
	}
	server := newWebTestServer(t, testWebConfig(), rules, nil)
	client := newWebTestClient()

	marshalBody := func(t *testing.T, payload map[string]string) string {
		t.Helper()
		encoded, err := ydxjson.Marshal(payload)
		if err != nil {
			t.Fatalf("ydxjson.Marshal() unexpected error: %v", err)
		}
		return string(encoded)
	}

	emptyCertificate := doJSONRequest(t, client, http.MethodPut, server.URL+"/api/v1/rules/rule-1/tls",
		marshalBody(t, map[string]string{"cert_pem": "", "key_pem": ""}))
	if emptyCertificate.Status != http.StatusBadRequest {
		t.Fatalf("empty certificate status = %d, want 400", emptyCertificate.Status)
	}
	if envelope := decodeEnvelope(t, emptyCertificate); envelope.Code != CodeInvalidArgument {
		t.Fatalf("empty certificate code = %q, want %q", envelope.Code, CodeInvalidArgument)
	}

	missingKey := doJSONRequest(t, client, http.MethodPut, server.URL+"/api/v1/rules/rule-1/tls",
		marshalBody(t, map[string]string{"cert_pem": "cert", "key_pem": ""}))
	if missingKey.Status != http.StatusBadRequest {
		t.Fatalf("missing key status = %d, want 400", missingKey.Status)
	}

	oversized := doJSONRequest(t, client, http.MethodPut, server.URL+"/api/v1/rules/rule-1/tls",
		marshalBody(t, map[string]string{"cert_pem": strings.Repeat("a", 70<<10), "key_pem": "key"}))
	if oversized.Status != http.StatusBadRequest {
		t.Fatalf("oversized certificate status = %d, want 400", oversized.Status)
	}
	if envelope := decodeEnvelope(t, oversized); envelope.Code != CodeInvalidArgument {
		t.Fatalf("oversized certificate code = %q, want %q", envelope.Code, CodeInvalidArgument)
	}

	notHTTPS := doJSONRequest(t, client, http.MethodPut, server.URL+"/api/v1/rules/rule-1/tls",
		marshalBody(t, map[string]string{"cert_pem": "cert", "key_pem": "key"}))
	if notHTTPS.Status != http.StatusBadRequest {
		t.Fatalf("non-HTTPS replace status = %d, want 400", notHTTPS.Status)
	}
	if envelope := decodeEnvelope(t, notHTTPS); envelope.Code != CodeInvalidArgument {
		t.Fatalf("non-HTTPS replace code = %q, want %q", envelope.Code, CodeInvalidArgument)
	}

	missingReplace := doJSONRequest(t, client, http.MethodPut, server.URL+"/api/v1/rules/missing/tls",
		marshalBody(t, map[string]string{"cert_pem": "cert", "key_pem": "key"}))
	if missingReplace.Status != http.StatusNotFound {
		t.Fatalf("missing replace status = %d, want 404", missingReplace.Status)
	}

	clearNotHTTPS := doWebRequest(t, client, http.MethodDelete, server.URL+"/api/v1/rules/rule-1/tls", "", nil)
	if clearNotHTTPS.Status != http.StatusBadRequest {
		t.Fatalf("non-HTTPS clear status = %d, want 400", clearNotHTTPS.Status)
	}

	clearMissing := doWebRequest(t, client, http.MethodDelete, server.URL+"/api/v1/rules/missing/tls", "", nil)
	if clearMissing.Status != http.StatusNotFound {
		t.Fatalf("missing clear status = %d, want 404", clearMissing.Status)
	}
}
