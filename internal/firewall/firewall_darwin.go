//go:build darwin

package firewall

import (
	"context"
	"fmt"
	"os/exec"
	"strconv"
	"strings"
)

// pfAnchor is the root pf anchor managed by this application.
// pfAnchor 是本应用管理的 pf 根锚点。
const pfAnchor = "go-port-forward"

// darwinFirewall uses pfctl anchors.
// darwinFirewall 使用 pfctl 锚点。
type darwinFirewall struct{}

// New returns the macOS firewall manager.
// New 返回 macOS 防火墙管理器。
func New() Manager { return &darwinFirewall{} }

// AddRule implements Manager.
// AddRule 实现 Manager。
func (d *darwinFirewall) AddRule(ctx context.Context, rule Rule) error {
	for _, protocol := range protocols(rule) {
		content := fmt.Sprintf("pass in proto %s to any port %d\n", protocol, rule.Port)
		commandCtx, cancel := commandContext(ctx)
		cmd := exec.CommandContext(commandCtx, "pfctl", "-a", anchorFor(rule, protocol), "-f", "-")
		cmd.Stdin = strings.NewReader(content)
		output, err := cmd.CombinedOutput()
		cancel()
		if err != nil {
			return wrapCommandError("pfctl", output, err)
		}
	}
	return nil
}

// DeleteRule implements Manager.
// DeleteRule 实现 Manager。
func (d *darwinFirewall) DeleteRule(ctx context.Context, rule Rule) error {
	for _, protocol := range protocols(rule) {
		commandCtx, cancel := commandContext(ctx)
		cmd := exec.CommandContext(commandCtx, "pfctl", "-a", anchorFor(rule, protocol), "-F", "all")
		_, _ = cmd.CombinedOutput()
		cancel()
	}
	return nil
}

// RuleExists implements Manager.
// RuleExists 实现 Manager。
func (d *darwinFirewall) RuleExists(ctx context.Context, rule Rule) (bool, error) {
	for _, protocol := range protocols(rule) {
		commandCtx, cancel := commandContext(ctx)
		cmd := exec.CommandContext(commandCtx, "pfctl", "-a", anchorFor(rule, protocol), "-sr")
		output, err := cmd.CombinedOutput()
		cancel()
		if err != nil {
			continue
		}
		if strings.Contains(string(output), strconv.Itoa(rule.Port)) {
			return true, nil
		}
	}
	return false, nil
}

// anchorFor returns a deterministic pf sub-anchor name.
// anchorFor 返回确定性的 pf 子锚点名称。
func anchorFor(rule Rule, protocol string) string {
	return pfAnchor + "/" + sanitizeIdentifier(rule.ID) + "-" + strconv.Itoa(rule.Port) + "-" + protocol
}
