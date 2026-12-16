package remote

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/shibingli/ydx/errs"

	"github.com/shibingli/go-port-forward/internal/models"
)

// Credential AAD field names bind each ciphertext to its host and purpose.
// 凭证 AAD 字段名把每段密文绑定到对应主机与用途。
const (
	// fieldPassword is the password AAD suffix. | fieldPassword 是密码 AAD 后缀。
	fieldPassword = "password"
	// fieldPrivateKey is the private key AAD suffix. | fieldPrivateKey 是私钥 AAD 后缀。
	fieldPrivateKey = "private_key"
	// fieldPassphrase is the private key passphrase AAD suffix. | fieldPassphrase 是私钥口令 AAD 后缀。
	fieldPassphrase = "passphrase"
)

// credentialAAD returns host.id + field name, binding ciphertext to one host and field.
// credentialAAD 返回 host.id + 字段名，把密文绑定到单一主机与字段。
func credentialAAD(hostID, field string) []byte {
	aad := make([]byte, 0, len(hostID)+len(field))
	aad = append(aad, hostID...)
	aad = append(aad, field...)
	return aad
}

// decryptCredential opens one optional stored credential.
// An empty ciphertext returns an empty plaintext and no error.
// decryptCredential 解密一段可选存储凭证。空密文返回空明文且无错误。
func (s *Service) decryptCredential(host *models.Host, encrypted, field string) (string, error) {
	if host == nil {
		return "", errs.Detail(ErrCredentials, "host is nil | 主机为空")
	}
	if encrypted == "" {
		return "", nil
	}
	plaintext, err := s.box.Open(encrypted, credentialAAD(host.ID, field))
	if err != nil {
		return "", errs.WrapDetail(err, ErrCredentials, "decrypt %s for host %s | 解密主机 %s 的 %s 失败",
			field, host.ID, host.ID, field)
	}
	return string(plaintext), nil
}

// ListHosts returns hosts filtered by a case-insensitive query and optional group.
// The query matches name, address, username, description, tags, and group name.
// ListHosts 返回按不区分大小写查询与可选分组过滤后的主机。
// 查询匹配名称、地址、用户名、描述、标签与分组名称。
func (s *Service) ListHosts(ctx context.Context, query, groupID string) ([]*models.Host, error) {
	if s == nil || s.store == nil {
		return nil, ErrClosed
	}
	hosts, err := s.store.ListHosts(ctx)
	if err != nil {
		return nil, err
	}
	groupNames := make(map[string]string, 8)
	if normalizedQuery := normalizeSearchText(query); normalizedQuery != "" {
		groups, err := s.store.ListHostGroups(ctx)
		if err != nil {
			return nil, err
		}
		for _, group := range groups {
			if group != nil {
				groupNames[group.ID] = normalizeSearchText(group.Name)
			}
		}
		groupID = strings.TrimSpace(groupID)
		filtered := make([]*models.Host, 0, len(hosts))
		for _, host := range hosts {
			if host == nil {
				continue
			}
			if groupID != "" && host.GroupID != groupID {
				continue
			}
			if hostMatchesQuery(host, normalizedQuery, groupNames[host.GroupID]) {
				filtered = append(filtered, host)
			}
		}
		return filtered, nil
	}
	groupID = strings.TrimSpace(groupID)
	if groupID == "" {
		return hosts, nil
	}
	filtered := make([]*models.Host, 0, len(hosts))
	for _, host := range hosts {
		if host != nil && host.GroupID == groupID {
			filtered = append(filtered, host)
		}
	}
	return filtered, nil
}

// hostMatchesQuery reports whether one host matches the normalized query.
// hostMatchesQuery 报告单台主机是否匹配归一化查询。
func hostMatchesQuery(host *models.Host, query, groupName string) bool {
	if host == nil || query == "" {
		return false
	}
	if strings.Contains(normalizeSearchText(host.Name), query) ||
		strings.Contains(normalizeSearchText(host.Address), query) ||
		strings.Contains(normalizeSearchText(host.Username), query) ||
		strings.Contains(normalizeSearchText(host.Description), query) ||
		strings.Contains(groupName, query) {
		return true
	}
	for _, tag := range host.Tags {
		if strings.Contains(normalizeSearchText(tag), query) {
			return true
		}
	}
	return false
}

// GetHost returns one host including encrypted credential fields.
// GetHost 返回一台主机，包含加密凭证字段。
func (s *Service) GetHost(ctx context.Context, id string) (*models.Host, error) {
	if s == nil || s.store == nil {
		return nil, ErrClosed
	}
	if !models.ValidID(id) {
		return nil, errs.Detail(models.ErrHostNotFound, "%s | %s", id, id)
	}
	host, err := s.store.GetHost(ctx, id)
	if err != nil {
		return nil, hostNotFound(err, id)
	}
	return host, nil
}

// CreateHost validates, encrypts credentials, and persists a new host.
// Password, private key, and passphrase are never stored or returned in plaintext.
// CreateHost 校验、加密凭证并持久化新主机。
// 密码、私钥与口令绝不以明文存储或返回。
func (s *Service) CreateHost(ctx context.Context, req *models.CreateHostRequest) (*models.Host, error) {
	if s == nil || s.store == nil {
		return nil, ErrClosed
	}
	if req == nil {
		return nil, errs.Detail(models.ErrInvalidHost, "request is required | 请求不能为空")
	}
	if err := s.ensureGroupExists(ctx, req.GroupID); err != nil {
		return nil, err
	}
	now := time.Now().UTC()
	authType := models.NormalizeHostAuthType(req.AuthType)
	if authType == "" {
		authType = deriveAuthType(req.Password, req.PrivateKey)
	}
	host := &models.Host{
		ID:          models.NewID(),
		GroupID:     strings.TrimSpace(req.GroupID),
		Name:        req.Name,
		Address:     req.Address,
		Protocol:    req.Protocol,
		Username:    req.Username,
		AuthType:    authType,
		Description: req.Description,
		Tags:        append([]string(nil), req.Tags...),
		Port:        req.Port,
		CreatedAt:   now,
		UpdatedAt:   now,
	}
	password, privateKey, passphrase := req.Password, req.PrivateKey, req.Passphrase
	if err := s.applyCredentialUpdate(host, &password, &privateKey, &passphrase); err != nil {
		return nil, err
	}
	s.normalizeCredentialsForAuthType(host)
	s.syncCredentialFlags(host)
	if err := models.NormalizeAndValidateHost(host); err != nil {
		return nil, err
	}
	if err := s.store.SaveHost(ctx, host); err != nil {
		return nil, err
	}
	return host, nil
}

// UpdateHost applies a partial update while preserving the host ID.
// Credentials are replaced only when the corresponding request field is non-empty.
// UpdateHost 应用局部更新并保持主机 ID 不变。
// 仅当请求对应字段非空时替换凭证。
func (s *Service) UpdateHost(ctx context.Context, id string, req *models.UpdateHostRequest) (*models.Host, error) {
	if s == nil || s.store == nil {
		return nil, ErrClosed
	}
	if req == nil {
		return nil, errs.Detail(models.ErrInvalidHost, "request is required | 请求不能为空")
	}
	if !models.ValidID(id) {
		return nil, errs.Detail(models.ErrHostNotFound, "%s | %s", id, id)
	}
	// Serialize read-modify-write so a concurrent delete cannot be resurrected.
	// 串行化读改写，避免并发删除被复活。
	s.hostMu.Lock()
	defer s.hostMu.Unlock()
	host, err := s.store.GetHost(ctx, id)
	if err != nil {
		return nil, hostNotFound(err, id)
	}
	if req.GroupID != nil {
		if err := s.ensureGroupExists(ctx, *req.GroupID); err != nil {
			return nil, err
		}
	}
	previousProtocol := host.Protocol
	models.ApplyHostUpdate(host, req)
	// A fingerprint is protocol-specific (SSH host key vs RDP certificate). |
	// 指纹与协议绑定（SSH 主机密钥或 RDP 证书），切换协议时必须清除。
	if host.Protocol != previousProtocol {
		host.Fingerprint = ""
	}
	host.GroupID = strings.TrimSpace(host.GroupID)

	if err := s.applyCredentialUpdate(host, req.Password, req.PrivateKey, req.Passphrase); err != nil {
		return nil, err
	}
	host.AuthType = models.NormalizeHostAuthType(host.AuthType)
	if host.AuthType == "" {
		host.AuthType = deriveAuthTypeFromEncrypted(host)
	}
	s.normalizeCredentialsForAuthType(host)
	host.ID = id
	s.syncCredentialFlags(host)
	if err := models.NormalizeAndValidateHost(host); err != nil {
		return nil, err
	}
	host.UpdatedAt = time.Now().UTC()
	if err := s.store.SaveHost(ctx, host); err != nil {
		return nil, err
	}
	return host, nil
}

// DeleteHost removes a host by ID.
// DeleteHost 按 ID 删除主机。
func (s *Service) DeleteHost(ctx context.Context, id string) error {
	if s == nil || s.store == nil {
		return ErrClosed
	}
	if !models.ValidID(id) {
		return errs.Detail(models.ErrHostNotFound, "%s | %s", id, id)
	}
	s.hostMu.Lock()
	defer s.hostMu.Unlock()
	if err := s.store.DeleteHost(ctx, id); err != nil {
		return hostNotFound(err, id)
	}
	return nil
}

// ResetFingerprint clears the pinned SSH host key so the next connection
// performs TOFU again after a user-confirmed host reinstall or key rotation.
// ResetFingerprint 清除已固定的 SSH 主机密钥，使用户确认主机重装或换密钥后，
// 下一次连接重新执行 TOFU。
func (s *Service) ResetFingerprint(ctx context.Context, id string) (*models.Host, error) {
	if s == nil || s.store == nil {
		return nil, ErrClosed
	}
	if !models.ValidID(id) {
		return nil, errs.Detail(models.ErrHostNotFound, "%s | %s", id, id)
	}
	s.hostMu.Lock()
	defer s.hostMu.Unlock()
	host, err := s.store.GetHost(ctx, id)
	if err != nil {
		return nil, hostNotFound(err, id)
	}
	expected := host.Fingerprint
	updatedAt := time.Now().UTC()
	stored, err := s.store.CompareAndSetHostFingerprint(ctx, id, expected, "", &updatedAt)
	if err != nil {
		return nil, hostNotFound(err, id)
	}
	if stored != "" {
		return nil, errs.Detail(ErrHostConflict, "host %s | 主机 %s", id, id)
	}
	host.Fingerprint = ""
	host.UpdatedAt = updatedAt
	return host, nil
}

// applyCredentialUpdate replaces or clears secrets only when the request field is present.
// A nil pointer keeps the stored ciphertext; an empty string clears it.
// applyCredentialUpdate 仅在请求字段出现时替换或清除机密。
// nil 指针保留既有密文；空字符串表示清除。
func (s *Service) applyCredentialUpdate(host *models.Host, password, privateKey, passphrase *string) error {
	if host == nil {
		return errs.Detail(ErrCredentials, "host is nil | 主机为空")
	}
	if password != nil && *password != "" {
		sealed, err := s.box.Seal([]byte(*password), credentialAAD(host.ID, fieldPassword))
		if err != nil {
			return errs.WrapDetail(err, ErrCredentials, "encrypt password | 加密密码失败")
		}
		host.PasswordEnc = sealed
	}
	keyReplaced := false
	if privateKey != nil && *privateKey != "" {
		sealed, err := s.box.Seal([]byte(*privateKey), credentialAAD(host.ID, fieldPrivateKey))
		if err != nil {
			return errs.WrapDetail(err, ErrCredentials, "encrypt private key | 加密私钥失败")
		}
		host.PrivateKeyEnc = sealed
		keyReplaced = true
	}
	if passphrase != nil && *passphrase != "" {
		sealed, err := s.box.Seal([]byte(*passphrase), credentialAAD(host.ID, fieldPassphrase))
		if err != nil {
			return errs.WrapDetail(err, ErrCredentials, "encrypt passphrase | 加密口令失败")
		}
		host.PassphraseEnc = sealed
	}
	// A replaced key must not inherit the old passphrase. | 替换私钥时不得继承旧口令。
	if keyReplaced && (passphrase == nil || *passphrase == "") {
		host.PassphraseEnc = ""
	}
	return nil
}

// normalizeCredentialsForAuthType removes credentials that do not belong to the selected auth type.
// An empty password/key pointer keeps the stored value; switching auth_type clears unrelated secrets.
// normalizeCredentialsForAuthType 移除与所选认证方式不匹配的凭证。
// 空密码/私钥指针保留既有值；切换 auth_type 会清除不相关的机密。
func (s *Service) normalizeCredentialsForAuthType(host *models.Host) {
	if host == nil {
		return
	}
	// Only SSH consumes stored credentials. RDP files never embed passwords and
	// the VNC bridge prompts in the browser, so never persist secrets for them.
	// 仅 SSH 使用已存凭证。RDP 文件不内嵌密码，VNC 桥接在浏览器中提示输入，
	// 因此绝不为这两类协议持久化机密。
	protocol := models.NormalizeHostProtocol(host.Protocol)
	if protocol == "" {
		protocol = models.HostProtocolSSH
	}
	if protocol != models.HostProtocolSSH {
		host.AuthType = models.HostAuthNone
		host.PasswordEnc = ""
		host.PrivateKeyEnc = ""
		host.PassphraseEnc = ""
		return
	}
	switch host.AuthType {
	case models.HostAuthNone:
		host.PasswordEnc = ""
		host.PrivateKeyEnc = ""
		host.PassphraseEnc = ""
	case models.HostAuthPassword:
		host.PrivateKeyEnc = ""
		host.PassphraseEnc = ""
	case models.HostAuthKey:
		host.PasswordEnc = ""
	}
}

// syncCredentialFlags keeps the public presence flags aligned with ciphertext.
// syncCredentialFlags 使公开存在标志与密文保持一致。
func (s *Service) syncCredentialFlags(host *models.Host) {
	if host == nil {
		return
	}
	host.HasPassword = host.PasswordEnc != ""
	host.HasPrivateKey = host.PrivateKeyEnc != ""
}

// deriveAuthType infers a credential type from provided plaintext secrets.
// deriveAuthType 根据提供的明文机密推导凭证类型。
func deriveAuthType(password, privateKey string) models.HostAuthType {
	switch {
	case strings.TrimSpace(privateKey) != "":
		return models.HostAuthKey
	case password != "":
		return models.HostAuthPassword
	default:
		return models.HostAuthNone
	}
}

// deriveAuthTypeFromEncrypted infers a credential type from stored ciphertext.
// deriveAuthTypeFromEncrypted 根据已存密文推导凭证类型。
func deriveAuthTypeFromEncrypted(host *models.Host) models.HostAuthType {
	if host == nil {
		return models.HostAuthNone
	}
	switch {
	case host.PrivateKeyEnc != "":
		return models.HostAuthKey
	case host.PasswordEnc != "":
		return models.HostAuthPassword
	default:
		return models.HostAuthNone
	}
}

// ensureGroupExists validates a non-empty group reference.
// ensureGroupExists 校验非空分组引用。
func (s *Service) ensureGroupExists(ctx context.Context, groupID string) error {
	groupID = strings.TrimSpace(groupID)
	if groupID == "" {
		return nil
	}
	if !models.ValidID(groupID) {
		return errs.Detail(models.ErrHostGroupNotFound, "%s | %s", groupID, groupID)
	}
	if _, err := s.store.GetHostGroup(ctx, groupID); err != nil {
		return groupNotFound(err, groupID)
	}
	return nil
}

// hostNotFound maps storage failures on a host lookup to the stable sentinel.
// hostNotFound 把主机查询的存储失败映射为稳定哨兵。
func hostNotFound(err error, id string) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, models.ErrHostNotFound) {
		return errs.Detail(models.ErrHostNotFound, "%s | %s", id, id)
	}
	return err
}
