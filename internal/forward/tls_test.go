package forward

import (
	"crypto/tls"
	"errors"
	"io"
	"net/http"
	"testing"
	"time"

	"github.com/shibingli/go-port-forward/internal/models"
)

// TestGenerateSelfSigned verifies the fallback certificate contents.
// TestGenerateSelfSigned 校验回退证书内容。
func TestGenerateSelfSigned(t *testing.T) {
	certPEM, keyPEM, certificate := generateCertificatePEM(t, "localhost", "example.test")
	leaf := certificateLeaf(t, certificate)
	if time.Now().After(leaf.NotAfter) {
		t.Fatalf("fallback certificate expired at %s", leaf.NotAfter)
	}
	if leaf.NotAfter.Before(time.Now().Add(20 * 24 * time.Hour)) {
		t.Fatalf("fallback certificate NotAfter = %s, want at least 20 days", leaf.NotAfter)
	}
	dnsNames := make(map[string]bool, len(leaf.DNSNames))
	for _, name := range leaf.DNSNames {
		dnsNames[name] = true
	}
	for _, want := range []string{"localhost", "example.test"} {
		if !dnsNames[want] {
			t.Fatalf("fallback certificate DNSNames = %v, want %q", leaf.DNSNames, want)
		}
	}
	if _, err := tls.X509KeyPair([]byte(certPEM), []byte(keyPEM)); err != nil {
		t.Fatalf("tls.X509KeyPair() unexpected error: %v", err)
	}

	withoutDomains, err := generateSelfSigned(nil)
	if err != nil {
		t.Fatalf("generateSelfSigned(nil) unexpected error: %v", err)
	}
	defaultLeaf := certificateLeaf(t, withoutDomains)
	if len(defaultLeaf.DNSNames) != 1 || defaultLeaf.DNSNames[0] != "localhost" {
		t.Fatalf("default fallback DNSNames = %v, want [localhost]", defaultLeaf.DNSNames)
	}
}

// TestCertificateManagerStateTransitions verifies static, temporary, and fallback sources.
// TestCertificateManagerStateTransitions 校验静态、临时与回退证书来源。
func TestCertificateManagerStateTransitions(t *testing.T) {
	staticPEM, staticKeyPEM, staticCertificate := generateCertificatePEM(t, "static.local")
	certPath, keyPath := writeCertificateFiles(t, staticPEM, staticKeyPEM)
	rule := &models.ForwardRule{
		ID:          models.NewID(),
		TLSCertFile: certPath,
		TLSKeyFile:  keyPath,
		ACMEEnabled: false,
	}
	manager, err := newCertificateManager(rule, t.TempDir(), "", nil)
	if err != nil {
		t.Fatalf("newCertificateManager() unexpected error: %v", err)
	}

	state, expires := manager.State()
	if state != TLSSourceStatic {
		t.Fatalf("initial TLS state = %q, want %q", state, TLSSourceStatic)
	}
	if want := certificateLeaf(t, staticCertificate).NotAfter; expires.Unix() != want.Unix() {
		t.Fatalf("initial TLS expiry = %s, want %s", expires, want)
	}

	tlsConfig := manager.TLSConfig()
	if tlsConfig.MinVersion < tls.VersionTLS12 {
		t.Fatalf("TLSConfig().MinVersion = %d, want >= TLS 1.2", tlsConfig.MinVersion)
	}
	served, err := tlsConfig.GetCertificate(&tls.ClientHelloInfo{ServerName: "static.local"})
	if err != nil {
		t.Fatalf("GetCertificate(static) unexpected error: %v", err)
	}
	if got, want := certificateLeaf(t, served).SerialNumber, certificateLeaf(t, staticCertificate).SerialNumber; got.Cmp(want) != 0 {
		t.Fatalf("served static serial = %s, want %s", got, want)
	}

	temporaryPEM, temporaryKeyPEM, temporaryCertificate := generateCertificatePEM(t, "temporary.local")
	if err := manager.ReplaceTemporary(temporaryPEM, temporaryKeyPEM); err != nil {
		t.Fatalf("ReplaceTemporary() unexpected error: %v", err)
	}
	state, expires = manager.State()
	if state != TLSSourceTemporary {
		t.Fatalf("TLS state after ReplaceTemporary = %q, want %q", state, TLSSourceTemporary)
	}
	if want := certificateLeaf(t, temporaryCertificate).NotAfter; expires.Unix() != want.Unix() {
		t.Fatalf("temporary TLS expiry = %s, want %s", expires, want)
	}
	served, err = manager.GetCertificate(&tls.ClientHelloInfo{ServerName: "temporary.local"})
	if err != nil {
		t.Fatalf("GetCertificate(temporary) unexpected error: %v", err)
	}
	if got, want := certificateLeaf(t, served).SerialNumber, certificateLeaf(t, temporaryCertificate).SerialNumber; got.Cmp(want) != 0 {
		t.Fatalf("served temporary serial = %s, want %s", got, want)
	}

	manager.ClearTemporary()
	state, _ = manager.State()
	if state != TLSSourceStatic {
		t.Fatalf("TLS state after ClearTemporary = %q, want %q", state, TLSSourceStatic)
	}
	served, err = manager.GetCertificate(&tls.ClientHelloInfo{ServerName: "static.local"})
	if err != nil {
		t.Fatalf("GetCertificate(after clear) unexpected error: %v", err)
	}
	if got, want := certificateLeaf(t, served).SerialNumber, certificateLeaf(t, staticCertificate).SerialNumber; got.Cmp(want) != 0 {
		t.Fatalf("served static serial after clear = %s, want %s", got, want)
	}

	if err := manager.ReplaceTemporary("not a certificate", "not a key"); !errors.Is(err, ErrCertificate) {
		t.Fatalf("ReplaceTemporary(invalid) error = %v, want ErrCertificate", err)
	}

	if _, err := newCertificateManager(&models.ForwardRule{}, t.TempDir(), "", nil); !errors.Is(err, ErrCertificate) {
		t.Fatalf("newCertificateManager(no certificate) error = %v, want ErrCertificate", err)
	}

	acmeRule := &models.ForwardRule{
		ID:               models.NewID(),
		ACMEEnabled:      true,
		ACMEDomains:      []string{"localhost"},
		ACMECertCacheDir: t.TempDir(),
		ACMEDirectory:    "http://127.0.0.1:1/directory",
	}
	acmeManager, err := newCertificateManager(acmeRule, t.TempDir(), "", nil)
	if err != nil {
		t.Fatalf("newCertificateManager(ACME) unexpected error: %v", err)
	}
	state, _ = acmeManager.State()
	if state != TLSSourceSelfSigned {
		t.Fatalf("ACME-only initial TLS state = %q, want %q", state, TLSSourceSelfSigned)
	}
}

// TestHTTPSForwarderCertificateReplacement verifies live TLS state and served certificate swaps.
// TestHTTPSForwarderCertificateReplacement 校验实时 TLS 状态与服务证书切换。
func TestHTTPSForwarderCertificateReplacement(t *testing.T) {
	upstream, upstreamHost, upstreamPort := startHTTPUpstream(t, "tls-ok")
	staticPEM, staticKeyPEM, staticCertificate := generateCertificatePEM(t, "localhost")
	certPath, keyPath := writeCertificateFiles(t, staticPEM, staticKeyPEM)

	manager := newTestManager(t, testForwardConfig(t), nil)
	listenPort := freeTCPPort(t)
	rule := addTestRule(t, manager, &models.CreateRuleRequest{
		Name:         "https-static",
		ListenAddr:   "127.0.0.1",
		ListenPort:   listenPort,
		Protocol:     models.ProtocolHTTPS,
		TargetAddr:   upstreamHost,
		TargetPort:   upstreamPort,
		TargetScheme: string(models.ProtocolHTTP),
		TLSCertFile:  certPath,
		TLSKeyFile:   keyPath,
	})
	if rule.Status != models.StatusActive {
		t.Fatalf("HTTPS rule status = %q, want active (error: %s)", rule.Status, rule.ErrorMsg)
	}
	if rule.TLSState != TLSSourceStatic {
		t.Fatalf("initial TLSState = %q, want %q", rule.TLSState, TLSSourceStatic)
	}

	client := newHTTPSClient("localhost")
	listenURL := "https://" + forwarderPort("127.0.0.1", listenPort) + "/secure"
	assertServedSerial(t, client, listenURL, certificateLeaf(t, staticCertificate).SerialNumber.String())

	temporaryPEM, temporaryKeyPEM, temporaryCertificate := generateCertificatePEM(t, "localhost")
	replaced, err := manager.ReplaceCertificate(t.Context(), rule.ID, temporaryPEM, temporaryKeyPEM)
	if err != nil {
		t.Fatalf("ReplaceCertificate() unexpected error: %v", err)
	}
	if replaced.TLSState != TLSSourceTemporary {
		t.Fatalf("TLSState after ReplaceCertificate = %q, want %q", replaced.TLSState, TLSSourceTemporary)
	}
	if replaced.TLSExpiresAt.Unix() != certificateLeaf(t, temporaryCertificate).NotAfter.Unix() {
		t.Fatalf("TLSExpiresAt = %s, want %s", replaced.TLSExpiresAt, certificateLeaf(t, temporaryCertificate).NotAfter)
	}
	assertServedSerial(t, client, listenURL, certificateLeaf(t, temporaryCertificate).SerialNumber.String())

	cleared, err := manager.ClearCertificate(t.Context(), rule.ID)
	if err != nil {
		t.Fatalf("ClearCertificate() unexpected error: %v", err)
	}
	if cleared.TLSState != TLSSourceStatic {
		t.Fatalf("TLSState after ClearCertificate = %q, want %q", cleared.TLSState, TLSSourceStatic)
	}
	assertServedSerial(t, client, listenURL, certificateLeaf(t, staticCertificate).SerialNumber.String())

	if upstream.count() != 3 {
		t.Fatalf("upstream request count = %d, want 3", upstream.count())
	}
}

// TestHTTPSACMEUnreachableDirectoryUsesSelfSignedFallback verifies offline ACME fallback.
// TestHTTPSACMEUnreachableDirectoryUsesSelfSignedFallback 校验离线 ACME 自签名回退。
func TestHTTPSACMEUnreachableDirectoryUsesSelfSignedFallback(t *testing.T) {
	upstream, upstreamHost, upstreamPort := startHTTPUpstream(t, "acme-fallback")
	manager := newTestManager(t, testForwardConfig(t), nil)
	listenPort := freeTCPPort(t)
	rule := addTestRule(t, manager, &models.CreateRuleRequest{
		Name:             "https-acme-fallback",
		ListenAddr:       "127.0.0.1",
		ListenPort:       listenPort,
		Protocol:         models.ProtocolHTTPS,
		TargetAddr:       upstreamHost,
		TargetPort:       upstreamPort,
		TargetScheme:     string(models.ProtocolHTTP),
		ACMEEnabled:      true,
		ACMEDomains:      []string{"localhost"},
		ACMEDirectory:    "http://127.0.0.1:1/directory",
		ACMECertCacheDir: t.TempDir(),
	})
	if rule.Status != models.StatusActive {
		t.Fatalf("HTTPS ACME rule status = %q, want active (error: %s)", rule.Status, rule.ErrorMsg)
	}

	client := newHTTPSClient("localhost")
	response, err := client.Get("https://" + forwarderPort("127.0.0.1", listenPort) + "/fallback")
	if err != nil {
		t.Fatalf("HTTPS request through ACME fallback unexpected error: %v", err)
	}
	body, readErr := io.ReadAll(response.Body)
	_ = response.Body.Close()
	if readErr != nil {
		t.Fatalf("read fallback response unexpected error: %v", readErr)
	}
	if response.StatusCode != http.StatusOK {
		t.Fatalf("fallback response status = %d, want 200 (body %q)", response.StatusCode, body)
	}
	if response.TLS == nil || len(response.TLS.PeerCertificates) == 0 {
		t.Fatal("fallback TLS peer certificate is missing")
	}
	peer := response.TLS.PeerCertificates[0]
	foundLocalhost := false
	for _, name := range peer.DNSNames {
		if name == "localhost" {
			foundLocalhost = true
			break
		}
	}
	if !foundLocalhost {
		t.Fatalf("fallback certificate DNSNames = %v, want localhost", peer.DNSNames)
	}
	if upstream.count() != 1 {
		t.Fatalf("upstream request count = %d, want 1", upstream.count())
	}

	snapshot := mustGetRule(t, manager, rule.ID)
	if snapshot.TLSState != TLSSourceSelfSigned {
		t.Fatalf("TLSState after fallback handshake = %q, want %q", snapshot.TLSState, TLSSourceSelfSigned)
	}
}

// newHTTPSClient returns a TLS client that accepts the test certificate chain.
// newHTTPSClient 返回接受测试证书链的 TLS 客户端。
func newHTTPSClient(serverName string) *http.Client {
	return &http.Client{
		Timeout: 10 * time.Second,
		Transport: &http.Transport{
			DisableKeepAlives: true,
			TLSClientConfig: &tls.Config{
				// Test-only verification bypass: certificates are generated locally.
				// 仅测试用途的校验绕过：证书在本地生成。
				InsecureSkipVerify: true,
				ServerName:         serverName,
			},
		},
	}
}

// assertServedSerial fetches url and verifies the served peer certificate serial.
// assertServedSerial 请求 url 并校验服务端证书序列号。
func assertServedSerial(t *testing.T, client *http.Client, url, wantSerial string) {
	t.Helper()
	response, err := client.Get(url)
	if err != nil {
		t.Fatalf("HTTPS request unexpected error: %v", err)
	}
	_, _ = io.Copy(io.Discard, response.Body)
	_ = response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("HTTPS response status = %d, want 200", response.StatusCode)
	}
	if response.TLS == nil || len(response.TLS.PeerCertificates) == 0 {
		t.Fatal("TLS peer certificate is missing")
	}
	if got := response.TLS.PeerCertificates[0].SerialNumber.String(); got != wantSerial {
		t.Fatalf("served certificate serial = %s, want %s", got, wantSerial)
	}
}
