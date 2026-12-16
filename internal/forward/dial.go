package forward

import (
	"context"
	"errors"
	"net"
	"time"

	"github.com/shibingli/ydx/errs"
)

// dialConfig is the outbound dial policy shared by TCP and UDP.
// dialConfig 是 TCP 与 UDP 共享的出站拨号策略。
type dialConfig struct {
	// timeout is the per-attempt dial timeout. | timeout 是单次拨号超时。
	timeout time.Duration
	// retries is the maximum number of attempts. | retries 是最大尝试次数。
	retries int
}

// dialTCP opens a TCP connection with bounded exponential backoff.
// dialTCP 以有界指数退避打开 TCP 连接。
func dialTCP(ctx context.Context, target string, cfg dialConfig) (net.Conn, error) {
	if cfg.retries < 1 {
		cfg.retries = 1
	}
	var lastErr error
	backoff := 250 * time.Millisecond
	for attempt := 1; attempt <= cfg.retries; attempt++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		dialer := &net.Dialer{Timeout: cfg.timeout, KeepAlive: 30 * time.Second}
		conn, err := dialer.DialContext(ctx, "tcp", target)
		if err == nil {
			return conn, nil
		}
		lastErr = err
		if attempt == cfg.retries {
			break
		}
		// Wait for the backoff window, but let shutdown cancel it immediately. | 等待退避窗口，但允许关闭立即取消。
		timer := time.NewTimer(backoff)
		select {
		case <-ctx.Done():
			timer.Stop()
			return nil, ctx.Err()
		case <-timer.C:
		}
		backoff *= 2
		if backoff > 5*time.Second {
			backoff = 5 * time.Second
		}
	}
	return nil, errs.WrapDetail(lastErr, ErrDial, "target %s | 目标 %s", target, target)
}

// isClosedError reports whether err is a closed-socket error.
// isClosedError 报告 err 是否为已关闭套接字错误。
func isClosedError(err error) bool {
	return errors.Is(err, net.ErrClosed)
}
