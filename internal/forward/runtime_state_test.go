package forward

import (
	"testing"
	"time"

	"github.com/shibingli/go-port-forward/internal/models"
)

// TestCloneRuleCopiesSlices verifies callers cannot mutate cached rule slices.
// TestCloneRuleCopiesSlices 校验调用方无法修改缓存规则的切片。
func TestCloneRuleCopiesSlices(t *testing.T) {
	rule := &models.ForwardRule{
		ID:              "rule-1",
		ACMEDomains:     []string{"example.com"},
		WAFRuleFiles:    []string{"rules.conf"},
		WAFDirectives:   []string{"SecRuleEngine On"},
		WAFExcludePaths: []string{"/health"},
	}
	clone := cloneRule(rule)
	clone.ACMEDomains[0] = "changed.example.com"
	clone.WAFRuleFiles[0] = "changed.conf"
	clone.WAFDirectives[0] = "changed"
	clone.WAFExcludePaths[0] = "/changed"
	if rule.ACMEDomains[0] != "example.com" || rule.WAFRuleFiles[0] != "rules.conf" ||
		rule.WAFDirectives[0] != "SecRuleEngine On" || rule.WAFExcludePaths[0] != "/health" {
		t.Fatalf("clone mutated the original rule: %+v", rule)
	}
}

// TestApplyRuntimeStateClearsStaleFields verifies disabled or stopped rules do
// not report stale counters or TLS state.
// TestApplyRuntimeStateClearsStaleFields 校验禁用或已停止规则不会报告陈旧计数或 TLS 状态。
func TestApplyRuntimeStateClearsStaleFields(t *testing.T) {
	manager := &Manager{
		rules:  make(map[string]*models.ForwardRule),
		active: make(map[string]*forwarderSet),
		errors: map[string]string{"disabled": "stale error"},
	}
	stale := func(enabled bool) *models.ForwardRule {
		return &models.ForwardRule{
			ID:             "disabled",
			Enabled:        enabled,
			Status:         models.StatusActive,
			ErrorMsg:       "stale",
			BytesIn:        1,
			BytesOut:       2,
			ActiveConns:    3,
			TotalConns:     4,
			RejectedConns:  5,
			DroppedPackets: 6,
			TLSState:       "acme",
			TLSExpiresAt:   time.Now(),
		}
	}

	inactive := stale(false)
	manager.applyRuntimeStateLocked(inactive)
	if inactive.Status != models.StatusInactive || inactive.ErrorMsg != "" ||
		inactive.BytesIn != 0 || inactive.BytesOut != 0 || inactive.ActiveConns != 0 ||
		inactive.TotalConns != 0 || inactive.RejectedConns != 0 || inactive.DroppedPackets != 0 ||
		inactive.TLSState != "" || !inactive.TLSExpiresAt.IsZero() {
		t.Fatalf("inactive rule = %+v, want cleared runtime fields", inactive)
	}

	failed := stale(true)
	manager.applyRuntimeStateLocked(failed)
	if failed.Status != models.StatusError || failed.ErrorMsg != "stale error" ||
		failed.BytesIn != 0 || failed.BytesOut != 0 || failed.ActiveConns != 0 ||
		failed.TotalConns != 0 || failed.RejectedConns != 0 || failed.DroppedPackets != 0 ||
		failed.TLSState != "" || !failed.TLSExpiresAt.IsZero() {
		t.Fatalf("failed rule = %+v, want error status without stale counters", failed)
	}
}
