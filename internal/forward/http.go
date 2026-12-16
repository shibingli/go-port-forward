package forward

import (
	"context"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/shibingli/ydx/client"
	"github.com/shibingli/ydx/errs"
	"github.com/shibingli/ydx/log"
	"github.com/shibingli/ydx/waf"

	"github.com/shibingli/go-port-forward/internal/access"
	"github.com/shibingli/go-port-forward/internal/models"
)

const (
	// sseHeartbeatInterval keeps proxies from idling out silent SSE streams. | sseHeartbeatInterval 防止代理因 SSE 静默而断开。
	sseHeartbeatInterval = 15 * time.Second
	// sseIdleTimeout bounds a completely silent SSE upstream. | sseIdleTimeout 限制完全静默的 SSE 上游。
	sseIdleTimeout = 5 * time.Minute
)

// defaultWAFDirectives is the baseline used when a rule enables WAF without custom rules.
// defaultWAFDirectives 是规则启用 WAF 但未提供自定义规则时使用的基线。
var defaultWAFDirectives = []string{
	`SecRuleEngine On`,
	`SecRule REQUEST_URI "@detectSQLi" "id:100001,phase:1,deny,status:403,msg:'SQL injection detected',t:urlDecodeUni"`,
	`SecRule REQUEST_URI "@detectXSS" "id:100002,phase:1,deny,status:403,msg:'XSS detected',t:urlDecodeUni"`,
	`SecRule REQUEST_URI "@rx (?i)\.\./|/etc/passwd" "id:100003,phase:1,deny,status:403,msg:'path traversal detected'"`,
}

// httpForwardConfig is the HTTP/HTTPS forwarder tuning policy.
// httpForwardConfig 是 HTTP/HTTPS 转发器调优策略。
type httpForwardConfig struct {
	// logger receives proxy and WAF events. | logger 接收代理与 WAF 事件。
	logger *log.Logger
	// access evaluates external access rules before proxying. | access 在代理前求值外部访问规则。
	access *access.Controller
	// timeout bounds non-SSE upstream bodies. | timeout 限制非 SSE 上游正文。
	timeout time.Duration
	// maxBodyBytes caps forwarded bodies; 0 means unlimited. | maxBodyBytes 限制转发正文；0 表示不限制。
	maxBodyBytes int64
	// flushInterval throttles intermediate response flushes. | flushInterval 限制中间响应刷新。
	flushInterval time.Duration
	// acmeBaseDir resolves relative ACME cache directories. | acmeBaseDir 解析相对 ACME 缓存目录。
	acmeBaseDir string
	// secretKeyFile seals the ACME cache with SM4-GCM. | secretKeyFile 用 SM4-GCM 密封 ACME 缓存。
	secretKeyFile string
	// maxConns caps concurrent HTTP requests for one rule. | maxConns 限制单规则并发 HTTP 请求数。
	maxConns int
	// globalLimiter caps concurrent requests across all rules. | globalLimiter 限制所有规则的并发请求总数。
	globalLimiter *concurrencyLimiter
	// group selects among multiple backends; nil keeps single-target mode. | group 在多后端间选择；nil 保持单目标模式。
	group *backendGroup
}

// httpBackend is one proxied backend engine.
// httpBackend 是一个已构建代理引擎的后端。
type httpBackend struct {
	// entry is the runtime backend state. | entry 是运行期后端状态。
	entry *backendEntry
	// engine proxies requests to the backend. | engine 把请求代理到后端。
	engine *client.Client
	// handler serves one request through the engine. | handler 通过引擎服务单个请求。
	handler http.Handler
}

// HTTPForwarder terminates HTTP or HTTPS and proxies through ydx/client.
// It does not persist rules or own the manager lifecycle.
// HTTPForwarder 终止 HTTP 或 HTTPS，并通过 ydx/client 代理。
// 它不持久化规则，也不拥有管理器生命周期。
type HTTPForwarder struct {
	// rule is an immutable copy of the forwarding rule. | rule 是转发规则的不可变副本。
	rule models.ForwardRule
	// cfg is the tuning policy. | cfg 是调优策略。
	cfg httpForwardConfig
	// client is the ydx/client reverse-proxy engine. | client 是 ydx/client 反向代理引擎。
	client *client.Client
	// backends lists per-backend engines for group rules. | backends 列出群组规则的逐后端引擎。
	backends []*httpBackend
	// backendHandlers maps entries to proxy handlers. | backendHandlers 把条目映射到代理处理器。
	backendHandlers map[*backendEntry]http.Handler
	// group selects group backends. | group 选择群组后端。
	group *backendGroup
	// engine is the optional per-rule WAF engine. | engine 是可选按规则 WAF 引擎。
	engine *waf.WAF
	// server is the HTTP server. | server 是 HTTP 服务。
	server *http.Server
	// certManager serves and hot-swaps the TLS certificate. | certManager 提供并热替换 TLS 证书。
	certManager *certificateManager
	// listener is the bound listener. | listener 是已绑定监听器。
	listener net.Listener
	// done closes when Serve returns. | done 在 Serve 返回时关闭。
	done chan struct{}
	// stopOnce makes Stop idempotent. | stopOnce 使 Stop 幂等。
	stopOnce sync.Once
	// started reports whether Start succeeded. | started 表示 Start 是否成功。
	started bool
	// sem caps concurrent requests for one rule. | sem 限制单规则并发请求数。
	sem *concurrencyLimiter
	// stats holds lock-free counters. | stats 持有无锁计数器。
	stats forwardStats
	// writerPool reuses response writer wrappers on the request hot path. | writerPool 在请求热路径复用响应写入包装器。
	writerPool sync.Pool
	// handlersMu guards closing and backend handler lookup. | handlersMu 保护 closing 与后端处理器查找。
	handlersMu sync.RWMutex
	// handlersWG tracks in-flight HTTP handlers. | handlersWG 跟踪在途 HTTP 处理器。
	handlersWG sync.WaitGroup
	// closing rejects new handlers during shutdown. | closing 在关闭期间拒绝新处理器。
	closing bool
	// hijackedMu guards hijacked. | hijackedMu 保护 hijacked。
	hijackedMu sync.Mutex
	// hijacked tracks WebSocket connections for forced shutdown. | hijacked 跟踪 WebSocket 连接以便强制关闭。
	hijacked map[net.Conn]struct{}
}

// newHTTPForwarder builds an HTTP forwarder for rule.
// newHTTPForwarder 为 rule 构建 HTTP 转发器。
func newHTTPForwarder(rule *models.ForwardRule, cfg httpForwardConfig) *HTTPForwarder {
	if cfg.maxConns <= 0 {
		cfg.maxConns = 4096
	}
	forwarder := &HTTPForwarder{
		rule:  *rule,
		cfg:   cfg,
		group: cfg.group,
		done:  make(chan struct{}),
		sem:   newConcurrencyLimiter(cfg.maxConns),
	}
	forwarder.writerPool.New = func() any { return &countingResponseWriter{} }
	return forwarder
}

// Start builds the proxy, optional WAF, binds the listener, and serves.
// Start 构建代理与可选 WAF、绑定监听器并开始服务。
// newForwardTransport builds the upstream HTTP transport for forwarded requests.
// newForwardTransport 构建转发请求使用的上游 HTTP 传输。
func newForwardTransport(maxConns int) *http.Transport {
	perHost := maxConns
	if perHost < 64 {
		perHost = 64
	}
	if perHost > 128 {
		perHost = 128
	}
	return &http.Transport{
		Proxy:                 http.ProxyFromEnvironment,
		DialContext:           (&net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}).DialContext,
		ForceAttemptHTTP2:     true,
		MaxIdleConns:          perHost * 2,
		MaxIdleConnsPerHost:   perHost,
		IdleConnTimeout:       90 * time.Second,
		TLSHandshakeTimeout:   10 * time.Second,
		ExpectContinueTimeout: time.Second,
	}
}

func (f *HTTPForwarder) Start() error {
	scheme := f.rule.TargetScheme
	if scheme == "" {
		scheme = string(models.ProtocolHTTP)
	}
	baseOptions := []client.Option{
		client.WithLogger(f.cfg.logger),
		// A reverse proxy must never share cookies between downstream clients. | 反向代理绝不能在客户端之间共享 Cookie。
		client.WithoutCookieJar(),
	}
	if f.rule.UpstreamRootCAFile == "" && f.rule.UpstreamServerName == "" {
		// Keep more upstream connections warm than ydx/client's conservative default;
		// this avoids reconnect churn when a rule allows many concurrent requests.
		// 保留比 ydx/client 默认更多的上游热连接，避免高并发规则反复重连。
		baseOptions = append(baseOptions, client.WithTransport(newForwardTransport(f.cfg.maxConns)))
	}
	if f.rule.UpstreamRootCAFile != "" || f.rule.UpstreamServerName != "" {
		tlsConfig := client.TLSConfig{}
		if f.rule.UpstreamRootCAFile != "" {
			tlsConfig.RootCAFiles = []string{resolveFilePath(f.cfg.acmeBaseDir, f.rule.UpstreamRootCAFile)}
		}
		if f.rule.UpstreamServerName != "" {
			tlsConfig.ServerName = f.rule.UpstreamServerName
		}
		baseOptions = append(baseOptions, client.WithTLS(tlsConfig))
	}
	forwardOptions := []client.ForwardOption{
		client.WithForwardPreserveHost(f.rule.PreserveHost),
		client.WithForwardAddForwardedFor(f.rule.HeaderForwardingEnabled()),
		client.WithForwardBodyTimeout(f.cfg.timeout),
		client.WithForwardFlushInterval(f.cfg.flushInterval),
		client.WithForwardSSEHeartbeat(sseHeartbeatInterval),
		client.WithForwardSSEIdleTimeout(sseIdleTimeout),
	}
	if f.cfg.maxBodyBytes > 0 {
		forwardOptions = append(forwardOptions, client.WithForwardMaxBodyBytes(f.cfg.maxBodyBytes))
	}
	buildProxy := func(target string) (*client.Client, http.Handler, error) {
		options := make([]client.Option, 0, len(baseOptions)+1)
		options = append(options, client.WithHosts(target))
		options = append(options, baseOptions...)
		engine, err := client.New(options...)
		if err != nil {
			return nil, nil, errs.WrapDetail(err, ErrStart, "create HTTP client for %s | 为 %s 创建 HTTP 客户端失败", target, target)
		}
		return engine, engine.Handler(forwardOptions...), nil
	}

	var proxyHandler http.Handler
	if f.group != nil {
		f.group = f.cfg.group
		f.hijacked = make(map[net.Conn]struct{})
		f.backendHandlers = make(map[*backendEntry]http.Handler, len(f.group.entries))
		for _, entry := range f.group.entries {
			if !entry.model.Enabled {
				continue
			}
			target := scheme + "://" + net.JoinHostPort(entry.model.Address, strconv.Itoa(entry.model.Port))
			engine, handler, err := buildProxy(target)
			if err != nil {
				f.closeEngines()
				return err
			}
			f.backends = append(f.backends, &httpBackend{entry: entry, engine: engine, handler: handler})
			f.backendHandlers[entry] = handler
		}
		if len(f.backends) == 0 {
			f.closeEngines()
			return errs.Detail(ErrStart, "group %s has no enabled backends | 群组 %s 没有启用后端", f.rule.ID, f.rule.ID)
		}
		proxyHandler = http.HandlerFunc(f.serveBackend)
	} else {
		target := scheme + "://" + net.JoinHostPort(f.rule.TargetAddr, strconv.Itoa(f.rule.TargetPort))
		engine, handler, err := buildProxy(target)
		if err != nil {
			return err
		}
		f.client = engine
		f.hijacked = make(map[net.Conn]struct{})
		proxyHandler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if rejectL7Protocol(w, r, &f.rule) {
				return
			}
			if isWebSocketUpgrade(r) {
				f.proxyWebSocket(w, r, nil)
				return
			}
			handler.ServeHTTP(w, r)
		})
	}
	// Drop client-supplied forwarding metadata before the upstream hop. ydx/client
	// appends the real peer address and overwrites proto/host, but X-Real-IP would
	// otherwise pass through and let clients spoof their source address upstream.
	// 在上游跳转前移除客户端提供的转发元数据。ydx/client 会追加真实对端地址并覆盖
	// proto/host，但 X-Real-IP 否则会原样透传，客户端可借此伪造上游看到的来源地址。
	var handler http.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		sanitizeForwardRequestHeaders(r, isWebSocketUpgrade(r))
		delete(r.Header, "X-Forwarded-For")
		delete(r.Header, "X-Real-IP")
		if !f.rule.HeaderForwardingEnabled() {
			delete(r.Header, "Forwarded")
			delete(r.Header, "X-Forwarded-Host")
			delete(r.Header, "X-Forwarded-Proto")
			delete(r.Header, "X-Forwarded-Port")
		}
		if f.cfg.maxBodyBytes > 0 {
			if r.ContentLength > f.cfg.maxBodyBytes {
				http.Error(w, "request body too large | 请求体过大", http.StatusRequestEntityTooLarge)
				return
			}
			if r.Body != nil {
				// Cap chunked bodies too; ydx/client's MaxBodyBytes covers responses only.
				// 同时限制分块请求体；ydx/client 的 MaxBodyBytes 只覆盖响应。
				r.Body = http.MaxBytesReader(w, r.Body, f.cfg.maxBodyBytes)
			}
		}
		proxyHandler.ServeHTTP(w, r)
	})
	if f.cfg.access != nil {
		handler = f.cfg.access.Middleware(handler)
	}
	if f.rule.WAFEnabled && f.rule.WAFMode != models.WAFModeOff {
		wafHandler, wafErr := f.buildWAF()
		if wafErr != nil {
			f.closeEngines()
			return wafErr
		}
		f.engine = wafHandler
		handler = wafHandler.HTTPMiddleware(handler)
	}
	handler = f.wrapStats(handler)

	listenAddr := net.JoinHostPort(f.rule.ListenAddr, strconv.Itoa(f.rule.ListenPort))
	listener, err := net.Listen("tcp", listenAddr)
	if err != nil {
		f.closeEngines()
		if f.engine != nil {
			_ = f.engine.Close()
		}
		return errs.WrapDetail(err, ErrStart, "HTTP listen %s | HTTP 监听 %s 失败", listenAddr, listenAddr)
	}
	if models.NormalizeProtocol(f.rule.Protocol) == models.ProtocolHTTPS {
		certManager, certErr := newCertificateManager(&f.rule, f.cfg.acmeBaseDir, f.cfg.secretKeyFile, f.cfg.logger)
		if certErr != nil {
			_ = listener.Close()
			f.closeEngines()
			if f.engine != nil {
				_ = f.engine.Close()
			}
			return errs.Wrap(certErr, ErrStart)
		}
		f.certManager = certManager
		listener = tls.NewListener(listener, certManager.TLSConfig())
	}
	f.listener = listener
	f.server = &http.Server{
		Handler:           handler,
		ReadTimeout:       5 * time.Minute,
		ReadHeaderTimeout: 15 * time.Second,
		IdleTimeout:       90 * time.Second,
		MaxHeaderBytes:    1 << 20,
	}
	f.started = true
	go func() {
		defer close(f.done)
		if serveErr := f.server.Serve(listener); serveErr != nil && !errors.Is(serveErr, http.ErrServerClosed) {
			if f.cfg.logger != nil {
				f.cfg.logger.Error("HTTP forwarder stopped unexpectedly | HTTP 转发器异常停止",
					log.Str("rule_id", f.rule.ID),
					log.Err(serveErr),
				)
			}
		}
	}()
	if f.cfg.logger != nil {
		f.cfg.logger.Info("HTTP forwarder started | HTTP 转发器已启动",
			log.Str("rule_id", f.rule.ID),
			log.Str("listen", listenAddr),
			log.Int("backends", len(f.backends)),
			log.Bool("group", f.group != nil),
			log.Bool("waf", f.engine != nil),
		)
	}
	return nil
}

// buildWAF creates the per-rule WAF engine.
// buildWAF 创建按规则 WAF 引擎。
func (f *HTTPForwarder) buildWAF() (*waf.WAF, error) {
	directives := f.rule.WAFDirectives
	if len(directives) == 0 && len(f.rule.WAFRuleFiles) == 0 {
		directives = append([]string(nil), defaultWAFDirectives...)
	}
	mode := waf.ModeBlock
	switch f.rule.WAFMode {
	case models.WAFModeDetect:
		mode = waf.ModeDetection
	case models.WAFModeBlock, "":
		mode = waf.ModeBlock
	}
	exclude := func(r *http.Request) bool {
		for _, prefix := range f.rule.WAFExcludePaths {
			if strings.HasPrefix(r.URL.Path, prefix) {
				return true
			}
		}
		return false
	}
	engine, err := waf.New(waf.Options{
		Logger:             f.cfg.logger,
		RuleFiles:          f.rule.WAFRuleFiles,
		Directives:         directives,
		Mode:               mode,
		RequestBodyLimit:   f.rule.WAFRequestBodyLimit,
		ResponseBodyAccess: f.rule.WAFResponseBodyAccess,
		Exclude:            exclude,
	})
	if err != nil {
		return nil, errs.WrapDetail(err, ErrStart, "build WAF for rule %s | 为规则 %s 构建 WAF 失败", f.rule.ID, f.rule.ID)
	}
	return engine, nil
}

// ReplaceCertificate installs a temporary PEM certificate on a live listener.
// ReplaceCertificate 在活动监听器上安装临时 PEM 证书。
func (f *HTTPForwarder) ReplaceCertificate(certPEM, keyPEM string) error {
	if f == nil || f.certManager == nil {
		return errs.Detail(ErrCertificate, "listener is not HTTPS | 监听器不是 HTTPS")
	}
	return f.certManager.ReplaceTemporary(certPEM, keyPEM)
}

// ClearCertificate removes a temporary certificate override.
// ClearCertificate 移除临时证书覆盖。
func (f *HTTPForwarder) ClearCertificate() {
	if f == nil || f.certManager == nil {
		return
	}
	f.certManager.ClearTemporary()
}

// TLSState returns the live certificate source and expiry.
// TLSState 返回实时证书来源与到期时间。
func (f *HTTPForwarder) TLSState() (string, time.Time) {
	if f == nil || f.certManager == nil {
		return "", time.Time{}
	}
	return f.certManager.State()
}

// Stop gracefully shuts down the HTTP server and releases proxy resources.
// Stop 优雅关闭 HTTP 服务并释放代理资源。
func (f *HTTPForwarder) Stop() {
	f.stopOnce.Do(func() {
		if f.server != nil {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
			if err := f.server.Shutdown(ctx); err != nil {
				_ = f.server.Close()
			}
			cancel()
		}
		if f.listener != nil {
			_ = f.listener.Close()
		}
	})
	if !f.started {
		return
	}
	<-f.done
	f.closeHijacked()
	f.closeEngines()
}

// requestClientIP parses the direct peer address from an HTTP request.
// requestClientIP 从 HTTP 请求解析直接对端地址。
func requestClientIP(r *http.Request) netip.Addr {
	if r == nil {
		return netip.Addr{}
	}
	if peer, ok := r.Context().Value(peerIPKey{}).(netip.Addr); ok && peer.IsValid() {
		return peer
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	addr, err := netip.ParseAddr(host)
	if err != nil {
		return netip.Addr{}
	}
	return addr.Unmap()
}

// closeEngines closes every per-backend and single-target engine.
// closeEngines 关闭所有逐后端与单目标引擎。
func (f *HTTPForwarder) closeEngines() {
	f.handlersMu.Lock()
	if f.closing {
		f.handlersMu.Unlock()
		return
	}
	f.closing = true
	f.handlersMu.Unlock()

	done := make(chan struct{})
	go func() {
		f.handlersWG.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		// Do not close engines under a live handler; leave them for process exit.
		// 不在仍有处理器运行时关闭引擎；交给进程退出回收。
		if f.cfg.logger != nil {
			f.cfg.logger.Warn("HTTP handlers did not drain before engine close | HTTP 处理器未在关闭引擎前排空",
				log.Str("rule_id", f.rule.ID),
			)
		}
		return
	}

	f.handlersMu.Lock()
	defer f.handlersMu.Unlock()
	for _, backend := range f.backends {
		if backend != nil && backend.engine != nil {
			_ = backend.engine.Close()
		}
	}
	f.backends = nil
	f.backendHandlers = nil
	if f.client != nil {
		_ = f.client.Close()
		f.client = nil
	}
	if f.engine != nil {
		_ = f.engine.Close()
		f.engine = nil
	}
}

// serveBackend selects a healthy backend for one HTTP request.
// serveBackend 为一个 HTTP 请求选择健康后端。
func (f *HTTPForwarder) serveBackend(w http.ResponseWriter, r *http.Request) {
	if rejectL7Protocol(w, r, &f.rule) {
		return
	}
	clientIP := requestClientIP(r)
	if f.cfg.access != nil {
		clientIP = f.cfg.access.ClientIP(r)
	}

	f.handlersMu.RLock()
	if f.closing {
		f.handlersMu.RUnlock()
		http.Error(w, "service is shutting down | 服务正在关闭", http.StatusServiceUnavailable)
		return
	}
	entry, err := f.group.selectBackend(clientIP, r)
	if err != nil {
		f.handlersMu.RUnlock()
		f.stats.rejected.Add(1)
		http.Error(w, "no healthy backend | 没有可用后端", http.StatusServiceUnavailable)
		return
	}
	handler := f.backendHandlers[entry]
	f.handlersWG.Add(1)
	f.handlersMu.RUnlock()
	defer f.handlersWG.Done()
	defer f.group.release(entry)
	if isWebSocketUpgrade(r) {
		f.proxyWebSocket(w, r, entry)
		return
	}
	if handler == nil {
		http.Error(w, "backend is unavailable | 后端不可用", http.StatusServiceUnavailable)
		return
	}
	handler.ServeHTTP(w, r)
}

// wrapStats counts requests, active requests, request body, and response bytes.
// wrapStats 统计请求、活动请求、请求体与响应字节。
func (f *HTTPForwarder) wrapStats(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if f.cfg.globalLimiter != nil && !f.cfg.globalLimiter.tryAcquire() {
			f.stats.rejected.Add(1)
			http.Error(w, "too many requests | 请求过多", http.StatusServiceUnavailable)
			return
		}
		if !f.sem.tryAcquire() {
			if f.cfg.globalLimiter != nil {
				f.cfg.globalLimiter.release()
			}
			f.stats.rejected.Add(1)
			http.Error(w, "too many requests | 请求过多", http.StatusServiceUnavailable)
			return
		}
		f.stats.active.Add(1)
		f.stats.total.Add(1)
		if r.Body != nil && r.Body != http.NoBody {
			r.Body = &countingReadCloser{ReadCloser: r.Body, counter: &f.stats.bytesIn}
		}
		writer := f.writerPool.Get().(*countingResponseWriter)
		writer.ResponseWriter = w
		writer.counter = &f.stats.bytesOut
		defer func() {
			f.stats.active.Add(-1)
			f.sem.release()
			if f.cfg.globalLimiter != nil {
				f.cfg.globalLimiter.release()
			}
			writer.ResponseWriter = nil
			writer.counter = nil
			f.writerPool.Put(writer)
		}()
		next.ServeHTTP(writer, r)
	})
}

// countingReadCloser counts bytes read from a request body.
// countingReadCloser 统计请求体读取字节。
// peerIPKey stores the parsed peer address in the connection context.
// peerIPKey 在连接上下文中保存已解析的对端地址。
type peerIPKey struct{}

// countingReadCloser counts bytes read from a request body.
// countingReadCloser 统计请求体读取字节。
type countingReadCloser struct {
	// ReadCloser is the wrapped body. | ReadCloser 是被包装的正文。
	io.ReadCloser
	// counter accumulates read bytes. | counter 累计读取字节。
	counter *atomic.Int64
}

// Read implements io.Reader.
// Read 实现 io.Reader。
func (c *countingReadCloser) Read(p []byte) (int, error) {
	n, err := c.ReadCloser.Read(p)
	if n > 0 {
		c.counter.Add(int64(n))
	}
	return n, err
}

// countingResponseWriter counts response bytes and preserves Flush/Unwrap.
// countingResponseWriter 统计响应字节并保留 Flush/Unwrap。
type countingResponseWriter struct {
	// ResponseWriter is the wrapped writer. | ResponseWriter 是被包装的写入器。
	http.ResponseWriter
	// counter accumulates written bytes. | counter 累计写出字节。
	counter *atomic.Int64
}

// Write implements http.ResponseWriter.
// Write 实现 http.ResponseWriter。
func (c *countingResponseWriter) Write(p []byte) (int, error) {
	n, err := c.ResponseWriter.Write(p)
	if n > 0 {
		c.counter.Add(int64(n))
	}
	return n, err
}

// Flush implements http.Flusher for SSE proxying.
// Flush 为 SSE 代理实现 http.Flusher。
func (c *countingResponseWriter) Flush() {
	_ = http.NewResponseController(c.ResponseWriter).Flush()
}

// Unwrap exposes the underlying writer to http.ResponseController.
// Unwrap 向 http.ResponseController 暴露底层写入器。
func (c *countingResponseWriter) Unwrap() http.ResponseWriter { return c.ResponseWriter }

// statsSnapshot returns the HTTP forwarder counters.
// statsSnapshot 返回 HTTP 转发器计数器。
func (f *HTTPForwarder) statsSnapshot() (bytesIn, bytesOut, active, total, rejected, dropped int64) {
	return f.stats.sample()
}
