package forward

import (
	"bytes"
	"context"
	"net"
	"runtime"
	"testing"
	"time"

	"github.com/shibingli/go-port-forward/internal/models"
)

// TestUDPForwardRoundTripTimeoutAndShutdown verifies UDP echo, session expiry, and clean shutdown.
// TestUDPForwardRoundTripTimeoutAndShutdown 校验 UDP 回显、会话过期与干净关闭。
func TestUDPForwardRoundTripTimeoutAndShutdown(t *testing.T) {
	upstreamHost, upstreamPort := startUDPEcho(t)
	cfg := testForwardConfig(t)
	// The session timeout also drives the cleanup ticker (minimum 1s).
	// 会话超时同时驱动清理定时器（最小 1 秒）。
	cfg.UDPTimeoutSeconds = 1
	baselineGoroutines := runtime.NumGoroutine()
	manager := newTestManager(t, cfg, nil)
	listenPort := freeUDPPort(t)
	rule := addTestRule(t, manager, &models.CreateRuleRequest{
		Name:       "udp-echo",
		ListenAddr: "127.0.0.1",
		ListenPort: listenPort,
		Protocol:   models.ProtocolUDP,
		TargetAddr: upstreamHost,
		TargetPort: upstreamPort,
	})
	if rule.Status != models.StatusActive {
		t.Fatalf("rule status = %q, want %q (error: %s)", rule.Status, models.StatusActive, rule.ErrorMsg)
	}

	client, err := net.DialUDP("udp", nil, &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: listenPort})
	if err != nil {
		t.Fatalf("dial UDP forwarder unexpected error: %v", err)
	}
	defer client.Close()

	firstPayload := []byte("udp ping")
	if _, err := client.Write(firstPayload); err != nil {
		t.Fatalf("write UDP payload unexpected error: %v", err)
	}
	if err := client.SetReadDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatalf("SetReadDeadline() unexpected error: %v", err)
	}
	buffer := make([]byte, 2048)
	n, err := client.Read(buffer)
	if err != nil {
		t.Fatalf("read UDP echo unexpected error: %v", err)
	}
	if !bytes.Equal(buffer[:n], firstPayload) {
		t.Fatalf("UDP echo = %q, want %q", buffer[:n], firstPayload)
	}

	waitFor(t, 3*time.Second, func() bool {
		snapshot := mustGetRule(t, manager, rule.ID)
		return snapshot.ActiveConns == 1 &&
			snapshot.TotalConns == 1 &&
			snapshot.BytesIn == int64(len(firstPayload)) &&
			snapshot.BytesOut == int64(len(firstPayload))
	}, "first UDP session counters")

	secondPayload := []byte("udp ping two")
	if _, err := client.Write(secondPayload); err != nil {
		t.Fatalf("write second UDP payload unexpected error: %v", err)
	}
	if err := client.SetReadDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatalf("SetReadDeadline() unexpected error: %v", err)
	}
	n, err = client.Read(buffer)
	if err != nil {
		t.Fatalf("read second UDP echo unexpected error: %v", err)
	}
	if !bytes.Equal(buffer[:n], secondPayload) {
		t.Fatalf("second UDP echo = %q, want %q", buffer[:n], secondPayload)
	}

	totalBytes := int64(len(firstPayload) + len(secondPayload))
	waitFor(t, 3*time.Second, func() bool {
		snapshot := mustGetRule(t, manager, rule.ID)
		// The second datagram must reuse the same session. | 第二个数据报必须复用同一会话。
		return snapshot.ActiveConns == 1 &&
			snapshot.TotalConns == 1 &&
			snapshot.BytesIn == totalBytes &&
			snapshot.BytesOut == totalBytes
	}, "second UDP datagram counters")

	// Idle eviction closes the single session and drops the active count.
	// 空闲淘汰关闭唯一会话并清零活动计数。
	waitFor(t, 8*time.Second, func() bool {
		return mustGetRule(t, manager, rule.ID).ActiveConns == 0
	}, "UDP session idle eviction")

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := manager.Shutdown(ctx); err != nil {
		t.Fatalf("Manager.Shutdown() unexpected error: %v", err)
	}
	// Every forwarder and pool worker must exit after shutdown.
	// 关闭后全部转发器与池 worker 都必须退出。
	waitFor(t, 10*time.Second, func() bool {
		return runtime.NumGoroutine() <= baselineGoroutines+4
	}, "UDP forwarder goroutines to exit after shutdown")
}

// TestUDPForwardSessionCap verifies the per-rule session cap drops excess clients.
// TestUDPForwardSessionCap 校验每规则会话上限丢弃超额客户端。
func TestUDPForwardSessionCap(t *testing.T) {
	upstreamHost, upstreamPort := startUDPEcho(t)
	cfg := testForwardConfig(t)
	cfg.MaxUDPSessionsPerRule = 1
	manager := newTestManager(t, cfg, nil)
	listenPort := freeUDPPort(t)
	rule := addTestRule(t, manager, &models.CreateRuleRequest{
		Name:       "udp-cap",
		ListenAddr: "127.0.0.1",
		ListenPort: listenPort,
		Protocol:   models.ProtocolUDP,
		TargetAddr: upstreamHost,
		TargetPort: upstreamPort,
	})

	first, err := net.DialUDP("udp", nil, &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: listenPort})
	if err != nil {
		t.Fatalf("dial first UDP client unexpected error: %v", err)
	}
	defer first.Close()
	if _, err := first.Write([]byte("first")); err != nil {
		t.Fatalf("write first UDP payload unexpected error: %v", err)
	}
	waitFor(t, 3*time.Second, func() bool {
		return mustGetRule(t, manager, rule.ID).ActiveConns == 1
	}, "first UDP session")

	second, err := net.DialUDP("udp", nil, &net.UDPAddr{IP: net.ParseIP("127.0.0.1"), Port: listenPort})
	if err != nil {
		t.Fatalf("dial second UDP client unexpected error: %v", err)
	}
	defer second.Close()
	if _, err := second.Write([]byte("second")); err != nil {
		t.Fatalf("write second UDP payload unexpected error: %v", err)
	}
	// Capacity eviction replaces the oldest session and keeps exactly one active.
	// 容量淘汰替换最旧会话并保持恰好一个活动会话。
	waitFor(t, 3*time.Second, func() bool {
		snapshot := mustGetRule(t, manager, rule.ID)
		return snapshot.ActiveConns == 1 && snapshot.TotalConns == 2 && snapshot.DroppedPackets >= 1
	}, "UDP session cap eviction counters")
}
