package forward

import (
	"github.com/shibingli/ydx/errs"

	"github.com/shibingli/go-port-forward/internal/models"
)

// Forwarder lifecycle errors.
// 转发器生命周期错误。
var (
	// ErrStart indicates a forwarder failed to bind or resolve. | ErrStart 表示转发器绑定或解析失败。
	ErrStart = errs.New("start forwarder failed | 启动转发器失败")
	// ErrClosed indicates the manager is shutting down. | ErrClosed 表示管理器正在关闭。
	ErrClosed = errs.New("forward manager is closed | 转发管理器已关闭")
	// ErrDial indicates every outbound dial attempt failed. | ErrDial 表示所有出站拨号尝试均失败。
	ErrDial = errs.New("dial upstream failed | 拨号上游失败")
	// ErrInvalidRule is the domain validation sentinel. | ErrInvalidRule 是领域校验哨兵。
	ErrInvalidRule = models.ErrValidation
	// ErrPortConflict is the domain listen-conflict sentinel. | ErrPortConflict 是领域监听冲突哨兵。
	ErrPortConflict = models.ErrPortConflict
	// ErrRuleNotFound is the domain not-found sentinel. | ErrRuleNotFound 是领域未找到哨兵。
	ErrRuleNotFound = models.ErrRuleNotFound
	// ErrNotHTTPS indicates a TLS operation on a non-HTTPS rule. | ErrNotHTTPS 表示对非 HTTPS 规则执行 TLS 操作。
	ErrNotHTTPS = errs.New("rule is not a running HTTPS listener | 规则不是运行中的 HTTPS 监听器")
)
