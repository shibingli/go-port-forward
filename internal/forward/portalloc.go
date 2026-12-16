package forward

import (
	"net"
	"strconv"

	"github.com/shibingli/ydx/errs"

	"github.com/shibingli/go-port-forward/internal/models"
)

// allocateListenPort reserves a free port for the requested transport.
// The kernel-selected port is released immediately; a concurrent bind can still
// win the race, in which case the rule reports a start error.
// allocateListenPort 为请求的传输协议分配一个空闲端口。
// 内核选择的端口会立即释放；并发绑定仍可能抢占，此时规则会报告启动错误。
func allocateListenPort(listenAddr string, protocol models.Protocol) (int, error) {
	protocol = models.NormalizeProtocol(protocol)
	if protocol == "" {
		protocol = models.ProtocolTCP
	}
	for attempt := 0; attempt < 32; attempt++ {
		switch protocol {
		case models.ProtocolUDP:
			conn, err := net.ListenPacket("udp", net.JoinHostPort(listenAddr, "0"))
			if err != nil {
				return 0, errs.WrapDetail(err, ErrStart, "allocate UDP port on %s | 在 %s 上分配 UDP 端口失败", listenAddr, listenAddr)
			}
			port := conn.LocalAddr().(*net.UDPAddr).Port
			_ = conn.Close()
			return port, nil
		case models.ProtocolBoth:
			tcpListener, err := net.Listen("tcp", net.JoinHostPort(listenAddr, "0"))
			if err != nil {
				return 0, errs.WrapDetail(err, ErrStart, "allocate TCP port on %s | 在 %s 上分配 TCP 端口失败", listenAddr, listenAddr)
			}
			port := tcpListener.Addr().(*net.TCPAddr).Port
			udpConn, udpErr := net.ListenPacket("udp", net.JoinHostPort(listenAddr, strconv.Itoa(port)))
			_ = tcpListener.Close()
			if udpErr != nil {
				continue
			}
			_ = udpConn.Close()
			return port, nil
		default:
			listener, err := net.Listen("tcp", net.JoinHostPort(listenAddr, "0"))
			if err != nil {
				return 0, errs.WrapDetail(err, ErrStart, "allocate TCP port on %s | 在 %s 上分配 TCP 端口失败", listenAddr, listenAddr)
			}
			port := listener.Addr().(*net.TCPAddr).Port
			_ = listener.Close()
			return port, nil
		}
	}
	return 0, errs.Detail(ErrStart, "could not allocate a shared TCP/UDP port | 无法分配 TCP/UDP 共用端口")
}
