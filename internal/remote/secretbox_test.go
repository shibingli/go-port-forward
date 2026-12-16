package remote

import (
	"bytes"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/shibingli/ydx/base64"
)

// TestSecretBoxRoundTrip verifies encryption, authentication, and nonce freshness.
// TestSecretBoxRoundTrip 验证加密、认证与 nonce 新鲜性。
func TestSecretBoxRoundTrip(t *testing.T) {
	key := bytes.Repeat([]byte{0x11}, secretKeySize)
	box, err := NewSecretBox(key)
	if err != nil {
		t.Fatalf("NewSecretBox: %v", err)
	}
	aad := credentialAAD("01HOST", fieldPassword)
	plaintext := []byte("s3cr3t-password")

	sealed, err := box.Seal(plaintext, aad)
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}
	if !strings.HasPrefix(sealed, secretVersion) {
		t.Fatalf("Seal output %q lacks version prefix %q", sealed, secretVersion)
	}
	if strings.Contains(sealed, string(plaintext)) {
		t.Fatal("sealed output contains plaintext | 密文包含明文")
	}

	opened, err := box.Open(sealed, aad)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	if !bytes.Equal(opened, plaintext) {
		t.Fatalf("Open = %q, want %q", opened, plaintext)
	}

	second, err := box.Seal(plaintext, aad)
	if err != nil {
		t.Fatalf("second Seal: %v", err)
	}
	if sealed == second {
		t.Fatal("two Seal calls returned identical ciphertext | 两次 Seal 返回相同密文")
	}
	if _, err := box.Open(sealed, credentialAAD("01HOST", fieldPrivateKey)); !errors.Is(err, ErrSecret) {
		t.Fatalf("Open with wrong AAD error = %v, want ErrSecret", err)
	}
	wrongKey, _ := NewSecretBox(bytes.Repeat([]byte{0x22}, secretKeySize))
	if _, err := wrongKey.Open(sealed, aad); !errors.Is(err, ErrSecret) {
		t.Fatalf("Open with wrong key error = %v, want ErrSecret", err)
	}
}

// TestSecretBoxTamperFails verifies that ciphertext and tag tampering fail closed.
// TestSecretBoxTamperFails 验证密文与标签篡改会失败关闭。
func TestSecretBoxTamperFails(t *testing.T) {
	box, err := NewSecretBox(bytes.Repeat([]byte{0x33}, secretKeySize))
	if err != nil {
		t.Fatalf("NewSecretBox: %v", err)
	}
	sealed, err := box.Seal([]byte("credential"), nil)
	if err != nil {
		t.Fatalf("Seal: %v", err)
	}
	raw, err := base64.StdEncoding.DecodeString(sealed[len(secretVersion):])
	if err != nil {
		t.Fatalf("decode sealed value: %v", err)
	}
	raw[len(raw)-1] ^= 0xFF
	tampered := secretVersion + base64.StdEncoding.EncodeToString(raw)
	if _, err := box.Open(tampered, nil); !errors.Is(err, ErrSecret) {
		t.Fatalf("tampered Open error = %v, want ErrSecret", err)
	}
	if _, err := box.Open(secretVersion+"not-base64!!", nil); !errors.Is(err, ErrSecret) {
		t.Fatalf("malformed Open error = %v, want ErrSecret", err)
	}
	if _, err := box.Open("v2.bad", nil); !errors.Is(err, ErrSecret) {
		t.Fatalf("unsupported version error = %v, want ErrSecret", err)
	}
}

// TestNewSecretBoxRejectsWrongLength verifies the 16-byte key contract.
// TestNewSecretBoxRejectsWrongLength 验证 16 字节密钥契约。
func TestNewSecretBoxRejectsWrongLength(t *testing.T) {
	if _, err := NewSecretBox([]byte("short")); !errors.Is(err, ErrSecret) {
		t.Fatalf("NewSecretBox(short) error = %v, want ErrSecret", err)
	}
	if _, err := NewSecretBox(nil); !errors.Is(err, ErrSecret) {
		t.Fatalf("NewSecretBox(nil) error = %v, want ErrSecret", err)
	}
}

// TestLoadOrCreateSecretKey verifies generation, persistence, permission, and reload.
// TestLoadOrCreateSecretKey 验证生成、持久化、权限与重新加载。
func TestLoadOrCreateSecretKey(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "hosts.key")
	key, err := loadOrCreateSecretKey(path)
	if err != nil {
		t.Fatalf("loadOrCreateSecretKey: %v", err)
	}
	if len(key) != secretKeySize {
		t.Fatalf("key length = %d, want %d", len(key), secretKeySize)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	text := strings.TrimSpace(string(data))
	if len(text) != secretKeyHexLen {
		t.Fatalf("key file hex length = %d, want %d", len(text), secretKeyHexLen)
	}
	decoded, err := hex.DecodeString(text)
	if err != nil {
		t.Fatalf("DecodeString: %v", err)
	}
	if !bytes.Equal(decoded, key) {
		t.Fatal("key file content does not match the loaded key | 密钥文件内容与加载密钥不一致")
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatalf("Stat: %v", err)
		}
		if perm := info.Mode().Perm(); perm != 0o600 {
			t.Fatalf("key file mode = %o, want 600", perm)
		}
	}

	reloaded, err := loadOrCreateSecretKey(path)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if !bytes.Equal(reloaded, key) {
		t.Fatal("reload returned a different key | 重新加载返回不同密钥")
	}
}

// TestLoadOrCreateSecretKeyRejectsInvalidFiles verifies length and hex validation.
// TestLoadOrCreateSecretKeyRejectsInvalidFiles 验证长度与十六进制校验。
func TestLoadOrCreateSecretKeyRejectsInvalidFiles(t *testing.T) {
	dir := t.TempDir()
	cases := map[string]string{
		"short":      "abcd",
		"non-hex":    strings.Repeat("z", secretKeyHexLen),
		"too-long":   strings.Repeat("a", secretKeyHexLen+2),
		"empty-file": "",
	}
	for name, content := range cases {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(dir, name+".key")
			if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
				t.Fatalf("WriteFile: %v", err)
			}
			if _, err := loadOrCreateSecretKey(path); !errors.Is(err, ErrKeyFile) {
				t.Fatalf("loadOrCreateSecretKey error = %v, want ErrKeyFile", err)
			}
		})
	}
	if _, err := loadOrCreateSecretKey(""); !errors.Is(err, ErrKeyFile) {
		t.Fatalf("empty path error = %v, want ErrKeyFile", err)
	}
}
