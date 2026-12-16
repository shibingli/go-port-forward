package config

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// writeConfigFile writes a config file and fails the test on error.
// writeConfigFile 写入配置文件并在失败时终止测试。
func writeConfigFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write config file %q: %v", path, err)
	}
}

// TestLoadWithFileAndEnvironment verifies layering and environment overrides.
// TestLoadWithFileAndEnvironment 验证分层与环境变量覆盖。
func TestLoadWithFileAndEnvironment(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.yaml")
	storagePath := filepath.Join(dir, "data", "rules.db")
	logPath := filepath.Join(dir, "logs", "app.log")

	content := strings.Join([]string{
		"web:",
		"  port: 9090",
		"storage:",
		"  path: " + strconv.Quote(filepath.ToSlash(storagePath)),
		"log:",
		"  level: \"warn\"",
		"  path: " + strconv.Quote(filepath.ToSlash(logPath)),
		"",
	}, "\n")
	writeConfigFile(t, configPath, content)

	t.Setenv("GPF_WEB_HOST", "127.0.0.1")
	t.Setenv("GPF_WEB_PORT", "18080")
	t.Setenv("GPF_STORAGE_PATH", storagePath)
	t.Setenv("GPF_LOG_LEVEL", "debug")
	t.Setenv("GPF_LOG_PATH", logPath)
	t.Setenv("GPF_FORWARD_BUFFER_SIZE", "65536")
	t.Setenv("GPF_GC_STRATEGY", "balanced")
	t.Setenv("GPF_SECURITY_DEFAULT_ACTION", "deny")

	cfg, err := Load(configPath)
	if err != nil {
		t.Fatalf("Load() unexpected error: %v", err)
	}
	if cfg.Web.Port != 18080 {
		t.Fatalf("Web.Port = %d, want environment override 18080", cfg.Web.Port)
	}
	if cfg.Web.Host != "127.0.0.1" {
		t.Fatalf("Web.Host = %q, want 127.0.0.1", cfg.Web.Host)
	}
	if cfg.Log.Level != "debug" {
		t.Fatalf("Log.Level = %q, want environment override debug", cfg.Log.Level)
	}
	if cfg.Forward.BufferSize != 65536 {
		t.Fatalf("Forward.BufferSize = %d, want environment override 65536", cfg.Forward.BufferSize)
	}
	if cfg.Security.DefaultAction != "deny" {
		t.Fatalf("Security.DefaultAction = %q, want environment override deny", cfg.Security.DefaultAction)
	}
	if cfg.GC.Strategy != "balanced" {
		t.Fatalf("GC.Strategy = %q, want balanced", cfg.GC.Strategy)
	}
	if cfg.Storage.Path != storagePath {
		t.Fatalf("Storage.Path = %q, want %q", cfg.Storage.Path, storagePath)
	}
	if cfg.Log.Path != logPath {
		t.Fatalf("Log.Path = %q, want %q", cfg.Log.Path, logPath)
	}
	if filepath.ToSlash(cfg.BaseDir) != filepath.ToSlash(dir) {
		t.Fatalf("BaseDir = %q, want %q", cfg.BaseDir, dir)
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("loaded config Validate() unexpected error: %v", err)
	}

	for _, created := range []string{filepath.Dir(storagePath), filepath.Dir(logPath)} {
		info, statErr := os.Stat(created)
		if statErr != nil {
			t.Fatalf("expected directory %q: %v", created, statErr)
		}
		if !info.IsDir() {
			t.Fatalf("%q is not a directory", created)
		}
	}

	preserved, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatalf("read config file: %v", err)
	}
	if string(preserved) != content {
		t.Fatal("Load() rewrote an existing configuration file")
	}
}

// TestLoadRejectsInvalidConfig verifies load-time validation failures.
// TestLoadRejectsInvalidConfig 验证加载期校验失败。
func TestLoadRejectsInvalidConfig(t *testing.T) {
	tests := []struct {
		name    string
		content string
	}{
		{name: "port out of range", content: "web:\n  port: 70000\n"},
		{name: "host with port", content: "web:\n  host: \"example.com:8080\"\n"},
		{name: "username without password", content: "web:\n  username: \"admin\"\n"},
		{name: "invalid log level", content: "log:\n  level: \"verbose\"\n"},
		{name: "invalid gc strategy", content: "gc:\n  strategy: \"turbo\"\n"},
		{name: "malformed yaml", content: "web: [\n"},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			configPath := filepath.Join(dir, "config.yaml")
			writeConfigFile(t, configPath, tc.content)

			t.Setenv("GPF_WEB_HOST", "")
			t.Setenv("GPF_WEB_PORT", "")
			t.Setenv("GPF_WEB_USERNAME", "")
			t.Setenv("GPF_WEB_PASSWORD", "")
			t.Setenv("GPF_LOG_LEVEL", "")
			t.Setenv("GPF_GC_STRATEGY", "")

			cfg, err := Load(configPath)
			if cfg != nil {
				t.Fatalf("Load() returned config %+v for invalid input", cfg)
			}
			if !errors.Is(err, ErrInvalidConfig) {
				t.Fatalf("Load() error = %v, want ErrInvalidConfig", err)
			}
		})
	}
}

// TestLoadGeneratesDefaultConfig verifies first-run config generation.
// TestLoadGeneratesDefaultConfig 验证首次运行配置生成。
func TestLoadGeneratesDefaultConfig(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.yaml")
	storagePath := filepath.Join(dir, "data", "rules.db")
	logPath := filepath.Join(dir, "logs", "app.log")

	t.Setenv("GPF_WEB_HOST", "127.0.0.1")
	t.Setenv("GPF_WEB_PORT", "8080")
	t.Setenv("GPF_STORAGE_PATH", storagePath)
	t.Setenv("GPF_LOG_PATH", logPath)

	cfg, err := Load(configPath)
	if err != nil {
		t.Fatalf("Load() unexpected error: %v", err)
	}
	if cfg.Web.Port != 8080 {
		t.Fatalf("Web.Port = %d, want 8080", cfg.Web.Port)
	}
	if cfg.Storage.Path != storagePath || cfg.Log.Path != logPath {
		t.Fatalf("paths = %q/%q, want environment overrides", cfg.Storage.Path, cfg.Log.Path)
	}
	if filepath.ToSlash(cfg.BaseDir) != filepath.ToSlash(dir) {
		t.Fatalf("BaseDir = %q, want %q", cfg.BaseDir, dir)
	}
	for _, created := range []string{filepath.Dir(storagePath), filepath.Dir(logPath)} {
		if info, statErr := os.Stat(created); statErr != nil || !info.IsDir() {
			t.Fatalf("expected directory %q to be created: %v", created, statErr)
		}
	}

	generated, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatalf("read generated config: %v", err)
	}
	want := defaultConfigYAML(DefaultConfig(dir))
	if string(generated) != want {
		t.Fatal("generated config differs from the documented defaults")
	}

	reloaded, err := Load(configPath)
	if err != nil {
		t.Fatalf("second Load() unexpected error: %v", err)
	}
	if reloaded.Storage.Path != storagePath || reloaded.Log.Path != logPath {
		t.Fatalf("second Load() paths = %q/%q, want environment overrides", reloaded.Storage.Path, reloaded.Log.Path)
	}
	after, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatalf("read config after reload: %v", err)
	}
	if string(after) != string(generated) {
		t.Fatal("second Load() rewrote the generated configuration")
	}
}

// TestLoadRelativePathsFollowConfigDir verifies directory creation is anchored
// to the configuration directory rather than the process working directory.
// TestLoadRelativePathsFollowConfigDir 校验目录创建锚定配置目录而非进程工作目录。
func TestLoadRelativePathsFollowConfigDir(t *testing.T) {
	configDir := filepath.Join(t.TempDir(), "cfg")
	if err := os.MkdirAll(configDir, 0o700); err != nil {
		t.Fatalf("MkdirAll: %v", err)
	}
	configPath := filepath.Join(configDir, "config.yaml")
	content := "storage:\n  path: data/rules.db\nlog:\n  path: logs/app.log\n"
	if err := os.WriteFile(configPath, []byte(content), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	emptyCWD := t.TempDir()
	t.Chdir(emptyCWD)

	if _, err := Load(configPath); err != nil {
		t.Fatalf("Load: %v", err)
	}
	for _, relative := range []string{"data", "logs"} {
		if info, err := os.Stat(filepath.Join(configDir, relative)); err != nil || !info.IsDir() {
			t.Fatalf("expected %q under config dir: %v", relative, err)
		}
		if _, err := os.Stat(filepath.Join(emptyCWD, relative)); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("working directory received %q unexpectedly: %v", relative, err)
		}
	}
}

// TestWebPasswordEncryptedAtRest verifies plaintext Basic Auth passwords are
// migrated to SM4-GCM and removed from the configuration file.
// TestWebPasswordEncryptedAtRest 校验明文 Basic Auth 口令迁移为 SM4-GCM 并从配置文件移除。
func TestWebPasswordEncryptedAtRest(t *testing.T) {
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config.yaml")
	content := `web:
  host: 127.0.0.1
  port: 18081
  username: admin
  password: "s3cret-value"
storage:
  path: data/rules.db
log:
  path: logs/app.log
`
	if err := os.WriteFile(configPath, []byte(content), 0o600); err != nil {
		t.Fatalf("WriteFile: %v", err)
	}
	cfg, err := Load(configPath)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if cfg.Web.Password != "s3cret-value" {
		t.Fatalf("Password = %q, want decrypted value", cfg.Web.Password)
	}
	if !strings.HasPrefix(cfg.Web.PasswordEnc, "v1.") {
		t.Fatalf("PasswordEnc = %q, want v1 ciphertext", cfg.Web.PasswordEnc)
	}
	raw, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatalf("ReadFile: %v", err)
	}
	if strings.Contains(string(raw), "s3cret-value") {
		t.Fatal("configuration still contains the plaintext password")
	}
	if !strings.Contains(string(raw), "password_enc:") {
		t.Fatal("configuration is missing password_enc")
	}
	reloaded, err := Load(configPath)
	if err != nil {
		t.Fatalf("second Load: %v", err)
	}
	if reloaded.Web.Password != "s3cret-value" || reloaded.Web.PasswordEnc == "" {
		t.Fatalf("reloaded password = %q enc=%q", reloaded.Web.Password, reloaded.Web.PasswordEnc)
	}

	keyPath := filepath.Join(dir, "data", "hosts.key")
	if err := os.Remove(keyPath); err != nil {
		t.Fatalf("remove key: %v", err)
	}
	if _, err := Load(configPath); err == nil {
		t.Fatal("Load succeeded after the encrypted password key was lost")
	}
}
