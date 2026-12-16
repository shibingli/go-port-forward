package remote

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/shibingli/ydx/errs"

	"github.com/shibingli/go-port-forward/internal/models"
)

// ListGroups returns all host groups sorted by the storage layer.
// ListGroups 返回由存储层排序的全部主机分组。
func (s *Service) ListGroups(ctx context.Context) ([]*models.HostGroup, error) {
	if s == nil || s.store == nil {
		return nil, ErrClosed
	}
	return s.store.ListHostGroups(ctx)
}

// CreateGroup validates and persists a new host group.
// CreateGroup 校验并持久化新的主机分组。
func (s *Service) CreateGroup(ctx context.Context, req *models.CreateHostGroupRequest) (*models.HostGroup, error) {
	if s == nil || s.store == nil {
		return nil, ErrClosed
	}
	if req == nil {
		return nil, errs.Detail(models.ErrInvalidHostGroup, "request is required | 请求不能为空")
	}
	now := time.Now().UTC()
	group := &models.HostGroup{
		ID:          models.NewID(),
		Name:        req.Name,
		Description: req.Description,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	if err := models.NormalizeAndValidateHostGroup(group); err != nil {
		return nil, err
	}
	if err := s.store.SaveHostGroup(ctx, group); err != nil {
		return nil, err
	}
	return group, nil
}

// UpdateGroup applies a partial update to an existing host group.
// UpdateGroup 对现有主机分组应用局部更新。
func (s *Service) UpdateGroup(ctx context.Context, id string, req *models.UpdateHostGroupRequest) (*models.HostGroup, error) {
	if s == nil || s.store == nil {
		return nil, ErrClosed
	}
	if req == nil {
		return nil, errs.Detail(models.ErrInvalidHostGroup, "request is required | 请求不能为空")
	}
	if !models.ValidID(id) {
		return nil, errs.Detail(models.ErrHostGroupNotFound, "%s | %s", id, id)
	}
	group, err := s.store.GetHostGroup(ctx, id)
	if err != nil {
		return nil, groupNotFound(err, id)
	}
	models.ApplyHostGroupUpdate(group, req)
	if err := models.NormalizeAndValidateHostGroup(group); err != nil {
		return nil, err
	}
	group.UpdatedAt = time.Now().UTC()
	if err := s.store.SaveHostGroup(ctx, group); err != nil {
		return nil, err
	}
	return group, nil
}

// DeleteGroup removes an empty host group. A non-empty group returns
// models.ErrHostGroupNotEmpty without deleting anything.
// DeleteGroup 删除空主机分组。非空分组返回 models.ErrHostGroupNotEmpty 且不删除任何内容。
func (s *Service) DeleteGroup(ctx context.Context, id string) error {
	if s == nil || s.store == nil {
		return ErrClosed
	}
	if !models.ValidID(id) {
		return errs.Detail(models.ErrHostGroupNotFound, "%s | %s", id, id)
	}
	count, err := s.store.CountHostsInGroup(ctx, id)
	if err != nil {
		return err
	}
	if count > 0 {
		return errs.Detail(models.ErrHostGroupNotEmpty, "%s contains %d hosts | %s 包含 %d 台主机", id, count, id, count)
	}
	if err := s.store.DeleteHostGroup(ctx, id); err != nil {
		return groupNotFound(err, id)
	}
	return nil
}

// groupNotFound maps storage failures on a group lookup to the stable sentinel.
// groupNotFound 把分组查询的存储失败映射为稳定哨兵。
func groupNotFound(err error, id string) error {
	if err == nil {
		return nil
	}
	if errorsIsHostGroupNotFound(err) {
		return errs.Detail(models.ErrHostGroupNotFound, "%s | %s", id, id)
	}
	return err
}

// errorsIsHostGroupNotFound reports whether err carries ErrHostGroupNotFound.
// errorsIsHostGroupNotFound 报告 err 是否携带 ErrHostGroupNotFound。
func errorsIsHostGroupNotFound(err error) bool {
	return errors.Is(err, models.ErrHostGroupNotFound)
}

// normalizeSearchText lowercases and trims text for case-insensitive matching.
// normalizeSearchText 为不区分大小写匹配而转小写并去除首尾空白。
func normalizeSearchText(text string) string {
	return strings.ToLower(strings.TrimSpace(text))
}
