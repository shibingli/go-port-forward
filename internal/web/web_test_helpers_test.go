package web

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/shibingli/ydx/json"
	"github.com/shibingli/ydx/middleware/accesslog"
	"github.com/shibingli/ydx/middleware/recovery"
	"github.com/shibingli/ydx/middleware/requestid"
	"github.com/shibingli/ydx/router"

	"github.com/shibingli/go-port-forward/internal/access"
	"github.com/shibingli/go-port-forward/internal/config"
	"github.com/shibingli/go-port-forward/internal/forward"
	"github.com/shibingli/go-port-forward/internal/models"
)

// apiEnvelope is the decoded response envelope used by tests.
// apiEnvelope 是测试使用的已解码响应信封。
type apiEnvelope struct {
	// Data is the response payload. | Data 是响应载荷。
	Data any `json:"data"`
	// Code is the stable ASCII code. | Code 是稳定 ASCII 码。
	Code string `json:"code"`
	// Message is the bilingual message. | Message 是双语消息。
	Message string `json:"message"`
	// RequestID is the propagated request identifier. | RequestID 是透传请求标识。
	RequestID string `json:"request_id"`
	// Success reports business success. | Success 表示业务成功。
	Success bool `json:"success"`
	// Retryable reports whether the client may retry. | Retryable 表示客户端是否可重试。
	Retryable bool `json:"retryable"`
}

// fakeRuleService is a programmable RuleService for handler tests.
// fakeRuleService 是处理器测试使用的可编程 RuleService。
type fakeRuleService struct {
	// listRulesFn overrides ListRules. | listRulesFn 覆盖 ListRules。
	listRulesFn func(ctx context.Context) ([]*models.ForwardRule, error)
	// getRuleFn overrides GetRule. | getRuleFn 覆盖 GetRule。
	getRuleFn func(ctx context.Context, id string) (*models.ForwardRule, error)
	// addRuleFn overrides AddRule. | addRuleFn 覆盖 AddRule。
	addRuleFn func(ctx context.Context, req *models.CreateRuleRequest) (*models.ForwardRule, error)
	// updateRuleFn overrides UpdateRule. | updateRuleFn 覆盖 UpdateRule。
	updateRuleFn func(ctx context.Context, id string, req *models.UpdateRuleRequest) (*models.ForwardRule, error)
	// deleteRuleFn overrides DeleteRule. | deleteRuleFn 覆盖 DeleteRule。
	deleteRuleFn func(ctx context.Context, id string) error
	// toggleRuleFn overrides ToggleRule. | toggleRuleFn 覆盖 ToggleRule。
	toggleRuleFn func(ctx context.Context, id string, enabled bool) (*models.ForwardRule, error)
	// replaceCertificateFn overrides ReplaceCertificate. | replaceCertificateFn 覆盖 ReplaceCertificate。
	replaceCertificateFn func(ctx context.Context, id, certPEM, keyPEM string) (*models.ForwardRule, error)
	// clearCertificateFn overrides ClearCertificate. | clearCertificateFn 覆盖 ClearCertificate。
	clearCertificateFn func(ctx context.Context, id string) (*models.ForwardRule, error)
	// snapshotFn overrides Snapshot. | snapshotFn 覆盖 Snapshot。
	snapshotFn func(ctx context.Context) ([]*models.ForwardRule, *models.Stats, error)
	// diagnosticsFn overrides Diagnostics. | diagnosticsFn 覆盖 Diagnostics。
	diagnosticsFn func(ctx context.Context) (*models.ManagerDiagnostics, error)
	// healthFn overrides Health. | healthFn 覆盖 Health。
	healthFn func(ctx context.Context) error
}

// ListRules implements RuleService.
// ListRules 实现 RuleService。
func (f *fakeRuleService) ListRules(ctx context.Context) ([]*models.ForwardRule, error) {
	if f.listRulesFn != nil {
		return f.listRulesFn(ctx)
	}
	return []*models.ForwardRule{}, nil
}

// GetRule implements RuleService.
// GetRule 实现 RuleService。
func (f *fakeRuleService) GetRule(ctx context.Context, id string) (*models.ForwardRule, error) {
	if f.getRuleFn != nil {
		return f.getRuleFn(ctx, id)
	}
	return nil, models.ErrRuleNotFound
}

// AddRule implements RuleService.
// AddRule 实现 RuleService。
func (f *fakeRuleService) AddRule(ctx context.Context, req *models.CreateRuleRequest) (*models.ForwardRule, error) {
	if f.addRuleFn != nil {
		return f.addRuleFn(ctx, req)
	}
	if req == nil {
		return nil, models.ErrValidation
	}
	now := time.Now().UTC()
	return &models.ForwardRule{
		ID:         "created-id",
		Name:       req.Name,
		ListenAddr: req.ListenAddr,
		ListenPort: req.ListenPort,
		Protocol:   req.Protocol,
		TargetAddr: req.TargetAddr,
		TargetPort: req.TargetPort,
		Enabled:    req.EnabledValue(),
		Status:     models.StatusActive,
		CreatedAt:  now,
		UpdatedAt:  now,
	}, nil
}

// UpdateRule implements RuleService.
// UpdateRule 实现 RuleService。
func (f *fakeRuleService) UpdateRule(ctx context.Context, id string, req *models.UpdateRuleRequest) (*models.ForwardRule, error) {
	if f.updateRuleFn != nil {
		return f.updateRuleFn(ctx, id, req)
	}
	if req == nil {
		return nil, models.ErrValidation
	}
	rule := &models.ForwardRule{ID: id, Status: models.StatusActive}
	if req.Name != nil {
		rule.Name = *req.Name
	}
	return rule, nil
}

// DeleteRule implements RuleService.
// DeleteRule 实现 RuleService。
func (f *fakeRuleService) DeleteRule(ctx context.Context, id string) error {
	if f.deleteRuleFn != nil {
		return f.deleteRuleFn(ctx, id)
	}
	return nil
}

// ToggleRule implements RuleService.
// ToggleRule 实现 RuleService。
func (f *fakeRuleService) ToggleRule(ctx context.Context, id string, enabled bool) (*models.ForwardRule, error) {
	if f.toggleRuleFn != nil {
		return f.toggleRuleFn(ctx, id, enabled)
	}
	status := models.StatusActive
	if !enabled {
		status = models.StatusInactive
	}
	return &models.ForwardRule{ID: id, Enabled: enabled, Status: status}, nil
}

// ReplaceCertificate implements RuleService.
// ReplaceCertificate 实现 RuleService。
func (f *fakeRuleService) ReplaceCertificate(ctx context.Context, id, certPEM, keyPEM string) (*models.ForwardRule, error) {
	if f.replaceCertificateFn != nil {
		return f.replaceCertificateFn(ctx, id, certPEM, keyPEM)
	}
	return nil, forward.ErrNotHTTPS
}

// ClearCertificate implements RuleService.
// ClearCertificate 实现 RuleService。
func (f *fakeRuleService) ClearCertificate(ctx context.Context, id string) (*models.ForwardRule, error) {
	if f.clearCertificateFn != nil {
		return f.clearCertificateFn(ctx, id)
	}
	return nil, forward.ErrNotHTTPS
}

// Snapshot implements RuleService.
// Snapshot 实现 RuleService。
func (f *fakeRuleService) Snapshot(ctx context.Context) ([]*models.ForwardRule, *models.Stats, error) {
	if f.snapshotFn != nil {
		return f.snapshotFn(ctx)
	}
	return []*models.ForwardRule{}, &models.Stats{}, nil
}

// Diagnostics implements RuleService.
// Diagnostics 实现 RuleService。
func (f *fakeRuleService) Diagnostics(ctx context.Context) (*models.ManagerDiagnostics, error) {
	if f.diagnosticsFn != nil {
		return f.diagnosticsFn(ctx)
	}
	return &models.ManagerDiagnostics{}, nil
}

// PoolStats implements RuleService.
// PoolStats 实现 RuleService。
func (f *fakeRuleService) PoolStats() models.PoolDiagnostics {
	return models.PoolDiagnostics{}
}

// Health implements RuleService.
// Health 实现 RuleService。
func (f *fakeRuleService) Health(ctx context.Context) error {
	if f.healthFn != nil {
		return f.healthFn(ctx)
	}
	return nil
}

// fakeAccessService is a programmable AccessService for handler tests.
// fakeAccessService 是处理器测试使用的可编程 AccessService。
type fakeAccessService struct {
	// listFn overrides List. | listFn 覆盖 List。
	listFn func(ctx context.Context) ([]*models.AccessRule, error)
	// getFn overrides Get. | getFn 覆盖 Get。
	getFn func(ctx context.Context, id string) (*models.AccessRule, error)
	// createFn overrides Create. | createFn 覆盖 Create。
	createFn func(ctx context.Context, req *models.CreateAccessRuleRequest) (*models.AccessRule, error)
	// updateFn overrides Update. | updateFn 覆盖 Update。
	updateFn func(ctx context.Context, id string, req *models.UpdateAccessRuleRequest) (*models.AccessRule, error)
	// deleteFn overrides Delete. | deleteFn 覆盖 Delete。
	deleteFn func(ctx context.Context, id string) error
	// status is returned by Status. | status 由 Status 返回。
	status access.Status
	// controller is returned by Controller. | controller 由 Controller 返回。
	controller *access.Controller
}

// List implements AccessService.
// List 实现 AccessService。
func (f *fakeAccessService) List(ctx context.Context) ([]*models.AccessRule, error) {
	if f.listFn != nil {
		return f.listFn(ctx)
	}
	return []*models.AccessRule{}, nil
}

// Get implements AccessService.
// Get 实现 AccessService。
func (f *fakeAccessService) Get(ctx context.Context, id string) (*models.AccessRule, error) {
	if f.getFn != nil {
		return f.getFn(ctx, id)
	}
	return nil, access.ErrRuleNotFound
}

// Create implements AccessService.
// Create 实现 AccessService。
func (f *fakeAccessService) Create(ctx context.Context, req *models.CreateAccessRuleRequest) (*models.AccessRule, error) {
	if f.createFn != nil {
		return f.createFn(ctx, req)
	}
	if req == nil {
		return nil, models.ErrInvalidAccessRule
	}
	return &models.AccessRule{
		ID:     "access-created-id",
		Name:   req.Name,
		Action: req.Action,
		Type:   req.Type,
		Field:  req.Field,
		Value:  req.Value,
	}, nil
}

// Update implements AccessService.
// Update 实现 AccessService。
func (f *fakeAccessService) Update(ctx context.Context, id string, req *models.UpdateAccessRuleRequest) (*models.AccessRule, error) {
	if f.updateFn != nil {
		return f.updateFn(ctx, id, req)
	}
	return &models.AccessRule{ID: id}, nil
}

// Delete implements AccessService.
// Delete 实现 AccessService。
func (f *fakeAccessService) Delete(ctx context.Context, id string) error {
	if f.deleteFn != nil {
		return f.deleteFn(ctx, id)
	}
	return nil
}

// Status implements AccessService.
// Status 实现 AccessService。
func (f *fakeAccessService) Status() access.Status { return f.status }

// Controller implements AccessService.
// Controller 实现 AccessService。
func (f *fakeAccessService) Controller() *access.Controller { return f.controller }

// testWebConfig returns a loopback web configuration for tests.
// testWebConfig 返回测试使用的回环 Web 配置。
func testWebConfig() config.WebConfig {
	return config.WebConfig{
		Host:                "127.0.0.1",
		Port:                0,
		ReadTimeoutSeconds:  5,
		WriteTimeoutSeconds: 5,
		IdleTimeoutSeconds:  30,
		MaxBodyBytes:        1 << 20,
	}
}

// newWebTestServer builds the production router wiring for tests.
// newWebTestServer 为测试构建生产路由装配。
func newWebTestServer(t *testing.T, cfg config.WebConfig, rules RuleService, accessRules AccessService) *httptest.Server {
	t.Helper()
	server := New(cfg, false, rules, accessRules, nil, nil)
	return httptest.NewServer(staticContentType(newWebTestRouter(server, cfg)))
}

// newWebTestRouter registers the same routes and middleware as Server.Start.
// newWebTestRouter 注册与 Server.Start 相同的路由与中间件。
func newWebTestRouter(server *Server, cfg config.WebConfig) *router.Router {
	r := router.New(
		router.WithMaxBodySize(cfg.MaxBodyBytes),
		router.WithNotFound(server.notFound),
		router.WithMethodNotAllowed(server.methodNotAllowed),
	)
	r.Use(requestid.RequestID(requestIDHeader))
	r.Use(recovery.Recover(nil))
	r.Use(accesslog.AccessLog(nil))
	r.Use(server.securityHeaders)
	server.allowedHosts = buildAllowedHosts(&cfg)
	r.Use(server.hostGuard)
	if cfg.Username != "" {
		r.Use(server.basicAuth)
	}
	server.registerAPIRoutes(r.Group("/api/v1"))
	server.registerAPIRoutes(r.Group("/api"))
	r.GET("/healthz", server.healthz)
	r.GET("/readyz", server.readyz)
	return r
}

// newDecodeTestServer exposes decodeJSON so its error sentinel can be asserted.
// newDecodeTestServer 暴露 decodeJSON，以便断言其错误哨兵。
func newDecodeTestServer(t *testing.T, cfg config.WebConfig) *httptest.Server {
	t.Helper()
	server := New(cfg, false, &fakeRuleService{}, nil, nil, nil)
	r := router.New(
		router.WithMaxBodySize(cfg.MaxBodyBytes),
		router.WithNotFound(server.notFound),
		router.WithMethodNotAllowed(server.methodNotAllowed),
	)
	r.Use(requestid.RequestID(requestIDHeader))
	r.Use(server.securityHeaders)
	r.POST("/test/decode", func(c *router.Ctx) {
		var request models.CreateRuleRequest
		err := server.decodeJSON(c, &request)
		if err == nil {
			writeOK(c, http.StatusOK, request, "")
			return
		}
		if errors.Is(err, ErrDecodeBody) {
			writeError(c, http.StatusBadRequest, CodeInvalidArgument, err.Error(), false)
			return
		}
		server.writeAPIError(c, err)
	})
	return httptest.NewServer(r)
}

// webResponse is one captured HTTP response.
// webResponse 是一个已捕获的 HTTP 响应。
type webResponse struct {
	// Header is the response header. | Header 是响应头。
	Header http.Header
	// Body is the response body. | Body 是响应正文。
	Body []byte
	// Status is the response status code. | Status 是响应状态码。
	Status int
}

// doWebRequest performs one HTTP request with optional headers.
// doWebRequest 执行一次带可选头的 HTTP 请求。
func doWebRequest(t *testing.T, client *http.Client, method, url, body string, headers map[string]string) webResponse {
	t.Helper()
	var reader io.Reader
	if body != "" {
		reader = strings.NewReader(body)
	}
	request, err := http.NewRequest(method, url, reader)
	if err != nil {
		t.Fatalf("http.NewRequest(%s %s) unexpected error: %v", method, url, err)
	}
	for key, value := range headers {
		request.Header.Set(key, value)
	}
	response, err := client.Do(request)
	if err != nil {
		t.Fatalf("%s %s unexpected error: %v", method, url, err)
	}
	responseBody, readErr := io.ReadAll(response.Body)
	_ = response.Body.Close()
	if readErr != nil {
		t.Fatalf("%s %s read body unexpected error: %v", method, url, readErr)
	}
	return webResponse{Status: response.StatusCode, Header: response.Header.Clone(), Body: responseBody}
}

// doBasicAuthRequest performs one request with HTTP Basic Auth credentials.
// doBasicAuthRequest 使用 HTTP Basic Auth 凭据执行一次请求。
func doBasicAuthRequest(t *testing.T, client *http.Client, method, url, username, password string) webResponse {
	t.Helper()
	request, err := http.NewRequest(method, url, nil)
	if err != nil {
		t.Fatalf("http.NewRequest(%s %s) unexpected error: %v", method, url, err)
	}
	request.SetBasicAuth(username, password)
	response, err := client.Do(request)
	if err != nil {
		t.Fatalf("%s %s unexpected error: %v", method, url, err)
	}
	responseBody, readErr := io.ReadAll(response.Body)
	_ = response.Body.Close()
	if readErr != nil {
		t.Fatalf("%s %s read body unexpected error: %v", method, url, readErr)
	}
	return webResponse{Status: response.StatusCode, Header: response.Header.Clone(), Body: responseBody}
}

// doJSONRequest performs a request with a JSON content type.
// doJSONRequest 执行一次 JSON 内容类型的请求。
func doJSONRequest(t *testing.T, client *http.Client, method, url, body string) webResponse {
	t.Helper()
	return doWebRequest(t, client, method, url, body, map[string]string{"Content-Type": "application/json"})
}

// newWebTestClient returns a bounded test HTTP client.
// newWebTestClient 返回带超时的测试 HTTP 客户端。
func newWebTestClient() *http.Client {
	return &http.Client{Timeout: 10 * time.Second}
}

// decodeEnvelope decodes a JSON API envelope.
// decodeEnvelope 解码 JSON API 信封。
func decodeEnvelope(t *testing.T, response webResponse) apiEnvelope {
	t.Helper()
	var envelope apiEnvelope
	if err := json.Unmarshal(response.Body, &envelope); err != nil {
		t.Fatalf("json.Unmarshal(%q) unexpected error: %v", response.Body, err)
	}
	return envelope
}

// dataMap extracts the envelope data object.
// dataMap 提取信封数据对象。
func dataMap(t *testing.T, envelope apiEnvelope) map[string]any {
	t.Helper()
	data, ok := envelope.Data.(map[string]any)
	if !ok {
		t.Fatalf("envelope data type = %T, want map[string]any", envelope.Data)
	}
	return data
}

// dataSlice extracts the envelope data array.
// dataSlice 提取信封数据数组。
func dataSlice(t *testing.T, envelope apiEnvelope) []any {
	t.Helper()
	data, ok := envelope.Data.([]any)
	if !ok {
		t.Fatalf("envelope data type = %T, want []any", envelope.Data)
	}
	return data
}

// countingRuleService wraps a fake and counts create calls under a lock.
// countingRuleService 包装 fake 并在锁内统计创建调用。
type countingRuleService struct {
	// fake is the embedded service. | fake 是内嵌服务。
	fake *fakeRuleService
	// mu guards calls. | mu 保护 calls。
	mu sync.Mutex
	// createCalls counts AddRule invocations. | createCalls 统计 AddRule 调用。
	createCalls int
}

// AddRule implements RuleService and counts calls.
// AddRule 实现 RuleService 并统计调用。
func (c *countingRuleService) AddRule(ctx context.Context, req *models.CreateRuleRequest) (*models.ForwardRule, error) {
	c.mu.Lock()
	c.createCalls++
	c.mu.Unlock()
	return c.fake.AddRule(ctx, req)
}

// count returns the observed AddRule call count.
// count 返回观察到的 AddRule 调用数。
func (c *countingRuleService) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.createCalls
}

// The counting service forwards every other method to the embedded fake.
// 计数服务把其余方法全部转发给内嵌 fake。
func (c *countingRuleService) ListRules(ctx context.Context) ([]*models.ForwardRule, error) {
	return c.fake.ListRules(ctx)
}

// GetRule forwards to the embedded fake. | GetRule 转发给内嵌 fake。
func (c *countingRuleService) GetRule(ctx context.Context, id string) (*models.ForwardRule, error) {
	return c.fake.GetRule(ctx, id)
}

// UpdateRule forwards to the embedded fake. | UpdateRule 转发给内嵌 fake。
func (c *countingRuleService) UpdateRule(ctx context.Context, id string, req *models.UpdateRuleRequest) (*models.ForwardRule, error) {
	return c.fake.UpdateRule(ctx, id, req)
}

// DeleteRule forwards to the embedded fake. | DeleteRule 转发给内嵌 fake。
func (c *countingRuleService) DeleteRule(ctx context.Context, id string) error {
	return c.fake.DeleteRule(ctx, id)
}

// ToggleRule forwards to the embedded fake. | ToggleRule 转发给内嵌 fake。
func (c *countingRuleService) ToggleRule(ctx context.Context, id string, enabled bool) (*models.ForwardRule, error) {
	return c.fake.ToggleRule(ctx, id, enabled)
}

// ReplaceCertificate forwards to the embedded fake. | ReplaceCertificate 转发给内嵌 fake。
func (c *countingRuleService) ReplaceCertificate(ctx context.Context, id, certPEM, keyPEM string) (*models.ForwardRule, error) {
	return c.fake.ReplaceCertificate(ctx, id, certPEM, keyPEM)
}

// ClearCertificate forwards to the embedded fake. | ClearCertificate 转发给内嵌 fake。
func (c *countingRuleService) ClearCertificate(ctx context.Context, id string) (*models.ForwardRule, error) {
	return c.fake.ClearCertificate(ctx, id)
}

// Snapshot forwards to the embedded fake. | Snapshot 转发给内嵌 fake。
func (c *countingRuleService) Snapshot(ctx context.Context) ([]*models.ForwardRule, *models.Stats, error) {
	return c.fake.Snapshot(ctx)
}

// Diagnostics forwards to the embedded fake. | Diagnostics 转发给内嵌 fake。
func (c *countingRuleService) Diagnostics(ctx context.Context) (*models.ManagerDiagnostics, error) {
	return c.fake.Diagnostics(ctx)
}

// PoolStats forwards to the embedded fake. | PoolStats 转发给内嵌 fake。
func (c *countingRuleService) PoolStats() models.PoolDiagnostics {
	return c.fake.PoolStats()
}

// Health forwards to the embedded fake. | Health 转发给内嵌 fake。
func (c *countingRuleService) Health(ctx context.Context) error {
	return c.fake.Health(ctx)
}
