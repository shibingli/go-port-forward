// Package web exposes the management API and embedded Vue SPA over ydx/router.
// It does not own forwarding lifecycles, storage, or configuration loading.
// Package web 通过 ydx/router 暴露管理 API 与内嵌 Vue SPA。
// 它不拥有转发生命周期、存储或配置加载。
package web

import (
	"context"
	"crypto/subtle"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"path"
	"strings"
	"time"

	"github.com/shibingli/ydx/afs"
	"github.com/shibingli/ydx/log"
	"github.com/shibingli/ydx/middleware/accesslog"
	"github.com/shibingli/ydx/middleware/recovery"
	"github.com/shibingli/ydx/middleware/requestid"
	"github.com/shibingli/ydx/router"

	"github.com/shibingli/go-port-forward/internal/access"
	"github.com/shibingli/go-port-forward/internal/config"
	"github.com/shibingli/go-port-forward/internal/firewall"
	"github.com/shibingli/go-port-forward/internal/models"
	webui "github.com/shibingli/go-port-forward/web"
)

const (
	// requestIDHeader is the request correlation header. | requestIDHeader 是请求关联头。
	requestIDHeader = "X-Request-Id"
	// basicAuthRealm is the Basic Auth realm. | basicAuthRealm 是 Basic Auth 领域名。
	basicAuthRealm = "go-port-forward"
	// healthTimeout bounds readiness checks. | healthTimeout 限制就绪检查。
	healthTimeout = 2 * time.Second
)

// staticContentTypes overrides OS-derived MIME types for embedded assets.
// staticContentTypes 覆盖操作系统推导的内嵌资源 MIME 类型。
var staticContentTypes = map[string]string{
	".html":  "text/html; charset=utf-8",
	".htm":   "text/html; charset=utf-8",
	".js":    "text/javascript; charset=utf-8",
	".mjs":   "text/javascript; charset=utf-8",
	".css":   "text/css; charset=utf-8",
	".json":  "application/json; charset=utf-8",
	".svg":   "image/svg+xml",
	".png":   "image/png",
	".ico":   "image/x-icon",
	".webp":  "image/webp",
	".woff2": "font/woff2",
	".woff":  "font/woff",
	".ttf":   "font/ttf",
	".txt":   "text/plain; charset=utf-8",
	".map":   "application/json",
	".wasm":  "application/wasm",
}

// Server is the management HTTP API and SPA server.
// Server 是管理 HTTP API 与 SPA 服务。
type Server struct {
	// rules is the forwarding manager surface. | rules 是转发管理器表面。
	rules RuleService
	// accessRules is the access rule service. | accessRules 是访问规则服务。
	accessRules AccessService
	// remote is the remote host control service. | remote 是远程主机控制服务。
	remote RemoteService
	// firewall manages host firewall rules. | firewall 管理主机防火墙规则。
	firewall firewall.Manager
	// logger records access and API events. | logger 记录访问与 API 事件。
	logger *log.Logger
	// httpSrv is the HTTP server. | httpSrv 是 HTTP 服务。
	httpSrv *http.Server
	// cfg is the web configuration. | cfg 是 Web 配置。
	cfg config.WebConfig
	// applyManagement reports whether access control also guards the UI. | applyManagement 表示访问控制是否同时保护管理界面。
	applyManagement bool
	// allowedHosts is the set of accepted Host header names. | allowedHosts 是接受的 Host 头名称集合。
	allowedHosts map[string]struct{}
}

// New builds a management server.
// New 构建管理服务。
func New(cfg config.WebConfig, applyManagement bool, rules RuleService, accessRules AccessService, firewallManager firewall.Manager, logger *log.Logger) *Server {
	return &Server{
		cfg:             cfg,
		applyManagement: applyManagement,
		rules:           rules,
		accessRules:     accessRules,
		firewall:        firewallManager,
		logger:          logger,
	}
}

// SetRemote wires the remote host control service before Start.
// SetRemote 在 Start 前装配远程主机控制服务。
func (s *Server) SetRemote(remote RemoteService) {
	s.remote = remote
}

// Start binds the listener and serves in the background.
// Start 绑定监听器并在后台服务。
func (s *Server) Start() error {
	s.allowedHosts = buildAllowedHosts(&s.cfg)
	r := router.New(
		router.WithMaxBodySize(s.cfg.MaxBodyBytes),
		router.WithNotFound(s.notFound),
		router.WithMethodNotAllowed(s.methodNotAllowed),
	)
	r.Use(requestid.RequestID(requestIDHeader))
	r.Use(recovery.Recover(s.logger))
	r.Use(accesslog.AccessLog(s.logger))
	r.Use(s.securityHeaders)
	r.Use(s.hostGuard)
	if s.cfg.Username != "" {
		r.Use(s.basicAuth)
	}

	s.registerAPIRoutes(r.Group("/api/v1"))
	// /api is a one-release compatibility alias. | /api 是一个发布周期的兼容别名。
	s.registerAPIRoutes(r.Group("/api"))

	r.GET("/healthz", s.healthz)
	r.GET("/readyz", s.readyz)

	distFS, err := afs.Sub(webui.Dist, "dist")
	if err != nil {
		if s.logger != nil {
			s.logger.Warn("embedded SPA assets are unavailable | 内嵌 SPA 资源不可用", log.Err(err))
		}
	} else {
		r.SPAFS("/", distFS, router.WithSPAExclude("/api", "/healthz", "/readyz"))
	}

	base := staticContentType(r)
	handler := s.buildHandler(base)

	addr := net.JoinHostPort(s.cfg.Host, itoa(s.cfg.Port))
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return err
	}
	s.httpSrv = &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadTimeout:       time.Duration(s.cfg.ReadTimeoutSeconds) * time.Second,
		ReadHeaderTimeout: 15 * time.Second,
		WriteTimeout:      time.Duration(s.cfg.WriteTimeoutSeconds) * time.Second,
		IdleTimeout:       time.Duration(s.cfg.IdleTimeoutSeconds) * time.Second,
		MaxHeaderBytes:    1 << 20,
	}
	if s.cfg.Username == "" && !s.cfg.IsLoopbackBind() {
		if s.logger != nil {
			s.logger.Warn("management UI is bound to a non-loopback address without Basic Auth | 管理界面绑定到非回环地址但未启用 Basic Auth",
				log.Str("host", s.cfg.Host),
				log.Int("port", s.cfg.Port),
			)
		}
	}
	go func() {
		if s.logger != nil {
			s.logger.Info("management server started | 管理服务已启动",
				log.Str("addr", "http://"+addr),
			)
		}
		if serveErr := s.httpSrv.Serve(listener); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			if s.logger != nil {
				s.logger.Error("management server stopped unexpectedly | 管理服务异常停止", log.Err(serveErr))
			}
		}
	}()
	return nil
}

// buildHandler wraps the base handler with management access control while
// leaving liveness and readiness probes exempt.
// It captures base separately; referring to the wrapped handler inside itself
// would recurse until the process overflows its stack.
// buildHandler 用管理面访问控制包装基础处理器，同时保持存活与就绪探针豁免。
// 它单独保存 base；在闭包内引用被包装的 handler 会自递归直到进程栈溢出。
func (s *Server) buildHandler(base http.Handler) http.Handler {
	controller := s.accessController()
	if controller == nil || !controller.Status().Enabled || !s.managementAccessEnabled() {
		return base
	}
	guarded := controller.Middleware(base)
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if isHealthPath(req.URL.Path) {
			base.ServeHTTP(w, req)
			return
		}
		guarded.ServeHTTP(w, req)
	})
}

// Shutdown gracefully stops the server.
// Shutdown 优雅停止服务。
func (s *Server) Shutdown(ctx context.Context) error {
	if s.httpSrv == nil {
		return nil
	}
	return s.httpSrv.Shutdown(ctx)
}

// managementAccessEnabled reports whether access control also guards the UI.
// managementAccessEnabled 报告访问控制是否同时保护管理界面。
func (s *Server) managementAccessEnabled() bool {
	return s.applyManagement
}

// registerAPIRoutes registers the versioned API handlers.
// registerAPIRoutes 注册版本化 API 处理器。
func (s *Server) registerAPIRoutes(g *router.Group) {
	g.GET("/rules", s.listRules)
	g.POST("/rules", s.createRule)
	g.GET("/rules/:id", s.getRule)
	g.PUT("/rules/:id", s.updateRule)
	g.DELETE("/rules/:id", s.deleteRule)
	g.PUT("/rules/:id/toggle", s.toggleRule)
	g.PUT("/rules/:id/tls", s.replaceCertificate)
	g.DELETE("/rules/:id/tls", s.clearCertificate)

	g.GET("/dashboard", s.dashboard)
	g.GET("/stats", s.globalStats)
	g.GET("/diagnostics", s.diagnostics)
	g.GET("/meta", s.meta)

	g.GET("/access/rules", s.listAccessRules)
	g.POST("/access/rules", s.createAccessRule)
	g.GET("/access/rules/:id", s.getAccessRule)
	g.PUT("/access/rules/:id", s.updateAccessRule)
	g.DELETE("/access/rules/:id", s.deleteAccessRule)
	g.GET("/access/status", s.accessStatus)

	if s.remote != nil {
		g.GET("/host-groups", s.listHostGroups)
		g.POST("/host-groups", s.createHostGroup)
		g.GET("/host-groups/:id", s.getHostGroup)
		g.PUT("/host-groups/:id", s.updateHostGroup)
		g.DELETE("/host-groups/:id", s.deleteHostGroup)
		g.GET("/hosts", s.listHosts)
		g.POST("/hosts", s.createHost)
		g.GET("/hosts/:id", s.getHost)
		g.PUT("/hosts/:id", s.updateHost)
		g.DELETE("/hosts/:id", s.deleteHost)
		g.DELETE("/hosts/:id/fingerprint", s.resetHostFingerprint)
		g.GET("/hosts/:id/rdp", s.hostRDPFile)
		g.GET("/hosts/:id/rdp-ws", s.remote.HandleRDP)
		g.GET("/hosts/:id/ssh", s.remote.HandleSSH)
		g.GET("/hosts/:id/vnc", s.remote.HandleVNC)
	}

	g.GET("/wsl/capability", s.wslCapability)
	g.GET("/wsl/distros", s.wslListDistros)
	g.GET("/wsl/ports/:distro", s.wslListPorts)
	g.POST("/wsl/import", s.wslImport)
}

// isHealthPath reports whether p is a liveness or readiness endpoint.
// isHealthPath 报告 p 是否为存活或就绪端点。
func isHealthPath(p string) bool {
	trimmed := strings.TrimSuffix(p, "/")
	return trimmed == "/healthz" || trimmed == "/readyz"
}

// buildAllowedHosts assembles accepted Host names from configuration and local interfaces.
// It prevents DNS rebinding from turning a browser request for an attacker domain
// into a same-origin request against a loopback management port.
// buildAllowedHosts 汇总配置与本机接口允许的 Host 名称。
// 它防止 DNS 重绑定把攻击者域名的浏览器请求变成针对回环管理端口的同源请求。
func buildAllowedHosts(cfg *config.WebConfig) map[string]struct{} {
	allowed := map[string]struct{}{
		"localhost": {},
		"127.0.0.1": {},
		"::1":       {},
	}
	add := func(raw string) {
		if normalized := normalizeHostName(raw); normalized != "" {
			allowed[normalized] = struct{}{}
		}
	}
	if cfg != nil {
		bind := normalizeHostName(cfg.Host)
		if bind != "0.0.0.0" && bind != "::" {
			add(bind)
		}
		for _, host := range cfg.AllowedHosts {
			add(host)
		}
	}
	if hostname, err := os.Hostname(); err == nil {
		add(hostname)
	}
	if interfaces, err := net.Interfaces(); err == nil {
		for _, iface := range interfaces {
			addresses, addrErr := iface.Addrs()
			if addrErr != nil {
				continue
			}
			for _, address := range addresses {
				raw := address.String()
				if index := strings.IndexByte(raw, '/'); index >= 0 {
					raw = raw[:index]
				}
				add(raw)
			}
		}
	}
	return allowed
}

// normalizeHostName lowercases a host and strips brackets, a zone, and a trailing dot.
// normalizeHostName 将主机名转为小写，并去除方括号、区域标识与末尾点。
func normalizeHostName(raw string) string {
	host := strings.ToLower(strings.TrimSpace(raw))
	if host == "" {
		return ""
	}
	if index := strings.LastIndexByte(host, '%'); index >= 0 {
		host = host[:index]
	}
	host = strings.Trim(host, "[]")
	host = strings.TrimSuffix(host, ".")
	return host
}

// requestHostName extracts the host name from a Host or Origin value.
// requestHostName 从 Host 或 Origin 值中提取主机名。
func requestHostName(raw string) string {
	host := strings.TrimSpace(raw)
	if host == "" {
		return ""
	}
	if parsed, _, err := net.SplitHostPort(host); err == nil {
		host = parsed
	}
	return normalizeHostName(host)
}

// hostGuard rejects DNS-rebinding Host headers, cross-origin writes, and
// cross-site browser requests before authentication or routing runs.
// hostGuard 在认证与路由前拒绝 DNS 重绑定 Host 头、跨源写请求与跨站浏览器请求。
func (s *Server) hostGuard(c *router.Ctx) {
	// Health probes are non-sensitive and must work with orchestrator-generated
	// Host headers (pod IP, service DNS, or proxy host).
	// 健康探针不含敏感信息，必须兼容编排系统生成的 Host 头（Pod IP、Service DNS 或代理主机）。
	if isHealthPath(c.Request.URL.Path) {
		c.Next()
		return
	}
	host := requestHostName(c.Request.Host)
	if host == "" {
		c.Abort()
		writeError(c, http.StatusMisdirectedRequest, CodeInvalidHost, "Host header is required | 缺少 Host 头", false)
		return
	}
	if _, ok := s.allowedHosts[host]; !ok {
		c.Abort()
		writeError(c, http.StatusMisdirectedRequest, CodeInvalidHost, "Host header is not allowed | Host 头不被允许", false)
		return
	}
	if origin := strings.TrimSpace(c.Request.Header.Get("Origin")); origin != "" {
		parsed, err := url.Parse(origin)
		if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || requestHostName(parsed.Host) != host {
			c.Abort()
			writeError(c, http.StatusForbidden, CodeForbidden, "cross-origin request is not allowed | 不允许跨源请求", false)
			return
		}
	}
	if site := strings.ToLower(strings.TrimSpace(c.Request.Header.Get("Sec-Fetch-Site"))); site != "" && site != "same-origin" && site != "none" {
		c.Abort()
		writeError(c, http.StatusForbidden, CodeForbidden, "cross-site request is not allowed | 不允许跨站请求", false)
		return
	}
	c.Next()
}

// secureOrLoopback reports whether a request is TLS-protected or comes from loopback.
// secureOrLoopback 报告请求是否受 TLS 保护或来自回环。
func secureOrLoopback(r *http.Request) bool {
	if r == nil {
		return false
	}
	if r.TLS != nil {
		return true
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	addr, err := netip.ParseAddr(strings.Trim(host, "[]"))
	return err == nil && addr.IsLoopback()
}

// requireSecureOrLoopback rejects private-key submission over plaintext LAN HTTP.
// requireSecureOrLoopback 拒绝通过明文局域网 HTTP 提交私钥。
func (s *Server) requireSecureOrLoopback(c *router.Ctx) bool {
	if secureOrLoopback(c.Request) {
		return true
	}
	c.Abort()
	writeError(c, http.StatusForbidden, CodeForbidden, "private keys require HTTPS or a loopback connection | 私钥只能通过 HTTPS 或本机回环提交", false)
	return false
}

// securityHeaders applies the security response header baseline.
// securityHeaders 应用安全响应头基线。
func (s *Server) securityHeaders(c *router.Ctx) {
	header := c.Writer.Header()
	header.Set("Content-Security-Policy", contentSecurityPolicy(c.Request))
	header.Set("X-Content-Type-Options", "nosniff")
	header.Set("X-Frame-Options", "DENY")
	header.Set("Referrer-Policy", "no-referrer")
	header.Set("Permissions-Policy", "camera=(), microphone=(), geolocation=(), payment=(), usb=(), serial=(), fullscreen=(self), clipboard-read=(self), clipboard-write=(self)")
	if c.Request.TLS != nil {
		header.Set("Strict-Transport-Security", "max-age=31536000; includeSubDomains")
	}
	if strings.HasPrefix(c.Path(), "/api/") {
		header.Set("Cache-Control", "no-store")
	}
	c.Next()
}

// contentSecurityPolicy returns the CSP for one path.
// Terminal and remote desktop clients (xterm.js / IronRDP / vnc-rs WASM) set
// dynamic style attributes and need wasm-unsafe-eval; only those pages relax style
// and WASM script policy. Inline JavaScript is never allowed.
// contentSecurityPolicy 返回指定路径的 CSP。
// 终端与远程桌面客户端（xterm.js / IronRDP / vnc-rs WASM）会设置动态 style 属性并需要
// wasm-unsafe-eval；仅这些页面放宽样式与 WASM 脚本策略，绝不允行内 JavaScript。
func contentSecurityPolicy(r *http.Request) string {
	path := ""
	host := ""
	if r != nil {
		path = r.URL.Path
		host = r.Host
	}
	base := "default-src 'self'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self' data: blob:; font-src 'self'; object-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'"
	trimmed := strings.TrimSuffix(path, "/")
	if strings.HasPrefix(trimmed, "/hosts/") && (strings.HasSuffix(trimmed, "/ssh") || strings.HasSuffix(trimmed, "/vnc") || strings.HasSuffix(trimmed, "/rdp")) {
		connect := "'self'"
		if host != "" {
			// Allow both schemes so TLS-terminating reverse proxies can use wss
			// even though the backend sees plain HTTP.
			// 同时允许两种 scheme，使终止 TLS 的反向代理在回源明文时仍可使用 wss。
			connect = "'self' ws://" + host + " wss://" + host
		}
		// IronRDP/vnc-rs are local WebAssembly modules; wasm-unsafe-eval is narrower
		// than unsafe-eval and does not allow JavaScript eval.
		// IronRDP/vnc-rs 是本地 WebAssembly 模块；wasm-unsafe-eval 比 unsafe-eval 更窄，不允许 JavaScript eval。
		return "default-src 'self'; script-src 'self' 'wasm-unsafe-eval'; style-src 'self'; style-src-elem 'self' 'unsafe-inline'; style-src-attr 'unsafe-inline'; connect-src " + connect + "; img-src 'self' data: blob:; font-src 'self'; object-src 'none'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'"
	}
	return base
}

// basicAuth enforces constant-time Basic Auth.
// basicAuth 执行常量时间 Basic Auth 校验。
func (s *Server) basicAuth(c *router.Ctx) {
	if c.Path() == "/healthz" || c.Path() == "/readyz" {
		c.Next()
		return
	}
	expectedUser := []byte(s.cfg.Username)
	expectedPassword := []byte(s.cfg.Password)
	username, password, ok := c.Request.BasicAuth()
	userOK := subtle.ConstantTimeCompare([]byte(username), expectedUser) == 1
	passwordOK := subtle.ConstantTimeCompare([]byte(password), expectedPassword) == 1
	if !ok || !userOK || !passwordOK {
		// Abort before writing: the router must never continue into a protected handler. |
		// 先中止再写响应：路由器绝不能继续进入受保护处理器。
		c.Abort()
		c.SetHeader("WWW-Authenticate", `Basic realm="`+basicAuthRealm+`", charset="UTF-8"`)
		writeError(c, http.StatusUnauthorized, CodeUnauthorized, "authentication required | 需要认证", false)
		return
	}
	c.Next()
}

// notFound writes a JSON 404 for API paths and a plain 404 elsewhere.
// notFound 对 API 路径写出 JSON 404，其它路径写出纯文本 404。
func (s *Server) notFound(c *router.Ctx) {
	if strings.HasPrefix(c.Path(), "/api") {
		writeError(c, http.StatusNotFound, CodeNotFound, "endpoint not found | 端点不存在", false)
		return
	}
	_ = c.String(http.StatusNotFound, "not found | 未找到")
}

// methodNotAllowed writes a JSON 405 for API paths.
// methodNotAllowed 对 API 路径写出 JSON 405。
func (s *Server) methodNotAllowed(c *router.Ctx) {
	writeError(c, http.StatusMethodNotAllowed, CodeInvalidArgument, "method not allowed | 方法不允许", false)
}

// staticContentType forces correct MIME types for embedded assets.
// staticContentType 为内嵌资源强制正确的 MIME 类型。
func staticContentType(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if contentType, ok := staticContentTypes[strings.ToLower(path.Ext(r.URL.Path))]; ok {
			w.Header().Set("Content-Type", contentType)
		}
		next.ServeHTTP(w, r)
	})
}

// healthz reports process liveness.
// healthz 报告进程存活。
func (s *Server) healthz(c *router.Ctx) {
	writeOK(c, http.StatusOK, map[string]string{"status": "ok"}, "")
}

// readyz reports dependency readiness.
// readyz 报告依赖就绪状态。
func (s *Server) readyz(c *router.Ctx) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), healthTimeout)
	defer cancel()
	if err := s.rules.Health(ctx); err != nil {
		writeError(c, http.StatusServiceUnavailable, CodeUnavailable, "storage is not ready | 存储未就绪", true)
		return
	}
	writeOK(c, http.StatusOK, map[string]string{"status": "ready"}, "")
}

// accessController returns the active access controller, if any.
// accessController 返回活动的访问控制器（如有）。
func (s *Server) accessController() *access.Controller {
	if s == nil || s.accessRules == nil {
		return nil
	}
	return s.accessRules.Controller()
}

// firewallRule maps a forwarding rule to a firewall rule.
// firewallRule 把转发规则映射为防火墙规则。
func firewallRule(rule *models.ForwardRule) firewall.Rule {
	return firewall.Rule{
		ID:       rule.ID,
		Name:     rule.Name,
		Protocol: rule.Protocol,
		Port:     rule.ListenPort,
	}
}

// itoa formats a port without fmt.Sprintf on the server start path.
// itoa 在服务启动路径上不使用 fmt.Sprintf 格式化端口。
func itoa(value int) string {
	if value == 0 {
		return "0"
	}
	var buffer [8]byte
	position := len(buffer)
	for value > 0 {
		position--
		buffer[position] = byte('0' + value%10)
		value /= 10
	}
	return string(buffer[position:])
}
