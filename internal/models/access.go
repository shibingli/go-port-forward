package models

import (
	"net/netip"
	"sort"
	"strings"
	"time"

	"github.com/shibingli/ydx/errs"
	"github.com/shibingli/ydx/regexpx"
)

// AccessAction is the decision applied when an access rule matches.
// AccessAction 是访问规则命中时执行的决定。
type AccessAction string

const (
	// AccessAllow allows a matching request. | AccessAllow 放行命中的请求。
	AccessAllow AccessAction = "allow"
	// AccessDeny blocks a matching request. | AccessDeny 拦截命中的请求。
	AccessDeny AccessAction = "deny"
)

// AccessRuleType is the matcher used by an access rule.
// AccessRuleType 是访问规则使用的匹配器。
type AccessRuleType string

const (
	// AccessTypeIP matches one IPv4 or IPv6 address. | AccessTypeIP 匹配单个 IPv4 或 IPv6 地址。
	AccessTypeIP AccessRuleType = "ip"
	// AccessTypeSubnet matches an IP prefix. | AccessTypeSubnet 匹配 IP 前缀。
	AccessTypeSubnet AccessRuleType = "subnet"
	// AccessTypeDomain matches a host name or wildcard suffix. | AccessTypeDomain 匹配主机名或通配后缀。
	AccessTypeDomain AccessRuleType = "domain"
	// AccessTypeGeo matches a country code from local geo prefix files. | AccessTypeGeo 匹配本地 GEO 前缀文件中的国家代码。
	AccessTypeGeo AccessRuleType = "geo"
	// AccessTypeRegex matches a regex over the selected field. | AccessTypeRegex 在选定字段上执行正则匹配。
	AccessTypeRegex AccessRuleType = "regex"
)

// AccessField is the request field a regex access rule inspects.
// AccessField 是正则访问规则检查的请求字段。
type AccessField string

const (
	// FieldIP is the client IP string. | FieldIP 是客户端 IP 字符串。
	FieldIP AccessField = "ip"
	// FieldHost is the HTTP Host header. | FieldHost 是 HTTP Host 头。
	FieldHost AccessField = "host"
	// FieldPath is the HTTP request path. | FieldPath 是 HTTP 请求路径。
	FieldPath AccessField = "path"
	// FieldUserAgent is the User-Agent header. | FieldUserAgent 是 User-Agent 头。
	FieldUserAgent AccessField = "user_agent"
	// FieldMethod is the HTTP method. | FieldMethod 是 HTTP 方法。
	FieldMethod AccessField = "method"
)

// Access errors.
// 访问控制错误。
var (
	// ErrInvalidAccessRule indicates invalid access rule input. | ErrInvalidAccessRule 表示无效的访问规则输入。
	ErrInvalidAccessRule = errs.New("invalid access rule | 无效的访问规则")
	// ErrGeoUnavailable indicates geo matching was requested without geo data. | ErrGeoUnavailable 表示请求 GEO 匹配但缺少 GEO 数据。
	ErrGeoUnavailable = errs.New("geo database is unavailable | GEO 数据库不可用")
)

const (
	// MaxAccessRuleNameLen is the maximum access rule name length in runes. | MaxAccessRuleNameLen 是访问规则名称最大字符数。
	MaxAccessRuleNameLen = 64
	// DefaultAccessPriority is the default rule priority; lower values run first. | DefaultAccessPriority 是默认规则优先级；数值越小越先执行。
	DefaultAccessPriority = 100
	// MaxAccessPriority is the maximum accepted priority. | MaxAccessPriority 是允许的最大优先级。
	MaxAccessPriority = 10000
)

// AccessRule is one ordered external access rule.
// AccessRule 是一条有序的外部访问规则。
type AccessRule struct {
	// CreatedAt is the UTC creation time. | CreatedAt 是 UTC 创建时间。
	CreatedAt time.Time `json:"created_at"`
	// UpdatedAt is the UTC last update time. | UpdatedAt 是 UTC 最近更新时间。
	UpdatedAt time.Time `json:"updated_at"`
	// ID is the immutable ULID primary key. | ID 是不可变 ULID 主键。
	ID string `json:"id"`
	// Name is the human-readable rule name. | Name 是用户可读的规则名称。
	Name string `json:"name"`
	// Action is allow or deny. | Action 为 allow 或 deny。
	Action AccessAction `json:"action"`
	// Type is ip, subnet, domain, geo, or regex. | Type 为 ip、subnet、domain、geo 或 regex。
	Type AccessRuleType `json:"type"`
	// Field is the regex target field; only used by regex rules. | Field 是正则目标字段；仅正则规则使用。
	Field AccessField `json:"field,omitempty"`
	// Value is the matcher value. | Value 是匹配值。
	Value string `json:"value"`
	// Priority orders evaluation; lower values run first. | Priority 决定求值顺序；数值越小越先执行。
	Priority int `json:"priority"`
	// Enabled controls whether the rule participates. | Enabled 控制规则是否参与求值。
	Enabled bool `json:"enabled"`
}

// SortAccessRules orders rules by priority, creation time, then ID.
// SortAccessRules 按优先级、创建时间、ID 排序访问规则。
func SortAccessRules(rules []*AccessRule) {
	sort.Slice(rules, func(i, j int) bool {
		if rules[i].Priority != rules[j].Priority {
			return rules[i].Priority < rules[j].Priority
		}
		if !rules[i].CreatedAt.Equal(rules[j].CreatedAt) {
			return rules[i].CreatedAt.Before(rules[j].CreatedAt)
		}
		return rules[i].ID < rules[j].ID
	})
}

// CreateAccessRuleRequest is the API request for creating an access rule.
// CreateAccessRuleRequest 是创建访问规则的 API 请求。
type CreateAccessRuleRequest struct {
	// Name is the human-readable rule name. | Name 是用户可读的规则名称。
	Name string `json:"name"`
	// Action is allow or deny. | Action 为 allow 或 deny。
	Action AccessAction `json:"action"`
	// Type is ip, subnet, domain, geo, or regex. | Type 为 ip、subnet、domain、geo 或 regex。
	Type AccessRuleType `json:"type"`
	// Field is the regex target field. | Field 是正则目标字段。
	Field AccessField `json:"field"`
	// Value is the matcher value. | Value 是匹配值。
	Value string `json:"value"`
	// Priority orders evaluation; nil defaults to 100. | Priority 决定求值顺序；nil 默认 100。
	Priority *int `json:"priority"`
	// Enabled controls participation; nil defaults to true. | Enabled 控制是否参与；nil 默认 true。
	Enabled *bool `json:"enabled"`
}

// UpdateAccessRuleRequest is the partial update request for an access rule.
// UpdateAccessRuleRequest 是访问规则的局部更新请求。
type UpdateAccessRuleRequest struct {
	// Name is the new rule name. | Name 是新规则名称。
	Name *string `json:"name"`
	// Action is the new action. | Action 是新动作。
	Action *AccessAction `json:"action"`
	// Type is the new matcher type. | Type 是新匹配类型。
	Type *AccessRuleType `json:"type"`
	// Field is the new regex target field. | Field 是新正则目标字段。
	Field *AccessField `json:"field"`
	// Value is the new matcher value. | Value 是新匹配值。
	Value *string `json:"value"`
	// Priority is the new priority. | Priority 是新优先级。
	Priority *int `json:"priority"`
	// Enabled is the new participation flag. | Enabled 是新参与标志。
	Enabled *bool `json:"enabled"`
}

// PriorityValue returns the normalized priority.
// PriorityValue 返回归一化优先级。
func (r *CreateAccessRuleRequest) PriorityValue() int {
	if r == nil || r.Priority == nil {
		return DefaultAccessPriority
	}
	return *r.Priority
}

// EnabledValue returns the normalized enabled flag, defaulting to true.
// EnabledValue 返回归一化启用标志，默认 true。
func (r *CreateAccessRuleRequest) EnabledValue() bool {
	if r == nil || r.Enabled == nil {
		return true
	}
	return *r.Enabled
}

// NormalizeAndValidate normalizes and validates a create request in place.
// NormalizeAndValidate 就地归一化并校验创建请求。
func (r *CreateAccessRuleRequest) NormalizeAndValidate() error {
	if r == nil {
		return errs.Detail(ErrInvalidAccessRule, "request is required | 请求不能为空")
	}
	rule := &AccessRule{
		Name:     r.Name,
		Action:   r.Action,
		Type:     r.Type,
		Field:    r.Field,
		Value:    r.Value,
		Priority: r.PriorityValue(),
		Enabled:  r.EnabledValue(),
	}
	if err := NormalizeAndValidateAccessRule(rule); err != nil {
		return err
	}
	r.Name = rule.Name
	r.Action = rule.Action
	r.Type = rule.Type
	r.Field = rule.Field
	r.Value = rule.Value
	if r.Priority == nil {
		priority := rule.Priority
		r.Priority = &priority
	}
	if r.Enabled == nil {
		enabled := rule.Enabled
		r.Enabled = &enabled
	}
	return nil
}

// NormalizeAndValidateAccessRule normalizes and validates an access rule in place.
// NormalizeAndValidateAccessRule 就地归一化并校验访问规则。
func NormalizeAndValidateAccessRule(rule *AccessRule) error {
	if rule == nil {
		return errs.Detail(ErrInvalidAccessRule, "rule is required | 规则不能为空")
	}
	rule.Name = strings.TrimSpace(rule.Name)
	rule.Value = strings.TrimSpace(rule.Value)
	rule.Action = AccessAction(strings.ToLower(strings.TrimSpace(string(rule.Action))))
	rule.Type = AccessRuleType(strings.ToLower(strings.TrimSpace(string(rule.Type))))
	rule.Field = AccessField(strings.ToLower(strings.TrimSpace(string(rule.Field))))
	if rule.Action != AccessAllow && rule.Action != AccessDeny {
		return accessValidationError("action must be allow or deny | action 必须为 allow 或 deny")
	}
	if rule.Name == "" {
		return accessValidationError("name is required | 名称不能为空")
	}
	if len([]rune(rule.Name)) > MaxAccessRuleNameLen {
		return accessValidationError("name must be at most %d characters | 名称不能超过 %d 个字符", MaxAccessRuleNameLen, MaxAccessRuleNameLen)
	}
	if rule.Priority < 0 || rule.Priority > MaxAccessPriority {
		return accessValidationError("priority must be between 0 and %d | priority 必须在 0 到 %d 之间", MaxAccessPriority, MaxAccessPriority)
	}
	switch rule.Type {
	case AccessTypeIP:
		addr, err := netip.ParseAddr(rule.Value)
		if err != nil {
			return accessValidationError("ip value %q is invalid | ip 值 %q 无效", rule.Value, rule.Value)
		}
		rule.Value = addr.String()
	case AccessTypeSubnet:
		prefix, err := netip.ParsePrefix(rule.Value)
		if err != nil {
			return accessValidationError("subnet value %q is invalid | subnet 值 %q 无效", rule.Value, rule.Value)
		}
		rule.Value = prefix.Masked().String()
	case AccessTypeDomain:
		value := strings.ToLower(strings.TrimSpace(rule.Value))
		base := value
		if strings.HasPrefix(base, "*.") {
			base = base[2:]
		}
		if base == "" || !hostnamePattern.MatchString(base) {
			return accessValidationError("domain value %q is invalid | domain 值 %q 无效", rule.Value, rule.Value)
		}
		// Preserve the wildcard marker so the evaluator keeps subdomain semantics. |
		// 保留通配标记，使求值器维持子域语义。
		rule.Value = value
	case AccessTypeGeo:
		rule.Value = strings.ToUpper(rule.Value)
		if len(rule.Value) != 2 || rule.Value[0] < 'A' || rule.Value[0] > 'Z' || rule.Value[1] < 'A' || rule.Value[1] > 'Z' {
			return accessValidationError("geo value must be a two-letter country code | geo 值必须是两位国家代码")
		}
	case AccessTypeRegex:
		if rule.Field == "" {
			rule.Field = FieldHost
		}
		switch rule.Field {
		case FieldIP, FieldHost, FieldPath, FieldUserAgent, FieldMethod:
		default:
			return accessValidationError("regex field %q is unsupported | 正则字段 %q 不受支持", rule.Field, rule.Field)
		}
		if rule.Value == "" || len(rule.Value) > 512 {
			return accessValidationError("regex pattern must be 1-512 bytes | 正则表达式必须为 1-512 字节")
		}
		if _, err := regexpx.Compile(rule.Value); err != nil {
			return accessValidationError("regex pattern is invalid | 正则表达式无效")
		}
	default:
		return accessValidationError("type must be ip, subnet, domain, geo, or regex | type 必须为 ip、subnet、domain、geo 或 regex")
	}
	return nil
}

// ApplyAccessUpdate applies pointer fields from an update request.
// ApplyAccessUpdate 应用更新请求中的指针字段。
func ApplyAccessUpdate(rule *AccessRule, req *UpdateAccessRuleRequest) {
	if rule == nil || req == nil {
		return
	}
	if req.Name != nil {
		rule.Name = *req.Name
	}
	if req.Action != nil {
		rule.Action = *req.Action
	}
	if req.Type != nil {
		rule.Type = *req.Type
	}
	if req.Field != nil {
		rule.Field = *req.Field
	}
	if req.Value != nil {
		rule.Value = *req.Value
	}
	if req.Priority != nil {
		rule.Priority = *req.Priority
	}
	if req.Enabled != nil {
		rule.Enabled = *req.Enabled
	}
}

// accessValidationError builds a detailed ErrInvalidAccessRule error.
// accessValidationError 构建带详情的 ErrInvalidAccessRule 错误。
func accessValidationError(format string, args ...any) error {
	return errs.Detail(ErrInvalidAccessRule, format, args...)
}
