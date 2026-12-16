package access

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/shibingli/go-port-forward/internal/models"
	"github.com/shibingli/go-port-forward/internal/storage"
)

// newAccessService creates a service backed by a temporary bbolt database.
// newAccessService 创建由临时 bbolt 数据库支撑的服务。
func newAccessService(t *testing.T) *Service {
	t.Helper()
	store, err := storage.Open(filepath.Join(t.TempDir(), "rules.db"), nil)
	if err != nil {
		t.Fatalf("storage.Open() unexpected error: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	controller := mustController(t, Options{Enabled: true, DefaultAction: "deny"})
	service, err := NewService(context.Background(), store, controller, nil)
	if err != nil {
		t.Fatalf("NewService() unexpected error: %v", err)
	}
	return service
}

// TestServiceCRUD verifies access rule persistence and snapshot reload.
// TestServiceCRUD 验证访问规则持久化与快照重载。
func TestServiceCRUD(t *testing.T) {
	service := newAccessService(t)
	ctx := context.Background()
	priority := 10
	enabled := true

	created, err := service.Create(ctx, &models.CreateAccessRuleRequest{
		Name:     " office ",
		Action:   " ALLOW ",
		Type:     " IP ",
		Value:    " 203.0.113.10 ",
		Priority: &priority,
		Enabled:  &enabled,
	})
	if err != nil {
		t.Fatalf("Create() unexpected error: %v", err)
	}
	if !models.ValidID(created.ID) {
		t.Fatalf("created ID = %q, want a valid ULID", created.ID)
	}
	if created.Name != "office" || created.Action != models.AccessAllow || created.Type != models.AccessTypeIP {
		t.Fatalf("created rule not normalized: %+v", created)
	}
	if created.Value != "203.0.113.10" || created.Priority != 10 || !created.Enabled {
		t.Fatalf("created rule values wrong: %+v", created)
	}
	if created.CreatedAt.IsZero() || created.UpdatedAt.IsZero() {
		t.Fatalf("created timestamps are zero: %+v", created)
	}
	if !created.CreatedAt.Equal(created.UpdatedAt) {
		t.Fatalf("created timestamps differ: %v/%v", created.CreatedAt, created.UpdatedAt)
	}

	list, err := service.List(ctx)
	if err != nil {
		t.Fatalf("List() unexpected error: %v", err)
	}
	if len(list) != 1 || list[0].ID != created.ID {
		t.Fatalf("List() = %+v, want the created rule", list)
	}

	fetched, err := service.Get(ctx, created.ID)
	if err != nil {
		t.Fatalf("Get() unexpected error: %v", err)
	}
	if fetched.Name != "office" || fetched.Action != models.AccessAllow {
		t.Fatalf("Get() = %+v, want the created rule", fetched)
	}

	decision := service.Controller().AllowIP(netipMustParse(t, "203.0.113.10"))
	if !decision.Matched || !decision.Allowed || decision.RuleID != created.ID {
		t.Fatalf("controller decision = %+v, want created allow rule", decision)
	}

	deny := models.AccessDeny
	updated, err := service.Update(ctx, created.ID, &models.UpdateAccessRuleRequest{Action: &deny})
	if err != nil {
		t.Fatalf("Update() unexpected error: %v", err)
	}
	if updated.Action != models.AccessDeny {
		t.Fatalf("updated action = %q, want deny", updated.Action)
	}
	if updated.UpdatedAt.IsZero() {
		t.Fatal("updated timestamp is zero")
	}

	decision = service.Controller().AllowIP(netipMustParse(t, "203.0.113.10"))
	if !decision.Matched || decision.Allowed || decision.RuleID != created.ID {
		t.Fatalf("controller decision after update = %+v, want deny rule", decision)
	}

	if err := service.Delete(ctx, created.ID); err != nil {
		t.Fatalf("Delete() unexpected error: %v", err)
	}
	if _, err := service.Get(ctx, created.ID); !errors.Is(err, ErrRuleNotFound) {
		t.Fatalf("Get() after delete error = %v, want ErrRuleNotFound", err)
	}
	list, err = service.List(ctx)
	if err != nil {
		t.Fatalf("List() after delete unexpected error: %v", err)
	}
	if len(list) != 0 {
		t.Fatalf("List() after delete = %d rules, want 0", len(list))
	}
	decision = service.Controller().AllowIP(netipMustParse(t, "203.0.113.10"))
	if decision.Matched || decision.Allowed {
		t.Fatalf("controller decision after delete = %+v, want default deny", decision)
	}
	if err := service.Delete(ctx, created.ID); !errors.Is(err, ErrRuleNotFound) {
		t.Fatalf("second Delete() error = %v, want ErrRuleNotFound", err)
	}
}

// TestServiceRejectsInvalidInput verifies validation and missing-rule errors.
// TestServiceRejectsInvalidInput 验证校验与缺失规则错误。
func TestServiceRejectsInvalidInput(t *testing.T) {
	service := newAccessService(t)
	ctx := context.Background()

	if _, err := service.Create(ctx, nil); !errors.Is(err, models.ErrInvalidAccessRule) {
		t.Fatalf("Create(nil) error = %v, want models.ErrInvalidAccessRule", err)
	}
	invalid := &models.CreateAccessRuleRequest{
		Name:   "bad",
		Action: models.AccessAllow,
		Type:   models.AccessTypeIP,
		Value:  "not-an-ip",
	}
	if _, err := service.Create(ctx, invalid); !errors.Is(err, models.ErrInvalidAccessRule) {
		t.Fatalf("Create(invalid) error = %v, want models.ErrInvalidAccessRule", err)
	}
	if _, err := service.Get(ctx, "missing"); !errors.Is(err, ErrRuleNotFound) {
		t.Fatalf("Get(missing) error = %v, want ErrRuleNotFound", err)
	}
	if _, err := service.Update(ctx, "missing", &models.UpdateAccessRuleRequest{}); !errors.Is(err, ErrRuleNotFound) {
		t.Fatalf("Update(missing) error = %v, want ErrRuleNotFound", err)
	}
	if err := service.Delete(ctx, "missing"); !errors.Is(err, ErrRuleNotFound) {
		t.Fatalf("Delete(missing) error = %v, want ErrRuleNotFound", err)
	}
}

// TestNewServiceLoadsExistingRules verifies startup compilation from storage.
// TestNewServiceLoadsExistingRules 验证启动时从存储编译规则。
func TestNewServiceLoadsExistingRules(t *testing.T) {
	store, err := storage.Open(filepath.Join(t.TempDir(), "rules.db"), nil)
	if err != nil {
		t.Fatalf("storage.Open() unexpected error: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	now := time.Now().UTC()
	stored := &models.AccessRule{
		ID:        models.NewID(),
		Name:      "block-lab",
		Action:    models.AccessDeny,
		Type:      models.AccessTypeSubnet,
		Value:     "10.0.0.0/8",
		Priority:  models.DefaultAccessPriority,
		Enabled:   true,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := store.SaveAccessRule(context.Background(), stored); err != nil {
		t.Fatalf("SaveAccessRule() unexpected error: %v", err)
	}

	controller := mustController(t, Options{Enabled: true, DefaultAction: "allow"})
	service, err := NewService(context.Background(), store, controller, nil)
	if err != nil {
		t.Fatalf("NewService() unexpected error: %v", err)
	}
	if status := service.Status(); status.RuleCount != 1 {
		t.Fatalf("RuleCount = %d, want 1", status.RuleCount)
	}
	decision := service.Controller().AllowIP(netipMustParse(t, "10.1.2.3"))
	if !decision.Matched || decision.Allowed || decision.RuleID != stored.ID {
		t.Fatalf("loaded rule decision = %+v, want stored deny rule", decision)
	}
}

// TestNilService verifies nil-safe service behavior.
// TestNilService 验证 nil 服务的安全行为。
func TestNilService(t *testing.T) {
	var service *Service
	ctx := context.Background()

	if service.Controller() != nil {
		t.Fatal("nil Service.Controller() != nil")
	}
	if _, err := service.List(ctx); !errors.Is(err, ErrRuleNotFound) {
		t.Fatalf("nil List() error = %v, want ErrRuleNotFound", err)
	}
	if _, err := service.Get(ctx, "x"); !errors.Is(err, ErrRuleNotFound) {
		t.Fatalf("nil Get() error = %v, want ErrRuleNotFound", err)
	}
	if _, err := service.Create(ctx, &models.CreateAccessRuleRequest{}); !errors.Is(err, ErrRuleNotFound) {
		t.Fatalf("nil Create() error = %v, want ErrRuleNotFound", err)
	}
	if _, err := service.Update(ctx, "x", nil); !errors.Is(err, ErrRuleNotFound) {
		t.Fatalf("nil Update() error = %v, want ErrRuleNotFound", err)
	}
	if err := service.Delete(ctx, "x"); !errors.Is(err, ErrRuleNotFound) {
		t.Fatalf("nil Delete() error = %v, want ErrRuleNotFound", err)
	}
	if err := service.Reload(ctx); !errors.Is(err, ErrRuleNotFound) {
		t.Fatalf("nil Reload() error = %v, want ErrRuleNotFound", err)
	}
	if status := service.Status(); status.Enabled || status.RuleCount != 0 || status.DefaultAction != "" {
		t.Fatalf("nil Status() = %+v, want zero value", status)
	}

	if _, err := NewService(ctx, nil, mustController(t, Options{}), nil); !errors.Is(err, ErrRuleNotFound) {
		t.Fatalf("NewService(nil store) error = %v, want ErrRuleNotFound", err)
	}
}
