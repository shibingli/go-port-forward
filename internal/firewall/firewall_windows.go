//go:build windows

package firewall

import (
	"context"
	"os/exec"
	"strconv"
	"strings"
	"syscall"

	"golang.org/x/sys/windows"
)

// sysProcAttr hides the console window and isolates the process group.
// sysProcAttr 隐藏控制台窗口并隔离进程组。
var sysProcAttr = &syscall.SysProcAttr{
	HideWindow:    true,
	CreationFlags: windows.CREATE_NO_WINDOW | windows.CREATE_NEW_PROCESS_GROUP,
}

// windowsFirewall uses netsh advfirewall.
// windowsFirewall 使用 netsh advfirewall。
type windowsFirewall struct{}

// New returns the Windows firewall manager.
// New 返回 Windows 防火墙管理器。
func New() Manager { return &windowsFirewall{} }

// AddRule implements Manager.
// AddRule 实现 Manager。
func (w *windowsFirewall) AddRule(ctx context.Context, rule Rule) error {
	name := RuleName(rule)
	for _, protocol := range protocols(rule) {
		commandCtx, cancel := commandContext(ctx)
		cmd := exec.CommandContext(commandCtx, "netsh",
			"advfirewall", "firewall", "add", "rule",
			"name="+name,
			"dir=in",
			"action=allow",
			"protocol="+protocol,
			"localport="+strconv.Itoa(rule.Port),
		)
		cmd.SysProcAttr = sysProcAttr
		output, err := cmd.CombinedOutput()
		cancel()
		if err != nil {
			return wrapCommandError("netsh", output, err)
		}
	}
	return nil
}

// DeleteRule implements Manager.
// DeleteRule 实现 Manager。
func (w *windowsFirewall) DeleteRule(ctx context.Context, rule Rule) error {
	commandCtx, cancel := commandContext(ctx)
	defer cancel()
	cmd := exec.CommandContext(commandCtx, "netsh",
		"advfirewall", "firewall", "delete", "rule", "name="+RuleName(rule),
	)
	cmd.SysProcAttr = sysProcAttr
	output, err := cmd.CombinedOutput()
	if err != nil {
		// Deleting a missing rule is not an error for idempotent cleanup. | 删除不存在的规则对幂等清理不是错误。
		if strings.Contains(strings.ToLower(string(output)), "no rules match") {
			return nil
		}
		return wrapCommandError("netsh", output, err)
	}
	return nil
}

// RuleExists implements Manager.
// RuleExists 实现 Manager。
func (w *windowsFirewall) RuleExists(ctx context.Context, rule Rule) (bool, error) {
	commandCtx, cancel := commandContext(ctx)
	defer cancel()
	name := RuleName(rule)
	cmd := exec.CommandContext(commandCtx, "netsh",
		"advfirewall", "firewall", "show", "rule", "name="+name,
	)
	cmd.SysProcAttr = sysProcAttr
	output, err := cmd.CombinedOutput()
	if err != nil {
		return false, nil
	}
	return strings.Contains(string(output), name), nil
}
