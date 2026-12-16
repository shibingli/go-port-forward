package forward

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"testing"

	"github.com/shibingli/go-port-forward/internal/models"
)

// BenchmarkSanitizeForwardRequestHeaders measures the per-request header path.
// BenchmarkSanitizeForwardRequestHeaders 测量每请求头净化路径。
func BenchmarkSanitizeForwardRequestHeaders(b *testing.B) {
	request := httptest.NewRequest(http.MethodGet, "http://example.test/api", nil)
	request.Header.Set("Accept", "application/json")
	request.Header.Set("X-Custom", "value")
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		sanitizeForwardRequestHeaders(request, false)
	}
}

// BenchmarkHeaderProtocolDetection measures WebSocket/SSE header checks.
// BenchmarkHeaderProtocolDetection 测量 WebSocket/SSE 头检测。
func BenchmarkHeaderProtocolDetection(b *testing.B) {
	request := httptest.NewRequest(http.MethodGet, "http://example.test/api", nil)
	request.Header.Set("Accept", "application/json")
	request.Header.Set("Connection", "keep-alive")
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = isWebSocketUpgrade(request)
		_ = isSSERequest(request)
	}
}

// BenchmarkBackendSelectRoundRobin measures the group hot path.
// BenchmarkBackendSelectRoundRobin 测量群组热路径。
func BenchmarkBackendSelectRoundRobin(b *testing.B) {
	group := benchmarkGroup(models.LBRoundRobin, 4)
	request := httptest.NewRequest(http.MethodGet, "http://example.test/api", nil)
	clientIP := netip.MustParseAddr("192.0.2.10")
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		entry, err := group.selectBackend(clientIP, request)
		if err != nil {
			b.Fatal(err)
		}
		group.release(entry)
	}
}

// BenchmarkBackendSelectLeastConn measures least-conn selection without the old lock.
// BenchmarkBackendSelectLeastConn 测量移除旧锁后的最少连接选择。
func BenchmarkBackendSelectLeastConn(b *testing.B) {
	group := benchmarkGroup(models.LBLeastConn, 4)
	request := httptest.NewRequest(http.MethodGet, "http://example.test/api", nil)
	clientIP := netip.MustParseAddr("192.0.2.10")
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		entry, err := group.selectBackend(clientIP, request)
		if err != nil {
			b.Fatal(err)
		}
		group.release(entry)
	}
}

// benchmarkGroup builds a healthy in-memory group for benchmarks.
// benchmarkGroup 为基准测试构建健康的群组。
func benchmarkGroup(algorithm models.LBAlgorithm, count int) *backendGroup {
	group := &backendGroup{algorithm: algorithm, byID: make(map[string]*backendEntry, count)}
	for index := 0; index < count; index++ {
		entry := &backendEntry{
			model: models.Backend{
				ID:      "backend-" + string(rune('a'+index)),
				Address: "127.0.0.1",
				Port:    9000 + index,
				Weight:  1,
				Enabled: true,
			},
		}
		entry.healthy.Store(true)
		group.entries = append(group.entries, entry)
		group.byID[entry.model.ID] = entry
	}
	return group
}
