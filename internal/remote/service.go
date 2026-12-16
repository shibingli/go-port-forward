package remote

import (
	"context"
	"sync"
	"time"

	"github.com/shibingli/ydx/errs"
	"github.com/shibingli/ydx/log"
	"github.com/shibingli/ydx/websocket"
	"golang.org/x/crypto/ssh"
	"golang.org/x/crypto/ssh/knownhosts"

	"github.com/shibingli/go-port-forward/internal/config"
	"github.com/shibingli/go-port-forward/internal/storage"
)

const (
	// defaultMaxSessions caps concurrent terminal and VNC sessions. | defaultMaxSessions 限制并发终端与 VNC 会话。
	defaultMaxSessions = 32
	// defaultIdleTimeout is the fallback inactivity timeout. | defaultIdleTimeout 是空闲超时回退值。
	defaultIdleTimeout = 30 * time.Minute
	// defaultDialTimeout bounds remote TCP dials. | defaultDialTimeout 限制远程 TCP 拨号。
	defaultDialTimeout = 10 * time.Second
	// defaultMaxMessageBytes bounds one WebSocket message. | defaultMaxMessageBytes 限制单条 WebSocket 消息。
	defaultMaxMessageBytes = 1 << 20
	// shutdownCloseReason is sent in close frames during service shutdown. | shutdownCloseReason 是服务关闭时关闭帧中的原因。
	shutdownCloseReason = "service shutdown | 服务关闭"
)

// Service owns host/group persistence, credential encryption, and live remote sessions.
// Service 拥有主机/分组持久化、凭证加密与活动远程会话。
type Service struct {
	// store persists hosts and groups. | store 持久化主机与分组。
	store storage.Store
	// cfg holds remote control limits. | cfg 保存远程控制限制。
	cfg config.RemoteConfig
	// box encrypts credentials at rest. | box 在静态存储时加密凭证。
	box *SecretBox
	// logger records lifecycle events without credential material. | logger 记录生命周期事件，不包含凭证材料。
	logger *log.Logger
	// knownHosts is the optional OpenSSH known_hosts verifier. | knownHosts 是可选 OpenSSH known_hosts 校验器。
	knownHosts ssh.HostKeyCallback
	// conns tracks every upgraded WebSocket for shutdown. | conns 追踪每条已升级 WebSocket 以便关闭。
	conns *websocket.ConnSet

	// hostMu serializes host read-modify-write operations so connection state
	// updates cannot overwrite credential rotation or resurrect deleted hosts.
	// hostMu 串行化主机读改写，避免连接状态更新覆盖凭证轮换或复活已删除主机。
	hostMu sync.Mutex
	// mu guards active and closed. | mu 保护 active 与 closed。
	mu sync.Mutex
	// active is the number of live remote sessions. | active 是活动远程会话数。
	active int
	// closed rejects new sessions after shutdown starts. | closed 在关闭开始后拒绝新会话。
	closed bool
	// sessions waits for handler goroutines to finish. | sessions 等待处理器协程结束。
	sessions sync.WaitGroup
	// upgrading waits for in-flight WebSocket upgrades so shutdown cannot race a late track.
	// upgrading 等待进行中的 WebSocket 升级，避免关闭与延迟登记竞争。
	upgrading sync.WaitGroup
}

// New builds the remote control service and loads or creates the SM4 master key.
// The key path is created with mode 0600 and its contents are never logged.
// New 构建远程控制服务并加载或创建 SM4 主密钥。
// 密钥路径以 0600 创建，内容绝不记录到日志。
func New(ctx context.Context, store storage.Store, cfg config.RemoteConfig, secretKeyFile string, logger *log.Logger) (*Service, error) {
	_ = ctx
	if store == nil {
		return nil, errs.Detail(ErrClosed, "storage is required | 存储不能为空")
	}
	key, err := loadOrCreateSecretKey(secretKeyFile)
	if err != nil {
		return nil, err
	}
	box, err := NewSecretBox(key)
	if err != nil {
		return nil, err
	}
	if err := verifyKeyCheck(ctx, store, box); err != nil {
		return nil, err
	}
	var knownHosts ssh.HostKeyCallback
	if cfg.KnownHostsFile != "" {
		knownHosts, err = knownhosts.New(cfg.KnownHostsFile)
		if err != nil {
			return nil, errs.WrapDetail(err, ErrHostKeyMissing, "load known_hosts %s | 加载 known_hosts %s 失败", cfg.KnownHostsFile, cfg.KnownHostsFile)
		}
	}
	return &Service{
		store:      store,
		cfg:        normalizeRemoteConfig(cfg),
		box:        box,
		logger:     logger,
		knownHosts: knownHosts,
		conns:      websocket.NewConnSet(),
	}, nil
}

const (
	// remoteKeyCheckAAD binds the sealed key check to its purpose.
	// remoteKeyCheckAAD 把密封的密钥校验值绑定到其用途。
	remoteKeyCheckAAD = "go-port-forward remote key check"
	// remoteKeyCheckValue is the sealed known constant.
	// remoteKeyCheckValue 是密封的已知常量。
	remoteKeyCheckValue = "gpf-remote-key-check-v1"
)

// verifyKeyCheck confirms that the loaded master key can open stored credentials.
// A missing key file on a database with credentials must not silently generate a
// new key and invalidate every host; it fails with ErrKeyMismatch instead.
// verifyKeyCheck 确认已加载主密钥能够打开已存凭证。
// 数据库已有凭证时，密钥文件缺失不得静默生成新密钥并让所有主机失效，而是返回 ErrKeyMismatch。
func verifyKeyCheck(ctx context.Context, store storage.Store, box *SecretBox) error {
	sealed, ok, err := store.GetMeta(ctx, storage.MetaKeyRemoteKeyCheck)
	if err != nil {
		return err
	}
	if ok {
		plaintext, err := box.Open(string(sealed), []byte(remoteKeyCheckAAD))
		if err != nil || string(plaintext) != remoteKeyCheckValue {
			return errs.WrapDetail(err, ErrKeyMismatch, "verify key check | 校验主密钥失败")
		}
		return nil
	}

	// Legacy databases predate the key check. Verify one decryptable credential
	// before recording the check so an already-lost key is still detected.
	// 旧版数据库没有密钥校验值。先验证一条可解密凭证再记录校验值，以便仍能发现已丢失的密钥。
	hosts, err := store.ListHosts(ctx)
	if err != nil {
		return err
	}
	encrypted := 0
	verified := false
	for _, host := range hosts {
		if host == nil {
			continue
		}
		for _, item := range []struct {
			field      string
			ciphertext string
		}{
			{field: fieldPassword, ciphertext: host.PasswordEnc},
			{field: fieldPrivateKey, ciphertext: host.PrivateKeyEnc},
			{field: fieldPassphrase, ciphertext: host.PassphraseEnc},
		} {
			if item.ciphertext == "" {
				continue
			}
			encrypted++
			if _, openErr := box.Open(item.ciphertext, credentialAAD(host.ID, item.field)); openErr == nil {
				verified = true
				break
			}
		}
		if verified {
			break
		}
	}
	if encrypted > 0 && !verified {
		return errs.Detail(ErrKeyMismatch, "existing credentials cannot be decrypted with the current key | 现有凭证无法用当前主密钥解密")
	}
	check, err := box.Seal([]byte(remoteKeyCheckValue), []byte(remoteKeyCheckAAD))
	if err != nil {
		return errs.WrapDetail(err, ErrSecret, "seal key check | 密封主密钥校验值失败")
	}
	return store.SetMeta(ctx, storage.MetaKeyRemoteKeyCheck, []byte(check))
}

// normalizeRemoteConfig applies safe defaults to zero or negative limits.
// normalizeRemoteConfig 为零值或负数限制应用安全默认值。
func normalizeRemoteConfig(cfg config.RemoteConfig) config.RemoteConfig {
	if cfg.MaxSessions <= 0 {
		cfg.MaxSessions = defaultMaxSessions
	}
	if cfg.IdleTimeoutSeconds <= 0 {
		cfg.IdleTimeoutSeconds = int(defaultIdleTimeout / time.Second)
	}
	if cfg.DialTimeoutSeconds <= 0 {
		cfg.DialTimeoutSeconds = int(defaultDialTimeout / time.Second)
	}
	if cfg.MaxMessageBytes <= 0 {
		cfg.MaxMessageBytes = defaultMaxMessageBytes
	}
	return cfg
}

// dialTimeout returns the configured remote TCP dial timeout.
// dialTimeout 返回配置的远程 TCP 拨号超时。
func (s *Service) dialTimeout() time.Duration {
	return time.Duration(s.cfg.DialTimeoutSeconds) * time.Second
}

// idleTimeout returns the configured inactivity timeout.
// idleTimeout 返回配置的空闲超时。
func (s *Service) idleTimeout() time.Duration {
	return time.Duration(s.cfg.IdleTimeoutSeconds) * time.Second
}

// beginSession reserves one session slot before a WebSocket upgrade.
// It returns ErrClosed after shutdown and ErrSessionLimit at capacity.
// beginSession 在 WebSocket 升级前预留一个会话槽。
// 关闭后返回 ErrClosed，达到上限返回 ErrSessionLimit。
func (s *Service) beginSession() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return ErrClosed
	}
	if s.active >= s.cfg.MaxSessions {
		return ErrSessionLimit
	}
	s.active++
	s.sessions.Add(1)
	s.upgrading.Add(1)
	return nil
}

// finishUpgrade marks the WebSocket upgrade attempt complete.
// finishUpgrade 标记 WebSocket 升级尝试结束。
func (s *Service) finishUpgrade() {
	s.upgrading.Done()
}

// endSession releases one session slot and wakes shutdown waiters.
// endSession 释放一个会话槽并唤醒关闭等待者。
func (s *Service) endSession() {
	s.mu.Lock()
	if s.active > 0 {
		s.active--
	}
	s.mu.Unlock()
	s.sessions.Done()
}

// ActiveSessions returns the number of live terminal and VNC sessions.
// ActiveSessions 返回活动的终端与 VNC 会话数。
func (s *Service) ActiveSessions() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.active
}

// Shutdown closes every active WebSocket with CloseGoingAway, rejects new
// sessions, and waits for handlers to exit or ctx to expire.
// Shutdown 以 CloseGoingAway 关闭所有活动 WebSocket，拒绝新会话，
// 并等待处理器退出或 ctx 到期。
func (s *Service) Shutdown(ctx context.Context) error {
	s.mu.Lock()
	alreadyClosed := s.closed
	s.closed = true
	s.mu.Unlock()

	if !alreadyClosed && s.logger != nil {
		s.logger.Info("remote service shutting down | 远程服务正在关闭")
	}
	// Wait for upgrades that already reserved a slot: they will be tracked by
	// then, so CloseAll cannot miss them.
	// 等待已预留槽位的升级完成：届时连接已登记，CloseAll 不会遗漏。
	s.upgrading.Wait()
	s.conns.CloseAll(websocket.CloseGoingAway, shutdownCloseReason)

	if ctx == nil {
		ctx = context.Background()
	}
	done := make(chan struct{})
	go func() {
		s.sessions.Wait()
		close(done)
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return errs.WrapDetail(ctx.Err(), ErrShutdownTimeout, "wait for remote sessions | 等待远程会话失败")
	}
}

// logWarn records a warning when a logger is configured.
// logWarn 在配置了日志器时记录警告。
func (s *Service) logWarn(msg string, fields ...log.Field) {
	if s.logger != nil {
		s.logger.Warn(msg, fields...)
	}
}

// logError records an error when a logger is configured.
// logError 在配置了日志器时记录错误。
func (s *Service) logError(msg string, fields ...log.Field) {
	if s.logger != nil {
		s.logger.Error(msg, fields...)
	}
}
