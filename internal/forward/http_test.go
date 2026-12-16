package forward

import (
	"bytes"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/shibingli/go-port-forward/internal/models"
)

// recordedRequest is one upstream request observed by the test server.
// recordedRequest 是测试服务观察到的单个上游请求。
type recordedRequest struct {
	// Method is the HTTP method. | Method 是 HTTP 方法。
	Method string
	// Path is the request path. | Path 是请求路径。
	Path string
	// RawQuery is the encoded query string. | RawQuery 是编码后的查询串。
	RawQuery string
	// Host is the upstream Host header. | Host 是上游 Host 头。
	Host string
	// Body is the request body. | Body 是请求正文。
	Body string
	// ForwardedFor is the X-Forwarded-For header. | ForwardedFor 是 X-Forwarded-For 头。
	ForwardedFor string
	// Custom is the X-Custom header. | Custom 是 X-Custom 头。
	Custom string
}

// httpUpstream records requests and returns a fixed response.
// httpUpstream 记录请求并返回固定响应。
type httpUpstream struct {
	// mu guards requests. | mu 保护 requests。
	mu sync.Mutex
	// requests holds the observed requests. | requests 保存观察到的请求。
	requests []recordedRequest
	// body is the response body. | body 是响应正文。
	body string
}

// startHTTPUpstream starts an httptest upstream and returns its address parts.
// startHTTPUpstream 启动 httptest 上游并返回其地址组成部分。
func startHTTPUpstream(t *testing.T, responseBody string) (*httpUpstream, string, int) {
	t.Helper()
	upstream := &httpUpstream{body: responseBody}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		upstream.mu.Lock()
		upstream.requests = append(upstream.requests, recordedRequest{
			Method:       r.Method,
			Path:         r.URL.Path,
			RawQuery:     r.URL.RawQuery,
			Host:         r.Host,
			Body:         string(body),
			ForwardedFor: r.Header.Get("X-Forwarded-For"),
			Custom:       r.Header.Get("X-Custom"),
		})
		upstream.mu.Unlock()
		w.Header().Set("X-Upstream", "yes")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(responseBody))
	}))
	t.Cleanup(server.Close)
	host, portText, err := net.SplitHostPort(server.Listener.Addr().String())
	if err != nil {
		t.Fatalf("net.SplitHostPort(%q) unexpected error: %v", server.Listener.Addr().String(), err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatalf("strconv.Atoi(%q) unexpected error: %v", portText, err)
	}
	return upstream, host, port
}

// count returns the number of observed upstream requests.
// count 返回观察到的上游请求数。
func (u *httpUpstream) count() int {
	u.mu.Lock()
	defer u.mu.Unlock()
	return len(u.requests)
}

// last returns the most recent observed request.
// last 返回最近观察到的请求。
func (u *httpUpstream) last(t *testing.T) recordedRequest {
	t.Helper()
	u.mu.Lock()
	defer u.mu.Unlock()
	if len(u.requests) == 0 {
		t.Fatal("upstream received no request")
	}
	return u.requests[len(u.requests)-1]
}

// addHTTPRule creates an HTTP/HTTPS rule that targets the test upstream.
// addHTTPRule 创建指向测试上游的 HTTP/HTTPS 规则。
func addHTTPRule(t *testing.T, manager *Manager, request *models.CreateRuleRequest, upstreamHost string, upstreamPort, listenPort int) *models.ForwardRule {
	t.Helper()
	request.ListenAddr = "127.0.0.1"
	request.ListenPort = listenPort
	request.TargetAddr = upstreamHost
	request.TargetPort = upstreamPort
	if request.TargetScheme == "" {
		request.TargetScheme = string(models.ProtocolHTTP)
	}
	rule := addTestRule(t, manager, request)
	if rule.Status != models.StatusActive {
		t.Fatalf("HTTP rule status = %q, want %q (error: %s)", rule.Status, models.StatusActive, rule.ErrorMsg)
	}
	return rule
}

// newHTTPClient returns a client with bounded timeouts for local tests.
// newHTTPClient 返回带超时的本地测试客户端。
func newHTTPClient() *http.Client {
	return &http.Client{Timeout: 10 * time.Second}
}

// TestHTTPForwardRequestAndStats verifies method, path, forwarded headers, and counters.
// TestHTTPForwardRequestAndStats 校验方法、路径、转发头与计数。
func TestHTTPForwardRequestAndStats(t *testing.T) {
	cases := []struct {
		name         string
		preserveHost bool
		wantHost     func(upstreamHost string, upstreamPort int) string
	}{
		{
			name:         "rewrite host",
			preserveHost: false,
			wantHost: func(upstreamHost string, upstreamPort int) string {
				return net.JoinHostPort(upstreamHost, strconv.Itoa(upstreamPort))
			},
		},
		{
			name:         "preserve host",
			preserveHost: true,
			wantHost: func(string, int) string {
				return "origin.example.test"
			},
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			responseBody := "upstream-ok"
			upstream, upstreamHost, upstreamPort := startHTTPUpstream(t, responseBody)
			manager := newTestManager(t, testForwardConfig(t), nil)
			listenPort := freeTCPPort(t)
			rule := addHTTPRule(t, manager, &models.CreateRuleRequest{
				Name:         "http-" + testCase.name,
				Protocol:     models.ProtocolHTTP,
				PreserveHost: testCase.preserveHost,
			}, upstreamHost, upstreamPort, listenPort)

			payload := []byte("request payload")
			request, err := http.NewRequest(http.MethodPost,
				"http://"+forwarderPort("127.0.0.1", listenPort)+"/api/items?q=1",
				bytes.NewReader(payload))
			if err != nil {
				t.Fatalf("http.NewRequest() unexpected error: %v", err)
			}
			request.Host = "origin.example.test"
			request.Header.Set("X-Custom", "custom-value")
			response, err := newHTTPClient().Do(request)
			if err != nil {
				t.Fatalf("HTTP request unexpected error: %v", err)
			}
			body, readErr := io.ReadAll(response.Body)
			_ = response.Body.Close()
			if readErr != nil {
				t.Fatalf("read response body unexpected error: %v", readErr)
			}
			if response.StatusCode != http.StatusOK {
				t.Fatalf("response status = %d, want 200 (body %q)", response.StatusCode, body)
			}
			if string(body) != responseBody {
				t.Fatalf("response body = %q, want %q", body, responseBody)
			}
			if got := response.Header.Get("X-Upstream"); got != "yes" {
				t.Fatalf("X-Upstream header = %q, want %q", got, "yes")
			}

			record := upstream.last(t)
			if record.Method != http.MethodPost {
				t.Fatalf("upstream method = %q, want POST", record.Method)
			}
			if record.Path != "/api/items" {
				t.Fatalf("upstream path = %q, want %q", record.Path, "/api/items")
			}
			if record.RawQuery != "q=1" {
				t.Fatalf("upstream query = %q, want %q", record.RawQuery, "q=1")
			}
			if record.Body != string(payload) {
				t.Fatalf("upstream body = %q, want %q", record.Body, payload)
			}
			if record.Custom != "custom-value" {
				t.Fatalf("upstream X-Custom = %q, want %q", record.Custom, "custom-value")
			}
			if record.ForwardedFor == "" {
				t.Fatal("upstream X-Forwarded-For is empty")
			}
			if wantHost := testCase.wantHost(upstreamHost, upstreamPort); record.Host != wantHost {
				t.Fatalf("upstream Host = %q, want %q", record.Host, wantHost)
			}

			waitFor(t, 5*time.Second, func() bool {
				snapshot := mustGetRule(t, manager, rule.ID)
				return snapshot.ActiveConns == 0 &&
					snapshot.TotalConns == 1 &&
					snapshot.BytesIn == int64(len(payload)) &&
					snapshot.BytesOut == int64(len(responseBody))
			}, "HTTP request counters")
		})
	}
}

// TestHTTPWAFBlocksMaliciousRequests verifies WAF blocking without upstream calls.
// TestHTTPWAFBlocksMaliciousRequests 校验 WAF 拦截恶意请求且不触达上游。
func TestHTTPWAFBlocksMaliciousRequests(t *testing.T) {
	upstream, upstreamHost, upstreamPort := startHTTPUpstream(t, "waf-ok")
	manager := newTestManager(t, testForwardConfig(t), nil)
	listenPort := freeTCPPort(t)
	rule := addHTTPRule(t, manager, &models.CreateRuleRequest{
		Name:       "http-waf",
		Protocol:   models.ProtocolHTTP,
		WAFEnabled: true,
		WAFMode:    models.WAFModeBlock,
	}, upstreamHost, upstreamPort, listenPort)
	if !rule.WAFEnabled {
		t.Fatal("WAF-enabled rule was not persisted with WAF enabled")
	}

	baseURL := "http://" + forwarderPort("127.0.0.1", listenPort)
	client := newHTTPClient()

	benign, err := client.Get(baseURL + "/safe?q=hello")
	if err != nil {
		t.Fatalf("benign request unexpected error: %v", err)
	}
	benignBody, _ := io.ReadAll(benign.Body)
	_ = benign.Body.Close()
	if benign.StatusCode != http.StatusOK {
		t.Fatalf("benign status = %d, want 200 (body %q)", benign.StatusCode, benignBody)
	}
	if upstream.count() != 1 {
		t.Fatalf("upstream request count = %d, want 1", upstream.count())
	}

	cases := []struct {
		name string
		path string
	}{
		{name: "path traversal", path: "/etc/passwd"},
		{name: "sql injection", path: "/search?q=%27%20OR%201%3D1--"},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			response, requestErr := client.Get(baseURL + testCase.path)
			if requestErr != nil {
				t.Fatalf("malicious request unexpected error: %v", requestErr)
			}
			body, _ := io.ReadAll(response.Body)
			_ = response.Body.Close()
			if response.StatusCode != http.StatusForbidden {
				t.Fatalf("malicious status = %d, want 403 (body %q)", response.StatusCode, body)
			}
			if upstream.count() != 1 {
				t.Fatalf("upstream request count = %d after blocked request, want 1", upstream.count())
			}
		})
	}

	snapshot := mustGetRule(t, manager, rule.ID)
	if snapshot.Status != models.StatusActive {
		t.Fatalf("WAF rule status = %q, want active (error: %s)", snapshot.Status, snapshot.ErrorMsg)
	}
}

// TestHTTPAccessControl verifies deny returns 403 and allow reaches the upstream.
// TestHTTPAccessControl 校验 deny 返回 403、allow 触达上游。
func TestHTTPAccessControl(t *testing.T) {
	cases := []struct {
		name          string
		action        models.AccessAction
		defaultAction models.AccessAction
		wantStatus    int
		wantUpstream  int
	}{
		{name: "deny loopback", action: models.AccessDeny, defaultAction: models.AccessAllow, wantStatus: http.StatusForbidden, wantUpstream: 0},
		{name: "allow loopback over default deny", action: models.AccessAllow, defaultAction: models.AccessDeny, wantStatus: http.StatusOK, wantUpstream: 1},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			upstream, upstreamHost, upstreamPort := startHTTPUpstream(t, "access-ok")
			controller := newIPAccessController(t, testCase.action, "127.0.0.1", testCase.defaultAction)
			manager := newTestManager(t, testForwardConfig(t), controller)
			listenPort := freeTCPPort(t)
			addHTTPRule(t, manager, &models.CreateRuleRequest{
				Name:     "http-access-" + testCase.name,
				Protocol: models.ProtocolHTTP,
			}, upstreamHost, upstreamPort, listenPort)

			response, err := newHTTPClient().Get("http://" + forwarderPort("127.0.0.1", listenPort) + "/ok")
			if err != nil {
				t.Fatalf("HTTP request unexpected error: %v", err)
			}
			body, _ := io.ReadAll(response.Body)
			_ = response.Body.Close()
			if response.StatusCode != testCase.wantStatus {
				t.Fatalf("response status = %d, want %d (body %q)", response.StatusCode, testCase.wantStatus, body)
			}
			if testCase.wantUpstream == 0 && upstream.count() != 0 {
				t.Fatalf("upstream request count = %d, want 0", upstream.count())
			}
			if testCase.wantUpstream > 0 && upstream.count() != testCase.wantUpstream {
				t.Fatalf("upstream request count = %d, want %d", upstream.count(), testCase.wantUpstream)
			}
		})
	}
}

// TestHTTPForwardResponseBodyLimit verifies the proxy enforces the configured response cap.
// TestHTTPForwardResponseBodyLimit 校验代理执行配置的响应正文上限。
func TestHTTPForwardResponseBodyLimit(t *testing.T) {
	upstream, upstreamHost, upstreamPort := startHTTPUpstream(t, "response larger than eight bytes")
	cfg := testForwardConfig(t)
	cfg.HTTPMaxBodyBytes = 8
	manager := newTestManager(t, cfg, nil)
	listenPort := freeTCPPort(t)
	addHTTPRule(t, manager, &models.CreateRuleRequest{
		Name:     "http-response-limit",
		Protocol: models.ProtocolHTTP,
	}, upstreamHost, upstreamPort, listenPort)

	response, err := newHTTPClient().Get("http://" + forwarderPort("127.0.0.1", listenPort) + "/large")
	if err != nil {
		t.Fatalf("oversized response request unexpected error: %v", err)
	}
	body, _ := io.ReadAll(response.Body)
	_ = response.Body.Close()
	if response.StatusCode != http.StatusBadGateway {
		t.Fatalf("oversized response status = %d, want 502 (body %q)", response.StatusCode, body)
	}
	if upstream.count() != 1 {
		t.Fatalf("upstream request count = %d, want 1", upstream.count())
	}
}
