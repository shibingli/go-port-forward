package config

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// mutatedConfig returns a default config with one mutation applied.
// mutatedConfig 返回应用一处修改后的默认配置。
func mutatedConfig(mutate func(*AppConfig)) func() *AppConfig {
	return func() *AppConfig {
		cfg := DefaultConfig("base")
		mutate(&cfg)
		return &cfg
	}
}

// TestDefaultConfig verifies the safe default values.
// TestDefaultConfig 验证安全默认值。
func TestDefaultConfig(t *testing.T) {
	base := filepath.Join("some", "base")
	cfg := DefaultConfig(base)

	if cfg.Web.Host != "127.0.0.1" {
		t.Fatalf("Web.Host = %q, want 127.0.0.1", cfg.Web.Host)
	}
	if cfg.Web.Port != 8080 {
		t.Fatalf("Web.Port = %d, want 8080", cfg.Web.Port)
	}
	if cfg.Web.ReadTimeoutSeconds != 15 || cfg.Web.WriteTimeoutSeconds != 30 || cfg.Web.IdleTimeoutSeconds != 60 {
		t.Fatalf("web timeouts = %d/%d/%d, want 15/30/60", cfg.Web.ReadTimeoutSeconds, cfg.Web.WriteTimeoutSeconds, cfg.Web.IdleTimeoutSeconds)
	}
	if cfg.Web.MaxBodyBytes != 1<<20 {
		t.Fatalf("Web.MaxBodyBytes = %d, want %d", cfg.Web.MaxBodyBytes, 1<<20)
	}
	if cfg.Web.Username != "" || cfg.Web.Password != "" {
		t.Fatalf("default credentials must be empty, got %q/%q", cfg.Web.Username, cfg.Web.Password)
	}
	if cfg.Storage.Path != filepath.Join(base, "data", "rules.db") {
		t.Fatalf("Storage.Path = %q, want under base dir", cfg.Storage.Path)
	}
	if cfg.Log.Path != filepath.Join(base, "logs", "app.log") {
		t.Fatalf("Log.Path = %q, want under base dir", cfg.Log.Path)
	}
	if cfg.Log.Level != "info" || cfg.Log.MaxSizeMB != 50 || cfg.Log.MaxBackups != 5 || cfg.Log.MaxAgeDays != 30 {
		t.Fatalf("unexpected log defaults: %+v", cfg.Log)
	}
	if !cfg.Log.Compress || !cfg.Log.Console {
		t.Fatalf("unexpected log toggles: %+v", cfg.Log)
	}
	if cfg.Forward.BufferSize != 32768 || cfg.Forward.DialTimeoutSeconds != 10 || cfg.Forward.DialRetries != 3 {
		t.Fatalf("unexpected forward defaults: %+v", cfg.Forward)
	}
	if cfg.Forward.UDPTimeoutSeconds != 30 || cfg.Forward.MaxConnsPerRule != 4096 || cfg.Forward.MaxUDPSessionsPerRule != 4096 {
		t.Fatalf("unexpected forward connection defaults: %+v", cfg.Forward)
	}
	if cfg.Forward.UDPQueue != 4096 || cfg.Forward.HTTPTimeoutSeconds != 60 || cfg.Forward.HTTPFlushIntervalMS != 50 {
		t.Fatalf("unexpected forward HTTP/UDP defaults: %+v", cfg.Forward)
	}
	if cfg.GC.Strategy != "balanced" || cfg.GC.IntervalSeconds != 600 || cfg.GC.MemoryThresholdMB != 64 {
		t.Fatalf("unexpected GC defaults: %+v", cfg.GC)
	}
	if !cfg.GC.Enabled || !cfg.GC.EnableMonitoring {
		t.Fatalf("unexpected GC toggles: %+v", cfg.GC)
	}
	if cfg.Security.Enabled || cfg.Security.ApplyToManagement || cfg.Security.DefaultAction != "allow" {
		t.Fatalf("unexpected security defaults: %+v", cfg.Security)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("DefaultConfig().Validate() unexpected error: %v", err)
	}
}

// TestValidate verifies configuration range and safety checks.
// TestValidate 验证配置范围与安全检查。
func TestValidate(t *testing.T) {
	tests := []struct {
		name    string
		cfg     func() *AppConfig
		wantErr bool
	}{
		{name: "default", cfg: func() *AppConfig { c := DefaultConfig("base"); return &c }},
		{name: "nil config", cfg: func() *AppConfig { return nil }, wantErr: true},
		{name: "host empty", cfg: mutatedConfig(func(c *AppConfig) { c.Web.Host = "  " }), wantErr: true},
		{name: "host with ipv4 port", cfg: mutatedConfig(func(c *AppConfig) { c.Web.Host = "127.0.0.1:8080" }), wantErr: true},
		{name: "host with domain port", cfg: mutatedConfig(func(c *AppConfig) { c.Web.Host = "example.com:8080" }), wantErr: true},
		{name: "host with path separator", cfg: mutatedConfig(func(c *AppConfig) { c.Web.Host = "/run/app.sock" }), wantErr: true},
		{name: "ipv6 host", cfg: mutatedConfig(func(c *AppConfig) { c.Web.Host = "::1" })},
		{name: "bracketed ipv6 host", cfg: mutatedConfig(func(c *AppConfig) { c.Web.Host = "[::1]" })},
		{name: "wildcard host", cfg: mutatedConfig(func(c *AppConfig) { c.Web.Host = "0.0.0.0" })},
		{name: "port zero", cfg: mutatedConfig(func(c *AppConfig) { c.Web.Port = 0 }), wantErr: true},
		{name: "port too large", cfg: mutatedConfig(func(c *AppConfig) { c.Web.Port = 65536 }), wantErr: true},
		{name: "port minimum", cfg: mutatedConfig(func(c *AppConfig) { c.Web.Port = 1 })},
		{name: "port maximum", cfg: mutatedConfig(func(c *AppConfig) { c.Web.Port = 65535 })},
		{name: "username without password", cfg: mutatedConfig(func(c *AppConfig) { c.Web.Username = "admin" }), wantErr: true},
		{name: "username with password", cfg: mutatedConfig(func(c *AppConfig) {
			c.Web.Username = "admin"
			c.Web.Password = "secret"
		})},
		{name: "read timeout zero", cfg: mutatedConfig(func(c *AppConfig) { c.Web.ReadTimeoutSeconds = 0 }), wantErr: true},
		{name: "write timeout negative", cfg: mutatedConfig(func(c *AppConfig) { c.Web.WriteTimeoutSeconds = -1 }), wantErr: true},
		{name: "idle timeout zero", cfg: mutatedConfig(func(c *AppConfig) { c.Web.IdleTimeoutSeconds = 0 }), wantErr: true},
		{name: "body limit too small", cfg: mutatedConfig(func(c *AppConfig) { c.Web.MaxBodyBytes = 1023 }), wantErr: true},
		{name: "body limit minimum", cfg: mutatedConfig(func(c *AppConfig) { c.Web.MaxBodyBytes = 1024 })},
		{name: "body limit maximum", cfg: mutatedConfig(func(c *AppConfig) { c.Web.MaxBodyBytes = 16 << 20 })},
		{name: "body limit too large", cfg: mutatedConfig(func(c *AppConfig) { c.Web.MaxBodyBytes = (16 << 20) + 1 }), wantErr: true},
		{name: "storage path empty", cfg: mutatedConfig(func(c *AppConfig) { c.Storage.Path = "  " }), wantErr: true},
		{name: "log level invalid", cfg: mutatedConfig(func(c *AppConfig) { c.Log.Level = "verbose" }), wantErr: true},
		{name: "log level warning", cfg: mutatedConfig(func(c *AppConfig) { c.Log.Level = "warning" })},
		{name: "log level uppercase", cfg: mutatedConfig(func(c *AppConfig) { c.Log.Level = "DEBUG" })},
		{name: "log path empty", cfg: mutatedConfig(func(c *AppConfig) { c.Log.Path = "  " }), wantErr: true},
		{name: "log max size zero", cfg: mutatedConfig(func(c *AppConfig) { c.Log.MaxSizeMB = 0 }), wantErr: true},
		{name: "log backups negative", cfg: mutatedConfig(func(c *AppConfig) { c.Log.MaxBackups = -1 }), wantErr: true},
		{name: "log age negative", cfg: mutatedConfig(func(c *AppConfig) { c.Log.MaxAgeDays = -1 }), wantErr: true},
		{name: "log retention zero", cfg: mutatedConfig(func(c *AppConfig) {
			c.Log.MaxBackups = 0
			c.Log.MaxAgeDays = 0
		})},
		{name: "buffer size too small", cfg: mutatedConfig(func(c *AppConfig) { c.Forward.BufferSize = 4095 }), wantErr: true},
		{name: "buffer size minimum", cfg: mutatedConfig(func(c *AppConfig) { c.Forward.BufferSize = 4096 })},
		{name: "buffer size maximum", cfg: mutatedConfig(func(c *AppConfig) { c.Forward.BufferSize = 1 << 20 })},
		{name: "buffer size too large", cfg: mutatedConfig(func(c *AppConfig) { c.Forward.BufferSize = (1 << 20) + 1 }), wantErr: true},
		{name: "dial timeout zero", cfg: mutatedConfig(func(c *AppConfig) { c.Forward.DialTimeoutSeconds = 0 }), wantErr: true},
		{name: "dial retries zero", cfg: mutatedConfig(func(c *AppConfig) { c.Forward.DialRetries = 0 }), wantErr: true},
		{name: "dial retries too high", cfg: mutatedConfig(func(c *AppConfig) { c.Forward.DialRetries = 11 }), wantErr: true},
		{name: "dial retries maximum", cfg: mutatedConfig(func(c *AppConfig) { c.Forward.DialRetries = 10 })},
		{name: "tcp idle negative", cfg: mutatedConfig(func(c *AppConfig) { c.Forward.TCPIdleTimeoutSeconds = -1 }), wantErr: true},
		{name: "tcp idle disabled", cfg: mutatedConfig(func(c *AppConfig) { c.Forward.TCPIdleTimeoutSeconds = 0 })},
		{name: "udp timeout zero", cfg: mutatedConfig(func(c *AppConfig) { c.Forward.UDPTimeoutSeconds = 0 }), wantErr: true},
		{name: "tcp conn cap zero", cfg: mutatedConfig(func(c *AppConfig) { c.Forward.MaxConnsPerRule = 0 }), wantErr: true},
		{name: "udp session cap zero", cfg: mutatedConfig(func(c *AppConfig) { c.Forward.MaxUDPSessionsPerRule = 0 }), wantErr: true},
		{name: "udp workers negative", cfg: mutatedConfig(func(c *AppConfig) { c.Forward.UDPWorkers = -1 }), wantErr: true},
		{name: "udp queue zero", cfg: mutatedConfig(func(c *AppConfig) { c.Forward.UDPQueue = 0 }), wantErr: true},
		{name: "gc strategy invalid", cfg: mutatedConfig(func(c *AppConfig) { c.GC.Strategy = "turbo" }), wantErr: true},
		{name: "gc legacy strategy", cfg: mutatedConfig(func(c *AppConfig) { c.GC.Strategy = "standard" })},
		{name: "gc interval negative", cfg: mutatedConfig(func(c *AppConfig) { c.GC.IntervalSeconds = -1 }), wantErr: true},
		{name: "gc threshold negative", cfg: mutatedConfig(func(c *AppConfig) { c.GC.MemoryThresholdMB = -1 }), wantErr: true},
		{name: "http timeout negative", cfg: mutatedConfig(func(c *AppConfig) { c.Forward.HTTPTimeoutSeconds = -1 }), wantErr: true},
		{name: "http body negative", cfg: mutatedConfig(func(c *AppConfig) { c.Forward.HTTPMaxBodyBytes = -1 }), wantErr: true},
		{name: "http flush negative", cfg: mutatedConfig(func(c *AppConfig) { c.Forward.HTTPFlushIntervalMS = -1 }), wantErr: true},
		{name: "security action invalid", cfg: mutatedConfig(func(c *AppConfig) { c.Security.DefaultAction = "drop" }), wantErr: true},
		{name: "security action uppercase", cfg: mutatedConfig(func(c *AppConfig) { c.Security.DefaultAction = "DENY" })},
		{name: "security action empty", cfg: mutatedConfig(func(c *AppConfig) { c.Security.DefaultAction = "" })},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			err := tc.cfg().Validate()
			if tc.wantErr {
				if !errors.Is(err, ErrInvalidConfig) {
					t.Fatalf("Validate() error = %v, want ErrInvalidConfig", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("Validate() unexpected error: %v", err)
			}
		})
	}
}

// TestNormalizeGCStrategy verifies strategy compatibility mapping.
// TestNormalizeGCStrategy 验证策略兼容映射。
func TestNormalizeGCStrategy(t *testing.T) {
	tests := []struct {
		name     string
		strategy string
		want     string
		wantErr  bool
	}{
		{name: "empty", strategy: "", want: "balanced"},
		{name: "standard legacy", strategy: "standard", want: "balanced"},
		{name: "adaptive legacy", strategy: "adaptive", want: "balanced"},
		{name: "balanced", strategy: "balanced", want: "balanced"},
		{name: "balanced uppercase", strategy: " BALANCED ", want: "balanced"},
		{name: "gentle", strategy: "gentle", want: "gentle"},
		{name: "aggressive", strategy: "AGGRESSIVE", want: "aggressive"},
		{name: "off", strategy: "off", want: "off"},
		{name: "unknown", strategy: "turbo", wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := NormalizeGCStrategy(tc.strategy)
			if tc.wantErr {
				if !errors.Is(err, ErrInvalidConfig) {
					t.Fatalf("NormalizeGCStrategy() error = %v, want ErrInvalidConfig", err)
				}
				return
			}
			if err != nil {
				t.Fatalf("NormalizeGCStrategy() unexpected error: %v", err)
			}
			if got != tc.want {
				t.Fatalf("NormalizeGCStrategy(%q) = %q, want %q", tc.strategy, got, tc.want)
			}
		})
	}
}

// TestIsLoopbackBind verifies loopback host detection.
// TestIsLoopbackBind 验证回环主机检测。
func TestIsLoopbackBind(t *testing.T) {
	tests := []struct {
		name string
		host string
		want bool
	}{
		{name: "ipv4 loopback", host: "127.0.0.1", want: true},
		{name: "ipv4 loopback range", host: "127.1.2.3", want: true},
		{name: "localhost", host: "localhost", want: true},
		{name: "localhost uppercase", host: "LOCALHOST", want: true},
		{name: "trimmed loopback", host: " 127.0.0.1 ", want: true},
		{name: "ipv6 loopback", host: "::1", want: true},
		{name: "bracketed ipv6 loopback", host: "[::1]", want: true},
		{name: "wildcard", host: "0.0.0.0", want: false},
		{name: "ipv6 wildcard", host: "::", want: false},
		{name: "lan address", host: "192.168.1.1", want: false},
		{name: "host name", host: "example.com", want: false},
		{name: "empty", host: "", want: false},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			web := &WebConfig{Host: tc.host}
			if got := web.IsLoopbackBind(); got != tc.want {
				t.Fatalf("IsLoopbackBind(%q) = %v, want %v", tc.host, got, tc.want)
			}
		})
	}
}

// TestNormalizeWebHost verifies strict management host validation.
// TestNormalizeWebHost 验证严格的管理主机校验。
func TestNormalizeWebHost(t *testing.T) {
	tests := []struct {
		name    string
		host    string
		want    string
		wantErr bool
	}{
		{name: "empty", host: "", wantErr: true},
		{name: "ipv4", host: " 127.0.0.1 ", want: "127.0.0.1"},
		{name: "domain", host: "Example.COM", want: "example.com"},
		{name: "localhost", host: "localhost", want: "localhost"},
		{name: "ipv6", host: "::1", want: "::1"},
		{name: "bracketed ipv6", host: "[::1]", want: "::1"},
		{name: "host with port", host: "localhost:8080", wantErr: true},
		{name: "unix socket", host: "/tmp/socket", wantErr: true},
		{name: "whitespace", host: "bad host", wantErr: true},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			got, err := normalizeWebHost(tc.host)
			if tc.wantErr {
				if err == nil {
					t.Fatalf("normalizeWebHost(%q) = %q, want error", tc.host, got)
				}
				return
			}
			if err != nil {
				t.Fatalf("normalizeWebHost(%q) error = %v", tc.host, err)
			}
			if got != tc.want {
				t.Fatalf("normalizeWebHost(%q) = %q, want %q", tc.host, got, tc.want)
			}
		})
	}
}

// TestDefaultConfigYAML verifies generated file content.
// TestDefaultConfigYAML 验证生成文件内容。
func TestDefaultConfigYAML(t *testing.T) {
	base := t.TempDir()
	cfg := DefaultConfig(base)
	content := defaultConfigYAML(cfg)

	wants := []string{
		"# Go Port Forward configuration",
		"GPF_WEB_PORT",
		"port: 8080",
		`strategy: "balanced"`,
		`default_action: "allow"`,
		`host: "127.0.0.1"`,
		strconv.Quote(filepath.ToSlash(cfg.Storage.Path)),
		strconv.Quote(filepath.ToSlash(cfg.Log.Path)),
	}
	for _, want := range wants {
		if !strings.Contains(content, want) {
			t.Fatalf("default config missing %q", want)
		}
	}
}

// TestWriteDefaultConfig verifies atomic first-run config creation.
// TestWriteDefaultConfig 验证原子化首次运行配置写入。
func TestWriteDefaultConfig(t *testing.T) {
	dir := t.TempDir()
	cfg := DefaultConfig(dir)
	target := filepath.Join(dir, "nested", "config.yaml")

	if err := writeDefaultConfig(target, cfg); err != nil {
		t.Fatalf("writeDefaultConfig() unexpected error: %v", err)
	}
	data, err := os.ReadFile(target)
	if err != nil {
		t.Fatalf("read generated config: %v", err)
	}
	if string(data) != defaultConfigYAML(cfg) {
		t.Fatal("generated config content differs from defaultConfigYAML")
	}

	custom := []byte("custom: true\n")
	if err := os.WriteFile(target, custom, 0o600); err != nil {
		t.Fatalf("overwrite generated config: %v", err)
	}
	if err := writeDefaultConfig(target, cfg); err != nil {
		t.Fatalf("writeDefaultConfig() second call unexpected error: %v", err)
	}
	data, err = os.ReadFile(target)
	if err != nil {
		t.Fatalf("read preserved config: %v", err)
	}
	if string(data) != string(custom) {
		t.Fatal("writeDefaultConfig overwrote an existing file")
	}

	if err := writeDefaultConfig("", cfg); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("writeDefaultConfig(\"\") error = %v, want ErrInvalidConfig", err)
	}

	blocker := filepath.Join(dir, "blocker")
	if err := os.WriteFile(blocker, []byte("x"), 0o600); err != nil {
		t.Fatalf("create blocker file: %v", err)
	}
	if err := writeDefaultConfig(filepath.Join(blocker, "config.yaml"), cfg); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("writeDefaultConfig(blocked) error = %v, want ErrInvalidConfig", err)
	}
}

// TestDefaultConfigPath verifies first-run target resolution.
// TestDefaultConfigPath 验证首次运行目标路径解析。
func TestDefaultConfigPath(t *testing.T) {
	dir := filepath.Join("a", "b")
	if got := defaultConfigPath(dir, ""); got != filepath.Join(dir, "config.yaml") {
		t.Fatalf("defaultConfigPath() = %q, want joined default", got)
	}
	if got := defaultConfigPath(dir, "   "); got != filepath.Join(dir, "config.yaml") {
		t.Fatalf("defaultConfigPath(blank) = %q, want joined default", got)
	}

	explicit := filepath.Join("relative", "custom.yaml")
	wantAbs, err := filepath.Abs(explicit)
	if err != nil {
		t.Fatalf("filepath.Abs() unexpected error: %v", err)
	}
	if got := defaultConfigPath(dir, explicit); got != wantAbs {
		t.Fatalf("defaultConfigPath(explicit) = %q, want %q", got, wantAbs)
	}
}

// TestExecutableDir verifies executable directory resolution.
// TestExecutableDir 验证可执行文件目录解析。
func TestExecutableDir(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatalf("os.Executable() unexpected error: %v", err)
	}
	want := filepath.Dir(exe)
	if got := executableDir(); got != want {
		t.Fatalf("executableDir() = %q, want %q", got, want)
	}
	info, err := os.Stat(executableDir())
	if err != nil {
		t.Fatalf("stat executable dir: %v", err)
	}
	if !info.IsDir() {
		t.Fatalf("executableDir() = %q, want a directory", executableDir())
	}
}
