package remote

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/shibingli/go-port-forward/internal/config"
	"github.com/shibingli/go-port-forward/internal/models"
	"github.com/shibingli/go-port-forward/internal/storage"
)

// testConfig returns remote limits suitable for fast unit tests.
// testConfig 返回适合快速单元测试的远程限制。
func testConfig() config.RemoteConfig {
	return config.RemoteConfig{
		MaxSessions:        8,
		IdleTimeoutSeconds: 60,
		DialTimeoutSeconds: 5,
		MaxMessageBytes:    1 << 20,
	}
}

// newTestService opens an isolated bbolt store and remote service.
// newTestService 打开隔离的 bbolt 存储与远程服务。
func newTestService(t *testing.T) (*Service, storage.Store) {
	t.Helper()
	return newTestServiceWithConfig(t, testConfig())
}

// newTestServiceWithConfig is newTestService with explicit remote limits.
// newTestServiceWithConfig 是带显式远程限制的 newTestService。
func newTestServiceWithConfig(t *testing.T, cfg config.RemoteConfig) (*Service, storage.Store) {
	t.Helper()
	dir := t.TempDir()
	store, err := storage.Open(filepath.Join(dir, "remote.db"), nil)
	if err != nil {
		t.Fatalf("storage.Open: %v", err)
	}
	service, err := New(context.Background(), store, cfg, filepath.Join(dir, "hosts.key"), nil)
	if err != nil {
		_ = store.Close()
		t.Fatalf("remote.New: %v", err)
	}
	t.Cleanup(func() {
		_ = store.Close()
	})
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = service.Shutdown(ctx)
	})
	return service, store
}

// mustCreateGroup creates a host group or fails the test.
// mustCreateGroup 创建主机分组，失败则终止测试。
func mustCreateGroup(t *testing.T, service *Service, name string) *models.HostGroup {
	t.Helper()
	group, err := service.CreateGroup(context.Background(), &models.CreateHostGroupRequest{Name: name})
	if err != nil {
		t.Fatalf("CreateGroup(%q): %v", name, err)
	}
	return group
}

// mustCreateHost creates a host or fails the test.
// mustCreateHost 创建主机，失败则终止测试。
func mustCreateHost(t *testing.T, service *Service, req *models.CreateHostRequest) *models.Host {
	t.Helper()
	host, err := service.CreateHost(context.Background(), req)
	if err != nil {
		t.Fatalf("CreateHost(%q): %v", req.Name, err)
	}
	return host
}

// waitForNoActiveSessions waits briefly for handler goroutines to release slots.
// waitForNoActiveSessions 短暂等待处理器协程释放槽位。
func waitForNoActiveSessions(t *testing.T, service *Service) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for service.ActiveSessions() != 0 {
		if time.Now().After(deadline) {
			t.Fatalf("active sessions = %d, want 0", service.ActiveSessions())
		}
		time.Sleep(10 * time.Millisecond)
	}
}
