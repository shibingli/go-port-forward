package remote

import (
	"context"
	"testing"

	"github.com/shibingli/go-port-forward/internal/models"
)

// TestUpdateHostAuthTypeClearsUnrelatedCredentials verifies that switching the
// authentication type removes secrets that no longer belong to it.
// TestUpdateHostAuthTypeClearsUnrelatedCredentials 验证切换认证方式会移除不再适用的机密。
func TestUpdateHostAuthTypeClearsUnrelatedCredentials(t *testing.T) {
	service, _ := newTestService(t)
	ctx := context.Background()
	host := mustCreateHost(t, service, &models.CreateHostRequest{
		Name:     "switch-auth",
		Address:  "192.0.2.20",
		Protocol: models.HostProtocolSSH,
		Username: "root",
		AuthType: models.HostAuthPassword,
		Password: "initial-secret",
	})
	if host.PasswordEnc == "" {
		t.Fatal("password was not stored | 密码未存储")
	}

	noneAuth := models.HostAuthNone
	updated, err := service.UpdateHost(ctx, host.ID, &models.UpdateHostRequest{AuthType: &noneAuth})
	if err != nil {
		t.Fatalf("UpdateHost(auth none): %v", err)
	}
	if updated.PasswordEnc != "" || updated.PrivateKeyEnc != "" || updated.PassphraseEnc != "" {
		t.Fatalf("credentials not cleared: %+v", updated)
	}
	if view := updated.View(); view.HasPassword || view.HasPrivateKey {
		t.Fatalf("view still reports credentials: %+v", view)
	}
}

// TestUpdateHostReplacedKeyClearsOldPassphrase verifies that a replacement
// private key without a passphrase does not inherit the previous passphrase.
// TestUpdateHostReplacedKeyClearsOldPassphrase 验证替换为无口令私钥时不会继承旧口令。
func TestUpdateHostReplacedKeyClearsOldPassphrase(t *testing.T) {
	service, _ := newTestService(t)
	ctx := context.Background()
	protectedKey := string(testPrivateKeyPEM(t, "old-passphrase"))
	passphrase := "old-passphrase"
	host := mustCreateHost(t, service, &models.CreateHostRequest{
		Name:       "key-rotation",
		Address:    "192.0.2.21",
		Protocol:   models.HostProtocolSSH,
		Username:   "root",
		AuthType:   models.HostAuthKey,
		PrivateKey: protectedKey,
		Passphrase: passphrase,
	})
	if host.PassphraseEnc == "" {
		t.Fatal("passphrase was not stored | 口令未存储")
	}

	plainKey := string(testPrivateKeyPEM(t, ""))
	updated, err := service.UpdateHost(ctx, host.ID, &models.UpdateHostRequest{
		PrivateKey: &plainKey,
	})
	if err != nil {
		t.Fatalf("UpdateHost(new key): %v", err)
	}
	if updated.PassphraseEnc != "" {
		t.Fatal("old passphrase survived a key replacement | 旧口令在替换私钥后仍存在")
	}
}

// TestHostViewTagsAlwaysArray verifies that hosts without tags serialize as [].
// TestHostViewTagsAlwaysArray 验证无标签主机序列化为 []。
func TestHostViewTagsAlwaysArray(t *testing.T) {
	host := &models.Host{ID: "01ARZ3NDEKTSV4RRFFQ69G5FAV"}
	view := host.View()
	if view.Tags == nil || len(view.Tags) != 0 {
		t.Fatalf("Tags = %#v, want empty array", view.Tags)
	}
}

// TestRDPReservedFilename verifies Windows device names are escaped.
// TestRDPReservedFilename 验证 Windows 设备名会被转义。
func TestRDPReservedFilename(t *testing.T) {
	tests := []struct {
		name string
		want string
	}{
		{name: "CON", want: "_CON.rdp"},
		{name: "con.rdp", want: "_con.rdp"},
		{name: "COM1", want: "_COM1.rdp"},
		{name: "LPT9", want: "_LPT9.rdp"},
		{name: "plain", want: "plain.rdp"},
	}
	for _, test := range tests {
		if got := sanitizeRDPFilename(test.name); got != test.want {
			t.Fatalf("sanitizeRDPFilename(%q) = %q, want %q", test.name, got, test.want)
		}
	}
}
