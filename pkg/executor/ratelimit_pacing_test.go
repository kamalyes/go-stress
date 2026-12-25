package executor

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

// TestPacingSufficient 并发足够时请求按计划时刻放行：不迟发、不少发
func TestPacingSufficient(t *testing.T) {
	lim := NewRateLimiter(200)
	ctx, cancel := context.WithTimeout(context.Background(), 500*time.Millisecond)
	defer cancel()

	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for released(lim, ctx) {
			}
		}()
	}
	wg.Wait()

	p := lim.Pacing()
	assert.Greater(t, p.Issued, uint64(50))
	assert.Zero(t, p.Dropped)
	assert.LessOrEqual(t, float64(p.Late)/float64(p.Issued), 0.05, "并发充足时迟发应极少：%+v", p)
}

// TestPacingInsufficient 单个调用方每次请求耗时 20ms，跟不上 500 QPS：必然迟发且少发
func TestPacingInsufficient(t *testing.T) {
	lim := NewRateLimiter(500)
	ctx, cancel := context.WithTimeout(context.Background(), 400*time.Millisecond)
	defer cancel()
	for released(lim, ctx) {
		time.Sleep(20 * time.Millisecond)
	}

	p := lim.Pacing()
	assert.Greater(t, p.Late, uint64(0))
	assert.Greater(t, p.Dropped, uint64(0), "落后超过 10 个间隔后要记少发")
	assert.GreaterOrEqual(t, time.Duration(p.LagMaxNs), 10*time.Millisecond)
}
