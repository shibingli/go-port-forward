// Package config loads layered application configuration through ydx/config,
// applies safe defaults, validates values, and writes a first-run config file.
// It does not construct loggers, open storage, or start network services.
// Package config 通过 ydx/config 加载分层应用配置、应用安全默认值、校验取值，
// 并在首次运行时写入配置文件。
// 它不构造日志器、不打开存储，也不启动网络服务。
package config

import (
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	ydxconfig "github.com/shibingli/ydx/config"
	"github.com/shibingli/ydx/errs"
	"github.com/shibingli/ydx/log"
	"github.com/shibingli/ydx/regexpx"
)

// ErrInvalidConfig indicates an invalid configuration value.
// ErrInvalidConfig 表示无效的配置取值。
var ErrInvalidConfig = errs.New("invalid configuration | 无效配置")

// EnvPrefix is the environment variable prefix; GPF_WEB_PORT maps to web.port.
// EnvPrefix 是环境变量前缀；GPF_WEB_PORT 映射到 web.port。
const EnvPrefix = "GPF"

// AppConfig is the complete application configuration.
// AppConfig 是完整应用配置。
type AppConfig struct {
	// Web is the management server configuration. | Web 是管理服务配置。
	Web WebConfig `mapstructure:"web"`
	// Storage is the embedded database configuration. | Storage 是嵌入式数据库配置。
	Storage StorageConfig `mapstructure:"storage"`
	// Log is the structured logging configuration. | Log 是结构化日志配置。
	Log LogConfig `mapstructure:"log"`
	// Forward is the forwarding engine tuning configuration. | Forward 是转发引擎调优配置。
	Forward ForwardConfig `mapstructure:"forward"`
	// GC is the garbage collection scheduler configuration. | GC 是垃圾回收调度器配置。
	GC GCConfig `mapstructure:"gc"`
	// Security is the external access control and geo configuration. | Security 是外部访问控制与 GEO 配置。
	Security SecurityConfig `mapstructure:"security"`
	// Remote is the remote host control configuration. | Remote 是远程主机控制配置。
	Remote RemoteConfig `mapstructure:"remote"`
	// BaseDir is the directory used to resolve relative paths; it is not a config key. | BaseDir 是相对路径解析目录；它不是配置键。
	BaseDir string `mapstructure:"-"`
}

// SecurityConfig configures global external access control.
// SecurityConfig 配置全局外部访问控制。
type SecurityConfig struct {
	// Enabled turns access control on for forwarded traffic. | Enabled 为转发流量开启访问控制。
	Enabled bool `mapstructure:"enabled"`
	// ApplyToManagement also guards the management UI/API. | ApplyToManagement 同时保护管理 UI/API。
	ApplyToManagement bool `mapstructure:"apply_to_management"`
	// DefaultAction is allow or deny when no rule matches. | DefaultAction 是无规则命中时的 allow 或 deny。
	DefaultAction string `mapstructure:"default_action"`
	// GeoFiles lists JSON files mapping country codes to CIDR lists. | GeoFiles 列出国家代码到 CIDR 列表的 JSON 文件。
	GeoFiles []string `mapstructure:"geo_files"`
	// TrustedProxies lists CIDRs whose forwarded client headers are trusted. | TrustedProxies 列出可信代理 CIDR，其转发客户端头受信任。
	TrustedProxies []string `mapstructure:"trusted_proxies"`
	// SecretKeyFile stores the 16-byte SM4 master key for host credentials. | SecretKeyFile 存储主机凭证的 16 字节 SM4 主密钥。
	SecretKeyFile string `mapstructure:"secret_key_file"`
}

// RemoteConfig configures SSH/VNC remote control.
// RemoteConfig 配置 SSH/VNC 远程控制。
type RemoteConfig struct {
	// KnownHostsFile is an optional OpenSSH known_hosts file. | KnownHostsFile 是可选 OpenSSH known_hosts 文件。
	KnownHostsFile string `mapstructure:"known_hosts_file"`
	// MaxSessions caps concurrent remote control sessions. | MaxSessions 限制并发远程控制会话。
	MaxSessions int `mapstructure:"max_sessions"`
	// IdleTimeoutSeconds closes idle terminal/VNC sessions. | IdleTimeoutSeconds 关闭空闲终端/VNC 会话。
	IdleTimeoutSeconds int `mapstructure:"idle_timeout_seconds"`
	// DialTimeoutSeconds bounds remote TCP dials. | DialTimeoutSeconds 限制远程 TCP 拨号。
	DialTimeoutSeconds int `mapstructure:"dial_timeout_seconds"`
	// MaxMessageBytes caps one WebSocket message. | MaxMessageBytes 限制单条 WebSocket 消息。
	MaxMessageBytes int64 `mapstructure:"max_message_bytes"`
}

// WebConfig configures the management HTTP server.
// WebConfig 配置管理 HTTP 服务。
type WebConfig struct {
	// Host is the bind host; 127.0.0.1 keeps the UI local by default. | Host 是绑定主机；默认 127.0.0.1 使 UI 仅本机可访问。
	Host string `mapstructure:"host"`
	// Username enables Basic Auth when non-empty. | Username 非空时启用 Basic Auth。
	Username string `mapstructure:"username"`
	// Password is the Basic Auth password supplied by the environment or a legacy
	// plaintext config; it is migrated to PasswordEnc on load.
	// Password 是环境变量或旧版明文配置提供的 Basic Auth 密码；加载时会迁移到 PasswordEnc。
	Password string `mapstructure:"password"`
	// PasswordEnc is the SM4-GCM encrypted Basic Auth password.
	// PasswordEnc 是 SM4-GCM 加密的 Basic Auth 密码。
	PasswordEnc string `mapstructure:"password_enc"`
	// Port is the HTTP listen port. | Port 是 HTTP 监听端口。
	Port int `mapstructure:"port"`
	// ReadTimeoutSeconds is the HTTP read timeout. | ReadTimeoutSeconds 是 HTTP 读超时（秒）。
	ReadTimeoutSeconds int `mapstructure:"read_timeout_seconds"`
	// WriteTimeoutSeconds is the HTTP write timeout. | WriteTimeoutSeconds 是 HTTP 写超时（秒）。
	WriteTimeoutSeconds int `mapstructure:"write_timeout_seconds"`
	// IdleTimeoutSeconds is the HTTP keep-alive idle timeout. | IdleTimeoutSeconds 是 HTTP keep-alive 空闲超时（秒）。
	IdleTimeoutSeconds int `mapstructure:"idle_timeout_seconds"`
	// MaxBodyBytes is the maximum accepted API request body size. | MaxBodyBytes 是 API 请求体最大字节数。
	MaxBodyBytes int64 `mapstructure:"max_body_bytes"`
	// AllowedHosts lists extra Host header names accepted by the management UI.
	// Loopback names, local interface addresses, and the bind host are always accepted.
	// AllowedHosts 列出管理界面额外接受的 Host 头名称。
	// 回环名称、本机接口地址与绑定主机始终被接受。
	AllowedHosts []string `mapstructure:"allowed_hosts"`
}

// StorageConfig configures the bbolt database.
// StorageConfig 配置 bbolt 数据库。
type StorageConfig struct {
	// Path is the bbolt database file path. | Path 是 bbolt 数据库文件路径。
	Path string `mapstructure:"path"`
}

// LogConfig configures structured logging and file rotation.
// LogConfig 配置结构化日志与文件轮转。
type LogConfig struct {
	// Level is debug, info, warn, or error. | Level 为 debug、info、warn 或 error。
	Level string `mapstructure:"level"`
	// Path is the log file path. | Path 是日志文件路径。
	Path string `mapstructure:"path"`
	// MaxSizeMB is the maximum size of one log file in MiB. | MaxSizeMB 是单个日志文件最大 MiB。
	MaxSizeMB int `mapstructure:"max_size_mb"`
	// MaxBackups is the number of rotated files to retain. | MaxBackups 是保留的轮转文件数。
	MaxBackups int `mapstructure:"max_backups"`
	// MaxAgeDays is the retention period in days. | MaxAgeDays 是保留天数。
	MaxAgeDays int `mapstructure:"max_age_days"`
	// Compress enables gzip compression of rotated files. | Compress 启用轮转文件 gzip 压缩。
	Compress bool `mapstructure:"compress"`
	// Console mirrors logs to stdout when true. | Console 为 true 时同时输出到 stdout。
	Console bool `mapstructure:"console"`
}

// ForwardConfig tunes the forwarding engine.
// ForwardConfig 调优转发引擎。
type ForwardConfig struct {
	// BufferSize is the per-direction copy buffer size in bytes. | BufferSize 是单向拷贝缓冲区字节数。
	BufferSize int `mapstructure:"buffer_size"`
	// DialTimeoutSeconds is the outbound dial timeout. | DialTimeoutSeconds 是出站拨号超时（秒）。
	DialTimeoutSeconds int `mapstructure:"dial_timeout_seconds"`
	// DialRetries is the maximum dial attempts per connection. | DialRetries 是每个连接的最大拨号次数。
	DialRetries int `mapstructure:"dial_retries"`
	// TCPIdleTimeoutSeconds is the per-direction idle timeout; 0 disables it. | TCPIdleTimeoutSeconds 是单向空闲超时（秒）；0 表示禁用。
	TCPIdleTimeoutSeconds int `mapstructure:"tcp_idle_timeout_seconds"`
	// UDPTimeoutSeconds is the UDP session idle timeout. | UDPTimeoutSeconds 是 UDP 会话空闲超时（秒）。
	UDPTimeoutSeconds int `mapstructure:"udp_timeout_seconds"`
	// MaxConnsPerRule caps concurrent TCP connections per rule. | MaxConnsPerRule 限制每规则并发 TCP 连接数。
	MaxConnsPerRule int `mapstructure:"max_conns_per_rule"`
	// MaxConnsTotal caps concurrent TCP connections across all rules. | MaxConnsTotal 限制所有规则的并发 TCP 连接总数。
	MaxConnsTotal int `mapstructure:"max_conns_total"`
	// MaxUDPSessionsPerRule caps concurrent UDP sessions per rule. | MaxUDPSessionsPerRule 限制每规则并发 UDP 会话数。
	MaxUDPSessionsPerRule int `mapstructure:"max_udp_sessions_per_rule"`
	// MaxUDPSessionsTotal caps concurrent UDP sessions across all rules. | MaxUDPSessionsTotal 限制所有规则的并发 UDP 会话总数。
	MaxUDPSessionsTotal int `mapstructure:"max_udp_sessions_total"`
	// UDPWorkers is the UDP packet worker count; 0 derives from GOMAXPROCS. | UDPWorkers 是 UDP 包 worker 数；0 表示按 GOMAXPROCS 推导。
	UDPWorkers int `mapstructure:"udp_workers"`
	// UDPQueue is the bounded UDP packet queue size. | UDPQueue 是有界 UDP 包队列长度。
	UDPQueue int `mapstructure:"udp_queue"`
	// HTTPTimeoutSeconds bounds an HTTP/HTTPS upstream request. | HTTPTimeoutSeconds 限制 HTTP/HTTPS 上游请求。
	HTTPTimeoutSeconds int `mapstructure:"http_timeout_seconds"`
	// HTTPMaxBodyBytes caps forwarded HTTP bodies; 0 means unlimited. | HTTPMaxBodyBytes 限制 HTTP 转发正文；0 表示不限制。
	HTTPMaxBodyBytes int64 `mapstructure:"http_max_body_bytes"`
	// HTTPFlushIntervalMS is the proxy flush interval. | HTTPFlushIntervalMS 是代理刷新间隔（毫秒）。
	HTTPFlushIntervalMS int `mapstructure:"http_flush_interval_ms"`
	// BaseDir resolves relative ACME cache paths; it is not a config key. | BaseDir 解析相对 ACME 缓存路径；它不是配置键。
	BaseDir string `mapstructure:"-"`
	// SecretKeyFile is the resolved SM4 key path used for ACME cache encryption;
	// it is not a separate config key.
	// SecretKeyFile 是用于 ACME 缓存加密的已解析 SM4 密钥路径；它不是独立配置键。
	SecretKeyFile string `mapstructure:"-"`
}

// GCConfig configures the ydx/gc scheduler.
// GCConfig 配置 ydx/gc 调度器。
type GCConfig struct {
	// Strategy is gentle, balanced, aggressive, or off; legacy standard/adaptive are accepted. | Strategy 为 gentle、balanced、aggressive 或 off；兼容旧值 standard/adaptive。
	Strategy string `mapstructure:"strategy"`
	// IntervalSeconds is the base collection interval; 0 keeps the preset value. | IntervalSeconds 是基础回收间隔；0 保留预设值。
	IntervalSeconds int `mapstructure:"interval_seconds"`
	// MemoryThresholdMB is the heap floor for scheduling in MiB. | MemoryThresholdMB 是调度堆下限（MiB）。
	MemoryThresholdMB int `mapstructure:"memory_threshold_mb"`
	// Enabled turns background scheduling on or off. | Enabled 打开或关闭后台调度。
	Enabled bool `mapstructure:"enabled"`
	// EnableMonitoring keeps runtime statistics collection enabled. | EnableMonitoring 保持运行时统计采集。
	EnableMonitoring bool `mapstructure:"enable_monitoring"`
}

// Load reads configuration from the given path or the executable directory.
// Load 从指定路径或可执行文件目录读取配置。
func Load(configPath string) (*AppConfig, error) {
	dir := executableDir()
	opts := ydxconfig.Options{
		Name:       "go-port-forward",
		ConfigDir:  dir,
		ConfigName: "config",
		EnvPrefix:  EnvPrefix,
	}
	if strings.TrimSpace(configPath) != "" {
		abs, err := filepath.Abs(configPath)
		if err != nil {
			return nil, errs.WrapDetail(err, ErrInvalidConfig, "resolve config path | 解析配置路径失败")
		}
		opts.ConfigDir = filepath.Dir(abs)
		opts.ConfigName = filepath.Base(abs)
	}
	// Relative default paths follow the configuration directory, not the binary
	// directory, so an explicit --config stays self-contained.
	// 相对默认路径跟随配置目录而非二进制目录，使显式 --config 自包含。
	defaults := DefaultConfig(opts.ConfigDir)

	cfg, err := ydxconfig.Load(opts)
	if err != nil {
		return nil, errs.Wrap(err, ErrInvalidConfig)
	}
	applyDefaults(cfg, defaults)

	var app AppConfig
	if err := cfg.Unmarshal(&app); err != nil {
		return nil, errs.Wrap(err, ErrInvalidConfig)
	}
	app.BaseDir = opts.ConfigDir
	if used := cfg.ConfigFileUsed(); used != "" {
		app.BaseDir = filepath.Dir(used)
	}
	if err := processWebPassword(&app, cfg.ConfigFileUsed()); err != nil {
		return nil, err
	}
	if err := app.Validate(); err != nil {
		return nil, err
	}
	if err := ensureDirectories(&app); err != nil {
		return nil, err
	}
	if cfg.ConfigFileUsed() == "" {
		target := defaultConfigPath(opts.ConfigDir, configPath)
		if err := writeDefaultConfig(target, defaults); err != nil {
			return nil, err
		}
	}
	return &app, nil
}

// DefaultConfig returns the safe default configuration for a base directory.
// DefaultConfig 返回指定基础目录的安全默认配置。
func DefaultConfig(baseDir string) AppConfig {
	return AppConfig{
		Web: WebConfig{
			Host:                "127.0.0.1",
			Port:                8080,
			ReadTimeoutSeconds:  15,
			WriteTimeoutSeconds: 30,
			IdleTimeoutSeconds:  60,
			MaxBodyBytes:        1 << 20,
		},
		Storage: StorageConfig{Path: filepath.Join(baseDir, "data", "rules.db")},
		Log: LogConfig{
			Level:      "info",
			Path:       filepath.Join(baseDir, "logs", "app.log"),
			MaxSizeMB:  50,
			MaxBackups: 5,
			MaxAgeDays: 30,
			Compress:   true,
			Console:    true,
		},
		Forward: ForwardConfig{
			BufferSize:            32768,
			DialTimeoutSeconds:    10,
			DialRetries:           3,
			TCPIdleTimeoutSeconds: 0,
			UDPTimeoutSeconds:     30,
			MaxConnsPerRule:       4096,
			MaxConnsTotal:         8192,
			MaxUDPSessionsPerRule: 4096,
			MaxUDPSessionsTotal:   8192,
			UDPWorkers:            0,
			UDPQueue:              4096,
			HTTPTimeoutSeconds:    60,
			HTTPMaxBodyBytes:      0,
			HTTPFlushIntervalMS:   50,
		},
		GC: GCConfig{
			Strategy:          "balanced",
			IntervalSeconds:   600,
			MemoryThresholdMB: 64,
			Enabled:           true,
			EnableMonitoring:  true,
		},
		Security: SecurityConfig{
			Enabled:           false,
			ApplyToManagement: false,
			DefaultAction:     "allow",
			SecretKeyFile:     filepath.Join(baseDir, "data", "hosts.key"),
		},
		Remote: RemoteConfig{
			MaxSessions:        32,
			IdleTimeoutSeconds: 1800,
			DialTimeoutSeconds: 10,
			MaxMessageBytes:    1 << 20,
		},
	}
}

// Validate checks configuration ranges and safety constraints.
// Validate 校验配置范围与安全约束。
func (c *AppConfig) Validate() error {
	if c == nil {
		return errs.Detail(ErrInvalidConfig, "configuration is nil | 配置为空")
	}
	host, err := normalizeWebHost(c.Web.Host)
	if err != nil {
		return err
	}
	c.Web.Host = host
	allowedHosts := make([]string, 0, len(c.Web.AllowedHosts))
	for _, raw := range c.Web.AllowedHosts {
		normalized, err := normalizeWebHost(raw)
		if err != nil {
			return errs.WrapDetail(err, ErrInvalidConfig, "web.allowed_hosts %q | web.allowed_hosts %q", raw, raw)
		}
		allowedHosts = append(allowedHosts, normalized)
	}
	c.Web.AllowedHosts = allowedHosts
	if c.Web.Port < 1 || c.Web.Port > 65535 {
		return errs.Detail(ErrInvalidConfig, "web.port must be between 1 and 65535 | web.port 必须在 1 到 65535 之间")
	}
	if c.Web.Username != "" && c.Web.Password == "" {
		return errs.Detail(ErrInvalidConfig, "web.password is required when web.username is set | 设置 web.username 时 web.password 不能为空")
	}
	if c.Web.ReadTimeoutSeconds <= 0 || c.Web.WriteTimeoutSeconds <= 0 || c.Web.IdleTimeoutSeconds <= 0 {
		return errs.Detail(ErrInvalidConfig, "web timeouts must be positive | web 超时必须为正数")
	}
	if c.Web.MaxBodyBytes < 1024 || c.Web.MaxBodyBytes > 16<<20 {
		return errs.Detail(ErrInvalidConfig, "web.max_body_bytes must be between 1 KiB and 16 MiB | web.max_body_bytes 必须在 1 KiB 到 16 MiB 之间")
	}
	if strings.TrimSpace(c.Storage.Path) == "" {
		return errs.Detail(ErrInvalidConfig, "storage.path is required | storage.path 不能为空")
	}
	if _, err := log.ParseLevel(c.Log.Level); err != nil {
		return errs.Detail(ErrInvalidConfig, "log.level is invalid | log.level 无效")
	}
	if strings.TrimSpace(c.Log.Path) == "" {
		return errs.Detail(ErrInvalidConfig, "log.path is required | log.path 不能为空")
	}
	if c.Log.MaxSizeMB <= 0 || c.Log.MaxBackups < 0 || c.Log.MaxAgeDays < 0 {
		return errs.Detail(ErrInvalidConfig, "log rotation values are invalid | 日志轮转取值无效")
	}
	if c.Forward.BufferSize < 4096 || c.Forward.BufferSize > 1<<20 {
		return errs.Detail(ErrInvalidConfig, "forward.buffer_size must be between 4 KiB and 1 MiB | forward.buffer_size 必须在 4 KiB 到 1 MiB 之间")
	}
	if c.Forward.DialTimeoutSeconds <= 0 || c.Forward.DialRetries < 1 || c.Forward.DialRetries > 10 {
		return errs.Detail(ErrInvalidConfig, "forward dial timeout/retries are invalid | forward 拨号超时/重试次数无效")
	}
	if c.Forward.TCPIdleTimeoutSeconds < 0 {
		return errs.Detail(ErrInvalidConfig, "forward.tcp_idle_timeout_seconds must not be negative | forward.tcp_idle_timeout_seconds 不能为负")
	}
	if c.Forward.UDPTimeoutSeconds <= 0 {
		return errs.Detail(ErrInvalidConfig, "forward.udp_timeout_seconds must be positive | forward.udp_timeout_seconds 必须为正数")
	}
	if c.Forward.MaxConnsPerRule <= 0 || c.Forward.MaxUDPSessionsPerRule <= 0 || c.Forward.MaxConnsTotal <= 0 || c.Forward.MaxUDPSessionsTotal <= 0 {
		return errs.Detail(ErrInvalidConfig, "forward connection/session caps must be positive | forward 连接/会话上限必须为正数")
	}
	if c.Forward.UDPWorkers < 0 || c.Forward.UDPQueue <= 0 {
		return errs.Detail(ErrInvalidConfig, "forward UDP pool values are invalid | forward UDP 池取值无效")
	}
	if _, err := NormalizeGCStrategy(c.GC.Strategy); err != nil {
		return err
	}
	if c.GC.IntervalSeconds < 0 || c.GC.MemoryThresholdMB < 0 {
		return errs.Detail(ErrInvalidConfig, "gc values must not be negative | gc 取值不能为负")
	}
	if c.Forward.HTTPTimeoutSeconds < 0 || c.Forward.HTTPMaxBodyBytes < 0 || c.Forward.HTTPFlushIntervalMS < 0 {
		return errs.Detail(ErrInvalidConfig, "forward HTTP values must not be negative | forward HTTP 取值不能为负")
	}
	switch strings.ToLower(strings.TrimSpace(c.Security.DefaultAction)) {
	case "", "allow", "deny":
	default:
		return errs.Detail(ErrInvalidConfig, "security.default_action must be allow or deny | security.default_action 必须为 allow 或 deny")
	}
	if strings.TrimSpace(c.Security.SecretKeyFile) == "" {
		return errs.Detail(ErrInvalidConfig, "security.secret_key_file is required | security.secret_key_file 不能为空")
	}
	if c.Remote.MaxSessions <= 0 || c.Remote.IdleTimeoutSeconds <= 0 || c.Remote.DialTimeoutSeconds <= 0 {
		return errs.Detail(ErrInvalidConfig, "remote session/timeout values must be positive | remote 会话/超时取值必须为正数")
	}
	if c.Remote.MaxMessageBytes < 1024 || c.Remote.MaxMessageBytes > 64<<20 {
		return errs.Detail(ErrInvalidConfig, "remote.max_message_bytes must be between 1 KiB and 64 MiB | remote.max_message_bytes 必须在 1 KiB 到 64 MiB 之间")
	}
	return nil
}

// NormalizeGCStrategy maps legacy strategy names to ydx/gc presets.
// NormalizeGCStrategy 把旧策略名映射到 ydx/gc 预设。
func NormalizeGCStrategy(strategy string) (string, error) {
	switch strings.ToLower(strings.TrimSpace(strategy)) {
	case "", "standard", "adaptive", "balanced":
		return "balanced", nil
	case "gentle":
		return "gentle", nil
	case "aggressive":
		return "aggressive", nil
	case "off":
		return "off", nil
	default:
		return "", errs.Detail(ErrInvalidConfig, "gc.strategy %q is invalid | gc.strategy %q 无效", strategy, strategy)
	}
}

// IsLoopbackBind reports whether the management server binds only to loopback.
// IsLoopbackBind 报告管理服务是否仅绑定回环地址。
func (c *WebConfig) IsLoopbackBind() bool {
	host := strings.TrimSpace(c.Host)
	if strings.EqualFold(host, "localhost") {
		return true
	}
	host = strings.Trim(host, "[]")
	if host == "::1" || strings.HasPrefix(host, "127.") {
		return true
	}
	return false
}

// applyDefaults registers every supported key in the ydx/config default layer.
// applyDefaults 在 ydx/config 默认层注册所有支持的键。
func applyDefaults(cfg *ydxconfig.Config, d AppConfig) {
	cfg.SetDefault("web.host", d.Web.Host)
	cfg.SetDefault("web.port", d.Web.Port)
	cfg.SetDefault("web.username", d.Web.Username)
	cfg.SetDefault("web.password", d.Web.Password)
	cfg.SetDefault("web.password_enc", d.Web.PasswordEnc)
	cfg.SetDefault("web.read_timeout_seconds", d.Web.ReadTimeoutSeconds)
	cfg.SetDefault("web.write_timeout_seconds", d.Web.WriteTimeoutSeconds)
	cfg.SetDefault("web.idle_timeout_seconds", d.Web.IdleTimeoutSeconds)
	cfg.SetDefault("web.max_body_bytes", d.Web.MaxBodyBytes)
	cfg.SetDefault("web.allowed_hosts", d.Web.AllowedHosts)
	cfg.SetDefault("storage.path", d.Storage.Path)
	cfg.SetDefault("log.level", d.Log.Level)
	cfg.SetDefault("log.path", d.Log.Path)
	cfg.SetDefault("log.max_size_mb", d.Log.MaxSizeMB)
	cfg.SetDefault("log.max_backups", d.Log.MaxBackups)
	cfg.SetDefault("log.max_age_days", d.Log.MaxAgeDays)
	cfg.SetDefault("log.compress", d.Log.Compress)
	cfg.SetDefault("log.console", d.Log.Console)
	cfg.SetDefault("forward.buffer_size", d.Forward.BufferSize)
	cfg.SetDefault("forward.dial_timeout_seconds", d.Forward.DialTimeoutSeconds)
	cfg.SetDefault("forward.dial_retries", d.Forward.DialRetries)
	cfg.SetDefault("forward.tcp_idle_timeout_seconds", d.Forward.TCPIdleTimeoutSeconds)
	cfg.SetDefault("forward.udp_timeout_seconds", d.Forward.UDPTimeoutSeconds)
	cfg.SetDefault("forward.max_conns_per_rule", d.Forward.MaxConnsPerRule)
	cfg.SetDefault("forward.max_conns_total", d.Forward.MaxConnsTotal)
	cfg.SetDefault("forward.max_udp_sessions_per_rule", d.Forward.MaxUDPSessionsPerRule)
	cfg.SetDefault("forward.max_udp_sessions_total", d.Forward.MaxUDPSessionsTotal)
	cfg.SetDefault("forward.udp_workers", d.Forward.UDPWorkers)
	cfg.SetDefault("forward.udp_queue", d.Forward.UDPQueue)
	cfg.SetDefault("gc.enabled", d.GC.Enabled)
	cfg.SetDefault("gc.interval_seconds", d.GC.IntervalSeconds)
	cfg.SetDefault("gc.strategy", d.GC.Strategy)
	cfg.SetDefault("gc.memory_threshold_mb", d.GC.MemoryThresholdMB)
	cfg.SetDefault("gc.enable_monitoring", d.GC.EnableMonitoring)
	cfg.SetDefault("security.enabled", d.Security.Enabled)
	cfg.SetDefault("security.apply_to_management", d.Security.ApplyToManagement)
	cfg.SetDefault("security.default_action", d.Security.DefaultAction)
	cfg.SetDefault("security.geo_files", d.Security.GeoFiles)
	cfg.SetDefault("security.trusted_proxies", d.Security.TrustedProxies)
	cfg.SetDefault("security.secret_key_file", d.Security.SecretKeyFile)
	cfg.SetDefault("remote.known_hosts_file", d.Remote.KnownHostsFile)
	cfg.SetDefault("remote.max_sessions", d.Remote.MaxSessions)
	cfg.SetDefault("remote.idle_timeout_seconds", d.Remote.IdleTimeoutSeconds)
	cfg.SetDefault("remote.dial_timeout_seconds", d.Remote.DialTimeoutSeconds)
	cfg.SetDefault("remote.max_message_bytes", d.Remote.MaxMessageBytes)
}

// ensureDirectories creates the storage and log directories with owner-only permissions.
// ensureDirectories 以仅属主权限创建存储与日志目录。
func ensureDirectories(c *AppConfig) error {
	for _, path := range []string{c.Storage.Path, c.Log.Path} {
		if path == "" {
			continue
		}
		// Defaults and relative config values follow BaseDir, not the process CWD.
		// 默认值与相对配置值跟随 BaseDir，而不是进程 CWD。
		if !filepath.IsAbs(path) {
			path = filepath.Join(c.BaseDir, path)
		}
		dir := filepath.Dir(path)
		if dir == "" || dir == "." {
			continue
		}
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return errs.WrapDetail(err, ErrInvalidConfig, "create directory %s | 创建目录 %s 失败", dir, dir)
		}
	}
	return nil
}

// writeDefaultConfig writes the first-run configuration atomically.
// writeDefaultConfig 原子写入首次运行配置。
func writeDefaultConfig(path string, d AppConfig) error {
	if path == "" {
		return errs.Detail(ErrInvalidConfig, "default config path is empty | 默认配置路径为空")
	}
	if _, err := os.Stat(path); err == nil {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return errs.WrapDetail(err, ErrInvalidConfig, "create config directory | 创建配置目录失败")
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".config-*.tmp")
	if err != nil {
		return errs.WrapDetail(err, ErrInvalidConfig, "create temporary config | 创建临时配置失败")
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()
	content := defaultConfigYAML(d)
	if _, err := tmp.WriteString(content); err != nil {
		_ = tmp.Close()
		return errs.WrapDetail(err, ErrInvalidConfig, "write default config | 写入默认配置失败")
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return errs.WrapDetail(err, ErrInvalidConfig, "sync default config | 同步默认配置失败")
	}
	if err := tmp.Close(); err != nil {
		return errs.WrapDetail(err, ErrInvalidConfig, "close default config | 关闭默认配置失败")
	}
	if err := os.Rename(tmpName, path); err != nil {
		return errs.WrapDetail(err, ErrInvalidConfig, "install default config | 安装默认配置失败")
	}
	return nil
}

// defaultConfigYAML renders the commented first-run configuration.
// defaultConfigYAML 渲染带注释的首次运行配置。
func defaultConfigYAML(d AppConfig) string {
	quote := func(s string) string { return strconv.Quote(filepath.ToSlash(s)) }
	return fmt.Sprintf(`# Go Port Forward configuration | Go Port Forward 配置
# Environment override prefix: GPF_ (GPF_WEB_PORT -> web.port) | 环境变量覆盖前缀：GPF_
web:
  host: %s                  # Bind host, keep 127.0.0.1 unless LAN access is intended | 绑定主机，默认仅本机访问
  port: %d                       # HTTP listen port | HTTP 监听端口
  username: ""              # Basic Auth username; empty disables auth | Basic Auth 用户名；留空禁用
  password: ""              # Plaintext bootstrap only; migrated to password_enc | 仅供首次迁移；会转为 password_enc
  password_enc: ""          # SM4-GCM encrypted Basic Auth password | SM4-GCM 加密的 Basic Auth 密码
  read_timeout_seconds: %d
  write_timeout_seconds: %d
  idle_timeout_seconds: %d
  max_body_bytes: %d
  allowed_hosts: []         # Extra Host names for reverse proxies or LAN aliases | 反向代理或局域网别名使用的额外 Host 名称

storage:
  path: %s

log:
  level: %s                 # debug | info | warn | error
  path: %s
  max_size_mb: %d
  max_backups: %d
  max_age_days: %d
  compress: %t
  console: %t

forward:
  buffer_size: %d
  dial_timeout_seconds: %d
  dial_retries: %d
  tcp_idle_timeout_seconds: %d
  udp_timeout_seconds: %d
  max_conns_per_rule: %d
  max_conns_total: %d
  max_udp_sessions_per_rule: %d
  max_udp_sessions_total: %d
  udp_workers: %d                 # 0 = derived from GOMAXPROCS | 0 表示按 GOMAXPROCS 推导
  udp_queue: %d
  http_timeout_seconds: %d
  http_max_body_bytes: %d
  http_flush_interval_ms: %d

gc:
  enabled: %t
  interval_seconds: %d
  strategy: %s              # gentle | balanced | aggressive | off
  memory_threshold_mb: %d
  enable_monitoring: %t

security:
  enabled: %t
  apply_to_management: %t
  default_action: %s
  geo_files: []
  trusted_proxies: []
  secret_key_file: %s

remote:
  known_hosts_file: ""
  max_sessions: %d
  idle_timeout_seconds: %d
  dial_timeout_seconds: %d
  max_message_bytes: %d
`,
		quote(d.Web.Host), d.Web.Port,
		d.Web.ReadTimeoutSeconds, d.Web.WriteTimeoutSeconds, d.Web.IdleTimeoutSeconds, d.Web.MaxBodyBytes,
		quote(d.Storage.Path),
		quote(d.Log.Level), quote(d.Log.Path), d.Log.MaxSizeMB, d.Log.MaxBackups, d.Log.MaxAgeDays, d.Log.Compress, d.Log.Console,
		d.Forward.BufferSize, d.Forward.DialTimeoutSeconds, d.Forward.DialRetries,
		d.Forward.TCPIdleTimeoutSeconds, d.Forward.UDPTimeoutSeconds,
		d.Forward.MaxConnsPerRule, d.Forward.MaxConnsTotal, d.Forward.MaxUDPSessionsPerRule, d.Forward.MaxUDPSessionsTotal, d.Forward.UDPWorkers, d.Forward.UDPQueue,
		d.Forward.HTTPTimeoutSeconds, d.Forward.HTTPMaxBodyBytes, d.Forward.HTTPFlushIntervalMS,
		d.GC.Enabled, d.GC.IntervalSeconds, quote(d.GC.Strategy), d.GC.MemoryThresholdMB, d.GC.EnableMonitoring,
		d.Security.Enabled, d.Security.ApplyToManagement, quote(d.Security.DefaultAction), quote(d.Security.SecretKeyFile),
		d.Remote.MaxSessions, d.Remote.IdleTimeoutSeconds, d.Remote.DialTimeoutSeconds, d.Remote.MaxMessageBytes,
	)
}

// defaultConfigPath resolves the first-run config target.
// defaultConfigPath 解析首次运行配置目标路径。
func defaultConfigPath(dir, explicit string) string {
	if strings.TrimSpace(explicit) != "" {
		abs, err := filepath.Abs(explicit)
		if err == nil {
			return abs
		}
		return explicit
	}
	return filepath.Join(dir, "config.yaml")
}

// executableDir returns the directory containing the running executable.
// executableDir 返回运行可执行文件所在目录。
func executableDir() string {
	exe, err := os.Executable()
	if err != nil {
		return "."
	}
	return filepath.Dir(exe)
}

// webHostnamePattern validates RFC 1123 bind host names.
// webHostnamePattern 校验 RFC 1123 绑定主机名。
var webHostnamePattern = regexpx.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?)*$`)

// normalizeWebHost validates and canonicalizes the management bind host.
// normalizeWebHost 校验并规范化管理绑定主机。
func normalizeWebHost(raw string) (string, error) {
	host := strings.TrimSpace(raw)
	if host == "" {
		return "", errs.Detail(ErrInvalidConfig, "web.host is required | web.host 不能为空")
	}
	if strings.ContainsAny(host, "/\\ \t\r\n") {
		return "", errs.Detail(ErrInvalidConfig, "web.host must not contain a path, port, or whitespace | web.host 不能包含路径、端口或空白")
	}
	if strings.HasPrefix(host, "[") && strings.HasSuffix(host, "]") {
		host = host[1 : len(host)-1]
	}
	if addr, err := netip.ParseAddr(host); err == nil {
		return addr.String(), nil
	}
	if strings.Contains(host, ":") {
		return "", errs.Detail(ErrInvalidConfig, "web.host must not contain a port | web.host 不能包含端口")
	}
	if !webHostnamePattern.MatchString(host) {
		return "", errs.Detail(ErrInvalidConfig, "web.host is not a valid IP or host name | web.host 不是有效的 IP 或主机名")
	}
	return strings.ToLower(host), nil
}
