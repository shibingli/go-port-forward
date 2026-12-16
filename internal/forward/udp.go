package forward

import (
	"context"
	"errors"
	"net"
	"net/netip"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/shibingli/ydx/buffpool"
	"github.com/shibingli/ydx/errs"
	"github.com/shibingli/ydx/log"
	"github.com/shibingli/ydx/pool"

	"github.com/shibingli/go-port-forward/internal/access"
	"github.com/shibingli/go-port-forward/internal/models"
)

// udpConfig is the UDP forwarder tuning policy.
// udpConfig 是 UDP 转发器调优策略。
type udpConfig struct {
	// idleTimeout is the session idle timeout. | idleTimeout 是会话空闲超时。
	idleTimeout time.Duration
	// maxSessions caps concurrent client sessions. | maxSessions 限制并发客户端会话数。
	maxSessions int
	// pool is the shared bounded packet worker pool. | pool 是共享的有界数据包 worker 池。
	pool *pool.ParamPool[udpPacketTask, struct{}]
	// access evaluates global external access rules. | access 求值全局外部访问规则。
	access *access.Controller
	// globalLimiter caps concurrent sessions across all rules. | globalLimiter 限制所有规则的并发会话总数。
	globalLimiter *concurrencyLimiter
	// group selects among multiple backends; nil keeps single-target mode. | group 在多后端间选择；nil 保持单目标模式。
	group *backendGroup
}

// udpPacketTask is one queued datagram. Using a typed pool avoids a closure
// allocation for every packet on the hot path.
// udpPacketTask 是一个排队的数据报。使用类型化池避免热路径上每包分配闭包。
type udpPacketTask struct {
	// forwarder owns the session and pool. | forwarder 拥有会话与池。
	forwarder *UDPForwarder
	// session is the upstream association. | session 是上游关联。
	session *udpSession
	// data is the pooled datagram buffer. | data 是池化数据报缓冲。
	data []byte
}

// handleUDPPacket forwards one datagram and returns its buffer to the pool.
// handleUDPPacket 转发一个数据报并把缓冲归还池。
func handleUDPPacket(_ context.Context, task udpPacketTask) (struct{}, error) {
	defer buffpool.Put(task.data)
	if task.forwarder != nil {
		task.forwarder.forwardPacket(task.session, task.data)
	}
	return struct{}{}, nil
}

// udpSession tracks one client-to-upstream association.
// udpSession 跟踪一个客户端到上游的关联。
type udpSession struct {
	// upstream is the connected upstream socket. | upstream 是已连接的上游套接字。
	upstream *net.UDPConn
	// lastSeen is the last activity time in Unix nanoseconds. | lastSeen 是最近活动的 Unix 纳秒时间。
	lastSeen atomic.Int64
	// closed marks the session as unusable. | closed 标记会话不可用。
	closed atomic.Bool
	// accessGen is the access-rule generation this session was admitted under.
	// accessGen 是会话准入时的访问规则代数。
	accessGen atomic.Uint64
	// release returns a global session slot, if one was acquired. | release 归还全局会话槽位（如已获取）。
	release func()
	// group owns the selected backend. | group 拥有所选后端。
	group *backendGroup
	// backend is the selected group member. | backend 是所选群组成员。
	backend *backendEntry
	// releaseOnce makes the global slot release idempotent. | releaseOnce 使全局槽位归还幂等。
	releaseOnce sync.Once
}

// releaseResource returns the session's global capacity slot exactly once.
// releaseResource 恰好一次归还会话的全局容量槽位。
func (s *udpSession) releaseResource() {
	if s == nil {
		return
	}
	s.releaseOnce.Do(func() {
		if s.release != nil {
			s.release()
		}
		if s.group != nil && s.backend != nil {
			s.group.release(s.backend)
		}
	})
}

// touch updates the last activity time.
// touch 更新最近活动时间。
func (s *udpSession) touch() {
	s.lastSeen.Store(time.Now().UnixNano())
}

// UDPForwarder listens on one UDP port and forwards datagrams upstream.
// It does not persist rules or own the manager lifecycle.
// UDPForwarder 监听一个 UDP 端口并把数据报转发到上游。
// 它不持久化规则，也不拥有管理器生命周期。
type UDPForwarder struct {
	// rule is an immutable copy of the forwarding rule. | rule 是转发规则的不可变副本。
	rule models.ForwardRule
	// logger records lifecycle and forwarding events. | logger 记录生命周期与转发事件。
	logger *log.Logger
	// cfg is the tuning policy. | cfg 是调优策略。
	cfg udpConfig
	// conn is the bound UDP socket. | conn 是已绑定的 UDP 套接字。
	conn *net.UDPConn
	// target is the resolved upstream address. | target 是解析后的上游地址。
	target *net.UDPAddr
	// stopCh is closed on Stop. | stopCh 在 Stop 时关闭。
	stopCh chan struct{}
	// stopOnce makes Stop idempotent. | stopOnce 使 Stop 幂等。
	stopOnce sync.Once
	// readDone closes when the read loop exits. | readDone 在读取循环退出时关闭。
	readDone chan struct{}
	// cleanupDone closes when the cleanup loop exits. | cleanupDone 在清理循环退出时关闭。
	cleanupDone chan struct{}
	// relayWG tracks upstream-to-client relays. | relayWG 跟踪上游到客户端的回送协程。
	relayWG sync.WaitGroup
	// sessionsMu guards sessions and stopping. | sessionsMu 保护 sessions 与 stopping。
	sessionsMu sync.Mutex
	// sessions maps client addresses to upstream sessions. | sessions 把客户端地址映射到上游会话。
	sessions map[netip.AddrPort]*udpSession
	// stopping blocks new sessions during shutdown. | stopping 在关闭期间阻止新建会话。
	stopping bool
	// stats holds lock-free counters. | stats 持有无锁计数器。
	stats forwardStats
	// denyLogMu guards denyLogAt. | denyLogMu 保护 denyLogAt。
	denyLogMu sync.Mutex
	// denyLogAt is the last access-denied log time. | denyLogAt 是最近一次访问拒绝日志时间。
	denyLogAt time.Time
}

// newUDPForwarder builds a UDP forwarder for rule.
// newUDPForwarder 为 rule 构建 UDP 转发器。
func newUDPForwarder(rule *models.ForwardRule, cfg udpConfig, logger *log.Logger) *UDPForwarder {
	if cfg.idleTimeout <= 0 {
		cfg.idleTimeout = 30 * time.Second
	}
	if cfg.maxSessions <= 0 {
		cfg.maxSessions = 4096
	}
	return &UDPForwarder{
		rule:        *rule,
		logger:      logger,
		cfg:         cfg,
		stopCh:      make(chan struct{}),
		readDone:    make(chan struct{}),
		cleanupDone: make(chan struct{}),
		sessions:    make(map[netip.AddrPort]*udpSession),
	}
}

// Start resolves addresses, binds the socket, and starts the loops.
// Start 解析地址、绑定套接字并启动循环。
func (f *UDPForwarder) Start() error {
	listenAddr := net.JoinHostPort(f.rule.ListenAddr, strconv.Itoa(f.rule.ListenPort))
	listenUDPAddr, err := net.ResolveUDPAddr("udp", listenAddr)
	if err != nil {
		return errs.WrapDetail(err, ErrStart, "resolve UDP listen %s | 解析 UDP 监听 %s 失败", listenAddr, listenAddr)
	}
	targetAddr := net.JoinHostPort(f.rule.TargetAddr, strconv.Itoa(f.rule.TargetPort))
	target, err := net.ResolveUDPAddr("udp", targetAddr)
	if err != nil {
		return errs.WrapDetail(err, ErrStart, "resolve UDP target %s | 解析 UDP 目标 %s 失败", targetAddr, targetAddr)
	}
	conn, err := net.ListenUDP("udp", listenUDPAddr)
	if err != nil {
		return errs.WrapDetail(err, ErrStart, "UDP listen %s | UDP 监听 %s 失败", listenAddr, listenAddr)
	}
	f.conn = conn
	f.target = target
	go f.readLoop()
	go f.cleanupLoop()
	if f.logger != nil {
		f.logger.Info("UDP forwarder started | UDP 转发器已启动",
			log.Str("rule_id", f.rule.ID),
			log.Str("listen", listenAddr),
			log.Str("target", targetAddr),
		)
	}
	return nil
}

// Stop closes the socket and all sessions, then waits for every goroutine.
// Stop 关闭套接字与所有会话，然后等待全部协程退出。
func (f *UDPForwarder) Stop() {
	f.stopOnce.Do(func() {
		close(f.stopCh)
		f.sessionsMu.Lock()
		f.stopping = true
		f.sessionsMu.Unlock()
		if f.conn != nil {
			_ = f.conn.Close()
		}
	})
	<-f.readDone
	<-f.cleanupDone
	f.sessionsMu.Lock()
	for key, session := range f.sessions {
		session.closed.Store(true)
		_ = session.upstream.Close()
		session.releaseResource()
		delete(f.sessions, key)
	}
	f.stats.active.Store(0)
	f.sessionsMu.Unlock()
	f.relayWG.Wait()
}

// readLoop receives datagrams and submits bounded worker tasks.
// readLoop 接收数据报并提交有界 worker 任务。
func (f *UDPForwarder) readLoop() {
	defer close(f.readDone)
	buf := buffpool.Get(65535)
	buf = buf[:65535]
	defer buffpool.Put(buf)

	for {
		n, client, err := f.conn.ReadFromUDPAddrPort(buf)
		if err != nil {
			if isClosedError(err) || f.isStopping() {
				return
			}
			var netErr net.Error
			if errors.As(err, &netErr) && netErr.Temporary() {
				select {
				case <-f.stopCh:
					return
				case <-time.After(50 * time.Millisecond):
				}
				continue
			}
			if f.logger != nil {
				f.logger.Warn("UDP read failed | UDP 读取失败",
					log.Str("rule_id", f.rule.ID),
					log.Err(err),
				)
			}
			return
		}
		if n == 0 {
			continue
		}
		session := f.getOrCreateSession(client)
		if session == nil {
			continue
		}
		// Re-evaluate only after the access snapshot changes; the common path is one atomic load.
		// 仅在访问规则快照变化后重新求值；常规路径只有一次原子读取。
		if f.accessDenied(client, session) {
			continue
		}
		f.stats.bytesIn.Add(int64(n))
		packet := buffpool.Get(n)
		packet = packet[:n]
		copy(packet, buf[:n])
		if err := f.cfg.pool.Go(udpPacketTask{forwarder: f, session: session, data: packet}); err != nil {
			// The pool is full or closed; UDP drops are allowed but must be counted. |
			// 池已满或已关闭；UDP 允许丢包，但必须计数。
			buffpool.Put(packet)
			f.stats.dropped.Add(1)
			if f.logger != nil && !errors.Is(err, pool.ErrQueueFull) && !errors.Is(err, pool.ErrPoolClosed) {
				f.logger.Warn("UDP packet submit failed | UDP 数据包提交失败",
					log.Str("rule_id", f.rule.ID),
					log.Err(err),
				)
			}
		}
	}
}

// forwardPacket writes one datagram to the session upstream.
// forwardPacket 把一个数据报写入会话上游。
func (f *UDPForwarder) forwardPacket(session *udpSession, packet []byte) {
	if session == nil || session.closed.Load() || f.isStopping() {
		return
	}
	session.touch()
	if _, err := session.upstream.Write(packet); err != nil && !isClosedError(err) && f.logger != nil {
		f.logger.Debug("UDP upstream write failed | UDP 上游写入失败",
			log.Str("rule_id", f.rule.ID),
			log.Err(err),
		)
	}
}

// relayBack copies upstream replies back to the client until the session closes.
// relayBack 把上游响应回送给客户端，直到会话关闭。
func (f *UDPForwarder) relayBack(client netip.AddrPort, session *udpSession) {
	defer f.relayWG.Done()
	buf := buffpool.Get(65535)
	buf = buf[:65535]
	defer buffpool.Put(buf)

	for {
		n, err := session.upstream.Read(buf)
		if err != nil {
			f.removeSession(client, session)
			return
		}
		if n == 0 {
			continue
		}
		written, writeErr := f.conn.WriteToUDPAddrPort(buf[:n], client)
		if written > 0 {
			f.stats.bytesOut.Add(int64(written))
		}
		// Upstream replies are activity too; downstream-only streams must not expire.
		// 上游回包同样属于活动；仅下行流不得被空闲淘汰。
		session.touch()
		if writeErr != nil {
			if isClosedError(writeErr) || f.isStopping() {
				f.removeSession(client, session)
				return
			}
			// Transient errors (for example ICMP unreachable) keep the session alive. |
			// 瞬时错误（例如 ICMP 不可达）保持会话存活。
			if f.logger != nil {
				f.logger.Debug("UDP client write failed | UDP 客户端写入失败",
					log.Str("rule_id", f.rule.ID),
					log.Err(writeErr),
				)
			}
		}
	}
}

// cleanupLoop evicts idle sessions.
// cleanupLoop 淘汰空闲会话。
func (f *UDPForwarder) cleanupLoop() {
	defer close(f.cleanupDone)
	interval := f.cfg.idleTimeout / 2
	if interval < time.Second {
		interval = time.Second
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-f.stopCh:
			return
		case <-ticker.C:
			now := time.Now()
			var expired []*udpSession
			f.sessionsMu.Lock()
			for key, session := range f.sessions {
				last := time.Unix(0, session.lastSeen.Load())
				if now.Sub(last) <= f.cfg.idleTimeout {
					continue
				}
				delete(f.sessions, key)
				expired = append(expired, session)
				f.stats.active.Add(-1)
			}
			f.sessionsMu.Unlock()
			// Close sockets outside the lock so the read loop is not blocked. |
			// 在锁外关闭套接字，避免阻塞读取循环。
			for _, session := range expired {
				session.closed.Store(true)
				_ = session.upstream.Close()
				session.releaseResource()
			}
		}
	}
}

// getOrCreateSession returns the session for client, creating one if capacity allows.
// getOrCreateSession 返回客户端的会话；容量允许时创建新会话。
func (f *UDPForwarder) getOrCreateSession(client netip.AddrPort) *udpSession {
	f.sessionsMu.Lock()
	if f.stopping {
		f.sessionsMu.Unlock()
		return nil
	}
	if session, ok := f.sessions[client]; ok {
		session.touch()
		f.sessionsMu.Unlock()
		return session
	}
	f.sessionsMu.Unlock()

	// Admit a new session only after the access snapshot allows this client. |
	// 仅当访问规则快照允许该客户端时才接纳新会话。
	accessGen := uint64(0)
	if f.cfg.access != nil && f.cfg.access.Enabled() {
		decision := f.cfg.access.AllowIP(client.Addr())
		if decision.Err != nil || !decision.Allowed {
			f.stats.dropped.Add(1)
			f.logAccessDenied(client, decision)
			return nil
		}
		accessGen = f.cfg.access.Generation()
	}

	target := f.target
	var backend *backendEntry
	if f.cfg.group != nil {
		selected, selectErr := f.cfg.group.selectBackend(client.Addr(), nil)
		if selectErr != nil {
			f.stats.dropped.Add(1)
			return nil
		}
		backend = selected
		resolved := backend.udpAddr.Load()
		if resolved == nil {
			// Fallback for direct constructors/tests; the manager pre-resolves targets.
			// 直接构造/测试的回退；管理器会预先解析目标。
			addr, resolveErr := net.ResolveUDPAddr("udp", net.JoinHostPort(backend.model.Address, strconv.Itoa(backend.model.Port)))
			if resolveErr != nil {
				f.cfg.group.release(backend)
				if f.logger != nil {
					f.logger.Warn("UDP backend resolve failed | UDP 后端解析失败",
						log.Str("rule_id", f.rule.ID),
						log.Str("backend_id", backend.model.ID),
						log.Err(resolveErr),
					)
				}
				return nil
			}
			resolved = addr
			backend.udpAddr.Store(addr)
		}
		target = resolved
	}
	var release func()
	if f.cfg.globalLimiter != nil {
		if !f.cfg.globalLimiter.tryAcquire() {
			if backend != nil {
				f.cfg.group.release(backend)
			}
			f.stats.dropped.Add(1)
			return nil
		}
		release = f.cfg.globalLimiter.release
	}
	upstream, err := net.DialUDP("udp", nil, target)
	if err != nil {
		if release != nil {
			release()
		}
		if backend != nil {
			f.cfg.group.release(backend)
		}
		if f.logger != nil {
			f.logger.Warn("UDP upstream dial failed | UDP 上游拨号失败",
				log.Str("rule_id", f.rule.ID),
				log.Str("target", f.target.String()),
				log.Err(err),
			)
		}
		return nil
	}

	f.sessionsMu.Lock()
	if f.stopping {
		f.sessionsMu.Unlock()
		_ = upstream.Close()
		if release != nil {
			release()
		}
		if backend != nil {
			f.cfg.group.release(backend)
		}
		return nil
	}
	if session, ok := f.sessions[client]; ok {
		session.touch()
		f.sessionsMu.Unlock()
		_ = upstream.Close()
		if release != nil {
			release()
		}
		if backend != nil {
			f.cfg.group.release(backend)
		}
		return session
	}
	if len(f.sessions) >= f.cfg.maxSessions {
		f.evictOneLocked()
	}
	session := &udpSession{upstream: upstream, release: release, group: f.cfg.group, backend: backend}
	session.accessGen.Store(accessGen)
	session.touch()
	f.sessions[client] = session
	f.stats.active.Add(1)
	f.stats.total.Add(1)
	// Add happens under sessionsMu while stopping is still false, so Stop's Wait
	// cannot race with a late Add. | Add 在 stopping 仍为 false 时于 sessionsMu 下执行，
	// 因此 Stop 的 Wait 不会与迟到的 Add 竞争。
	f.relayWG.Add(1)
	go f.relayBack(client, session)
	f.sessionsMu.Unlock()
	return session
}

// removeSession removes and closes a session when it is still current.
// removeSession 在会话仍为当前会话时移除并关闭它。
func (f *UDPForwarder) removeSession(client netip.AddrPort, session *udpSession) {
	session.closed.Store(true)
	f.sessionsMu.Lock()
	if current, ok := f.sessions[client]; ok && current == session {
		delete(f.sessions, client)
		f.stats.active.Add(-1)
	}
	f.sessionsMu.Unlock()
	_ = session.upstream.Close()
	session.releaseResource()
}

// accessDenied re-evaluates access rules only when their snapshot generation
// changed, then drops the session if the client is no longer allowed.
// accessDenied 仅在访问规则快照代数变化时重新求值；客户端不再被允许时移除会话。
func (f *UDPForwarder) accessDenied(client netip.AddrPort, session *udpSession) bool {
	controller := f.cfg.access
	if controller == nil || !controller.Enabled() || session == nil {
		return false
	}
	generation := controller.Generation()
	if session.accessGen.Load() == generation {
		return false
	}
	decision := controller.AllowIP(client.Addr())
	if decision.Err != nil || !decision.Allowed {
		f.removeSession(client, session)
		f.stats.dropped.Add(1)
		f.logAccessDenied(client, decision)
		return true
	}
	session.accessGen.Store(generation)
	return false
}

// logAccessDenied writes at most one access-denied log per second per rule.
// It prevents a denied UDP flood from becoming a synchronous log flood.
// logAccessDenied 每规则每秒最多写一条访问拒绝日志，避免拒绝流量造成同步日志洪泛。
func (f *UDPForwarder) logAccessDenied(client netip.AddrPort, decision access.Decision) {
	if f.logger == nil {
		return
	}
	now := time.Now()
	f.denyLogMu.Lock()
	if !f.denyLogAt.IsZero() && now.Sub(f.denyLogAt) < time.Second {
		f.denyLogMu.Unlock()
		return
	}
	f.denyLogAt = now
	f.denyLogMu.Unlock()
	fields := []log.Field{
		log.Str("rule_id", f.rule.ID),
		log.Str("client_ip", client.Addr().String()),
		log.Str("access_rule_id", decision.RuleID),
	}
	if decision.Err != nil {
		fields = append(fields, log.Err(decision.Err))
	}
	f.logger.Info("UDP session denied by access rule | UDP 会话被访问规则拒绝", fields...)
}

// evictOneLocked evicts one arbitrary session in O(1); sessionsMu must be held.
// UDP permits dropping any session when capacity is exhausted, and random
// eviction avoids an O(n) scan that a spoofed-port flood could trigger.
// evictOneLocked 以 O(1) 淘汰任意一个会话；调用方必须持有 sessionsMu。
// UDP 在容量耗尽时允许丢弃任意会话；随机淘汰避免伪造源端口洪泛触发 O(n) 扫描。
func (f *UDPForwarder) evictOneLocked() {
	for key, session := range f.sessions {
		delete(f.sessions, key)
		session.closed.Store(true)
		_ = session.upstream.Close()
		session.releaseResource()
		f.stats.active.Add(-1)
		f.stats.dropped.Add(1)
		return
	}
}

// isStopping reports whether Stop has begun.
// isStopping 报告 Stop 是否已开始。
func (f *UDPForwarder) isStopping() bool {
	select {
	case <-f.stopCh:
		return true
	default:
		return false
	}
}

// statsSnapshot returns the UDP forwarder counters.
// statsSnapshot 返回 UDP 转发器计数器。
func (f *UDPForwarder) statsSnapshot() (bytesIn, bytesOut, active, total, rejected, dropped int64) {
	return f.stats.sample()
}
