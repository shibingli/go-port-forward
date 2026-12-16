package remote

import (
	"context"
	"net"
	"strconv"
	"strings"

	"github.com/shibingli/ydx/errs"

	"github.com/shibingli/go-port-forward/internal/models"
)

const (
	// rdpDefaultWidth is the generated desktop width. | rdpDefaultWidth 是生成的桌面宽度。
	rdpDefaultWidth = 1280
	// rdpDefaultHeight is the generated desktop height. | rdpDefaultHeight 是生成的桌面高度。
	rdpDefaultHeight = 800
	// rdpDefaultBPP is the generated color depth. | rdpDefaultBPP 是生成的色深。
	rdpDefaultBPP = 32
)

// rdpLine breaks follow the CRLF convention used by Windows .rdp files.
// rdpLine 使用 Windows .rdp 文件约定的 CRLF 换行。
const rdpLine = "\r\n"

// RDPFile renders a launch file for an RDP host. It rejects non-RDP hosts,
// never includes a password, and sanitizes values that could inject new lines.
// RDPFile 为 RDP 主机生成启动文件。它拒绝非 RDP 主机、绝不包含密码，
// 并清理可能注入换行的值。
func (s *Service) RDPFile(ctx context.Context, id string) (filename string, content []byte, err error) {
	host, err := s.GetHost(ctx, id)
	if err != nil {
		return "", nil, err
	}
	if host.Protocol != models.HostProtocolRDP {
		return "", nil, errs.Detail(models.ErrHostProtocol, "host %s is %s, want rdp | 主机 %s 的协议为 %s，需要 rdp",
			host.ID, host.Protocol, host.ID, host.Protocol)
	}
	address := sanitizeRDPValue(host.Address)
	if address == "" {
		return "", nil, errs.Detail(ErrRDP, "host %s has no address | 主机 %s 没有地址", host.ID, host.ID)
	}

	var builder strings.Builder
	writeRDP := func(key, value string) {
		builder.WriteString(key)
		builder.WriteString(":s:")
		builder.WriteString(value)
		builder.WriteString(rdpLine)
	}
	builder.WriteString("full address:s:")
	builder.WriteString(net.JoinHostPort(address, strconv.Itoa(host.Port)))
	builder.WriteString(rdpLine)
	writeRDP("username", sanitizeRDPValue(host.Username))
	builder.WriteString("prompt for credentials:i:1")
	builder.WriteString(rdpLine)
	builder.WriteString("authentication level:i:2")
	builder.WriteString(rdpLine)
	builder.WriteString("screen mode id:i:1")
	builder.WriteString(rdpLine)
	builder.WriteString("use multimon:i:0")
	builder.WriteString(rdpLine)
	builder.WriteString("desktopwidth:i:")
	builder.WriteString(strconv.Itoa(rdpDefaultWidth))
	builder.WriteString(rdpLine)
	builder.WriteString("desktopheight:i:")
	builder.WriteString(strconv.Itoa(rdpDefaultHeight))
	builder.WriteString(rdpLine)
	builder.WriteString("session bpp:i:")
	builder.WriteString(strconv.Itoa(rdpDefaultBPP))
	builder.WriteString(rdpLine)
	builder.WriteString("redirectclipboard:i:1")
	builder.WriteString(rdpLine)
	builder.WriteString("audiomode:i:0")
	builder.WriteString(rdpLine)
	builder.WriteString("negotiate security layer:i:1")
	builder.WriteString(rdpLine)

	return sanitizeRDPFilename(host.Name), []byte(builder.String()), nil
}

// sanitizeRDPValue removes CR, LF, and NUL characters that could inject .rdp directives.
// sanitizeRDPValue 移除可能注入 .rdp 指令的 CR、LF 与 NUL 字符。
func sanitizeRDPValue(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	var builder strings.Builder
	builder.Grow(len(value))
	for _, r := range value {
		if r == '\r' || r == '\n' || r == 0 {
			continue
		}
		builder.WriteRune(r)
	}
	return builder.String()
}

// sanitizeRDPFilename builds a safe ".rdp" attachment name from the host name.
// sanitizeRDPFilename 依据主机名称生成安全的 ".rdp" 附件名。
func sanitizeRDPFilename(name string) string {
	name = strings.TrimSpace(name)
	var builder strings.Builder
	for _, r := range name {
		switch r {
		case '<', '>', ':', '"', '/', '\\', '|', '?', '*':
			builder.WriteByte('_')
		default:
			if r < 0x20 {
				builder.WriteByte('_')
				continue
			}
			builder.WriteRune(r)
		}
	}
	filename := strings.Trim(builder.String(), " .")
	filename = strings.TrimSuffix(filename, ".rdp")
	if filename == "" {
		filename = "remote"
	}
	if isWindowsReservedName(filename) {
		filename = "_" + filename
	}
	return filename + ".rdp"
}

// isWindowsReservedName reports whether a base name is a reserved Windows device name.
// isWindowsReservedName 报告基名是否为 Windows 保留设备名。
func isWindowsReservedName(name string) bool {
	base := strings.ToUpper(strings.TrimSpace(name))
	if dot := strings.IndexByte(base, '.'); dot >= 0 {
		base = base[:dot]
	}
	switch base {
	case "CON", "PRN", "AUX", "NUL":
		return true
	}
	if len(base) == 4 {
		switch base[:3] {
		case "COM", "LPT":
			if base[3] >= '1' && base[3] <= '9' {
				return true
			}
		}
	}
	return false
}
