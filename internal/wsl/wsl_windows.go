//go:build windows

package wsl

import (
	"context"
	"errors"
	"os/exec"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/shibingli/ydx/errs"
	"github.com/shibingli/ydx/regexpx"
	"golang.org/x/sys/windows"

	"github.com/shibingli/go-port-forward/internal/models"
)

// commandTimeout bounds every WSL or PowerShell invocation.
// commandTimeout 限制每次 WSL 或 PowerShell 调用。
const commandTimeout = 15 * time.Second

// sysProcAttr hides the console window and isolates the process group.
// sysProcAttr 隐藏控制台窗口并隔离进程组。
var sysProcAttr = &syscall.SysProcAttr{
	HideWindow:    true,
	CreationFlags: windows.CREATE_NO_WINDOW | windows.CREATE_NEW_PROCESS_GROUP,
}

var (
	// distroLinePattern parses `wsl --list --verbose` rows. | distroLinePattern 解析 `wsl --list --verbose` 行。
	distroLinePattern = regexpx.MustCompile(`^\s*(\*?)\s*(.*?)\s{2,}(\S+)\s+(\S+)\s*$`)
	// processPattern extracts the process name from `ss -p` output. | processPattern 从 `ss -p` 输出提取进程名。
	processPattern = regexpx.MustCompile(`users:\(\("([^"]+)"`)
)

// wslInstalled reports whether wsl.exe is on PATH.
// wslInstalled 报告 wsl.exe 是否在 PATH 中。
func wslInstalled() bool {
	_, err := exec.LookPath("wsl.exe")
	return err == nil
}

// wsl2Enabled reports whether WSL2 is available.
// wsl2Enabled 报告 WSL2 是否可用。
func wsl2Enabled() bool {
	ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
	defer cancel()
	output, err := runCommand(ctx, "wsl.exe", "--version")
	if err == nil && strings.Contains(decodeOutput(output), "WSL") {
		return true
	}
	output, err = runCommand(ctx, "wsl.exe", "--status")
	if err != nil {
		return false
	}
	status := decodeOutput(output)
	return strings.Contains(status, "WSL 2") || strings.Contains(status, "WSL2") || strings.Contains(status, ": 2")
}

// ListDistros returns installed WSL distributions.
// ListDistros 返回已安装的 WSL 发行版。
func ListDistros() ([]models.WSLDistro, error) {
	ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
	defer cancel()
	output, err := runCommand(ctx, "wsl.exe", "--list", "--verbose")
	if err != nil {
		// Fall back to PowerShell when direct decoding fails on localized hosts. | 本地化主机上直接解码失败时回退到 PowerShell。
		output, err = runCommand(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command",
			"[Console]::OutputEncoding=[System.Text.Encoding]::UTF8; wsl --list --verbose")
		if err != nil {
			return nil, err
		}
	}
	raw := strings.TrimPrefix(decodeOutput(output), "\xEF\xBB\xBF")
	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	distros := make([]models.WSLDistro, 0, 4)
	seenHeader := false
	for _, line := range lines {
		line = cleanLine(line)
		if line == "" {
			continue
		}
		if !seenHeader {
			// The first non-empty row is the localized header. | 第一个非空行是本地化表头。
			seenHeader = true
			continue
		}
		match := distroLinePattern.FindStringSubmatch(line)
		if len(match) != 5 {
			continue
		}
		distros = append(distros, models.WSLDistro{
			Name:    strings.TrimSpace(match[2]),
			State:   match[3],
			Version: match[4],
			Default: match[1] == "*",
		})
	}
	return distros, nil
}

// GetIP returns the first IP address of a WSL distribution.
// GetIP 返回 WSL 发行版的第一个 IP 地址。
func GetIP(distro string) (string, error) {
	if err := ValidateDistro(distro); err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
	defer cancel()
	output, err := runInWSL(ctx, distro, "hostname", "-I")
	if err != nil {
		return "", err
	}
	fields := strings.Fields(output)
	if len(fields) == 0 {
		return "", errs.Detail(ErrParse, "no IP address reported for %q | 发行版 %q 未报告 IP 地址", distro, distro)
	}
	return fields[0], nil
}

// ListPorts returns TCP and UDP listening ports inside a distribution.
// ListPorts 返回发行版内 TCP 与 UDP 监听端口。
func ListPorts(distro string) ([]models.WSLPort, error) {
	if err := ValidateDistro(distro); err != nil {
		return nil, err
	}
	tcpPorts, err := listPortsByProtocol(distro, string(models.ProtocolTCP))
	if err != nil {
		return nil, err
	}
	udpPorts, err := listPortsByProtocol(distro, string(models.ProtocolUDP))
	if err != nil {
		return nil, err
	}
	ports := append(tcpPorts, udpPorts...)
	sort.Slice(ports, func(i, j int) bool {
		if ports[i].Protocol != ports[j].Protocol {
			return ports[i].Protocol < ports[j].Protocol
		}
		if ports[i].Port != ports[j].Port {
			return ports[i].Port < ports[j].Port
		}
		return ports[i].Process < ports[j].Process
	})
	return ports, nil
}

// listPortsByProtocol runs ss for one transport.
// listPortsByProtocol 针对一种传输层运行 ss。
func listPortsByProtocol(distro, protocol string) ([]models.WSLPort, error) {
	flag := "-tlnp"
	if protocol == string(models.ProtocolUDP) {
		flag = "-ulnp"
	}
	ctx, cancel := context.WithTimeout(context.Background(), commandTimeout)
	defer cancel()
	output, err := runInWSL(ctx, distro, "ss", flag)
	if err != nil {
		output, err = runInWSL(ctx, distro, "/usr/sbin/ss", flag)
		if err != nil {
			return nil, err
		}
	}
	lines := strings.Split(strings.ReplaceAll(output, "\r\n", "\n"), "\n")
	ports := make([]models.WSLPort, 0, 8)
	seen := make(map[int]struct{}, 8)
	for _, line := range lines {
		if strings.TrimSpace(line) == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 5 {
			continue
		}
		localAddr := fields[3]
		colon := strings.LastIndexByte(localAddr, ':')
		if colon < 0 || colon == len(localAddr)-1 {
			continue
		}
		port, err := strconv.Atoi(localAddr[colon+1:])
		if err != nil || port < 1 || port > 65535 {
			continue
		}
		if _, ok := seen[port]; ok {
			continue
		}
		seen[port] = struct{}{}
		process := ""
		for _, field := range fields[5:] {
			if match := processPattern.FindStringSubmatch(field); len(match) >= 2 {
				process = match[1]
				break
			}
		}
		ports = append(ports, models.WSLPort{
			Protocol:  protocol,
			Process:   process,
			LocalAddr: localAddr,
			Port:      port,
		})
	}
	return ports, nil
}

// runInWSL executes a command inside a distribution.
// runInWSL 在发行版内执行命令。
func runInWSL(ctx context.Context, distro, command string, args ...string) (string, error) {
	wslArgs := make([]string, 0, len(args)+4)
	if distro != "" {
		wslArgs = append(wslArgs, "-d", distro)
	}
	wslArgs = append(wslArgs, "--", command)
	wslArgs = append(wslArgs, args...)
	output, err := runCommand(ctx, "wsl.exe", wslArgs...)
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(decodeOutput(output)), nil
}

// runCommand executes an external command with timeout and hidden window.
// runCommand 执行带超时且隐藏窗口的外部命令。
func runCommand(ctx context.Context, name string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.SysProcAttr = sysProcAttr
	output, err := cmd.Output()
	if err == nil {
		return output, nil
	}
	if errors.Is(ctx.Err(), context.DeadlineExceeded) {
		return nil, errs.WrapDetail(ctx.Err(), ErrCommand, "%s timed out | %s 超时", name, name)
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		stderr := strings.TrimSpace(string(exitErr.Stderr))
		if len(stderr) > 512 {
			stderr = stderr[:512]
		}
		return nil, errs.WrapDetail(err, ErrCommand, "%s: %s | %s：%s", name, stderr, name, stderr)
	}
	return nil, errs.WrapDetail(err, ErrCommand, "%s | %s", name, name)
}
