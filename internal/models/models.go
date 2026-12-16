// Package models defines the forwarding domain: rules, protocols, statuses,
// requests, statistics, and validation errors.
// It does not open sockets, persist data, or know about HTTP.
// Package models 定义转发领域：规则、协议、状态、请求、统计与校验错误。
// 它不打开套接字、不持久化数据，也不感知 HTTP。
package models

import (
	"time"
)

// Protocol is the transport selection of a forwarding rule.
// Protocol 是转发规则的传输协议选择。
type Protocol string

const (
	// ProtocolTCP forwards TCP only. | ProtocolTCP 仅转发 TCP。
	ProtocolTCP Protocol = "tcp"
	// ProtocolUDP forwards UDP only. | ProtocolUDP 仅转发 UDP。
	ProtocolUDP Protocol = "udp"
	// ProtocolBoth forwards TCP and UDP on the same listen port. | ProtocolBoth 在同一监听端口同时转发 TCP 与 UDP。
	ProtocolBoth Protocol = "both"
	// ProtocolHTTP terminates plain HTTP and forwards it through ydx/client. | ProtocolHTTP 终止明文 HTTP 并通过 ydx/client 转发。
	ProtocolHTTP Protocol = "http"
	// ProtocolHTTPS terminates TLS and forwards HTTP through ydx/client. | ProtocolHTTPS 终止 TLS 并通过 ydx/client 转发 HTTP。
	ProtocolHTTPS Protocol = "https"
)

// RuleStatus is the live runtime state of a forwarding rule.
// It is derived from the forwarder state and is never persisted.
// RuleStatus 是转发规则的实时运行状态。
// 它由转发器状态推导，绝不持久化。
type RuleStatus string

const (
	// StatusActive means every required forwarder is listening. | StatusActive 表示所有必需的转发器都在监听。
	StatusActive RuleStatus = "active"
	// StatusInactive means the rule is disabled. | StatusInactive 表示规则已禁用。
	StatusInactive RuleStatus = "inactive"
	// StatusError means the rule is enabled but failed to start or bind. | StatusError 表示规则已启用但启动或绑定失败。
	StatusError RuleStatus = "error"
)

// ForwardRule is a persisted forwarding rule together with live runtime fields.
// ForwardRule 是持久化转发规则及其实时运行字段。
type ForwardRule struct {
	// CreatedAt is the creation time in UTC. | CreatedAt 是 UTC 创建时间。
	CreatedAt time.Time `json:"created_at"`
	// UpdatedAt is the last configuration change time in UTC. | UpdatedAt 是 UTC 最近配置变更时间。
	UpdatedAt time.Time `json:"updated_at"`
	// ID is the immutable ULID primary key. | ID 是不可变 ULID 主键。
	ID string `json:"id"`
	// Name is the human-readable rule name. | Name 是用户可读的规则名称。
	Name string `json:"name"`
	// ListenAddr is the bind address; empty is normalized to 0.0.0.0. | ListenAddr 是绑定地址；空值归一化为 0.0.0.0。
	ListenAddr string `json:"listen_addr"`
	// Protocol is the transport selection. | Protocol 是传输协议选择。
	Protocol Protocol `json:"protocol"`
	// TargetAddr is the upstream host or IP. | TargetAddr 是上游主机或 IP。
	TargetAddr string `json:"target_addr"`
	// Comment is an optional note. | Comment 是可选备注。
	Comment string `json:"comment"`
	// ErrorMsg is the current start/bind error, if any. | ErrorMsg 是当前启动或绑定错误（如有）。
	ErrorMsg string `json:"error_msg,omitempty"`
	// Status is the live rule status. | Status 是实时规则状态。
	Status RuleStatus `json:"status"`
	// ListenPort is the local listen port. | ListenPort 是本地监听端口。
	ListenPort int `json:"listen_port"`
	// TargetPort is the upstream port. | TargetPort 是上游端口。
	TargetPort int `json:"target_port"`
	// BytesIn is the number of bytes received from clients. | BytesIn 是从客户端接收的字节数。
	BytesIn int64 `json:"bytes_in"`
	// BytesOut is the number of bytes sent back to clients. | BytesOut 是回送给客户端的字节数。
	BytesOut int64 `json:"bytes_out"`
	// ActiveConns is the current number of active connections or sessions. | ActiveConns 是当前活动连接或会话数。
	ActiveConns int64 `json:"active_conns"`
	// TotalConns is the cumulative connection or session count. | TotalConns 是累计连接或会话数。
	TotalConns int64 `json:"total_conns"`
	// RejectedConns is the number of TCP connections rejected by the cap. | RejectedConns 是因上限被拒绝的 TCP 连接数。
	RejectedConns int64 `json:"rejected_conns"`
	// DroppedPackets is the number of UDP packets dropped by the cap. | DroppedPackets 是因上限被丢弃的 UDP 数据包数。
	DroppedPackets int64 `json:"dropped_packets"`
	// Enabled controls whether the rule starts at boot. | Enabled 控制规则是否在启动时运行。
	Enabled bool `json:"enabled"`
	// AddFirewall controls automatic host firewall synchronization. | AddFirewall 控制是否自动同步主机防火墙。
	AddFirewall bool `json:"add_firewall"`
	// TargetScheme is the upstream scheme for HTTP/HTTPS rules. | TargetScheme 是 HTTP/HTTPS 规则的上游协议。
	TargetScheme string `json:"target_scheme,omitempty"`
	// TLSCertFile is the listener certificate PEM path for HTTPS rules. | TLSCertFile 是 HTTPS 规则监听证书 PEM 路径。
	TLSCertFile string `json:"tls_cert_file,omitempty"`
	// TLSKeyFile is the listener private key PEM path for HTTPS rules. | TLSKeyFile 是 HTTPS 规则监听私钥 PEM 路径。
	TLSKeyFile string `json:"tls_key_file,omitempty"`
	// ACMEEnabled obtains and renews the listener certificate through ACME. | ACMEEnabled 通过 ACME 获取并续期监听证书。
	ACMEEnabled bool `json:"acme_enabled"`
	// ACMEDomains lists the certificate DNS names. | ACMEDomains 列出证书 DNS 名称。
	ACMEDomains []string `json:"acme_domains,omitempty"`
	// ACMEEmail is the ACME account contact email. | ACMEEmail 是 ACME 账户联系邮箱。
	ACMEEmail string `json:"acme_email,omitempty"`
	// ACMEDirectory is production, staging, or an ACME directory URL. | ACMEDirectory 为 production、staging 或 ACME 目录 URL。
	ACMEDirectory string `json:"acme_directory,omitempty"`
	// ACMECertCacheDir is the certificate cache directory. | ACMECertCacheDir 是证书缓存目录。
	ACMECertCacheDir string `json:"acme_cache_dir,omitempty"`
	// TLSState is the live certificate source: static, acme, self-signed, or temporary. | TLSState 是实时证书来源：static、acme、self-signed 或 temporary。
	TLSState string `json:"tls_state,omitempty"`
	// TLSExpiresAt is the live certificate expiry time. | TLSExpiresAt 是实时证书到期时间。
	TLSExpiresAt time.Time `json:"tls_expires_at,omitzero"`
	// UpstreamRootCAFile is an optional extra root CA for HTTPS upstreams. | UpstreamRootCAFile 是 HTTPS 上游可选附加根 CA。
	UpstreamRootCAFile string `json:"upstream_root_ca_file,omitempty"`
	// UpstreamServerName overrides upstream TLS SNI/verification name. | UpstreamServerName 覆盖上游 TLS SNI/校验名称。
	UpstreamServerName string `json:"upstream_server_name,omitempty"`
	// PreserveHost keeps the inbound Host header for HTTP/HTTPS rules. | PreserveHost 在 HTTP/HTTPS 规则中保留入站 Host 头。
	PreserveHost bool `json:"preserve_host"`
	// WebSocketEnabled allows WebSocket upgrades; nil defaults to true. | WebSocketEnabled 允许 WebSocket 升级；nil 默认 true。
	WebSocketEnabled *bool `json:"websocket_enabled,omitempty"`
	// SSEEnabled allows text/event-stream streaming; nil defaults to true. | SSEEnabled 允许 text/event-stream 流式响应；nil 默认 true。
	SSEEnabled *bool `json:"sse_enabled,omitempty"`
	// HeaderForwarding forwards X-Forwarded-* metadata; nil defaults to true. | HeaderForwarding 转发 X-Forwarded-* 元数据；nil 默认 true。
	HeaderForwarding *bool `json:"header_forwarding,omitempty"`
	// WAFEnabled turns on per-rule WAF inspection for HTTP/HTTPS rules. | WAFEnabled 为 HTTP/HTTPS 规则开启按规则 WAF 检测。
	WAFEnabled bool `json:"waf_enabled"`
	// WAFMode is off, detect, or block. | WAFMode 为 off、detect 或 block。
	WAFMode string `json:"waf_mode,omitempty"`
	// WAFRuleFiles lists local SecLang rule files. | WAFRuleFiles 列出本地 SecLang 规则文件。
	WAFRuleFiles []string `json:"waf_rule_files,omitempty"`
	// WAFDirectives lists inline SecLang directives. | WAFDirectives 列出内联 SecLang 指令。
	WAFDirectives []string `json:"waf_directives,omitempty"`
	// WAFExcludePaths lists URL path prefixes excluded from WAF inspection. | WAFExcludePaths 列出跳过 WAF 检测的 URL 路径前缀。
	WAFExcludePaths []string `json:"waf_exclude_paths,omitempty"`
	// WAFRequestBodyLimit caps the inspected request body in bytes. | WAFRequestBodyLimit 限制被检测请求体字节数。
	WAFRequestBodyLimit int `json:"waf_request_body_limit,omitempty"`
	// WAFResponseBodyAccess enables response body inspection. | WAFResponseBodyAccess 开启响应体检测。
	WAFResponseBodyAccess bool `json:"waf_response_body_access"`
	// Backends lists group upstream members; empty keeps single-target mode. | Backends 列出群组上游成员；为空保持单目标模式。
	Backends []Backend `json:"backends,omitempty"`
	// LoadBalance is the group selection strategy. | LoadBalance 是群组选择策略。
	LoadBalance LBAlgorithm `json:"load_balance,omitempty"`
	// HealthCheck configures active backend probes. | HealthCheck 配置主动后端探测。
	HealthCheck *HealthCheck `json:"health_check,omitempty"`
	// HTTPRoutes routes HTTP requests to backend subsets. | HTTPRoutes 把 HTTP 请求路由到后端子集。
	HTTPRoutes []HTTPRoute `json:"http_routes,omitempty"`
}

// RuntimeFields is the set of rule fields that are never persisted.
// RuntimeFields 是永不持久化的规则字段集合。
type RuntimeFields struct {
	// Status is the live rule status. | Status 是实时规则状态。
	Status RuleStatus
	// ErrorMsg is the current error message. | ErrorMsg 是当前错误信息。
	ErrorMsg string
	// BytesIn is the received byte count. | BytesIn 是接收字节数。
	BytesIn int64
	// BytesOut is the sent byte count. | BytesOut 是发送字节数。
	BytesOut int64
	// ActiveConns is the active connection count. | ActiveConns 是活动连接数。
	ActiveConns int64
	// TotalConns is the cumulative connection count. | TotalConns 是累计连接数。
	TotalConns int64
	// RejectedConns is the rejected TCP connection count. | RejectedConns 是拒绝的 TCP 连接数。
	RejectedConns int64
	// DroppedPackets is the dropped UDP packet count. | DroppedPackets 是丢弃的 UDP 包数。
	DroppedPackets int64
}

// ClearRuntime removes live-only fields before persistence.
// ClearRuntime 在持久化前清除仅运行期字段。
func (r *ForwardRule) ClearRuntime() {
	if r == nil {
		return
	}
	r.Status = ""
	r.ErrorMsg = ""
	r.BytesIn = 0
	r.BytesOut = 0
	r.ActiveConns = 0
	r.TotalConns = 0
	r.RejectedConns = 0
	r.DroppedPackets = 0
	r.TLSState = ""
	r.TLSExpiresAt = time.Time{}
}

// ApplyRuntime copies live-only fields onto the rule.
// ApplyRuntime 把仅运行期字段复制到规则上。
func (r *ForwardRule) ApplyRuntime(rt RuntimeFields) {
	if r == nil {
		return
	}
	r.Status = rt.Status
	r.ErrorMsg = rt.ErrorMsg
	r.BytesIn = rt.BytesIn
	r.BytesOut = rt.BytesOut
	r.ActiveConns = rt.ActiveConns
	r.TotalConns = rt.TotalConns
	r.RejectedConns = rt.RejectedConns
	r.DroppedPackets = rt.DroppedPackets
}

// CreateRuleRequest is the API request for creating a rule.
// CreateRuleRequest 是创建规则的 API 请求。
type CreateRuleRequest struct {
	// Name is the human-readable rule name. | Name 是用户可读的规则名称。
	Name string `json:"name"`
	// ListenAddr is the bind address; empty defaults to 0.0.0.0. | ListenAddr 是绑定地址；空值默认 0.0.0.0。
	ListenAddr string `json:"listen_addr"`
	// Protocol is tcp, udp, or both; empty defaults to tcp. | Protocol 为 tcp、udp 或 both；空值默认 tcp。
	Protocol Protocol `json:"protocol"`
	// TargetAddr is the upstream host or IP. | TargetAddr 是上游主机或 IP。
	TargetAddr string `json:"target_addr"`
	// Comment is an optional note. | Comment 是可选备注。
	Comment string `json:"comment"`
	// ListenPort is the local listen port. | ListenPort 是本地监听端口。
	ListenPort int `json:"listen_port"`
	// TargetPort is the upstream port. | TargetPort 是上游端口。
	TargetPort int `json:"target_port"`
	// AddFirewall enables automatic firewall synchronization. | AddFirewall 启用自动防火墙同步。
	AddFirewall *bool `json:"add_firewall"`
	// Enabled starts the rule immediately; nil defaults to true. | Enabled 立即启动规则；nil 默认 true。
	Enabled *bool `json:"enabled"`
	// TargetScheme is the upstream scheme for HTTP/HTTPS rules. | TargetScheme 是 HTTP/HTTPS 规则的上游协议。
	TargetScheme string `json:"target_scheme"`
	// TLSCertFile is the listener certificate PEM path for HTTPS rules. | TLSCertFile 是 HTTPS 规则监听证书 PEM 路径。
	TLSCertFile string `json:"tls_cert_file"`
	// TLSKeyFile is the listener private key PEM path for HTTPS rules. | TLSKeyFile 是 HTTPS 规则监听私钥 PEM 路径。
	TLSKeyFile string `json:"tls_key_file"`
	// ACMEEnabled obtains and renews the listener certificate through ACME. | ACMEEnabled 通过 ACME 获取并续期监听证书。
	ACMEEnabled bool `json:"acme_enabled"`
	// ACMEDomains lists the certificate DNS names. | ACMEDomains 列出证书 DNS 名称。
	ACMEDomains []string `json:"acme_domains"`
	// ACMEEmail is the ACME account contact email. | ACMEEmail 是 ACME 账户联系邮箱。
	ACMEEmail string `json:"acme_email"`
	// ACMEDirectory is production, staging, or an ACME directory URL. | ACMEDirectory 为 production、staging 或 ACME 目录 URL。
	ACMEDirectory string `json:"acme_directory"`
	// ACMECertCacheDir is the certificate cache directory. | ACMECertCacheDir 是证书缓存目录。
	ACMECertCacheDir string `json:"acme_cache_dir"`
	// UpstreamRootCAFile is an optional extra root CA for HTTPS upstreams. | UpstreamRootCAFile 是 HTTPS 上游可选附加根 CA。
	UpstreamRootCAFile string `json:"upstream_root_ca_file"`
	// UpstreamServerName overrides upstream TLS SNI/verification name. | UpstreamServerName 覆盖上游 TLS SNI/校验名称。
	UpstreamServerName string `json:"upstream_server_name"`
	// PreserveHost keeps the inbound Host header. | PreserveHost 保留入站 Host 头。
	PreserveHost bool `json:"preserve_host"`
	// WebSocketEnabled allows WebSocket upgrades; nil defaults to true. | WebSocketEnabled 允许 WebSocket 升级；nil 默认 true。
	WebSocketEnabled *bool `json:"websocket_enabled"`
	// SSEEnabled allows SSE streaming; nil defaults to true. | SSEEnabled 允许 SSE 流式响应；nil 默认 true。
	SSEEnabled *bool `json:"sse_enabled"`
	// HeaderForwarding forwards X-Forwarded-* metadata; nil defaults to true. | HeaderForwarding 转发 X-Forwarded-* 元数据；nil 默认 true。
	HeaderForwarding *bool `json:"header_forwarding"`
	// WAFEnabled turns on per-rule WAF inspection. | WAFEnabled 开启按规则 WAF 检测。
	WAFEnabled bool `json:"waf_enabled"`
	// WAFMode is off, detect, or block. | WAFMode 为 off、detect 或 block。
	WAFMode string `json:"waf_mode"`
	// WAFRuleFiles lists local SecLang rule files. | WAFRuleFiles 列出本地 SecLang 规则文件。
	WAFRuleFiles []string `json:"waf_rule_files"`
	// WAFDirectives lists inline SecLang directives. | WAFDirectives 列出内联 SecLang 指令。
	WAFDirectives []string `json:"waf_directives"`
	// WAFExcludePaths lists path prefixes excluded from WAF inspection. | WAFExcludePaths 列出跳过 WAF 检测的路径前缀。
	WAFExcludePaths []string `json:"waf_exclude_paths"`
	// WAFRequestBodyLimit caps the inspected request body in bytes. | WAFRequestBodyLimit 限制被检测请求体字节数。
	WAFRequestBodyLimit int `json:"waf_request_body_limit"`
	// WAFResponseBodyAccess enables response body inspection. | WAFResponseBodyAccess 开启响应体检测。
	WAFResponseBodyAccess bool `json:"waf_response_body_access"`
	// Backends lists group upstream members. | Backends 列出群组上游成员。
	Backends []Backend `json:"backends"`
	// LoadBalance is the group selection strategy. | LoadBalance 是群组选择策略。
	LoadBalance LBAlgorithm `json:"load_balance"`
	// HealthCheck configures active backend probes. | HealthCheck 配置主动后端探测。
	HealthCheck *HealthCheck `json:"health_check"`
	// HTTPRoutes routes HTTP requests to backend subsets. | HTTPRoutes 把 HTTP 请求路由到后端子集。
	HTTPRoutes []HTTPRoute `json:"http_routes"`
}

// UpdateRuleRequest is the partial update request for a rule.
// UpdateRuleRequest 是规则的局部更新请求。
type UpdateRuleRequest struct {
	// Name is the new rule name. | Name 是新规则名称。
	Name *string `json:"name"`
	// ListenAddr is the new bind address. | ListenAddr 是新的绑定地址。
	ListenAddr *string `json:"listen_addr"`
	// ListenPort is the new local port. | ListenPort 是新的本地端口。
	ListenPort *int `json:"listen_port"`
	// Protocol is the new transport selection. | Protocol 是新的传输协议选择。
	Protocol *Protocol `json:"protocol"`
	// TargetAddr is the new upstream host or IP. | TargetAddr 是新的上游主机或 IP。
	TargetAddr *string `json:"target_addr"`
	// TargetPort is the new upstream port. | TargetPort 是新的上游端口。
	TargetPort *int `json:"target_port"`
	// AddFirewall toggles automatic firewall synchronization. | AddFirewall 切换自动防火墙同步。
	AddFirewall *bool `json:"add_firewall"`
	// Comment replaces the note. | Comment 替换备注。
	Comment *string `json:"comment"`
	// Enabled starts or stops the rule. | Enabled 启动或停止规则。
	Enabled *bool `json:"enabled"`
	// TargetScheme is the upstream scheme for HTTP/HTTPS rules. | TargetScheme 是 HTTP/HTTPS 规则的上游协议。
	TargetScheme *string `json:"target_scheme"`
	// TLSCertFile is the listener certificate PEM path for HTTPS rules. | TLSCertFile 是 HTTPS 规则监听证书 PEM 路径。
	TLSCertFile *string `json:"tls_cert_file"`
	// TLSKeyFile is the listener private key PEM path for HTTPS rules. | TLSKeyFile 是 HTTPS 规则监听私钥 PEM 路径。
	TLSKeyFile *string `json:"tls_key_file"`
	// ACMEEnabled obtains and renews the listener certificate through ACME. | ACMEEnabled 通过 ACME 获取并续期监听证书。
	ACMEEnabled *bool `json:"acme_enabled"`
	// ACMEDomains lists the certificate DNS names. | ACMEDomains 列出证书 DNS 名称。
	ACMEDomains *[]string `json:"acme_domains"`
	// ACMEEmail is the ACME account contact email. | ACMEEmail 是 ACME 账户联系邮箱。
	ACMEEmail *string `json:"acme_email"`
	// ACMEDirectory is production, staging, or an ACME directory URL. | ACMEDirectory 为 production、staging 或 ACME 目录 URL。
	ACMEDirectory *string `json:"acme_directory"`
	// ACMECertCacheDir is the certificate cache directory. | ACMECertCacheDir 是证书缓存目录。
	ACMECertCacheDir *string `json:"acme_cache_dir"`
	// UpstreamRootCAFile is an optional extra root CA for HTTPS upstreams. | UpstreamRootCAFile 是 HTTPS 上游可选附加根 CA。
	UpstreamRootCAFile *string `json:"upstream_root_ca_file"`
	// UpstreamServerName overrides upstream TLS SNI/verification name. | UpstreamServerName 覆盖上游 TLS SNI/校验名称。
	UpstreamServerName *string `json:"upstream_server_name"`
	// PreserveHost keeps the inbound Host header. | PreserveHost 保留入站 Host 头。
	PreserveHost *bool `json:"preserve_host"`
	// WebSocketEnabled overrides WebSocket upgrade support. | WebSocketEnabled 覆盖 WebSocket 升级支持。
	WebSocketEnabled *bool `json:"websocket_enabled"`
	// SSEEnabled overrides SSE streaming support. | SSEEnabled 覆盖 SSE 流式响应支持。
	SSEEnabled *bool `json:"sse_enabled"`
	// HeaderForwarding overrides X-Forwarded-* forwarding. | HeaderForwarding 覆盖 X-Forwarded-* 转发。
	HeaderForwarding *bool `json:"header_forwarding"`
	// WAFEnabled turns on per-rule WAF inspection. | WAFEnabled 开启按规则 WAF 检测。
	WAFEnabled *bool `json:"waf_enabled"`
	// WAFMode is off, detect, or block. | WAFMode 为 off、detect 或 block。
	WAFMode *string `json:"waf_mode"`
	// WAFRuleFiles lists local SecLang rule files. | WAFRuleFiles 列出本地 SecLang 规则文件。
	WAFRuleFiles *[]string `json:"waf_rule_files"`
	// WAFDirectives lists inline SecLang directives. | WAFDirectives 列出内联 SecLang 指令。
	WAFDirectives *[]string `json:"waf_directives"`
	// WAFExcludePaths lists path prefixes excluded from WAF inspection. | WAFExcludePaths 列出跳过 WAF 检测的路径前缀。
	WAFExcludePaths *[]string `json:"waf_exclude_paths"`
	// WAFRequestBodyLimit caps the inspected request body in bytes. | WAFRequestBodyLimit 限制被检测请求体字节数。
	WAFRequestBodyLimit *int `json:"waf_request_body_limit"`
	// WAFResponseBodyAccess enables response body inspection. | WAFResponseBodyAccess 开启响应体检测。
	WAFResponseBodyAccess *bool `json:"waf_response_body_access"`
	// Backends replaces the group member list. | Backends 替换群组成员列表。
	Backends *[]Backend `json:"backends"`
	// LoadBalance replaces the group selection strategy. | LoadBalance 替换群组选择策略。
	LoadBalance *LBAlgorithm `json:"load_balance"`
	// HealthCheck replaces the active probe policy. | HealthCheck 替换主动探测策略。
	HealthCheck OptionalHealthCheck `json:"health_check"`
	// HTTPRoutes replaces the HTTP route list. | HTTPRoutes 替换 HTTP 路由列表。
	HTTPRoutes *[]HTTPRoute `json:"http_routes"`
}

// ToggleRuleRequest is the enable/disable request.
// ToggleRuleRequest 是启用/禁用请求。
type ToggleRuleRequest struct {
	// Enabled is the desired state. | Enabled 是目标状态。
	Enabled *bool `json:"enabled"`
}

// WSLImportRequest is the API request for importing WSL2 listening ports.
// WSLImportRequest 是导入 WSL2 监听端口的 API 请求。
type WSLImportRequest struct {
	// Distro is the WSL2 distribution name. | Distro 是 WSL2 发行版名称。
	Distro string `json:"distro"`
	// TargetAddr overrides the auto-detected WSL2 IP. | TargetAddr 覆盖自动探测的 WSL2 IP。
	TargetAddr string `json:"target_addr"`
	// Ports is the selected listening ports. | Ports 是选中的监听端口。
	Ports []WSLPort `json:"ports"`
}

// WSLDistro is a WSL2 distribution description.
// WSLDistro 是 WSL2 发行版描述。
type WSLDistro struct {
	// Name is the distribution name. | Name 是发行版名称。
	Name string `json:"name"`
	// State is the runtime state reported by WSL. | State 是 WSL 报告的运行状态。
	State string `json:"state"`
	// Version is the WSL version. | Version 是 WSL 版本。
	Version string `json:"version"`
	// Default marks the default distribution. | Default 标记默认发行版。
	Default bool `json:"default"`
}

// WSLPort is a listening port discovered inside a WSL2 distribution.
// WSLPort 是 WSL2 发行版内发现的监听端口。
type WSLPort struct {
	// Protocol is tcp or udp. | Protocol 为 tcp 或 udp。
	Protocol string `json:"protocol"`
	// Process is the owning process name when available. | Process 是可用时的所属进程名。
	Process string `json:"process"`
	// LocalAddr is the address reported by ss. | LocalAddr 是 ss 报告的地址。
	LocalAddr string `json:"local_addr"`
	// Port is the listening port. | Port 是监听端口。
	Port int `json:"port"`
}

// WSLCapability describes whether WSL import can be offered.
// WSLCapability 描述是否可提供 WSL 导入能力。
type WSLCapability struct {
	// Reason explains why import is unavailable. | Reason 说明导入不可用的原因。
	Reason string `json:"reason,omitempty"`
	// Distros lists installed distributions. | Distros 列出已安装发行版。
	Distros []WSLDistro `json:"distros,omitempty"`
	// Supported reports whether the OS is Windows. | Supported 表示操作系统是否为 Windows。
	Supported bool `json:"supported"`
	// Installed reports whether wsl.exe exists. | Installed 表示 wsl.exe 是否存在。
	Installed bool `json:"installed"`
	// Enabled reports whether WSL2 is enabled. | Enabled 表示 WSL2 是否已启用。
	Enabled bool `json:"enabled"`
	// HasDistros reports whether at least one distribution exists. | HasDistros 表示是否至少存在一个发行版。
	HasDistros bool `json:"has_distros"`
	// ShowImport controls whether the UI shows the import entry. | ShowImport 控制前端是否显示导入入口。
	ShowImport bool `json:"show_import"`
}

// Stats is the aggregated rule statistics payload.
// Stats 是聚合规则统计载荷。
type Stats struct {
	// TotalRules is the number of rules. | TotalRules 是规则总数。
	TotalRules int `json:"total_rules"`
	// EnabledRules is the number of enabled rules. | EnabledRules 是启用规则数。
	EnabledRules int `json:"enabled_rules"`
	// ActiveRules is the number of rules with live forwarders. | ActiveRules 是拥有活动转发器的规则数。
	ActiveRules int `json:"active_rules"`
	// ErrorRules is the number of rules in error state. | ErrorRules 是处于错误状态的规则数。
	ErrorRules int `json:"error_rules"`
	// TotalBytesIn is the cumulative received bytes. | TotalBytesIn 是累计接收字节数。
	TotalBytesIn int64 `json:"total_bytes_in"`
	// TotalBytesOut is the cumulative sent bytes. | TotalBytesOut 是累计发送字节数。
	TotalBytesOut int64 `json:"total_bytes_out"`
	// TotalConns is the cumulative connection count. | TotalConns 是累计连接数。
	TotalConns int64 `json:"total_conns"`
	// ActiveConns is the current active connection count. | ActiveConns 是当前活动连接数。
	ActiveConns int64 `json:"active_conns"`
	// RejectedConns is the cumulative rejected TCP connection count. | RejectedConns 是累计拒绝的 TCP 连接数。
	RejectedConns int64 `json:"rejected_conns"`
	// DroppedPackets is the cumulative dropped UDP packet count. | DroppedPackets 是累计丢弃的 UDP 包数。
	DroppedPackets int64 `json:"dropped_packets"`
}

// RuleHealthSummary groups rule counts by status.
// RuleHealthSummary 按状态分组规则数量。
type RuleHealthSummary struct {
	// Active is the active rule count. | Active 是运行中规则数。
	Active int `json:"active"`
	// Inactive is the disabled rule count. | Inactive 是已禁用规则数。
	Inactive int `json:"inactive"`
	// Error is the error rule count. | Error 是错误规则数。
	Error int `json:"error"`
}

// RuntimeDiagnostics captures process-level runtime signals.
// RuntimeDiagnostics 捕获进程级运行时信号。
type RuntimeDiagnostics struct {
	// LastGC is the UTC time of the last completed GC cycle, when known. | LastGC 是已知时最近一次 GC 完成的 UTC 时间。
	LastGC time.Time `json:"last_gc,omitzero"`
	// Goroutines is the current goroutine count. | Goroutines 是当前协程数。
	Goroutines int `json:"goroutines"`
	// HeapAllocBytes is the allocated heap bytes. | HeapAllocBytes 是已分配堆字节数。
	HeapAllocBytes uint64 `json:"heap_alloc_bytes"`
	// HeapInuseBytes is the in-use heap bytes. | HeapInuseBytes 是使用中堆字节数。
	HeapInuseBytes uint64 `json:"heap_inuse_bytes"`
	// HeapObjects is the number of live heap objects. | HeapObjects 是存活堆对象数。
	HeapObjects uint64 `json:"heap_objects"`
	// PauseTotalNs is the cumulative GC pause time in nanoseconds. | PauseTotalNs 是累计 GC 暂停时间（纳秒）。
	PauseTotalNs uint64 `json:"pause_total_ns"`
	// GoroutinesRunning is the number of running goroutines. | GoroutinesRunning 是运行中的协程数。
	GoroutinesRunning uint64 `json:"goroutines_running"`
	// GoroutinesRunnable is the number of runnable goroutines. | GoroutinesRunnable 是可运行协程数。
	GoroutinesRunnable uint64 `json:"goroutines_runnable"`
	// GoroutinesWaiting is the number of waiting goroutines. | GoroutinesWaiting 是等待中协程数。
	GoroutinesWaiting uint64 `json:"goroutines_waiting"`
	// GoroutinesSyscall is the number of goroutines in syscalls. | GoroutinesSyscall 是处于系统调用的协程数。
	GoroutinesSyscall uint64 `json:"goroutines_syscall"`
	// ThreadsLive is the number of OS threads. | ThreadsLive 是操作系统线程数。
	ThreadsLive uint64 `json:"threads_live"`
	// NumGC is the number of completed GC cycles. | NumGC 是完成的 GC 周期数。
	NumGC uint32 `json:"num_gc"`
	// NumCPU is the logical CPU count. | NumCPU 是逻辑 CPU 数。
	NumCPU int `json:"num_cpu"`
	// GOMAXPROCS is the current GOMAXPROCS value. | GOMAXPROCS 是当前 GOMAXPROCS 值。
	GOMAXPROCS int `json:"gomaxprocs"`
	// MemoryTotalBytes is the host memory total, when known. | MemoryTotalBytes 是宿主内存总量（已知时）。
	MemoryTotalBytes uint64 `json:"memory_total_bytes,omitempty"`
	// MemoryAvailableBytes is the host available memory, when known. | MemoryAvailableBytes 是宿主可用内存（已知时）。
	MemoryAvailableBytes uint64 `json:"memory_available_bytes,omitempty"`
}

// PoolDiagnostics captures bounded worker pool state.
// PoolDiagnostics 捕获有界协程池状态。
type PoolDiagnostics struct {
	// Running is the number of workers executing tasks. | Running 是正在执行任务的 worker 数。
	Running int `json:"running"`
	// Free is the number of idle workers. | Free 是空闲 worker 数。
	Free int `json:"free"`
	// Cap is the configured worker capacity. | Cap 是配置的 worker 容量。
	Cap int `json:"cap"`
	// Queued is the approximate queued task count. | Queued 是近似排队任务数。
	Queued int `json:"queued"`
	// Rejected is the number of rejected submissions. | Rejected 是被拒绝的提交数。
	Rejected uint64 `json:"rejected"`
	// Dropped is the number of dropped queued tasks. | Dropped 是被丢弃的排队任务数。
	Dropped uint64 `json:"dropped"`
}

// ProtocolTrafficDiagnostics captures protocol-specific forwarding activity.
// ProtocolTrafficDiagnostics 捕获按协议区分的转发活动。
type ProtocolTrafficDiagnostics struct {
	// ConfiguredRules is the number of rules configured for the protocol. | ConfiguredRules 是为该协议配置的规则数。
	ConfiguredRules int `json:"configured_rules"`
	// ActiveForwarders is the number of live forwarders. | ActiveForwarders 是活动转发器数。
	ActiveForwarders int `json:"active_forwarders"`
	// BytesIn is the received byte count. | BytesIn 是接收字节数。
	BytesIn int64 `json:"bytes_in"`
	// BytesOut is the sent byte count. | BytesOut 是发送字节数。
	BytesOut int64 `json:"bytes_out"`
	// ActiveConns is the active connection count. | ActiveConns 是活动连接数。
	ActiveConns int64 `json:"active_conns"`
	// TotalConns is the cumulative connection count. | TotalConns 是累计连接数。
	TotalConns int64 `json:"total_conns"`
}

// ProtocolBreakdownDiagnostics groups protocol-specific diagnostics.
// ProtocolBreakdownDiagnostics 分组按协议区分的诊断信息。
type ProtocolBreakdownDiagnostics struct {
	// TCP holds TCP diagnostics. | TCP 保存 TCP 诊断信息。
	TCP ProtocolTrafficDiagnostics `json:"tcp"`
	// UDP holds UDP diagnostics. | UDP 保存 UDP 诊断信息。
	UDP ProtocolTrafficDiagnostics `json:"udp"`
	// HTTP holds HTTP forwarding diagnostics. | HTTP 保存 HTTP 转发诊断信息。
	HTTP ProtocolTrafficDiagnostics `json:"http"`
	// HTTPS holds HTTPS forwarding diagnostics. | HTTPS 保存 HTTPS 转发诊断信息。
	HTTPS ProtocolTrafficDiagnostics `json:"https"`
}

// RuleErrorSummary captures a single rule error for diagnostics display.
// RuleErrorSummary 捕获用于诊断展示的单条规则错误。
type RuleErrorSummary struct {
	// UpdatedAt is the last configuration update time. | UpdatedAt 是最近配置更新时间。
	UpdatedAt time.Time `json:"updated_at,omitzero"`
	// LastErrorAt is the last error time. | LastErrorAt 是最近错误时间。
	LastErrorAt time.Time `json:"last_error_at,omitzero"`
	// LastStatusChangeAt is the last status transition time. | LastStatusChangeAt 是最近状态变化时间。
	LastStatusChangeAt time.Time `json:"last_status_change_at,omitzero"`
	// ID is the rule ID. | ID 是规则 ID。
	ID string `json:"id"`
	// Name is the rule name. | Name 是规则名称。
	Name string `json:"name"`
	// Protocol is the transport selection. | Protocol 是传输协议选择。
	Protocol Protocol `json:"protocol"`
	// Status is the live status. | Status 是实时状态。
	Status RuleStatus `json:"status"`
	// ListenAddr is the bind address. | ListenAddr 是绑定地址。
	ListenAddr string `json:"listen_addr"`
	// Error is the current or last error message. | Error 是当前或最近错误信息。
	Error string `json:"error"`
	// ListenPort is the local port. | ListenPort 是本地端口。
	ListenPort int `json:"listen_port"`
	// ErrorCount is the cumulative error count. | ErrorCount 是累计错误次数。
	ErrorCount int64 `json:"error_count"`
}

// RuleTrafficSummary captures rule-level traffic and activity.
// RuleTrafficSummary 捕获规则级流量与活动。
type RuleTrafficSummary struct {
	// UpdatedAt is the last configuration update time. | UpdatedAt 是最近配置更新时间。
	UpdatedAt time.Time `json:"updated_at,omitzero"`
	// LastErrorAt is the last error time. | LastErrorAt 是最近错误时间。
	LastErrorAt time.Time `json:"last_error_at,omitzero"`
	// LastStatusChangeAt is the last status transition time. | LastStatusChangeAt 是最近状态变化时间。
	LastStatusChangeAt time.Time `json:"last_status_change_at,omitzero"`
	// ID is the rule ID. | ID 是规则 ID。
	ID string `json:"id"`
	// Name is the rule name. | Name 是规则名称。
	Name string `json:"name"`
	// Protocol is the transport selection. | Protocol 是传输协议选择。
	Protocol Protocol `json:"protocol"`
	// Status is the live status. | Status 是实时状态。
	Status RuleStatus `json:"status"`
	// ListenAddr is the bind address. | ListenAddr 是绑定地址。
	ListenAddr string `json:"listen_addr"`
	// ListenPort is the local port. | ListenPort 是本地端口。
	ListenPort int `json:"listen_port"`
	// BytesIn is the received byte count. | BytesIn 是接收字节数。
	BytesIn int64 `json:"bytes_in"`
	// BytesOut is the sent byte count. | BytesOut 是发送字节数。
	BytesOut int64 `json:"bytes_out"`
	// TotalBytes is the sum of received and sent bytes. | TotalBytes 是接收与发送字节之和。
	TotalBytes int64 `json:"total_bytes"`
	// ActiveConns is the active connection count. | ActiveConns 是活动连接数。
	ActiveConns int64 `json:"active_conns"`
	// TotalConns is the cumulative connection count. | TotalConns 是累计连接数。
	TotalConns int64 `json:"total_conns"`
}

// BackendDiagnostics is one group backend health snapshot.
// BackendDiagnostics 是单个群组后端的健康快照。
type BackendDiagnostics struct {
	// RuleID is the owning rule. | RuleID 是所属规则。
	RuleID string `json:"rule_id"`
	// RuleName is the owning rule name. | RuleName 是所属规则名称。
	RuleName string `json:"rule_name"`
	// BackendID is the backend identifier. | BackendID 是后端标识。
	BackendID string `json:"backend_id"`
	// Name is the backend display name. | Name 是后端显示名称。
	Name string `json:"name,omitempty"`
	// Address is the backend address. | Address 是后端地址。
	Address string `json:"address"`
	// Port is the backend port. | Port 是后端端口。
	Port int `json:"port"`
	// Weight is the backend weight. | Weight 是后端权重。
	Weight int `json:"weight"`
	// Enabled reports administrative enablement. | Enabled 表示管理上是否启用。
	Enabled bool `json:"enabled"`
	// Healthy reports the latest health state. | Healthy 表示最近健康状态。
	Healthy bool `json:"healthy"`
	// Inflight is the current connection/request/session count. | Inflight 是当前连接/请求/会话数。
	Inflight int64 `json:"inflight"`
	// Failures is the consecutive failure count. | Failures 是连续失败数。
	Failures int32 `json:"failures"`
	// Rises is the consecutive success count. | Rises 是连续成功数。
	Rises int32 `json:"rises"`
	// LastError is the latest probe error. | LastError 是最近探测错误。
	LastError string `json:"last_error,omitempty"`
	// LastCheck is the latest probe time. | LastCheck 是最近探测时间。
	LastCheck time.Time `json:"last_check,omitzero"`
}

// ManagerDiagnostics captures manager, cache, and runtime forwarding state.
// ManagerDiagnostics 捕获管理器、缓存与运行期转发状态。
type ManagerDiagnostics struct {
	// Stats is the aggregated statistics. | Stats 是聚合统计。
	Stats *Stats `json:"stats"`
	// HotRules is the top rules by active/traffic/connections. | HotRules 是按活动、流量、连接排序的热点规则。
	HotRules []RuleTrafficSummary `json:"hot_rules"`
	// TopActiveRules is the top rules by active connections. | TopActiveRules 是按活动连接排序的规则。
	TopActiveRules []RuleTrafficSummary `json:"top_active_rules"`
	// TopTrafficRules is the top rules by total traffic. | TopTrafficRules 是按总流量排序的规则。
	TopTrafficRules []RuleTrafficSummary `json:"top_traffic_rules"`
	// TopErrorRules is the top rules by error count. | TopErrorRules 是按错误次数排序的规则。
	TopErrorRules []RuleErrorSummary `json:"top_error_rules"`
	// Errors is the current rule errors. | Errors 是当前规则错误。
	Errors []RuleErrorSummary `json:"errors,omitempty"`
	// Protocols is the per-protocol breakdown. | Protocols 是按协议区分的明细。
	Protocols ProtocolBreakdownDiagnostics `json:"protocols"`
	// RuleHealth groups rules by status. | RuleHealth 按状态分组规则。
	RuleHealth RuleHealthSummary `json:"rule_health"`
	// CachedRules is the number of rules held in memory. | CachedRules 是内存中的规则数。
	CachedRules int `json:"cached_rules"`
	// ActiveForwarders is the number of live forwarder sets. | ActiveForwarders 是活动转发器集合数。
	ActiveForwarders int `json:"active_forwarders"`
	// ErrorRules is the number of rules in error state. | ErrorRules 是处于错误状态的规则数。
	ErrorRules int `json:"error_rules"`
	// DroppedPackets is the cumulative dropped UDP packet count. | DroppedPackets 是累计丢弃的 UDP 包数。
	DroppedPackets int64 `json:"dropped_packets"`
	// RejectedConns is the cumulative rejected TCP connection count. | RejectedConns 是累计拒绝的 TCP 连接数。
	RejectedConns int64 `json:"rejected_conns"`
	// Backends lists group backend health snapshots. | Backends 列出群组后端健康快照。
	Backends []BackendDiagnostics `json:"backends,omitempty"`
}

// DiagnosticsResponse is the payload returned by the diagnostics endpoint.
// DiagnosticsResponse 是诊断端点返回的载荷。
type DiagnosticsResponse struct {
	// Timestamp is the snapshot time in UTC. | Timestamp 是 UTC 快照时间。
	Timestamp time.Time `json:"timestamp"`
	// Runtime is the process runtime snapshot. | Runtime 是进程运行时快照。
	Runtime RuntimeDiagnostics `json:"runtime"`
	// Manager is the forwarding manager snapshot. | Manager 是转发管理器快照。
	Manager ManagerDiagnostics `json:"manager"`
	// Pool is the UDP worker pool snapshot. | Pool 是 UDP worker 池快照。
	Pool PoolDiagnostics `json:"pool"`
}

// DashboardResponse is the dashboard aggregate payload.
// DashboardResponse 是仪表盘聚合载荷。
type DashboardResponse struct {
	// Stats is the aggregated statistics. | Stats 是聚合统计。
	Stats *Stats `json:"stats"`
	// Rules is the rule list with live runtime fields. | Rules 是带实时运行字段的规则列表。
	Rules []*ForwardRule `json:"rules"`
}

// DeleteRuleResponse reports a successful deletion.
// DeleteRuleResponse 报告成功删除。
type DeleteRuleResponse struct {
	// ID is the deleted rule ID. | ID 是被删除的规则 ID。
	ID string `json:"id"`
	// Deleted is always true on success. | Deleted 成功时恒为 true。
	Deleted bool `json:"deleted"`
}

// ImportResult reports a batch import result.
// ImportResult 报告批量导入结果。
type ImportResult struct {
	// Created is the successfully created rule list. | Created 是成功创建的规则列表。
	Created []*ForwardRule `json:"created"`
	// Failed is the failed import item list. | Failed 是失败的导入项列表。
	Failed []ImportFailure `json:"failed,omitempty"`
}

// ImportFailure describes one failed batch import item.
// ImportFailure 描述一个失败的批量导入项。
type ImportFailure struct {
	// Port is the listening port. | Port 是监听端口。
	Port int `json:"port"`
	// Protocol is the transport selection. | Protocol 是传输协议选择。
	Protocol Protocol `json:"protocol"`
	// Error is the failure message. | Error 是失败信息。
	Error string `json:"error"`
}

// ReplaceCertificateRequest temporarily replaces the live listener certificate.
// ReplaceCertificateRequest 临时替换实时监听证书。
type ReplaceCertificateRequest struct {
	// CertPEM is the PEM-encoded certificate chain. | CertPEM 是 PEM 编码的证书链。
	CertPEM string `json:"cert_pem"`
	// KeyPEM is the PEM-encoded private key. | KeyPEM 是 PEM 编码的私钥。
	KeyPEM string `json:"key_pem"`
}
