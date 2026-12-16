package config

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/shibingli/ydx/errs"

	"github.com/shibingli/go-port-forward/internal/secret"
)

// webPasswordAAD binds the encrypted Basic Auth password to its purpose.
// webPasswordAAD 把加密的管理口令绑定到其用途。
const webPasswordAAD = "go-port-forward web password"

// processWebPassword decrypts web.password_enc or migrates a plaintext
// web.password into SM4-GCM and scrubs the configuration file.
// processWebPassword 解密 web.password_enc，或把明文 web.password 迁移为 SM4-GCM 并清除配置文件中的明文。
func processWebPassword(app *AppConfig, configFile string) error {
	if app == nil {
		return errs.Detail(ErrInvalidConfig, "configuration is nil | 配置为空")
	}
	password := app.Web.Password
	encrypted := strings.TrimSpace(app.Web.PasswordEnc)
	keyPath := strings.TrimSpace(app.Security.SecretKeyFile)
	if !filepath.IsAbs(keyPath) {
		keyPath = filepath.Join(app.BaseDir, keyPath)
	}

	switch {
	case password != "":
		key, err := secret.LoadOrCreateKey(keyPath)
		if err != nil {
			return errs.WrapDetail(err, ErrInvalidConfig, "load web password key | 加载管理口令密钥失败")
		}
		box, err := secret.NewBox(key)
		if err != nil {
			return errs.WrapDetail(err, ErrInvalidConfig, "create web password box | 创建管理口令密钥盒失败")
		}
		sealed, err := box.Seal([]byte(password), []byte(webPasswordAAD))
		if err != nil {
			return errs.WrapDetail(err, ErrInvalidConfig, "encrypt web password | 加密管理口令失败")
		}
		app.Web.PasswordEnc = sealed
		if configFile != "" {
			rewritten, rewriteErr := rewriteWebPassword(configFile, sealed)
			if rewriteErr != nil {
				// Leaving the plaintext on disk defeats the at-rest requirement. |
				// 明文留在磁盘上会破坏静态加密要求。
				return errs.WrapDetail(rewriteErr, ErrInvalidConfig, "scrub plaintext web password from %s | 从 %s 清除明文管理口令失败", configFile, configFile)
			}
			if !rewritten {
				// The password came from an environment variable, not the file. |
				// 口令来自环境变量而非配置文件。
			}
		}
		return nil
	case encrypted != "":
		if _, err := os.Stat(keyPath); err != nil {
			return errs.WrapDetail(err, ErrInvalidConfig, "web.password_enc requires key file %s | web.password_enc 需要密钥文件 %s", keyPath, keyPath)
		}
		key, err := secret.LoadOrCreateKey(keyPath)
		if err != nil {
			return errs.WrapDetail(err, ErrInvalidConfig, "load web password key | 加载管理口令密钥失败")
		}
		box, err := secret.NewBox(key)
		if err != nil {
			return errs.WrapDetail(err, ErrInvalidConfig, "create web password box | 创建管理口令密钥盒失败")
		}
		plaintext, err := box.Open(encrypted, []byte(webPasswordAAD))
		if err != nil {
			return errs.WrapDetail(err, ErrInvalidConfig, "decrypt web.password_enc | 解密 web.password_enc 失败")
		}
		app.Web.Password = string(plaintext)
		return nil
	default:
		return nil
	}
}

// rewriteWebPassword replaces the web.password line with an empty value and
// writes web.password_enc atomically, preserving unrelated lines and comments.
// It returns false when the file has no web.password line.
// rewriteWebPassword 把 web.password 行替换为空值并原子写入 web.password_enc，保留其它行与注释。
// 文件没有 web.password 行时返回 false。
func rewriteWebPassword(path, encrypted string) (bool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return false, err
	}
	text := string(data)
	crlf := strings.Contains(text, "\r\n")
	lines := strings.Split(text, "\n")
	inWeb := false
	passwordIndex := -1
	passwordIndent := ""
	encIndex := -1
	for index, raw := range lines {
		line := strings.TrimSuffix(raw, "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		indent := line[:len(line)-len(strings.TrimLeft(line, " \t"))]
		if indent == "" {
			inWeb = trimmed == "web:"
			if !inWeb && passwordIndex >= 0 {
				break
			}
			continue
		}
		if !inWeb {
			continue
		}
		key := strings.TrimSpace(strings.SplitN(trimmed, ":", 2)[0])
		switch key {
		case "password":
			passwordIndex = index
			passwordIndent = indent
		case "password_enc":
			encIndex = index
		}
	}
	if passwordIndex < 0 {
		return false, nil
	}
	newlineSuffix := ""
	if crlf {
		newlineSuffix = "\r"
	}
	lines[passwordIndex] = passwordIndent + `password: ""  # migrated to password_enc (SM4-GCM) | 已迁移到 password_enc（SM4-GCM 加密）` + newlineSuffix
	encLine := passwordIndent + `password_enc: "` + encrypted + `"` + newlineSuffix
	if encIndex >= 0 {
		lines[encIndex] = encLine
	} else {
		lines = append(lines, "")
		copy(lines[passwordIndex+2:], lines[passwordIndex+1:])
		lines[passwordIndex+1] = encLine
	}
	updated := strings.Join(lines, "\n")
	dir := filepath.Dir(path)
	temp, err := os.CreateTemp(dir, ".config-*.yaml")
	if err != nil {
		return true, err
	}
	tempName := temp.Name()
	cleanup := func() {
		_ = temp.Close()
		_ = os.Remove(tempName)
	}
	if err := temp.Chmod(0o600); err != nil {
		cleanup()
		return true, err
	}
	if _, err := temp.WriteString(updated); err != nil {
		cleanup()
		return true, err
	}
	if err := temp.Sync(); err != nil {
		cleanup()
		return true, err
	}
	if err := temp.Close(); err != nil {
		_ = os.Remove(tempName)
		return true, err
	}
	if err := os.Rename(tempName, path); err != nil {
		_ = os.Remove(tempName)
		return true, err
	}
	return true, nil
}
