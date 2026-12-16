package access

import (
	"context"
	"errors"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/shibingli/go-port-forward/internal/models"
	"github.com/shibingli/go-port-forward/internal/storage"
)

// blockingStore pauses one SaveAccessRule call to exercise service serialization.
// blockingStore 暂停一次 SaveAccessRule 调用，以验证服务串行化。
type blockingStore struct {
	storage.Store
	started chan struct{}
	release chan struct{}
	once    sync.Once
}

// SaveAccessRule signals entry, waits for release, then persists.
// SaveAccessRule 通知进入、等待释放后再持久化。
func (b *blockingStore) SaveAccessRule(ctx context.Context, rule *models.AccessRule) error {
	b.once.Do(func() { close(b.started) })
	<-b.release
	return b.Store.SaveAccessRule(ctx, rule)
}

// TestServiceSerializesUpdateAndDelete verifies an in-flight update cannot
// resurrect a rule deleted concurrently.
// TestServiceSerializesUpdateAndDelete 校验进行中的更新无法复活并发删除的规则。
func TestServiceSerializesUpdateAndDelete(t *testing.T) {
	ctx := context.Background()
	store, err := storage.Open(filepath.Join(t.TempDir(), "access.db"), nil)
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	defer func() { _ = store.Close() }()
	controller, err := New(Options{Enabled: true, DefaultAction: "deny"})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	service, err := NewService(ctx, store, controller, nil)
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	rule, err := service.Create(ctx, &models.CreateAccessRuleRequest{
		Name:   "allow-client",
		Action: models.AccessAllow,
		Type:   models.AccessTypeIP,
		Value:  "203.0.113.9",
	})
	if err != nil {
		t.Fatalf("Create: %v", err)
	}

	blocking := &blockingStore{Store: store, started: make(chan struct{}), release: make(chan struct{})}
	service.store = blocking

	updateDone := make(chan error, 1)
	go func() {
		name := "renamed"
		_, updateErr := service.Update(ctx, rule.ID, &models.UpdateAccessRuleRequest{Name: &name})
		updateDone <- updateErr
	}()
	<-blocking.started

	deleteDone := make(chan error, 1)
	go func() { deleteDone <- service.Delete(ctx, rule.ID) }()
	select {
	case err := <-deleteDone:
		t.Fatalf("Delete completed while Update held the service lock: %v", err)
	case <-time.After(100 * time.Millisecond):
	}

	close(blocking.release)
	if err := <-updateDone; err != nil {
		t.Fatalf("Update: %v", err)
	}
	if err := <-deleteDone; err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := service.Get(ctx, rule.ID); !errors.Is(err, ErrRuleNotFound) {
		t.Fatalf("Get after delete error = %v, want ErrRuleNotFound", err)
	}
}
