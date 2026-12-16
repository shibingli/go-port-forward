package forward

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/shibingli/go-port-forward/internal/models"
)

// startNamedEcho starts a TCP server that replies with name to one line.
// startNamedEcho 启动一个对单行回复 name 的 TCP 服务。
func startNamedEcho(t *testing.T, name string) (string, int) {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	go func() {
		for {
			conn, acceptErr := listener.Accept()
			if acceptErr != nil {
				return
			}
			go func() {
				defer conn.Close()
				buffer := make([]byte, 32)
				_, _ = conn.Read(buffer)
				_, _ = conn.Write([]byte(name))
			}()
		}
	}()
	return "127.0.0.1", listener.Addr().(*net.TCPAddr).Port
}

// readEchoName dials the forwarded port and reads the backend name.
// readEchoName 连接转发端口并读取后端名称。
func readEchoName(t *testing.T, port int) string {
	t.Helper()
	conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)), 2*time.Second)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(2 * time.Second))
	if _, err := conn.Write([]byte("ping")); err != nil {
		t.Fatalf("write: %v", err)
	}
	buffer := make([]byte, 16)
	n, err := conn.Read(buffer)
	if err != nil {
		t.Fatalf("read: %v", err)
	}
	return string(buffer[:n])
}

// TestTCPGroupRoundRobinAndAutoPort verifies automatic port allocation and L4 balancing.
// TestTCPGroupRoundRobinAndAutoPort 校验自动端口分配与四层负载均衡。
func TestTCPGroupRoundRobinAndAutoPort(t *testing.T) {
	addressA, portA := startNamedEcho(t, "A")
	addressB, portB := startNamedEcho(t, "B")
	manager := newTestManager(t, testForwardConfig(t), nil)
	rule := addTestRule(t, manager, &models.CreateRuleRequest{
		Name:       "tcp-group",
		ListenAddr: "127.0.0.1",
		ListenPort: 0,
		Protocol:   models.ProtocolTCP,
		Backends: []models.Backend{
			{Address: addressA, Port: portA, Weight: 1, Enabled: true},
			{Address: addressB, Port: portB, Weight: 1, Enabled: true},
		},
		LoadBalance: models.LBRoundRobin,
	})
	if rule.ListenPort < 1 || rule.ListenPort > 65535 {
		t.Fatalf("ListenPort = %d, want an allocated port", rule.ListenPort)
	}
	seen := map[string]bool{}
	for attempt := 0; attempt < 4; attempt++ {
		seen[readEchoName(t, rule.ListenPort)] = true
	}
	if !seen["A"] || !seen["B"] {
		t.Fatalf("backends seen = %v, want both A and B", seen)
	}
}

// TestTCPGroupHealthCheckOfflinesBackend verifies active probes remove a dead backend.
// TestTCPGroupHealthCheckOfflinesBackend 校验主动探测会下线故障后端。
func TestTCPGroupHealthCheckOfflinesBackend(t *testing.T) {
	address, port := startNamedEcho(t, "live")
	deadListener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}
	deadPort := deadListener.Addr().(*net.TCPAddr).Port
	_ = deadListener.Close()

	manager := newTestManager(t, testForwardConfig(t), nil)
	rule := addTestRule(t, manager, &models.CreateRuleRequest{
		Name:       "health-group",
		ListenAddr: "127.0.0.1",
		ListenPort: 0,
		Protocol:   models.ProtocolTCP,
		Backends: []models.Backend{
			{Address: address, Port: port, Weight: 1, Enabled: true},
			{Address: "127.0.0.1", Port: deadPort, Weight: 1, Enabled: true},
		},
		LoadBalance: models.LBRoundRobin,
		HealthCheck: &models.HealthCheck{
			Enabled:         true,
			Type:            models.HealthCheckTCP,
			IntervalSeconds: 1,
			TimeoutSeconds:  1,
			FailThreshold:   1,
			RiseThreshold:   1,
		},
	})

	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		manager.mu.RLock()
		set := manager.active[rule.ID]
		manager.mu.RUnlock()
		if set != nil && set.group != nil {
			snapshot := set.group.snapshot()
			down := 0
			for _, backend := range snapshot {
				if !backend.Healthy {
					down++
				}
			}
			if down >= 1 {
				break
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	diagnostics, err := manager.Diagnostics(context.Background())
	if err != nil {
		t.Fatalf("Diagnostics: %v", err)
	}
	if len(diagnostics.Backends) != 2 {
		t.Fatalf("diagnostic backends = %d, want 2", len(diagnostics.Backends))
	}
	hasDown := false
	for _, backend := range diagnostics.Backends {
		if backend.RuleID == rule.ID && !backend.Healthy {
			hasDown = true
		}
	}
	if !hasDown {
		t.Fatalf("diagnostics did not expose a down backend: %+v", diagnostics.Backends)
	}
	for attempt := 0; attempt < 4; attempt++ {
		if name := readEchoName(t, rule.ListenPort); name != "live" {
			t.Fatalf("selected backend = %q, want live", name)
		}
	}
}

// TestHTTPGroupRouting verifies header routing and round-robin fallback.
// TestHTTPGroupRouting 校验按请求头路由与默认轮询。
func TestHTTPGroupRouting(t *testing.T) {
	serverA := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "A")
	}))
	defer serverA.Close()
	serverB := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "B")
	}))
	defer serverB.Close()
	portA, _ := strconv.Atoi(strings.TrimPrefix(serverA.URL, "http://127.0.0.1:"))
	portB, _ := strconv.Atoi(strings.TrimPrefix(serverB.URL, "http://127.0.0.1:"))

	manager := newTestManager(t, testForwardConfig(t), nil)
	rule := addTestRule(t, manager, &models.CreateRuleRequest{
		Name:       "http-group",
		ListenAddr: "127.0.0.1",
		ListenPort: 0,
		Protocol:   models.ProtocolHTTP,
		Backends: []models.Backend{
			{Address: "127.0.0.1", Port: portA, Weight: 1, Enabled: true},
			{Address: "127.0.0.1", Port: portB, Weight: 1, Enabled: true},
		},
		LoadBalance: models.LBRoundRobin,
		HTTPRoutes: []models.HTTPRoute{{
			Name:           "tenant-blue",
			Priority:       10,
			MatchType:      models.HTTPRouteHeader,
			MatchName:      "X-Tenant",
			MatchPattern:   `^blue$`,
			BackendIndexes: []int{1},
		}},
	})
	client := &http.Client{Timeout: 5 * time.Second}
	base := fmt.Sprintf("http://127.0.0.1:%d/", rule.ListenPort)
	get := func(header bool) string {
		request, err := http.NewRequestWithContext(context.Background(), http.MethodGet, base, nil)
		if err != nil {
			t.Fatalf("NewRequest: %v", err)
		}
		if header {
			request.Header.Set("X-Tenant", "blue")
		}
		response, err := client.Do(request)
		if err != nil {
			t.Fatalf("request: %v", err)
		}
		defer func() { _ = response.Body.Close() }()
		body, err := io.ReadAll(response.Body)
		if err != nil {
			t.Fatalf("read body: %v", err)
		}
		return string(body)
	}
	for attempt := 0; attempt < 4; attempt++ {
		if body := get(true); body != "B" {
			t.Fatalf("routed body = %q, want B", body)
		}
	}
	seen := map[string]bool{}
	for attempt := 0; attempt < 4; attempt++ {
		seen[get(false)] = true
	}
	if !seen["A"] || !seen["B"] {
		t.Fatalf("default backends = %v, want both A and B", seen)
	}
}

// TestHTTPBackendHealthProbe verifies HTTP status health checks.
// TestHTTPBackendHealthProbe 校验 HTTP 状态健康检查。
func TestHTTPBackendHealthProbe(t *testing.T) {
	healthy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer healthy.Close()
	unhealthy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer unhealthy.Close()
	rule := &models.ForwardRule{
		Protocol: models.ProtocolHTTP,
		HealthCheck: &models.HealthCheck{
			Enabled:         true,
			Type:            models.HealthCheckHTTP,
			Path:            "/",
			Method:          "GET",
			ExpectedStatus:  []int{204},
			IntervalSeconds: 10,
			TimeoutSeconds:  2,
			FailThreshold:   1,
			RiseThreshold:   1,
		},
		Backends: []models.Backend{
			{ID: models.NewID(), Address: "127.0.0.1", Port: portFromURL(t, healthy.URL), Weight: 1, Enabled: true},
			{ID: models.NewID(), Address: "127.0.0.1", Port: portFromURL(t, unhealthy.URL), Weight: 1, Enabled: true},
		},
	}
	group := newBackendGroup(rule)
	defer group.close()
	if err := group.probe(context.Background(), group.entries[0]); err != nil {
		t.Fatalf("healthy probe error = %v", err)
	}
	if err := group.probe(context.Background(), group.entries[1]); err == nil {
		t.Fatal("unhealthy probe error = nil, want status error")
	}
}

// portFromURL extracts the TCP port from an httptest URL.
// portFromURL 从 httptest URL 提取 TCP 端口。
func portFromURL(t *testing.T, raw string) int {
	t.Helper()
	_, portText, err := net.SplitHostPort(strings.TrimPrefix(raw, "http://"))
	if err != nil {
		t.Fatalf("SplitHostPort(%q): %v", raw, err)
	}
	port, err := strconv.Atoi(portText)
	if err != nil {
		t.Fatalf("Atoi(%q): %v", portText, err)
	}
	return port
}

// TestWeightedRoundRobinDistribution verifies weight expansion.
// TestWeightedRoundRobinDistribution 校验权重展开。
func TestWeightedRoundRobinDistribution(t *testing.T) {
	rule := &models.ForwardRule{
		Protocol:    models.ProtocolTCP,
		LoadBalance: models.LBWeightedRoundRobin,
		Backends: []models.Backend{
			{ID: models.NewID(), Address: "127.0.0.1", Port: 9001, Weight: 1, Enabled: true},
			{ID: models.NewID(), Address: "127.0.0.1", Port: 9002, Weight: 3, Enabled: true},
		},
	}
	group := newBackendGroup(rule)
	counts := map[string]int{}
	for attempt := 0; attempt < 4; attempt++ {
		entry, err := group.selectBackend(netip.Addr{}, nil)
		if err != nil {
			t.Fatalf("selectBackend: %v", err)
		}
		counts[entry.model.Address+":"+strconv.Itoa(entry.model.Port)]++
		group.release(entry)
	}
	if counts["127.0.0.1:9001"] != 1 || counts["127.0.0.1:9002"] != 3 {
		t.Fatalf("weighted distribution = %v, want 1:3", counts)
	}
}

// TestWeightedSubsetStable verifies filtered backends do not distort weights.
// TestWeightedSubsetStable 校验被过滤后端不会扭曲权重。
func TestWeightedSubsetStable(t *testing.T) {
	rule := &models.ForwardRule{
		Protocol:    models.ProtocolTCP,
		LoadBalance: models.LBWeightedRoundRobin,
		Backends: []models.Backend{
			{ID: models.NewID(), Address: "127.0.0.1", Port: 9001, Weight: 1, Enabled: true},
			{ID: models.NewID(), Address: "127.0.0.1", Port: 9002, Weight: 1, Enabled: true},
			{ID: models.NewID(), Address: "127.0.0.1", Port: 9003, Weight: 1, Enabled: true},
		},
	}
	group := newBackendGroup(rule)
	group.entries[1].healthy.Store(false)
	counts := map[int]int{}
	for attempt := 0; attempt < 6; attempt++ {
		entry, err := group.selectBackend(netip.Addr{}, nil)
		if err != nil {
			t.Fatalf("selectBackend: %v", err)
		}
		counts[entry.model.Port]++
		group.release(entry)
	}
	if counts[9002] != 0 || counts[9001] != counts[9003] || counts[9001] != 3 {
		t.Fatalf("weighted subset counts = %v, want 9001=3 9003=3", counts)
	}
}

// TestLeastConnTieRotation verifies serial traffic rotates among tied backends.
// TestLeastConnTieRotation 校验串行流量在平局后端间轮转。
func TestLeastConnTieRotation(t *testing.T) {
	rule := &models.ForwardRule{
		Protocol:    models.ProtocolTCP,
		LoadBalance: models.LBLeastConn,
		Backends: []models.Backend{
			{ID: models.NewID(), Address: "127.0.0.1", Port: 9001, Weight: 1, Enabled: true},
			{ID: models.NewID(), Address: "127.0.0.1", Port: 9002, Weight: 1, Enabled: true},
		},
	}
	group := newBackendGroup(rule)
	counts := map[int]int{}
	for attempt := 0; attempt < 4; attempt++ {
		entry, err := group.selectBackend(netip.Addr{}, nil)
		if err != nil {
			t.Fatalf("selectBackend: %v", err)
		}
		counts[entry.model.Port]++
		group.release(entry)
	}
	if counts[9001] != 2 || counts[9002] != 2 {
		t.Fatalf("least-conn tie counts = %v, want 2/2", counts)
	}
}

// TestBackendGroupAlgorithms verifies hash and least-connection selection.
// TestBackendGroupAlgorithms 校验哈希与最少连接选择。
func TestBackendGroupAlgorithms(t *testing.T) {
	rule := &models.ForwardRule{
		Protocol:    models.ProtocolTCP,
		LoadBalance: models.LBLeastConn,
		Backends: []models.Backend{
			{ID: models.NewID(), Address: "127.0.0.1", Port: 9001, Weight: 1, Enabled: true},
			{ID: models.NewID(), Address: "127.0.0.1", Port: 9002, Weight: 1, Enabled: true},
		},
	}
	group := newBackendGroup(rule)
	group.entries[0].inflight.Store(3)
	selected, err := group.selectBackend(netip.MustParseAddr("127.0.0.1"), nil)
	if err != nil {
		t.Fatalf("selectBackend: %v", err)
	}
	if selected != group.entries[1] {
		t.Fatalf("least-conn selected %+v, want second backend", selected.model)
	}
	group.release(selected)

	rule.LoadBalance = models.LBIPHash
	hashGroup := newBackendGroup(rule)
	first, err := hashGroup.selectBackend(netip.MustParseAddr("192.0.2.10"), nil)
	if err != nil {
		t.Fatalf("hash select: %v", err)
	}
	hashGroup.release(first)
	second, err := hashGroup.selectBackend(netip.MustParseAddr("192.0.2.10"), nil)
	if err != nil {
		t.Fatalf("hash select second: %v", err)
	}
	hashGroup.release(second)
	if first != second {
		t.Fatal("ip_hash selected different backends for one client")
	}
}
