package remote

import (
	"bytes"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/shibingli/ydx/json"
	"github.com/shibingli/ydx/websocket"

	"github.com/shibingli/go-port-forward/internal/config"
)

// TestWebSocketMessageJSON verifies the exact control envelopes.
// TestWebSocketMessageJSON 验证控制消息的确切 JSON 结构。
func TestWebSocketMessageJSON(t *testing.T) {
	cases := []struct {
		name  string
		value any
		want  string
	}{
		{name: "ready", value: readyMessage{Type: wsTypeReady, Protocol: "ssh"}, want: `{"type":"ready","protocol":"ssh"}`},
		{name: "exit", value: exitMessage{Type: wsTypeExit, Code: 0}, want: `{"type":"exit","code":0}`},
		{name: "error", value: errorMessage{Type: wsTypeError, Code: wsCodeIdleTimeout}, want: `{"type":"error","code":"idle_timeout"}`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			data, err := json.Marshal(tc.value)
			if err != nil {
				t.Fatalf("Marshal: %v", err)
			}
			if string(data) != tc.want {
				t.Fatalf("Marshal = %s, want %s", data, tc.want)
			}
		})
	}
}

// TestParseResizeMessage verifies decoding, defaults, clamping, and rejection.
// TestParseResizeMessage 验证解码、默认值、夹取与拒绝。
func TestParseResizeMessage(t *testing.T) {
	cols, rows, err := parseResizeMessage([]byte(`{"type":"resize","cols":80,"rows":24}`))
	if err != nil || cols != 80 || rows != 24 {
		t.Fatalf("parse(80x24) = %d,%d,%v", cols, rows, err)
	}
	cols, rows, err = parseResizeMessage([]byte(`{"type":"resize"}`))
	if err != nil || cols != defaultTerminalCols || rows != defaultTerminalRows {
		t.Fatalf("parse(default) = %d,%d,%v", cols, rows, err)
	}
	cols, rows, err = parseResizeMessage([]byte(`{"type":"resize","cols":-4,"rows":9999}`))
	if err != nil || cols != minTerminalCols || rows != maxTerminalRows {
		t.Fatalf("parse(clamp) = %d,%d,%v", cols, rows, err)
	}
	cols, rows, err = parseResizeMessage([]byte(`{"type":"resize","cols":9999,"rows":-4}`))
	if err != nil || cols != maxTerminalCols || rows != minTerminalRows {
		t.Fatalf("parse(clamp high cols) = %d,%d,%v", cols, rows, err)
	}
	if _, _, err := parseResizeMessage([]byte(`{"type":"resize"`)); !errors.Is(err, ErrInvalidMessage) {
		t.Fatalf("malformed JSON error = %v, want ErrInvalidMessage", err)
	}
	if _, _, err := parseResizeMessage([]byte(`{"type":"unknown"}`)); !errors.Is(err, ErrInvalidMessage) {
		t.Fatalf("unsupported type error = %v, want ErrInvalidMessage", err)
	}
	oversized := bytes.Repeat([]byte{' '}, maxResizeMessageBytes+1)
	if _, _, err := parseResizeMessage(oversized); !errors.Is(err, ErrInvalidMessage) {
		t.Fatalf("oversized frame error = %v, want ErrInvalidMessage", err)
	}
}

// TestParseTerminalSize verifies query parsing and bounds.
// TestParseTerminalSize 验证查询解析与边界。
func TestParseTerminalSize(t *testing.T) {
	cases := []struct {
		colsText, rowsText string
		wantCols, wantRows int
	}{
		{"", "", defaultTerminalCols, defaultTerminalRows},
		{"80", "24", 80, 24},
		{"1", "999", minTerminalCols, maxTerminalRows},
		{"999", "1", maxTerminalCols, minTerminalRows},
		{"abc", "80", defaultTerminalCols, 80},
	}
	for _, tc := range cases {
		cols, rows := parseTerminalSize(tc.colsText, tc.rowsText)
		if cols != tc.wantCols || rows != tc.wantRows {
			t.Fatalf("parseTerminalSize(%q,%q) = %d,%d, want %d,%d",
				tc.colsText, tc.rowsText, cols, rows, tc.wantCols, tc.wantRows)
		}
	}
}

// TestWSMessageSizeLimit verifies the upgrade carries the configured max message size.
// TestWSMessageSizeLimit 验证升级参数携带配置的消息大小上限。
func TestWSMessageSizeLimit(t *testing.T) {
	service := &Service{cfg: config.RemoteConfig{MaxMessageBytes: 4096}}
	options := service.wsOptions()
	if options.ReadBufferSize != 32<<10 || options.WriteBufferSize != 32<<10 {
		t.Fatalf("buffer sizes = %d/%d, want 32 KiB", options.ReadBufferSize, options.WriteBufferSize)
	}
	if options.HandshakeTimeout != 10*time.Second {
		t.Fatalf("HandshakeTimeout = %v, want 10s", options.HandshakeTimeout)
	}
	if options.MaxMessageSize != 4096 {
		t.Fatalf("MaxMessageSize = %d, want 4096", options.MaxMessageSize)
	}
	if options.Tracker == nil {
		t.Fatal("Tracker is nil | Tracker 为空")
	}
	if options.CheckOrigin != nil {
		t.Fatal("CheckOrigin must stay nil for the same-origin default | CheckOrigin 必须保持 nil 以使用同源默认")
	}
}

// TestNormalizeRemoteConfig verifies safe defaults for zero and negative limits.
// TestNormalizeRemoteConfig 验证零值与负数限制的安全默认值。
func TestNormalizeRemoteConfig(t *testing.T) {
	cfg := normalizeRemoteConfig(config.RemoteConfig{})
	if cfg.MaxSessions != defaultMaxSessions ||
		cfg.IdleTimeoutSeconds != int(defaultIdleTimeout/time.Second) ||
		cfg.DialTimeoutSeconds != int(defaultDialTimeout/time.Second) ||
		cfg.MaxMessageBytes != defaultMaxMessageBytes {
		t.Fatalf("normalized defaults = %+v", cfg)
	}
	negative := normalizeRemoteConfig(config.RemoteConfig{
		MaxSessions:        -1,
		IdleTimeoutSeconds: -1,
		DialTimeoutSeconds: -1,
		MaxMessageBytes:    -1,
	})
	if negative != cfg {
		t.Fatalf("negative config = %+v, want %+v", negative, cfg)
	}
}

// TestIdleWatch verifies idle callbacks fire once and stopping prevents them.
// TestIdleWatch 验证空闲回调触发一次，停止后不再触发。
func TestIdleWatch(t *testing.T) {
	clock := newActivityClock()
	fired := make(chan struct{}, 1)
	stop := startIdleWatch(120*time.Millisecond, clock, func() {
		fired <- struct{}{}
	})
	select {
	case <-fired:
	case <-time.After(2 * time.Second):
		stop()
		t.Fatal("idle callback did not fire | 空闲回调未触发")
	}
	stop()

	quietClock := newActivityClock()
	quiet := make(chan struct{}, 1)
	quietStop := startIdleWatch(80*time.Millisecond, quietClock, func() {
		quiet <- struct{}{}
	})
	quietStop()
	select {
	case <-quiet:
		t.Fatal("idle callback fired after stop | 停止后空闲回调仍触发")
	case <-time.After(250 * time.Millisecond):
	}
}

// TestWebSocketErrorCodesAreStable documents the client-facing code strings.
// TestWebSocketErrorCodesAreStable 记录客户端错误码字符串。
func TestWebSocketErrorCodesAreStable(t *testing.T) {
	codes := []string{
		wsCodeNotFound, wsCodeProtocol, wsCodeSessionLimit, wsCodeShutdown,
		wsCodeCredentials, wsCodeDialFailed, wsCodeHostKey, wsCodeSSHFailed,
		wsCodePTYFailed, wsCodeShellFailed, wsCodeIdleTimeout, wsCodeInvalidMsg,
		wsCodeVNCFailed, wsCodeInternalError,
	}
	seen := make(map[string]bool, len(codes))
	for _, code := range codes {
		if strings.TrimSpace(code) == "" {
			t.Fatal("empty error code | 空错误码")
		}
		if seen[code] {
			t.Fatalf("duplicate error code %q", code)
		}
		seen[code] = true
	}
	if websocket.TextMessage != 1 || websocket.BinaryMessage != 2 {
		t.Fatal("unexpected WebSocket opcode values | WebSocket 操作码值异常")
	}
}
