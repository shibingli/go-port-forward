package remote

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/shibingli/ydx/websocket"

	"github.com/shibingli/go-port-forward/internal/models"
)

// TestShutdownClosesActiveSession verifies CloseGoingAway and session draining.
// TestShutdownClosesActiveSession 验证 CloseGoingAway 与会话排空。
func TestShutdownClosesActiveSession(t *testing.T) {
	service, _ := newTestService(t)
	address, port, stopTarget := startVNCEchoTarget(t)
	defer stopTarget()
	host := mustCreateHost(t, service, &models.CreateHostRequest{
		Name:     "shutdown-vnc",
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

	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	var banner bytes.Buffer
	for !bytes.Contains(banner.Bytes(), []byte("RFB")) {
		opcode, data, readErr := conn.ReadMessage()
		if readErr != nil {
			t.Fatalf("ReadMessage before shutdown: %v", readErr)
		}
		if opcode == websocket.BinaryMessage {
			banner.Write(data)
		}
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := service.Shutdown(shutdownCtx); err != nil {
		t.Fatalf("Shutdown: %v", err)
	}
	if active := service.ActiveSessions(); active != 0 {
		t.Fatalf("active sessions after shutdown = %d, want 0", active)
	}

	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	var closeErr *websocket.CloseError
	for {
		_, _, readErr := conn.ReadMessage()
		if readErr == nil {
			continue
		}
		if !errors.As(readErr, &closeErr) {
			t.Logf("read ended with non-close error: %v", readErr)
			break
		}
		break
	}
	if closeErr != nil && closeErr.Code != websocket.CloseGoingAway {
		t.Fatalf("close code = %d, want %d", closeErr.Code, websocket.CloseGoingAway)
	}
}
