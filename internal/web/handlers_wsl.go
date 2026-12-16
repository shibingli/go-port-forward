package web

import (
	"net/http"
	"strings"

	"github.com/shibingli/ydx/errs"
	"github.com/shibingli/ydx/router"

	"github.com/shibingli/go-port-forward/internal/models"
	"github.com/shibingli/go-port-forward/internal/wsl"
)

// wslCapability handles GET /wsl/capability.
// wslCapability 处理 GET /wsl/capability。
func (s *Server) wslCapability(c *router.Ctx) {
	writeOK(c, http.StatusOK, wsl.DetectCapability(), "")
}

// wslAvailable reports whether WSL operations can be attempted.
// wslAvailable 报告是否可以尝试 WSL 操作。
func wslAvailable() bool {
	capability := wsl.DetectCapability()
	return capability.Supported && capability.Installed && capability.Enabled && capability.HasDistros
}

// rejectWSLUnavailable writes a 501 when WSL is unavailable.
// rejectWSLUnavailable 在 WSL 不可用时写出 501。
func (s *Server) rejectWSLUnavailable(c *router.Ctx) bool {
	if wslAvailable() {
		return false
	}
	s.writeAPIError(c, errs.Detail(wsl.ErrNotSupported, "WSL is unavailable on this platform or installation | 当前平台或安装环境不支持 WSL"))
	return true
}

// wslListDistros handles GET /wsl/distros.
// wslListDistros 处理 GET /wsl/distros。
func (s *Server) wslListDistros(c *router.Ctx) {
	if s.rejectWSLUnavailable(c) {
		return
	}
	distros, err := wsl.ListDistros()
	if err != nil {
		s.writeAPIError(c, err)
		return
	}
	writeOK(c, http.StatusOK, distros, "")
}

// wslListPorts handles GET /wsl/ports/:distro.
// wslListPorts 处理 GET /wsl/ports/:distro。
func (s *Server) wslListPorts(c *router.Ctx) {
	if s.rejectWSLUnavailable(c) {
		return
	}
	distro := strings.TrimSpace(c.Param("distro"))
	if err := wsl.ValidateDistro(distro); err != nil {
		s.writeAPIError(c, err)
		return
	}
	ports, err := wsl.ListPorts(distro)
	if err != nil {
		s.writeAPIError(c, err)
		return
	}
	writeOK(c, http.StatusOK, ports, "")
}

// wslImport handles POST /wsl/import.
// wslImport 处理 POST /wsl/import。
func (s *Server) wslImport(c *router.Ctx) {
	if s.rejectWSLUnavailable(c) {
		return
	}
	var request models.WSLImportRequest
	if err := s.decodeJSON(c, &request); err != nil {
		s.writeAPIError(c, err)
		return
	}
	request.Distro = strings.TrimSpace(request.Distro)
	request.TargetAddr = strings.TrimSpace(request.TargetAddr)
	if err := wsl.ValidateDistro(request.Distro); err != nil {
		s.writeAPIError(c, err)
		return
	}
	if len(request.Ports) == 0 {
		s.writeAPIError(c, errs.Detail(models.ErrValidation, "at least one port is required | 至少选择一个端口"))
		return
	}
	if request.TargetAddr == "" {
		ip, err := wsl.GetIP(request.Distro)
		if err != nil {
			s.writeAPIError(c, err)
			return
		}
		request.TargetAddr = ip
	}
	targetAddr, err := models.NormalizeTargetAddr(request.TargetAddr)
	if err != nil {
		s.writeAPIError(c, err)
		return
	}
	request.TargetAddr = targetAddr

	createRequests := make([]models.CreateRuleRequest, 0, len(request.Ports))
	seen := make(map[string]struct{}, len(request.Ports))
	for _, port := range request.Ports {
		if port.Port < 1 || port.Port > 65535 {
			s.writeAPIError(c, errs.Detail(models.ErrValidation, "invalid port %d | 端口 %d 无效", port.Port, port.Port))
			return
		}
		protocol := models.NormalizeProtocol(models.Protocol(port.Protocol))
		if protocol != models.ProtocolTCP && protocol != models.ProtocolUDP {
			s.writeAPIError(c, errs.Detail(models.ErrValidation, "invalid protocol %q | 协议 %q 无效", port.Protocol, port.Protocol))
			return
		}
		key := string(protocol) + ":" + itoa(port.Port)
		if _, exists := seen[key]; exists {
			s.writeAPIError(c, errs.Detail(models.ErrValidation, "duplicate port %s | 重复端口 %s", key, key))
			return
		}
		seen[key] = struct{}{}
		enabled := true
		firewall := false
		createRequests = append(createRequests, models.CreateRuleRequest{
			Name:        wslRuleName(request.Distro, string(protocol), port.Port),
			ListenAddr:  "0.0.0.0",
			ListenPort:  port.Port,
			Protocol:    protocol,
			TargetAddr:  request.TargetAddr,
			TargetPort:  port.Port,
			Comment:     "Imported from WSL2 distro " + request.Distro + " process " + port.Process,
			Enabled:     &enabled,
			AddFirewall: &firewall,
		})
		if err := models.ValidateCreateRuleRequest(&createRequests[len(createRequests)-1]); err != nil {
			s.writeAPIError(c, err)
			return
		}
	}

	result := models.ImportResult{Created: make([]*models.ForwardRule, 0, len(createRequests))}
	for i := range createRequests {
		rule, addErr := s.rules.AddRule(c.Request.Context(), &createRequests[i])
		if addErr != nil {
			result.Failed = append(result.Failed, models.ImportFailure{
				Port:     createRequests[i].ListenPort,
				Protocol: createRequests[i].Protocol,
				Error:    addErr.Error(),
			})
			continue
		}
		result.Created = append(result.Created, rule)
	}
	if len(result.Created) == 0 {
		s.writeAPIError(c, errs.Detail(models.ErrValidation, "no rule was imported | 未导入任何规则"))
		return
	}
	message := ""
	if len(result.Failed) > 0 {
		message = "some ports were not imported | 部分端口未导入"
	}
	writeOK(c, http.StatusCreated, result, message)
}

// wslRuleName builds a safe rule name from a distro, protocol, and port.
// wslRuleName 从发行版、协议与端口构建安全规则名称。
func wslRuleName(distro, protocol string, port int) string {
	var builder strings.Builder
	for _, r := range distro {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.':
			builder.WriteRune(r)
		default:
			builder.WriteByte('-')
		}
		if builder.Len() >= 32 {
			break
		}
	}
	name := strings.Trim(builder.String(), "-.")
	if name == "" {
		name = "wsl"
	}
	return name + "-" + protocol + "-" + itoa(port)
}
