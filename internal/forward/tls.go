package forward

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"math/big"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/shibingli/ydx/errs"
	"github.com/shibingli/ydx/log"
	"golang.org/x/crypto/acme"
	"golang.org/x/crypto/acme/autocert"

	"github.com/shibingli/go-port-forward/internal/models"
	"github.com/shibingli/go-port-forward/internal/secret"
)

// TLS certificate source labels.
// TLS 证书来源标签。
const (
	// TLSSourceStatic is a certificate loaded from configured PEM files. | TLSSourceStatic 是从配置的 PEM 文件加载的证书。
	TLSSourceStatic = "static"
	// TLSSourceACME is a certificate obtained and renewed by ACME. | TLSSourceACME 是由 ACME 获取并续期的证书。
	TLSSourceACME = "acme"
	// TLSSourceSelfSigned is a temporary self-signed fallback while ACME is pending. | TLSSourceSelfSigned 是 ACME 待签发期间的临时自签名回退证书。
	TLSSourceSelfSigned = "self-signed"
	// TLSSourceTemporary is a manually injected temporary certificate. | TLSSourceTemporary 是手工注入的临时证书。
	TLSSourceTemporary = "temporary"
	// acmeALPNProto is the ACME TLS-ALPN-01 challenge protocol name. | acmeALPNProto 是 ACME TLS-ALPN-01 质询协议名。
	acmeALPNProto = "acme-tls/1"
)

// containsProto reports whether protos contains want.
// containsProto 报告 protos 是否包含 want。
func containsProto(protos []string, want string) bool {
	for _, proto := range protos {
		if proto == want {
			return true
		}
	}
	return false
}

// ErrCertificate indicates certificate loading or replacement failed.
// ErrCertificate 表示证书加载或替换失败。
var ErrCertificate = errs.New("certificate operation failed | 证书操作失败")

// letsEncryptStagingURL is the Let's Encrypt staging directory.
// letsEncryptStagingURL 是 Let's Encrypt 测试环境目录。
const letsEncryptStagingURL = "https://acme-staging-v02.api.letsencrypt.org/directory"

// certificateManager serves a hot-swappable certificate for one HTTPS listener.
// It prefers a temporary override, then ACME, then the static or self-signed fallback.
// certificateManager 为一个 HTTPS 监听器提供可热替换证书。
// 它优先使用临时覆盖，其次 ACME，最后使用静态或自签名回退。
type certificateManager struct {
	// logger records certificate source changes and ACME failures. | logger 记录证书来源变化与 ACME 失败。
	logger *log.Logger
	// static is the configured certificate, if any. | static 是配置的证书（如有）。
	static atomic.Pointer[tls.Certificate]
	// temporary is the manually injected certificate, if any. | temporary 是手工注入的证书（如有）。
	temporary atomic.Pointer[tls.Certificate]
	// selfSigned is the ACME fallback certificate. | selfSigned 是 ACME 回退证书。
	selfSigned atomic.Pointer[tls.Certificate]
	// acmeManager obtains and renews certificates when non-nil. | acmeManager 在非空时获取并续期证书。
	acmeManager *autocert.Manager
	// acmeCert is the last certificate obtained asynchronously from ACME. | acmeCert 是最近异步获取的 ACME 证书。
	acmeCert atomic.Pointer[tls.Certificate]
	// acmePending prevents a stampede of ACME acquisition goroutines. | acmePending 防止 ACME 获取协程风暴。
	acmePending atomic.Bool
	// acmeConfig is the base TLS configuration including acme-tls/1. | acmeConfig 是包含 acme-tls/1 的基础 TLS 配置。
	acmeConfig *tls.Config
	// stateMu guards source, expires, and current. | stateMu 保护 source、expires 与 current。
	stateMu sync.Mutex
	// current is the certificate whose expiry was parsed. | current 是已解析到期时间的证书。
	current *tls.Certificate
	// source is the current certificate source label. | source 是当前证书来源标签。
	source string
	// expires is the current certificate expiry time. | expires 是当前证书到期时间。
	expires time.Time
	// lastACMEError is the Unix nano time of the last logged ACME error. | lastACMEError 是最近记录 ACME 错误的时间（Unix 纳秒）。
	lastACMEError atomic.Int64
}

// newCertificateManager builds the certificate source for an HTTPS rule.
// newCertificateManager 为 HTTPS 规则构建证书来源。
func newCertificateManager(rule *models.ForwardRule, baseDir, secretKeyFile string, logger *log.Logger) (*certificateManager, error) {
	manager := &certificateManager{logger: logger, source: TLSSourceStatic}
	if rule.TLSCertFile != "" && rule.TLSKeyFile != "" {
		certificate, err := tls.LoadX509KeyPair(resolveFilePath(baseDir, rule.TLSCertFile), resolveFilePath(baseDir, rule.TLSKeyFile))
		if err != nil {
			return nil, errs.WrapDetail(err, ErrCertificate, "load listener certificate | 加载监听证书失败")
		}
		manager.static.Store(&certificate)
		manager.setExpiry(TLSSourceStatic, &certificate)
	}
	if !rule.ACMEEnabled {
		if manager.static.Load() == nil {
			return nil, errs.Detail(ErrCertificate, "static certificate is required when ACME is disabled | 未启用 ACME 时必须提供静态证书")
		}
		return manager, nil
	}
	fallback, err := generateSelfSigned(rule.ACMEDomains)
	if err != nil {
		return nil, errs.WrapDetail(err, ErrCertificate, "generate self-signed fallback | 生成自签名回退证书失败")
	}
	manager.selfSigned.Store(fallback)
	if manager.static.Load() == nil {
		manager.setExpiry(TLSSourceSelfSigned, fallback)
	}

	cacheDir := strings.TrimSpace(rule.ACMECertCacheDir)
	if cacheDir == "" {
		cacheDir = filepath.Join(baseDir, "data", "acme", rule.ID)
	} else {
		// Relative cache directories follow the configuration directory. |
		// 相对缓存目录跟随配置目录。
		cacheDir = resolveFilePath(baseDir, cacheDir)
	}
	if err := os.MkdirAll(cacheDir, 0o700); err != nil {
		return nil, errs.WrapDetail(err, ErrCertificate, "create ACME cache directory | 创建 ACME 缓存目录失败")
	}
	// The cache holds account and certificate private keys; tighten existing directories too.
	// 缓存包含账户与证书私钥；对已存在目录也收紧权限。
	if runtime.GOOS != "windows" {
		if err := os.Chmod(cacheDir, 0o700); err != nil {
			return nil, errs.WrapDetail(err, ErrCertificate, "tighten ACME cache directory | 收紧 ACME 缓存目录失败")
		}
	}
	directoryURL := acme.LetsEncryptURL
	switch strings.ToLower(strings.TrimSpace(rule.ACMEDirectory)) {
	case "", "production":
		directoryURL = acme.LetsEncryptURL
	case "staging":
		directoryURL = letsEncryptStagingURL
	default:
		directoryURL = rule.ACMEDirectory
	}
	if secretKeyFile == "" {
		secretKeyFile = filepath.Join(baseDir, "data", "hosts.key")
	}
	key, keyErr := secret.LoadOrCreateKey(resolveFilePath(baseDir, secretKeyFile))
	if keyErr != nil {
		return nil, errs.WrapDetail(keyErr, ErrCertificate, "load ACME cache key | 加载 ACME 缓存密钥失败")
	}
	box, boxErr := secret.NewBox(key)
	if boxErr != nil {
		return nil, errs.WrapDetail(boxErr, ErrCertificate, "create ACME cache box | 创建 ACME 缓存密钥盒失败")
	}
	acmeCache := &encryptedACMECache{inner: autocert.DirCache(cacheDir), box: box}
	acmeManager := &autocert.Manager{
		Cache:      acmeCache,
		Prompt:     autocert.AcceptTOS,
		HostPolicy: autocert.HostWhitelist(rule.ACMEDomains...),
		Email:      rule.ACMEEmail,
		Client:     &acme.Client{DirectoryURL: directoryURL},
	}
	config := acmeManager.TLSConfig()
	config.MinVersion = tls.VersionTLS12
	config.Certificates = nil
	config.GetCertificate = manager.GetCertificate
	config.NextProtos = appendUnique(config.NextProtos, "h2", "http/1.1", acmeALPNProto)
	manager.acmeManager = acmeManager
	manager.acmeConfig = config
	return manager, nil
}

// TLSConfig returns a config whose GetCertificate supports hot replacement.
// TLSConfig 返回支持热替换的配置，其 GetCertificate 处理证书选择。
func (m *certificateManager) TLSConfig() *tls.Config {
	if m == nil {
		return &tls.Config{MinVersion: tls.VersionTLS12, NextProtos: []string{"h2", "http/1.1"}}
	}
	if m.acmeConfig != nil {
		clone := m.acmeConfig.Clone()
		clone.GetCertificate = m.GetCertificate
		return clone
	}
	return &tls.Config{
		MinVersion:     tls.VersionTLS12,
		NextProtos:     []string{"h2", "http/1.1"},
		GetCertificate: m.GetCertificate,
	}
}

// GetCertificate selects the highest-priority certificate.
// GetCertificate 选择最高优先级证书。
func (m *certificateManager) GetCertificate(hello *tls.ClientHelloInfo) (*tls.Certificate, error) {
	// TLS-ALPN-01 challenges require the dedicated acme-tls/1 certificate. A
	// temporary or static certificate must never shadow that challenge.
	// TLS-ALPN-01 质询需要专用的 acme-tls/1 证书；临时或静态证书绝不能遮蔽该质询。
	if m.acmeManager != nil && hello != nil && containsProto(hello.SupportedProtos, acmeALPNProto) {
		return m.acmeManager.GetCertificate(hello)
	}
	if certificate := m.temporary.Load(); certificate != nil {
		m.setExpiry(TLSSourceTemporary, certificate)
		return certificate, nil
	}
	if certificate := m.acmeCert.Load(); certificate != nil {
		m.setExpiry(TLSSourceACME, certificate)
		m.stateMu.Lock()
		expires := m.expires
		m.stateMu.Unlock()
		if time.Until(expires) < 30*24*time.Hour {
			// Refresh in the background before expiry; keep serving the current cert.
			// 到期前后台续期；期间继续提供当前证书。
			m.startACMECertificate(hello)
		}
		return certificate, nil
	}
	if m.acmeManager != nil {
		// Never block a TLS handshake on ACME network I/O (autocert can wait
		// minutes); serve the static/self-signed fallback and install the ACME
		// certificate asynchronously for subsequent handshakes.
		// 绝不让 TLS 握手阻塞在 ACME 网络 I/O 上（autocert 可能等待数分钟）；
		// 先返回静态/自签名回退证书，并在异步获取成功后供后续握手使用。
		m.startACMECertificate(hello)
	}
	if certificate := m.static.Load(); certificate != nil {
		m.setExpiry(TLSSourceStatic, certificate)
		return certificate, nil
	}
	if certificate := m.selfSigned.Load(); certificate != nil {
		m.setExpiry(TLSSourceSelfSigned, certificate)
		return certificate, nil
	}
	return nil, errs.Detail(ErrCertificate, "no certificate is available | 没有可用证书")
}

// ReplaceTemporary installs a PEM certificate until ClearTemporary or restart.
// ReplaceTemporary 安装 PEM 证书，直到 ClearTemporary 或重启。
func (m *certificateManager) ReplaceTemporary(certPEM, keyPEM string) error {
	if m == nil {
		return ErrCertificate
	}
	certificate, err := tls.X509KeyPair([]byte(certPEM), []byte(keyPEM))
	if err != nil {
		return errs.WrapDetail(err, ErrCertificate, "parse temporary certificate | 解析临时证书失败")
	}
	if len(certificate.Certificate) == 0 {
		return errs.Detail(ErrCertificate, "certificate chain is empty | 证书链为空")
	}
	m.temporary.Store(&certificate)
	m.setExpiry(TLSSourceTemporary, &certificate)
	if m.logger != nil {
		m.logger.Info("temporary listener certificate installed | 已安装临时监听证书")
	}
	return nil
}

// ClearTemporary removes the temporary certificate override.
// ClearTemporary 移除临时证书覆盖。
func (m *certificateManager) ClearTemporary() {
	if m == nil {
		return
	}
	m.temporary.Store(nil)
	if certificate := m.static.Load(); certificate != nil {
		m.setExpiry(TLSSourceStatic, certificate)
	} else if certificate := m.selfSigned.Load(); certificate != nil {
		m.setExpiry(TLSSourceSelfSigned, certificate)
	} else {
		m.stateMu.Lock()
		m.current = nil
		m.source = ""
		m.expires = time.Time{}
		m.stateMu.Unlock()
	}
	if m.logger != nil {
		m.logger.Info("temporary listener certificate cleared | 已清除临时监听证书")
	}
}

// State returns the current certificate source and expiry.
// State 返回当前证书来源与到期时间。
func (m *certificateManager) State() (string, time.Time) {
	if m == nil {
		return "", time.Time{}
	}
	m.stateMu.Lock()
	defer m.stateMu.Unlock()
	return m.source, m.expires
}

// setExpiry records the source and expiry when it changes.
// setExpiry 在来源或到期时间变化时记录状态。
func (m *certificateManager) setExpiry(source string, certificate *tls.Certificate) {
	if certificate == nil {
		return
	}
	m.stateMu.Lock()
	// The same certificate pointer is normally served for every handshake;
	// avoid re-parsing its DER and allocating on the TLS hot path.
	// 每次握手通常返回同一证书指针；避免在 TLS 热路径重复解析 DER 与分配。
	if m.current == certificate && m.source == source {
		m.stateMu.Unlock()
		return
	}
	expires := certificateExpiry(*certificate)
	changed := m.source != source
	m.current = certificate
	m.source = source
	m.expires = expires
	m.stateMu.Unlock()
	if changed && m.logger != nil {
		m.logger.Info("listener certificate source changed | 监听证书来源已变化",
			log.Str("source", source),
			log.Time("expires_at", expires),
		)
	}
}

// startACMECertificate triggers one asynchronous acquisition attempt.
// startACMECertificate 触发一次异步获取尝试。
func (m *certificateManager) startACMECertificate(hello *tls.ClientHelloInfo) {
	if m == nil || m.acmeManager == nil || hello == nil {
		return
	}
	if !m.acmePending.CompareAndSwap(false, true) {
		return
	}
	serverName := hello.ServerName
	protos := append([]string(nil), hello.SupportedProtos...)
	go func() {
		defer m.acmePending.Store(false)
		certificate, err := m.acmeManager.GetCertificate(&tls.ClientHelloInfo{
			ServerName:      serverName,
			SupportedProtos: protos,
		})
		if err != nil {
			m.logACMEError(err)
			return
		}
		if certificate == nil {
			return
		}
		m.acmeCert.Store(certificate)
		m.setExpiry(TLSSourceACME, certificate)
	}()
}

// logACMEError logs ACME errors at most once every 30 seconds.
// logACMEError 最多每 30 秒记录一次 ACME 错误。
func (m *certificateManager) logACMEError(err error) {
	if err == nil || m.logger == nil {
		return
	}
	now := time.Now().UnixNano()
	last := m.lastACMEError.Load()
	if now-last < int64(30*time.Second) {
		return
	}
	if m.lastACMEError.CompareAndSwap(last, now) {
		m.logger.Warn("ACME certificate acquisition failed; using fallback | ACME 证书获取失败；使用回退证书", log.Err(err))
	}
}

// certificateExpiry parses the leaf certificate expiry.
// certificateExpiry 解析叶证书到期时间。
func certificateExpiry(certificate tls.Certificate) time.Time {
	if len(certificate.Certificate) == 0 {
		return time.Time{}
	}
	leaf, err := x509.ParseCertificate(certificate.Certificate[0])
	if err != nil {
		return time.Time{}
	}
	return leaf.NotAfter
}

// generateSelfSigned creates a short-lived ECDSA fallback certificate.
// generateSelfSigned 创建短期 ECDSA 回退证书。
func generateSelfSigned(domains []string) (*tls.Certificate, error) {
	privateKey, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, err
	}
	serialLimit := new(big.Int).Lsh(big.NewInt(1), 128)
	serial, err := rand.Int(rand.Reader, serialLimit)
	if err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	template := &x509.Certificate{
		SerialNumber:          serial,
		Subject:               pkix.Name{CommonName: "go-port-forward temporary"},
		NotBefore:             now.Add(-time.Hour),
		NotAfter:              now.Add(30 * 24 * time.Hour),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageKeyEncipherment,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
	}
	for _, domain := range domains {
		domain = strings.TrimSpace(domain)
		if domain != "" {
			template.DNSNames = append(template.DNSNames, domain)
		}
	}
	if len(template.DNSNames) == 0 {
		template.DNSNames = []string{"localhost"}
	}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &privateKey.PublicKey, privateKey)
	if err != nil {
		return nil, err
	}
	keyDER, err := x509.MarshalECPrivateKey(privateKey)
	if err != nil {
		return nil, err
	}
	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	certificate, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		return nil, err
	}
	return &certificate, nil
}

// appendUnique appends values that are not already present.
// appendUnique 追加尚未存在的取值。
func appendUnique(values []string, additions ...string) []string {
	seen := make(map[string]struct{}, len(values)+len(additions))
	for _, value := range values {
		seen[value] = struct{}{}
	}
	for _, addition := range additions {
		if _, ok := seen[addition]; ok {
			continue
		}
		seen[addition] = struct{}{}
		values = append(values, addition)
	}
	return values
}

// resolveFilePath resolves a relative path against base.
// resolveFilePath 相对于 base 解析文件路径。
func resolveFilePath(base, value string) string {
	value = strings.TrimSpace(value)
	if value == "" || filepath.IsAbs(value) {
		return value
	}
	return filepath.Join(base, value)
}
