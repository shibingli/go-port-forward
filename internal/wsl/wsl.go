// Package wsl discovers WSL2 distributions and their listening ports.
// It only runs on Windows; other platforms return ErrNotSupported.
// Package wsl 发现 WSL2 发行版及其监听端口。
// 它仅在 Windows 上运行；其它平台返回 ErrNotSupported。
package wsl

import (
	"encoding/binary"
	"runtime"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/shibingli/ydx/errs"

	"github.com/shibingli/go-port-forward/internal/models"
)

// WSL integration errors.
// WSL 集成错误。
var (
	// ErrNotSupported indicates WSL integration is unavailable on this OS. | ErrNotSupported 表示当前操作系统不支持 WSL 集成。
	ErrNotSupported = errs.New("WSL is not supported on this operating system | 当前操作系统不支持 WSL")
	// ErrCommand indicates a WSL or PowerShell command failed. | ErrCommand 表示 WSL 或 PowerShell 命令失败。
	ErrCommand = errs.New("WSL command failed | WSL 命令失败")
	// ErrParse indicates WSL output could not be parsed. | ErrParse 表示 WSL 输出无法解析。
	ErrParse = errs.New("WSL output could not be parsed | WSL 输出无法解析")
	// ErrInvalidDistro indicates an invalid distribution name. | ErrInvalidDistro 表示发行版名称无效。
	ErrInvalidDistro = errs.New("invalid WSL distribution name | 无效的 WSL 发行版名称")
)

// maxDistroNameLength bounds a distribution name.
// maxDistroNameLength 限制发行版名称长度。
const maxDistroNameLength = 128

// DetectCapability inspects whether WSL import features should be offered.
// DetectCapability 检查是否应提供 WSL 导入能力。
func DetectCapability() models.WSLCapability {
	capability := models.WSLCapability{Supported: runtime.GOOS == "windows"}
	if !capability.Supported {
		capability.Reason = ErrNotSupported.Error()
		return capability
	}
	if !wslInstalled() {
		capability.Reason = "WSL is not installed | WSL 未安装"
		return capability
	}
	capability.Installed = true
	if !wsl2Enabled() {
		capability.Reason = "WSL is installed but WSL2 is not enabled | WSL 已安装但未启用 WSL2"
		return capability
	}
	capability.Enabled = true
	distros, err := ListDistros()
	if err != nil {
		capability.Reason = err.Error()
		return capability
	}
	capability.Distros = distros
	capability.HasDistros = len(distros) > 0
	capability.ShowImport = capability.HasDistros
	if !capability.HasDistros {
		capability.Reason = "no Linux distribution found | 未发现 Linux 发行版"
	}
	return capability
}

// ValidateDistro rejects empty, oversized, or control-character names.
// ValidateDistro 拒绝空、超长或含控制字符的名称。
func ValidateDistro(name string) error {
	name = strings.TrimSpace(name)
	if name == "" || len(name) > maxDistroNameLength || !utf8.ValidString(name) {
		return errs.Detail(ErrInvalidDistro, "%q | %q", name, name)
	}
	for _, r := range name {
		if r < 0x20 || r == 0x7f {
			return errs.Detail(ErrInvalidDistro, "%q | %q", name, name)
		}
	}
	return nil
}

// decodeUTF16LE decodes Windows wsl.exe UTF-16LE output.
// decodeUTF16LE 解码 Windows wsl.exe 的 UTF-16LE 输出。
func decodeUTF16LE(data []byte) string {
	if len(data) >= 2 && data[0] == 0xFF && data[1] == 0xFE {
		data = data[2:]
	}
	if len(data)%2 != 0 {
		data = data[:len(data)-1]
	}
	units := make([]uint16, len(data)/2)
	for i := range units {
		units[i] = binary.LittleEndian.Uint16(data[i*2:])
	}
	return string(utf16.Decode(units))
}

// isUTF16LE detects UTF-16LE output by BOM or alternating null bytes.
// isUTF16LE 通过 BOM 或交替空字节检测 UTF-16LE 输出。
func isUTF16LE(data []byte) bool {
	if len(data) < 4 {
		return false
	}
	if data[0] == 0xFF && data[1] == 0xFE {
		return true
	}
	nulls := 0
	for i := 1; i < len(data) && i < 24; i += 2 {
		if data[i] == 0x00 {
			nulls++
		}
	}
	return nulls >= 3
}

// decodeOutput auto-detects UTF-16LE and falls back to UTF-8.
// decodeOutput 自动检测 UTF-16LE，否则按 UTF-8 处理。
func decodeOutput(data []byte) string {
	if isUTF16LE(data) {
		return decodeUTF16LE(data)
	}
	return string(data)
}

// cleanLine strips BOM and NUL characters from a line.
// cleanLine 去除行内 BOM 与 NUL 字符。
func cleanLine(line string) string {
	line = strings.TrimSpace(line)
	return strings.Trim(line, "\x00\xEF\xBB\xBF")
}
