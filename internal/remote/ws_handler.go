package remote

import (
	"errors"
	"net/http"

	"github.com/shibingli/ydx/errs"
	"github.com/shibingli/ydx/router"

	"github.com/shibingli/go-port-forward/internal/models"
)

// websocketHost loads the target host and enforces the expected protocol before upgrade.
// It writes an HTTP error and returns false when preflight fails.
// websocketHost 在升级前加载目标主机并强制期望协议。预检失败时写出 HTTP 错误并返回 false。
func (s *Service) websocketHost(c *router.Ctx, protocol models.HostProtocol) (*models.Host, bool) {
	if s == nil || c == nil || c.Request == nil || c.Writer == nil {
		return nil, false
	}
	host, err := s.GetHost(c.Request.Context(), c.Param("id"))
	if err != nil {
		s.writeHTTPError(c, err)
		return nil, false
	}
	if host.Protocol != protocol {
		s.writeHTTPError(c, errs.Detail(models.ErrHostProtocol,
			"host %s uses %s, want %s | 主机 %s 使用 %s，需要 %s",
			host.ID, host.Protocol, protocol, host.ID, host.Protocol, protocol))
		return nil, false
	}
	return host, true
}

// writeHTTPError maps a service error to a stable HTTP status and plain-text body.
// writeHTTPError 把服务错误映射为稳定 HTTP 状态与纯文本正文。
func (s *Service) writeHTTPError(c *router.Ctx, err error) {
	if c == nil || c.Writer == nil {
		return
	}
	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, models.ErrHostNotFound):
		status = http.StatusNotFound
	case errors.Is(err, models.ErrHostProtocol):
		status = http.StatusBadRequest
	case errors.Is(err, ErrSessionLimit), errors.Is(err, ErrClosed):
		status = http.StatusServiceUnavailable
	}
	http.Error(c.Writer, err.Error(), status)
}

// isClosed reports whether shutdown has started.
// isClosed 报告关闭是否已开始。
func (s *Service) isClosed() bool {
	if s == nil {
		return true
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.closed
}

// websocketErrorCode maps service errors to stable client-facing codes.
// websocketErrorCode 把服务错误映射为稳定客户端错误码。
func websocketErrorCode(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, models.ErrHostNotFound):
		return wsCodeNotFound
	case errors.Is(err, models.ErrHostProtocol):
		return wsCodeProtocol
	case errors.Is(err, ErrSessionLimit):
		return wsCodeSessionLimit
	case errors.Is(err, ErrClosed):
		return wsCodeShutdown
	case errors.Is(err, ErrCredentials):
		return wsCodeCredentials
	case errors.Is(err, ErrHostKeyMismatch):
		return wsCodeHostKey
	case errors.Is(err, ErrHostKeyMissing):
		return wsCodeHostKey
	case errors.Is(err, ErrDial):
		return wsCodeDialFailed
	case errors.Is(err, ErrVNC):
		return wsCodeVNCFailed
	case errors.Is(err, ErrIdleTimeout):
		return wsCodeIdleTimeout
	case errors.Is(err, ErrInvalidMessage):
		return wsCodeInvalidMsg
	case errors.Is(err, ErrSSH):
		return wsCodeSSHFailed
	default:
		return wsCodeInternalError
	}
}
