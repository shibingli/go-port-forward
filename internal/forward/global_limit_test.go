package forward

import (
	"context"
	"io"
	"net"
	"testing"
	"time"

	"github.com/shibingli/go-port-forward/internal/models"
)

// TestManagerGlobalConnectionLimit verifies that MaxConnsTotal caps connections
// across rules independently of the per-rule limit.
// TestManagerGlobalConnectionLimit 验证 MaxConnsTotal 跨规则限制连接数，独立于每规则上限。
func TestManagerGlobalConnectionLimit(t *testing.T) {
	cfg := testForwardConfig(t)
	cfg.MaxConnsTotal = 2
	cfg.MaxConnsPerRule = 16
	manager := newTestManager(t, cfg, nil)

	_, upstreamPort := startTCPEcho(t)
	first := addTestRule(t, manager, &models.CreateRuleRequest{
		Name: "global-a", ListenAddr: "127.0.0.1", ListenPort: freeTCPPort(t),
		Protocol: models.ProtocolTCP, TargetAddr: "127.0.0.1", TargetPort: upstreamPort,
	})
	second := addTestRule(t, manager, &models.CreateRuleRequest{
		Name: "global-b", ListenAddr: "127.0.0.1", ListenPort: freeTCPPort(t),
		Protocol: models.ProtocolTCP, TargetAddr: "127.0.0.1", TargetPort: upstreamPort,
	})
	open := func(port int) net.Conn {
		conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", itoaTest(port)), 2*time.Second)
		if err != nil {
			t.Fatalf("dial %d: %v", port, err)
		}
		_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
		if _, err := conn.Write([]byte("x")); err != nil {
			t.Fatalf("write %d: %v", port, err)
		}
		buf := make([]byte, 1)
		if _, err := io.ReadFull(conn, buf); err != nil {
			t.Fatalf("read echo %d: %v", port, err)
		}
		return conn
	}
	connA := open(first.ListenPort)
	defer connA.Close()
	connB := open(second.ListenPort)
	defer connB.Close()

	// Both slots are occupied; a third connection must be rejected immediately. |
	// 两个槽位均已占用；第三条连接必须立即被拒绝。
	third, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", itoaTest(second.ListenPort)), 2*time.Second)
	if err != nil {
		t.Fatalf("third dial: %v", err)
	}
	defer third.Close()
	_ = third.SetDeadline(time.Now().Add(2 * time.Second))
	_, _ = third.Write([]byte("x"))
	buf := make([]byte, 1)
	if _, readErr := third.Read(buf); readErr == nil {
		t.Fatal("third connection was not rejected by the global cap | 第三条连接未被全局上限拒绝")
	}

	// Releasing one slot must let a new connection through. | 释放一个槽位后新连接应成功。
	_ = connA.Close()
	time.Sleep(100 * time.Millisecond)
	connC := open(first.ListenPort)
	_ = connC.Close()

	rules, _, err := manager.Snapshot(context.Background())
	if err != nil {
		t.Fatalf("snapshot: %v", err)
	}
	var rejected int64
	for _, rule := range rules {
		rejected += rule.RejectedConns
	}
	if rejected == 0 {
		t.Fatal("global rejection was not counted | 全局拒绝未计数")
	}
}

// itoaTest avoids importing strconv into the test file for one call.
// itoaTest 避免为一个调用在测试文件中导入 strconv。
func itoaTest(value int) string {
	if value == 0 {
		return "0"
	}
	var buffer [8]byte
	index := len(buffer)
	for value > 0 {
		index--
		buffer[index] = byte('0' + value%10)
		value /= 10
	}
	return string(buffer[index:])
}

// TestManagerGlobalUDPSessionLimit verifies the global UDP session cap and
// that capacity is released by idle cleanup.
// TestManagerGlobalUDPSessionLimit 验证全局 UDP 会话上限以及空闲清理释放容量。
func TestManagerGlobalUDPSessionLimit(t *testing.T) {
	cfg := testForwardConfig(t)
	cfg.MaxUDPSessionsTotal = 1
	cfg.MaxUDPSessionsPerRule = 8
	cfg.UDPTimeoutSeconds = 1
	manager := newTestManager(t, cfg, nil)
	_, upstreamPort := startUDPEcho(t)
	rule := addTestRule(t, manager, &models.CreateRuleRequest{
		Name: "global-udp", ListenAddr: "127.0.0.1", ListenPort: freeUDPPort(t),
		Protocol: models.ProtocolUDP, TargetAddr: "127.0.0.1", TargetPort: upstreamPort,
	})
	target := &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: rule.ListenPort}
	clientA, err := net.DialUDP("udp", nil, target)
	if err != nil {
		t.Fatalf("dial A: %v", err)
	}
	defer clientA.Close()
	clientB, err := net.DialUDP("udp", nil, target)
	if err != nil {
		t.Fatalf("dial B: %v", err)
	}
	defer clientB.Close()
	echo := func(client *net.UDPConn, payload string, timeout time.Duration) (bool, error) {
		_ = client.SetDeadline(time.Now().Add(timeout))
		if _, err := client.Write([]byte(payload)); err != nil {
			return false, err
		}
		buffer := make([]byte, 16)
		n, err := client.Read(buffer)
		return n == len(payload), err
	}
	if ok, err := echo(clientA, "a", 2*time.Second); !ok {
		t.Fatalf("first session failed: %v", err)
	}
	if ok, _ := echo(clientB, "b", 500*time.Millisecond); ok {
		t.Fatal("second session exceeded the global UDP cap | 第二个会话突破了全局 UDP 上限")
	}
	// Idle cleanup (timeout/2, minimum 1s) must return the slot. | 空闲清理（超时/2，最少 1 秒）必须归还槽位。
	time.Sleep(2500 * time.Millisecond)
	if ok, err := echo(clientB, "c", 2*time.Second); !ok {
		t.Fatalf("second session did not recover after cleanup: %v", err)
	}
}
