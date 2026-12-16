package web

import (
	"context"
	"net/http"
	"testing"

	"github.com/shibingli/go-port-forward/internal/access"
	"github.com/shibingli/go-port-forward/internal/models"
)

// TestAccessStatusAndRules verifies the access endpoints and unavailable fallbacks.
// TestAccessStatusAndRules 校验访问端点与不可用兜底。
func TestAccessStatusAndRules(t *testing.T) {
	accessRules := &fakeAccessService{
		status: access.Status{
			Enabled:       true,
			DefaultAction: models.AccessAllow,
			RuleCount:     2,
		},
		listFn: func(context.Context) ([]*models.AccessRule, error) {
			return []*models.AccessRule{{
				ID:      "access-1",
				Name:    "loopback",
				Action:  models.AccessAllow,
				Type:    models.AccessTypeIP,
				Value:   "127.0.0.1",
				Enabled: true,
			}}, nil
		},
	}
	server := newWebTestServer(t, testWebConfig(), &fakeRuleService{}, accessRules)
	client := newWebTestClient()

	status := doWebRequest(t, client, http.MethodGet, server.URL+"/api/v1/access/status", "", nil)
	if status.Status != http.StatusOK {
		t.Fatalf("GET /api/v1/access/status status = %d, want 200 (body %q)", status.Status, status.Body)
	}
	statusData := dataMap(t, decodeEnvelope(t, status))
	if enabled, _ := statusData["enabled"].(bool); !enabled {
		t.Fatalf("access status enabled = %v, want true", statusData["enabled"])
	}
	if ruleCount, _ := statusData["rule_count"].(float64); ruleCount != 2 {
		t.Fatalf("access status rule_count = %v, want 2", statusData["rule_count"])
	}
	if action, _ := statusData["default_action"].(string); action != string(models.AccessAllow) {
		t.Fatalf("access status default_action = %q, want %q", action, models.AccessAllow)
	}

	list := doWebRequest(t, client, http.MethodGet, server.URL+"/api/v1/access/rules", "", nil)
	if list.Status != http.StatusOK {
		t.Fatalf("GET /api/v1/access/rules status = %d, want 200", list.Status)
	}
	if items := dataSlice(t, decodeEnvelope(t, list)); len(items) != 1 {
		t.Fatalf("access rules length = %d, want 1", len(items))
	}

	create := doJSONRequest(t, client, http.MethodPost, server.URL+"/api/v1/access/rules",
		`{"name":"deny-example","action":"deny","type":"ip","value":"203.0.113.9"}`)
	if create.Status != http.StatusCreated {
		t.Fatalf("POST /api/v1/access/rules status = %d, want 201 (body %q)", create.Status, create.Body)
	}
	envelope := decodeEnvelope(t, create)
	if !envelope.Success {
		t.Fatalf("POST access rule envelope.Success = false, message %q", envelope.Message)
	}
	if id, _ := dataMap(t, envelope)["id"].(string); id == "" {
		t.Fatal("created access rule id is empty")
	}

	deleteResponse := doWebRequest(t, client, http.MethodDelete, server.URL+"/api/v1/access/rules/access-1", "", nil)
	if deleteResponse.Status != http.StatusOK {
		t.Fatalf("DELETE /api/v1/access/rules/:id status = %d, want 200", deleteResponse.Status)
	}
	if deleted, _ := dataMap(t, decodeEnvelope(t, deleteResponse))["deleted"].(bool); !deleted {
		t.Fatal("deleted flag = false, want true")
	}

	unavailable := newWebTestServer(t, testWebConfig(), &fakeRuleService{}, nil)
	unsupported := doWebRequest(t, client, http.MethodGet, unavailable.URL+"/api/v1/access/status", "", nil)
	if unsupported.Status != http.StatusNotImplemented {
		t.Fatalf("access status without service = %d, want 501", unsupported.Status)
	}
	if code := decodeEnvelope(t, unsupported).Code; code != CodeNotSupported {
		t.Fatalf("access status without service code = %q, want %q", code, CodeNotSupported)
	}
}

// TestAccessRuleValidation verifies invalid access rules return validation errors.
// TestAccessRuleValidation 校验非法访问规则返回校验错误。
func TestAccessRuleValidation(t *testing.T) {
	accessRules := &fakeAccessService{
		createFn: func(context.Context, *models.CreateAccessRuleRequest) (*models.AccessRule, error) {
			return nil, models.ErrInvalidAccessRule
		},
	}
	server := newWebTestServer(t, testWebConfig(), &fakeRuleService{}, accessRules)
	response := doJSONRequest(t, newWebTestClient(), http.MethodPost, server.URL+"/api/v1/access/rules",
		`{"name":"bad","action":"deny","type":"ip","value":"not-an-ip"}`)
	if response.Status != http.StatusBadRequest {
		t.Fatalf("invalid access rule status = %d, want 400 (body %q)", response.Status, response.Body)
	}
	if envelope := decodeEnvelope(t, response); envelope.Success || envelope.Code != CodeInvalidArgument {
		t.Fatalf("invalid access rule envelope = {success:%v code:%q}, want {false %q}",
			envelope.Success, envelope.Code, CodeInvalidArgument)
	}
}
