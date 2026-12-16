package remote

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"crypto/tls"
	"errors"
	"io"
	"net"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/shibingli/ydx/base64"
	"github.com/shibingli/ydx/errs"
	"github.com/shibingli/ydx/log"
	"github.com/shibingli/ydx/router"
	"github.com/shibingli/ydx/websocket"

	"github.com/shibingli/go-port-forward/internal/models"
)

const (
	// rdpCleanPathVersion is the RDCleanPath protocol version. | rdpCleanPathVersion 是 RDCleanPath 协议版本。
	rdpCleanPathVersion = 3390
	// rdpGeneralError is a generic proxy error. | rdpGeneralError 是通用代理错误。
	rdpGeneralError = 1
	// rdpTLSHandshakeError is the standard TLS failure code. | rdpTLSHandshakeError 是标准 TLS 失败码。
	rdpTLSHandshakeError = 105
	// rdpTargetUnreachable is the standard target connection failure code. | rdpTargetUnreachable 是标准目标连接失败码。
	rdpTargetUnreachable = 103
	// rdpMaxHandshakeBytes bounds the X.224 response. | rdpMaxHandshakeBytes 限制 X.224 响应大小。
	rdpMaxHandshakeBytes = 64 << 10
)

// errRDPTLS indicates an RDP TLS handshake or certificate pin failure.
// errRDPTLS 表示 RDP TLS 握手或证书固定失败。
var errRDPTLS = errors.New("rdp TLS handshake failed | RDP TLS 握手失败")

// rdpRequest is one RDCleanPath client request.
// rdpRequest 是一条 RDCleanPath 客户端请求。
type rdpRequest struct {
	// Destination is the requested target string. | Destination 是请求的目标字符串。
	Destination string
	// ProxyAuth is the client-provided proxy token; GPF authenticates at the management layer.
	// ProxyAuth 是客户端提供的代理令牌；GPF 在管理面完成认证。
	ProxyAuth string
	// X224 is the client X.224 connection request. | X224 是客户端 X.224 连接请求。
	X224 []byte
}

// HandleRDP upgrades an IronRDP WebSocket and bridges the RDCleanPath proxy protocol.
// It terminates RDP TLS, pins the target certificate with TOFU, and forwards certificates
// to the WASM client. Passwords stay in the browser and are never persisted.
// HandleRDP 升级 IronRDP WebSocket 并桥接 RDCleanPath 代理协议。
// 它终止 RDP TLS、以 TOFU 固定目标证书，并把证书转发给 WASM 客户端。口令保留在浏览器中，绝不持久化。
func (s *Service) HandleRDP(c *router.Ctx) {
	if s == nil || c == nil {
		return
	}
	host, ok := s.websocketHost(c, models.HostProtocolRDP)
	if !ok {
		return
	}
	if err := s.beginSession(); err != nil {
		s.writeHTTPError(c, err)
		return
	}
	var upgradeOnce sync.Once
	finishUpgrade := func() { upgradeOnce.Do(s.finishUpgrade) }
	defer finishUpgrade()
	defer s.endSession()

	conn, err := websocket.Upgrade(c.Writer, c.Request, s.wsOptions())
	finishUpgrade()
	if err != nil {
		s.logWarn("RDP WebSocket upgrade failed | RDP WebSocket 升级失败",
			log.Str("host_id", host.ID),
			log.Err(err),
		)
		return
	}
	if s.isClosed() {
		_ = sendWSError(conn, wsCodeShutdown)
		_ = conn.Close(websocket.CloseGoingAway, shutdownCloseReason)
		return
	}

	_ = conn.SetReadDeadline(time.Now().Add(s.dialTimeout()))
	opcode, payload, err := conn.ReadMessage()
	if err != nil || opcode != websocket.BinaryMessage {
		return
	}
	request, err := parseRDCleanPathRequest(payload)
	if err != nil {
		writeRDPError(conn, rdpGeneralError, 0)
		return
	}
	_ = conn.SetReadDeadline(time.Time{})

	dialCtx, dialCancel := context.WithTimeout(c.Request.Context(), s.dialTimeout())
	defer dialCancel()
	targetAddr := net.JoinHostPort(host.Address, strconv.Itoa(host.Port))
	dialer := &net.Dialer{Timeout: s.dialTimeout()}
	rawConn, err := dialer.DialContext(dialCtx, "tcp", targetAddr)
	if err != nil {
		s.logWarn("RDP dial failed | RDP 拨号失败",
			log.Str("host_id", host.ID),
			log.Err(err),
		)
		writeRDPError(conn, rdpTargetUnreachable, 0)
		return
	}
	defer func() { _ = rawConn.Close() }()
	if _, err := rawConn.Write(request.X224); err != nil {
		writeRDPError(conn, rdpTargetUnreachable, 0)
		return
	}
	x224Response, err := readTPKT(rawConn)
	if err != nil {
		writeRDPError(conn, rdpTargetUnreachable, 0)
		return
	}
	// RDP servers commonly use self-signed certificates; the proxy pins the leaf
	// certificate with TOFU and forwards the chain to IronRDP for CredSSP.
	// RDP 服务常使用自签名证书；代理以 TOFU 固定叶证书，并把证书链交给 IronRDP 完成 CredSSP。
	tlsConn := tls.Client(rawConn, &tls.Config{
		// Verification is replaced by the certificate pin below. |
		// 下面的证书固定替代标准链校验。
		InsecureSkipVerify: true,
		ServerName:         host.Address,
		MinVersion:         tls.VersionTLS12,
		MaxVersion:         tls.VersionTLS12,
	})
	if err := tlsConn.HandshakeContext(dialCtx); err != nil {
		writeRDPError(conn, rdpTLSHandshakeError, 0)
		return
	}
	certs := tlsConn.ConnectionState().PeerCertificates
	if len(certs) == 0 {
		writeRDPError(conn, rdpTLSHandshakeError, 0)
		return
	}
	rawCerts := make([][]byte, 0, len(certs))
	for _, cert := range certs {
		rawCerts = append(rawCerts, append([]byte(nil), cert.Raw...))
	}
	if err := s.pinRDPFingerprint(c.Request.Context(), host, certs[0].Raw); err != nil {
		s.logWarn("RDP certificate pin failed | RDP 证书固定失败",
			log.Str("host_id", host.ID),
			log.Err(err),
		)
		writeRDPError(conn, rdpTLSHandshakeError, 0)
		return
	}
	response := rdpResponsePDU(x224Response, rawCerts, targetAddr)
	_ = conn.SetWriteDeadline(time.Now().Add(wsWriteTimeout))
	if err := conn.WriteMessage(websocket.BinaryMessage, response); err != nil {
		return
	}
	s.recordRDPConnected(c.Request.Context(), host)

	activity := newActivityClock()
	var (
		finishOnce  sync.Once
		cleanupOnce sync.Once
		stopIdle    = func() {}
	)
	cleanup := func() {
		cleanupOnce.Do(func() {
			_ = tlsConn.Close()
			_ = conn.Close(websocket.CloseNormalClosure, "session ended | 会话结束")
		})
	}
	finish := func() {
		finishOnce.Do(func() {
			stopIdle()
			cleanup()
		})
	}
	defer finish()
	stopIdle = startIdleWatch(s.idleTimeout(), activity, finish)

	var readerWG sync.WaitGroup
	readerWG.Add(1)
	go func() {
		defer readerWG.Done()
		defer finish()
		for {
			messageType, data, readErr := conn.ReadMessage()
			if readErr != nil {
				return
			}
			activity.touch()
			if messageType != websocket.BinaryMessage || len(data) == 0 {
				continue
			}
			_ = tlsConn.SetWriteDeadline(time.Now().Add(wsWriteTimeout))
			if writeErr := writeAll(tlsConn, data); writeErr != nil {
				return
			}
		}
	}()
	defer readerWG.Wait()

	buffer := make([]byte, vncReadBufferSize)
	for {
		n, readErr := tlsConn.Read(buffer)
		if n > 0 {
			activity.touch()
			_ = conn.SetWriteDeadline(time.Now().Add(wsWriteTimeout))
			if writeErr := conn.WriteMessage(websocket.BinaryMessage, buffer[:n]); writeErr != nil {
				finish()
				return
			}
		}
		if readErr != nil {
			finish()
			return
		}
	}
}

// pinRDPFingerprint compares the RDP leaf certificate with the stored TOFU pin.
// pinRDPFingerprint 将 RDP 叶证书与已存 TOFU 指纹比较。
func (s *Service) pinRDPFingerprint(ctx context.Context, host *models.Host, rawCert []byte) error {
	if host == nil || len(rawCert) == 0 {
		return errRDPTLS
	}
	sum := sha256.Sum256(rawCert)
	fingerprint := "SHA256:" + base64.StdEncoding.EncodeToString(sum[:])
	if host.Fingerprint != "" {
		if subtle.ConstantTimeCompare([]byte(host.Fingerprint), []byte(fingerprint)) != 1 {
			return errs.Detail(ErrHostKeyMismatch, "RDP certificate changed for host %s | 主机 %s 的 RDP 证书已变更", host.ID, host.ID)
		}
		return nil
	}
	s.hostMu.Lock()
	stored, err := s.store.CompareAndSetHostFingerprint(ctx, host.ID, "", fingerprint, nil)
	s.hostMu.Unlock()
	if err != nil {
		return errs.WrapDetail(err, ErrSSH, "pin RDP certificate for %s | 固定主机 %s 的 RDP 证书失败", host.ID, host.ID)
	}
	if subtle.ConstantTimeCompare([]byte(stored), []byte(fingerprint)) != 1 {
		return errs.Detail(ErrHostKeyMismatch, "RDP certificate changed for host %s | 主机 %s 的 RDP 证书已变更", host.ID, host.ID)
	}
	host.Fingerprint = fingerprint
	return nil
}

// recordRDPConnected updates the last-connected timestamp without rewriting credentials.
// recordRDPConnected 更新最近连接时间，不重写凭证。
func (s *Service) recordRDPConnected(ctx context.Context, host *models.Host) {
	if host == nil {
		return
	}
	connectedAt := time.Now().UTC()
	host.LastConnectedAt = connectedAt
	s.hostMu.Lock()
	stateErr := s.store.UpdateHostLastConnected(ctx, host.ID, connectedAt)
	s.hostMu.Unlock()
	if stateErr != nil {
		s.logWarn("persist RDP connection state failed | 保存 RDP 连接状态失败",
			log.Str("host_id", host.ID),
			log.Err(stateErr),
		)
	}
}

// readTPKT reads one TPKT frame.
// readTPKT 读取一个 TPKT 帧。
func readTPKT(conn net.Conn) ([]byte, error) {
	header := make([]byte, 4)
	if _, err := io.ReadFull(conn, header); err != nil {
		return nil, err
	}
	length := int(header[2])<<8 | int(header[3])
	if length < 4 || length > rdpMaxHandshakeBytes {
		return nil, errs.Detail(ErrRDP, "invalid TPKT length %d | 无效 TPKT 长度 %d", length, length)
	}
	body := make([]byte, length-4)
	if _, err := io.ReadFull(conn, body); err != nil {
		return nil, err
	}
	return append(header, body...), nil
}

// writeRDPError writes a RDCleanPath error PDU when the socket is still usable.
// writeRDPError 在套接字仍可用时写出 RDCleanPath 错误 PDU。
func writeRDPError(conn *websocket.Conn, code, httpStatus uint16) {
	if conn == nil {
		return
	}
	_ = conn.SetWriteDeadline(time.Now().Add(wsWriteTimeout))
	_ = conn.WriteMessage(websocket.BinaryMessage, rdpErrorPDU(code, httpStatus))
}

// parseRDCleanPathRequest parses the IronRDP RDCleanPath request DER.
// parseRDCleanPathRequest 解析 IronRDP RDCleanPath 请求 DER。
func parseRDCleanPathRequest(data []byte) (rdpRequest, error) {
	outer, _, err := derRead(data, 0)
	if err != nil || outer.tag != 0x30 {
		return rdpRequest{}, errs.Detail(ErrRDP, "invalid RDCleanPath sequence | 无效 RDCleanPath 序列")
	}
	children, err := derChildren(outer.value)
	if err != nil {
		return rdpRequest{}, err
	}
	var request rdpRequest
	var version uint64
	for _, child := range children {
		inner, _, readErr := derRead(child.value, 0)
		if readErr != nil {
			continue
		}
		switch child.tag & 0x1f {
		case 0:
			version = derUint(inner.value)
		case 2:
			request.Destination = string(inner.value)
		case 3:
			request.ProxyAuth = string(inner.value)
		case 6:
			request.X224 = append([]byte(nil), inner.value...)
		}
	}
	if version != rdpCleanPathVersion || request.Destination == "" || request.ProxyAuth == "" ||
		len(request.X224) == 0 || len(request.X224) > rdpMaxHandshakeBytes {
		return rdpRequest{}, errs.Detail(ErrRDP, "invalid RDCleanPath request | 无效 RDCleanPath 请求")
	}
	return request, nil
}

// rdpResponsePDU builds the RDCleanPath success PDU.
// rdpResponsePDU 构建 RDCleanPath 成功 PDU。
func rdpResponsePDU(x224 []byte, certs [][]byte, serverAddr string) []byte {
	body := append(derContext(0, derInteger(rdpCleanPathVersion)), derContext(6, derOctet(x224))...)
	var certContent []byte
	for _, cert := range certs {
		certContent = append(certContent, derOctet(cert)...)
	}
	body = append(body, derContext(7, derSequence(certContent))...)
	body = append(body, derContext(9, derUTF8(serverAddr))...)
	return derSequence(body)
}

// rdpErrorPDU builds the RDCleanPath error PDU.
// rdpErrorPDU 构建 RDCleanPath 错误 PDU。
func rdpErrorPDU(code, httpStatus uint16) []byte {
	inner := derContext(0, derInteger(uint64(code)))
	if httpStatus != 0 {
		inner = append(inner, derContext(1, derInteger(uint64(httpStatus)))...)
	}
	body := append(derContext(0, derInteger(rdpCleanPathVersion)), derContext(1, derSequence(inner))...)
	return derSequence(body)
}

// derItem is one DER TLV item.
// derItem 是一个 DER TLV 项。
type derItem struct {
	tag   byte
	value []byte
	total int
}

// derRead reads one DER item.
// derRead 读取一个 DER 项。
func derRead(data []byte, offset int) (derItem, int, error) {
	if offset+2 > len(data) {
		return derItem{}, 0, errs.Detail(ErrRDP, "DER is truncated | DER 已截断")
	}
	tag := data[offset]
	length, read, err := derLength(data[offset+1:])
	if err != nil {
		return derItem{}, 0, err
	}
	start := offset + 1 + read
	end := start + length
	if end > len(data) || end < start {
		return derItem{}, 0, errs.Detail(ErrRDP, "DER length is invalid | DER 长度非法")
	}
	return derItem{tag: tag, value: data[start:end], total: end - offset}, end, nil
}

// derChildren splits a DER sequence value into children.
// derChildren 把 DER 序列值拆分为子项。
func derChildren(value []byte) ([]derItem, error) {
	items := make([]derItem, 0, 8)
	for offset := 0; offset < len(value); {
		item, next, err := derRead(value, offset)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
		offset = next
	}
	return items, nil
}

// derLength decodes a DER length.
// derLength 解码 DER 长度。
func derLength(data []byte) (int, int, error) {
	if len(data) == 0 {
		return 0, 0, errs.Detail(ErrRDP, "DER length is missing | DER 长度缺失")
	}
	first := int(data[0])
	if first < 0x80 {
		return first, 1, nil
	}
	count := first & 0x7f
	if count == 0 || count > 3 || len(data) < 1+count {
		return 0, 0, errs.Detail(ErrRDP, "DER length is unsupported | DER 长度不受支持")
	}
	length := 0
	for index := 0; index < count; index++ {
		length = length<<8 | int(data[1+index])
	}
	return length, 1 + count, nil
}

// derUint decodes a DER integer.
// derUint 解码 DER 整数。
func derUint(value []byte) uint64 {
	var result uint64
	for _, b := range value {
		result = result<<8 | uint64(b)
	}
	return result
}

// derTag encodes a DER TLV.
// derTag 编码 DER TLV。
func derTag(tag byte, content []byte) []byte {
	length := len(content)
	header := []byte{tag}
	switch {
	case length < 0x80:
		header = append(header, byte(length))
	case length <= 0xff:
		header = append(header, 0x81, byte(length))
	default:
		header = append(header, 0x82, byte(length>>8), byte(length))
	}
	return append(header, content...)
}

// derSequence encodes a DER sequence.
// derSequence 编码 DER 序列。
func derSequence(content []byte) []byte { return derTag(0x30, content) }

// derInteger encodes a DER integer.
// derInteger 编码 DER 整数。
func derInteger(value uint64) []byte {
	var buffer [8]byte
	position := len(buffer)
	for value > 0 {
		position--
		buffer[position] = byte(value)
		value >>= 8
	}
	if position == len(buffer) {
		position--
		buffer[position] = 0
	}
	if buffer[position]&0x80 != 0 {
		position--
		buffer[position] = 0
	}
	return derTag(0x02, buffer[position:])
}

// derOctet encodes a DER octet string.
// derOctet 编码 DER 八位串。
func derOctet(value []byte) []byte { return derTag(0x04, value) }

// derUTF8 encodes a DER UTF-8 string.
// derUTF8 编码 DER UTF-8 字符串。
func derUTF8(value string) []byte { return derTag(0x0c, []byte(value)) }

// derContext encodes a context-specific constructed value.
// derContext 编码上下文相关构造值。
func derContext(tag byte, content []byte) []byte { return derTag(0xa0|tag, content) }

// rdpFingerprintMatches reports whether a certificate matches a stored TOFU pin.
// rdpFingerprintMatches 报告证书是否匹配已存 TOFU 指纹。
func rdpFingerprintMatches(rawCert []byte, want string) bool {
	want = strings.TrimSpace(want)
	if strings.HasPrefix(strings.ToUpper(want), "SHA256:") {
		want = want[len("SHA256:"):]
	}
	if len(rawCert) == 0 || want == "" {
		return false
	}
	sum := sha256.Sum256(rawCert)
	got := base64.StdEncoding.EncodeToString(sum[:])
	return subtle.ConstantTimeCompare([]byte(got), []byte(want)) == 1
}
