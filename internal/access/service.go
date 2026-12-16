package access

import (
	"context"
	"errors"
	"sync"
	"time"

	"github.com/shibingli/ydx/errs"
	"github.com/shibingli/ydx/log"

	"github.com/shibingli/go-port-forward/internal/models"
	"github.com/shibingli/go-port-forward/internal/storage"
)

// ErrRuleNotFound indicates an access rule does not exist.
// ErrRuleNotFound 表示访问规则不存在。
var ErrRuleNotFound = errs.New("access rule not found | 访问规则不存在")

// Service owns access rule persistence and the compiled evaluation snapshot.
// All mutations are serialized so a delete can never be resurrected by an
// in-flight update, and reloads are installed in commit order.
// Service 拥有访问规则持久化与编译后的求值快照。
// 所有变更串行化，避免进行中的更新复活已删除规则，并保证快照按提交顺序安装。
type Service struct {
	// mu serializes create, update, delete, and reload. | mu 串行化创建、更新、删除与重载。
	mu sync.Mutex
	// store persists access rules. | store 持久化访问规则。
	store storage.Store
	// controller evaluates access rules. | controller 求值访问规则。
	controller *Controller
	// logger records lifecycle events. | logger 记录生命周期事件。
	logger *log.Logger
}

// NewService builds an access service and loads rules into the controller.
// NewService 构建访问服务并把规则加载到控制器。
func NewService(ctx context.Context, store storage.Store, controller *Controller, logger *log.Logger) (*Service, error) {
	service := &Service{store: store, controller: controller, logger: logger}
	if err := service.Reload(ctx); err != nil {
		return nil, err
	}
	return service, nil
}

// Controller returns the evaluation controller.
// Controller 返回求值控制器。
func (s *Service) Controller() *Controller {
	if s == nil {
		return nil
	}
	return s.controller
}

// Reload recompiles rules from storage.
// Reload 从存储重新编译规则。
func (s *Service) Reload(ctx context.Context) error {
	if s == nil || s.store == nil {
		return errs.Detail(ErrRuleNotFound, "access store is unavailable | 访问规则存储不可用")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.reloadLocked(ctx)
}

// reloadLocked reloads and installs rules; s.mu must be held.
// reloadLocked 重载并安装规则；调用方必须持有 s.mu。
func (s *Service) reloadLocked(ctx context.Context) error {
	rules, err := s.store.ListAccessRules(ctx)
	if err != nil {
		return err
	}
	return s.controller.Replace(rules)
}

// List returns access rules ordered by priority.
// List 返回按优先级排序的访问规则。
func (s *Service) List(ctx context.Context) ([]*models.AccessRule, error) {
	if s == nil || s.store == nil {
		return nil, ErrRuleNotFound
	}
	return s.store.ListAccessRules(ctx)
}

// Get returns one access rule.
// Get 返回一条访问规则。
func (s *Service) Get(ctx context.Context, id string) (*models.AccessRule, error) {
	if s == nil || s.store == nil {
		return nil, ErrRuleNotFound
	}
	rule, err := s.store.GetAccessRule(ctx, id)
	if err != nil {
		if errors.Is(err, models.ErrRuleNotFound) {
			return nil, errs.Wrap(err, ErrRuleNotFound)
		}
		return nil, err
	}
	return rule, nil
}

// Create validates, persists, and compiles a new access rule.
// Create 校验、持久化并编译新访问规则。
func (s *Service) Create(ctx context.Context, req *models.CreateAccessRuleRequest) (*models.AccessRule, error) {
	if s == nil || s.store == nil {
		return nil, ErrRuleNotFound
	}
	if err := req.NormalizeAndValidate(); err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	rule := &models.AccessRule{
		ID:        models.NewID(),
		Name:      req.Name,
		Action:    req.Action,
		Type:      req.Type,
		Field:     req.Field,
		Value:     req.Value,
		Priority:  req.PriorityValue(),
		Enabled:   req.EnabledValue(),
		CreatedAt: now,
		UpdatedAt: now,
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	rules, err := s.store.ListAccessRules(ctx)
	if err != nil {
		return nil, err
	}
	prospective := append(append([]*models.AccessRule(nil), rules...), rule)
	models.SortAccessRules(prospective)
	// Compile before persisting so an invalid rule never reaches the database.
	// 先编译再持久化，确保无效规则不会写入数据库。
	if err := s.controller.Validate(prospective); err != nil {
		return nil, err
	}
	if err := s.store.SaveAccessRule(ctx, rule); err != nil {
		return nil, err
	}
	if err := s.controller.Replace(prospective); err != nil {
		return nil, err
	}
	return rule, nil
}

// Update applies a partial update, persists, and recompiles.
// Update 应用局部更新、持久化并重新编译。
func (s *Service) Update(ctx context.Context, id string, req *models.UpdateAccessRuleRequest) (*models.AccessRule, error) {
	if s == nil || s.store == nil {
		return nil, ErrRuleNotFound
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	current, err := s.store.GetAccessRule(ctx, id)
	if err != nil {
		if errors.Is(err, models.ErrRuleNotFound) {
			return nil, errs.Wrap(err, ErrRuleNotFound)
		}
		return nil, err
	}
	models.ApplyAccessUpdate(current, req)
	current.UpdatedAt = time.Now().UTC()
	if err := models.NormalizeAndValidateAccessRule(current); err != nil {
		return nil, err
	}
	rules, err := s.store.ListAccessRules(ctx)
	if err != nil {
		return nil, err
	}
	replaced := false
	for index, rule := range rules {
		if rule != nil && rule.ID == id {
			rules[index] = current
			replaced = true
			break
		}
	}
	if !replaced {
		return nil, errs.Detail(ErrRuleNotFound, "%s | %s", id, id)
	}
	models.SortAccessRules(rules)
	if err := s.controller.Validate(rules); err != nil {
		return nil, err
	}
	if err := s.store.SaveAccessRule(ctx, current); err != nil {
		return nil, err
	}
	if err := s.controller.Replace(rules); err != nil {
		return nil, err
	}
	return current, nil
}

// Delete removes an access rule and recompiles the remaining set.
// Delete 删除访问规则并重新编译剩余集合。
func (s *Service) Delete(ctx context.Context, id string) error {
	if s == nil || s.store == nil {
		return ErrRuleNotFound
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	rules, err := s.store.ListAccessRules(ctx)
	if err != nil {
		return err
	}
	remaining := make([]*models.AccessRule, 0, len(rules))
	found := false
	for _, rule := range rules {
		if rule == nil {
			continue
		}
		if rule.ID == id {
			found = true
			continue
		}
		remaining = append(remaining, rule)
	}
	if !found {
		return errs.Detail(ErrRuleNotFound, "%s | %s", id, id)
	}
	if err := s.controller.Validate(remaining); err != nil {
		return err
	}
	if err := s.store.DeleteAccessRule(ctx, id); err != nil {
		if errors.Is(err, models.ErrRuleNotFound) {
			return errs.Wrap(err, ErrRuleNotFound)
		}
		return err
	}
	return s.controller.Replace(remaining)
}

// Status returns the compiled access status.
// Status 返回编译后的访问状态。
func (s *Service) Status() Status {
	if s == nil {
		return Status{}
	}
	return s.controller.Status()
}
