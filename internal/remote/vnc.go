package remote

import (
	"context"
	"net"
	"strconv"
	"sync"
	"time"

	"github.com/shibingli/ydx/log"
	"github.com/shibingli/ydx/router"
	"github.com/shibingli/ydx/websocket"

	"github.com/shibingli/go-port-forward/internal/models"
)

// vncReadBufferSize is the per-read buffer for the VNC target stream.
// vncReadBufferSize 是 VNC 目标流的单次读取缓冲大小。
const vncReadBufferSize = 32 << 10

// HandleVNC upgrades a VNC WebSocket and bridges binary frames to the target
// TCP stream without any protocol rewriting. Passwords stay in the vnc-rs WASM client.
// HandleVNC 升级 VNC WebSocket，并把二进制帧原样桥接到目标 TCP 流，绝不做协议改写。
// 密码始终由 vnc-rs WASM 客户端处理。
func (s *Service) HandleVNC(c *router.Ctx) {
	if s == nil || c == nil {
		return
	}
	host, ok := s.websocketHost(c, models.HostProtocolVNC)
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

	options := s.wsOptions()
	// The bundled vnc-rs WASM client offers this subprotocol; selecting it keeps
	// the browser handshake compatible while clients that do not offer it still work.
	// 内置 vnc-rs WASM 客户端会提议该子协议；选择它可保持浏览器握手兼容，同时不影响不提议该子协议的客户端。
	options.Subprotocols = []string{"icon-remote-vnc.v1"}
	conn, err := websocket.Upgrade(c.Writer, c.Request, options)
	finishUpgrade()
	if err != nil {
		s.logWarn("VNC WebSocket upgrade failed | VNC WebSocket 升级失败",
			log.Str("host_id", host.ID),
			log.Err(err),
		)
		return
	}
	if s.isClosed() {
		_ = conn.Close(websocket.CloseGoingAway, shutdownCloseReason)
		return
	}

	dialCtx, dialCancel := context.WithTimeout(c.Request.Context(), s.dialTimeout())
	defer dialCancel()
	address := net.JoinHostPort(host.Address, strconv.Itoa(host.Port))
	dialer := &net.Dialer{Timeout: s.dialTimeout()}
	target, err := dialer.DialContext(dialCtx, "tcp", address)
	if err != nil {
		s.logWarn("VNC dial failed | VNC 拨号失败",
			log.Str("host_id", host.ID),
			log.Err(err),
		)
		_ = conn.Close(websocket.CloseTryAgainLater, "dial failed | 拨号失败")
		return
	}
	// Update only the timestamp; never rewrite credentials or resurrect a deleted host.
	// 仅更新时间戳；绝不重写凭证或复活已删除主机。
	connectedAt := time.Now().UTC()
	host.LastConnectedAt = connectedAt
	s.hostMu.Lock()
	stateErr := s.store.UpdateHostLastConnected(c.Request.Context(), host.ID, connectedAt)
	s.hostMu.Unlock()
	if stateErr != nil {
		s.logWarn("persist VNC connection state failed | 保存 VNC 连接状态失败",
			log.Str("host_id", host.ID),
			log.Err(stateErr),
		)
	}

	activity := newActivityClock()
	var (
		finishOnce  sync.Once
		cleanupOnce sync.Once
		stopIdle    = func() {}
	)
	cleanup := func() {
		cleanupOnce.Do(func() {
			_ = target.Close()
			_ = conn.Close(websocket.CloseNormalClosure, "session ended | 会话结束")
		})
	}
	finish := func() {
		finishOnce.Do(func() {
			stopIdle()
			cleanup()
		})
	}
	defer finish()
	stopIdle = startIdleWatch(s.idleTimeout(), activity, finish)

	var readerWG sync.WaitGroup
	readerWG.Add(1)
	go func() {
		defer readerWG.Done()
		defer finish()
		for {
			opcode, data, readErr := conn.ReadMessage()
			if readErr != nil {
				return
			}
			activity.touch()
			if opcode != websocket.BinaryMessage || len(data) == 0 {
				continue
			}
			_ = target.SetWriteDeadline(time.Now().Add(wsWriteTimeout))
			if writeErr := writeAll(target, data); writeErr != nil {
				return
			}
		}
	}()
	defer readerWG.Wait()

	buffer := make([]byte, vncReadBufferSize)
	for {
		n, readErr := target.Read(buffer)
		if n > 0 {
			_ = conn.SetWriteDeadline(time.Now().Add(wsWriteTimeout))
			if writeErr := conn.WriteMessage(websocket.BinaryMessage, buffer[:n]); writeErr != nil {
				finish()
				return
			}
			activity.touch()
		}
		if readErr != nil {
			finish()
			return
		}
	}
}
