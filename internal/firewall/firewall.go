// Package firewall manages host firewall allow rules for forwarding ports.
// It never builds shell command strings: every argument is passed as an argv entry.
// Package firewall 管理转发端口的主机防火墙放行规则。
// 它从不拼接 shell 命令：所有参数都以 argv 条目传递。
package firewall

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/shibingli/ydx/errs"

	"github.com/shibingli/go-port-forward/internal/models"
)

// Firewall errors.
// 防火墙错误。
var (
	// ErrCommand indicates an external firewall command failed. | ErrCommand 表示外部防火墙命令失败。
	ErrCommand = errs.New("firewall command failed | 防火墙命令失败")
	// ErrTimeout indicates an external firewall command timed out. | ErrTimeout 表示外部防火墙命令超时。
	ErrTimeout = errs.New("firewall command timed out | 防火墙命令超时")
)

// commandTimeout bounds every external firewall invocation.
// commandTimeout 限制每次外部防火墙调用。
const commandTimeout = 10 * time.Second

// Rule identifies one host firewall allow rule.
// Rule 标识一条主机防火墙放行规则。
type Rule struct {
	// ID is the stable rule identifier used in firewall names. | ID 是防火墙名称使用的稳定规则标识。
	ID string
	// Name is the human-readable rule name used only in logs. | Name 是仅用于日志的用户可读规则名称。
	Name string
	// Protocol is the transport selection. | Protocol 是传输协议选择。
	Protocol models.Protocol
	// Port is the listen port. | Port 是监听端口。
	Port int
}

// Manager is the OS-specific firewall controller.
// Manager 是操作系统相关的防火墙控制器。
type Manager interface {
	// AddRule creates inbound allow rules for the given port/protocol. | AddRule 为指定端口/协议创建入站放行规则。
	AddRule(ctx context.Context, rule Rule) error
	// DeleteRule removes the firewall rules for the given port/protocol. | DeleteRule 删除指定端口/协议对应的防火墙规则。
	DeleteRule(ctx context.Context, rule Rule) error
	// RuleExists reports whether the firewall rule already exists. | RuleExists 报告防火墙规则是否已存在。
	RuleExists(ctx context.Context, rule Rule) (bool, error)
}

// RuleName returns a deterministic, injection-safe firewall rule name.
// RuleName 返回确定性且免注入的防火墙规则名称。
func RuleName(rule Rule) string {
	id := sanitizeIdentifier(rule.ID)
	if id == "" {
		id = sanitizeIdentifier(rule.Name)
	}
	if id == "" {
		id = "rule"
	}
	return "go-port-forward:" + id
}

// sanitizeIdentifier keeps only ASCII letters, digits, '-' and '_'.
// sanitizeIdentifier 仅保留 ASCII 字母、数字、'-' 与 '_'。
func sanitizeIdentifier(value string) string {
	var builder strings.Builder
	for _, r := range value {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			builder.WriteRune(r)
		}
		if builder.Len() >= 48 {
			break
		}
	}
	return builder.String()
}

// protocols expands a protocol selection into concrete transports.
// protocols 把协议选择展开为具体传输层。
func protocols(rule Rule) []string {
	switch models.NormalizeProtocol(rule.Protocol) {
	case models.ProtocolTCP:
		return []string{string(models.ProtocolTCP)}
	case models.ProtocolUDP:
		return []string{string(models.ProtocolUDP)}
	case models.ProtocolBoth:
		return []string{string(models.ProtocolTCP), string(models.ProtocolUDP)}
	case models.ProtocolHTTP, models.ProtocolHTTPS:
		// HTTP and HTTPS listen on TCP only. | HTTP 与 HTTPS 仅监听 TCP。
		return []string{string(models.ProtocolTCP)}
	default:
		// Unknown protocols must not silently open both transports. | 未知协议不得静默开放双传输。
		return nil
	}
}

// commandContext returns a context bounded by commandTimeout.
// commandContext 返回受 commandTimeout 限制的上下文。
func commandContext(parent context.Context) (context.Context, context.CancelFunc) {
	if parent == nil {
		parent = context.Background()
	}
	return context.WithTimeout(parent, commandTimeout)
}

// wrapCommandError converts a command failure into a sentinel error.
// wrapCommandError 把命令失败转换为哨兵错误。
func wrapCommandError(tool string, output []byte, err error) error {
	if err == nil {
		return nil
	}
	if errorsIsTimeout(err) {
		return errs.WrapDetail(err, ErrTimeout, "%s | %s", tool, tool)
	}
	message := strings.TrimSpace(string(output))
	if len(message) > 512 {
		message = message[:512]
	}
	return errs.WrapDetail(err, ErrCommand, "%s: %s | %s：%s", tool, message, tool, message)
}

// errorsIsTimeout reports whether err is a context deadline error.
// errorsIsTimeout 报告 err 是否为上下文期限错误。
func errorsIsTimeout(err error) bool {
	return errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled)
}
