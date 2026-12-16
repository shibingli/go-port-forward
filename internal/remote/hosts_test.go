package remote

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/shibingli/ydx/json"

	"github.com/shibingli/go-port-forward/internal/models"
)

// ptrString returns a pointer to value.
// ptrString 返回 value 的指针。
func ptrString(value string) *string { return &value }

// ptrInt returns a pointer to value.
// ptrInt 返回 value 的指针。
func ptrInt(value int) *int { return &value }

// ptrProtocol returns a pointer to value.
// ptrProtocol 返回 value 的指针。
func ptrProtocol(value models.HostProtocol) *models.HostProtocol { return &value }

// ptrAuthType returns a pointer to value.
// ptrAuthType 返回 value 的指针。
func ptrAuthType(value models.HostAuthType) *models.HostAuthType { return &value }

// ptrTags returns a pointer to value.
// ptrTags 返回 value 的指针。
func ptrTags(value []string) *[]string { return &value }

// TestGroupCRUDAndNonEmptyDeletion covers group lifecycle and the non-empty guard.
// TestGroupCRUDAndNonEmptyDeletion 覆盖分组生命周期与非空守卫。
func TestGroupCRUDAndNonEmptyDeletion(t *testing.T) {
	service, store := newTestService(t)
	ctx := context.Background()

	group, err := service.CreateGroup(ctx, &models.CreateHostGroupRequest{Name: "  Production  ", Description: " prod "})
	if err != nil {
		t.Fatalf("CreateGroup: %v", err)
	}
	if !models.ValidID(group.ID) {
		t.Fatalf("group ID %q is not a canonical ULID", group.ID)
	}
	if group.Name != "Production" || group.Description != "prod" {
		t.Fatalf("normalized group = %+v", group)
	}
	if group.CreatedAt.IsZero() || group.UpdatedAt.IsZero() {
		t.Fatal("group timestamps are zero | 分组时间戳为零")
	}

	updated, err := service.UpdateGroup(ctx, group.ID, &models.UpdateHostGroupRequest{
		Name:        ptrString("Staging"),
		Description: ptrString("stage"),
	})
	if err != nil {
		t.Fatalf("UpdateGroup: %v", err)
	}
	if updated.Name != "Staging" || updated.Description != "stage" || updated.ID != group.ID {
		t.Fatalf("updated group = %+v", updated)
	}

	if _, err := service.UpdateGroup(ctx, models.NewID(), &models.UpdateHostGroupRequest{Name: ptrString("x")}); !errors.Is(err, models.ErrHostGroupNotFound) {
		t.Fatalf("UpdateGroup(missing) error = %v, want ErrHostGroupNotFound", err)
	}
	if _, err := service.UpdateGroup(ctx, "not-a-ulid", &models.UpdateHostGroupRequest{Name: ptrString("x")}); !errors.Is(err, models.ErrHostGroupNotFound) {
		t.Fatalf("UpdateGroup(invalid id) error = %v, want ErrHostGroupNotFound", err)
	}

	host := mustCreateHost(t, service, &models.CreateHostRequest{
		GroupID:  group.ID,
		Name:     "host-in-group",
		Address:  "10.1.1.1",
		Protocol: models.HostProtocolSSH,
		Username: "root",
		Password: "secret",
		Port:     22,
	})
	if err := service.DeleteGroup(ctx, group.ID); !errors.Is(err, models.ErrHostGroupNotEmpty) {
		t.Fatalf("DeleteGroup(non-empty) error = %v, want ErrHostGroupNotEmpty", err)
	}
	if _, err := service.GetHost(ctx, host.ID); err != nil {
		t.Fatalf("host disappeared after failed group delete: %v", err)
	}
	if err := service.DeleteHost(ctx, host.ID); err != nil {
		t.Fatalf("DeleteHost: %v", err)
	}
	if err := service.DeleteGroup(ctx, group.ID); err != nil {
		t.Fatalf("DeleteGroup(empty): %v", err)
	}
	if _, err := store.GetHostGroup(ctx, group.ID); !errors.Is(err, models.ErrHostGroupNotFound) {
		t.Fatalf("GetHostGroup(deleted) error = %v, want ErrHostGroupNotFound", err)
	}
}

// TestHostCRUDAndPasswordEncryption covers create, encryption, update, and delete.
// TestHostCRUDAndPasswordEncryption 覆盖创建、加密、更新与删除。
func TestHostCRUDAndPasswordEncryption(t *testing.T) {
	service, _ := newTestService(t)
	ctx := context.Background()
	password := "p@ssw0rd-very-secret"

	host := mustCreateHost(t, service, &models.CreateHostRequest{
		Name:        "web-01",
		Address:     "Example.COM",
		Protocol:    models.HostProtocolSSH,
		Username:    "deploy",
		Password:    password,
		Description: "frontend",
		Tags:        []string{"prod", "edge"},
	})
	if !models.ValidID(host.ID) {
		t.Fatalf("host ID %q is not a canonical ULID", host.ID)
	}
	if host.AuthType != models.HostAuthPassword {
		t.Fatalf("derived AuthType = %q, want password", host.AuthType)
	}
	if host.Address != "example.com" || host.Port != models.DefaultHostPort(models.HostProtocolSSH) {
		t.Fatalf("normalized host = %+v", host)
	}
	if host.PasswordEnc == "" || host.HasPassword != true || host.HasPrivateKey {
		t.Fatalf("credential flags/state = %+v", host)
	}
	if strings.Contains(host.PasswordEnc, password) {
		t.Fatal("encrypted password contains plaintext | 加密密码包含明文")
	}
	raw, err := json.Marshal(host)
	if err != nil {
		t.Fatalf("marshal host: %v", err)
	}
	if bytes.Contains(raw, []byte(password)) {
		t.Fatal("serialized host contains plaintext password | 序列化主机包含明文密码")
	}
	viewJSON, err := json.Marshal(host.View())
	if err != nil {
		t.Fatalf("marshal view: %v", err)
	}
	for _, forbidden := range []string{password, host.PasswordEnc, "password_enc", "private_key_enc", "passphrase_enc"} {
		if forbidden != "" && bytes.Contains(viewJSON, []byte(forbidden)) {
			t.Fatalf("HostView contains forbidden value %q: %s", forbidden, viewJSON)
		}
	}
	if !bytes.Contains(viewJSON, []byte(`"has_password":true`)) {
		t.Fatalf("HostView lacks has_password=true: %s", viewJSON)
	}

	decrypted, err := service.decryptCredential(host, host.PasswordEnc, fieldPassword)
	if err != nil {
		t.Fatalf("decryptCredential: %v", err)
	}
	if decrypted != password {
		t.Fatalf("decrypted password = %q, want %q", decrypted, password)
	}
	if _, err := service.decryptCredential(host, host.PasswordEnc, fieldPrivateKey); !errors.Is(err, ErrCredentials) {
		t.Fatalf("wrong AAD decrypt error = %v, want ErrCredentials", err)
	}

	fetched, err := service.GetHost(ctx, host.ID)
	if err != nil {
		t.Fatalf("GetHost: %v", err)
	}
	if fetched.PasswordEnc != host.PasswordEnc {
		t.Fatal("GetHost returned a different ciphertext | GetHost 返回了不同密文")
	}

	renamed, err := service.UpdateHost(ctx, host.ID, &models.UpdateHostRequest{Name: ptrString("web-02")})
	if err != nil {
		t.Fatalf("UpdateHost(name): %v", err)
	}
	if renamed.ID != host.ID || renamed.Name != "web-02" {
		t.Fatalf("renamed host = %+v", renamed)
	}
	if renamed.PasswordEnc != host.PasswordEnc {
		t.Fatal("empty password update replaced ciphertext | 空密码更新替换了密文")
	}

	cleared, err := service.UpdateHost(ctx, host.ID, &models.UpdateHostRequest{Password: ptrString("")})
	if err != nil {
		t.Fatalf("UpdateHost(empty password): %v", err)
	}
	if cleared.PasswordEnc != host.PasswordEnc {
		t.Fatal("empty password pointer replaced ciphertext | 空密码指针替换了密文")
	}

	newPassword := "rotated-secret"
	rotated, err := service.UpdateHost(ctx, host.ID, &models.UpdateHostRequest{
		Password: ptrString(newPassword),
		Address:  ptrString("10.9.9.9"),
		Port:     ptrInt(2222),
	})
	if err != nil {
		t.Fatalf("UpdateHost(password): %v", err)
	}
	if rotated.PasswordEnc == host.PasswordEnc {
		t.Fatal("new password did not replace ciphertext | 新密码未替换密文")
	}
	if rotated.Address != "10.9.9.9" || rotated.Port != 2222 || rotated.ID != host.ID {
		t.Fatalf("rotated host = %+v", rotated)
	}
	decrypted, err = service.decryptCredential(rotated, rotated.PasswordEnc, fieldPassword)
	if err != nil {
		t.Fatalf("decrypt rotated password: %v", err)
	}
	if decrypted != newPassword {
		t.Fatalf("rotated password = %q, want %q", decrypted, newPassword)
	}

	if err := service.DeleteHost(ctx, host.ID); err != nil {
		t.Fatalf("DeleteHost: %v", err)
	}
	if _, err := service.GetHost(ctx, host.ID); !errors.Is(err, models.ErrHostNotFound) {
		t.Fatalf("GetHost(deleted) error = %v, want ErrHostNotFound", err)
	}
	if err := service.DeleteHost(ctx, host.ID); !errors.Is(err, models.ErrHostNotFound) {
		t.Fatalf("DeleteHost(deleted) error = %v, want ErrHostNotFound", err)
	}
}

// TestHostKeyEncryption covers private key and passphrase encryption.
// TestHostKeyEncryption 覆盖私钥与口令加密。
func TestHostKeyEncryption(t *testing.T) {
	service, _ := newTestService(t)
	privateKey := "-----BEGIN OPENSSH PRIVATE KEY-----\nsecret-key-material\n-----END OPENSSH PRIVATE KEY-----"
	passphrase := "key-passphrase"

	host := mustCreateHost(t, service, &models.CreateHostRequest{
		Name:       "key-host",
		Address:    "10.2.2.2",
		Protocol:   models.HostProtocolSSH,
		Username:   "root",
		AuthType:   models.HostAuthKey,
		PrivateKey: privateKey,
		Passphrase: passphrase,
	})
	if !host.HasPrivateKey || host.HasPassword {
		t.Fatalf("credential flags = %+v", host)
	}
	if host.PasswordEnc != "" {
		t.Fatal("key host unexpectedly has a password ciphertext | 密钥主机意外存在密码密文")
	}
	for _, secret := range []string{privateKey, passphrase} {
		if strings.Contains(host.PrivateKeyEnc, secret) || strings.Contains(host.PassphraseEnc, secret) {
			t.Fatal("encrypted key material contains plaintext | 加密密钥材料包含明文")
		}
	}
	decryptedKey, err := service.decryptCredential(host, host.PrivateKeyEnc, fieldPrivateKey)
	if err != nil {
		t.Fatalf("decrypt private key: %v", err)
	}
	if decryptedKey != privateKey {
		t.Fatal("decrypted private key mismatch | 解密私钥不一致")
	}
	decryptedPassphrase, err := service.decryptCredential(host, host.PassphraseEnc, fieldPassphrase)
	if err != nil {
		t.Fatalf("decrypt passphrase: %v", err)
	}
	if decryptedPassphrase != passphrase {
		t.Fatal("decrypted passphrase mismatch | 解密口令不一致")
	}
}

// TestCreateHostDerivesAuthType verifies secret-based auth type inference.
// TestCreateHostDerivesAuthType 验证基于机密的认证类型推导。
func TestCreateHostDerivesAuthType(t *testing.T) {
	service, _ := newTestService(t)
	cases := []struct {
		name    string
		request models.CreateHostRequest
		want    models.HostAuthType
	}{
		{
			name:    "password",
			request: models.CreateHostRequest{Name: "p", Address: "10.0.0.1", Protocol: models.HostProtocolSSH, Username: "u", Password: "p"},
			want:    models.HostAuthPassword,
		},
		{
			name:    "key",
			request: models.CreateHostRequest{Name: "k", Address: "10.0.0.2", Protocol: models.HostProtocolSSH, Username: "u", PrivateKey: "key-material"},
			want:    models.HostAuthKey,
		},
		{
			name:    "none",
			request: models.CreateHostRequest{Name: "n", Address: "10.0.0.3", Protocol: models.HostProtocolVNC, Username: "u"},
			want:    models.HostAuthNone,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			host := mustCreateHost(t, service, &tc.request)
			if host.AuthType != tc.want {
				t.Fatalf("AuthType = %q, want %q", host.AuthType, tc.want)
			}
		})
	}
	if _, err := service.CreateHost(context.Background(), &models.CreateHostRequest{
		Name:     "bad",
		Address:  "10.0.0.4",
		Protocol: models.HostProtocolSSH,
		Username: "u",
		AuthType: models.HostAuthPassword,
	}); !errors.Is(err, models.ErrInvalidHost) {
		t.Fatalf("CreateHost(password without secret) error = %v, want ErrInvalidHost", err)
	}
	if _, err := service.CreateHost(context.Background(), &models.CreateHostRequest{
		Name:     "bad-group",
		Address:  "10.0.0.4",
		Protocol: models.HostProtocolVNC,
		GroupID:  models.NewID(),
	}); !errors.Is(err, models.ErrHostGroupNotFound) {
		t.Fatalf("CreateHost(missing group) error = %v, want ErrHostGroupNotFound", err)
	}
}

// TestHostSearchAndFilter verifies case-insensitive search and group filtering.
// TestHostSearchAndFilter 验证不区分大小写搜索与分组过滤。
func TestHostSearchAndFilter(t *testing.T) {
	service, _ := newTestService(t)
	alpha := mustCreateGroup(t, service, "Alpha")
	beta := mustCreateGroup(t, service, "Group-Beta")

	web := mustCreateHost(t, service, &models.CreateHostRequest{
		GroupID:     alpha.ID,
		Name:        "web-01",
		Address:     "10.0.0.1",
		Protocol:    models.HostProtocolSSH,
		Username:    "Deploy",
		Description: "Primary Frontend",
		Password:    "x",
		Tags:        []string{"prod", "edge"},
	})
	db := mustCreateHost(t, service, &models.CreateHostRequest{
		GroupID:     beta.ID,
		Name:        "db-01",
		Address:     "10.0.0.2",
		Protocol:    models.HostProtocolSSH,
		Username:    "dba",
		Description: "Database",
		Password:    "x",
		Tags:        []string{"backend"},
	})
	standalone := mustCreateHost(t, service, &models.CreateHostRequest{
		Name:     "standalone",
		Address:  "10.0.0.3",
		Protocol: models.HostProtocolVNC,
		Username: "viewer",
	})

	cases := []struct {
		name    string
		query   string
		groupID string
		want    []string
	}{
		{name: "name", query: "WEB", want: []string{web.ID}},
		{name: "address", query: "10.0.0.2", want: []string{db.ID}},
		{name: "username", query: "dba", want: []string{db.ID}},
		{name: "description", query: "frontend", want: []string{web.ID}},
		{name: "tag", query: "EDGE", want: []string{web.ID}},
		{name: "group-name", query: "group-beta", want: []string{db.ID}},
		{name: "group-name-alpha", query: "alpha", want: []string{web.ID}},
		{name: "group-filter", groupID: alpha.ID, want: []string{web.ID}},
		{name: "group-filter-beta", groupID: beta.ID, want: []string{db.ID}},
		{name: "query-and-group", query: "prod", groupID: beta.ID, want: nil},
		{name: "no-match", query: "nothing", want: nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			hosts, err := service.ListHosts(context.Background(), tc.query, tc.groupID)
			if err != nil {
				t.Fatalf("ListHosts: %v", err)
			}
			got := make(map[string]bool, len(hosts))
			for _, host := range hosts {
				got[host.ID] = true
			}
			if len(got) != len(tc.want) {
				t.Fatalf("ListHosts(%q,%q) returned %d hosts, want %d", tc.query, tc.groupID, len(got), len(tc.want))
			}
			for _, id := range tc.want {
				if !got[id] {
					t.Fatalf("ListHosts(%q,%q) missing host %s", tc.query, tc.groupID, id)
				}
			}
		})
	}

	all, err := service.ListHosts(context.Background(), "", "")
	if err != nil {
		t.Fatalf("ListHosts(all): %v", err)
	}
	if len(all) != 3 {
		t.Fatalf("ListHosts(all) = %d, want 3", len(all))
	}
	wantOrder := []string{db.ID, standalone.ID, web.ID}
	for index, want := range wantOrder {
		if all[index].ID != want {
			t.Fatalf("ListHosts(all)[%d] = %s, want %s", index, all[index].ID, want)
		}
	}
}

// TestResetFingerprint verifies TOFU reset and persistence.
// TestResetFingerprint 验证 TOFU 重置与持久化。
func TestResetFingerprint(t *testing.T) {
	service, store := newTestService(t)
	ctx := context.Background()
	host := mustCreateHost(t, service, &models.CreateHostRequest{
		Name:     "rdp-host",
		Address:  "10.3.3.3",
		Protocol: models.HostProtocolRDP,
		Username: "admin",
	})
	loaded, err := store.GetHost(ctx, host.ID)
	if err != nil {
		t.Fatalf("store.GetHost: %v", err)
	}
	loaded.Fingerprint = "SHA256:stale-fingerprint"
	before := time.Now().UTC().Add(-time.Minute)
	loaded.UpdatedAt = before
	if err := store.SaveHost(ctx, loaded); err != nil {
		t.Fatalf("SaveHost: %v", err)
	}

	reset, err := service.ResetFingerprint(ctx, host.ID)
	if err != nil {
		t.Fatalf("ResetFingerprint: %v", err)
	}
	if reset.ID != host.ID || reset.Fingerprint != "" {
		t.Fatalf("reset host = %+v", reset)
	}
	if !reset.UpdatedAt.After(before) {
		t.Fatal("ResetFingerprint did not advance UpdatedAt | ResetFingerprint 未推进 UpdatedAt")
	}
	persisted, err := service.GetHost(ctx, host.ID)
	if err != nil {
		t.Fatalf("GetHost after reset: %v", err)
	}
	if persisted.Fingerprint != "" {
		t.Fatalf("persisted fingerprint = %q, want empty", persisted.Fingerprint)
	}
	if _, err := service.ResetFingerprint(ctx, models.NewID()); !errors.Is(err, models.ErrHostNotFound) {
		t.Fatalf("ResetFingerprint(missing) error = %v, want ErrHostNotFound", err)
	}
	if _, err := service.ResetFingerprint(ctx, "bogus"); !errors.Is(err, models.ErrHostNotFound) {
		t.Fatalf("ResetFingerprint(invalid) error = %v, want ErrHostNotFound", err)
	}
}
