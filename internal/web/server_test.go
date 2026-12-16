package web

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	ydxjson "github.com/shibingli/ydx/json"
	"github.com/shibingli/ydx/router"

	"github.com/shibingli/go-port-forward/internal/access"
	"github.com/shibingli/go-port-forward/internal/config"
	"github.com/shibingli/go-port-forward/internal/forward"
	"github.com/shibingli/go-port-forward/internal/models"
	"github.com/shibingli/go-port-forward/internal/storage"
	"github.com/shibingli/go-port-forward/internal/version"
)

// TestAPIEnvelopeAndRequestID verifies the success envelope and request ID propagation.
// TestAPIEnvelopeAndRequestID 校验成功信封与请求 ID 透传。
func TestAPIEnvelopeAndRequestID(t *testing.T) {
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
	rules := &fakeRuleService{
		listRulesFn: func(context.Context) ([]*models.ForwardRule, error) {
			return []*models.ForwardRule{rule}, nil
		},
	}
	server := newWebTestServer(t, testWebConfig(), rules, nil)
	response := doWebRequest(t, newWebTestClient(), http.MethodGet, server.URL+"/api/v1/rules", "", map[string]string{
		requestIDHeader: "test-request-id",
	})
	if response.Status != http.StatusOK {
		t.Fatalf("status = %d, want 200 (body %q)", response.Status, response.Body)
	}
	if contentType := response.Header.Get("Content-Type"); !strings.HasPrefix(contentType, "application/json") {
		t.Fatalf("Content-Type = %q, want application/json", contentType)
	}
	if requestID := response.Header.Get(requestIDHeader); requestID != "test-request-id" {
		t.Fatalf("%s response header = %q, want %q", requestIDHeader, requestID, "test-request-id")
	}

	envelope := decodeEnvelope(t, response)
	if !envelope.Success {
		t.Fatalf("envelope.Success = false, want true (message %q)", envelope.Message)
	}
	if envelope.Code != CodeOK {
		t.Fatalf("envelope.Code = %q, want %q", envelope.Code, CodeOK)
	}
	if envelope.RequestID != "test-request-id" {
		t.Fatalf("envelope.RequestID = %q, want %q", envelope.RequestID, "test-request-id")
	}
	if envelope.Retryable {
		t.Fatal("envelope.Retryable = true, want false")
	}
	items := dataSlice(t, envelope)
	if len(items) != 1 {
		t.Fatalf("data length = %d, want 1", len(items))
	}
	item, ok := items[0].(map[string]any)
	if !ok {
		t.Fatalf("data[0] type = %T, want map[string]any", items[0])
	}
	if id, _ := item["id"].(string); id != rule.ID {
		t.Fatalf("data[0].id = %v, want %q", item["id"], rule.ID)
	}
}

// TestAPIErrorMapping verifies domain errors map to stable HTTP statuses and codes.
// TestAPIErrorMapping 校验领域错误映射为稳定 HTTP 状态与错误码。
func TestAPIErrorMapping(t *testing.T) {
	cases := []struct {
		name      string
		err       error
		wantCode  int
		wantError string
		retryable bool
	}{
		{name: "validation", err: models.ErrValidation, wantCode: http.StatusBadRequest, wantError: CodeInvalidArgument},
		{name: "invalid access rule", err: models.ErrInvalidAccessRule, wantCode: http.StatusBadRequest, wantError: CodeInvalidArgument},
		{name: "loop", err: models.ErrLoop, wantCode: http.StatusBadRequest, wantError: CodeInvalidArgument},
		{name: "not https", err: forward.ErrNotHTTPS, wantCode: http.StatusBadRequest, wantError: CodeInvalidArgument},
		{name: "certificate", err: forward.ErrCertificate, wantCode: http.StatusBadRequest, wantError: CodeInvalidArgument},
		{name: "not found", err: models.ErrRuleNotFound, wantCode: http.StatusNotFound, wantError: CodeNotFound},
		{name: "port conflict", err: models.ErrPortConflict, wantCode: http.StatusConflict, wantError: CodeConflict},
		{name: "manager closed", err: forward.ErrClosed, wantCode: http.StatusServiceUnavailable, wantError: CodeUnavailable, retryable: true},
		{name: "storage closed", err: storage.ErrClosed, wantCode: http.StatusServiceUnavailable, wantError: CodeUnavailable, retryable: true},
		{name: "timeout", err: context.DeadlineExceeded, wantCode: http.StatusRequestTimeout, wantError: CodeUnavailable, retryable: true},
		{name: "internal", err: errors.New("unexpected failure"), wantCode: http.StatusInternalServerError, wantError: CodeInternal},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			rules := &fakeRuleService{
				getRuleFn: func(context.Context, string) (*models.ForwardRule, error) {
					return nil, testCase.err
				},
			}
			server := newWebTestServer(t, testWebConfig(), rules, nil)
			response := doWebRequest(t, newWebTestClient(), http.MethodGet, server.URL+"/api/v1/rules/missing", "", nil)
			if response.Status != testCase.wantCode {
				t.Fatalf("status = %d, want %d (body %q)", response.Status, testCase.wantCode, response.Body)
			}
			envelope := decodeEnvelope(t, response)
			if envelope.Success {
				t.Fatal("envelope.Success = true, want false")
			}
			if envelope.Code != testCase.wantError {
				t.Fatalf("envelope.Code = %q, want %q", envelope.Code, testCase.wantError)
			}
			if envelope.Retryable != testCase.retryable {
				t.Fatalf("envelope.Retryable = %v, want %v", envelope.Retryable, testCase.retryable)
			}
			if envelope.Data != nil {
				t.Fatalf("envelope.Data = %v, want nil", envelope.Data)
			}
			if envelope.Message == "" {
				t.Fatal("envelope.Message is empty")
			}
		})
	}
}

// TestAPINotFoundAndMethodNotAllowed verifies the router fallbacks.
// TestAPINotFoundAndMethodNotAllowed 校验路由器兜底行为。
func TestAPINotFoundAndMethodNotAllowed(t *testing.T) {
	server := newWebTestServer(t, testWebConfig(), &fakeRuleService{}, nil)
	client := newWebTestClient()

	apiMissing := doWebRequest(t, client, http.MethodGet, server.URL+"/api/v1/does-not-exist", "", nil)
	if apiMissing.Status != http.StatusNotFound {
		t.Fatalf("API 404 status = %d, want 404", apiMissing.Status)
	}
	envelope := decodeEnvelope(t, apiMissing)
	if envelope.Success || envelope.Code != CodeNotFound {
		t.Fatalf("API 404 envelope = {success:%v code:%q}, want {false %q}", envelope.Success, envelope.Code, CodeNotFound)
	}

	htmlMissing := doWebRequest(t, client, http.MethodGet, server.URL+"/does-not-exist", "", nil)
	if htmlMissing.Status != http.StatusNotFound {
		t.Fatalf("non-API 404 status = %d, want 404", htmlMissing.Status)
	}
	if !strings.Contains(string(htmlMissing.Body), "not found") {
		t.Fatalf("non-API 404 body = %q, want a plain not-found message", htmlMissing.Body)
	}

	method := doWebRequest(t, client, http.MethodPatch, server.URL+"/api/v1/rules", "", nil)
	if method.Status != http.StatusMethodNotAllowed {
		t.Fatalf("PATCH status = %d, want 405", method.Status)
	}
	methodEnvelope := decodeEnvelope(t, method)
	if methodEnvelope.Success || methodEnvelope.Code != CodeInvalidArgument {
		t.Fatalf("PATCH envelope = {success:%v code:%q}, want {false %q}", methodEnvelope.Success, methodEnvelope.Code, CodeInvalidArgument)
	}
}

// TestBasicAuth verifies unauthorized and authorized access with constant-time checks.
// TestBasicAuth 校验未授权与授权访问。
func TestBasicAuth(t *testing.T) {
	cfg := testWebConfig()
	cfg.Username = "admin"
	cfg.Password = "synthetic-test-password"
	server := New(cfg, false, &fakeRuleService{}, nil, nil, nil)
	client := newWebTestClient()
	httpServer := newWebTestServer(t, cfg, &fakeRuleService{}, nil)

	unauthorized := invokeBasicAuth(t, server, "", "", false)
	if unauthorized.Code != http.StatusUnauthorized {
		t.Fatalf("middleware unauthenticated status = %d, want 401", unauthorized.Code)
	}
	if challenge := unauthorized.Header().Get("WWW-Authenticate"); !strings.Contains(challenge, `Basic realm="go-port-forward"`) {
		t.Fatalf("WWW-Authenticate = %q, want Basic realm challenge", challenge)
	}
	var unauthorizedEnvelope apiEnvelope
	if err := ydxjson.Unmarshal(unauthorized.Body.Bytes(), &unauthorizedEnvelope); err != nil {
		t.Fatalf("json.Unmarshal(401 body %q) unexpected error: %v", unauthorized.Body.Bytes(), err)
	}
	if unauthorizedEnvelope.Success || unauthorizedEnvelope.Code != CodeUnauthorized {
		t.Fatalf("unauthenticated envelope = {success:%v code:%q}, want {false %q}",
			unauthorizedEnvelope.Success, unauthorizedEnvelope.Code, CodeUnauthorized)
	}

	if wrongUser := invokeBasicAuth(t, server, "other", cfg.Password, true); wrongUser.Code != http.StatusUnauthorized {
		t.Fatalf("wrong username status = %d, want 401", wrongUser.Code)
	}
	if wrongPassword := invokeBasicAuth(t, server, cfg.Username, "wrong-password", true); wrongPassword.Code != http.StatusUnauthorized {
		t.Fatalf("wrong password status = %d, want 401", wrongPassword.Code)
	}
	authorizedMiddleware := invokeBasicAuth(t, server, cfg.Username, cfg.Password, true)
	if authorizedMiddleware.Code != http.StatusOK {
		t.Fatalf("middleware authorized status = %d, want 200", authorizedMiddleware.Code)
	}
	if authorizedMiddleware.Body.Len() != 0 {
		t.Fatalf("middleware authorized body = %q, want empty", authorizedMiddleware.Body.Bytes())
	}
	if challenge := authorizedMiddleware.Header().Get("WWW-Authenticate"); challenge != "" {
		t.Fatalf("authorized WWW-Authenticate = %q, want empty", challenge)
	}

	// An unauthenticated end-to-end request must answer 401 and carry the challenge header.
	// 未认证的端到端请求必须返回 401 并携带质询头。
	unauthenticated := doWebRequest(t, client, http.MethodGet, httpServer.URL+"/api/v1/meta", "", nil)
	if unauthenticated.Status != http.StatusUnauthorized {
		t.Fatalf("unauthenticated status = %d, want 401", unauthenticated.Status)
	}
	if challenge := unauthenticated.Header.Get("WWW-Authenticate"); !strings.Contains(challenge, `Basic realm="go-port-forward"`) {
		t.Fatalf("unauthenticated WWW-Authenticate = %q, want Basic realm challenge", challenge)
	}
	var firstEnvelope apiEnvelope
	if err := ydxjson.NewDecoder(bytes.NewReader(unauthenticated.Body)).Decode(&firstEnvelope); err != nil {
		t.Fatalf("decode unauthenticated envelope from %q: %v", unauthenticated.Body, err)
	}
	if firstEnvelope.Success || firstEnvelope.Code != CodeUnauthorized {
		t.Fatalf("unauthenticated first envelope = {success:%v code:%q}, want {false %q}",
			firstEnvelope.Success, firstEnvelope.Code, CodeUnauthorized)
	}

	authorized := doBasicAuthRequest(t, client, http.MethodGet, httpServer.URL+"/api/v1/meta", cfg.Username, cfg.Password)
	if authorized.Status != http.StatusOK {
		t.Fatalf("authorized status = %d, want 200 (body %q)", authorized.Status, authorized.Body)
	}
	envelope := decodeEnvelope(t, authorized)
	if !envelope.Success || envelope.Code != CodeOK {
		t.Fatalf("authorized envelope = {success:%v code:%q}, want {true %q}", envelope.Success, envelope.Code, CodeOK)
	}
	metadata := dataMap(t, envelope)
	if got, _ := metadata["version"].(string); got != version.Current().Version {
		t.Fatalf("meta version = %q, want %q", got, version.Current().Version)
	}
	if got, _ := metadata["go_version"].(string); got == "" {
		t.Fatal("meta go_version is empty")
	}

	health := doBasicAuthRequest(t, client, http.MethodGet, httpServer.URL+"/healthz", cfg.Username, cfg.Password)
	if health.Status != http.StatusOK {
		t.Fatalf("authorized /healthz status = %d, want 200", health.Status)
	}
}

// invokeBasicAuth calls the auth middleware directly with a synthetic router context.
// invokeBasicAuth 使用合成路由上下文直接调用认证中间件。
func invokeBasicAuth(t *testing.T, server *Server, username, password string, withCredentials bool) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequest(http.MethodGet, "/protected", nil)
	if withCredentials {
		request.SetBasicAuth(username, password)
	}
	recorder := httptest.NewRecorder()
	server.basicAuth(&router.Ctx{Writer: recorder, Request: request})
	return recorder
}

// TestSecurityHeadersAndCacheControl verifies the security header baseline.
// TestSecurityHeadersAndCacheControl 校验安全响应头基线。
func TestSecurityHeadersAndCacheControl(t *testing.T) {
	server := newWebTestServer(t, testWebConfig(), &fakeRuleService{}, nil)
	client := newWebTestClient()

	api := doWebRequest(t, client, http.MethodGet, server.URL+"/api/v1/meta", "", nil)
	headers := api.Header
	csp := headers.Get("Content-Security-Policy")
	if !strings.Contains(csp, "default-src 'self'") {
		t.Fatalf("CSP = %q, want default-src 'self'", csp)
	}
	if !strings.Contains(csp, "frame-ancestors 'none'") {
		t.Fatalf("CSP = %q, want frame-ancestors 'none'", csp)
	}
	for _, forbidden := range []string{"unsafe-inline", "unsafe-eval"} {
		if strings.Contains(csp, forbidden) {
			t.Fatalf("CSP = %q must not contain %q", csp, forbidden)
		}
	}
	if got := headers.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("X-Content-Type-Options = %q, want nosniff", got)
	}
	if got := headers.Get("Referrer-Policy"); got != "no-referrer" {
		t.Fatalf("Referrer-Policy = %q, want no-referrer", got)
	}
	if got := headers.Get("X-Frame-Options"); got != "DENY" {
		t.Fatalf("X-Frame-Options = %q, want DENY", got)
	}
	if got := headers.Get("Permissions-Policy"); got == "" {
		t.Fatal("Permissions-Policy is empty")
	}
	if got := headers.Get("Cache-Control"); got != "no-store" {
		t.Fatalf("API Cache-Control = %q, want no-store", got)
	}

	health := doWebRequest(t, client, http.MethodGet, server.URL+"/healthz", "", nil)
	if got := health.Header.Get("Content-Security-Policy"); got == "" {
		t.Fatal("security headers are missing on /healthz")
	}
	if got := health.Header.Get("X-Content-Type-Options"); got != "nosniff" {
		t.Fatalf("/healthz X-Content-Type-Options = %q, want nosniff", got)
	}
	if got := health.Header.Get("Cache-Control"); got != "" {
		t.Fatalf("/healthz Cache-Control = %q, want empty", got)
	}
}

// TestHealthAndReadiness verifies liveness and storage readiness responses.
// TestHealthAndReadiness 校验存活与存储就绪响应。
func TestHealthAndReadiness(t *testing.T) {
	t.Run("ready", func(t *testing.T) {
		server := newWebTestServer(t, testWebConfig(), &fakeRuleService{}, nil)
		client := newWebTestClient()

		health := doWebRequest(t, client, http.MethodGet, server.URL+"/healthz", "", nil)
		if health.Status != http.StatusOK {
			t.Fatalf("/healthz status = %d, want 200", health.Status)
		}
		healthEnvelope := decodeEnvelope(t, health)
		if !healthEnvelope.Success {
			t.Fatal("/healthz envelope.Success = false, want true")
		}
		if status, _ := dataMap(t, healthEnvelope)["status"].(string); status != "ok" {
			t.Fatalf("/healthz status field = %q, want ok", status)
		}

		ready := doWebRequest(t, client, http.MethodGet, server.URL+"/readyz", "", nil)
		if ready.Status != http.StatusOK {
			t.Fatalf("/readyz status = %d, want 200", ready.Status)
		}
		readyEnvelope := decodeEnvelope(t, ready)
		if status, _ := dataMap(t, readyEnvelope)["status"].(string); status != "ready" {
			t.Fatalf("/readyz status field = %q, want ready", status)
		}
	})

	t.Run("storage closed", func(t *testing.T) {
		rules := &fakeRuleService{
			healthFn: func(context.Context) error { return storage.ErrClosed },
		}
		server := newWebTestServer(t, testWebConfig(), rules, nil)
		client := newWebTestClient()

		ready := doWebRequest(t, client, http.MethodGet, server.URL+"/readyz", "", nil)
		if ready.Status != http.StatusServiceUnavailable {
			t.Fatalf("/readyz status = %d, want 503", ready.Status)
		}
		envelope := decodeEnvelope(t, ready)
		if envelope.Success || envelope.Code != CodeUnavailable || !envelope.Retryable {
			t.Fatalf("/readyz envelope = {success:%v code:%q retryable:%v}, want {false %q true}",
				envelope.Success, envelope.Code, envelope.Retryable, CodeUnavailable)
		}

		health := doWebRequest(t, client, http.MethodGet, server.URL+"/healthz", "", nil)
		if health.Status != http.StatusOK {
			t.Fatalf("/healthz status = %d while storage is closed, want 200", health.Status)
		}
	})

	t.Run("real manager with closed store", func(t *testing.T) {
		store, err := storage.Open(filepath.Join(t.TempDir(), "web-ready.db"), nil)
		if err != nil {
			t.Fatalf("storage.Open() unexpected error: %v", err)
		}
		manager, err := forward.NewManager(context.Background(), store, config.ForwardConfig{
			UDPWorkers: 1,
			UDPQueue:   4,
		}, nil, nil)
		if err != nil {
			t.Fatalf("forward.NewManager() unexpected error: %v", err)
		}
		t.Cleanup(func() { _ = manager.Shutdown(context.Background()) })
		if err := store.Close(); err != nil {
			t.Fatalf("store.Close() unexpected error: %v", err)
		}

		server := newWebTestServer(t, testWebConfig(), manager, nil)
		ready := doWebRequest(t, newWebTestClient(), http.MethodGet, server.URL+"/readyz", "", nil)
		if ready.Status != http.StatusServiceUnavailable {
			t.Fatalf("/readyz with closed store status = %d, want 503 (body %q)", ready.Status, ready.Body)
		}
	})
}

// TestDecodeJSONRejectsInvalidBodies verifies decodeJSON rejects every malformed form.
// TestDecodeJSONRejectsInvalidBodies 校验 decodeJSON 拒绝各类非法请求体。
func TestDecodeJSONRejectsInvalidBodies(t *testing.T) {
	server := newDecodeTestServer(t, testWebConfig())
	client := newWebTestClient()

	cases := []struct {
		name string
		body string
	}{
		{name: "empty body", body: ""},
		{name: "whitespace only", body: "   \n\t"},
		{name: "unknown field", body: `{"name":"x","unknown_field":true}`},
		{name: "multiple objects", body: `{"name":"x"}{"name":"y"}`},
		{name: "array body", body: `[{"name":"x"}]`},
		{name: "type mismatch", body: `{"listen_port":"not-a-number"}`},
		{name: "trailing garbage", body: `{"name":"x"}garbage`},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			response := doJSONRequest(t, client, http.MethodPost, server.URL+"/test/decode", testCase.body)
			if response.Status != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400 (body %q)", response.Status, response.Body)
			}
			envelope := decodeEnvelope(t, response)
			if envelope.Success || envelope.Code != CodeInvalidArgument {
				t.Fatalf("envelope = {success:%v code:%q}, want {false %q}", envelope.Success, envelope.Code, CodeInvalidArgument)
			}
		})
	}

	wrongContentType := doWebRequest(t, client, http.MethodPost, server.URL+"/test/decode",
		`{"name":"x"}`, map[string]string{"Content-Type": "text/plain"})
	if wrongContentType.Status != http.StatusBadRequest {
		t.Fatalf("non-JSON content type status = %d, want 400", wrongContentType.Status)
	}

	// An empty Content-Type enables no-CORS cross-site writes, so it must be rejected.
	// 空 Content-Type 会允许 no-CORS 跨站写请求，因此必须拒绝。
	missingContentType := doWebRequest(t, client, http.MethodPost, server.URL+"/test/decode", `{"name":"x"}`, nil)
	if missingContentType.Status != http.StatusBadRequest {
		t.Fatalf("missing content type status = %d, want 400", missingContentType.Status)
	}

	smallLimitConfig := testWebConfig()
	smallLimitConfig.MaxBodyBytes = 64
	limited := newDecodeTestServer(t, smallLimitConfig)
	oversized := `{"name":"` + strings.Repeat("a", 256) + `"}`
	limitedResponse := doJSONRequest(t, client, http.MethodPost, limited.URL+"/test/decode", oversized)
	if limitedResponse.Status != http.StatusBadRequest {
		t.Fatalf("oversized body status = %d, want 400 (body %q)", limitedResponse.Status, limitedResponse.Body)
	}
	if envelope := decodeEnvelope(t, limitedResponse); envelope.Success || envelope.Code != CodeInvalidArgument {
		t.Fatalf("oversized envelope = {success:%v code:%q}, want {false %q}", envelope.Success, envelope.Code, CodeInvalidArgument)
	}

	valid := doJSONRequest(t, client, http.MethodPost, server.URL+"/test/decode", `{"name":"valid"}`)
	if valid.Status != http.StatusOK {
		t.Fatalf("valid body status = %d, want 200 (body %q)", valid.Status, valid.Body)
	}
	if envelope := decodeEnvelope(t, valid); !envelope.Success {
		t.Fatalf("valid body envelope.Success = false, message %q", envelope.Message)
	}
}

// TestHealthProbesExemptFromManagementAccess verifies the ACL wrapper captures
// the base handler instead of recursing into itself.
// TestHealthProbesExemptFromManagementAccess 校验 ACL 包装器捕获基础处理器，而不是自递归。
func TestHealthProbesExemptFromManagementAccess(t *testing.T) {
	controller, err := access.New(access.Options{Enabled: true, DefaultAction: "allow"})
	if err != nil {
		t.Fatalf("access.New: %v", err)
	}
	cfg := testWebConfig()
	server := New(cfg, true, &fakeRuleService{}, &fakeAccessService{controller: controller}, nil, nil)
	handler := server.buildHandler(staticContentType(newWebTestRouter(server, cfg)))
	testServer := httptest.NewServer(handler)
	defer testServer.Close()

	for _, path := range []string{"/healthz", "/readyz"} {
		response := doWebRequest(t, newWebTestClient(), http.MethodGet, testServer.URL+path, "", nil)
		if response.Status != http.StatusOK && response.Status != http.StatusServiceUnavailable {
			t.Fatalf("%s status = %d, want 200 or 503 (body %q)", path, response.Status, response.Body)
		}
	}
	// The escaped path must not recurse; the router may still reject it as unknown.
	// 转义路径不得递归；路由器仍可按未知路径拒绝。
	encoded := doWebRequest(t, newWebTestClient(), http.MethodGet, testServer.URL+"/%68ealthz", "", nil)
	if encoded.Status == 0 {
		t.Fatal("escaped health request did not receive a response")
	}
}

// TestHostGuardRejectsRebindingAndCrossOrigin verifies Host, Origin, and
// Sec-Fetch-Site enforcement before authentication and routing.
// TestHostGuardRejectsRebindingAndCrossOrigin 校验认证与路由前的 Host、Origin 与 Sec-Fetch-Site 防护。
func TestHostGuardRejectsRebindingAndCrossOrigin(t *testing.T) {
	cfg := testWebConfig()
	cfg.AllowedHosts = []string{"gpf.example.com"}
	server := New(cfg, false, &fakeRuleService{}, nil, nil, nil)
	server.allowedHosts = buildAllowedHosts(&cfg)
	r := router.New()
	r.Use(server.hostGuard)
	r.GET("/", func(c *router.Ctx) {
		c.Writer.WriteHeader(http.StatusOK)
	})
	r.GET("/healthz", func(c *router.Ctx) {
		c.Writer.WriteHeader(http.StatusOK)
	})
	testServer := httptest.NewServer(r)
	defer testServer.Close()

	request := func(host, origin, fetchSite string) int {
		req, err := http.NewRequest(http.MethodGet, testServer.URL+"/", nil)
		if err != nil {
			t.Fatalf("NewRequest: %v", err)
		}
		if host != "" {
			req.Host = host
		}
		if origin != "" {
			req.Header.Set("Origin", origin)
		}
		if fetchSite != "" {
			req.Header.Set("Sec-Fetch-Site", fetchSite)
		}
		response, err := newWebTestClient().Do(req)
		if err != nil {
			t.Fatalf("request: %v", err)
		}
		defer func() { _ = response.Body.Close() }()
		return response.StatusCode
	}

	if status := request("", "", ""); status != http.StatusOK {
		t.Fatalf("default host status = %d, want 200", status)
	}
	if status := request("gpf.example.com", "http://gpf.example.com", "same-origin"); status != http.StatusOK {
		t.Fatalf("allowed host status = %d, want 200", status)
	}
	if status := request("evil.example.com", "", ""); status != http.StatusMisdirectedRequest {
		t.Fatalf("rebound host status = %d, want 421", status)
	}
	if status := request("gpf.example.com", "http://evil.example.com", ""); status != http.StatusForbidden {
		t.Fatalf("cross-origin status = %d, want 403", status)
	}
	if status := request("gpf.example.com", "", "cross-site"); status != http.StatusForbidden {
		t.Fatalf("cross-site status = %d, want 403", status)
	}

	healthRequest, err := http.NewRequest(http.MethodGet, testServer.URL+"/healthz", nil)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	healthRequest.Host = "probe.example.net"
	healthResponse, err := newWebTestClient().Do(healthRequest)
	if err != nil {
		t.Fatalf("health request: %v", err)
	}
	defer func() { _ = healthResponse.Body.Close() }()
	if healthResponse.StatusCode != http.StatusOK {
		t.Fatalf("health with external Host = %d, want 200", healthResponse.StatusCode)
	}
}
