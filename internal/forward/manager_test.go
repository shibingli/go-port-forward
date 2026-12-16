package forward

import (
	"context"
	"errors"
	"net"
	"testing"
	"time"

	"github.com/shibingli/go-port-forward/internal/models"
)

// TestManagerShutdownIdempotentAndClosed verifies idempotent shutdown and closed-state guards.
// TestManagerShutdownIdempotentAndClosed 校验幂等关闭与关闭态守卫。
func TestManagerShutdownIdempotentAndClosed(t *testing.T) {
	manager := newTestManager(t, testForwardConfig(t), nil)
	ctx := context.Background()

	if err := manager.Shutdown(ctx); err != nil {
		t.Fatalf("first Shutdown() unexpected error: %v", err)
	}
	if err := manager.Shutdown(ctx); err != nil {
		t.Fatalf("second Shutdown() unexpected error: %v", err)
	}

	cases := []struct {
		name string
		call func() error
	}{
		{
			name: "AddRule",
			call: func() error {
				_, err := manager.AddRule(ctx, &models.CreateRuleRequest{
					Name:       "closed",
					ListenAddr: "127.0.0.1",
					ListenPort: 18080,
					Protocol:   models.ProtocolTCP,
					TargetAddr: "127.0.0.1",
					TargetPort: 9000,
				})
				return err
			},
		},
		{
			name: "ListRules",
			call: func() error {
				_, err := manager.ListRules(ctx)
				return err
			},
		},
		{
			name: "GetRule",
			call: func() error {
				_, err := manager.GetRule(ctx, "missing")
				return err
			},
		},
		{
			name: "DeleteRule",
			call: func() error {
				return manager.DeleteRule(ctx, "missing")
			},
		},
		{
			name: "ToggleRule",
			call: func() error {
				enabled := true
				_, err := manager.ToggleRule(ctx, "missing", enabled)
				return err
			},
		},
		{
			name: "Snapshot",
			call: func() error {
				_, _, err := manager.Snapshot(ctx)
				return err
			},
		},
		{
			name: "Diagnostics",
			call: func() error {
				_, err := manager.Diagnostics(ctx)
				return err
			},
		},
		{
			name: "Health",
			call: func() error {
				return manager.Health(ctx)
			},
		},
		{
			name: "ReplaceCertificate",
			call: func() error {
				_, err := manager.ReplaceCertificate(ctx, "missing", "cert", "key")
				return err
			},
		},
		{
			name: "ClearCertificate",
			call: func() error {
				_, err := manager.ClearCertificate(ctx, "missing")
				return err
			},
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if err := testCase.call(); !errors.Is(err, ErrClosed) {
				t.Fatalf("%s() error = %v, want ErrClosed", testCase.name, err)
			}
		})
	}

	// A nil manager is treated as already closed for Shutdown but rejected elsewhere.
	// nil 管理器的 Shutdown 视为已关闭，其它操作一律拒绝。
	var nilManager *Manager
	if err := nilManager.Shutdown(ctx); err != nil {
		t.Fatalf("nil Manager.Shutdown() unexpected error: %v", err)
	}
	if err := nilManager.Health(ctx); !errors.Is(err, ErrClosed) {
		t.Fatalf("nil Manager.Health() error = %v, want ErrClosed", err)
	}
	if _, err := nilManager.ListRules(ctx); !errors.Is(err, ErrClosed) {
		t.Fatalf("nil Manager.ListRules() error = %v, want ErrClosed", err)
	}
}

// TestManagerRuleLifecycle verifies create, update, toggle, delete, and conflict handling.
// TestManagerRuleLifecycle 校验创建、更新、启停、删除与冲突处理。
func TestManagerRuleLifecycle(t *testing.T) {
	manager := newTestManager(t, testForwardConfig(t), nil)
	ctx := context.Background()
	listenPort := freeTCPPort(t)
	enabled := false

	rule := addTestRule(t, manager, &models.CreateRuleRequest{
		Name:       "lifecycle",
		ListenAddr: "127.0.0.1",
		ListenPort: listenPort,
		Protocol:   models.ProtocolTCP,
		TargetAddr: "127.0.0.1",
		TargetPort: 9,
		Enabled:    &enabled,
		Comment:    "initial",
	})
	if rule.Status != models.StatusInactive {
		t.Fatalf("created rule status = %q, want %q", rule.Status, models.StatusInactive)
	}
	if rule.Enabled {
		t.Fatal("created rule should be disabled")
	}

	rules, err := manager.ListRules(ctx)
	if err != nil {
		t.Fatalf("ListRules() unexpected error: %v", err)
	}
	if len(rules) != 1 || rules[0].ID != rule.ID {
		t.Fatalf("ListRules() returned %d rule(s), want the created rule", len(rules))
	}

	name := "lifecycle-renamed"
	updated, err := manager.UpdateRule(ctx, rule.ID, &models.UpdateRuleRequest{Name: &name})
	if err != nil {
		t.Fatalf("UpdateRule(name) unexpected error: %v", err)
	}
	if updated.Name != name || updated.Status != models.StatusInactive {
		t.Fatalf("updated rule = {name:%q status:%q}, want {%q %q}", updated.Name, updated.Status, name, models.StatusInactive)
	}

	active, err := manager.ToggleRule(ctx, rule.ID, true)
	if err != nil {
		t.Fatalf("ToggleRule(true) unexpected error: %v", err)
	}
	if active.Status != models.StatusActive {
		t.Fatalf("enabled rule status = %q, want %q", active.Status, models.StatusActive)
	}
	conn, dialErr := net.DialTimeout("tcp", forwarderPort("127.0.0.1", listenPort), 2*time.Second)
	if dialErr != nil {
		t.Fatalf("dial enabled listener unexpected error: %v", dialErr)
	}
	_ = conn.Close()

	// A second TCP rule on the same endpoint must conflict even while the first is disabled.
	// 即使第一条规则已禁用，同端点上的第二条 TCP 规则仍必须冲突。
	disabled, err := manager.ToggleRule(ctx, rule.ID, false)
	if err != nil {
		t.Fatalf("ToggleRule(false) unexpected error: %v", err)
	}
	if disabled.Status != models.StatusInactive {
		t.Fatalf("disabled rule status = %q, want %q", disabled.Status, models.StatusInactive)
	}
	expectDialFailure(t, "127.0.0.1", listenPort, "disabled TCP rule must close its listener")

	conflict := &models.CreateRuleRequest{
		Name:       "conflict",
		ListenAddr: "127.0.0.1",
		ListenPort: listenPort,
		Protocol:   models.ProtocolTCP,
		TargetAddr: "127.0.0.1",
		TargetPort: 10,
	}
	if _, addErr := manager.AddRule(ctx, conflict); !errors.Is(addErr, ErrPortConflict) {
		t.Fatalf("AddRule(conflict) error = %v, want ErrPortConflict", addErr)
	}

	// UDP does not overlap the TCP listen endpoint, so it must be accepted.
	// UDP 与 TCP 监听端点不重叠，因此必须被接受。
	udpRule := addTestRule(t, manager, &models.CreateRuleRequest{
		Name:       "udp-same-port",
		ListenAddr: "127.0.0.1",
		ListenPort: listenPort,
		Protocol:   models.ProtocolUDP,
		TargetAddr: "127.0.0.1",
		TargetPort: 10,
		Enabled:    &enabled,
	})
	if udpRule.Protocol != models.ProtocolUDP {
		t.Fatalf("udp rule protocol = %q, want %q", udpRule.Protocol, models.ProtocolUDP)
	}
	if err := manager.DeleteRule(ctx, udpRule.ID); err != nil {
		t.Fatalf("DeleteRule(udp) unexpected error: %v", err)
	}

	if err := manager.DeleteRule(ctx, rule.ID); err != nil {
		t.Fatalf("DeleteRule() unexpected error: %v", err)
	}
	if _, getErr := manager.GetRule(ctx, rule.ID); !errors.Is(getErr, models.ErrRuleNotFound) {
		t.Fatalf("GetRule(deleted) error = %v, want ErrRuleNotFound", getErr)
	}
	rules, err = manager.ListRules(ctx)
	if err != nil {
		t.Fatalf("ListRules(after delete) unexpected error: %v", err)
	}
	if len(rules) != 0 {
		t.Fatalf("ListRules(after delete) returned %d rule(s), want 0", len(rules))
	}
	expectDialFailure(t, "127.0.0.1", listenPort, "deleted TCP rule must close its listener")

	for _, missing := range []struct {
		name string
		call func() error
	}{
		{name: "Update", call: func() error {
			comment := "x"
			_, updateErr := manager.UpdateRule(ctx, "missing", &models.UpdateRuleRequest{Comment: &comment})
			return updateErr
		}},
		{name: "Delete", call: func() error { return manager.DeleteRule(ctx, "missing") }},
		{name: "Toggle", call: func() error {
			_, toggleErr := manager.ToggleRule(ctx, "missing", true)
			return toggleErr
		}},
	} {
		if err := missing.call(); !errors.Is(err, models.ErrRuleNotFound) {
			t.Fatalf("%s(missing) error = %v, want ErrRuleNotFound", missing.name, err)
		}
	}
}

// TestManagerValidationRejectsInvalidRequests verifies domain validation errors are preserved.
// TestManagerValidationRejectsInvalidRequests 校验领域校验错误被保留。
func TestManagerValidationRejectsInvalidRequests(t *testing.T) {
	manager := newTestManager(t, testForwardConfig(t), nil)
	ctx := context.Background()
	validPort := freeTCPPort(t)

	cases := []struct {
		name    string
		request *models.CreateRuleRequest
	}{
		{
			name: "missing name",
			request: &models.CreateRuleRequest{
				ListenAddr: "127.0.0.1", ListenPort: validPort,
				Protocol: models.ProtocolTCP, TargetAddr: "127.0.0.1", TargetPort: 9000,
			},
		},
		{
			name: "invalid listen port",
			request: &models.CreateRuleRequest{
				Name: "bad-port", ListenAddr: "127.0.0.1", ListenPort: 70000,
				Protocol: models.ProtocolTCP, TargetAddr: "127.0.0.1", TargetPort: 9000,
			},
		},
		{
			name: "invalid protocol",
			request: &models.CreateRuleRequest{
				Name: "bad-proto", ListenAddr: "127.0.0.1", ListenPort: validPort,
				Protocol: models.Protocol("smtp"), TargetAddr: "127.0.0.1", TargetPort: 9000,
			},
		},
		{
			name: "loop to self",
			request: &models.CreateRuleRequest{
				Name: "loop", ListenAddr: "127.0.0.1", ListenPort: validPort,
				Protocol: models.ProtocolTCP, TargetAddr: "127.0.0.1", TargetPort: validPort,
			},
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			if _, err := manager.AddRule(ctx, testCase.request); !errors.Is(err, models.ErrValidation) {
				t.Fatalf("AddRule() error = %v, want ErrValidation", err)
			}
		})
	}

	if _, err := manager.AddRule(ctx, nil); !errors.Is(err, models.ErrValidation) {
		t.Fatalf("AddRule(nil) error = %v, want ErrValidation", err)
	}
	if _, err := manager.UpdateRule(ctx, "missing", nil); !errors.Is(err, models.ErrValidation) {
		t.Fatalf("UpdateRule(nil) error = %v, want ErrValidation", err)
	}
}

// TestManagerNonHTTPS verifies certificate operations on non-HTTPS rules report ErrNotHTTPS.
// TestManagerNonHTTPS 校验非 HTTPS 规则的证书操作返回 ErrNotHTTPS。
func TestManagerNonHTTPS(t *testing.T) {
	manager := newTestManager(t, testForwardConfig(t), nil)
	ctx := context.Background()
	enabled := true
	rule := addTestRule(t, manager, &models.CreateRuleRequest{
		Name:       "plain-tcp",
		ListenAddr: "127.0.0.1",
		ListenPort: freeTCPPort(t),
		Protocol:   models.ProtocolTCP,
		TargetAddr: "127.0.0.1",
		TargetPort: 9,
		Enabled:    &enabled,
	})
	if _, err := manager.ReplaceCertificate(ctx, rule.ID, "cert", "key"); !errors.Is(err, ErrNotHTTPS) {
		t.Fatalf("ReplaceCertificate(TCP) error = %v, want ErrNotHTTPS", err)
	}
	if _, err := manager.ClearCertificate(ctx, rule.ID); !errors.Is(err, ErrNotHTTPS) {
		t.Fatalf("ClearCertificate(TCP) error = %v, want ErrNotHTTPS", err)
	}
	if _, err := manager.ReplaceCertificate(ctx, "missing", "cert", "key"); !errors.Is(err, ErrNotHTTPS) {
		t.Fatalf("ReplaceCertificate(missing) error = %v, want ErrNotHTTPS", err)
	}
}

// expectDialFailure fails when a TCP dial unexpectedly succeeds.
// expectDialFailure 在 TCP 拨号意外成功时终止测试。
func expectDialFailure(t *testing.T, host string, port int, description string) {
	t.Helper()
	conn, err := net.DialTimeout("tcp", forwarderPort(host, port), 500*time.Millisecond)
	if err == nil {
		_ = conn.Close()
		t.Fatalf("%s: dial unexpectedly succeeded", description)
	}
}
