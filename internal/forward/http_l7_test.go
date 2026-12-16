package forward

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/shibingli/ydx/websocket"

	"github.com/shibingli/go-port-forward/internal/models"
)

// startWebSocketEcho starts a WebSocket echo upstream.
// startWebSocketEcho 启动 WebSocket 回显上游。
func startWebSocketEcho(t *testing.T) *httptest.Server {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Upgrade(w, r, websocket.Options{
			CheckOrigin: func(*http.Request) bool { return true },
		})
		if err != nil {
			return
		}
		defer func() { _ = conn.Close(websocket.CloseNormalClosure, "done") }()
		opcode, payload, err := conn.ReadMessage()
		if err != nil {
			return
		}
		_ = conn.WriteMessage(opcode, payload)
	}))
	t.Cleanup(server.Close)
	return server
}

// serverPort extracts the listener port from an httptest URL.
// serverPort 从 httptest URL 提取监听端口。
func serverPort(t *testing.T, raw string) int {
	t.Helper()
	_, portText, err := net.SplitHostPort(strings.TrimPrefix(raw, "http://"))
	if err != nil {
		t.Fatalf("SplitHostPort(%q): %v", raw, err)
	}
	port := 0
	for _, ch := range portText {
		port = port*10 + int(ch-'0')
	}
	return port
}

// TestHTTPWebSocketForwarding verifies WebSocket upgrades are bridged raw.
// TestHTTPWebSocketForwarding 校验 WebSocket 升级被原样桥接。
func TestHTTPWebSocketForwarding(t *testing.T) {
	upstream := startWebSocketEcho(t)
	manager := newTestManager(t, testForwardConfig(t), nil)
	rule := addTestRule(t, manager, &models.CreateRuleRequest{
		Name:       "ws",
		ListenAddr: "127.0.0.1",
		ListenPort: 0,
		Protocol:   models.ProtocolHTTP,
		TargetAddr: "127.0.0.1",
		TargetPort: serverPort(t, upstream.URL),
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, err := websocket.Dial(ctx, fmt.Sprintf("ws://127.0.0.1:%d/socket", rule.ListenPort), websocket.DialOptions{})
	if err != nil {
		t.Fatalf("websocket.Dial: %v", err)
	}
	defer func() { _ = conn.CloseNow() }()
	if err := conn.WriteMessage(websocket.BinaryMessage, []byte("hello-ws")); err != nil {
		t.Fatalf("WriteMessage: %v", err)
	}
	_, payload, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("ReadMessage: %v", err)
	}
	if string(payload) != "hello-ws" {
		t.Fatalf("payload = %q, want hello-ws", payload)
	}
}

// TestHTTPSSEForwarding verifies SSE responses stream through the forwarder.
// TestHTTPSSEForwarding 校验 SSE 响应通过转发器流式返回。
func TestHTTPSSEForwarding(t *testing.T) {
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = io.WriteString(w, "data: one\n\n")
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
	}))
	defer upstream.Close()
	manager := newTestManager(t, testForwardConfig(t), nil)
	rule := addTestRule(t, manager, &models.CreateRuleRequest{
		Name:       "sse",
		ListenAddr: "127.0.0.1",
		ListenPort: 0,
		Protocol:   models.ProtocolHTTP,
		TargetAddr: "127.0.0.1",
		TargetPort: serverPort(t, upstream.URL),
	})
	request, err := http.NewRequest(http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d/events", rule.ListenPort), nil)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	request.Header.Set("Accept", "text/event-stream")
	response, err := (&http.Client{Timeout: 5 * time.Second}).Do(request)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer func() { _ = response.Body.Close() }()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatalf("read body: %v", err)
	}
	if !strings.Contains(string(body), "data: one") {
		t.Fatalf("SSE body = %q", body)
	}
}

// TestHTTPHeaderSanitizationAndMIME verifies custom headers/MIME survive while
// hop-by-hop headers are removed.
// TestHTTPHeaderSanitizationAndMIME 校验自定义头/MIME 保留、逐跳头被移除。
func TestHTTPHeaderSanitizationAndMIME(t *testing.T) {
	received := make(chan http.Header, 1)
	upstream := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		received <- r.Header.Clone()
		w.Header().Set("Content-Type", "application/vnd.test+json; charset=utf-8")
		w.Header().Set("X-Upstream", "yes")
		w.Header().Set("Connection", "X-Hop")
		w.Header().Set("X-Hop", "drop-me")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer upstream.Close()
	manager := newTestManager(t, testForwardConfig(t), nil)
	rule := addTestRule(t, manager, &models.CreateRuleRequest{
		Name:       "headers",
		ListenAddr: "127.0.0.1",
		ListenPort: 0,
		Protocol:   models.ProtocolHTTP,
		TargetAddr: "127.0.0.1",
		TargetPort: serverPort(t, upstream.URL),
	})
	request, err := http.NewRequest(http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d/data", rule.ListenPort), nil)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	request.Header.Set("X-Custom", "keep-me")
	request.Header.Set("Connection", "X-Remove")
	request.Header.Set("X-Remove", "drop-me")
	request.Header.Set("Proxy-Connection", "keep-alive")
	request.Header.Set("Upgrade", "h2c")
	response, err := (&http.Client{Timeout: 5 * time.Second}).Do(request)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer func() { _ = response.Body.Close() }()
	if got := response.Header.Get("Content-Type"); got != "application/vnd.test+json; charset=utf-8" {
		t.Fatalf("Content-Type = %q", got)
	}
	if got := response.Header.Get("X-Upstream"); got != "yes" {
		t.Fatalf("X-Upstream = %q", got)
	}
	if got := response.Header.Get("X-Hop"); got != "" {
		t.Fatalf("response exposed hop-by-hop X-Hop = %q", got)
	}
	headers := <-received
	if headers.Get("X-Custom") != "keep-me" {
		t.Fatalf("upstream X-Custom = %q", headers.Get("X-Custom"))
	}
	for _, removed := range []string{"X-Remove", "Proxy-Connection", "Upgrade", "Connection"} {
		if headers.Get(removed) != "" {
			t.Fatalf("upstream received hop-by-hop header %s=%q", removed, headers.Get(removed))
		}
	}
}

// TestHTTPL7FlagsRejectDisabledProtocols verifies the WebSocket/SSE switches.
// TestHTTPL7FlagsRejectDisabledProtocols 校验 WebSocket/SSE 开关。
func TestHTTPL7FlagsRejectDisabledProtocols(t *testing.T) {
	upstream := startWebSocketEcho(t)
	manager := newTestManager(t, testForwardConfig(t), nil)
	disabled := false
	rule := addTestRule(t, manager, &models.CreateRuleRequest{
		Name:             "no-ws",
		ListenAddr:       "127.0.0.1",
		ListenPort:       0,
		Protocol:         models.ProtocolHTTP,
		TargetAddr:       "127.0.0.1",
		TargetPort:       serverPort(t, upstream.URL),
		WebSocketEnabled: &disabled,
		SSEEnabled:       &disabled,
	})
	request, err := http.NewRequest(http.MethodGet, fmt.Sprintf("http://127.0.0.1:%d/events", rule.ListenPort), nil)
	if err != nil {
		t.Fatalf("NewRequest: %v", err)
	}
	request.Header.Set("Accept", "text/event-stream")
	response, err := (&http.Client{Timeout: 5 * time.Second}).Do(request)
	if err != nil {
		t.Fatalf("request: %v", err)
	}
	defer func() { _ = response.Body.Close() }()
	if response.StatusCode != http.StatusNotAcceptable {
		t.Fatalf("SSE disabled status = %d, want 406", response.StatusCode)
	}
}
