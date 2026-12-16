package forward

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"testing"
	"time"

	"github.com/shibingli/go-port-forward/internal/models"
)

// TestTCPForwardRoundTripAndStats verifies echo forwarding and byte/connection counters.
// TestTCPForwardRoundTripAndStats 校验回显转发与字节/连接计数。
func TestTCPForwardRoundTripAndStats(t *testing.T) {
	upstreamHost, upstreamPort := startTCPEcho(t)
	manager := newTestManager(t, testForwardConfig(t), nil)
	listenPort := freeTCPPort(t)
	rule := addTestRule(t, manager, &models.CreateRuleRequest{
		Name:       "tcp-echo",
		ListenAddr: "127.0.0.1",
		ListenPort: listenPort,
		Protocol:   models.ProtocolTCP,
		TargetAddr: upstreamHost,
		TargetPort: upstreamPort,
	})
	if rule.Status != models.StatusActive {
		t.Fatalf("rule status = %q, want %q", rule.Status, models.StatusActive)
	}

	listenAddr := forwarderPort("127.0.0.1", listenPort)
	firstPayload := []byte("hello forward")
	conn, err := net.DialTimeout("tcp", listenAddr, 2*time.Second)
	if err != nil {
		t.Fatalf("dial forwarder unexpected error: %v", err)
	}
	if err := conn.SetDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatalf("SetDeadline() unexpected error: %v", err)
	}
	if _, err := conn.Write(firstPayload); err != nil {
		t.Fatalf("write payload unexpected error: %v", err)
	}
	echoed := make([]byte, len(firstPayload))
	if _, err := io.ReadFull(conn, echoed); err != nil {
		t.Fatalf("read echo unexpected error: %v", err)
	}
	if !bytes.Equal(echoed, firstPayload) {
		t.Fatalf("echo = %q, want %q", echoed, firstPayload)
	}

	waitFor(t, 3*time.Second, func() bool {
		snapshot := mustGetRule(t, manager, rule.ID)
		return snapshot.Status == models.StatusActive &&
			snapshot.ActiveConns == 1 &&
			snapshot.TotalConns == 1 &&
			snapshot.BytesIn == int64(len(firstPayload)) &&
			snapshot.BytesOut == int64(len(firstPayload))
	}, "first TCP connection counters")

	if err := conn.Close(); err != nil {
		t.Fatalf("close connection unexpected error: %v", err)
	}
	waitFor(t, 3*time.Second, func() bool {
		return mustGetRule(t, manager, rule.ID).ActiveConns == 0
	}, "active connections to drop after close")

	secondPayload := []byte("second payload with more bytes")
	if got := tcpRoundTrip(t, listenAddr, secondPayload); !bytes.Equal(got, secondPayload) {
		t.Fatalf("second echo = %q, want %q", got, secondPayload)
	}

	totalBytes := int64(len(firstPayload) + len(secondPayload))
	waitFor(t, 3*time.Second, func() bool {
		snapshot := mustGetRule(t, manager, rule.ID)
		return snapshot.ActiveConns == 0 &&
			snapshot.TotalConns == 2 &&
			snapshot.BytesIn == totalBytes &&
			snapshot.BytesOut == totalBytes
	}, "cumulative TCP counters")

	snapshot := mustGetRule(t, manager, rule.ID)
	if snapshot.RejectedConns != 0 {
		t.Fatalf("RejectedConns = %d, want 0", snapshot.RejectedConns)
	}
	rules, stats, err := manager.Snapshot(context.Background())
	if err != nil {
		t.Fatalf("Snapshot() unexpected error: %v", err)
	}
	if len(rules) != 1 {
		t.Fatalf("Snapshot() returned %d rule(s), want 1", len(rules))
	}
	if stats.TotalRules != 1 || stats.EnabledRules != 1 || stats.ActiveRules != 1 {
		t.Fatalf("stats = %+v, want 1 total/enabled/active rule", stats)
	}
	if stats.TotalBytesIn != totalBytes || stats.TotalBytesOut != totalBytes || stats.TotalConns != 2 {
		t.Fatalf("stats bytes/conns = {%d,%d,%d}, want {%d,%d,2}",
			stats.TotalBytesIn, stats.TotalBytesOut, stats.TotalConns, totalBytes, totalBytes)
	}
	if stats.ActiveConns != 0 {
		t.Fatalf("stats.ActiveConns = %d, want 0", stats.ActiveConns)
	}
}

// TestTCPRuleDeleteAndDisableCloseListener verifies both lifecycle actions release the port.
// TestTCPRuleDeleteAndDisableCloseListener 校验两种生命周期操作都会释放端口。
func TestTCPRuleDeleteAndDisableCloseListener(t *testing.T) {
	cases := []struct {
		name   string
		stop   func(t *testing.T, manager *Manager, id string) error
		verify func(t *testing.T, manager *Manager, id string)
	}{
		{
			name: "delete",
			stop: func(t *testing.T, manager *Manager, id string) error {
				return manager.DeleteRule(context.Background(), id)
			},
			verify: func(t *testing.T, manager *Manager, id string) {
				if _, err := manager.GetRule(context.Background(), id); !errors.Is(err, models.ErrRuleNotFound) {
					t.Fatalf("GetRule(deleted) error = %v, want ErrRuleNotFound", err)
				}
			},
		},
		{
			name: "disable",
			stop: func(t *testing.T, manager *Manager, id string) error {
				rule, err := manager.ToggleRule(context.Background(), id, false)
				if err != nil {
					return err
				}
				if rule.Status != models.StatusInactive {
					t.Fatalf("disabled rule status = %q, want %q", rule.Status, models.StatusInactive)
				}
				return nil
			},
			verify: func(t *testing.T, manager *Manager, id string) {
				if _, err := manager.GetRule(context.Background(), id); err != nil {
					t.Fatalf("GetRule(disabled) unexpected error: %v", err)
				}
			},
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			upstreamHost, upstreamPort := startTCPEcho(t)
			manager := newTestManager(t, testForwardConfig(t), nil)
			listenPort := freeTCPPort(t)
			rule := addTestRule(t, manager, &models.CreateRuleRequest{
				Name:       "tcp-" + testCase.name,
				ListenAddr: "127.0.0.1",
				ListenPort: listenPort,
				Protocol:   models.ProtocolTCP,
				TargetAddr: upstreamHost,
				TargetPort: upstreamPort,
			})

			listenAddr := forwarderPort("127.0.0.1", listenPort)
			if got := tcpRoundTrip(t, listenAddr, []byte("before stop")); string(got) != "before stop" {
				t.Fatalf("echo before stop = %q, want %q", got, "before stop")
			}

			if err := testCase.stop(t, manager, rule.ID); err != nil {
				t.Fatalf("%s unexpected error: %v", testCase.name, err)
			}
			expectDialFailure(t, "127.0.0.1", listenPort, testCase.name+" must close the listener")
			testCase.verify(t, manager, rule.ID)
		})
	}
}

// TestTCPAccessControl verifies deny rejects connections and allow permits them.
// TestTCPAccessControl 校验 deny 拒绝连接、allow 放行连接。
func TestTCPAccessControl(t *testing.T) {
	cases := []struct {
		name          string
		action        models.AccessAction
		defaultAction models.AccessAction
		wantAllowed   bool
	}{
		{name: "deny loopback", action: models.AccessDeny, defaultAction: models.AccessAllow, wantAllowed: false},
		{name: "allow loopback over default deny", action: models.AccessAllow, defaultAction: models.AccessDeny, wantAllowed: true},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			upstreamHost, upstreamPort := startTCPEcho(t)
			controller := newIPAccessController(t, testCase.action, "127.0.0.1", testCase.defaultAction)
			manager := newTestManager(t, testForwardConfig(t), controller)
			listenPort := freeTCPPort(t)
			rule := addTestRule(t, manager, &models.CreateRuleRequest{
				Name:       "tcp-access",
				ListenAddr: "127.0.0.1",
				ListenPort: listenPort,
				Protocol:   models.ProtocolTCP,
				TargetAddr: upstreamHost,
				TargetPort: upstreamPort,
			})
			listenAddr := forwarderPort("127.0.0.1", listenPort)

			if testCase.wantAllowed {
				if got := tcpRoundTrip(t, listenAddr, []byte("allowed")); string(got) != "allowed" {
					t.Fatalf("echo = %q, want %q", got, "allowed")
				}
				waitFor(t, 3*time.Second, func() bool {
					snapshot := mustGetRule(t, manager, rule.ID)
					return snapshot.TotalConns == 1 && snapshot.RejectedConns == 0
				}, "allowed connection counters")
				return
			}

			conn, err := net.DialTimeout("tcp", listenAddr, 2*time.Second)
			if err != nil {
				t.Fatalf("dial denied listener unexpected error: %v", err)
			}
			defer conn.Close()
			if err := conn.SetReadDeadline(time.Now().Add(2 * time.Second)); err != nil {
				t.Fatalf("SetReadDeadline() unexpected error: %v", err)
			}
			buffer := make([]byte, 8)
			if _, err := conn.Read(buffer); err == nil {
				t.Fatal("denied connection unexpectedly returned data")
			}
			waitFor(t, 3*time.Second, func() bool {
				snapshot := mustGetRule(t, manager, rule.ID)
				return snapshot.RejectedConns >= 1 && snapshot.TotalConns == 0
			}, "rejected connection counters")
		})
	}
}

// tcpRoundTrip dials addr, writes payload, and reads the echoed bytes.
// tcpRoundTrip 拨号 addr、写入载荷并读取回显字节。
func tcpRoundTrip(t *testing.T, addr string, payload []byte) []byte {
	t.Helper()
	conn, err := net.DialTimeout("tcp", addr, 2*time.Second)
	if err != nil {
		t.Fatalf("dial %s unexpected error: %v", addr, err)
	}
	defer conn.Close()
	if err := conn.SetDeadline(time.Now().Add(3 * time.Second)); err != nil {
		t.Fatalf("SetDeadline() unexpected error: %v", err)
	}
	if _, err := conn.Write(payload); err != nil {
		t.Fatalf("write payload unexpected error: %v", err)
	}
	echoed := make([]byte, len(payload))
	if _, err := io.ReadFull(conn, echoed); err != nil {
		t.Fatalf("read echo unexpected error: %v", err)
	}
	return echoed
}
