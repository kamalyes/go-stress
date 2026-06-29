package executor

import (
	"context"
	"testing"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/pkg/statistics"
	"github.com/kamalyes/go-stress/pkg/storage"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// autoscaleRun 按时长定速跑一轮：每个请求固定耗时 latency，返回发压记账
func autoscaleRun(t *testing.T, workers, maxWorkers uint64, qps float64, latency, dur time.Duration) statistics.PacingSums {
	t.Helper()
	log := logger.NewEmptyLogger()
	store := storage.NewMemoryStorage("test", log)
	t.Cleanup(func() { _ = store.Close() })
	limiter := NewRateLimiter(qps)
	s := NewScheduler(SchedulerConfig{
		WorkerCount: workers, MaxWorkers: maxWorkers,
		ClientPool: NewClientPool(func() (Client, error) { return stubClient{}, nil }),
		Handler: func(ctx context.Context, req *Request) (*Response, error) {
			time.Sleep(latency)
			return &Response{StatusCode: 200}, nil
		},
		Collector:   statistics.NewCollector(store, log),
		APISelector: NewRoundRobinSelector([]config.APIConfig{{Name: "echo", URL: "ws://localhost/ws"}}),
		VarResolver: config.NewVariableResolver(), Logger: log,
		Limiter: limiter,
	})
	ctx, cancel := context.WithTimeout(context.Background(), dur)
	defer cancel()
	_ = s.Run(ctx)
	return limiter.Pacing()
}

// TestAutoscaleCatchesUp 2 个 worker、每请求 20ms 最多只能发 100 QPS；
// 给出上限后应自动加到够发 400 QPS，后半程不再少发
func TestAutoscaleCatchesUp(t *testing.T) {
	p := autoscaleRun(t, 2, 40, 400, 20*time.Millisecond, 3*time.Second)
	require.Positive(t, p.Scaled)
	assert.LessOrEqual(t, p.Scaled, uint64(38))
	// 按速率比例一两轮就能追上，总放行量应接近 400 × 3
	assert.Greater(t, p.Issued, uint64(1000))
}

// TestAutoscaleRespectsCap 上限封顶：追加量不超过 max - concurrency
func TestAutoscaleRespectsCap(t *testing.T) {
	p := autoscaleRun(t, 2, 4, 400, 20*time.Millisecond, 2*time.Second)
	assert.Equal(t, uint64(2), p.Scaled)
}

// TestAutoscaleIdleWhenEnough 并发充足时一个都不加
func TestAutoscaleIdleWhenEnough(t *testing.T) {
	p := autoscaleRun(t, 10, 40, 100, 5*time.Millisecond, 2*time.Second)
	assert.Zero(t, p.Scaled)
}

func TestWorkersNeeded(t *testing.T) {
	assert.Equal(t, uint64(5), workersNeeded(2, 200, 100))   // 2×2×1.2=4.8→5
	assert.Equal(t, uint64(8), workersNeeded(2, 1000, 100))  // 需要 24，单轮封顶 8
	assert.Equal(t, uint64(8), workersNeeded(2, 400, 0))     // 一个都没放出去：直接翻四倍
	assert.Equal(t, uint64(12), workersNeeded(10, 100, 100)) // 已跟上但仍迟发：余量 1.2 倍
}

func TestBehindSchedule(t *testing.T) {
	assert.False(t, behindSchedule(statistics.PacingSums{}))
	assert.False(t, behindSchedule(statistics.PacingSums{Issued: 100, Late: 5}))
	assert.True(t, behindSchedule(statistics.PacingSums{Issued: 100, Late: 6}))
	assert.True(t, behindSchedule(statistics.PacingSums{Issued: 100, Dropped: 1}))
}
