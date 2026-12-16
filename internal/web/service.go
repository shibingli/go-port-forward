package web

import (
	"context"

	"github.com/shibingli/ydx/router"

	"github.com/shibingli/go-port-forward/internal/access"
	"github.com/shibingli/go-port-forward/internal/models"
)

// RuleService is the forwarding manager surface consumed by the HTTP API.
// RuleService 是 HTTP API 使用的转发管理器表面。
type RuleService interface {
	// ListRules returns all rules with live runtime fields. | ListRules 返回带实时运行字段的全部规则。
	ListRules(ctx context.Context) ([]*models.ForwardRule, error)
	// GetRule returns one rule. | GetRule 返回一条规则。
	GetRule(ctx context.Context, id string) (*models.ForwardRule, error)
	// AddRule creates and optionally starts a rule. | AddRule 创建并按需启动规则。
	AddRule(ctx context.Context, req *models.CreateRuleRequest) (*models.ForwardRule, error)
	// UpdateRule applies a partial update. | UpdateRule 应用局部更新。
	UpdateRule(ctx context.Context, id string, req *models.UpdateRuleRequest) (*models.ForwardRule, error)
	// DeleteRule removes a rule. | DeleteRule 删除规则。
	DeleteRule(ctx context.Context, id string) error
	// ToggleRule enables or disables a rule. | ToggleRule 启用或禁用规则。
	ToggleRule(ctx context.Context, id string, enabled bool) (*models.ForwardRule, error)
	// ReplaceCertificate installs a temporary certificate on a live HTTPS rule. | ReplaceCertificate 在活动 HTTPS 规则上安装临时证书。
	ReplaceCertificate(ctx context.Context, id, certPEM, keyPEM string) (*models.ForwardRule, error)
	// ClearCertificate removes a temporary certificate from a live HTTPS rule. | ClearCertificate 从活动 HTTPS 规则移除临时证书。
	ClearCertificate(ctx context.Context, id string) (*models.ForwardRule, error)
	// Snapshot returns rules and aggregate statistics. | Snapshot 返回规则与聚合统计。
	Snapshot(ctx context.Context) ([]*models.ForwardRule, *models.Stats, error)
	// Diagnostics returns the manager diagnostics snapshot. | Diagnostics 返回管理器诊断快照。
	Diagnostics(ctx context.Context) (*models.ManagerDiagnostics, error)
	// PoolStats returns the UDP worker pool snapshot. | PoolStats 返回 UDP worker 池快照。
	PoolStats() models.PoolDiagnostics
	// Health verifies storage is usable. | Health 校验存储可用。
	Health(ctx context.Context) error
}

// AccessService is the access rule service surface consumed by the HTTP API.
// AccessService 是 HTTP API 使用的访问规则服务表面。
type AccessService interface {
	// List returns access rules ordered by priority. | List 返回按优先级排序的访问规则。
	List(ctx context.Context) ([]*models.AccessRule, error)
	// Get returns one access rule. | Get 返回一条访问规则。
	Get(ctx context.Context, id string) (*models.AccessRule, error)
	// Create creates an access rule. | Create 创建访问规则。
	Create(ctx context.Context, req *models.CreateAccessRuleRequest) (*models.AccessRule, error)
	// Update updates an access rule. | Update 更新访问规则。
	Update(ctx context.Context, id string, req *models.UpdateAccessRuleRequest) (*models.AccessRule, error)
	// Delete removes an access rule. | Delete 删除访问规则。
	Delete(ctx context.Context, id string) error
	// Status returns the compiled access status. | Status 返回编译后的访问状态。
	Status() access.Status
	// Controller returns the evaluation controller. | Controller 返回求值控制器。
	Controller() *access.Controller
}

// RemoteService is the remote host control surface consumed by the HTTP API.
// RemoteService 是 HTTP API 使用的远程主机控制表面。
type RemoteService interface {
	// ListGroups returns host groups. | ListGroups 返回主机分组。
	ListGroups(ctx context.Context) ([]*models.HostGroup, error)
	// CreateGroup creates a host group. | CreateGroup 创建主机分组。
	CreateGroup(ctx context.Context, req *models.CreateHostGroupRequest) (*models.HostGroup, error)
	// UpdateGroup updates a host group. | UpdateGroup 更新主机分组。
	UpdateGroup(ctx context.Context, id string, req *models.UpdateHostGroupRequest) (*models.HostGroup, error)
	// DeleteGroup deletes an empty host group. | DeleteGroup 删除空主机分组。
	DeleteGroup(ctx context.Context, id string) error
	// ListHosts returns hosts filtered by query and group. | ListHosts 按查询与分组返回主机。
	ListHosts(ctx context.Context, query, groupID string) ([]*models.Host, error)
	// GetHost returns one host. | GetHost 返回一台主机。
	GetHost(ctx context.Context, id string) (*models.Host, error)
	// ResetFingerprint clears the pinned SSH host key fingerprint. | ResetFingerprint 清空固定的 SSH 主机密钥指纹。
	ResetFingerprint(ctx context.Context, id string) (*models.Host, error)
	// CreateHost creates a host with encrypted credentials. | CreateHost 创建带加密凭证的主机。
	CreateHost(ctx context.Context, req *models.CreateHostRequest) (*models.Host, error)
	// UpdateHost updates a host. | UpdateHost 更新主机。
	UpdateHost(ctx context.Context, id string, req *models.UpdateHostRequest) (*models.Host, error)
	// DeleteHost deletes a host. | DeleteHost 删除主机。
	DeleteHost(ctx context.Context, id string) error
	// RDPFile renders an .rdp launch file. | RDPFile 生成 .rdp 启动文件。
	RDPFile(ctx context.Context, id string) (filename string, content []byte, err error)
	// HandleSSH upgrades an SSH terminal WebSocket. | HandleSSH 升级 SSH 终端 WebSocket。
	HandleSSH(c *router.Ctx)
	// HandleVNC upgrades a VNC WebSocket. | HandleVNC 升级 VNC WebSocket。
	HandleVNC(c *router.Ctx)
	// HandleRDP upgrades an IronRDP WebSocket. | HandleRDP 升级 IronRDP WebSocket。
	HandleRDP(c *router.Ctx)
	// Shutdown closes active remote sessions. | Shutdown 关闭活动远程会话。
	Shutdown(ctx context.Context) error
}
