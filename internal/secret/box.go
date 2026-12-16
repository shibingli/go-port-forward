// Package secret seals application secrets with SM4-GCM and manages the local
// master key. It does not decide which data is sensitive; callers must seal every
// credential, private key, password, or token before persistence.
// Package secret 使用 SM4-GCM 密封应用机密并管理本地主密钥。
// 它不判断哪些数据敏感；调用方必须在持久化前密封所有凭证、私钥、口令与 Token。
package secret

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/shibingli/ydx/base64"
	"github.com/shibingli/ydx/errs"
	"github.com/shibingli/ydx/guomi"
)

const (
	// KeySize is the SM4 master key length in bytes. | KeySize 是 SM4 主密钥的字节长度。
	KeySize = guomi.SM4KeySize
	// nonceSize is the SM4-GCM nonce length in bytes. | nonceSize 是 SM4-GCM nonce 的字节长度。
	nonceSize = guomi.SM4GCMNonceSize
	// version prefixes every sealed value so formats can evolve safely. | version 为每个密封值加前缀，便于安全演进格式。
	version = "v1."
	// keyHexLen is the file representation length: 16 bytes as hex. | keyHexLen 是文件表示长度：16 字节的十六进制。
	keyHexLen = KeySize * 2
)

// ErrSecret indicates an encryption, decryption, or key handling failure.
// ErrSecret 表示加密、解密或密钥处理失败。
var ErrSecret = errs.New("secret encryption failed | 机密加密失败")

// Box encrypts and authenticates secrets with SM4-GCM.
// Each Seal call uses a fresh random nonce; Open fails closed on tampering,
// wrong AAD, or a malformed payload.
// Box 使用 SM4-GCM 加密并认证机密。
// 每次 Seal 使用全新随机 nonce；Open 在篡改、AAD 错误或载荷非法时失败关闭。
type Box struct {
	// key is the 16-byte SM4 master key. | key 是 16 字节 SM4 主密钥。
	key [KeySize]byte
}

// NewBox validates and copies a 16-byte SM4 master key.
// NewBox 校验并复制 16 字节 SM4 主密钥。
func NewBox(key []byte) (*Box, error) {
	if len(key) != KeySize {
		return nil, errs.Detail(ErrSecret, "key must be %d bytes, got %d | 密钥必须为 %d 字节，实际 %d 字节",
			KeySize, len(key), KeySize, len(key))
	}
	box := &Box{}
	copy(box.key[:], key)
	return box, nil
}

// Seal encrypts plaintext and authenticates aad, returning versioned Base64 text.
// Seal 加密 plaintext 并认证 aad，返回带版本的 Base64 文本。
func (b *Box) Seal(plaintext, aad []byte) (string, error) {
	if b == nil {
		return "", errs.Detail(ErrSecret, "secret box is nil | 密钥盒为空")
	}
	nonce := make([]byte, nonceSize)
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
	return version + base64.StdEncoding.EncodeToString(payload), nil
}

// Open verifies and decrypts a value produced by Seal with the same AAD.
// Open 校验并解密由 Seal 生成、且使用相同 AAD 的值。
func (b *Box) Open(encoded string, aad []byte) ([]byte, error) {
	if b == nil {
		return nil, errs.Detail(ErrSecret, "secret box is nil | 密钥盒为空")
	}
	if !strings.HasPrefix(encoded, version) {
		return nil, errs.Detail(ErrSecret, "unsupported ciphertext version | 不支持的密文版本")
	}
	raw, err := base64.StdEncoding.DecodeString(encoded[len(version):])
	if err != nil {
		return nil, errs.WrapDetail(err, ErrSecret, "decode ciphertext | 解码密文失败")
	}
	if len(raw) < nonceSize+guomi.SM4GCMTagSize {
		return nil, errs.Detail(ErrSecret, "ciphertext is too short | 密文过短")
	}
	nonce := raw[:nonceSize]
	ciphertext := raw[nonceSize:]
	plaintext, err := guomi.OpenGCM(b.key[:], nonce, ciphertext, aad)
	if err != nil {
		return nil, errs.WrapDetail(err, ErrSecret, "authenticate or decrypt | 认证或解密失败")
	}
	return plaintext, nil
}

// keyMu serializes key creation so concurrent callers use one key file.
// keyMu 串行化密钥创建，确保并发调用使用同一密钥文件。
var keyMu sync.Mutex

// LoadOrCreateKey reads the master key from path, generating a 16-byte key as
// lowercase hexadecimal with mode 0600 when absent. It never logs key material.
// LoadOrCreateKey 从 path 读取主密钥；文件不存在时生成 16 字节新密钥，
// 以小写十六进制写入并设置 0600 权限。它绝不记录密钥材料。
func LoadOrCreateKey(path string) ([]byte, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil, errs.Detail(ErrSecret, "key path is empty | 密钥路径为空")
	}
	keyMu.Lock()
	defer keyMu.Unlock()

	data, err := os.ReadFile(path)
	if err == nil {
		if runtime.GOOS != "windows" {
			if info, statErr := os.Stat(path); statErr == nil && info.Mode().Perm()&0o077 != 0 {
				if chmodErr := os.Chmod(path, 0o600); chmodErr != nil {
					return nil, errs.WrapDetail(chmodErr, ErrSecret, "tighten %s | 收紧 %s 权限失败", path, path)
				}
			}
		}
		return decodeKeyFile(data)
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return nil, errs.WrapDetail(err, ErrSecret, "read %s | 读取 %s 失败", path, path)
	}

	if dir := filepath.Dir(path); dir != "." && dir != "" {
		if mkErr := os.MkdirAll(dir, 0o700); mkErr != nil {
			return nil, errs.WrapDetail(mkErr, ErrSecret, "create key directory %s | 创建密钥目录 %s 失败", dir, dir)
		}
	}
	key, err := guomi.RandomKey()
	if err != nil {
		return nil, errs.WrapDetail(err, ErrSecret, "generate random key | 生成随机密钥失败")
	}
	encoded := hex.EncodeToString(key)
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		if errors.Is(err, fs.ErrExist) {
			data, readErr := os.ReadFile(path)
			if readErr != nil {
				return nil, errs.WrapDetail(readErr, ErrSecret, "read %s | 读取 %s 失败", path, path)
			}
			return decodeKeyFile(data)
		}
		return nil, errs.WrapDetail(err, ErrSecret, "create %s | 创建 %s 失败", path, path)
	}
	if _, err := file.WriteString(encoded + "\n"); err != nil {
		_ = file.Close()
		return nil, errs.WrapDetail(err, ErrSecret, "write %s | 写入 %s 失败", path, path)
	}
	if err := file.Close(); err != nil {
		return nil, errs.WrapDetail(err, ErrSecret, "close %s | 关闭 %s 失败", path, path)
	}
	if runtime.GOOS != "windows" {
		if err := os.Chmod(path, 0o600); err != nil {
			return nil, errs.WrapDetail(err, ErrSecret, "chmod %s | 设置 %s 权限失败", path, path)
		}
	}
	return key, nil
}

// decodeKeyFile parses a 32-character lowercase or uppercase hex key.
// decodeKeyFile 解析 32 字符大小写十六进制密钥。
func decodeKeyFile(data []byte) ([]byte, error) {
	text := strings.TrimSpace(string(data))
	if len(text) != keyHexLen {
		return nil, errs.Detail(ErrSecret, "key file must contain %d hex characters | 密钥文件必须包含 %d 个十六进制字符", keyHexLen, keyHexLen)
	}
	key, err := hex.DecodeString(text)
	if err != nil {
		return nil, errs.WrapDetail(err, ErrSecret, "decode key file | 解码密钥文件失败")
	}
	return key, nil
}
