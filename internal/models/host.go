package models

import (
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/shibingli/ydx/errs"
	"github.com/shibingli/ydx/regexpx"
)

// HostProtocol is the remote control protocol of a host.
// HostProtocol 是主机的远程控制协议。
type HostProtocol string

const (
	// HostProtocolSSH is an SSH shell. | HostProtocolSSH 是 SSH Shell。
	HostProtocolSSH HostProtocol = "ssh"
	// HostProtocolRDP is a Windows Remote Desktop host. | HostProtocolRDP 是 Windows 远程桌面主机。
	HostProtocolRDP HostProtocol = "rdp"
	// HostProtocolVNC is a VNC host. | HostProtocolVNC 是 VNC 主机。
	HostProtocolVNC HostProtocol = "vnc"
)

// HostAuthType is the credential type used for SSH.
// HostAuthType 是 SSH 使用的凭证类型。
type HostAuthType string

const (
	// HostAuthNone means no stored credential (for example VNC with interactive prompt). | HostAuthNone 表示不存储凭证（例如 VNC 交互输入）。
	HostAuthNone HostAuthType = "none"
	// HostAuthPassword uses a password. | HostAuthPassword 使用密码。
	HostAuthPassword HostAuthType = "password"
	// HostAuthKey uses an OpenSSH private key. | HostAuthKey 使用 OpenSSH 私钥。
	HostAuthKey HostAuthType = "key"
)

// Host validation errors.
// 主机校验错误。
var (
	// ErrInvalidHost indicates invalid host input. | ErrInvalidHost 表示无效主机输入。
	ErrInvalidHost = errs.New("invalid host | 无效主机")
	// ErrInvalidHostGroup indicates invalid host group input. | ErrInvalidHostGroup 表示无效主机分组输入。
	ErrInvalidHostGroup = errs.New("invalid host group | 无效主机分组")
	// ErrHostNotFound indicates the host does not exist. | ErrHostNotFound 表示主机不存在。
	ErrHostNotFound = errs.New("host not found | 主机不存在")
	// ErrHostGroupNotFound indicates the host group does not exist. | ErrHostGroupNotFound 表示主机分组不存在。
	ErrHostGroupNotFound = errs.New("host group not found | 主机分组不存在")
	// ErrHostGroupNotEmpty indicates a host group still contains hosts. | ErrHostGroupNotEmpty 表示主机分组仍包含主机。
	ErrHostGroupNotEmpty = errs.New("host group is not empty | 主机分组非空")
	// ErrHostProtocol indicates an unsupported host protocol. | ErrHostProtocol 表示不受支持的主机协议。
	ErrHostProtocol = errs.New("unsupported host protocol | 不支持的主机协议")
)

const (
	// MaxHostNameLen is the maximum host name length in runes. | MaxHostNameLen 是主机名称最大字符数。
	MaxHostNameLen = 64
	// MaxHostGroupNameLen is the maximum group name length in runes. | MaxHostGroupNameLen 是分组名称最大字符数。
	MaxHostGroupNameLen = 64
	// MaxHostTags is the maximum number of tags per host. | MaxHostTags 是每台主机的最大标签数。
	MaxHostTags = 16
	// MaxHostTagLen is the maximum tag length in runes. | MaxHostTagLen 是标签最大字符数。
	MaxHostTagLen = 32
)

var tagPattern = regexpx.MustCompile(`^[A-Za-z0-9._-]+$`)

// HostGroup groups hosts for filtering and navigation.
// HostGroup 对主机进行分组以便过滤与导航。
type HostGroup struct {
	// CreatedAt is the UTC creation time. | CreatedAt 是 UTC 创建时间。
	CreatedAt time.Time `json:"created_at"`
	// UpdatedAt is the UTC last update time. | UpdatedAt 是 UTC 最近更新时间。
	UpdatedAt time.Time `json:"updated_at"`
	// ID is the immutable ULID. | ID 是不可变 ULID。
	ID string `json:"id"`
	// Name is the human-readable group name. | Name 是用户可读分组名称。
	Name string `json:"name"`
	// Description is an optional note. | Description 是可选说明。
	Description string `json:"description"`
}

// Host is a remote control target.
// Secrets are stored encrypted and never serialized by JSON.
// Host 是远程控制目标。
// 密钥材料加密存储，且绝不通过 JSON 序列化。
type Host struct {
	// CreatedAt is the UTC creation time. | CreatedAt 是 UTC 创建时间。
	CreatedAt time.Time `json:"created_at"`
	// UpdatedAt is the UTC last update time. | UpdatedAt 是 UTC 最近更新时间。
	UpdatedAt time.Time `json:"updated_at"`
	// LastConnectedAt is the last successful connection time. | LastConnectedAt 是最近成功连接时间。
	LastConnectedAt time.Time `json:"last_connected_at,omitzero"`
	// ID is the immutable ULID. | ID 是不可变 ULID。
	ID string `json:"id"`
	// GroupID is the optional owning group. | GroupID 是可选所属分组。
	GroupID string `json:"group_id"`
	// Name is the human-readable host name. | Name 是用户可读主机名称。
	Name string `json:"name"`
	// Address is the host name or IP. | Address 是主机名或 IP。
	Address string `json:"address"`
	// Protocol is ssh, rdp, or vnc. | Protocol 为 ssh、rdp 或 vnc。
	Protocol HostProtocol `json:"protocol"`
	// Username is the remote account. | Username 是远程账号。
	Username string `json:"username"`
	// AuthType is none, password, or key. | AuthType 为 none、password 或 key。
	AuthType HostAuthType `json:"auth_type"`
	// Description is an optional note. | Description 是可选说明。
	Description string `json:"description"`
	// Tags are searchable labels. | Tags 是可检索标签。
	Tags []string `json:"tags"`
	// Port is the remote TCP port. | Port 是远程 TCP 端口。
	Port int `json:"port"`
	// Fingerprint pins the SSH host key SHA-256 fingerprint (TOFU). | Fingerprint 固定 SSH 主机密钥 SHA-256 指纹（首次信任）。
	Fingerprint string `json:"fingerprint,omitempty"`
	// PasswordEnc is the SM4-GCM encrypted password; API handlers must return HostView. | PasswordEnc 是 SM4-GCM 加密密码；API 处理器必须返回 HostView。
	PasswordEnc string `json:"password_enc,omitempty"`
	// PrivateKeyEnc is the SM4-GCM encrypted private key; API handlers must return HostView. | PrivateKeyEnc 是 SM4-GCM 加密私钥；API 处理器必须返回 HostView。
	PrivateKeyEnc string `json:"private_key_enc,omitempty"`
	// PassphraseEnc is the SM4-GCM encrypted key passphrase. | PassphraseEnc 是 SM4-GCM 加密私钥口令。
	PassphraseEnc string `json:"passphrase_enc,omitempty"`
	// HasPassword reports whether a password is stored. | HasPassword 表示是否存储密码。
	HasPassword bool `json:"has_password"`
	// HasPrivateKey reports whether a private key is stored. | HasPrivateKey 表示是否存储私钥。
	HasPrivateKey bool `json:"has_private_key"`
}

// CreateHostGroupRequest is the API request for creating a host group.
// CreateHostGroupRequest 是创建主机分组的 API 请求。
type CreateHostGroupRequest struct {
	// Name is the group name. | Name 是分组名称。
	Name string `json:"name"`
	// Description is an optional note. | Description 是可选说明。
	Description string `json:"description"`
}

// UpdateHostGroupRequest is the partial update request for a host group.
// UpdateHostGroupRequest 是主机分组的局部更新请求。
type UpdateHostGroupRequest struct {
	// Name is the new group name. | Name 是新分组名称。
	Name *string `json:"name"`
	// Description replaces the note. | Description 替换说明。
	Description *string `json:"description"`
}

// CreateHostRequest is the API request for creating a host.
// CreateHostRequest 是创建主机的 API 请求。
type CreateHostRequest struct {
	// GroupID is the optional owning group. | GroupID 是可选所属分组。
	GroupID string `json:"group_id"`
	// Name is the host name. | Name 是主机名称。
	Name string `json:"name"`
	// Address is the host name or IP. | Address 是主机名或 IP。
	Address string `json:"address"`
	// Protocol is ssh, rdp, or vnc. | Protocol 为 ssh、rdp 或 vnc。
	Protocol HostProtocol `json:"protocol"`
	// Username is the remote account. | Username 是远程账号。
	Username string `json:"username"`
	// AuthType is none, password, or key. | AuthType 为 none、password 或 key。
	AuthType HostAuthType `json:"auth_type"`
	// Password is the plaintext password; it is encrypted before storage. | Password 是明文密码；存储前加密。
	Password string `json:"password"`
	// PrivateKey is the OpenSSH private key; it is encrypted before storage. | PrivateKey 是 OpenSSH 私钥；存储前加密。
	PrivateKey string `json:"private_key"`
	// Passphrase is the private key passphrase. | Passphrase 是私钥口令。
	Passphrase string `json:"passphrase"`
	// Description is an optional note. | Description 是可选说明。
	Description string `json:"description"`
	// Tags are searchable labels. | Tags 是可检索标签。
	Tags []string `json:"tags"`
	// Port is the remote TCP port; 0 selects the protocol default. | Port 是远程 TCP 端口；0 选择协议默认值。
	Port int `json:"port"`
}

// UpdateHostRequest is the partial update request for a host.
// UpdateHostRequest 是主机的局部更新请求。
type UpdateHostRequest struct {
	// GroupID is the new owning group. | GroupID 是新所属分组。
	GroupID *string `json:"group_id"`
	// Name is the new host name. | Name 是新主机名称。
	Name *string `json:"name"`
	// Address is the new host name or IP. | Address 是新主机名或 IP。
	Address *string `json:"address"`
	// Protocol is the new protocol. | Protocol 是新协议。
	Protocol *HostProtocol `json:"protocol"`
	// Username is the new remote account. | Username 是新远程账号。
	Username *string `json:"username"`
	// AuthType is the new credential type. | AuthType 是新凭证类型。
	AuthType *HostAuthType `json:"auth_type"`
	// Password replaces the password when non-empty. | Password 非空时替换密码。
	Password *string `json:"password"`
	// PrivateKey replaces the private key when non-empty. | PrivateKey 非空时替换私钥。
	PrivateKey *string `json:"private_key"`
	// Passphrase replaces the passphrase when non-empty. | Passphrase 非空时替换口令。
	Passphrase *string `json:"passphrase"`
	// Description replaces the note. | Description 替换说明。
	Description *string `json:"description"`
	// Tags replaces the labels. | Tags 替换标签。
	Tags *[]string `json:"tags"`
	// Port is the new remote TCP port. | Port 是新远程 TCP 端口。
	Port *int `json:"port"`
}

// DefaultHostPort returns the conventional port for a protocol.
// DefaultHostPort 返回协议的常用端口。
func DefaultHostPort(protocol HostProtocol) int {
	switch NormalizeHostProtocol(protocol) {
	case HostProtocolSSH:
		return 22
	case HostProtocolRDP:
		return 3389
	case HostProtocolVNC:
		return 5900
	default:
		return 0
	}
}

// NormalizeHostProtocol normalizes a host protocol.
// NormalizeHostProtocol 归一化主机协议。
func NormalizeHostProtocol(protocol HostProtocol) HostProtocol {
	return HostProtocol(strings.ToLower(strings.TrimSpace(string(protocol))))
}

// NormalizeHostAuthType normalizes an authentication type.
// NormalizeHostAuthType 归一化认证类型。
func NormalizeHostAuthType(auth HostAuthType) HostAuthType {
	return HostAuthType(strings.ToLower(strings.TrimSpace(string(auth))))
}

// NormalizeAndValidateHostGroup normalizes and validates a group.
// NormalizeAndValidateHostGroup 归一化并校验分组。
func NormalizeAndValidateHostGroup(group *HostGroup) error {
	if group == nil {
		return errs.Detail(ErrInvalidHostGroup, "group is required | 分组不能为空")
	}
	group.Name = strings.TrimSpace(group.Name)
	group.Description = strings.TrimSpace(group.Description)
	if group.Name == "" || utf8.RuneCountInString(group.Name) > MaxHostGroupNameLen {
		return errs.Detail(ErrInvalidHostGroup, "name must be 1-%d characters | 名称必须为 1-%d 个字符", MaxHostGroupNameLen, MaxHostGroupNameLen)
	}
	for _, r := range group.Name {
		if unicode.IsControl(r) {
			return errs.Detail(ErrInvalidHostGroup, "name contains control characters | 名称包含控制字符")
		}
	}
	if utf8.RuneCountInString(group.Description) > 256 {
		return errs.Detail(ErrInvalidHostGroup, "description is too long | 说明过长")
	}
	return nil
}

// NormalizeAndValidateHost normalizes and validates a host.
// NormalizeAndValidateHost 归一化并校验主机。
func NormalizeAndValidateHost(host *Host) error {
	if host == nil {
		return errs.Detail(ErrInvalidHost, "host is required | 主机不能为空")
	}
	host.Name = strings.TrimSpace(host.Name)
	host.Address = strings.TrimSpace(host.Address)
	host.Username = strings.TrimSpace(host.Username)
	host.Description = strings.TrimSpace(host.Description)
	host.Protocol = NormalizeHostProtocol(host.Protocol)
	host.AuthType = NormalizeHostAuthType(host.AuthType)
	if host.Protocol == "" {
		host.Protocol = HostProtocolSSH
	}
	switch host.Protocol {
	case HostProtocolSSH, HostProtocolRDP, HostProtocolVNC:
	default:
		return errs.Detail(ErrHostProtocol, "%q | %q", host.Protocol, host.Protocol)
	}
	if host.Name == "" || utf8.RuneCountInString(host.Name) > MaxHostNameLen {
		return errs.Detail(ErrInvalidHost, "name must be 1-%d characters | 名称必须为 1-%d 个字符", MaxHostNameLen, MaxHostNameLen)
	}
	for _, r := range host.Name {
		if unicode.IsControl(r) {
			return errs.Detail(ErrInvalidHost, "name contains control characters | 名称包含控制字符")
		}
	}
	address, err := NormalizeTargetAddr(host.Address)
	if err != nil {
		return errs.WrapDetail(err, ErrInvalidHost, "address | 地址")
	}
	host.Address = address
	if host.Port == 0 {
		host.Port = DefaultHostPort(host.Protocol)
	}
	if host.Port < 1 || host.Port > 65535 {
		return errs.Detail(ErrInvalidHost, "port must be between 1 and 65535 | 端口必须在 1 到 65535 之间")
	}
	if utf8.RuneCountInString(host.Username) > 128 {
		return errs.Detail(ErrInvalidHost, "username is too long | 用户名过长")
	}
	for _, r := range host.Username {
		if unicode.IsControl(r) {
			return errs.Detail(ErrInvalidHost, "username contains control characters | 用户名包含控制字符")
		}
	}
	if utf8.RuneCountInString(host.Description) > 512 {
		return errs.Detail(ErrInvalidHost, "description is too long | 说明过长")
	}
	for _, r := range host.Description {
		if unicode.IsControl(r) {
			return errs.Detail(ErrInvalidHost, "description contains control characters | 说明包含控制字符")
		}
	}
	switch host.AuthType {
	case "", HostAuthNone:
		host.AuthType = HostAuthNone
	case HostAuthPassword, HostAuthKey:
	default:
		return errs.Detail(ErrInvalidHost, "auth_type must be none, password, or key | auth_type 必须为 none、password 或 key")
	}
	if host.Protocol == HostProtocolSSH && host.AuthType == HostAuthPassword && host.PasswordEnc == "" {
		return errs.Detail(ErrInvalidHost, "password is required for password authentication | 密码认证必须提供密码")
	}
	if host.Protocol == HostProtocolSSH && host.AuthType == HostAuthKey && host.PrivateKeyEnc == "" {
		return errs.Detail(ErrInvalidHost, "private key is required for key authentication | 密钥认证必须提供私钥")
	}
	if len(host.Tags) > MaxHostTags {
		return errs.Detail(ErrInvalidHost, "at most %d tags are allowed | 最多允许 %d 个标签", MaxHostTags, MaxHostTags)
	}
	seen := make(map[string]struct{}, len(host.Tags))
	for index, tag := range host.Tags {
		tag = strings.TrimSpace(tag)
		if tag == "" || utf8.RuneCountInString(tag) > MaxHostTagLen || !tagPattern.MatchString(tag) {
			return errs.Detail(ErrInvalidHost, "tag %d is invalid | 标签 %d 无效", index, index)
		}
		if _, duplicate := seen[tag]; duplicate {
			return errs.Detail(ErrInvalidHost, "tag %q is duplicated | 标签 %q 重复", tag, tag)
		}
		seen[tag] = struct{}{}
		host.Tags[index] = tag
	}
	return nil
}

// ApplyHostGroupUpdate applies pointer fields from an update request.
// ApplyHostGroupUpdate 应用分组更新请求中的指针字段。
func ApplyHostGroupUpdate(group *HostGroup, req *UpdateHostGroupRequest) {
	if group == nil || req == nil {
		return
	}
	if req.Name != nil {
		group.Name = *req.Name
	}
	if req.Description != nil {
		group.Description = *req.Description
	}
}

// ApplyHostUpdate applies pointer fields from an update request.
// ApplyHostUpdate 应用主机更新请求中的指针字段。
func ApplyHostUpdate(host *Host, req *UpdateHostRequest) {
	if host == nil || req == nil {
		return
	}
	if req.GroupID != nil {
		host.GroupID = *req.GroupID
	}
	if req.Name != nil {
		host.Name = *req.Name
	}
	if req.Address != nil {
		host.Address = *req.Address
	}
	if req.Protocol != nil {
		host.Protocol = *req.Protocol
	}
	if req.Username != nil {
		host.Username = *req.Username
	}
	if req.AuthType != nil {
		host.AuthType = *req.AuthType
	}
	if req.Description != nil {
		host.Description = *req.Description
	}
	if req.Tags != nil {
		host.Tags = append([]string(nil), (*req.Tags)...)
	}
	if req.Port != nil {
		host.Port = *req.Port
	}
}

// HostView is the secret-free API representation of a host.
// HostView 是主机的无密钥 API 表示。
type HostView struct {
	// CreatedAt is the UTC creation time. | CreatedAt 是 UTC 创建时间。
	CreatedAt time.Time `json:"created_at"`
	// UpdatedAt is the UTC last update time. | UpdatedAt 是 UTC 最近更新时间。
	UpdatedAt time.Time `json:"updated_at"`
	// LastConnectedAt is the last successful connection time. | LastConnectedAt 是最近成功连接时间。
	LastConnectedAt time.Time `json:"last_connected_at,omitzero"`
	// ID is the host ID. | ID 是主机 ID。
	ID string `json:"id"`
	// GroupID is the owning group. | GroupID 是所属分组。
	GroupID string `json:"group_id"`
	// Name is the host name. | Name 是主机名称。
	Name string `json:"name"`
	// Address is the host name or IP. | Address 是主机名或 IP。
	Address string `json:"address"`
	// Protocol is ssh, rdp, or vnc. | Protocol 为 ssh、rdp 或 vnc。
	Protocol HostProtocol `json:"protocol"`
	// Username is the remote account. | Username 是远程账号。
	Username string `json:"username"`
	// AuthType is none, password, or key. | AuthType 为 none、password 或 key。
	AuthType HostAuthType `json:"auth_type"`
	// Description is an optional note. | Description 是可选说明。
	Description string `json:"description"`
	// Tags are searchable labels. | Tags 是可检索标签。
	Tags []string `json:"tags"`
	// Port is the remote TCP port. | Port 是远程 TCP 端口。
	Port int `json:"port"`
	// Fingerprint is the pinned SSH host key fingerprint. | Fingerprint 是固定的 SSH 主机密钥指纹。
	Fingerprint string `json:"fingerprint,omitempty"`
	// HasPassword reports whether a password is stored. | HasPassword 表示是否存储密码。
	HasPassword bool `json:"has_password"`
	// HasPrivateKey reports whether a private key is stored. | HasPrivateKey 表示是否存储私钥。
	HasPrivateKey bool `json:"has_private_key"`
}

// View converts a host to its secret-free API representation.
// View 把主机转换为无密钥 API 表示。
func (h *Host) View() HostView {
	if h == nil {
		return HostView{}
	}
	tags := append([]string(nil), h.Tags...)
	if tags == nil {
		tags = []string{}
	}
	return HostView{
		ID:              h.ID,
		GroupID:         h.GroupID,
		Name:            h.Name,
		Address:         h.Address,
		Protocol:        h.Protocol,
		Username:        h.Username,
		AuthType:        h.AuthType,
		Description:     h.Description,
		Tags:            tags,
		Port:            h.Port,
		Fingerprint:     h.Fingerprint,
		HasPassword:     h.PasswordEnc != "",
		HasPrivateKey:   h.PrivateKeyEnc != "",
		CreatedAt:       h.CreatedAt,
		UpdatedAt:       h.UpdatedAt,
		LastConnectedAt: h.LastConnectedAt,
	}
}

// HostViews converts a slice of hosts to secret-free views.
// HostViews 把主机切片转换为无密钥视图。
func HostViews(hosts []*Host) []HostView {
	views := make([]HostView, 0, len(hosts))
	for _, host := range hosts {
		if host != nil {
			views = append(views, host.View())
		}
	}
	return views
}
