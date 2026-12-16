package forward

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/crypto/acme/autocert"

	"github.com/shibingli/go-port-forward/internal/secret"
)

// TestACMECacheEncryptsValues verifies ACME private material is sealed on disk.
// TestACMECacheEncryptsValues 校验 ACME 私有材料在磁盘上被密封。
func TestACMECacheEncryptsValues(t *testing.T) {
	dir := t.TempDir()
	box, err := secret.NewBox(bytes.Repeat([]byte{0x44}, secret.KeySize))
	if err != nil {
		t.Fatalf("secret.NewBox: %v", err)
	}
	cache := &encryptedACMECache{inner: autocert.DirCache(dir), box: box}
	ctx := context.Background()
	plaintext := []byte("-----BEGIN PRIVATE KEY-----\nsecret\n-----END PRIVATE KEY-----\n")
	if err := cache.Put(ctx, "account.key", plaintext); err != nil {
		t.Fatalf("Put: %v", err)
	}
	raw, err := os.ReadFile(filepath.Join(dir, "account.key"))
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if bytes.Contains(raw, []byte("secret")) || !bytes.HasPrefix(raw, []byte("v1.")) {
		t.Fatalf("cache file is not sealed: %q", raw)
	}
	got, err := cache.Get(ctx, "account.key")
	if err != nil {
		t.Fatalf("Get: %v", err)
	}
	if !bytes.Equal(got, plaintext) {
		t.Fatalf("Get = %q, want plaintext", got)
	}

	// Legacy plaintext entries are returned and re-encrypted in place.
	// 旧版明文条目会被返回并就地重新加密。
	if err := os.WriteFile(filepath.Join(dir, "legacy.key"), plaintext, 0o600); err != nil {
		t.Fatalf("WriteFile legacy: %v", err)
	}
	if _, err := cache.Get(ctx, "legacy.key"); err != nil {
		t.Fatalf("Get legacy: %v", err)
	}
	legacyRaw, err := os.ReadFile(filepath.Join(dir, "legacy.key"))
	if err != nil {
		t.Fatalf("ReadFile legacy: %v", err)
	}
	if bytes.Contains(legacyRaw, []byte("secret")) || !bytes.HasPrefix(legacyRaw, []byte("v1.")) {
		t.Fatalf("legacy cache was not migrated: %q", legacyRaw)
	}
}
