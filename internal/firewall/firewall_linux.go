//go:build linux

package firewall

import (
	"context"
	"os/exec"
	"strconv"
)

// linuxFirewall uses iptables.
// linuxFirewall 使用 iptables。
type linuxFirewall struct{}

// New returns the Linux firewall manager.
// New 返回 Linux 防火墙管理器。
func New() Manager { return &linuxFirewall{} }

// AddRule implements Manager.
// AddRule 实现 Manager。
func (l *linuxFirewall) AddRule(ctx context.Context, rule Rule) error {
	for _, protocol := range protocols(rule) {
		commandCtx, cancel := commandContext(ctx)
		cmd := exec.CommandContext(commandCtx, "iptables",
			"-w", "5",
			"-A", "INPUT",
			"-p", protocol,
			"--dport", strconv.Itoa(rule.Port),
			"-j", "ACCEPT",
			"-m", "comment", "--comment", RuleName(rule),
		)
		output, err := cmd.CombinedOutput()
		cancel()
		if err != nil {
			return wrapCommandError("iptables", output, err)
		}
	}
	return nil
}

// DeleteRule implements Manager.
// DeleteRule 实现 Manager。
func (l *linuxFirewall) DeleteRule(ctx context.Context, rule Rule) error {
	for _, protocol := range protocols(rule) {
		commandCtx, cancel := commandContext(ctx)
		cmd := exec.CommandContext(commandCtx, "iptables",
			"-w", "5",
			"-D", "INPUT",
			"-p", protocol,
			"--dport", strconv.Itoa(rule.Port),
			"-j", "ACCEPT",
			"-m", "comment", "--comment", RuleName(rule),
		)
		_, _ = cmd.CombinedOutput()
		cancel()
	}
	return nil
}

// RuleExists implements Manager.
// RuleExists 实现 Manager。
func (l *linuxFirewall) RuleExists(ctx context.Context, rule Rule) (bool, error) {
	for _, protocol := range protocols(rule) {
		commandCtx, cancel := commandContext(ctx)
		cmd := exec.CommandContext(commandCtx, "iptables",
			"-w", "5",
			"-C", "INPUT",
			"-p", protocol,
			"--dport", strconv.Itoa(rule.Port),
			"-j", "ACCEPT",
		)
		err := cmd.Run()
		cancel()
		if err == nil {
			return true, nil
		}
	}
	return false, nil
}
