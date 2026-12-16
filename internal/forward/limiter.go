package forward

import "sync/atomic"

// concurrencyLimiter is a lock-free bounded concurrency gate.
// It replaces per-request channel send/receive on HTTP hot paths.
// concurrencyLimiter 是无锁有界并发闸门，替代 HTTP 热路径上的每请求 channel 收发。
type concurrencyLimiter struct {
	// limit is the maximum concurrent acquisitions; <=0 means unlimited. | limit 是最大并发数；<=0 表示不限制。
	limit int64
	// active is the current acquisition count. | active 是当前持有数。
	active atomic.Int64
}

// newConcurrencyLimiter builds a limiter with limit.
// newConcurrencyLimiter 创建指定上限的限流器。
func newConcurrencyLimiter(limit int) *concurrencyLimiter {
	return &concurrencyLimiter{limit: int64(limit)}
}

// tryAcquire reserves one slot without blocking.
// tryAcquire 非阻塞地占用一个槽位。
func (l *concurrencyLimiter) tryAcquire() bool {
	if l == nil || l.limit <= 0 {
		return true
	}
	for {
		current := l.active.Load()
		if current >= l.limit {
			return false
		}
		if l.active.CompareAndSwap(current, current+1) {
			return true
		}
	}
}

// release returns one slot.
// release 归还一个槽位。
func (l *concurrencyLimiter) release() {
	if l != nil && l.limit > 0 {
		l.active.Add(-1)
	}
}

// current returns the active acquisition count.
// current 返回当前持有数。
func (l *concurrencyLimiter) current() int64 {
	if l == nil {
		return 0
	}
	return l.active.Load()
}
