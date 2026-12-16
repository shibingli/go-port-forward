package remote

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/shibingli/ydx/base64"
	"github.com/shibingli/ydx/errs"
	"github.com/shibingli/ydx/guomi"
)

const (
	// secretKeySize is the SM4 master key length in bytes. | secretKeySize 是 SM4 主密钥的字节长度。
	secretKeySize = guomi.SM4KeySize
	// secretNonceSize is the SM4-GCM nonce length in bytes. | secretNonceSize 是 SM4-GCM nonce 的字节长度。
	secretNonceSize = guomi.SM4GCMNonceSize
	// secretVersion prefixes every sealed value so formats can evolve safely. | secretVersion 为每个密封值加前缀，便于安全演进格式。
	secretVersion = "v1."
	// secretKeyHexLen is the file representation length: 16 bytes as hex. | secretKeyHexLen 是文件表示长度：16 字节的十六进制。
	secretKeyHexLen = secretKeySize * 2
)

// SecretBox encrypts and authenticates host credentials with SM4-GCM.
// Each Seal call uses a fresh random nonce; Open fails closed on tampering,
// wrong AAD, or a malformed payload.
// SecretBox 使用 SM4-GCM 加密并认证主机凭证。
// 每次 Seal 使用全新随机 nonce；Open 在篡改、AAD 错误或载荷非法时失败关闭。
type SecretBox struct {
	// key is the 16-byte SM4 master key. | key 是 16 字节 SM4 主密钥。
	key [secretKeySize]byte
}

// NewSecretBox validates and copies a 16-byte SM4 master key.
// NewSecretBox 校验并复制 16 字节 SM4 主密钥。
func NewSecretBox(key []byte) (*SecretBox, error) {
	if len(key) != secretKeySize {
		return nil, errs.Detail(ErrSecret, "key must be %d bytes, got %d | 密钥必须为 %d 字节，实际 %d 字节",
			secretKeySize, len(key), secretKeySize, len(key))
	}
	box := &SecretBox{}
	copy(box.key[:], key)
	return box, nil
}

// Seal encrypts plaintext and authenticates aad, returning versioned Base64 text.
// The output layout is nonce || ciphertext || tag.
// Seal 加密 plaintext 并认证 aad，返回带版本的 Base64 文本。
// 输出布局为 nonce || ciphertext || tag。
func (b *SecretBox) Seal(plaintext, aad []byte) (string, error) {
	if b == nil {
		return "", errs.Detail(ErrSecret, "secret box is nil | 密钥盒为空")
	}
	nonce := make([]byte, secretNonceSize)
	if _, err := rand.Read(nonce); err != nil {
		return "", errs.WrapDetail(err, ErrSecret, "read random nonce | 读取随机 nonce 失败")
	}
	sealed, err := guomi.SealGCM(b.key[:], nonce, plaintext, aad)
	if err != nil {
		return "", errs.Wrap(err, ErrSecret)
	}
	payload := make([]byte, 0, len(nonce)+len(sealed))
	payload = append(payload, nonce...)
	payload = append(payload, sealed...)
	return secretVersion + base64.StdEncoding.EncodeToString(payload), nil
}

// Open verifies and decrypts a value produced by Seal with the same AAD.
// Open 校验并解密由 Seal 生成、且使用相同 AAD 的值。
func (b *SecretBox) Open(encoded string, aad []byte) ([]byte, error) {
	if b == nil {
		return nil, errs.Detail(ErrSecret, "secret box is nil | 密钥盒为空")
	}
	if !strings.HasPrefix(encoded, secretVersion) {
		return nil, errs.Detail(ErrSecret, "unsupported ciphertext version | 不支持的密文版本")
	}
	raw, err := base64.StdEncoding.DecodeString(encoded[len(secretVersion):])
	if err != nil {
		return nil, errs.WrapDetail(err, ErrSecret, "decode ciphertext | 解码密文失败")
	}
	if len(raw) < secretNonceSize+guomi.SM4GCMTagSize {
		return nil, errs.Detail(ErrSecret, "ciphertext is too short | 密文过短")
	}
	nonce := raw[:secretNonceSize]
	ciphertext := raw[secretNonceSize:]
	plaintext, err := guomi.OpenGCM(b.key[:], nonce, ciphertext, aad)
	if err != nil {
		return nil, errs.WrapDetail(err, ErrSecret, "authenticate or decrypt | 认证或解密失败")
	}
	return plaintext, nil
}

// loadOrCreateSecretKey reads the master key from path, generating and writing
// a new 16-byte key as lowercase hexadecimal with mode 0600 when absent.
// It never logs or otherwise exposes the key material.
// loadOrCreateSecretKey 从 path 读取主密钥；文件不存在时生成 16 字节新密钥，
// 以小写十六进制写入并设置 0600 权限。它绝不记录或暴露密钥材料。
func loadOrCreateSecretKey(path string) ([]byte, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil, errs.Detail(ErrKeyFile, "path is empty | 路径为空")
	}

	data, err := os.ReadFile(path)
	if err == nil {
		// On Unix, an existing key file must not be group/world readable. |
		// 在 Unix 上，既有密钥文件不得对组或其它用户可读。
		if runtime.GOOS != "windows" {
			if info, statErr := os.Stat(path); statErr == nil && info.Mode().Perm()&0o077 != 0 {
				// Tighten the file first. Some filesystems (for example WSL DrvFs) ignore
				// chmod and keep reporting broad modes; those cannot be fixed from here.
				// 先收紧权限。部分文件系统（例如 WSL DrvFs）会忽略 chmod 并持续报告宽权限，
				// 这种文件系统无法在此修复，只能继续使用。
				if chmodErr := os.Chmod(path, 0o600); chmodErr != nil {
					return nil, errs.WrapDetail(chmodErr, ErrKeyFile, "tighten %s | 收紧 %s 权限失败", path, path)
				}
				if after, statErr := os.Stat(path); statErr == nil && after.Mode().Perm()&0o077 != 0 {
					// Permission bits are not enforced by this filesystem. | 该文件系统不强制权限位。
				} else if statErr != nil {
					return nil, errs.WrapDetail(statErr, ErrKeyFile, "stat %s | 读取 %s 状态失败", path, path)
				}
			}
		}
		return decodeSecretKeyFile(data)
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return nil, errs.WrapDetail(err, ErrKeyFile, "read %s | 读取 %s 失败", path, path)
	}

	if dir := filepath.Dir(path); dir != "." && dir != "" {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, errs.WrapDetail(err, ErrKeyFile, "create key directory %s | 创建密钥目录 %s 失败", dir, dir)
		}
	}

	key, err := guomi.RandomKey()
	if err != nil {
		return nil, errs.WrapDetail(err, ErrKeyFile, "generate random key | 生成随机密钥失败")
	}
	encoded := hex.EncodeToString(key)

	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		// Another process may have created the file between ReadFile and OpenFile.
		// 另一个进程可能已在 ReadFile 与 OpenFile 之间创建了文件。
		if errors.Is(err, fs.ErrExist) {
			data, readErr := os.ReadFile(path)
			if readErr != nil {
				return nil, errs.WrapDetail(readErr, ErrKeyFile, "read %s | 读取 %s 失败", path, path)
			}
			return decodeSecretKeyFile(data)
		}
		return nil, errs.WrapDetail(err, ErrKeyFile, "create %s | 创建 %s 失败", path, path)
	}
	if _, err := file.WriteString(encoded + "\n"); err != nil {
		_ = file.Close()
		return nil, errs.WrapDetail(err, ErrKeyFile, "write %s | 写入 %s 失败", path, path)
	}
	if err := file.Close(); err != nil {
		return nil, errs.WrapDetail(err, ErrKeyFile, "close %s | 关闭 %s 失败", path, path)
	}
	// Enforce 0600 regardless of umask; Windows maps this to its best equivalent.
	// 无论 umask 如何都强制 0600；Windows 会映射为其最接近的等价语义。
	if err := os.Chmod(path, 0o600); err != nil {
		return nil, errs.WrapDetail(err, ErrKeyFile, "chmod %s | 设置 %s 权限失败", path, path)
	}
	return key, nil
}

// decodeSecretKeyFile parses exactly one 16-byte hex key, ignoring surrounding whitespace.
// decodeSecretKeyFile 解析恰好一个 16 字节十六进制密钥，忽略首尾空白。
func decodeSecretKeyFile(data []byte) ([]byte, error) {
	text := strings.TrimSpace(string(data))
	if len(text) != secretKeyHexLen {
		return nil, errs.Detail(ErrKeyFile, "key file must contain %d hex characters, got %d | 密钥文件必须包含 %d 个十六进制字符，实际 %d",
			secretKeyHexLen, len(text), secretKeyHexLen, len(text))
	}
	key, err := hex.DecodeString(text)
	if err != nil {
		return nil, errs.WrapDetail(err, ErrKeyFile, "decode key file | 解码密钥文件失败")
	}
	if len(key) != secretKeySize {
		return nil, errs.Detail(ErrKeyFile, "decoded key must be %d bytes | 解码后密钥必须为 %d 字节", secretKeySize, secretKeySize)
	}
	return key, nil
}
