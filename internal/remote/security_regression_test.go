package remote

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/shibingli/go-port-forward/internal/models"
	"github.com/shibingli/go-port-forward/internal/storage"
)

// TestNewRejectsLostMasterKey verifies that a missing key file on a database
// with stored credentials fails closed instead of silently generating a new key.
// TestNewRejectsLostMasterKey 校验已有凭证时密钥文件丢失会失败关闭，而不是静默生成新密钥。
func TestNewRejectsLostMasterKey(t *testing.T) {
	dir := t.TempDir()
	store, err := storage.Open(filepath.Join(dir, "remote.db"), nil)
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	keyPath := filepath.Join(dir, "hosts.key")
	ctx := context.Background()
	service, err := New(ctx, store, testConfig(), keyPath, nil)
	if err != nil {
		t.Fatalf("remote.New: %v", err)
	}
	t.Cleanup(func() {
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = service.Shutdown(shutdownCtx)
	})
	if _, err := service.CreateHost(ctx, &models.CreateHostRequest{
		Name:     "ssh",
		Address:  "10.7.7.7",
		Protocol: models.HostProtocolSSH,
		Username: "root",
		Password: "secret",
	}); err != nil {
		t.Fatalf("CreateHost: %v", err)
	}

	if err := os.Remove(keyPath); err != nil {
		t.Fatalf("remove key: %v", err)
	}
	if _, err := New(ctx, store, testConfig(), keyPath, nil); !errors.Is(err, ErrKeyMismatch) {
		t.Fatalf("New() after key loss error = %v, want ErrKeyMismatch", err)
	}
}

// TestNonSSHHostsDoNotPersistSecrets verifies VNC/RDP credentials are discarded.
// TestNonSSHHostsDoNotPersistSecrets 校验 VNC/RDP 凭证不会被持久化。
func TestNonSSHHostsDoNotPersistSecrets(t *testing.T) {
	service, _ := newTestService(t)
	for _, protocol := range []models.HostProtocol{models.HostProtocolVNC, models.HostProtocolRDP} {
		host := mustCreateHost(t, service, &models.CreateHostRequest{
			Name:     string(protocol),
			Address:  "10.8.8.8",
			Protocol: protocol,
			Username: "operator",
			Password: "must-not-persist",
			Port:     5900,
		})
		if host.AuthType != models.HostAuthNone || host.PasswordEnc != "" || host.HasPassword {
			t.Fatalf("%s host persisted credentials: %+v", protocol, host)
		}
		if host.Username != "operator" {
			t.Fatalf("%s username = %q, want operator", protocol, host.Username)
		}
	}
}

// TestConnectionStateDoesNotRevertCredentialRotation verifies a post-handshake
// timestamp write preserves a concurrent password rotation.
// TestConnectionStateDoesNotRevertCredentialRotation 校验握手后的时间戳写入保留并发密码轮换。
func TestConnectionStateDoesNotRevertCredentialRotation(t *testing.T) {
	service, store := newTestService(t)
	ctx := context.Background()
	host := mustCreateHost(t, service, &models.CreateHostRequest{
		Name:     "rotate",
		Address:  "10.8.8.9",
		Protocol: models.HostProtocolSSH,
		Username: "root",
		Password: "old-password",
	})
	newPassword := "new-password"
	if _, err := service.UpdateHost(ctx, host.ID, &models.UpdateHostRequest{Password: &newPassword}); err != nil {
		t.Fatalf("UpdateHost: %v", err)
	}
	if err := store.UpdateHostLastConnected(ctx, host.ID, time.Now().UTC()); err != nil {
		t.Fatalf("UpdateHostLastConnected: %v", err)
	}
	loaded, err := service.GetHost(ctx, host.ID)
	if err != nil {
		t.Fatalf("GetHost: %v", err)
	}
	password, err := service.decryptCredential(loaded, loaded.PasswordEnc, fieldPassword)
	if err != nil {
		t.Fatalf("decryptCredential: %v", err)
	}
	if password != newPassword {
		t.Fatalf("decrypted password = %q, want rotated password", password)
	}
}
