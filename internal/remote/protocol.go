package remote

import (
	"io"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/shibingli/ydx/errs"
	"github.com/shibingli/ydx/json"
	"github.com/shibingli/ydx/websocket"
)

// WebSocket control message types shared with the terminal front end.
// WebSocket 控制消息类型，与终端前端共享。
const (
	// wsTypeReady announces an established SSH terminal. | wsTypeReady 宣告 SSH 终端已建立。
	wsTypeReady = "ready"
	// wsTypeExit announces that the remote shell exited. | wsTypeExit 宣告远程 Shell 已退出。
	wsTypeExit = "exit"
	// wsTypeError reports a stable session error code. | wsTypeError 报告稳定的会话错误码。
	wsTypeError = "error"
	// wsTypeResize carries a terminal resize request. | wsTypeResize 携带终端尺寸调整请求。
	wsTypeResize = "resize"
)

// Stable WebSocket error codes surfaced to the front end.
// 面向前端展示的稳定 WebSocket 错误码。
const (
	wsCodeNotFound      = "not_found"
	wsCodeProtocol      = "protocol"
	wsCodeSessionLimit  = "session_limit"
	wsCodeShutdown      = "shutdown"
	wsCodeCredentials   = "credentials"
	wsCodeDialFailed    = "dial_failed"
	wsCodeHostKey       = "host_key_mismatch"
	wsCodeSSHFailed     = "ssh_failed"
	wsCodePTYFailed     = "pty_failed"
	wsCodeShellFailed   = "shell_failed"
	wsCodeIdleTimeout   = "idle_timeout"
	wsCodeInvalidMsg    = "invalid_message"
	wsCodeVNCFailed     = "vnc_failed"
	wsCodeInternalError = "internal_error"
)

// Terminal size bounds and defaults. | 终端尺寸边界与默认值。
const (
	defaultTerminalCols = 120
	defaultTerminalRows = 40
	minTerminalCols     = 20
	maxTerminalCols     = 500
	minTerminalRows     = 5
	maxTerminalRows     = 300
	// maxResizeMessageBytes bounds terminal control text frames. | maxResizeMessageBytes 限制终端控制文本帧。
	maxResizeMessageBytes = 256
	// wsWriteTimeout bounds one WebSocket or target write so stalled peers cannot leak sessions.
	// wsWriteTimeout 限制单次 WebSocket 或目标写入，避免停滞对端造成会话泄漏。
	wsWriteTimeout = 30 * time.Second
)

// resizeMessage is the client terminal resize envelope.
// resizeMessage 是客户端终端尺寸调整消息。
type resizeMessage struct {
	// Type must be "resize". | Type 必须为 "resize"。
	Type string `json:"type"`
	// Cols is the requested column count; nil keeps the default. | Cols 是请求的列数；nil 表示保持默认。
	Cols *int `json:"cols"`
	// Rows is the requested row count; nil keeps the default. | Rows 是请求的行数；nil 表示保持默认。
	Rows *int `json:"rows"`
}

// readyMessage is the server terminal readiness envelope.
// readyMessage 是服务端终端就绪消息。
type readyMessage struct {
	// Type is always "ready". | Type 恒为 "ready"。
	Type string `json:"type"`
	// Protocol identifies the terminal protocol. | Protocol 标识终端协议。
	Protocol string `json:"protocol"`
}

// exitMessage reports the remote shell exit status.
// exitMessage 报告远程 Shell 退出状态。
type exitMessage struct {
	// Type is always "exit". | Type 恒为 "exit"。
	Type string `json:"type"`
	// Code is the shell exit code. | Code 是 Shell 退出码。
	Code int `json:"code"`
}

// errorMessage reports a stable error code.
// errorMessage 报告稳定错误码。
type errorMessage struct {
	// Type is always "error". | Type 恒为 "error"。
	Type string `json:"type"`
	// Code is the stable machine-readable error code. | Code 是稳定机器可读错误码。
	Code string `json:"code"`
}

// parseResizeMessage parses and clamps a resize text frame.
// parseResizeMessage 解析并夹取 resize 文本帧。
func parseResizeMessage(data []byte) (cols, rows int, err error) {
	if len(data) > maxResizeMessageBytes {
		return 0, 0, errs.Detail(ErrInvalidMessage, "resize frame exceeds %d bytes | resize 帧超过 %d 字节",
			maxResizeMessageBytes, maxResizeMessageBytes)
	}
	var message resizeMessage
	if err := json.Unmarshal(data, &message); err != nil {
		return 0, 0, errs.WrapDetail(err, ErrInvalidMessage, "decode resize frame | 解码 resize 帧失败")
	}
	if message.Type != wsTypeResize {
		return 0, 0, errs.Detail(ErrInvalidMessage, "unsupported message type %q | 不支持的消息类型 %q",
			message.Type, message.Type)
	}
	cols = defaultTerminalCols
	if message.Cols != nil {
		cols = *message.Cols
	}
	rows = defaultTerminalRows
	if message.Rows != nil {
		rows = *message.Rows
	}
	return clampTerminalCols(cols), clampTerminalRows(rows), nil
}

// parseTerminalSize parses initial cols/rows query values and clamps them.
// Invalid or missing values fall back to the defaults.
// parseTerminalSize 解析并夹取初始 cols/rows 查询值。非法或缺失值回退到默认值。
func parseTerminalSize(colsText, rowsText string) (cols, rows int) {
	cols = defaultTerminalCols
	if parsed, err := strconv.Atoi(colsText); err == nil {
		cols = parsed
	}
	rows = defaultTerminalRows
	if parsed, err := strconv.Atoi(rowsText); err == nil {
		rows = parsed
	}
	return clampTerminalCols(cols), clampTerminalRows(rows)
}

// clampTerminalCols bounds terminal columns.
// clampTerminalCols 夹取终端列数。
func clampTerminalCols(cols int) int {
	if cols < minTerminalCols {
		return minTerminalCols
	}
	if cols > maxTerminalCols {
		return maxTerminalCols
	}
	return cols
}

// clampTerminalRows bounds terminal rows.
// clampTerminalRows 夹取终端行数。
func clampTerminalRows(rows int) int {
	if rows < minTerminalRows {
		return minTerminalRows
	}
	if rows > maxTerminalRows {
		return maxTerminalRows
	}
	return rows
}

// wsOptions returns the required upgrade parameters, including the message size cap.
// wsOptions 返回要求的升级参数，包括消息大小上限。
func (s *Service) wsOptions() websocket.Options {
	return websocket.Options{
		ReadBufferSize:   32 << 10,
		WriteBufferSize:  32 << 10,
		HandshakeTimeout: 10 * time.Second,
		MaxMessageSize:   s.cfg.MaxMessageBytes,
		Tracker:          s.conns,
	}
}

// sendWSJSON marshals and writes one text message with a write deadline.
// sendWSJSON 序列化并写出单条文本消息，附带写超时。
func sendWSJSON(conn *websocket.Conn, value any) error {
	if conn == nil {
		return errs.Detail(ErrInvalidMessage, "connection is nil | 连接为空")
	}
	data, err := json.Marshal(value)
	if err != nil {
		return errs.WrapDetail(err, ErrInvalidMessage, "marshal message | 序列化消息失败")
	}
	_ = conn.SetWriteDeadline(time.Now().Add(wsWriteTimeout))
	if err := conn.WriteMessage(websocket.TextMessage, data); err != nil {
		return errs.WrapDetail(err, ErrInvalidMessage, "write message | 写入消息失败")
	}
	return nil
}

// sendWSReady announces a ready SSH terminal.
// sendWSReady 宣告 SSH 终端就绪。
func sendWSReady(conn *websocket.Conn, protocol string) error {
	return sendWSJSON(conn, readyMessage{Type: wsTypeReady, Protocol: protocol})
}

// sendWSExit reports the remote shell exit code.
// sendWSExit 报告远程 Shell 退出码。
func sendWSExit(conn *websocket.Conn, code int) error {
	return sendWSJSON(conn, exitMessage{Type: wsTypeExit, Code: code})
}

// sendWSError reports a stable error code without leaking details.
// sendWSError 报告稳定错误码，不泄露细节。
func sendWSError(conn *websocket.Conn, code string) error {
	return sendWSJSON(conn, errorMessage{Type: wsTypeError, Code: code})
}

// activityClock records the last terminal or bridge activity.
// activityClock 记录最近一次终端或桥接活动。
type activityClock struct {
	// last stores Unix nanoseconds of the last activity. | last 保存最近活动的 Unix 纳秒。
	last atomic.Int64
}

// newActivityClock starts an idle clock at the current time.
// newActivityClock 以当前时间启动空闲时钟。
func newActivityClock() *activityClock {
	clock := &activityClock{}
	clock.touch()
	return clock
}

// touch marks activity now.
// touch 标记当前活动。
func (c *activityClock) touch() {
	if c != nil {
		c.last.Store(time.Now().UnixNano())
	}
}

// idleFor reports how long the clock has been idle.
// idleFor 报告时钟已空闲多久。
func (c *activityClock) idleFor() time.Duration {
	if c == nil {
		return 0
	}
	return time.Since(time.Unix(0, c.last.Load()))
}

// startIdleWatch invokes onIdle once when no activity occurs within idle.
// It returns an idempotent stop function.
// startIdleWatch 在 idle 内无活动时调用一次 onIdle，返回幂等停止函数。
func startIdleWatch(idle time.Duration, clock *activityClock, onIdle func()) (stop func()) {
	if idle <= 0 || clock == nil || onIdle == nil {
		return func() {}
	}
	interval := idle / 4
	if interval > 5*time.Second {
		interval = 5 * time.Second
	}
	if interval < 100*time.Millisecond {
		interval = 100 * time.Millisecond
	}
	done := make(chan struct{})
	var once sync.Once
	go func() {
		ticker := time.NewTicker(interval)
		defer ticker.Stop()
		for {
			select {
			case <-done:
				return
			case <-ticker.C:
				if clock.idleFor() >= idle {
					onIdle()
					return
				}
			}
		}
	}()
	return func() {
		once.Do(func() {
			close(done)
		})
	}
}

// writeAll writes p completely or returns the error that stopped it.
// writeAll 完整写出 p，或返回中断写入的错误。
func writeAll(w io.Writer, p []byte) error {
	for len(p) > 0 {
		n, err := w.Write(p)
		if n > 0 {
			p = p[n:]
		}
		if err != nil {
			return err
		}
		if n == 0 {
			return io.ErrShortWrite
		}
	}
	return nil
}
