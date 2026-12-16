package forward

import (
	"bufio"
	"context"
	"crypto/tls"
	"crypto/x509"
	"io"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/shibingli/ydx/errs"
	"github.com/shibingli/ydx/log"

	"github.com/shibingli/go-port-forward/internal/models"
)

// isWebSocketUpgrade reports whether r is a WebSocket upgrade request.
// isWebSocketUpgrade 报告 r 是否为 WebSocket 升级请求。
func isWebSocketUpgrade(r *http.Request) bool {
	if r == nil {
		return false
	}
	upgrade := firstHeaderValue(r.Header, "Upgrade")
	if !strings.EqualFold(strings.TrimSpace(upgrade), "websocket") {
		return false
	}
	for _, value := range r.Header["Connection"] {
		if headerContainsToken(value, "upgrade") {
			return true
		}
	}
	return false
}

// firstHeaderValue returns the first canonical header value without allocating.
// firstHeaderValue 无分配地返回首个规范头值。
func firstHeaderValue(header http.Header, key string) string {
	values := header[key]
	if len(values) == 0 {
		return ""
	}
	return values[0]
}

// hopByHopHeaders are removed before forwarding unless a WebSocket upgrade
// needs its Connection/Upgrade pair.
// hopByHopHeaders 在转发前移除；WebSocket 升级需要保留 Connection/Upgrade 对。
var hopByHopHeaders = []string{
	"Connection", "Keep-Alive", "Proxy-Authenticate", "Proxy-Authorization",
	"Te", "Trailer", "Transfer-Encoding", "Upgrade", "Proxy-Connection",
}

// sanitizeForwardRequestHeaders removes hop-by-hop and client-supplied proxy
// metadata while preserving end-to-end and custom headers.
// sanitizeForwardRequestHeaders 移除逐跳与客户端提供的代理元数据，保留端到端与自定义头。
func sanitizeForwardRequestHeaders(r *http.Request, websocketUpgrade bool) {
	if r == nil {
		return
	}
	for _, value := range r.Header["Connection"] {
		for _, token := range strings.Split(value, ",") {
			token = strings.TrimSpace(token)
			if token == "" {
				continue
			}
			if websocketUpgrade && (strings.EqualFold(token, "upgrade") || strings.EqualFold(token, "keep-alive")) {
				continue
			}
			// Connection tokens are rare and case-insensitive; Del canonicalizes them.
			// Connection 中的 token 很少且大小写不敏感，Del 负责规范化。
			r.Header.Del(token)
		}
	}
	delete(r.Header, "Proxy-Connection")
	if websocketUpgrade {
		// Preserve Connection/Upgrade and Sec-WebSocket-* for the upstream handshake.
		// 保留 Connection/Upgrade 与 Sec-WebSocket-* 供上游握手使用。
		delete(r.Header, "Proxy-Authorization")
		return
	}
	for _, header := range hopByHopHeaders {
		delete(r.Header, header)
	}
}

// isSSERequest reports whether the client asks for text/event-stream.
// isSSERequest 报告客户端是否请求 text/event-stream。
func isSSERequest(r *http.Request) bool {
	if r == nil {
		return false
	}
	for _, value := range r.Header["Accept"] {
		if headerContainsToken(value, "text/event-stream") {
			return true
		}
	}
	return false
}

// rejectL7Protocol rejects disabled WebSocket or SSE features before proxying.
// rejectL7Protocol 在代理前拒绝已禁用的 WebSocket 或 SSE 功能。
func rejectL7Protocol(w http.ResponseWriter, r *http.Request, rule *models.ForwardRule) bool {
	if isWebSocketUpgrade(r) && !rule.WebSocketsAllowed() {
		http.Error(w, "WebSocket forwarding is disabled | WebSocket 转发已禁用", http.StatusUpgradeRequired)
		return true
	}
	if isSSERequest(r) && !rule.SSEAllowed() {
		http.Error(w, "SSE forwarding is disabled | SSE 转发已禁用", http.StatusNotAcceptable)
		return true
	}
	return false
}

// headerContainsToken reports whether a comma-separated header contains token.
// headerContainsToken 报告逗号分隔头是否包含 token。
func headerContainsToken(value, token string) bool {
	for value != "" {
		part := value
		if index := strings.IndexByte(value, ','); index >= 0 {
			part = value[:index]
			value = value[index+1:]
		} else {
			value = ""
		}
		if strings.EqualFold(strings.TrimSpace(part), token) {
			return true
		}
	}
	return false
}

// countingReader counts bytes copied from a raw WebSocket stream.
// countingReader 统计原始 WebSocket 流复制字节。
type countingReader struct {
	reader  io.Reader
	counter *atomic.Int64
}

// Read implements io.Reader.
// Read 实现 io.Reader。
func (r *countingReader) Read(p []byte) (int, error) {
	n, err := r.reader.Read(p)
	if n > 0 && r.counter != nil {
		r.counter.Add(int64(n))
	}
	return n, err
}

// proxyWebSocket bridges a WebSocket upgrade to a selected backend over raw TCP/TLS.
// The HTTP upgrade is forwarded unchanged so Sec-WebSocket-* headers and
// subprotocols remain intact; this is not an HTTP reverse-proxy request.
// proxyWebSocket 把 WebSocket 升级通过原始 TCP/TLS 桥接到所选后端。
// 升级请求原样转发，保留 Sec-WebSocket-* 头与子协议；这不是普通 HTTP 反代请求。
func (f *HTTPForwarder) proxyWebSocket(w http.ResponseWriter, r *http.Request, entry *backendEntry) {
	f.handlersMu.RLock()
	if f.closing {
		f.handlersMu.RUnlock()
		http.Error(w, "service is shutting down | 服务正在关闭", http.StatusServiceUnavailable)
		return
	}
	f.handlersMu.RUnlock()

	address := f.rule.TargetAddr
	port := f.rule.TargetPort
	scheme := strings.ToLower(strings.TrimSpace(f.rule.TargetScheme))
	if entry != nil {
		address = entry.model.Address
		port = entry.model.Port
	}
	if scheme == "" {
		scheme = string(models.ProtocolHTTP)
	}
	target := net.JoinHostPort(address, strconv.Itoa(port))

	controller := http.NewResponseController(w)
	downstream, buffered, err := controller.Hijack()
	if err != nil {
		http.Error(w, "WebSocket upgrade is not supported | 不支持 WebSocket 升级", http.StatusInternalServerError)
		return
	}
	f.trackHijacked(downstream)
	defer f.untrackHijacked(downstream)

	dialCtx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	upstream, err := f.dialWebSocketUpstream(dialCtx, target, scheme)
	if err != nil {
		_ = downstream.Close()
		if f.cfg.logger != nil {
			f.cfg.logger.Warn("WebSocket upstream dial failed | WebSocket 上游拨号失败",
				log.Str("rule_id", f.rule.ID), log.Str("target", target), log.Err(err))
		}
		return
	}
	f.trackHijacked(upstream)
	defer f.untrackHijacked(upstream)
	defer func() { _ = upstream.Close() }()
	defer func() { _ = downstream.Close() }()

	request := r.Clone(r.Context())
	request.RequestURI = ""
	request.URL.Scheme = ""
	request.URL.Host = ""
	request.Body = nil
	request.ContentLength = 0
	request.TransferEncoding = nil
	request.Header.Del("Proxy-Connection")
	if !f.rule.PreserveHost || request.Host == "" {
		request.Host = target
	}
	if f.rule.HeaderForwardingEnabled() {
		if clientIP := requestClientIP(r); clientIP.IsValid() && request.Header.Get("X-Forwarded-For") == "" {
			request.Header.Set("X-Forwarded-For", clientIP.String())
		}
	} else {
		request.Header.Del("X-Forwarded-For")
		request.Header.Del("X-Real-IP")
		request.Header.Del("Forwarded")
	}
	_ = upstream.SetWriteDeadline(time.Now().Add(10 * time.Second))
	if err := request.Write(upstream); err != nil {
		return
	}
	upstreamReader := bufio.NewReader(upstream)
	response, err := http.ReadResponse(upstreamReader, request)
	if err != nil {
		return
	}
	_ = upstream.SetWriteDeadline(time.Time{})
	_ = upstream.SetReadDeadline(time.Time{})
	_ = response.Write(downstream)
	if response.StatusCode != http.StatusSwitchingProtocols {
		return
	}
	_ = downstream.SetDeadline(time.Time{})

	done := make(chan struct{}, 2)
	go func() {
		_, _ = io.Copy(upstream, &countingReader{reader: buffered.Reader, counter: &f.stats.bytesIn})
		closeWrite(upstream)
		done <- struct{}{}
	}()
	go func() {
		_, _ = io.Copy(downstream, &countingReader{reader: upstreamReader, counter: &f.stats.bytesOut})
		closeWrite(downstream)
		done <- struct{}{}
	}()
	<-done
	_ = downstream.Close()
	_ = upstream.Close()
	<-done
}

// dialWebSocketUpstream dials a raw WebSocket target, using TLS for HTTPS rules.
// dialWebSocketUpstream 拨号原始 WebSocket 目标；HTTPS 规则使用 TLS。
func (f *HTTPForwarder) dialWebSocketUpstream(ctx context.Context, target, scheme string) (net.Conn, error) {
	dialer := &net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}
	raw, err := dialer.DialContext(ctx, "tcp", target)
	if err != nil {
		return nil, err
	}
	if scheme != string(models.ProtocolHTTPS) {
		return raw, nil
	}
	tlsConfig := &tls.Config{MinVersion: tls.VersionTLS12}
	if f.rule.UpstreamServerName != "" {
		tlsConfig.ServerName = f.rule.UpstreamServerName
	}
	if f.rule.UpstreamRootCAFile != "" {
		pool, poolErr := loadRootCAs(resolveFilePath(f.cfg.acmeBaseDir, f.rule.UpstreamRootCAFile))
		if poolErr != nil {
			_ = raw.Close()
			return nil, poolErr
		}
		tlsConfig.RootCAs = pool
	}
	secured := tls.Client(raw, tlsConfig)
	if err := secured.HandshakeContext(ctx); err != nil {
		_ = raw.Close()
		return nil, errs.WrapDetail(err, ErrStart, "WebSocket TLS handshake %s | WebSocket TLS 握手 %s 失败", target, target)
	}
	return secured, nil
}

// loadRootCAs loads one PEM root CA file.
// loadRootCAs 加载一个 PEM 根 CA 文件。
func loadRootCAs(path string) (*x509.CertPool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, errs.WrapDetail(err, ErrCertificate, "read root CA %s | 读取根 CA %s 失败", path, path)
	}
	pool := x509.NewCertPool()
	if !pool.AppendCertsFromPEM(data) {
		return nil, errs.Detail(ErrCertificate, "root CA %s has no certificate | 根 CA %s 没有证书", path, path)
	}
	return pool, nil
}

// closeWrite half-closes a stream when supported.
// closeWrite 在支持时半关闭流。
func closeWrite(conn net.Conn) {
	if closer, ok := conn.(interface{ CloseWrite() error }); ok {
		_ = closer.CloseWrite()
	}
}

// trackHijacked records a WebSocket connection for shutdown.
// trackHijacked 记录 WebSocket 连接以便关闭。
func (f *HTTPForwarder) trackHijacked(conn net.Conn) {
	if conn == nil {
		return
	}
	f.hijackedMu.Lock()
	if f.hijacked == nil {
		f.hijacked = make(map[net.Conn]struct{})
	}
	f.hijacked[conn] = struct{}{}
	f.hijackedMu.Unlock()
}

// untrackHijacked removes a WebSocket connection.
// untrackHijacked 移除 WebSocket 连接。
func (f *HTTPForwarder) untrackHijacked(conn net.Conn) {
	if conn == nil {
		return
	}
	f.hijackedMu.Lock()
	delete(f.hijacked, conn)
	f.hijackedMu.Unlock()
}

// closeHijacked closes every live WebSocket connection.
// closeHijacked 关闭全部活动 WebSocket 连接。
func (f *HTTPForwarder) closeHijacked() {
	f.hijackedMu.Lock()
	conns := make([]net.Conn, 0, len(f.hijacked))
	for conn := range f.hijacked {
		conns = append(conns, conn)
	}
	f.hijackedMu.Unlock()
	for _, conn := range conns {
		_ = conn.Close()
	}
}
