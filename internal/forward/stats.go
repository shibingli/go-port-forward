package forward

import (
	"net"
	"net/netip"
	"sync/atomic"
)

// forwardStats holds lock-free counters shared by TCP and UDP forwarders.
// forwardStats 持有 TCP 与 UDP 转发器共享的无锁计数器。
type forwardStats struct {
	// bytesIn counts bytes received from clients. | bytesIn 统计从客户端接收的字节数。
	bytesIn atomic.Int64
	// bytesOut counts bytes sent back to clients. | bytesOut 统计回送客户端的字节数。
	bytesOut atomic.Int64
	// active is the current connection or session count. | active 是当前连接或会话数。
	active atomic.Int64
	// total is the cumulative connection or session count. | total 是累计连接或会话数。
	total atomic.Int64
	// rejected counts TCP connections refused by the connection cap. | rejected 统计因连接上限被拒绝的 TCP 连接数。
	rejected atomic.Int64
	// dropped counts UDP packets or sessions dropped by caps. | dropped 统计因上限被丢弃的 UDP 包或会话数。
	dropped atomic.Int64
}

// sample returns a consistent-enough snapshot of all counters.
// sample 返回全部计数器的近似一致快照。
func (s *forwardStats) sample() (bytesIn, bytesOut, active, total, rejected, dropped int64) {
	if s == nil {
		return 0, 0, 0, 0, 0, 0
	}
	return s.bytesIn.Load(), s.bytesOut.Load(), s.active.Load(), s.total.Load(), s.rejected.Load(), s.dropped.Load()
}

// addrIP extracts a netip.Addr from a net.Addr.
// addrIP 从 net.Addr 提取 netip.Addr。
func addrIP(addr net.Addr) netip.Addr {
	if addr == nil {
		return netip.Addr{}
	}
	switch value := addr.(type) {
	case *net.TCPAddr:
		return value.AddrPort().Addr()
	case *net.UDPAddr:
		return value.AddrPort().Addr()
	}
	if parsed, err := netip.ParseAddrPort(addr.String()); err == nil {
		return parsed.Addr()
	}
	return netip.Addr{}
}
