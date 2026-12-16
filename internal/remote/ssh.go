package remote

import (
	"context"
	"crypto/subtle"
	"errors"
	"io"
	"net"
	"strconv"
	"sync"
	"time"

	"github.com/shibingli/ydx/errs"
	"github.com/shibingli/ydx/log"
	"github.com/shibingli/ydx/router"
	"github.com/shibingli/ydx/websocket"
	"golang.org/x/crypto/ssh"

	"github.com/shibingli/go-port-forward/internal/models"
)

// sshTerminalModes requests a conventional interactive terminal.
// sshTerminalModes 请求常规交互式终端。
var sshTerminalModes = ssh.TerminalModes{
	ssh.ECHO:          1,
	ssh.TTY_OP_ISPEED: 14400,
	ssh.TTY_OP_OSPEED: 14400,
}

// verifyHostKey implements trust-on-first-use for SSH host keys.
// The first accepted key is pinned with an atomic compare-and-set so concurrent
// first connections cannot pin two different keys; any later mismatch is fatal.
// A pin write failure aborts the handshake instead of silently continuing.
// verifyHostKey 实现 SSH 主机密钥的首次信任。
// 首次接受的密钥通过原子比较并设置固定，避免并发首连固定不同密钥；之后任何不匹配都会失败关闭。
// 固定写入失败会中止握手，而不是静默继续。
func (s *Service) verifyHostKey(ctx context.Context, host *models.Host, key ssh.PublicKey) error {
	if host == nil {
		return errs.Detail(ErrSSH, "host is nil | 主机为空")
	}
	if key == nil {
		return ErrHostKeyMissing
	}
	fingerprint := ssh.FingerprintSHA256(key)
	if host.Fingerprint != "" {
		if subtle.ConstantTimeCompare([]byte(host.Fingerprint), []byte(fingerprint)) != 1 {
			return errs.Detail(ErrHostKeyMismatch, "host %s expected %s, got %s | 主机 %s 期望 %s，实际 %s",
				host.ID, host.Fingerprint, fingerprint, host.ID, host.Fingerprint, fingerprint)
		}
		return nil
	}
	// Serialize with UpdateHost's read-modify-write so a concurrent edit cannot
	// overwrite the fingerprint with a stale host snapshot.
	// 与 UpdateHost 的读改写串行化，避免并发编辑用旧快照覆盖指纹。
	s.hostMu.Lock()
	stored, err := s.store.CompareAndSetHostFingerprint(ctx, host.ID, "", fingerprint, nil)
	s.hostMu.Unlock()
	if err != nil {
		return errs.WrapDetail(err, ErrSSH, "pin host key for %s | 固定主机 %s 的主机密钥失败", host.ID, host.ID)
	}
	if subtle.ConstantTimeCompare([]byte(stored), []byte(fingerprint)) != 1 {
		return errs.Detail(ErrHostKeyMismatch, "host %s expected %s, got %s | 主机 %s 期望 %s，实际 %s",
			host.ID, stored, fingerprint, host.ID, stored, fingerprint)
	}
	host.Fingerprint = fingerprint
	return nil
}

// sshAuthMethods decrypts and builds the configured SSH authentication methods.
// sshAuthMethods 解密并构建配置的 SSH 认证方式。
func (s *Service) sshAuthMethods(host *models.Host) ([]ssh.AuthMethod, error) {
	if host == nil {
		return nil, errs.Detail(ErrCredentials, "host is nil | 主机为空")
	}
	switch host.AuthType {
	case "", models.HostAuthNone:
		return nil, nil
	case models.HostAuthPassword:
		password, err := s.decryptCredential(host, host.PasswordEnc, fieldPassword)
		if err != nil {
			return nil, err
		}
		if password == "" {
			return nil, errs.Detail(ErrCredentials, "host %s has no password | 主机 %s 没有密码", host.ID, host.ID)
		}
		return []ssh.AuthMethod{ssh.Password(password)}, nil
	case models.HostAuthKey:
		privateKey, err := s.decryptCredential(host, host.PrivateKeyEnc, fieldPrivateKey)
		if err != nil {
			return nil, err
		}
		if privateKey == "" {
			return nil, errs.Detail(ErrCredentials, "host %s has no private key | 主机 %s 没有私钥", host.ID, host.ID)
		}
		passphrase, err := s.decryptCredential(host, host.PassphraseEnc, fieldPassphrase)
		if err != nil {
			return nil, err
		}
		var signer ssh.Signer
		if passphrase != "" {
			signer, err = ssh.ParsePrivateKeyWithPassphrase([]byte(privateKey), []byte(passphrase))
		} else {
			signer, err = ssh.ParsePrivateKey([]byte(privateKey))
		}
		if err != nil {
			return nil, errs.WrapDetail(err, ErrCredentials, "parse private key for host %s | 解析主机 %s 的私钥失败",
				host.ID, host.ID)
		}
		return []ssh.AuthMethod{ssh.PublicKeys(signer)}, nil
	default:
		return nil, errs.Detail(ErrCredentials, "unsupported auth_type %q | 不支持的 auth_type %q",
			host.AuthType, host.AuthType)
	}
}

// HandleSSH upgrades an SSH terminal WebSocket and bridges it to a remote shell.
// HandleSSH 升级 SSH 终端 WebSocket 并桥接到远程 Shell。
func (s *Service) HandleSSH(c *router.Ctx) {
	if s == nil || c == nil {
		return
	}
	host, ok := s.websocketHost(c, models.HostProtocolSSH)
	if !ok {
		return
	}
	if err := s.beginSession(); err != nil {
		s.writeHTTPError(c, err)
		return
	}
	var upgradeOnce sync.Once
	finishUpgrade := func() {
		upgradeOnce.Do(s.finishUpgrade)
	}
	defer finishUpgrade()
	defer s.endSession()

	conn, err := websocket.Upgrade(c.Writer, c.Request, s.wsOptions())
	finishUpgrade()
	if err != nil {
		s.logWarn("SSH WebSocket upgrade failed | SSH WebSocket 升级失败",
			log.Str("host_id", host.ID),
			log.Err(err),
		)
		return
	}
	if s.isClosed() {
		_ = sendWSError(conn, wsCodeShutdown)
		_ = conn.Close(websocket.CloseGoingAway, shutdownCloseReason)
		return
	}

	authMethods, err := s.sshAuthMethods(host)
	if err != nil {
		s.logWarn("SSH credentials rejected | SSH 凭证被拒绝",
			log.Str("host_id", host.ID),
			log.Err(err),
		)
		_ = sendWSError(conn, websocketErrorCode(err))
		_ = conn.Close(websocket.ClosePolicyViolation, "credentials rejected | 凭证被拒绝")
		return
	}

	dialCtx, dialCancel := context.WithTimeout(c.Request.Context(), s.dialTimeout())
	defer dialCancel()
	address := net.JoinHostPort(host.Address, strconv.Itoa(host.Port))
	dialer := &net.Dialer{Timeout: s.dialTimeout()}
	rawConn, err := dialer.DialContext(dialCtx, "tcp", address)
	if err != nil {
		s.logWarn("SSH dial failed | SSH 拨号失败",
			log.Str("host_id", host.ID),
			log.Err(err),
		)
		_ = sendWSError(conn, wsCodeDialFailed)
		_ = conn.Close(websocket.CloseTryAgainLater, "dial failed | 拨号失败")
		return
	}
	defer func() { _ = rawConn.Close() }()

	clientConfig := &ssh.ClientConfig{
		User: host.Username,
		Auth: authMethods,
		HostKeyCallback: func(hostname string, remote net.Addr, key ssh.PublicKey) error {
			if s.knownHosts != nil {
				if err := s.knownHosts(hostname, remote, key); err != nil {
					return err
				}
			}
			return s.verifyHostKey(c.Request.Context(), host, key)
		},
		Timeout: s.dialTimeout(),
	}
	// Bound the SSH key exchange and authentication with the dial timeout, then
	// clear it so an idle interactive session is not killed by the TCP deadline.
	// 用拨号超时限制 SSH 密钥交换与认证，随后清除，避免空闲交互会话被 TCP 超时终止。
	if err := rawConn.SetDeadline(time.Now().Add(s.dialTimeout())); err != nil {
		_ = sendWSError(conn, wsCodeSSHFailed)
		_ = conn.Close(websocket.CloseInternalServerErr, "SSH handshake failed | SSH 握手失败")
		return
	}
	clientConn, channels, requests, err := ssh.NewClientConn(rawConn, address, clientConfig)
	if err == nil {
		_ = rawConn.SetDeadline(time.Time{})
	}
	if err != nil {
		code := websocketErrorCode(err)
		if code == wsCodeInternalError {
			code = wsCodeSSHFailed
		}
		s.logWarn("SSH handshake failed | SSH 握手失败",
			log.Str("host_id", host.ID),
			log.Str("code", code),
			log.Err(err),
		)
		_ = sendWSError(conn, code)
		_ = conn.Close(websocket.ClosePolicyViolation, "SSH handshake failed | SSH 握手失败")
		return
	}
	client := ssh.NewClient(clientConn, channels, requests)
	defer func() { _ = client.Close() }()

	// Update only the connection timestamp: never rewrite credentials or resurrect
	// a host deleted while the handshake was in flight.
	// 仅更新连接时间：绝不重写凭证，也不复活握手中被删除的主机。
	connectedAt := time.Now().UTC()
	host.LastConnectedAt = connectedAt
	s.hostMu.Lock()
	stateErr := s.store.UpdateHostLastConnected(c.Request.Context(), host.ID, connectedAt)
	s.hostMu.Unlock()
	if stateErr != nil {
		s.logWarn("persist SSH connection state failed | 保存 SSH 连接状态失败",
			log.Str("host_id", host.ID),
			log.Err(stateErr),
		)
	}

	session, err := client.NewSession()
	if err != nil {
		s.logWarn("SSH session creation failed | SSH 会话创建失败",
			log.Str("host_id", host.ID),
			log.Err(err),
		)
		_ = sendWSError(conn, wsCodeSSHFailed)
		_ = conn.Close(websocket.CloseInternalServerErr, "session failed | 会话失败")
		return
	}

	cols, rows := parseTerminalSize(c.Query("cols"), c.Query("rows"))
	if err := session.RequestPty("xterm-256color", rows, cols, sshTerminalModes); err != nil {
		_ = session.Close()
		s.logWarn("SSH pty request failed | SSH PTY 请求失败",
			log.Str("host_id", host.ID),
			log.Err(err),
		)
		_ = sendWSError(conn, wsCodePTYFailed)
		_ = conn.Close(websocket.CloseInternalServerErr, "pty failed | PTY 失败")
		return
	}
	stdin, err := session.StdinPipe()
	if err != nil {
		_ = session.Close()
		s.logWarn("SSH stdin pipe failed | SSH 标准输入管道失败",
			log.Str("host_id", host.ID),
			log.Err(err),
		)
		_ = sendWSError(conn, wsCodeSSHFailed)
		_ = conn.Close(websocket.CloseInternalServerErr, "session failed | 会话失败")
		return
	}

	activity := newActivityClock()
	output := &wsBinaryWriter{conn: conn, clock: activity}
	session.Stdout = output
	session.Stderr = output

	if err := session.Shell(); err != nil {
		_ = stdin.Close()
		_ = session.Close()
		s.logWarn("SSH shell request failed | SSH Shell 请求失败",
			log.Str("host_id", host.ID),
			log.Err(err),
		)
		_ = sendWSError(conn, wsCodeShellFailed)
		_ = conn.Close(websocket.CloseInternalServerErr, "shell failed | Shell 失败")
		return
	}
	if err := sendWSReady(conn, "ssh"); err != nil {
		_ = stdin.Close()
		_ = session.Close()
		return
	}
	activity.touch()

	var (
		finishOnce  sync.Once
		cleanupOnce sync.Once
		stopIdle    = func() {}
	)
	cleanup := func() {
		cleanupOnce.Do(func() {
			_ = stdin.Close()
			_ = session.Close()
			_ = client.Close()
			_ = rawConn.Close()
		})
	}
	finish := func(sendExit bool, exitCode int) {
		finishOnce.Do(func() {
			stopIdle()
			if sendExit {
				_ = sendWSExit(conn, exitCode)
			}
			cleanup()
			_ = conn.Close(websocket.CloseNormalClosure, "session ended | 会话结束")
		})
	}
	defer finish(false, 0)

	stopIdle = startIdleWatch(s.idleTimeout(), activity, func() {
		_ = sendWSError(conn, wsCodeIdleTimeout)
		finish(false, 0)
	})

	var readerWG sync.WaitGroup
	readerWG.Add(1)
	go func() {
		defer readerWG.Done()
		defer finish(false, 0)
		for {
			opcode, data, readErr := conn.ReadMessage()
			if readErr != nil {
				return
			}
			activity.touch()
			switch opcode {
			case websocket.BinaryMessage:
				if writeErr := writeAll(stdin, data); writeErr != nil {
					return
				}
			case websocket.TextMessage:
				resizeCols, resizeRows, resizeErr := parseResizeMessage(data)
				if resizeErr != nil {
					_ = sendWSError(conn, wsCodeInvalidMsg)
					continue
				}
				if resizeErr := session.WindowChange(resizeRows, resizeCols); resizeErr != nil {
					return
				}
			}
		}
	}()
	defer readerWG.Wait()

	waitErr := session.Wait()
	exitCode := 0
	if waitErr != nil {
		var exitErr *ssh.ExitError
		if errors.As(waitErr, &exitErr) {
			exitCode = exitErr.ExitStatus()
		} else {
			exitCode = 255
		}
	}
	finish(true, exitCode)
}

// wsBinaryWriter streams SSH output as binary WebSocket messages.
// wsBinaryWriter 把 SSH 输出作为二进制 WebSocket 消息发送。
type wsBinaryWriter struct {
	// conn is the terminal WebSocket. | conn 是终端 WebSocket。
	conn *websocket.Conn
	// clock records output activity for idle detection. | clock 记录输出活动用于空闲检测。
	clock *activityClock
}

// Write implements io.Writer.
// Write 实现 io.Writer。
func (w *wsBinaryWriter) Write(p []byte) (int, error) {
	if w == nil || w.conn == nil {
		return 0, io.ErrClosedPipe
	}
	if len(p) == 0 {
		return 0, nil
	}
	_ = w.conn.SetWriteDeadline(time.Now().Add(wsWriteTimeout))
	if err := w.conn.WriteMessage(websocket.BinaryMessage, p); err != nil {
		return 0, err
	}
	w.clock.touch()
	return len(p), nil
}
