package web

import (
	"net/http"
	"runtime/metrics"
	"time"

	"github.com/shibingli/ydx/router"
	"github.com/shibingli/ydx/sysinfo"

	"github.com/shibingli/go-port-forward/internal/models"
)

// diagnostics handles GET /diagnostics.
// diagnostics 处理 GET /diagnostics。
func (s *Server) diagnostics(c *router.Ctx) {
	managerDiagnostics, err := s.rules.Diagnostics(c.Request.Context())
	if err != nil {
		s.writeAPIError(c, err)
		return
	}
	writeOK(c, http.StatusOK, models.DiagnosticsResponse{
		Timestamp: time.Now().UTC(),
		Runtime:   collectRuntimeDiagnostics(),
		Manager:   *managerDiagnostics,
		Pool:      s.rules.PoolStats(),
	}, "")
}

// collectRuntimeDiagnostics reads runtime/metrics without triggering a GC or STW pause.
// collectRuntimeDiagnostics 读取 runtime/metrics，不触发 GC 或 STW 暂停。
func collectRuntimeDiagnostics() models.RuntimeDiagnostics {
	samples := []metrics.Sample{
		{Name: "/sched/goroutines:goroutines"},
		{Name: "/sched/goroutines/running:goroutines"},
		{Name: "/sched/goroutines/runnable:goroutines"},
		{Name: "/sched/goroutines/waiting:goroutines"},
		{Name: "/sched/goroutines/not-in-go:goroutines"},
		{Name: "/sched/threads/total:threads"},
		{Name: "/memory/classes/heap/objects:bytes"},
		{Name: "/memory/classes/heap/free:bytes"},
		{Name: "/gc/heap/objects:objects"},
		{Name: "/gc/cycles/total:gc-cycles"},
		{Name: "/gc/pauses:seconds"},
	}
	metrics.Read(samples)
	diagnostics := models.RuntimeDiagnostics{
		Goroutines:           int(sampleUint64(samples[0])),
		GoroutinesRunning:    sampleUint64(samples[1]),
		GoroutinesRunnable:   sampleUint64(samples[2]),
		GoroutinesWaiting:    sampleUint64(samples[3]),
		GoroutinesSyscall:    sampleUint64(samples[4]),
		ThreadsLive:          sampleUint64(samples[5]),
		HeapAllocBytes:       sampleUint64(samples[6]),
		HeapInuseBytes:       sampleUint64(samples[6]) + sampleUint64(samples[7]),
		HeapObjects:          sampleUint64(samples[8]),
		NumGC:                uint32(sampleUint64(samples[9])),
		PauseTotalNs:         uint64(sampleHistogramSum(samples[10]) * 1e9),
		NumCPU:               sysinfo.NumCPU(),
		GOMAXPROCS:           sysinfo.GOMAXPROCS(),
		MemoryTotalBytes:     sysinfo.MemoryTotal(),
		MemoryAvailableBytes: sysinfo.MemoryAvailable(),
	}
	return diagnostics
}

// sampleUint64 returns a uint64 metric value or zero.
// sampleUint64 返回 uint64 指标值或零。
func sampleUint64(sample metrics.Sample) uint64 {
	if sample.Value.Kind() == metrics.KindUint64 {
		return sample.Value.Uint64()
	}
	return 0
}

// sampleHistogramSum returns the approximate sum of a float64 histogram.
// sampleHistogramSum 返回 float64 直方图的近似总和。
func sampleHistogramSum(sample metrics.Sample) float64 {
	if sample.Value.Kind() != metrics.KindFloat64Histogram {
		return 0
	}
	histogram := sample.Value.Float64Histogram()
	if histogram == nil {
		return 0
	}
	var total float64
	for index, count := range histogram.Counts {
		if count == 0 || index+1 >= len(histogram.Buckets) {
			continue
		}
		midpoint := (histogram.Buckets[index] + histogram.Buckets[index+1]) / 2
		total += float64(count) * midpoint
	}
	return total
}
