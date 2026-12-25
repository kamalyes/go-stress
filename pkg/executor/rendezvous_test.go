package executor

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sort"
	"sync"
	"testing"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func rendezvousFor(size int, timeout time.Duration) *Rendezvous {
	return NewRendezvous([]config.APIConfig{{Name: "buy", Rendezvous: &config.RendezvousConfig{Size: size, Timeout: timeout}}})
}

// arriveAll n 个 worker 同时到达，返回各自是否被放行
func arriveAll(ctx context.Context, r *Rendezvous, n int) []bool {
	out := make([]bool, n)
	var wg sync.WaitGroup
	for i := range n {
		wg.Add(1)
		go func() {
			defer wg.Done()
			out[i] = r.Arrive(ctx, "buy")
		}()
	}
	wg.Wait()
	return out
}

// TestRendezvousReleasesFullBatch 到齐即放行，批数与人数记账
func TestRendezvousReleasesFullBatch(t *testing.T) {
	r := rendezvousFor(3, time.Minute)
	assert.Equal(t, []bool{true, true, true}, arriveAll(context.Background(), r, 3))
	assert.Equal(t, []bool{true, true, true, true, true, true}, arriveAll(context.Background(), r, 6))
	s := r.Sums()
	require.Len(t, s, 1)
	assert.Equal(t, uint64(3), s[0].Batches)
	assert.Equal(t, uint64(3), s[0].Full)
	assert.Equal(t, uint64(9), s[0].Arrivals)
	assert.Zero(t, s[0].TimedOut)

	assert.True(t, r.Arrive(context.Background(), "other"), "没配集合点的接口直接放行")
	var none *Rendezvous
	assert.True(t, none.Arrive(context.Background(), "buy"))
	assert.Nil(t, NewRendezvous([]config.APIConfig{{Name: "x"}}))
}

// TestRendezvousTimesOut 凑不齐时等到超时，已到的一起放行
func TestRendezvousTimesOut(t *testing.T) {
	r := rendezvousFor(5, 60*time.Millisecond)
	start := time.Now()
	assert.Equal(t, []bool{true, true}, arriveAll(context.Background(), r, 2))
	assert.GreaterOrEqual(t, time.Since(start), 60*time.Millisecond)
	s := r.Sums()[0]
	assert.Equal(t, uint64(1), s.TimedOut)
	assert.Equal(t, uint64(2), s.Arrivals)
	assert.GreaterOrEqual(t, s.GatherMax, uint64(60*time.Millisecond))
}

// TestRendezvousCancelLeaves 等待中被取消的离队，不占这批的名额
func TestRendezvousCancelLeaves(t *testing.T) {
	r := rendezvousFor(2, time.Minute)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan bool)
	go func() { done <- r.Arrive(ctx, "buy") }()
	time.Sleep(20 * time.Millisecond)
	cancel()
	assert.False(t, <-done)

	// 离队之后还要再到两个才凑齐一批
	assert.Equal(t, []bool{true, true}, arriveAll(context.Background(), r, 2))
	s := r.Sums()[0]
	assert.Equal(t, uint64(1), s.Batches)
	assert.Equal(t, uint64(2), s.Arrivals)
}

// TestRendezvousRunBurst 整轮跑：每批请求几乎同时到达服务端，报告记下批数
func TestRendezvousRunBurst(t *testing.T) {
	var mu sync.Mutex
	var arrivals []time.Time
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		arrivals = append(arrivals, time.Now())
		mu.Unlock()
		// 各 worker 节奏被打散：没有集合点时请求不会扎堆
		time.Sleep(time.Duration(len(r.URL.Path)%7) * time.Millisecond)
	}))
	defer srv.Close()

	cfg := config.DefaultConfig()
	cfg.Timeout = 5 * time.Second
	cfg.Concurrency = 8
	cfg.Requests = 5
	cfg.Advanced.DisableRealtime = true
	cfg.ThinkTime = &config.ThinkTimeConfig{Type: config.ThinkTimeUniform, Delay: 5 * time.Millisecond, Range: 55 * time.Millisecond}
	cfg.APIs = []config.APIConfig{{Name: "buy", URL: srv.URL + "/buy", Method: http.MethodGet,
		Rendezvous: &config.RendezvousConfig{Size: 8, Timeout: 5 * time.Second}}}

	result := RunTask(RunOptions{
		Logger: logger.NewEmptyLogger(), StorageMode: StorageModeMemory,
		NoReport: true, NoPrint: true, NoWait: true,
		ConfigFunc: func() *config.Config { return cfg },
	})
	require.NoError(t, result.Error)
	require.Len(t, arrivals, 40)

	// 按到达时间排序，每 8 个一批，批内跨度远小于思考时间的随机范围
	sort.Slice(arrivals, func(i, j int) bool { return arrivals[i].Before(arrivals[j]) })
	for b := 0; b < 5; b++ {
		spread := arrivals[b*8+7].Sub(arrivals[b*8])
		assert.Less(t, spread, 25*time.Millisecond, "第 %d 批应几乎同时到达", b+1)
	}

	require.Len(t, result.Report.Rendezvous, 1)
	rv := result.Report.Rendezvous[0]
	assert.Equal(t, uint64(5), rv.Batches)
	assert.Equal(t, uint64(5), rv.Full)
	assert.Equal(t, 8.0, rv.AvgBatch)
	assert.False(t, rv.Weak)
}
