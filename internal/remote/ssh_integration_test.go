package remote

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"net"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shibingli/ydx/json"
	"github.com/shibingli/ydx/router"
	"github.com/shibingli/ydx/websocket"
	"golang.org/x/crypto/ssh"

	"github.com/shibingli/go-port-forward/internal/models"
)

// testSSHServer is an in-process SSH server used to exercise the terminal bridge.
// testSSHServer 是用于验证终端桥接的进程内 SSH 服务器。
type testSSHServer struct {
	// address is the listener host. | address 是监听主机。
	address string
	// port is the listener port. | port 是监听端口。
	port int
	// ptySizes receives the pty-req dimensions. | ptySizes 接收 pty-req 尺寸。
	ptySizes chan [2]int
	// resizes receives window-change dimensions. | resizes 接收 window-change 尺寸。
	resizes chan [2]int
}

// startTestSSHServer starts an unauthenticated SSH server with a generated host key.
// startTestSSHServer 启动使用生成主机密钥、无需认证的 SSH 服务器。
func startTestSSHServer(t *testing.T) *testSSHServer {
	t.Helper()
	_, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("ed25519.GenerateKey: %v", err)
	}
	signer, err := ssh.NewSignerFromKey(privateKey)
	if err != nil {
		t.Fatalf("ssh.NewSignerFromKey: %v", err)
	}
	serverConfig := &ssh.ServerConfig{NoClientAuth: true}
	serverConfig.AddHostKey(signer)

	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}
	host, portText, err := net.SplitHostPort(listener.Addr().String())
	if err != nil {
		_ = listener.Close()
		t.Fatalf("SplitHostPort: %v", err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		_ = listener.Close()
		t.Fatalf("Atoi(%q): %v", portText, err)
	}
	server := &testSSHServer{
		address:  host,
		port:     port,
		ptySizes: make(chan [2]int, 4),
		resizes:  make(chan [2]int, 4),
	}
	acceptDone := make(chan struct{})
	go func() {
		defer close(acceptDone)
		for {
			conn, acceptErr := listener.Accept()
			if acceptErr != nil {
				return
			}
			go serveTestSSHConn(conn, serverConfig, server)
		}
	}()
	t.Cleanup(func() {
		_ = listener.Close()
		select {
		case <-acceptDone:
		case <-time.After(5 * time.Second):
			t.Error("SSH accept loop did not stop | SSH 接收循环未停止")
		}
	})
	return server
}

// serveTestSSHConn handles one SSH transport and its session channels.
// serveTestSSHConn 处理一条 SSH 传输及其会话通道。
func serveTestSSHConn(conn net.Conn, serverConfig *ssh.ServerConfig, server *testSSHServer) {
	defer func() { _ = conn.Close() }()
	_, channels, requests, err := ssh.NewServerConn(conn, serverConfig)
	if err != nil {
		return
	}
	go ssh.DiscardRequests(requests)
	for newChannel := range channels {
		if newChannel.ChannelType() != "session" {
			_ = newChannel.Reject(ssh.UnknownChannelType, "only session is supported | 仅支持 session")
			continue
		}
		channel, channelRequests, err := newChannel.Accept()
		if err != nil {
			continue
		}
		go serveTestSSHSession(channel, channelRequests, server)
	}
}

// serveTestSSHSession answers pty/shell requests, greets the client, and echoes input.
// serveTestSSHSession 响应 pty/shell 请求，向客户端问候并回显输入。
func serveTestSSHSession(channel ssh.Channel, requests <-chan *ssh.Request, server *testSSHServer) {
	defer func() { _ = channel.Close() }()
	shellReady := make(chan struct{})
	go func() {
		for request := range requests {
			switch request.Type {
			case "pty-req":
				var payload struct {
					Term     string
					Columns  uint32
					Rows     uint32
					Width    uint32
					Height   uint32
					Modelist string
				}
				_ = ssh.Unmarshal(request.Payload, &payload)
				select {
				case server.ptySizes <- [2]int{int(payload.Columns), int(payload.Rows)}:
				default:
				}
				_ = request.Reply(true, nil)
			case "window-change":
				var payload struct {
					Columns uint32
					Rows    uint32
					Width   uint32
					Height  uint32
				}
				_ = ssh.Unmarshal(request.Payload, &payload)
				select {
				case server.resizes <- [2]int{int(payload.Columns), int(payload.Rows)}:
				default:
				}
				_ = request.Reply(true, nil)
			case "shell":
				_ = request.Reply(true, nil)
				select {
				case <-shellReady:
				default:
					close(shellReady)
				}
			case "env":
				_ = request.Reply(true, nil)
			default:
				_ = request.Reply(false, nil)
			}
		}
	}()
	<-shellReady
	_, _ = channel.Write([]byte("hello\r\n"))
	buffer := make([]byte, 4096)
	for {
		n, readErr := channel.Read(buffer)
		if n > 0 {
			if bytes.Contains(buffer[:n], []byte("exit")) {
				_, _ = channel.SendRequest("exit-status", false, ssh.Marshal(struct{ Status uint32 }{0}))
				return
			}
			_, _ = channel.Write(buffer[:n])
		}
		if readErr != nil {
			return
		}
	}
}

// handlerRouter builds a minimal router.Ctx for a handler under test.
// handlerRouter 为被测处理器构建最小 router.Ctx。
func handlerRouter(w http.ResponseWriter, r *http.Request, hostID string) *router.Ctx {
	ctx := &router.Ctx{Writer: w, Request: r, Params: &router.Params{}}
	ctx.Params.Append("id", hostID)
	return ctx
}

// testWebSocketURL converts an httptest base URL to a ws URL.
// testWebSocketURL 把 httptest 基础 URL 转换为 ws URL。
func testWebSocketURL(server *httptest.Server, hostID, query string) string {
	url := "ws" + strings.TrimPrefix(server.URL, "http") + "/hosts/" + hostID
	if query != "" {
		url += "?" + query
	}
	return url
}

// TestHandleSSHWebSocketProtocol exercises the full terminal message protocol.
// TestHandleSSHWebSocketProtocol 验证完整终端消息协议。
func TestHandleSSHWebSocketProtocol(t *testing.T) {
	cfg := testConfig()
	service, _ := newTestServiceWithConfig(t, cfg)
	sshServer := startTestSSHServer(t)
	host := mustCreateHost(t, service, &models.CreateHostRequest{
		Name:     "integration-ssh",
		Address:  sshServer.address,
		Port:     sshServer.port,
		Protocol: models.HostProtocolSSH,
		Username: "tester",
	})

	httpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		service.HandleSSH(handlerRouter(w, r, host.ID))
	}))
	defer httpServer.Close()

	conn, err := websocket.Dial(context.Background(), testWebSocketURL(httpServer, host.ID, "cols=80&rows=24"), websocket.DialOptions{
		HandshakeTimeout: 5 * time.Second,
		MaxMessageSize:   1 << 20,
	})
	if err != nil {
		t.Fatalf("websocket.Dial: %v", err)
	}
	defer func() { _ = conn.Close(websocket.CloseNormalClosure, "test done | 测试结束") }()

	select {
	case size := <-sshServer.ptySizes:
		if size != [2]int{80, 24} {
			t.Fatalf("pty size = %v, want [80 24]", size)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("pty-req was not received | 未收到 pty-req")
	}

	var (
		readySeen bool
		helloSeen bool
		output    bytes.Buffer
	)
	deadline := time.Now().Add(10 * time.Second)
	for !readySeen || !helloSeen {
		_ = conn.SetReadDeadline(deadline)
		opcode, data, readErr := conn.ReadMessage()
		if readErr != nil {
			t.Fatalf("ReadMessage before ready: %v", readErr)
		}
		if opcode == websocket.TextMessage {
			var ready readyMessage
			if err := json.Unmarshal(data, &ready); err == nil && ready.Type == wsTypeReady {
				readySeen = true
				if ready.Protocol != "ssh" {
					t.Fatalf("ready protocol = %q, want ssh", ready.Protocol)
				}
			}
		} else if opcode == websocket.BinaryMessage {
			output.Write(data)
			if bytes.Contains(output.Bytes(), []byte("hello")) {
				helloSeen = true
			}
		}
	}

	if err := conn.WriteMessage(websocket.TextMessage, []byte(`{"type":"resize","cols":100,"rows":30}`)); err != nil {
		t.Fatalf("write resize: %v", err)
	}
	select {
	case size := <-sshServer.resizes:
		if size != [2]int{100, 30} {
			t.Fatalf("resize = %v, want [100 30]", size)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("window-change was not received | 未收到 window-change")
	}

	if err := conn.WriteMessage(websocket.BinaryMessage, []byte("ping\r\n")); err != nil {
		t.Fatalf("write input: %v", err)
	}
	for !bytes.Contains(output.Bytes(), []byte("ping")) {
		_ = conn.SetReadDeadline(deadline)
		opcode, data, readErr := conn.ReadMessage()
		if readErr != nil {
			t.Fatalf("ReadMessage before echo: %v", readErr)
		}
		if opcode == websocket.BinaryMessage {
			output.Write(data)
		}
	}

	if err := conn.WriteMessage(websocket.BinaryMessage, []byte("exit\r\n")); err != nil {
		t.Fatalf("write exit: %v", err)
	}
	exitSeen := false
	for !exitSeen {
		_ = conn.SetReadDeadline(deadline)
		opcode, data, readErr := conn.ReadMessage()
		if readErr != nil {
			t.Fatalf("ReadMessage before exit: %v", readErr)
		}
		if opcode != websocket.TextMessage {
			continue
		}
		var exit exitMessage
		if err := json.Unmarshal(data, &exit); err != nil {
			continue
		}
		if exit.Type == wsTypeExit {
			exitSeen = true
			if exit.Code != 0 {
				t.Fatalf("exit code = %d, want 0", exit.Code)
			}
		}
	}

	persisted, err := service.GetHost(context.Background(), host.ID)
	if err != nil {
		t.Fatalf("GetHost after session: %v", err)
	}
	if persisted.Fingerprint == "" {
		t.Fatal("TOFU fingerprint was not persisted | TOFU 指纹未持久化")
	}
	if !strings.HasPrefix(persisted.Fingerprint, "SHA256:") {
		t.Fatalf("persisted fingerprint = %q, want SHA256 prefix", persisted.Fingerprint)
	}
	if persisted.LastConnectedAt.IsZero() {
		t.Fatal("LastConnectedAt was not persisted | LastConnectedAt 未持久化")
	}
	waitForNoActiveSessions(t, service)
}

// TestHandleSSHRejectsFingerprintMismatch verifies TOFU mismatch fails closed over the wire.
// TestHandleSSHRejectsFingerprintMismatch 验证 TOFU 不匹配在链路上失败关闭。
func TestHandleSSHRejectsFingerprintMismatch(t *testing.T) {
	service, _ := newTestService(t)
	sshServer := startTestSSHServer(t)
	host := mustCreateHost(t, service, &models.CreateHostRequest{
		Name:     "tofu-mismatch",
		Address:  sshServer.address,
		Port:     sshServer.port,
		Protocol: models.HostProtocolSSH,
		Username: "tester",
	})
	loaded, err := service.GetHost(context.Background(), host.ID)
	if err != nil {
		t.Fatalf("GetHost: %v", err)
	}
	loaded.Fingerprint = "SHA256:deliberately-wrong-fingerprint"
	if err := service.store.SaveHost(context.Background(), loaded); err != nil {
		t.Fatalf("SaveHost: %v", err)
	}

	httpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		service.HandleSSH(handlerRouter(w, r, host.ID))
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

	_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	seenHostKeyError := false
	for !seenHostKeyError {
		opcode, data, readErr := conn.ReadMessage()
		if readErr != nil {
			t.Fatalf("ReadMessage before host key error: %v", readErr)
		}
		if opcode != websocket.TextMessage {
			continue
		}
		var message errorMessage
		if err := json.Unmarshal(data, &message); err != nil {
			continue
		}
		if message.Type == wsTypeError {
			seenHostKeyError = true
			if message.Code != wsCodeHostKey {
				t.Fatalf("error code = %q, want %q", message.Code, wsCodeHostKey)
			}
		}
	}

	persisted, err := service.GetHost(context.Background(), host.ID)
	if err != nil {
		t.Fatalf("GetHost after mismatch: %v", err)
	}
	if persisted.Fingerprint != loaded.Fingerprint {
		t.Fatalf("pinned fingerprint changed on mismatch: %q", persisted.Fingerprint)
	}
	waitForNoActiveSessions(t, service)
}

// TestHandleSSHRejectsOversizedMessage verifies the configured message size cap.
// TestHandleSSHRejectsOversizedMessage 验证配置的消息大小上限。
func TestHandleSSHRejectsOversizedMessage(t *testing.T) {
	cfg := testConfig()
	cfg.MaxMessageBytes = 2048
	service, _ := newTestServiceWithConfig(t, cfg)
	sshServer := startTestSSHServer(t)
	host := mustCreateHost(t, service, &models.CreateHostRequest{
		Name:     "size-cap",
		Address:  sshServer.address,
		Port:     sshServer.port,
		Protocol: models.HostProtocolSSH,
		Username: "tester",
	})
	httpServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		service.HandleSSH(handlerRouter(w, r, host.ID))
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

	_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	for {
		opcode, data, readErr := conn.ReadMessage()
		if readErr != nil {
			t.Fatalf("ReadMessage before ready: %v", readErr)
		}
		if opcode == websocket.TextMessage {
			var ready readyMessage
			if err := json.Unmarshal(data, &ready); err == nil && ready.Type == wsTypeReady {
				break
			}
		}
	}
	if err := conn.WriteMessage(websocket.BinaryMessage, bytes.Repeat([]byte{'x'}, 4096)); err != nil {
		t.Fatalf("write oversized message: %v", err)
	}
	_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	for {
		_, _, readErr := conn.ReadMessage()
		if readErr != nil {
			break
		}
	}
	waitForNoActiveSessions(t, service)
}
