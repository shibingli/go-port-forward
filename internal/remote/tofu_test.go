package remote

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"testing"

	"golang.org/x/crypto/ssh"

	"github.com/shibingli/go-port-forward/internal/models"
)

// testPublicKey generates a fresh Ed25519 SSH public key.
// testPublicKey 生成新的 Ed25519 SSH 公钥。
func testPublicKey(t *testing.T) ssh.PublicKey {
	t.Helper()
	publicKey, _, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("ed25519.GenerateKey: %v", err)
	}
	key, err := ssh.NewPublicKey(publicKey)
	if err != nil {
		t.Fatalf("ssh.NewPublicKey: %v", err)
	}
	return key
}

// testPrivateKeyPEM generates an OpenSSH private key, optionally passphrase-protected.
// testPrivateKeyPEM 生成 OpenSSH 私钥，可选口令保护。
func testPrivateKeyPEM(t *testing.T, passphrase string) []byte {
	t.Helper()
	_, privateKey, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("ed25519.GenerateKey: %v", err)
	}
	var block *pem.Block
	if passphrase == "" {
		block, err = ssh.MarshalPrivateKey(privateKey, "remote-test")
	} else {
		block, err = ssh.MarshalPrivateKeyWithPassphrase(privateKey, "remote-test", []byte(passphrase))
	}
	if err != nil {
		t.Fatalf("marshal private key: %v", err)
	}
	return pem.EncodeToMemory(block)
}

// TestVerifyHostKeyTOFU verifies pinning, matching, and mismatch rejection.
// TestVerifyHostKeyTOFU 验证固定、匹配与不匹配拒绝。
func TestVerifyHostKeyTOFU(t *testing.T) {
	service, _ := newTestService(t)
	ctx := context.Background()
	host := mustCreateHost(t, service, &models.CreateHostRequest{
		Name:     "tofu",
		Address:  "10.9.9.1",
		Protocol: models.HostProtocolSSH,
		Username: "guest",
	})
	first := testPublicKey(t)
	if err := service.verifyHostKey(ctx, host, first); err != nil {
		t.Fatalf("first verifyHostKey: %v", err)
	}
	want := ssh.FingerprintSHA256(first)
	if host.Fingerprint != want {
		t.Fatalf("pinned fingerprint = %q, want %q", host.Fingerprint, want)
	}
	stored, err := service.GetHost(ctx, host.ID)
	if err != nil {
		t.Fatalf("GetHost: %v", err)
	}
	if stored.Fingerprint != want {
		t.Fatalf("persisted fingerprint = %q, want %q", stored.Fingerprint, want)
	}
	if err := service.verifyHostKey(ctx, stored, first); err != nil {
		t.Fatalf("matching verifyHostKey: %v", err)
	}
	if err := service.verifyHostKey(ctx, stored, testPublicKey(t)); !errors.Is(err, ErrHostKeyMismatch) {
		t.Fatalf("mismatched verifyHostKey error = %v, want ErrHostKeyMismatch", err)
	}
	unchanged, err := service.GetHost(ctx, host.ID)
	if err != nil {
		t.Fatalf("GetHost after mismatch: %v", err)
	}
	if unchanged.Fingerprint != want {
		t.Fatal("mismatch changed the pinned fingerprint | 不匹配改写了已固定指纹")
	}
	if err := service.verifyHostKey(ctx, &models.Host{ID: models.NewID()}, nil); !errors.Is(err, ErrHostKeyMissing) {
		t.Fatalf("nil key error = %v, want ErrHostKeyMissing", err)
	}
	if err := service.verifyHostKey(ctx, nil, first); !errors.Is(err, ErrSSH) {
		t.Fatalf("nil host error = %v, want ErrSSH", err)
	}
}

// TestSSHAuthMethods verifies none, password, and key authentication building.
// TestSSHAuthMethods 验证 none、密码与密钥认证构建。
func TestSSHAuthMethods(t *testing.T) {
	service, _ := newTestService(t)

	noneHost := mustCreateHost(t, service, &models.CreateHostRequest{
		Name:     "none",
		Address:  "10.6.6.1",
		Protocol: models.HostProtocolSSH,
		Username: "guest",
	})
	methods, err := service.sshAuthMethods(noneHost)
	if err != nil {
		t.Fatalf("sshAuthMethods(none): %v", err)
	}
	if len(methods) != 0 {
		t.Fatalf("none auth methods = %d, want 0", len(methods))
	}

	passwordHost := mustCreateHost(t, service, &models.CreateHostRequest{
		Name:     "password",
		Address:  "10.6.6.2",
		Protocol: models.HostProtocolSSH,
		Username: "root",
		Password: "pw",
	})
	methods, err = service.sshAuthMethods(passwordHost)
	if err != nil {
		t.Fatalf("sshAuthMethods(password): %v", err)
	}
	if len(methods) != 1 {
		t.Fatalf("password auth methods = %d, want 1", len(methods))
	}

	passphrase := "test-passphrase"
	keyHost := mustCreateHost(t, service, &models.CreateHostRequest{
		Name:       "key",
		Address:    "10.6.6.3",
		Protocol:   models.HostProtocolSSH,
		Username:   "root",
		AuthType:   models.HostAuthKey,
		PrivateKey: string(testPrivateKeyPEM(t, passphrase)),
		Passphrase: passphrase,
	})
	methods, err = service.sshAuthMethods(keyHost)
	if err != nil {
		t.Fatalf("sshAuthMethods(key+passphrase): %v", err)
	}
	if len(methods) != 1 {
		t.Fatalf("key auth methods = %d, want 1", len(methods))
	}

	plainKeyHost := mustCreateHost(t, service, &models.CreateHostRequest{
		Name:       "plain-key",
		Address:    "10.6.6.4",
		Protocol:   models.HostProtocolSSH,
		Username:   "root",
		AuthType:   models.HostAuthKey,
		PrivateKey: string(testPrivateKeyPEM(t, "")),
	})
	if _, err := service.sshAuthMethods(plainKeyHost); err != nil {
		t.Fatalf("sshAuthMethods(plain key): %v", err)
	}

	badKeyHost := mustCreateHost(t, service, &models.CreateHostRequest{
		Name:       "bad-key",
		Address:    "10.6.6.5",
		Protocol:   models.HostProtocolSSH,
		Username:   "root",
		AuthType:   models.HostAuthKey,
		PrivateKey: string(testPrivateKeyPEM(t, "right")),
		Passphrase: "wrong",
	})
	if _, err := service.sshAuthMethods(badKeyHost); !errors.Is(err, ErrCredentials) {
		t.Fatalf("sshAuthMethods(bad passphrase) error = %v, want ErrCredentials", err)
	}
}

// TestSSHAuthMethodsRejectsMissingCredentials verifies empty credential handling.
// TestSSHAuthMethodsRejectsMissingCredentials 验证空凭证处理。
func TestSSHAuthMethodsRejectsMissingCredentials(t *testing.T) {
	service, _ := newTestService(t)
	host := mustCreateHost(t, service, &models.CreateHostRequest{
		Name:     "no-auth",
		Address:  "10.6.7.1",
		Protocol: models.HostProtocolVNC,
		Username: "viewer",
	})
	host.AuthType = models.HostAuthPassword
	if _, err := service.sshAuthMethods(host); !errors.Is(err, ErrCredentials) {
		t.Fatalf("missing password error = %v, want ErrCredentials", err)
	}
	host.AuthType = models.HostAuthKey
	if _, err := service.sshAuthMethods(host); !errors.Is(err, ErrCredentials) {
		t.Fatalf("missing key error = %v, want ErrCredentials", err)
	}
	host.AuthType = models.HostAuthType("unknown")
	if _, err := service.sshAuthMethods(host); !errors.Is(err, ErrCredentials) {
		t.Fatalf("unknown auth error = %v, want ErrCredentials", err)
	}
}
