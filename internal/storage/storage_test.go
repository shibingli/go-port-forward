package storage

import (
	"context"
	"errors"
	"path/filepath"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/shibingli/ydx/json"
	bolt "go.etcd.io/bbolt"

	"github.com/shibingli/go-port-forward/internal/models"
)

// openTestStore opens a store at path and fails the test on error.
// openTestStore 打开 path 处的存储并在失败时终止测试。
func openTestStore(t *testing.T, path string) Store {
	t.Helper()
	store, err := Open(path, nil)
	if err != nil {
		t.Fatalf("Open(%q) unexpected error: %v", path, err)
	}
	return store
}

// newForwardRule builds a forward-rule fixture.
// newForwardRule 构建转发规则夹具。
func newForwardRule(id, name string, createdAt time.Time) *models.ForwardRule {
	return &models.ForwardRule{
		ID:         id,
		Name:       name,
		Protocol:   models.ProtocolTCP,
		ListenAddr: "127.0.0.1",
		ListenPort: 18080,
		TargetAddr: "10.0.0.10",
		TargetPort: 9000,
		Enabled:    true,
		CreatedAt:  createdAt,
		UpdatedAt:  createdAt,
	}
}

// newAccessRule builds an access-rule fixture.
// newAccessRule 构建访问规则夹具。
func newAccessRule(id, name string, priority int, createdAt time.Time) *models.AccessRule {
	return &models.AccessRule{
		ID:        id,
		Name:      name,
		Action:    models.AccessAllow,
		Type:      models.AccessTypeIP,
		Value:     "203.0.113.10",
		Priority:  priority,
		Enabled:   true,
		CreatedAt: createdAt,
		UpdatedAt: createdAt,
	}
}

// readRawRule unmarshals one persisted rule directly from the rules bucket.
// readRawRule 直接从规则桶反序列化一条持久化规则。
func readRawRule(t *testing.T, store Store, id string) *models.ForwardRule {
	t.Helper()
	bs, ok := store.(*boltStore)
	if !ok {
		t.Fatal("store is not *boltStore")
	}
	var rule models.ForwardRule
	err := bs.db.View(func(tx *bolt.Tx) error {
		data := tx.Bucket([]byte(bucketRules)).Get([]byte(id))
		if data == nil {
			return errors.New("raw rule missing | 原始规则缺失")
		}
		return json.Unmarshal(data, &rule)
	})
	if err != nil {
		t.Fatalf("read raw rule %q: %v", id, err)
	}
	return &rule
}

// TestOpenCreatesSchemaAndHealth verifies buckets, schema version, and health.
// TestOpenCreatesSchemaAndHealth 验证桶、schema 版本与健康检查。
func TestOpenCreatesSchemaAndHealth(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rules.db")
	store := openTestStore(t, path)
	t.Cleanup(func() { _ = store.Close() })
	bs := store.(*boltStore)

	err := bs.db.View(func(tx *bolt.Tx) error {
		for _, name := range []string{bucketRules, bucketAccess, bucketMeta} {
			if tx.Bucket([]byte(name)) == nil {
				return errors.New("missing bucket | 缺少桶")
			}
		}
		raw := tx.Bucket([]byte(bucketMeta)).Get([]byte(keySchemaVersion))
		if len(raw) != 1 || int(raw[0]) != SchemaVersion {
			return errors.New("unexpected schema version | schema 版本不符合预期")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("schema verification failed: %v", err)
	}

	if err := store.Health(context.Background()); err != nil {
		t.Fatalf("Health(context.Background()) unexpected error: %v", err)
	}
	if err := store.Health(nil); err != nil {
		t.Fatalf("Health(nil) unexpected error: %v", err)
	}

	if err := store.Close(); err != nil {
		t.Fatalf("Close() unexpected error: %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("second Close() unexpected error: %v", err)
	}
	if err := store.Health(context.Background()); !errors.Is(err, ErrClosed) {
		t.Fatalf("Health() after close error = %v, want ErrClosed", err)
	}
}

// TestSchemaVersion checks forward migration and newer-schema rejection.
// TestSchemaVersion 检查向前迁移与更高版本 schema 拒绝。
func TestSchemaVersion(t *testing.T) {
	t.Run("older schema upgrades", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "rules.db")
		createRawDatabase(t, path, 0)
		store := openTestStore(t, path)
		defer func() { _ = store.Close() }()

		bs := store.(*boltStore)
		err := bs.db.View(func(tx *bolt.Tx) error {
			raw := tx.Bucket([]byte(bucketMeta)).Get([]byte(keySchemaVersion))
			if len(raw) != 1 || int(raw[0]) != SchemaVersion {
				return errors.New("schema was not upgraded | schema 未升级")
			}
			return nil
		})
		if err != nil {
			t.Fatalf("schema upgrade verification failed: %v", err)
		}
	})

	t.Run("newer schema rejected", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "rules.db")
		createRawDatabase(t, path, SchemaVersion+1)
		store, err := Open(path, nil)
		if store != nil {
			_ = store.Close()
			t.Fatal("Open() returned a store for a newer schema")
		}
		if !errors.Is(err, ErrSchemaTooNew) {
			t.Fatalf("Open() error = %v, want ErrSchemaTooNew", err)
		}
	})
}

// createRawDatabase writes a database containing only the schema version.
// createRawDatabase 写入仅包含 schema 版本的数据库。
func createRawDatabase(t *testing.T, path string, version byte) {
	t.Helper()
	db, err := bolt.Open(path, 0o600, nil)
	if err != nil {
		t.Fatalf("bolt.Open() unexpected error: %v", err)
	}
	updateErr := db.Update(func(tx *bolt.Tx) error {
		meta, createErr := tx.CreateBucketIfNotExists([]byte(bucketMeta))
		if createErr != nil {
			return createErr
		}
		return meta.Put([]byte(keySchemaVersion), []byte{version})
	})
	closeErr := db.Close()
	if updateErr != nil {
		t.Fatalf("write raw schema: %v", updateErr)
	}
	if closeErr != nil {
		t.Fatalf("close raw database: %v", closeErr)
	}
}

// TestSaveGetListRules verifies forward-rule CRUD and ordering.
// TestSaveGetListRules 验证转发规则 CRUD 与排序。
func TestSaveGetListRules(t *testing.T) {
	store := openTestStore(t, filepath.Join(t.TempDir(), "rules.db"))
	defer func() { _ = store.Close() }()
	ctx := context.Background()
	base := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

	r1 := newForwardRule("r1", "zulu", base.Add(time.Hour))
	r2 := newForwardRule("r2", "zulu", base)
	r3 := newForwardRule("r3", "alpha", base)
	for _, rule := range []*models.ForwardRule{r1, r2, r3} {
		if err := store.SaveRule(ctx, rule); err != nil {
			t.Fatalf("SaveRule(%q) unexpected error: %v", rule.ID, err)
		}
	}

	list, err := store.ListRules(ctx)
	if err != nil {
		t.Fatalf("ListRules() unexpected error: %v", err)
	}
	assertRuleOrder(t, list, "r3", "r2", "r1")

	r0 := newForwardRule("r0", "alpha", base)
	if err := store.SaveRule(ctx, r0); err != nil {
		t.Fatalf("SaveRule(%q) unexpected error: %v", r0.ID, err)
	}
	list, err = store.ListRules(nil)
	if err != nil {
		t.Fatalf("ListRules(nil) unexpected error: %v", err)
	}
	assertRuleOrder(t, list, "r0", "r3", "r2", "r1")

	loaded, err := store.GetRule(ctx, "r2")
	if err != nil {
		t.Fatalf("GetRule() unexpected error: %v", err)
	}
	if loaded.Name != "zulu" || loaded.ListenPort != 18080 || loaded.TargetAddr != "10.0.0.10" {
		t.Fatalf("GetRule() = %+v, want persisted values", loaded)
	}
	if !loaded.CreatedAt.Equal(base) {
		t.Fatalf("CreatedAt = %v, want %v", loaded.CreatedAt, base)
	}

	r2.Name = "beta"
	if err := store.SaveRule(ctx, r2); err != nil {
		t.Fatalf("SaveRule() update unexpected error: %v", err)
	}
	loaded, err = store.GetRule(ctx, r2.ID)
	if err != nil {
		t.Fatalf("GetRule() after update unexpected error: %v", err)
	}
	if loaded.Name != "beta" {
		t.Fatalf("Name after update = %q, want beta", loaded.Name)
	}
	list, err = store.ListRules(ctx)
	if err != nil {
		t.Fatalf("ListRules() after update unexpected error: %v", err)
	}
	if len(list) != 4 {
		t.Fatalf("ListRules() after update = %d rules, want 4", len(list))
	}

	if err := store.DeleteRule(ctx, "r3"); err != nil {
		t.Fatalf("DeleteRule() unexpected error: %v", err)
	}
	if _, err := store.GetRule(ctx, "r3"); !errors.Is(err, models.ErrRuleNotFound) {
		t.Fatalf("GetRule(deleted) error = %v, want ErrRuleNotFound", err)
	}
	if err := store.DeleteRule(ctx, "r3"); !errors.Is(err, models.ErrRuleNotFound) {
		t.Fatalf("second DeleteRule() error = %v, want ErrRuleNotFound", err)
	}
	if _, err := store.GetRule(ctx, "missing"); !errors.Is(err, models.ErrRuleNotFound) {
		t.Fatalf("GetRule(missing) error = %v, want ErrRuleNotFound", err)
	}
}

// assertRuleOrder verifies rule IDs in list order.
// assertRuleOrder 验证列表中规则 ID 的顺序。
func assertRuleOrder(t *testing.T, rules []*models.ForwardRule, want ...string) {
	t.Helper()
	if len(rules) != len(want) {
		t.Fatalf("rule count = %d, want %d", len(rules), len(want))
	}
	for i, id := range want {
		if rules[i].ID != id {
			t.Fatalf("rule[%d].ID = %q, want %q", i, rules[i].ID, id)
		}
	}
}

// TestSaveRuleClearsRuntimeFields verifies runtime fields never persist.
// TestSaveRuleClearsRuntimeFields 验证运行期字段绝不落盘。
func TestSaveRuleClearsRuntimeFields(t *testing.T) {
	store := openTestStore(t, filepath.Join(t.TempDir(), "rules.db"))
	defer func() { _ = store.Close() }()
	ctx := context.Background()
	base := time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC)

	rule := newForwardRule("runtime-rule", "runtime", base)
	rule.Status = models.StatusActive
	rule.ErrorMsg = "boom"
	rule.BytesIn = 11
	rule.BytesOut = 22
	rule.ActiveConns = 33
	rule.TotalConns = 44
	rule.RejectedConns = 55
	rule.DroppedPackets = 66

	if err := store.SaveRule(ctx, rule); err != nil {
		t.Fatalf("SaveRule() unexpected error: %v", err)
	}
	if rule.Status != models.StatusActive || rule.BytesIn != 11 {
		t.Fatal("SaveRule() mutated the caller's rule")
	}

	raw := readRawRule(t, store, rule.ID)
	assertRuntimeCleared(t, raw, "raw")
	if raw.Name != "runtime" || raw.ListenPort != 18080 || !raw.CreatedAt.Equal(base) {
		t.Fatalf("raw rule lost configuration fields: %+v", raw)
	}

	loaded, err := store.GetRule(ctx, rule.ID)
	if err != nil {
		t.Fatalf("GetRule() unexpected error: %v", err)
	}
	assertRuntimeCleared(t, loaded, "GetRule")

	list, err := store.ListRules(ctx)
	if err != nil {
		t.Fatalf("ListRules() unexpected error: %v", err)
	}
	if len(list) != 1 {
		t.Fatalf("ListRules() = %d rules, want 1", len(list))
	}
	assertRuntimeCleared(t, list[0], "ListRules")
}

// assertRuntimeCleared verifies every runtime field is zero.
// assertRuntimeCleared 验证所有运行期字段均为零值。
func assertRuntimeCleared(t *testing.T, rule *models.ForwardRule, source string) {
	t.Helper()
	if rule.Status != "" || rule.ErrorMsg != "" || rule.BytesIn != 0 || rule.BytesOut != 0 ||
		rule.ActiveConns != 0 || rule.TotalConns != 0 || rule.RejectedConns != 0 || rule.DroppedPackets != 0 {
		t.Fatalf("%s rule retained runtime fields: %+v", source, rule)
	}
}

// TestAccessRuleCRUD verifies access-rule persistence and priority ordering.
// TestAccessRuleCRUD 验证访问规则持久化与优先级排序。
func TestAccessRuleCRUD(t *testing.T) {
	store := openTestStore(t, filepath.Join(t.TempDir(), "rules.db"))
	defer func() { _ = store.Close() }()
	ctx := context.Background()
	base := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)

	a1 := newAccessRule("a1", "low", 200, base.Add(2*time.Hour))
	a2 := newAccessRule("a2", "middle", 100, base.Add(time.Hour))
	a3 := newAccessRule("a3", "high", 100, base)
	a0 := newAccessRule("a0", "high", 100, base)
	for _, rule := range []*models.AccessRule{a1, a2, a3, a0} {
		if err := store.SaveAccessRule(ctx, rule); err != nil {
			t.Fatalf("SaveAccessRule(%q) unexpected error: %v", rule.ID, err)
		}
	}

	list, err := store.ListAccessRules(ctx)
	if err != nil {
		t.Fatalf("ListAccessRules() unexpected error: %v", err)
	}
	if len(list) != 4 {
		t.Fatalf("ListAccessRules() = %d rules, want 4", len(list))
	}
	wantOrder := []string{"a0", "a3", "a2", "a1"}
	for i, id := range wantOrder {
		if list[i].ID != id {
			t.Fatalf("access rule[%d].ID = %q, want %q", i, list[i].ID, id)
		}
	}

	loaded, err := store.GetAccessRule(ctx, "a2")
	if err != nil {
		t.Fatalf("GetAccessRule() unexpected error: %v", err)
	}
	if loaded.Name != "middle" || loaded.Priority != 100 || loaded.Value != "203.0.113.10" {
		t.Fatalf("GetAccessRule() = %+v, want persisted values", loaded)
	}

	a2.Value = "198.51.100.1"
	a2.Action = models.AccessDeny
	if err := store.SaveAccessRule(ctx, a2); err != nil {
		t.Fatalf("SaveAccessRule() update unexpected error: %v", err)
	}
	loaded, err = store.GetAccessRule(ctx, a2.ID)
	if err != nil {
		t.Fatalf("GetAccessRule() after update unexpected error: %v", err)
	}
	if loaded.Value != "198.51.100.1" || loaded.Action != models.AccessDeny {
		t.Fatalf("updated access rule = %+v, want new values", loaded)
	}

	if err := store.DeleteAccessRule(ctx, "a0"); err != nil {
		t.Fatalf("DeleteAccessRule() unexpected error: %v", err)
	}
	if _, err := store.GetAccessRule(ctx, "a0"); !errors.Is(err, models.ErrRuleNotFound) {
		t.Fatalf("GetAccessRule(deleted) error = %v, want ErrRuleNotFound", err)
	}
	if err := store.DeleteAccessRule(ctx, "a0"); !errors.Is(err, models.ErrRuleNotFound) {
		t.Fatalf("second DeleteAccessRule() error = %v, want ErrRuleNotFound", err)
	}
	if _, err := store.GetAccessRule(ctx, "missing"); !errors.Is(err, models.ErrRuleNotFound) {
		t.Fatalf("GetAccessRule(missing) error = %v, want ErrRuleNotFound", err)
	}
	list, err = store.ListAccessRules(ctx)
	if err != nil {
		t.Fatalf("ListAccessRules() after delete unexpected error: %v", err)
	}
	if len(list) != 3 {
		t.Fatalf("ListAccessRules() after delete = %d rules, want 3", len(list))
	}
}

// TestListSkipsCorruptRecords verifies corrupt documents do not break listing.
// TestListSkipsCorruptRecords 验证损坏文档不会破坏列表读取。
func TestListSkipsCorruptRecords(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rules.db")
	base := time.Date(2026, 4, 5, 6, 7, 8, 0, time.UTC)
	validRule := newForwardRule("valid-rule", "valid", base)
	validAccess := newAccessRule("valid-access", "valid", 100, base)

	store := openTestStore(t, path)
	t.Cleanup(func() { _ = store.Close() })
	if err := store.SaveRule(context.Background(), validRule); err != nil {
		t.Fatalf("SaveRule() unexpected error: %v", err)
	}
	if err := store.SaveAccessRule(context.Background(), validAccess); err != nil {
		t.Fatalf("SaveAccessRule() unexpected error: %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("Close() unexpected error: %v", err)
	}

	db, err := bolt.Open(path, 0o600, nil)
	if err != nil {
		t.Fatalf("bolt.Open() unexpected error: %v", err)
	}
	updateErr := db.Update(func(tx *bolt.Tx) error {
		if err := tx.Bucket([]byte(bucketRules)).Put([]byte("corrupt-rule"), []byte("{not-json")); err != nil {
			return err
		}
		return tx.Bucket([]byte(bucketAccess)).Put([]byte("corrupt-access"), []byte("[not-json"))
	})
	closeErr := db.Close()
	if updateErr != nil {
		t.Fatalf("inject corrupt records: %v", updateErr)
	}
	if closeErr != nil {
		t.Fatalf("close raw database: %v", closeErr)
	}

	reopened := openTestStore(t, path)
	defer func() { _ = reopened.Close() }()

	rules, err := reopened.ListRules(context.Background())
	if err != nil {
		t.Fatalf("ListRules() with corrupt record unexpected error: %v", err)
	}
	if len(rules) != 1 || rules[0].ID != "valid-rule" {
		t.Fatalf("ListRules() = %+v, want only the valid rule", rules)
	}
	if _, err := reopened.GetRule(context.Background(), "corrupt-rule"); !errors.Is(err, ErrCorruptRule) {
		t.Fatalf("GetRule(corrupt) error = %v, want ErrCorruptRule", err)
	}

	// Access rules are a security boundary: a corrupt deny rule must fail closed
	// instead of being silently skipped.
	// 访问规则是安全边界：损坏的拦截规则必须失败关闭，而不是被静默跳过。
	accessRules, err := reopened.ListAccessRules(context.Background())
	if !errors.Is(err, ErrCorruptAccessRule) {
		t.Fatalf("ListAccessRules() error = %v, want ErrCorruptAccessRule", err)
	}
	if accessRules != nil {
		t.Fatalf("ListAccessRules() = %+v, want no partial result", accessRules)
	}
	if _, err := reopened.GetAccessRule(context.Background(), "corrupt-access"); err == nil {
		t.Fatal("GetAccessRule(corrupt) error = nil, want a decode error")
	}
}

// TestListRulesClearsLegacyRuntimeFields verifies listing never exposes stored runtime values.
// TestListRulesClearsLegacyRuntimeFields 校验列表读取绝不暴露已存运行期值。
func TestListRulesClearsLegacyRuntimeFields(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rules.db")
	store := openTestStore(t, path)
	legacy := newForwardRule("legacy", "legacy", time.Now().UTC())
	legacy.Status = models.StatusActive
	legacy.ErrorMsg = "stale"
	legacy.BytesIn = 11
	legacy.BytesOut = 12
	legacy.ActiveConns = 3
	legacy.TotalConns = 4
	legacy.RejectedConns = 5
	legacy.DroppedPackets = 6
	legacy.TLSState = "acme"
	legacy.TLSExpiresAt = time.Now().UTC()
	encoded, err := json.Marshal(legacy)
	if err != nil {
		t.Fatalf("marshal legacy rule: %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	db, err := bolt.Open(path, 0o600, nil)
	if err != nil {
		t.Fatalf("bolt.Open: %v", err)
	}
	if err := db.Update(func(tx *bolt.Tx) error {
		return tx.Bucket([]byte(bucketRules)).Put([]byte(legacy.ID), encoded)
	}); err != nil {
		t.Fatalf("inject legacy rule: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close raw database: %v", err)
	}

	reopened := openTestStore(t, path)
	defer func() { _ = reopened.Close() }()
	rules, err := reopened.ListRules(context.Background())
	if err != nil {
		t.Fatalf("ListRules: %v", err)
	}
	if len(rules) != 1 {
		t.Fatalf("ListRules() = %d rules, want 1", len(rules))
	}
	got := rules[0]
	if got.Status != "" || got.ErrorMsg != "" || got.BytesIn != 0 || got.BytesOut != 0 ||
		got.ActiveConns != 0 || got.TotalConns != 0 || got.RejectedConns != 0 || got.DroppedPackets != 0 ||
		got.TLSState != "" || !got.TLSExpiresAt.IsZero() {
		t.Fatalf("ListRules() exposed runtime fields: %+v", got)
	}
}

// TestSchemaMigrationAndBucketIntegrity verifies v1 migration and rejection of
// a versioned database whose required bucket was removed.
// TestSchemaMigrationAndBucketIntegrity 校验 v1 迁移以及拒绝缺失必需桶的有版本数据库。
func TestSchemaMigrationAndBucketIntegrity(t *testing.T) {
	t.Run("v1 migration creates buckets and scrubs runtime", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "rules.db")
		legacy := newForwardRule("legacy", "legacy", time.Now().UTC())
		legacy.BytesIn = 99
		legacy.Status = models.StatusActive
		encoded, err := json.Marshal(legacy)
		if err != nil {
			t.Fatalf("marshal legacy rule: %v", err)
		}
		db, err := bolt.Open(path, 0o600, nil)
		if err != nil {
			t.Fatalf("bolt.Open: %v", err)
		}
		if err := db.Update(func(tx *bolt.Tx) error {
			meta, err := tx.CreateBucket([]byte(bucketMeta))
			if err != nil {
				return err
			}
			if err := meta.Put([]byte(keySchemaVersion), []byte{1}); err != nil {
				return err
			}
			rules, err := tx.CreateBucket([]byte(bucketRules))
			if err != nil {
				return err
			}
			return rules.Put([]byte(legacy.ID), encoded)
		}); err != nil {
			t.Fatalf("seed v1 database: %v", err)
		}
		if err := db.Close(); err != nil {
			t.Fatalf("close seeded database: %v", err)
		}

		store := openTestStore(t, path)
		defer func() { _ = store.Close() }()
		if err := store.Health(context.Background()); err != nil {
			t.Fatalf("Health after migration: %v", err)
		}
		rules, err := store.ListRules(context.Background())
		if err != nil {
			t.Fatalf("ListRules after migration: %v", err)
		}
		if len(rules) != 1 || rules[0].BytesIn != 0 || rules[0].Status != "" {
			t.Fatalf("migrated rules = %+v, want scrubbed runtime fields", rules)
		}
	})

	t.Run("current schema missing bucket is corrupt", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "rules.db")
		store := openTestStore(t, path)
		if err := store.Close(); err != nil {
			t.Fatalf("Close: %v", err)
		}
		db, err := bolt.Open(path, 0o600, nil)
		if err != nil {
			t.Fatalf("bolt.Open: %v", err)
		}
		if err := db.Update(func(tx *bolt.Tx) error {
			return tx.DeleteBucket([]byte(bucketAccess))
		}); err != nil {
			t.Fatalf("delete access bucket: %v", err)
		}
		if err := db.Close(); err != nil {
			t.Fatalf("close raw database: %v", err)
		}
		reopened, err := Open(path, nil)
		if reopened != nil {
			_ = reopened.Close()
			t.Fatal("Open() returned a store for a database missing a required bucket")
		}
		if !errors.Is(err, ErrCorruptDB) {
			t.Fatalf("Open() error = %v, want ErrCorruptDB", err)
		}
	})
}

// TestHostConnectionStateIsTargeted verifies connection-state writes cannot
// resurrect a deleted host, overwrite credentials, or race a TOFU pin.
// TestHostConnectionStateIsTargeted 校验连接状态写入不会复活已删除主机、覆盖凭证或竞争 TOFU 固定。
func TestHostConnectionStateIsTargeted(t *testing.T) {
	store := openTestStore(t, filepath.Join(t.TempDir(), "rules.db"))
	defer func() { _ = store.Close() }()
	ctx := context.Background()
	now := time.Now().UTC()
	host := &models.Host{
		ID:          "host-1",
		Name:        "host",
		Address:     "10.0.0.5",
		Protocol:    models.HostProtocolSSH,
		AuthType:    models.HostAuthPassword,
		PasswordEnc: "ciphertext",
		HasPassword: true,
		Port:        22,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := store.SaveHost(ctx, host); err != nil {
		t.Fatalf("SaveHost: %v", err)
	}

	stored, err := store.CompareAndSetHostFingerprint(ctx, host.ID, "", "SHA256:first", nil)
	if err != nil || stored != "SHA256:first" {
		t.Fatalf("first CAS = (%q, %v), want SHA256:first", stored, err)
	}
	stored, err = store.CompareAndSetHostFingerprint(ctx, host.ID, "", "SHA256:second", nil)
	if err != nil || stored != "SHA256:first" {
		t.Fatalf("losing CAS = (%q, %v), want stored SHA256:first", stored, err)
	}

	connectedAt := now.Add(time.Minute)
	if err := store.UpdateHostLastConnected(ctx, host.ID, connectedAt); err != nil {
		t.Fatalf("UpdateHostLastConnected: %v", err)
	}
	loaded, err := store.GetHost(ctx, host.ID)
	if err != nil {
		t.Fatalf("GetHost: %v", err)
	}
	if loaded.PasswordEnc != "ciphertext" {
		t.Fatalf("PasswordEnc = %q, want preserved ciphertext", loaded.PasswordEnc)
	}
	if loaded.Fingerprint != "SHA256:first" {
		t.Fatalf("Fingerprint = %q, want SHA256:first", loaded.Fingerprint)
	}
	if !loaded.LastConnectedAt.Equal(connectedAt) {
		t.Fatalf("LastConnectedAt = %v, want %v", loaded.LastConnectedAt, connectedAt)
	}

	if err := store.DeleteHost(ctx, host.ID); err != nil {
		t.Fatalf("DeleteHost: %v", err)
	}
	if err := store.UpdateHostLastConnected(ctx, host.ID, connectedAt); !errors.Is(err, models.ErrHostNotFound) {
		t.Fatalf("UpdateHostLastConnected(deleted) error = %v, want ErrHostNotFound", err)
	}
	if _, err := store.CompareAndSetHostFingerprint(ctx, host.ID, "", "SHA256:third", nil); !errors.Is(err, models.ErrHostNotFound) {
		t.Fatalf("CAS(deleted) error = %v, want ErrHostNotFound", err)
	}
	if _, err := store.GetHost(ctx, host.ID); !errors.Is(err, models.ErrHostNotFound) {
		t.Fatalf("GetHost(deleted) error = %v, want ErrHostNotFound (no resurrection)", err)
	}
}

// TestMetaRoundTrip verifies generic metadata persistence.
// TestMetaRoundTrip 校验通用元数据持久化。
func TestMetaRoundTrip(t *testing.T) {
	store := openTestStore(t, filepath.Join(t.TempDir(), "rules.db"))
	defer func() { _ = store.Close() }()
	ctx := context.Background()
	if _, found, err := store.GetMeta(ctx, "missing"); err != nil || found {
		t.Fatalf("GetMeta(missing) = (found %v, err %v), want not found", found, err)
	}
	if err := store.SetMeta(ctx, "check", []byte("value")); err != nil {
		t.Fatalf("SetMeta: %v", err)
	}
	value, found, err := store.GetMeta(ctx, "check")
	if err != nil || !found || string(value) != "value" {
		t.Fatalf("GetMeta(check) = (%q, %v, %v), want value", value, found, err)
	}
}

// TestClosedAndUnreadyStore verifies closed and canceled-context behavior.
// TestClosedAndUnreadyStore 验证关闭与取消上下文后的行为。
func TestClosedAndUnreadyStore(t *testing.T) {
	store := openTestStore(t, filepath.Join(t.TempDir(), "rules.db"))
	t.Cleanup(func() { _ = store.Close() })
	ctx := context.Background()
	rule := newForwardRule("r", "r", time.Now().UTC())
	access := newAccessRule("a", "a", 100, time.Now().UTC())

	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := store.ListRules(canceled); !errors.Is(err, context.Canceled) {
		t.Fatalf("ListRules(canceled) error = %v, want context.Canceled", err)
	}
	if err := store.SaveRule(canceled, rule); !errors.Is(err, context.Canceled) {
		t.Fatalf("SaveRule(canceled) error = %v, want context.Canceled", err)
	}
	if err := store.SaveAccessRule(canceled, access); !errors.Is(err, context.Canceled) {
		t.Fatalf("SaveAccessRule(canceled) error = %v, want context.Canceled", err)
	}
	if err := store.Health(canceled); !errors.Is(err, context.Canceled) {
		t.Fatalf("Health(canceled) error = %v, want context.Canceled", err)
	}

	if err := store.Close(); err != nil {
		t.Fatalf("Close() unexpected error: %v", err)
	}
	operations := []struct {
		name string
		run  func() error
	}{
		{name: "ListRules", run: func() error { _, err := store.ListRules(ctx); return err }},
		{name: "GetRule", run: func() error { _, err := store.GetRule(ctx, "r"); return err }},
		{name: "SaveRule", run: func() error { return store.SaveRule(ctx, rule) }},
		{name: "DeleteRule", run: func() error { return store.DeleteRule(ctx, "r") }},
		{name: "ListAccessRules", run: func() error { _, err := store.ListAccessRules(ctx); return err }},
		{name: "GetAccessRule", run: func() error { _, err := store.GetAccessRule(ctx, "a"); return err }},
		{name: "SaveAccessRule", run: func() error { return store.SaveAccessRule(ctx, access) }},
		{name: "DeleteAccessRule", run: func() error { return store.DeleteAccessRule(ctx, "a") }},
		{name: "Health", run: func() error { return store.Health(ctx) }},
	}
	for _, op := range operations {
		t.Run(op.name, func(t *testing.T) {
			if err := op.run(); !errors.Is(err, ErrClosed) {
				t.Fatalf("%s() after close error = %v, want ErrClosed", op.name, err)
			}
		})
	}
}

// TestNilArgumentsAndOpenErrors verifies nil and invalid-path errors.
// TestNilArgumentsAndOpenErrors 验证 nil 与无效路径错误。
func TestNilArgumentsAndOpenErrors(t *testing.T) {
	store := openTestStore(t, filepath.Join(t.TempDir(), "rules.db"))
	defer func() { _ = store.Close() }()

	if err := store.SaveRule(context.Background(), nil); !errors.Is(err, ErrOpen) {
		t.Fatalf("SaveRule(nil) error = %v, want ErrOpen", err)
	}
	if err := store.SaveAccessRule(context.Background(), nil); !errors.Is(err, ErrOpen) {
		t.Fatalf("SaveAccessRule(nil) error = %v, want ErrOpen", err)
	}

	missingDir := filepath.Join(t.TempDir(), "missing", "rules.db")
	opened, err := Open(missingDir, nil)
	if opened != nil {
		_ = opened.Close()
		t.Fatal("Open() returned a store for a missing directory")
	}
	if !errors.Is(err, ErrOpen) {
		t.Fatalf("Open() error = %v, want ErrOpen", err)
	}
}

// TestPersistenceAcrossReopen verifies data survives a close/open cycle.
// TestPersistenceAcrossReopen 验证关闭/重新打开后数据仍然存在。
func TestPersistenceAcrossReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "rules.db")
	base := time.Date(2026, 5, 6, 7, 8, 9, 0, time.UTC)
	rule := newForwardRule("persisted-rule", "persisted", base)
	access := newAccessRule("persisted-access", "persisted", 50, base)

	store := openTestStore(t, path)
	t.Cleanup(func() { _ = store.Close() })
	if err := store.SaveRule(context.Background(), rule); err != nil {
		t.Fatalf("SaveRule() unexpected error: %v", err)
	}
	if err := store.SaveAccessRule(context.Background(), access); err != nil {
		t.Fatalf("SaveAccessRule() unexpected error: %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("Close() unexpected error: %v", err)
	}

	reopened := openTestStore(t, path)
	defer func() { _ = reopened.Close() }()

	loadedRule, err := reopened.GetRule(context.Background(), rule.ID)
	if err != nil {
		t.Fatalf("GetRule() after reopen unexpected error: %v", err)
	}
	if loadedRule.Name != rule.Name || !loadedRule.CreatedAt.Equal(rule.CreatedAt) {
		t.Fatalf("GetRule() after reopen = %+v, want %+v", loadedRule, rule)
	}
	loadedAccess, err := reopened.GetAccessRule(context.Background(), access.ID)
	if err != nil {
		t.Fatalf("GetAccessRule() after reopen unexpected error: %v", err)
	}
	if loadedAccess.Name != access.Name || loadedAccess.Priority != access.Priority {
		t.Fatalf("GetAccessRule() after reopen = %+v, want %+v", loadedAccess, access)
	}
}

// TestConcurrentStoreAccess verifies concurrent reads and writes are safe.
// TestConcurrentStoreAccess 验证并发读写安全。
func TestConcurrentStoreAccess(t *testing.T) {
	store := openTestStore(t, filepath.Join(t.TempDir(), "rules.db"))
	defer func() { _ = store.Close() }()
	ctx := context.Background()
	base := time.Date(2026, 6, 7, 8, 9, 10, 0, time.UTC)

	const (
		workers       = 8
		perWorker     = 10
		expectedTotal = workers * perWorker
	)
	errCh := make(chan error, expectedTotal*2)
	var wg sync.WaitGroup

	for w := 0; w < workers; w++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := 0; i < perWorker; i++ {
				seq := worker*perWorker + i
				createdAt := base.Add(time.Duration(seq) * time.Millisecond)
				rule := newForwardRule("rule-"+strconv.Itoa(seq), "rule", createdAt)
				if err := store.SaveRule(ctx, rule); err != nil {
					errCh <- err
					return
				}
				access := newAccessRule("access-"+strconv.Itoa(seq), "access", seq, createdAt)
				if err := store.SaveAccessRule(ctx, access); err != nil {
					errCh <- err
					return
				}
				if _, err := store.ListRules(ctx); err != nil {
					errCh <- err
					return
				}
				if _, err := store.GetAccessRule(ctx, access.ID); err != nil {
					errCh <- err
					return
				}
			}
		}(w)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Errorf("concurrent store operation failed: %v", err)
	}

	rules, err := store.ListRules(ctx)
	if err != nil {
		t.Fatalf("ListRules() unexpected error: %v", err)
	}
	if len(rules) != expectedTotal {
		t.Fatalf("ListRules() = %d rules, want %d", len(rules), expectedTotal)
	}
	accessRules, err := store.ListAccessRules(ctx)
	if err != nil {
		t.Fatalf("ListAccessRules() unexpected error: %v", err)
	}
	if len(accessRules) != expectedTotal {
		t.Fatalf("ListAccessRules() = %d rules, want %d", len(accessRules), expectedTotal)
	}
	if err := store.Health(ctx); err != nil {
		t.Fatalf("Health() unexpected error: %v", err)
	}
}
