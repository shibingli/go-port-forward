// Package storage persists forwarding rules in an embedded bbolt database.
// It does not validate domain rules, start forwarders, or know about HTTP.
// Package storage 在嵌入式 bbolt 数据库中持久化转发规则。
// 它不校验领域规则、不启动转发器，也不感知 HTTP。
package storage

import (
	"context"
	"os"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/shibingli/ydx/errs"
	"github.com/shibingli/ydx/json"
	"github.com/shibingli/ydx/log"
	bolt "go.etcd.io/bbolt"

	"github.com/shibingli/go-port-forward/internal/models"
)

// Bucket and key names are part of the on-disk schema.
// 桶与键名属于磁盘 schema 的一部分。
const (
	// bucketRules stores rule JSON documents keyed by ULID. | bucketRules 以 ULID 为键存储规则 JSON 文档。
	bucketRules = "rules"
	// bucketMeta stores schema metadata. | bucketMeta 存储 schema 元数据。
	bucketMeta = "meta"
	// bucketAccess stores external access rules keyed by ULID. | bucketAccess 以 ULID 为键存储外部访问规则。
	bucketAccess = "access_rules"
	// bucketHosts stores remote hosts keyed by ULID. | bucketHosts 以 ULID 为键存储远程主机。
	bucketHosts = "hosts"
	// bucketHostGroups stores host groups keyed by ULID. | bucketHostGroups 以 ULID 为键存储主机分组。
	bucketHostGroups = "host_groups"
	// keySchemaVersion is the current schema version key. | keySchemaVersion 是当前 schema 版本键。
	keySchemaVersion = "schema_version"
	// MetaKeyRemoteKeyCheck stores a sealed constant that verifies the remote credential key.
	// MetaKeyRemoteKeyCheck 保存用于校验远程凭证主密钥的密封常量。
	MetaKeyRemoteKeyCheck = "remote_key_check"
	// SchemaVersion is the current on-disk schema version. | SchemaVersion 是当前磁盘 schema 版本。
	// Version 2 adds strict bucket validation and scrubs legacy runtime fields.
	// Version 3 adds group backends, health checks, and HTTP routes; older binaries
	// must refuse to open the database to avoid dropping those fields on save.
	// 版本 2 增加严格的桶校验并清理旧版运行期字段。
	// 版本 3 增加群组后端、健康检查与 HTTP 路由；旧二进制必须拒绝打开，避免保存时丢失这些字段。
	SchemaVersion = 3
)

// Storage errors.
// 存储错误。
var (
	// ErrOpen indicates the database could not be opened. | ErrOpen 表示数据库无法打开。
	ErrOpen = errs.New("open rule database failed | 打开规则数据库失败")
	// ErrClosed indicates the database is closed. | ErrClosed 表示数据库已关闭。
	ErrClosed = errs.New("rule database is closed | 规则数据库已关闭")
	// ErrSchemaTooNew indicates a database written by a newer binary. | ErrSchemaTooNew 表示数据库由更新版本写入。
	ErrSchemaTooNew = errs.New("rule database schema is newer than this binary | 规则数据库 schema 高于当前程序")
	// ErrSchemaTooOld indicates a schema version without a migration path. | ErrSchemaTooOld 表示没有迁移路径的 schema 版本。
	ErrSchemaTooOld = errs.New("rule database schema is too old to migrate | 规则数据库 schema 过旧，无法迁移")
	// ErrCorruptDB indicates a versioned database is missing a required bucket. | ErrCorruptDB 表示有版本的数据库缺少必需桶。
	ErrCorruptDB = errs.New("rule database is missing required data | 规则数据库缺少必需数据")
	// ErrCorruptRule indicates a stored rule document cannot be decoded. | ErrCorruptRule 表示存储的规则文档无法解码。
	ErrCorruptRule = errs.New("stored rule is corrupt | 存储的规则已损坏")
	// ErrCorruptAccessRule indicates a stored access rule cannot be decoded.
	// Access rules enforce a security boundary, so callers must fail closed.
	// ErrCorruptAccessRule 表示存储的访问规则无法解码。
	// 访问规则承担安全边界，调用方必须失败关闭。
	ErrCorruptAccessRule = errs.New("stored access rule is corrupt | 存储的访问规则已损坏")
)

// Store is the rule persistence interface.
// Store 是规则持久化接口。
type Store interface {
	// ListRules returns all rules sorted by creation time. | ListRules 返回按创建时间排序的全部规则。
	ListRules(ctx context.Context) ([]*models.ForwardRule, error)
	// GetRule returns one rule by ID. | GetRule 按 ID 返回一条规则。
	GetRule(ctx context.Context, id string) (*models.ForwardRule, error)
	// SaveRule inserts or replaces a rule. | SaveRule 插入或替换规则。
	SaveRule(ctx context.Context, rule *models.ForwardRule) error
	// DeleteRule removes a rule by ID. | DeleteRule 按 ID 删除规则。
	DeleteRule(ctx context.Context, id string) error
	// ListAccessRules returns access rules ordered by priority. | ListAccessRules 返回按优先级排序的访问规则。
	ListAccessRules(ctx context.Context) ([]*models.AccessRule, error)
	// GetAccessRule returns one access rule by ID. | GetAccessRule 按 ID 返回一条访问规则。
	GetAccessRule(ctx context.Context, id string) (*models.AccessRule, error)
	// SaveAccessRule inserts or replaces an access rule. | SaveAccessRule 插入或替换访问规则。
	SaveAccessRule(ctx context.Context, rule *models.AccessRule) error
	// DeleteAccessRule removes an access rule by ID. | DeleteAccessRule 按 ID 删除访问规则。
	DeleteAccessRule(ctx context.Context, id string) error
	// ListHostGroups returns host groups sorted by name. | ListHostGroups 返回按名称排序的主机分组。
	ListHostGroups(ctx context.Context) ([]*models.HostGroup, error)
	// GetHostGroup returns one host group by ID. | GetHostGroup 按 ID 返回主机分组。
	GetHostGroup(ctx context.Context, id string) (*models.HostGroup, error)
	// SaveHostGroup inserts or replaces a host group. | SaveHostGroup 插入或替换主机分组。
	SaveHostGroup(ctx context.Context, group *models.HostGroup) error
	// DeleteHostGroup removes a host group by ID. | DeleteHostGroup 按 ID 删除主机分组。
	DeleteHostGroup(ctx context.Context, id string) error
	// CountHostsInGroup returns the number of hosts in a group. | CountHostsInGroup 返回分组中的主机数。
	CountHostsInGroup(ctx context.Context, groupID string) (int, error)
	// ListHosts returns hosts sorted by name. | ListHosts 返回按名称排序的主机。
	ListHosts(ctx context.Context) ([]*models.Host, error)
	// GetHost returns one host by ID, including encrypted credentials. | GetHost 按 ID 返回主机（含加密凭证）。
	GetHost(ctx context.Context, id string) (*models.Host, error)
	// SaveHost inserts or replaces a host. | SaveHost 插入或替换主机。
	SaveHost(ctx context.Context, host *models.Host) error
	// CompareAndSetHostFingerprint updates a host fingerprint only when the stored
	// value still equals expected, and returns the stored value after the attempt.
	// updatedAt, when non-nil, also advances the host's configuration timestamp.
	// It never creates or resurrects a host.
	// CompareAndSetHostFingerprint 仅在已存指纹仍等于 expected 时更新，并返回尝试后的已存值。
	// updatedAt 非空时同时推进主机配置时间戳。它绝不创建或复活主机。
	CompareAndSetHostFingerprint(ctx context.Context, id, expected, next string, updatedAt *time.Time) (string, error)
	// UpdateHostLastConnected records a connection timestamp without rewriting
	// credentials or validating group references.
	// UpdateHostLastConnected 记录连接时间，不重写凭证，也不校验分组引用。
	UpdateHostLastConnected(ctx context.Context, id string, connectedAt time.Time) error
	// DeleteHost removes a host by ID. | DeleteHost 按 ID 删除主机。
	DeleteHost(ctx context.Context, id string) error
	// GetMeta returns one metadata value and whether it exists.
	// GetMeta 返回一个元数据值及是否存在。
	GetMeta(ctx context.Context, key string) ([]byte, bool, error)
	// SetMeta inserts or replaces one metadata value.
	// SetMeta 插入或替换一个元数据值。
	SetMeta(ctx context.Context, key string, value []byte) error
	// Health verifies the database is open and readable. | Health 校验数据库已打开且可读。
	Health(ctx context.Context) error
	// Close closes the database. | Close 关闭数据库。
	Close() error
}

// boltStore is the bbolt-backed Store implementation.
// boltStore 是基于 bbolt 的 Store 实现。
type boltStore struct {
	// db is the underlying bbolt handle. | db 是底层 bbolt 句柄。
	db *bolt.DB
	// logger records corruption and lifecycle events. | logger 记录损坏与生命周期事件。
	logger *log.Logger
	// closed marks the store as closed. | closed 标记存储已关闭。
	closed atomic.Bool
}

// Open opens or creates the bbolt database at path.
// Open 打开或创建 path 处的 bbolt 数据库。
func Open(path string, logger *log.Logger) (Store, error) {
	db, err := bolt.Open(path, 0o600, &bolt.Options{Timeout: 3 * time.Second})
	if err != nil {
		return nil, errs.WrapDetail(err, ErrOpen, "open %s | 打开 %s 失败", path, path)
	}
	// bbolt applies the mode only when creating the file; tighten an existing database.
	// bbolt 仅在创建文件时应用权限；对已存在数据库再收紧一次。
	if runtime.GOOS != "windows" {
		if chmodErr := os.Chmod(path, 0o600); chmodErr != nil {
			_ = db.Close()
			return nil, errs.WrapDetail(chmodErr, ErrOpen, "tighten %s | 收紧 %s 权限失败", path, path)
		}
	}
	store := &boltStore{db: db, logger: logger}
	if err := store.initialize(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return store, nil
}

// knownBuckets lists every bucket required by the current schema.
// knownBuckets 列出当前 schema 要求的全部桶。
var knownBuckets = []string{bucketRules, bucketAccess, bucketHosts, bucketHostGroups, bucketMeta}

// initialize creates buckets for a new database, migrates older schemas, and
// rejects corruption instead of silently recreating missing buckets.
// initialize 为新数据库创建桶、迁移旧 schema，并拒绝损坏而不是静默重建缺失桶。
func (s *boltStore) initialize() error {
	return s.db.Update(func(tx *bolt.Tx) error {
		meta := tx.Bucket([]byte(bucketMeta))
		if meta == nil {
			if !hasDataBuckets(tx) {
				if _, err := createMissingBuckets(tx); err != nil {
					return errs.WrapDetail(err, ErrOpen, "create database buckets | 创建数据库桶失败")
				}
				return tx.Bucket([]byte(bucketMeta)).Put([]byte(keySchemaVersion), []byte{byte(SchemaVersion)})
			}
			var err error
			meta, err = tx.CreateBucket([]byte(bucketMeta))
			if err != nil {
				return errs.WrapDetail(err, ErrOpen, "create meta bucket | 创建元数据桶失败")
			}
		}

		version := 0
		raw := meta.Get([]byte(keySchemaVersion))
		if raw != nil {
			if len(raw) != 1 {
				return errs.Detail(ErrCorruptDB, "schema_version is corrupt | schema_version 已损坏")
			}
			version = int(raw[0])
		} else if !hasDataBuckets(tx) {
			// A metadata-only database is a fresh install. | 仅含元数据的数据库属于全新安装。
			if _, err := createMissingBuckets(tx); err != nil {
				return errs.WrapDetail(err, ErrOpen, "create database buckets | 创建数据库桶失败")
			}
			return meta.Put([]byte(keySchemaVersion), []byte{byte(SchemaVersion)})
		}

		if version > SchemaVersion {
			return errs.Detail(ErrSchemaTooNew, "found %d, expected %d | 发现 %d，期望 %d", version, SchemaVersion, version, SchemaVersion)
		}
		if version == SchemaVersion {
			if missing := missingBuckets(tx); len(missing) > 0 {
				return errs.Detail(ErrCorruptDB, "missing buckets: %v | 缺少桶：%v", missing, missing)
			}
			return nil
		}
		// Migrations run in ascending order inside this single transaction. |
		// 迁移在同一事务内按升序执行。
		for v := version; v < SchemaVersion; v++ {
			switch v {
			case 0, 1:
				added, err := createMissingBuckets(tx)
				if err != nil {
					return errs.WrapDetail(err, ErrOpen, "migrate schema v%d | 迁移 schema v%d 失败", v, v)
				}
				if len(added) > 0 && s.logger != nil {
					s.logger.Warn("schema migration created missing buckets | schema 迁移创建了缺失桶",
						log.Str("version", strconv.Itoa(v)),
						log.Str("buckets", strings.Join(added, ",")),
					)
				}
				if err := s.scrubRuleRuntime(tx); err != nil {
					return err
				}
			case 2:
				// Optional group fields need no structural migration. | 可选群组字段无需结构迁移。
			default:
				return errs.Detail(ErrSchemaTooOld, "cannot migrate version %d | 无法迁移版本 %d", version, version)
			}
		}
		return meta.Put([]byte(keySchemaVersion), []byte{byte(SchemaVersion)})
	})
}

// hasDataBuckets reports whether any non-metadata bucket exists.
// hasDataBuckets 报告是否存在任何非元数据桶。
func hasDataBuckets(tx *bolt.Tx) bool {
	for _, name := range []string{bucketRules, bucketAccess, bucketHosts, bucketHostGroups} {
		if tx.Bucket([]byte(name)) != nil {
			return true
		}
	}
	return false
}

// missingBuckets returns the names of required buckets that are absent.
// missingBuckets 返回缺失的必需桶名称。
func missingBuckets(tx *bolt.Tx) []string {
	missing := make([]string, 0, len(knownBuckets))
	for _, name := range knownBuckets {
		if tx.Bucket([]byte(name)) == nil {
			missing = append(missing, name)
		}
	}
	return missing
}

// createMissingBuckets creates every required bucket that does not exist.
// createMissingBuckets 创建每个尚不存在的必需桶。
func createMissingBuckets(tx *bolt.Tx) ([]string, error) {
	added := make([]string, 0, len(knownBuckets))
	for _, name := range knownBuckets {
		if tx.Bucket([]byte(name)) != nil {
			continue
		}
		if _, err := tx.CreateBucket([]byte(name)); err != nil {
			return added, err
		}
		added = append(added, name)
	}
	return added, nil
}

// scrubRuleRuntime rewrites stored rules without live runtime fields.
// scrubRuleRuntime 重写已存规则，移除运行期字段。
func (s *boltStore) scrubRuleRuntime(tx *bolt.Tx) error {
	bucket := tx.Bucket([]byte(bucketRules))
	if bucket == nil {
		return nil
	}
	type entry struct {
		key   []byte
		value []byte
	}
	entries := make([]entry, 0, 64)
	if err := bucket.ForEach(func(key, value []byte) error {
		entries = append(entries, entry{key: append([]byte(nil), key...), value: append([]byte(nil), value...)})
		return nil
	}); err != nil {
		return errs.WrapDetail(err, ErrOpen, "scan rules for migration | 扫描规则以迁移失败")
	}
	for _, item := range entries {
		var rule models.ForwardRule
		if err := json.Unmarshal(item.value, &rule); err != nil {
			if s.logger != nil {
				s.logger.Warn("skip corrupt rule during migration | 迁移时跳过损坏规则",
					log.Str("rule_id", string(item.key)),
					log.Err(errs.WrapDetail(err, ErrCorruptRule, "rule %s | 规则 %s", item.key, item.key)),
				)
			}
			continue
		}
		rule.ClearRuntime()
		encoded, err := json.Marshal(&rule)
		if err != nil {
			return errs.WrapDetail(err, ErrOpen, "encode migrated rule %s | 编码迁移规则 %s 失败", item.key, item.key)
		}
		if err := bucket.Put(item.key, encoded); err != nil {
			return errs.WrapDetail(err, ErrOpen, "rewrite migrated rule %s | 重写迁移规则 %s 失败", item.key, item.key)
		}
	}
	return nil
}

// ListRules implements Store.
// ListRules 实现 Store。
func (s *boltStore) ListRules(ctx context.Context) ([]*models.ForwardRule, error) {
	if err := s.ready(ctx); err != nil {
		return nil, err
	}
	rules := make([]*models.ForwardRule, 0, 16)
	err := s.db.View(func(tx *bolt.Tx) error {
		bucket := tx.Bucket([]byte(bucketRules))
		if bucket == nil {
			return nil
		}
		return bucket.ForEach(func(key, value []byte) error {
			var rule models.ForwardRule
			if err := json.Unmarshal(value, &rule); err != nil {
				if s.logger != nil {
					s.logger.Warn("stored forward rule is corrupt | 存储的转发规则已损坏",
						log.Str("rule_id", string(key)),
						log.Err(errs.WrapDetail(err, ErrCorruptRule, "rule %s | 规则 %s", key, key)),
					)
				}
				return nil
			}
			rule.ClearRuntime()
			rules = append(rules, &rule)
			return nil
		})
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(rules, func(i, j int) bool {
		if !rules[i].CreatedAt.Equal(rules[j].CreatedAt) {
			return rules[i].CreatedAt.Before(rules[j].CreatedAt)
		}
		if rules[i].Name != rules[j].Name {
			return rules[i].Name < rules[j].Name
		}
		return rules[i].ID < rules[j].ID
	})
	return rules, nil
}

// GetRule implements Store.
// GetRule 实现 Store。
func (s *boltStore) GetRule(ctx context.Context, id string) (*models.ForwardRule, error) {
	if err := s.ready(ctx); err != nil {
		return nil, err
	}
	var rule models.ForwardRule
	err := s.db.View(func(tx *bolt.Tx) error {
		bucket := tx.Bucket([]byte(bucketRules))
		if bucket == nil {
			return errs.Detail(models.ErrRuleNotFound, "%s | %s", id, id)
		}
		value := bucket.Get([]byte(id))
		if value == nil {
			return errs.Detail(models.ErrRuleNotFound, "%s | %s", id, id)
		}
		if err := json.Unmarshal(value, &rule); err != nil {
			return errs.WrapDetail(err, ErrCorruptRule, "rule %s | 规则 %s", id, id)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	rule.ClearRuntime()
	return &rule, nil
}

// SaveRule implements Store.
// SaveRule 实现 Store。
func (s *boltStore) SaveRule(ctx context.Context, rule *models.ForwardRule) error {
	if rule == nil {
		return errs.Detail(ErrOpen, "rule is nil | 规则为空")
	}
	if err := s.ready(ctx); err != nil {
		return err
	}
	persisted := *rule
	persisted.ClearRuntime()
	value, err := json.Marshal(&persisted)
	if err != nil {
		return errs.WrapDetail(err, ErrOpen, "encode rule %s | 编码规则 %s 失败", rule.ID, rule.ID)
	}
	return s.db.Update(func(tx *bolt.Tx) error {
		bucket := tx.Bucket([]byte(bucketRules))
		if bucket == nil {
			return errs.Detail(ErrOpen, "rules bucket is missing | 规则桶缺失")
		}
		return bucket.Put([]byte(rule.ID), value)
	})
}

// DeleteRule implements Store.
// DeleteRule 实现 Store。
func (s *boltStore) DeleteRule(ctx context.Context, id string) error {
	if err := s.ready(ctx); err != nil {
		return err
	}
	return s.db.Update(func(tx *bolt.Tx) error {
		bucket := tx.Bucket([]byte(bucketRules))
		if bucket == nil {
			return errs.Detail(models.ErrRuleNotFound, "%s | %s", id, id)
		}
		if bucket.Get([]byte(id)) == nil {
			return errs.Detail(models.ErrRuleNotFound, "%s | %s", id, id)
		}
		return bucket.Delete([]byte(id))
	})
}

// Health implements Store.
// Health 实现 Store。
func (s *boltStore) Health(ctx context.Context) error {
	if err := s.ready(ctx); err != nil {
		return err
	}
	return s.db.View(func(tx *bolt.Tx) error {
		if missing := missingBuckets(tx); len(missing) > 0 {
			return errs.Detail(ErrCorruptDB, "missing buckets: %v | 缺少桶：%v", missing, missing)
		}
		meta := tx.Bucket([]byte(bucketMeta))
		raw := meta.Get([]byte(keySchemaVersion))
		if len(raw) != 1 || int(raw[0]) != SchemaVersion {
			return errs.Detail(ErrCorruptDB, "schema_version does not match %d | schema_version 与 %d 不一致", SchemaVersion, SchemaVersion)
		}
		return nil
	})
}

// Close implements Store.
// Close 实现 Store。
func (s *boltStore) Close() error {
	if s.closed.Swap(true) {
		return nil
	}
	return s.db.Close()
}

// ready checks the closed flag and context before touching bbolt.
// ready 在访问 bbolt 前检查关闭标志与上下文。
func (s *boltStore) ready(ctx context.Context) error {
	if s.closed.Load() {
		return ErrClosed
	}
	if ctx != nil {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
		}
	}
	return nil
}

// ListAccessRules implements Store.
// ListAccessRules 实现 Store。
func (s *boltStore) ListAccessRules(ctx context.Context) ([]*models.AccessRule, error) {
	if err := s.ready(ctx); err != nil {
		return nil, err
	}
	rules := make([]*models.AccessRule, 0, 16)
	err := s.db.View(func(tx *bolt.Tx) error {
		bucket := tx.Bucket([]byte(bucketAccess))
		if bucket == nil {
			return nil
		}
		return bucket.ForEach(func(key, value []byte) error {
			var rule models.AccessRule
			if err := json.Unmarshal(value, &rule); err != nil {
				// Access rules enforce a security boundary; never ignore a corrupt rule.
				// 访问规则承担安全边界，绝不可忽略损坏规则。
				if s.logger != nil {
					s.logger.Error("stored access rule is corrupt | 存储的访问规则已损坏",
						log.Str("rule_id", string(key)),
						log.Err(errs.WrapDetail(err, ErrCorruptAccessRule, "access rule %s | 访问规则 %s", key, key)),
					)
				}
				return errs.WrapDetail(err, ErrCorruptAccessRule, "access rule %s | 访问规则 %s", key, key)
			}
			rules = append(rules, &rule)
			return nil
		})
	})
	if err != nil {
		return nil, err
	}
	models.SortAccessRules(rules)
	return rules, nil
}

// GetAccessRule implements Store.
// GetAccessRule 实现 Store。
func (s *boltStore) GetAccessRule(ctx context.Context, id string) (*models.AccessRule, error) {
	if err := s.ready(ctx); err != nil {
		return nil, err
	}
	var rule models.AccessRule
	err := s.db.View(func(tx *bolt.Tx) error {
		bucket := tx.Bucket([]byte(bucketAccess))
		if bucket == nil {
			return errs.Detail(models.ErrRuleNotFound, "%s | %s", id, id)
		}
		value := bucket.Get([]byte(id))
		if value == nil {
			return errs.Detail(models.ErrRuleNotFound, "%s | %s", id, id)
		}
		if err := json.Unmarshal(value, &rule); err != nil {
			return errs.WrapDetail(err, ErrCorruptRule, "access rule %s | 访问规则 %s", id, id)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &rule, nil
}

// SaveAccessRule implements Store.
// SaveAccessRule 实现 Store。
func (s *boltStore) SaveAccessRule(ctx context.Context, rule *models.AccessRule) error {
	if rule == nil {
		return errs.Detail(ErrOpen, "access rule is nil | 访问规则为空")
	}
	if err := s.ready(ctx); err != nil {
		return err
	}
	value, err := json.Marshal(rule)
	if err != nil {
		return errs.WrapDetail(err, ErrOpen, "encode access rule %s | 编码访问规则 %s 失败", rule.ID, rule.ID)
	}
	return s.db.Update(func(tx *bolt.Tx) error {
		bucket := tx.Bucket([]byte(bucketAccess))
		if bucket == nil {
			return errs.Detail(ErrOpen, "access rules bucket is missing | 访问规则桶缺失")
		}
		return bucket.Put([]byte(rule.ID), value)
	})
}

// DeleteAccessRule implements Store.
// DeleteAccessRule 实现 Store。
func (s *boltStore) DeleteAccessRule(ctx context.Context, id string) error {
	if err := s.ready(ctx); err != nil {
		return err
	}
	return s.db.Update(func(tx *bolt.Tx) error {
		bucket := tx.Bucket([]byte(bucketAccess))
		if bucket == nil {
			return errs.Detail(models.ErrRuleNotFound, "%s | %s", id, id)
		}
		if bucket.Get([]byte(id)) == nil {
			return errs.Detail(models.ErrRuleNotFound, "%s | %s", id, id)
		}
		return bucket.Delete([]byte(id))
	})
}

// ListHostGroups implements Store.
// ListHostGroups 实现 Store。
func (s *boltStore) ListHostGroups(ctx context.Context) ([]*models.HostGroup, error) {
	if err := s.ready(ctx); err != nil {
		return nil, err
	}
	groups := make([]*models.HostGroup, 0, 8)
	err := s.db.View(func(tx *bolt.Tx) error {
		bucket := tx.Bucket([]byte(bucketHostGroups))
		if bucket == nil {
			return nil
		}
		return bucket.ForEach(func(key, value []byte) error {
			var group models.HostGroup
			if err := json.Unmarshal(value, &group); err != nil {
				if s.logger != nil {
					s.logger.Warn("stored host group is corrupt | 存储的主机分组已损坏",
						log.Str("group_id", string(key)),
						log.Err(errs.WrapDetail(err, ErrCorruptRule, "host group %s | 主机分组 %s", key, key)),
					)
				}
				return nil
			}
			groups = append(groups, &group)
			return nil
		})
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(groups, func(i, j int) bool {
		if groups[i].Name != groups[j].Name {
			return groups[i].Name < groups[j].Name
		}
		return groups[i].ID < groups[j].ID
	})
	return groups, nil
}

// GetHostGroup implements Store.
// GetHostGroup 实现 Store。
func (s *boltStore) GetHostGroup(ctx context.Context, id string) (*models.HostGroup, error) {
	if err := s.ready(ctx); err != nil {
		return nil, err
	}
	var group models.HostGroup
	err := s.db.View(func(tx *bolt.Tx) error {
		bucket := tx.Bucket([]byte(bucketHostGroups))
		if bucket == nil {
			return errs.Detail(models.ErrHostGroupNotFound, "%s | %s", id, id)
		}
		value := bucket.Get([]byte(id))
		if value == nil {
			return errs.Detail(models.ErrHostGroupNotFound, "%s | %s", id, id)
		}
		if err := json.Unmarshal(value, &group); err != nil {
			return errs.WrapDetail(err, ErrCorruptRule, "host group %s | 主机分组 %s", id, id)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return &group, nil
}

// SaveHostGroup implements Store.
// SaveHostGroup 实现 Store。
func (s *boltStore) SaveHostGroup(ctx context.Context, group *models.HostGroup) error {
	if group == nil {
		return errs.Detail(ErrOpen, "host group is nil | 主机分组为空")
	}
	if err := s.ready(ctx); err != nil {
		return err
	}
	value, err := json.Marshal(group)
	if err != nil {
		return errs.WrapDetail(err, ErrOpen, "encode host group %s | 编码主机分组 %s 失败", group.ID, group.ID)
	}
	return s.db.Update(func(tx *bolt.Tx) error {
		bucket := tx.Bucket([]byte(bucketHostGroups))
		if bucket == nil {
			return errs.Detail(ErrOpen, "host groups bucket is missing | 主机分组桶缺失")
		}
		return bucket.Put([]byte(group.ID), value)
	})
}

// DeleteHostGroup implements Store.
// DeleteHostGroup 实现 Store。
func (s *boltStore) DeleteHostGroup(ctx context.Context, id string) error {
	if err := s.ready(ctx); err != nil {
		return err
	}
	return s.db.Update(func(tx *bolt.Tx) error {
		bucket := tx.Bucket([]byte(bucketHostGroups))
		if bucket == nil {
			return errs.Detail(models.ErrHostGroupNotFound, "%s | %s", id, id)
		}
		if bucket.Get([]byte(id)) == nil {
			return errs.Detail(models.ErrHostGroupNotFound, "%s | %s", id, id)
		}
		// Recheck membership in the same write transaction so a concurrent host insert
		// cannot orphan a host after the group is deleted. | 在同一写事务内复查成员关系，
		// 避免并发插入主机后在分组删除时留下孤儿主机。
		hosts := tx.Bucket([]byte(bucketHosts))
		if hosts != nil {
			membershipErr := hosts.ForEach(func(_, value []byte) error {
				var host models.Host
				if err := json.Unmarshal(value, &host); err != nil {
					return nil
				}
				if host.GroupID == id {
					return errs.Detail(models.ErrHostGroupNotEmpty, "%s | %s", id, id)
				}
				return nil
			})
			if membershipErr != nil {
				return membershipErr
			}
		}
		return bucket.Delete([]byte(id))
	})
}

// CountHostsInGroup implements Store.
// CountHostsInGroup 实现 Store。
func (s *boltStore) CountHostsInGroup(ctx context.Context, groupID string) (int, error) {
	if err := s.ready(ctx); err != nil {
		return 0, err
	}
	count := 0
	err := s.db.View(func(tx *bolt.Tx) error {
		bucket := tx.Bucket([]byte(bucketHosts))
		if bucket == nil {
			return nil
		}
		return bucket.ForEach(func(_, value []byte) error {
			var host models.Host
			if err := json.Unmarshal(value, &host); err != nil {
				return nil
			}
			if host.GroupID == groupID {
				count++
			}
			return nil
		})
	})
	return count, err
}

// ListHosts implements Store.
// ListHosts 实现 Store。
func (s *boltStore) ListHosts(ctx context.Context) ([]*models.Host, error) {
	if err := s.ready(ctx); err != nil {
		return nil, err
	}
	hosts := make([]*models.Host, 0, 16)
	err := s.db.View(func(tx *bolt.Tx) error {
		bucket := tx.Bucket([]byte(bucketHosts))
		if bucket == nil {
			return nil
		}
		return bucket.ForEach(func(key, value []byte) error {
			var host models.Host
			if err := json.Unmarshal(value, &host); err != nil {
				if s.logger != nil {
					s.logger.Warn("stored host is corrupt | 存储的主机已损坏",
						log.Str("host_id", string(key)),
						log.Err(errs.WrapDetail(err, ErrCorruptRule, "host %s | 主机 %s", key, key)),
					)
				}
				return nil
			}
			if host.HasPassword = host.PasswordEnc != ""; host.HasPassword {
			}
			if host.HasPrivateKey = host.PrivateKeyEnc != ""; host.HasPrivateKey {
			}
			hosts = append(hosts, &host)
			return nil
		})
	})
	if err != nil {
		return nil, err
	}
	sort.Slice(hosts, func(i, j int) bool {
		if hosts[i].Name != hosts[j].Name {
			return hosts[i].Name < hosts[j].Name
		}
		if !hosts[i].CreatedAt.Equal(hosts[j].CreatedAt) {
			return hosts[i].CreatedAt.Before(hosts[j].CreatedAt)
		}
		return hosts[i].ID < hosts[j].ID
	})
	return hosts, nil
}

// GetHost implements Store.
// GetHost 实现 Store。
func (s *boltStore) GetHost(ctx context.Context, id string) (*models.Host, error) {
	if err := s.ready(ctx); err != nil {
		return nil, err
	}
	var host models.Host
	err := s.db.View(func(tx *bolt.Tx) error {
		bucket := tx.Bucket([]byte(bucketHosts))
		if bucket == nil {
			return errs.Detail(models.ErrHostNotFound, "%s | %s", id, id)
		}
		value := bucket.Get([]byte(id))
		if value == nil {
			return errs.Detail(models.ErrHostNotFound, "%s | %s", id, id)
		}
		if err := json.Unmarshal(value, &host); err != nil {
			return errs.WrapDetail(err, ErrCorruptRule, "host %s | 主机 %s", id, id)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	host.HasPassword = host.PasswordEnc != ""
	host.HasPrivateKey = host.PrivateKeyEnc != ""
	return &host, nil
}

// SaveHost implements Store.
// SaveHost 实现 Store。
func (s *boltStore) SaveHost(ctx context.Context, host *models.Host) error {
	if host == nil {
		return errs.Detail(ErrOpen, "host is nil | 主机为空")
	}
	if err := s.ready(ctx); err != nil {
		return err
	}
	value, err := json.Marshal(host)
	if err != nil {
		return errs.WrapDetail(err, ErrOpen, "encode host %s | 编码主机 %s 失败", host.ID, host.ID)
	}
	return s.db.Update(func(tx *bolt.Tx) error {
		bucket := tx.Bucket([]byte(bucketHosts))
		if bucket == nil {
			return errs.Detail(ErrOpen, "hosts bucket is missing | 主机桶缺失")
		}
		if host.GroupID != "" {
			groups := tx.Bucket([]byte(bucketHostGroups))
			if groups == nil || groups.Get([]byte(host.GroupID)) == nil {
				return errs.Detail(models.ErrHostGroupNotFound, "%s | %s", host.GroupID, host.GroupID)
			}
		}
		return bucket.Put([]byte(host.ID), value)
	})
}

// DeleteHost implements Store.
// DeleteHost 实现 Store。
func (s *boltStore) DeleteHost(ctx context.Context, id string) error {
	if err := s.ready(ctx); err != nil {
		return err
	}
	return s.db.Update(func(tx *bolt.Tx) error {
		bucket := tx.Bucket([]byte(bucketHosts))
		if bucket == nil {
			return errs.Detail(models.ErrHostNotFound, "%s | %s", id, id)
		}
		if bucket.Get([]byte(id)) == nil {
			return errs.Detail(models.ErrHostNotFound, "%s | %s", id, id)
		}
		return bucket.Delete([]byte(id))
	})
}

// CompareAndSetHostFingerprint implements Store.
// CompareAndSetHostFingerprint 实现 Store。
func (s *boltStore) CompareAndSetHostFingerprint(ctx context.Context, id, expected, next string, updatedAt *time.Time) (string, error) {
	if err := s.ready(ctx); err != nil {
		return "", err
	}
	var current string
	err := s.db.Update(func(tx *bolt.Tx) error {
		bucket := tx.Bucket([]byte(bucketHosts))
		if bucket == nil {
			return errs.Detail(models.ErrHostNotFound, "%s | %s", id, id)
		}
		value := bucket.Get([]byte(id))
		if value == nil {
			return errs.Detail(models.ErrHostNotFound, "%s | %s", id, id)
		}
		var host models.Host
		if err := json.Unmarshal(value, &host); err != nil {
			return errs.WrapDetail(err, ErrCorruptRule, "host %s | 主机 %s", id, id)
		}
		current = host.Fingerprint
		if current != expected {
			return nil
		}
		host.Fingerprint = next
		if updatedAt != nil {
			host.UpdatedAt = updatedAt.UTC()
		}
		host.HasPassword = host.PasswordEnc != ""
		host.HasPrivateKey = host.PrivateKeyEnc != ""
		encoded, err := json.Marshal(&host)
		if err != nil {
			return errs.WrapDetail(err, ErrOpen, "encode host %s | 编码主机 %s 失败", id, id)
		}
		if err := bucket.Put([]byte(id), encoded); err != nil {
			return errs.WrapDetail(err, ErrOpen, "write host %s | 写入主机 %s 失败", id, id)
		}
		current = next
		return nil
	})
	return current, err
}

// UpdateHostLastConnected implements Store.
// UpdateHostLastConnected 实现 Store。
func (s *boltStore) UpdateHostLastConnected(ctx context.Context, id string, connectedAt time.Time) error {
	if err := s.ready(ctx); err != nil {
		return err
	}
	return s.db.Update(func(tx *bolt.Tx) error {
		bucket := tx.Bucket([]byte(bucketHosts))
		if bucket == nil {
			return errs.Detail(models.ErrHostNotFound, "%s | %s", id, id)
		}
		value := bucket.Get([]byte(id))
		if value == nil {
			return errs.Detail(models.ErrHostNotFound, "%s | %s", id, id)
		}
		var host models.Host
		if err := json.Unmarshal(value, &host); err != nil {
			return errs.WrapDetail(err, ErrCorruptRule, "host %s | 主机 %s", id, id)
		}
		host.LastConnectedAt = connectedAt.UTC()
		host.HasPassword = host.PasswordEnc != ""
		host.HasPrivateKey = host.PrivateKeyEnc != ""
		encoded, err := json.Marshal(&host)
		if err != nil {
			return errs.WrapDetail(err, ErrOpen, "encode host %s | 编码主机 %s 失败", id, id)
		}
		if err := bucket.Put([]byte(id), encoded); err != nil {
			return errs.WrapDetail(err, ErrOpen, "write host %s | 写入主机 %s 失败", id, id)
		}
		return nil
	})
}

// GetMeta implements Store.
// GetMeta 实现 Store。
func (s *boltStore) GetMeta(ctx context.Context, key string) ([]byte, bool, error) {
	if err := s.ready(ctx); err != nil {
		return nil, false, err
	}
	if strings.TrimSpace(key) == "" {
		return nil, false, errs.Detail(ErrOpen, "meta key is empty | 元数据键为空")
	}
	var value []byte
	found := false
	err := s.db.View(func(tx *bolt.Tx) error {
		bucket := tx.Bucket([]byte(bucketMeta))
		if bucket == nil {
			return nil
		}
		if raw := bucket.Get([]byte(key)); raw != nil {
			value = append([]byte(nil), raw...)
			found = true
		}
		return nil
	})
	return value, found, err
}

// SetMeta implements Store.
// SetMeta 实现 Store。
func (s *boltStore) SetMeta(ctx context.Context, key string, value []byte) error {
	if err := s.ready(ctx); err != nil {
		return err
	}
	if strings.TrimSpace(key) == "" {
		return errs.Detail(ErrOpen, "meta key is empty | 元数据键为空")
	}
	copied := append([]byte(nil), value...)
	return s.db.Update(func(tx *bolt.Tx) error {
		bucket := tx.Bucket([]byte(bucketMeta))
		if bucket == nil {
			return errs.Detail(ErrCorruptDB, "meta bucket is missing | 元数据桶缺失")
		}
		return bucket.Put([]byte(key), copied)
	})
}
