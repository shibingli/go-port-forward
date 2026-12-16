package forward

import (
	"bytes"
	"context"

	"github.com/shibingli/ydx/errs"
	"golang.org/x/crypto/acme/autocert"

	"github.com/shibingli/go-port-forward/internal/secret"
)

// encryptedACMECache wraps an autocert cache and seals every value with SM4-GCM.
// ACME account keys and certificate private keys must never be written in plaintext.
// encryptedACMECache 包装 autocert 缓存并用 SM4-GCM 密封每个值。
// ACME 账户密钥与证书私钥绝不可以明文写入磁盘。
type encryptedACMECache struct {
	// inner is the filesystem cache. | inner 是文件系统缓存。
	inner autocert.Cache
	// box seals cache values. | box 密封缓存值。
	box *secret.Box
}

// cacheAAD binds one cache value to its cache key.
// cacheAAD 把一个缓存值绑定到其缓存键。
func cacheAAD(key string) []byte {
	return []byte("go-port-forward acme cache|" + key)
}

// Get returns a decrypted cache value and migrates legacy plaintext entries.
// Get 返回解密后的缓存值，并迁移旧版明文条目。
func (c *encryptedACMECache) Get(ctx context.Context, key string) ([]byte, error) {
	if c == nil || c.inner == nil || c.box == nil {
		return nil, errs.Detail(ErrCertificate, "ACME cache is not initialized | ACME 缓存未初始化")
	}
	data, err := c.inner.Get(ctx, key)
	if err != nil {
		return nil, err
	}
	if bytes.HasPrefix(data, []byte("v1.")) {
		plaintext, openErr := c.box.Open(string(data), cacheAAD(key))
		if openErr != nil {
			return nil, errs.WrapDetail(openErr, ErrCertificate, "decrypt ACME cache %s | 解密 ACME 缓存 %s 失败", key, key)
		}
		return plaintext, nil
	}
	// Legacy plaintext cache entry: return it and re-encrypt in place.
	// 旧版明文缓存条目：先返回，并就地重新加密。
	if sealed, sealErr := c.box.Seal(data, cacheAAD(key)); sealErr == nil {
		_ = c.inner.Put(ctx, key, []byte(sealed))
	}
	return data, nil
}

// Put seals a cache value before writing it.
// Put 在写入前密封缓存值。
func (c *encryptedACMECache) Put(ctx context.Context, key string, data []byte) error {
	if c == nil || c.inner == nil || c.box == nil {
		return errs.Detail(ErrCertificate, "ACME cache is not initialized | ACME 缓存未初始化")
	}
	sealed, err := c.box.Seal(data, cacheAAD(key))
	if err != nil {
		return errs.WrapDetail(err, ErrCertificate, "encrypt ACME cache %s | 加密 ACME 缓存 %s 失败", key, key)
	}
	return c.inner.Put(ctx, key, []byte(sealed))
}

// Delete removes a cache value.
// Delete 删除缓存值。
func (c *encryptedACMECache) Delete(ctx context.Context, key string) error {
	if c == nil || c.inner == nil {
		return errs.Detail(ErrCertificate, "ACME cache is not initialized | ACME 缓存未初始化")
	}
	return c.inner.Delete(ctx, key)
}
