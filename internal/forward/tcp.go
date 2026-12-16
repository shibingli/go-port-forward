package forward

import (
	"context"
	"errors"
	"io"
	"net"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/shibingli/ydx/buffpool"
	"github.com/shibingli/ydx/errs"
	"github.com/shibingli/ydx/log"

	"github.com/shibingli/go-port-forward/internal/access"
	"github.com/shibingli/go-port-forward/internal/models"
)

// tcpConfig is the TCP forwarder tuning policy.
// tcpConfig 是 TCP 转发器调优策略。
type tcpConfig struct {
	// dial is the outbound dial policy. | dial 是出站拨号策略。
	dial dialConfig
	// bufferSize is the per-direction copy buffer size. | bufferSize 是单向拷贝缓冲区大小。
	bufferSize int
	// idleTimeout is the per-direction read idle timeout; 0 disables it. | idleTimeout 是单向读取空闲超时；0 表示禁用。
	idleTimeout time.Duration
	// maxConns caps concurrent accepted connections. | maxConns 限制并发接受的连接数。
	maxConns int
	// access evaluates global external access rules. | access 求值全局外部访问规则。
	access *access.Controller
	// globalLimiter caps concurrent connections across all rules. | globalLimiter 限制所有规则的并发连接总数。
	globalLimiter *concurrencyLimiter
	// group selects among multiple backends; nil keeps single-target mode. | group 在多后端间选择；nil 保持单目标模式。
	group *backendGroup
}

// TCPForwarder listens on one TCP port and forwards each connection upstream.
// It does not persist rules or own the manager lifecycle.
// TCPForwarder 监听一个 TCP 端口并把每个连接转发到上游。
// 它不持久化规则，也不拥有管理器生命周期。
type TCPForwarder struct {
	// rule is an immutable copy of the forwarding rule. | rule 是转发规则的不可变副本。
	rule models.ForwardRule
	// logger records lifecycle and dial events. | logger 记录生命周期与拨号事件。
	logger *log.Logger
	// cfg is the tuning policy. | cfg 是调优策略。
	cfg tcpConfig
	// listener is the bound TCP listener. | listener 是已绑定的 TCP 监听器。
	listener net.Listener
	// ctx is cancelled on Stop. | ctx 在 Stop 时取消。
	ctx context.Context
	// cancel cancels ctx. | cancel 取消 ctx。
	cancel context.CancelFunc
	// acceptDone closes when the accept loop exits. | acceptDone 在 accept 循环退出时关闭。
	acceptDone chan struct{}
	// connWG tracks connection handlers; Add only happens in the accept loop. | connWG 跟踪连接处理器；Add 只在 accept 循环中发生。
	connWG sync.WaitGroup
	// sem caps concurrent connections. | sem 限制并发连接数。
	sem *concurrencyLimiter
	// stopOnce makes Stop idempotent. | stopOnce 使 Stop 幂等。
	stopOnce sync.Once
	// started reports whether Start successfully bound the listener. | started 表示 Start 是否成功绑定监听器。
	started bool
	// connsMu guards conns. | connsMu 保护 conns。
	connsMu sync.Mutex
	// conns tracks live connections for forced shutdown. | conns 跟踪活动连接以便强制关闭。
	conns map[net.Conn]struct{}
	// closing rejects late track calls and closes their connections. | closing 拒绝迟到的跟踪并关闭对应连接。
	closing bool
	// stats holds lock-free counters. | stats 持有无锁计数器。
	stats forwardStats
}

// newTCPForwarder builds a TCP forwarder for rule.
// newTCPForwarder 为 rule 构建 TCP 转发器。
func newTCPForwarder(rule *models.ForwardRule, cfg tcpConfig, logger *log.Logger) *TCPForwarder {
	if cfg.bufferSize <= 0 {
		cfg.bufferSize = 32 << 10
	}
	if cfg.maxConns <= 0 {
		cfg.maxConns = 4096
	}
	return &TCPForwarder{
		rule:       *rule,
		logger:     logger,
		cfg:        cfg,
		acceptDone: make(chan struct{}),
		sem:        newConcurrencyLimiter(cfg.maxConns),
		conns:      make(map[net.Conn]struct{}),
	}
}

// Start binds the listener and starts accepting connections.
// Start 绑定监听器并开始接受连接。
func (f *TCPForwarder) Start() error {
	addr := net.JoinHostPort(f.rule.ListenAddr, strconv.Itoa(f.rule.ListenPort))
	listener, err := net.Listen("tcp", addr)
	if err != nil {
		return errs.WrapDetail(err, ErrStart, "TCP listen %s | TCP 监听 %s 失败", addr, addr)
	}
	f.listener = listener
	f.ctx, f.cancel = context.WithCancel(context.Background())
	f.started = true
	go f.acceptLoop()
	if f.logger != nil {
		f.logger.Info("TCP forwarder started | TCP 转发器已启动",
			log.Str("rule_id", f.rule.ID),
			log.Str("listen", addr),
			log.Str("target", net.JoinHostPort(f.rule.TargetAddr, strconv.Itoa(f.rule.TargetPort))),
		)
	}
	return nil
}

// Stop closes the listener, aborts dials, closes live connections, and waits.
// Stop 关闭监听器、中止拨号、关闭活动连接并等待退出。
func (f *TCPForwarder) Stop() {
	f.stopOnce.Do(func() {
		if f.cancel != nil {
			f.cancel()
		}
		if f.listener != nil {
			_ = f.listener.Close()
		}
	})
	if !f.started {
		return
	}
	<-f.acceptDone
	f.connsMu.Lock()
	f.closing = true
	f.connsMu.Unlock()
	f.closeTrackedConns()
	f.connWG.Wait()
}

// acceptLoop accepts connections until the listener closes.
// acceptLoop 接受连接直到监听器关闭。
func (f *TCPForwarder) acceptLoop() {
	defer close(f.acceptDone)
	for {
		conn, err := f.listener.Accept()
		if err != nil {
			if isClosedError(err) || f.ctx.Err() != nil {
				return
			}
			var netErr net.Error
			if errors.As(err, &netErr) && netErr.Temporary() {
				// Transient accept errors (EMFILE etc.) get a short bounded pause. | 瞬时 accept 错误
				// （如 EMFILE）获得短暂有界暂停。
				select {
				case <-f.ctx.Done():
					return
				case <-time.After(50 * time.Millisecond):
				}
				continue
			}
			if f.logger != nil {
				f.logger.Warn("TCP accept failed | TCP 接受连接失败",
					log.Str("rule_id", f.rule.ID),
					log.Err(err),
				)
			}
			return
		}
		if tcpConn, ok := conn.(*net.TCPConn); ok {
			_ = tcpConn.SetKeepAlive(true)
			_ = tcpConn.SetKeepAlivePeriod(30 * time.Second)
		}
		if f.cfg.access != nil && f.cfg.access.Enabled() {
			decision := f.cfg.access.AllowIP(addrIP(conn.RemoteAddr()))
			if decision.Err != nil || !decision.Allowed {
				f.stats.rejected.Add(1)
				if f.logger != nil && decision.Err == nil {
					f.logger.Info("TCP connection denied by access rule | TCP 连接被访问规则拒绝",
						log.Str("rule_id", f.rule.ID),
						log.Str("client_ip", addrIP(conn.RemoteAddr()).String()),
						log.Str("access_rule_id", decision.RuleID),
					)
				}
				_ = conn.Close()
				continue
			}
		}
		if f.cfg.globalLimiter != nil && !f.cfg.globalLimiter.tryAcquire() {
			// The global connection cap is full: reject instead of exhausting memory. |
			// 全局连接上限已满：直接拒绝，避免耗尽内存。
			f.stats.rejected.Add(1)
			_ = conn.Close()
			continue
		}
		if !f.sem.tryAcquire() {
			if f.cfg.globalLimiter != nil {
				f.cfg.globalLimiter.release()
			}
			// The per-rule cap is full: reject immediately instead of blocking accepts. |
			// 每规则连接上限已满：立即拒绝，而不是阻塞 accept。
			f.stats.rejected.Add(1)
			_ = conn.Close()
			continue
		}
		f.connWG.Add(1)
		go f.handleConn(conn)
	}
}

// handleConn dials upstream and copies both directions until either side closes.
// handleConn 拨号上游并在任一侧关闭前双向拷贝。
func (f *TCPForwarder) handleConn(src net.Conn) {
	defer f.connWG.Done()
	defer func() {
		f.sem.release()
		if f.cfg.globalLimiter != nil {
			f.cfg.globalLimiter.release()
		}
	}()
	defer src.Close()

	f.trackConn(src)
	defer f.untrackConn(src)
	f.stats.active.Add(1)
	f.stats.total.Add(1)
	defer f.stats.active.Add(-1)

	target := net.JoinHostPort(f.rule.TargetAddr, strconv.Itoa(f.rule.TargetPort))
	var backend *backendEntry
	if f.cfg.group != nil {
		selected, selectErr := f.cfg.group.selectBackend(addrIP(src.RemoteAddr()), nil)
		if selectErr != nil {
			f.stats.rejected.Add(1)
			if f.logger != nil {
				f.logger.Debug("TCP backend selection failed | TCP 后端选择失败",
					log.Str("rule_id", f.rule.ID),
					log.Err(selectErr),
				)
			}
			return
		}
		backend = selected
		defer f.cfg.group.release(backend)
		target = net.JoinHostPort(backend.model.Address, strconv.Itoa(backend.model.Port))
	}
	dst, err := dialTCP(f.ctx, target, f.cfg.dial)
	if err != nil {
		if f.ctx.Err() == nil && f.logger != nil {
			f.logger.Warn("TCP upstream dial failed | TCP 上游拨号失败",
				log.Str("rule_id", f.rule.ID),
				log.Str("target", target),
				log.Err(err),
			)
		}
		return
	}
	defer dst.Close()
	f.trackConn(dst)
	defer f.untrackConn(dst)

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		// bytes_in is what the client sent, even if the upstream write fails. |
		// bytes_in 表示客户端发送的字节，即使上游写入失败也计数。
		f.copyStream(dst, src, &f.stats.bytesIn, true)
	}()
	go func() {
		defer wg.Done()
		// bytes_out is what was actually written back to the client. |
		// bytes_out 表示实际写回客户端的字节。
		f.copyStream(src, dst, &f.stats.bytesOut, false)
	}()
	wg.Wait()
}

// copyStream copies src to dst, counting bytes actually written to dst.
// copyStream 把 src 拷贝到 dst，并统计实际写入 dst 的字节数。
func (f *TCPForwarder) copyStream(dst io.Writer, src net.Conn, counter *atomic.Int64, countRead bool) {
	buf := buffpool.Get(f.cfg.bufferSize)
	defer buffpool.Put(buf)
	buf = buf[:cap(buf)]

	for {
		if f.cfg.idleTimeout > 0 {
			_ = src.SetReadDeadline(time.Now().Add(f.cfg.idleTimeout))
		}
		n, err := src.Read(buf)
		if n > 0 {
			if countRead {
				counter.Add(int64(n))
			}
			written := 0
			for written < n {
				m, writeErr := dst.Write(buf[written:n])
				if m > 0 {
					if !countRead {
						counter.Add(int64(m))
					}
					written += m
				}
				if writeErr != nil {
					// A write failure means the peer is gone; close both sides so the other
					// direction cannot block forever. | 写失败意味着对端已消失；关闭双向，
					// 避免另一方向永久阻塞。
					forceClose(dst)
					_ = src.Close()
					return
				}
				if m == 0 {
					// A zero-byte write without an error would spin; treat it as fatal. |
					// 无错误的零字节写入会空转；按致命错误处理。
					forceClose(dst)
					_ = src.Close()
					return
				}
			}
		}
		if err != nil {
			if errors.Is(err, io.EOF) {
				halfClose(dst)
				return
			}
			var netErr net.Error
			if errors.As(err, &netErr) && netErr.Timeout() {
				if f.logger != nil {
					f.logger.Debug("TCP idle timeout | TCP 空闲超时",
						log.Str("rule_id", f.rule.ID),
						log.Dur("idle_timeout", f.cfg.idleTimeout),
					)
				}
			}
			halfClose(dst)
			return
		}
	}
}

// trackConn adds conn to the forced-shutdown set.
// trackConn 把 conn 加入强制关闭集合。
func (f *TCPForwarder) trackConn(conn net.Conn) {
	if conn == nil {
		return
	}
	f.connsMu.Lock()
	if f.closing {
		f.connsMu.Unlock()
		_ = conn.Close()
		return
	}
	f.conns[conn] = struct{}{}
	f.connsMu.Unlock()
}

// untrackConn removes conn from the forced-shutdown set.
// untrackConn 从强制关闭集合中移除 conn。
func (f *TCPForwarder) untrackConn(conn net.Conn) {
	if conn == nil {
		return
	}
	f.connsMu.Lock()
	delete(f.conns, conn)
	f.connsMu.Unlock()
}

// closeTrackedConns closes every live connection.
// closeTrackedConns 关闭所有活动连接。
func (f *TCPForwarder) closeTrackedConns() {
	f.connsMu.Lock()
	conns := make([]net.Conn, 0, len(f.conns))
	for conn := range f.conns {
		conns = append(conns, conn)
	}
	f.connsMu.Unlock()
	for _, conn := range conns {
		_ = conn.Close()
	}
}

// halfClose shuts down the write half when dst is a TCP connection.
// halfClose 在 dst 为 TCP 连接时关闭写半部。
func halfClose(dst io.Writer) {
	if tcpConn, ok := dst.(*net.TCPConn); ok {
		_ = tcpConn.CloseWrite()
	}
}

// forceClose closes dst when it supports Close, ignoring errors.
// forceClose 在 dst 支持 Close 时关闭它，并忽略错误。
func forceClose(dst io.Writer) {
	if closer, ok := dst.(io.Closer); ok {
		_ = closer.Close()
	}
}

// statsSnapshot returns the TCP forwarder counters.
// statsSnapshot 返回 TCP 转发器计数器。
func (f *TCPForwarder) statsSnapshot() (bytesIn, bytesOut, active, total, rejected, dropped int64) {
	return f.stats.sample()
}
