package forward

import (
	"context"
	"crypto/ecdsa"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/shibingli/go-port-forward/internal/access"
	"github.com/shibingli/go-port-forward/internal/config"
	"github.com/shibingli/go-port-forward/internal/models"
	"github.com/shibingli/go-port-forward/internal/storage"
)

// testForwardConfig returns an offline-friendly forwarding policy for tests.
// testForwardConfig 返回适合离线测试的转发策略。
func testForwardConfig(t *testing.T) config.ForwardConfig {
	t.Helper()
	return config.ForwardConfig{
		BufferSize:            4096,
		DialTimeoutSeconds:    2,
		DialRetries:           1,
		TCPIdleTimeoutSeconds: 0,
		UDPTimeoutSeconds:     30,
		MaxConnsPerRule:       32,
		MaxUDPSessionsPerRule: 32,
		UDPWorkers:            2,
		UDPQueue:              64,
		HTTPTimeoutSeconds:    5,
		HTTPMaxBodyBytes:      1 << 20,
		HTTPFlushIntervalMS:   10,
		BaseDir:               t.TempDir(),
	}
}

// newTestManager opens a temporary store and builds a manager cleaned up by the test.
// newTestManager 打开临时存储并构建由测试清理的管理器。
func newTestManager(t *testing.T, cfg config.ForwardConfig, controller *access.Controller) *Manager {
	t.Helper()
	store, err := storage.Open(filepath.Join(t.TempDir(), "forward-test.db"), nil)
	if err != nil {
		t.Fatalf("storage.Open() unexpected error: %v", err)
	}
	manager, err := NewManager(context.Background(), store, cfg, controller, nil)
	if err != nil {
		_ = store.Close()
		t.Fatalf("NewManager() unexpected error: %v", err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if shutdownErr := manager.Shutdown(ctx); shutdownErr != nil {
			t.Errorf("Manager.Shutdown() unexpected error: %v", shutdownErr)
		}
		if closeErr := store.Close(); closeErr != nil {
			t.Errorf("store.Close() unexpected error: %v", closeErr)
		}
	})
	return manager
}

// newIPAccessController builds an enabled controller with one IP rule.
// newIPAccessController 构建带一条 IP 规则的启用控制器。
func newIPAccessController(t *testing.T, action models.AccessAction, ip string, defaultAction models.AccessAction) *access.Controller {
	t.Helper()
	controller, err := access.New(access.Options{
		Enabled:       true,
		DefaultAction: string(defaultAction),
	})
	if err != nil {
		t.Fatalf("access.New() unexpected error: %v", err)
	}
	rule := &models.AccessRule{
		ID:       "test-" + string(action),
		Name:     "test-" + string(action),
		Action:   action,
		Type:     models.AccessTypeIP,
		Value:    ip,
		Priority: models.DefaultAccessPriority,
		Enabled:  true,
	}
	if err := controller.Replace([]*models.AccessRule{rule}); err != nil {
		t.Fatalf("access.Controller.Replace() unexpected error: %v", err)
	}
	return controller
}

// addTestRule creates a rule through the manager and fails on error.
// addTestRule 通过管理器创建规则并在失败时终止测试。
func addTestRule(t *testing.T, manager *Manager, request *models.CreateRuleRequest) *models.ForwardRule {
	t.Helper()
	rule, err := manager.AddRule(context.Background(), request)
	if err != nil {
		t.Fatalf("Manager.AddRule(%+v) unexpected error: %v", request, err)
	}
	return rule
}

// mustGetRule fetches one rule and fails on error.
// mustGetRule 获取一条规则并在失败时终止测试。
func mustGetRule(t *testing.T, manager *Manager, id string) *models.ForwardRule {
	t.Helper()
	rule, err := manager.GetRule(context.Background(), id)
	if err != nil {
		t.Fatalf("Manager.GetRule(%q) unexpected error: %v", id, err)
	}
	return rule
}

// freeTCPPort reserves and releases a loopback TCP port for a rule.
// freeTCPPort 预留并释放一个回环 TCP 端口供规则使用。
func freeTCPPort(t *testing.T) int {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen(tcp) unexpected error: %v", err)
	}
	port := listener.Addr().(*net.TCPAddr).Port
	if closeErr := listener.Close(); closeErr != nil {
		t.Fatalf("listener.Close() unexpected error: %v", closeErr)
	}
	return port
}

// freeUDPPort reserves and releases a loopback UDP port for a rule.
// freeUDPPort 预留并释放一个回环 UDP 端口供规则使用。
func freeUDPPort(t *testing.T) int {
	t.Helper()
	conn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1")})
	if err != nil {
		t.Fatalf("net.ListenUDP() unexpected error: %v", err)
	}
	port := conn.LocalAddr().(*net.UDPAddr).Port
	if closeErr := conn.Close(); closeErr != nil {
		t.Fatalf("udp conn.Close() unexpected error: %v", closeErr)
	}
	return port
}

// startTCPEcho starts a loopback TCP echo server for the test duration.
// startTCPEcho 启动测试期内的回环 TCP 回显服务。
func startTCPEcho(t *testing.T) (string, int) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("net.Listen(tcp echo) unexpected error: %v", err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			conn, acceptErr := listener.Accept()
			if acceptErr != nil {
				return
			}
			go func(client net.Conn) {
				defer client.Close()
				_, _ = io.Copy(client, client)
			}(conn)
		}
	}()
	addr := listener.Addr().(*net.TCPAddr)
	return addr.IP.String(), addr.Port
}

// startUDPEcho starts a loopback UDP echo server for the test duration.
// startUDPEcho 启动测试期内的回环 UDP 回显服务。
func startUDPEcho(t *testing.T) (string, int) {
	t.Helper()
	conn, err := net.ListenUDP("udp", &net.UDPAddr{IP: net.ParseIP("127.0.0.1")})
	if err != nil {
		t.Fatalf("net.ListenUDP(echo) unexpected error: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	go func() {
		buffer := make([]byte, 65535)
		for {
			n, client, readErr := conn.ReadFromUDP(buffer)
			if readErr != nil {
				return
			}
			if _, writeErr := conn.WriteToUDP(buffer[:n], client); writeErr != nil {
				return
			}
		}
	}()
	addr := conn.LocalAddr().(*net.UDPAddr)
	return addr.IP.String(), addr.Port
}

// waitFor polls condition until it becomes true or the timeout expires.
// waitFor 轮询 condition，直到其为真或超时。
func waitFor(t *testing.T, timeout time.Duration, condition func() bool, description string) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if condition() {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", description)
}

// forwarderPort formats a loopback host and port for dialing.
// forwarderPort 格式化用于拨号的回环主机与端口。
func forwarderPort(host string, port int) string {
	return net.JoinHostPort(host, strconv.Itoa(port))
}

// generateCertificatePEM creates a self-signed certificate and its PEM encodings.
// generateCertificatePEM 创建自签名证书及其 PEM 编码。
func generateCertificatePEM(t *testing.T, domains ...string) (certPEM, keyPEM string, certificate *tls.Certificate) {
	t.Helper()
	generated, err := generateSelfSigned(domains)
	if err != nil {
		t.Fatalf("generateSelfSigned(%v) unexpected error: %v", domains, err)
	}
	key, ok := generated.PrivateKey.(*ecdsa.PrivateKey)
	if !ok {
		t.Fatalf("generated private key type = %T, want *ecdsa.PrivateKey", generated.PrivateKey)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatalf("x509.MarshalECPrivateKey() unexpected error: %v", err)
	}
	certPEM = string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: generated.Certificate[0]}))
	keyPEM = string(pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER}))
	return certPEM, keyPEM, generated
}

// writeCertificateFiles writes a PEM certificate and key to temporary files.
// writeCertificateFiles 把 PEM 证书与私钥写入临时文件。
func writeCertificateFiles(t *testing.T, certPEM, keyPEM string) (certPath, keyPath string) {
	t.Helper()
	dir := t.TempDir()
	certPath = filepath.Join(dir, "listener.crt")
	keyPath = filepath.Join(dir, "listener.key")
	if err := writeFile(certPath, certPEM); err != nil {
		t.Fatalf("write certificate file: %v", err)
	}
	if err := writeFile(keyPath, keyPEM); err != nil {
		t.Fatalf("write key file: %v", err)
	}
	return certPath, keyPath
}

// writeFile writes a UTF-8 text file with restrictive permissions.
// writeFile 以受限权限写入 UTF-8 文本文件。
func writeFile(path, content string) error {
	return os.WriteFile(path, []byte(content), 0o600)
}

// certificateLeaf parses the leaf certificate of a TLS certificate.
// certificateLeaf 解析 TLS 证书的叶证书。
func certificateLeaf(t *testing.T, certificate *tls.Certificate) *x509.Certificate {
	t.Helper()
	if certificate == nil || len(certificate.Certificate) == 0 {
		t.Fatal("certificate chain is empty")
	}
	leaf, err := x509.ParseCertificate(certificate.Certificate[0])
	if err != nil {
		t.Fatalf("x509.ParseCertificate() unexpected error: %v", err)
	}
	return leaf
}
