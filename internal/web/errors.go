package web

import (
	"context"
	"errors"
	"net/http"

	"github.com/shibingli/ydx/errs"
	"github.com/shibingli/ydx/log"
	"github.com/shibingli/ydx/middleware/requestid"
	"github.com/shibingli/ydx/router"

	"github.com/shibingli/go-port-forward/internal/access"
	"github.com/shibingli/go-port-forward/internal/forward"
	"github.com/shibingli/go-port-forward/internal/models"
	"github.com/shibingli/go-port-forward/internal/remote"
	"github.com/shibingli/go-port-forward/internal/storage"
	"github.com/shibingli/go-port-forward/internal/wsl"
)

// Stable API error codes.
// 稳定的 API 错误码。
const (
	// CodeOK indicates success. | CodeOK 表示成功。
	CodeOK = "ok"
	// CodeInvalidArgument indicates invalid input. | CodeInvalidArgument 表示输入无效。
	CodeInvalidArgument = "invalid_argument"
	// CodeNotFound indicates a missing object. | CodeNotFound 表示对象不存在。
	CodeNotFound = "not_found"
	// CodeConflict indicates a conflicting resource. | CodeConflict 表示资源冲突。
	CodeConflict = "conflict"
	// CodeNotSupported indicates an unsupported capability. | CodeNotSupported 表示能力不受支持。
	CodeNotSupported = "not_supported"
	// CodeUnauthorized indicates failed authentication. | CodeUnauthorized 表示认证失败。
	CodeUnauthorized = "unauthorized"
	// CodeForbidden indicates a rejected cross-origin or policy request. | CodeForbidden 表示被拒绝的跨源或策略请求。
	CodeForbidden = "forbidden"
	// CodeInvalidHost indicates an unaccepted Host header. | CodeInvalidHost 表示不被接受的 Host 头。
	CodeInvalidHost = "invalid_host"
	// CodeStorageCorrupt indicates security-critical stored data cannot be decoded.
	// CodeStorageCorrupt 表示安全关键存储数据无法解码。
	CodeStorageCorrupt = "storage_corrupt"
	// CodeUnavailable indicates a closing or unavailable service. | CodeUnavailable 表示服务关闭或不可用。
	CodeUnavailable = "unavailable"
	// CodeInternal indicates an unexpected server error. | CodeInternal 表示意外服务器错误。
	CodeInternal = "internal"
)

// Envelope is the stable API response envelope.
// Envelope 是稳定的 API 响应信封。
type Envelope[T any] struct {
	// Data is the response payload. | Data 是响应载荷。
	Data T `json:"data,omitempty"`
	// Code is the stable ASCII error/success code. | Code 是稳定的 ASCII 错误/成功码。
	Code string `json:"code,omitempty"`
	// Message is a bilingual human-readable message. | Message 是双语用户可读消息。
	Message string `json:"message,omitempty"`
	// RequestID is the propagated request identifier. | RequestID 是透传的请求标识。
	RequestID string `json:"request_id,omitempty"`
	// TraceID is the distributed trace identifier. | TraceID 是分布式追踪标识。
	TraceID string `json:"trace_id,omitempty"`
	// Success reports business success. | Success 表示业务成功。
	Success bool `json:"success"`
	// Retryable reports whether the client may retry. | Retryable 表示客户端是否可重试。
	Retryable bool `json:"retryable"`
}

// writeOK writes a success envelope.
// writeOK 写出成功信封。
func writeOK[T any](c *router.Ctx, status int, data T, message string) {
	_ = c.JSON(status, Envelope[T]{
		Success:   true,
		Code:      CodeOK,
		Message:   message,
		Data:      data,
		RequestID: requestid.FromContext(c),
	})
}

// writeError writes an error envelope.
// writeError 写出错误信封。
func writeError(c *router.Ctx, status int, code, message string, retryable bool) {
	_ = c.JSON(status, Envelope[any]{
		Success:   false,
		Code:      code,
		Message:   message,
		RequestID: requestid.FromContext(c),
		Retryable: retryable,
	})
}

// writeAPIError maps domain errors to stable HTTP responses.
// writeAPIError 把领域错误映射为稳定的 HTTP 响应。
func (s *Server) writeAPIError(c *router.Ctx, err error) {
	var maxBytesError *http.MaxBytesError
	switch {
	case err == nil:
		return
	case errors.As(err, &maxBytesError):
		writeError(c, http.StatusRequestEntityTooLarge, CodeInvalidArgument, "request body is too large | 请求体过大", false)
	case errors.Is(err, models.ErrValidation), errors.Is(err, models.ErrInvalidAccessRule), errors.Is(err, models.ErrInvalidID), errors.Is(err, models.ErrLoop),
		errors.Is(err, models.ErrInvalidHost), errors.Is(err, models.ErrInvalidHostGroup), errors.Is(err, models.ErrHostProtocol),
		errors.Is(err, forward.ErrNotHTTPS), errors.Is(err, forward.ErrCertificate), errors.Is(err, ErrDecodeBody),
		errors.Is(err, access.ErrGeoData), errors.Is(err, models.ErrGeoUnavailable):
		writeError(c, http.StatusBadRequest, CodeInvalidArgument, err.Error(), false)
	case errors.Is(err, models.ErrRuleNotFound), errors.Is(err, access.ErrRuleNotFound),
		errors.Is(err, models.ErrHostNotFound), errors.Is(err, models.ErrHostGroupNotFound):
		writeError(c, http.StatusNotFound, CodeNotFound, err.Error(), false)
	case errors.Is(err, models.ErrPortConflict), errors.Is(err, models.ErrHostGroupNotEmpty), errors.Is(err, remote.ErrHostConflict):
		writeError(c, http.StatusConflict, CodeConflict, err.Error(), false)
	case errors.Is(err, storage.ErrCorruptAccessRule):
		// Access rules are a security boundary; never pretend they are absent.
		// 访问规则是安全边界，绝不能把它们当作不存在。
		if s.logger != nil {
			s.logger.Error("security-critical access rules are corrupt | 安全关键访问规则已损坏", log.Err(err))
		}
		writeError(c, http.StatusServiceUnavailable, CodeStorageCorrupt, err.Error(), false)
	case errors.Is(err, wsl.ErrNotSupported):
		writeError(c, http.StatusNotImplemented, CodeNotSupported, err.Error(), false)
	case errors.Is(err, wsl.ErrInvalidDistro):
		writeError(c, http.StatusBadRequest, CodeInvalidArgument, err.Error(), false)
	case errors.Is(err, wsl.ErrCommand), errors.Is(err, wsl.ErrParse), errors.Is(err, ErrFirewallSync):
		writeError(c, http.StatusBadGateway, CodeUnavailable, err.Error(), true)
	case errors.Is(err, forward.ErrClosed), errors.Is(err, storage.ErrClosed):
		writeError(c, http.StatusServiceUnavailable, CodeUnavailable, err.Error(), true)
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		writeError(c, http.StatusRequestTimeout, CodeUnavailable, "request timeout | 请求超时", true)
	default:
		if s.logger != nil {
			s.logger.Error("API request failed | API 请求失败", log.Err(err))
		}
		writeError(c, http.StatusInternalServerError, CodeInternal, "internal server error | 内部服务器错误", false)
	}
}

// ErrDecodeBody indicates an invalid JSON request body.
// ErrDecodeBody 表示 JSON 请求体无效。
var ErrDecodeBody = errs.New("invalid request body | 请求体无效")

// ErrFirewallSync indicates that a rule was applied but its firewall change failed.
// ErrFirewallSync 表示规则已应用，但防火墙变更失败。
var ErrFirewallSync = errs.New("firewall synchronization failed | 防火墙同步失败")
