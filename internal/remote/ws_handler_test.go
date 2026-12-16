package remote

import (
	"bytes"
	"context"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shibingli/ydx/websocket"

	"github.com/shibingli/go-port-forward/internal/models"
)

// startVNCEchoTarget starts a TCP target that greets like VNC and echoes bytes.
// startVNCEchoTarget 启动一个像 VNC 一样问候并回显字节的 TCP 目标。
func startVNCEchoTarget(t *testing.T) (address string, port int, stop func()) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}
	host, portText, err := net.SplitHostPort(listener.Addr().String())
	if err != nil {
		_ = listener.Close()
		t.Fatalf("SplitHostPort: %v", err)
	}
	port, err = strconv.Atoi(portText)
	if err != nil {
		_ = listener.Close()
		t.Fatalf("Atoi(%q): %v", portText, err)
	}
	acceptDone := make(chan struct{})
	go func() {
		defer close(acceptDone)
		for {
			conn, acceptErr := listener.Accept()
			if acceptErr != nil {
				return
			}
			go func(conn net.Conn) {
				defer func() { _ = conn.Close() }()
				_, _ = conn.Write([]byte("RFB 003.008\n"))
				_, _ = io.Copy(conn, conn)
			}(conn)
		}
	}()
	stop = func() {
		_ = listener.Close()
		select {
		case <-acceptDone:
		case <-time.After(5 * time.Second):
			t.Error("VNC target accept loop did not stop | VNC 目标接收循环未停止")
		}
	}
	return host, port, stop
}

// TestHandleVNCBridge verifies raw binary bridging without protocol rewriting.
// TestHandleVNCBridge 验证无协议改写的原始二进制桥接。
func TestHandleVNCBridge(t *testing.T) {
	service, _ := newTestService(t)
	address, port, stopTarget := startVNCEchoTarget(t)
	defer stopTarget()
	host := mustCreateHost(t, service, &models.CreateHostRequest{
		Name:     "integration-vnc",
		Address:  address,
		Port:     port,
		Protocol: models.HostProtocolVNC,
		Username: "viewer",
	})

	httpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		service.HandleVNC(handlerRouter(w, r, host.ID))
	}))
	defer httpServer.Close()

	conn, err := websocket.Dial(context.Background(), testWebSocketURL(httpServer, host.ID, ""), websocket.DialOptions{
		HandshakeTimeout: 5 * time.Second,
		MaxMessageSize:   1 << 20,
	})
	if err != nil {
		t.Fatalf("websocket.Dial: %v", err)
	}
	defer func() { _ = conn.Close(websocket.CloseNormalClosure, "test done | 测试结束") }()

	var banner bytes.Buffer
	deadline := time.Now().Add(10 * time.Second)
	for !bytes.Contains(banner.Bytes(), []byte("RFB 003.008")) {
		_ = conn.SetReadDeadline(deadline)
		opcode, data, readErr := conn.ReadMessage()
		if readErr != nil {
			t.Fatalf("ReadMessage before banner: %v", readErr)
		}
		if opcode != websocket.BinaryMessage {
			t.Fatalf("banner opcode = %v, want binary", opcode)
		}
		banner.Write(data)
	}
	if banner.String() != "RFB 003.008\n" {
		t.Fatalf("banner = %q, want raw VNC greeting", banner.String())
	}

	payload := []byte{0x00, 0x01, 0x02, 0xFF, 'p', 'i', 'n', 'g'}
	if err := conn.WriteMessage(websocket.BinaryMessage, payload); err != nil {
		t.Fatalf("write binary: %v", err)
	}
	var echoed bytes.Buffer
	for !bytes.Equal(echoed.Bytes(), payload) {
		_ = conn.SetReadDeadline(deadline)
		opcode, data, readErr := conn.ReadMessage()
		if readErr != nil {
			t.Fatalf("ReadMessage before echo: %v", readErr)
		}
		if opcode != websocket.BinaryMessage {
			t.Fatalf("echo opcode = %v, want binary", opcode)
		}
		echoed.Write(data)
		if echoed.Len() > len(payload) {
			t.Fatalf("echo grew beyond payload: %v", echoed.Bytes())
		}
	}

	if err := conn.Close(websocket.CloseNormalClosure, "test done | 测试结束"); err != nil {
		t.Logf("conn.Close: %v", err)
	}
	persisted, err := service.GetHost(context.Background(), host.ID)
	if err != nil {
		t.Fatalf("GetHost after VNC session: %v", err)
	}
	if persisted.LastConnectedAt.IsZero() {
		t.Fatal("VNC LastConnectedAt was not persisted | VNC LastConnectedAt 未持久化")
	}
	waitForNoActiveSessions(t, service)
}

// TestHandlersRejectProtocolMismatch verifies pre-upgrade protocol guards.
// TestHandlersRejectProtocolMismatch 验证升级前协议守卫。
func TestHandlersRejectProtocolMismatch(t *testing.T) {
	service, _ := newTestService(t)
	sshHost := mustCreateHost(t, service, &models.CreateHostRequest{
		Name:     "ssh-only",
		Address:  "10.7.7.1",
		Protocol: models.HostProtocolSSH,
		Username: "root",
	})
	vncHost := mustCreateHost(t, service, &models.CreateHostRequest{
		Name:     "vnc-only",
		Address:  "10.7.7.2",
		Protocol: models.HostProtocolVNC,
		Username: "viewer",
	})

	cases := []struct {
		name    string
		hostID  string
		handler func(*httptest.ResponseRecorder, *http.Request)
		want    int
	}{
		{
			name:   "vnc-handler-on-ssh-host",
			hostID: sshHost.ID,
			handler: func(w *httptest.ResponseRecorder, r *http.Request) {
				service.HandleVNC(handlerRouter(w, r, sshHost.ID))
			},
			want: http.StatusBadRequest,
		},
		{
			name:   "ssh-handler-on-vnc-host",
			hostID: vncHost.ID,
			handler: func(w *httptest.ResponseRecorder, r *http.Request) {
				service.HandleSSH(handlerRouter(w, r, vncHost.ID))
			},
			want: http.StatusBadRequest,
		},
		{
			name:   "missing-host",
			hostID: models.NewID(),
			handler: func(w *httptest.ResponseRecorder, r *http.Request) {
				service.HandleSSH(handlerRouter(w, r, models.NewID()))
			},
			want: http.StatusNotFound,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			request := httptest.NewRequest(http.MethodGet, "/hosts/"+tc.hostID, nil)
			tc.handler(recorder, request)
			if recorder.Code != tc.want {
				t.Fatalf("status = %d, want %d (body %q)", recorder.Code, tc.want, recorder.Body.String())
			}
			if recorder.Header().Get("Upgrade") != "" {
				t.Fatal("failed preflight still upgraded the connection | 预检失败仍升级了连接")
			}
		})
	}
}

// TestSessionLimitPreflight verifies the max_sessions guard before upgrade.
// TestSessionLimitPreflight 验证升级前的 max_sessions 守卫。
func TestSessionLimitPreflight(t *testing.T) {
	cfg := testConfig()
	cfg.MaxSessions = 1
	service, _ := newTestServiceWithConfig(t, cfg)
	host := mustCreateHost(t, service, &models.CreateHostRequest{
		Name:     "limited",
		Address:  "10.7.8.1",
		Protocol: models.HostProtocolSSH,
		Username: "root",
	})
	if err := service.beginSession(); err != nil {
		t.Fatalf("beginSession: %v", err)
	}
	defer func() {
		service.finishUpgrade()
		service.endSession()
	}()

	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/hosts/"+host.ID, nil)
	service.HandleSSH(handlerRouter(recorder, request, host.ID))
	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503 (body %q)", recorder.Code, recorder.Body.String())
	}
	if service.ActiveSessions() != 1 {
		t.Fatalf("active sessions = %d, want 1", service.ActiveSessions())
	}
}

// TestShutdownRejectsNewSessions verifies the closed guard.
// TestShutdownRejectsNewSessions 验证关闭后的拒绝。
func TestShutdownRejectsNewSessions(t *testing.T) {
	service, _ := newTestService(t)
	host := mustCreateHost(t, service, &models.CreateHostRequest{
		Name:     "closed",
		Address:  "10.7.9.1",
		Protocol: models.HostProtocolSSH,
		Username: "root",
	})
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := service.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	recorder := httptest.NewRecorder()
	request := httptest.NewRequest(http.MethodGet, "/hosts/"+host.ID, nil)
	service.HandleSSH(handlerRouter(recorder, request, host.ID))
	if recorder.Code != http.StatusServiceUnavailable {
		t.Fatalf("status = %d, want 503 (body %q)", recorder.Code, recorder.Body.String())
	}
	if !strings.Contains(recorder.Body.String(), "closed") {
		t.Fatalf("body %q does not mention closed service", recorder.Body.String())
	}
}
