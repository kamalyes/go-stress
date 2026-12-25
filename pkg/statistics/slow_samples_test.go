/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-12-25 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-12-25 00:00:00
 * @FilePath: \go-stress\pkg\statistics\slow_samples_test.go
 * @Description: 最慢请求样本测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package statistics

import (
	"fmt"
	"math/rand"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kamalyes/go-stress/pkg/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func slowResult(id int, d time.Duration) *types.RequestResult {
	return &types.RequestResult{
		ID: fmt.Sprintf("r%d", id), APIName: "api", Method: "GET", URL: "http://x/y", StatusCode: 200, Success: true,
		Duration: d, Timestamp: time.UnixMilli(1_700_000_000_000 + int64(id)), ResponseBody: strings.Repeat("z", 1000),
	}
}

func TestSlowTopKeepsSlowest(t *testing.T) {
	top := NewSlowTop(false)
	perm := rand.New(rand.NewSource(1)).Perm(500)
	for _, i := range perm {
		top.Offer(slowResult(i, time.Duration(i+1)*time.Millisecond))
	}
	got := top.Snapshot()
	require.Len(t, got, SlowSampleCapacity)
	for i, s := range got {
		assert.Equal(t, float64(500-i), s.DurationMs, "降序且恰好是最慢的 10 条")
	}
	assert.Equal(t, int64(491*time.Millisecond), top.threshold.Load())
	assert.LessOrEqual(t, len(got[0].Response), slowSampleBodyLimit+3, "响应片段已裁剪")
	assert.Contains(t, got[0].Curl, "http://x/y")

	top.Offer(&types.RequestResult{ID: "skip", Duration: time.Hour, Skipped: true})
	assert.Equal(t, 500.0, top.Snapshot()[0].DurationMs, "跳过的请求不进榜")
}

func TestSlowTopDrainOnlyNewAndStillListed(t *testing.T) {
	top := NewSlowTop(true)
	for i := 1; i <= 12; i++ {
		top.Offer(slowResult(i, time.Duration(i)*time.Millisecond))
	}
	first := top.Drain()
	require.Len(t, first, SlowSampleCapacity, "被挤出的 r1、r2 不再上报")
	for _, s := range first {
		assert.NotContains(t, []string{"r1", "r2"}, s.ID)
	}
	assert.Nil(t, top.Drain(), "没有新进榜就不发")

	top.Offer(slowResult(99, 3*time.Millisecond)) // 不比第 10 名（3ms）慢
	assert.Nil(t, top.Drain())
	top.Offer(slowResult(100, 50*time.Millisecond))
	got := top.Drain()
	require.Len(t, got, 1)
	assert.Equal(t, "r100", got[0].ID)

	top.Reset()
	assert.Nil(t, top.Snapshot())
	top.Offer(slowResult(1, time.Millisecond))
	assert.Len(t, top.Snapshot(), 1, "重置后门槛归零")
}

// TestSlowTopMergeFromSlaves 各节点增量合并后等于把全部请求放在一起取前 10
func TestSlowTopMergeFromSlaves(t *testing.T) {
	master := NewSlowTop(false)
	all := NewSlowTop(false)
	for node := 0; node < 3; node++ {
		slave := NewSlowTop(true)
		for w := 0; w < 20; w++ { // 20 个上报窗口
			for i := 0; i < 50; i++ {
				id := node*100000 + w*100 + i
				r := slowResult(id, time.Duration(rand.Intn(100000))*time.Microsecond)
				slave.Offer(r)
				all.Offer(r)
			}
			master.Merge(slave.Drain())
		}
	}
	assert.Equal(t, all.Snapshot(), master.Snapshot())
}

func TestSlowTopConcurrent(t *testing.T) {
	top := NewSlowTop(true)
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < 2000; i++ {
				top.Offer(slowResult(g*10000+i, time.Duration(g*10000+i)*time.Microsecond))
				if i%100 == 0 {
					top.Drain()
				}
			}
		}(g)
	}
	wg.Wait()
	got := top.Snapshot()
	require.Len(t, got, SlowSampleCapacity)
	assert.Equal(t, float64(71999)/1000, got[0].DurationMs)
}

func TestSlowPhaseAndVerdict(t *testing.T) {
	wait := SlowSample{API: "a", Success: true, DurationMs: 100, Traced: true, WaitMs: 80, ConnectMs: 5}
	conn := SlowSample{API: "b", DurationMs: 100, Traced: true, BlockedMs: 75, ConnectMs: 70, WaitMs: 10}
	mixed := SlowSample{API: "a", DurationMs: 100, Traced: true, WaitMs: 40, BlockedMs: 40, ConnectMs: 40}
	assert.Equal(t, SlowPhaseWait, wait.Phase())
	assert.Equal(t, SlowPhaseConnect, conn.Phase())
	assert.Equal(t, SlowPhaseUnknown, mixed.Phase(), "没有哪段过半")
	assert.Equal(t, SlowPhaseUnknown, SlowSample{DurationMs: 100, WaitMs: 90}.Phase(), "没有分阶段数据")
	assert.Equal(t, SlowPhaseQueue, SlowSample{DurationMs: 100, Traced: true, BlockedMs: 80, ConnectMs: 5}.Phase(), "等连接但不是握手慢：连接池不够")

	v := SlowVerdictOf([]SlowSample{wait, wait, wait, conn, mixed})
	require.NotNil(t, v)
	assert.Equal(t, SlowPhaseWait, v.Phase)
	assert.Equal(t, 3, v.PhaseCount)
	assert.Equal(t, "a", v.API)
	assert.Equal(t, 4, v.APICount)
	assert.Equal(t, 2, v.Failed)
	assert.Nil(t, SlowVerdictOf([]SlowSample{wait, conn}), "少于 3 条不下结论")

	single := SlowVerdictOf([]SlowSample{wait, wait, wait})
	assert.Empty(t, single.API, "只有一个接口时不说集中在它")
}

func BenchmarkSlowTopOfferBelowThreshold(b *testing.B) {
	top := NewSlowTop(false)
	for i := 0; i < SlowSampleCapacity; i++ {
		top.Offer(slowResult(i, time.Second))
	}
	r := slowResult(0, time.Millisecond)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		top.Offer(r)
	}
}

// BenchmarkSlowTopOfferWorstCase 耗时单调上涨（如泄漏）时每条都进榜
func BenchmarkSlowTopOfferWorstCase(b *testing.B) {
	top := NewSlowTop(false)
	rs := make([]*types.RequestResult, 1024)
	for i := range rs {
		rs[i] = slowResult(i, 0)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		r := rs[i&1023]
		r.Duration = time.Duration(i+1) * time.Microsecond
		top.Offer(r)
	}
}

func TestSlowLine(t *testing.T) {
	samples := []SlowSample{{API: "order", DurationMs: 2345, TraceID: "abc"}, {API: "order", DurationMs: 900}}
	v := &SlowVerdict{Phase: SlowPhaseWait, PhaseCount: 8, Total: 10, API: "order", APICount: 7}
	_, cn := stringsFor(ReportLangZhCN)
	assert.Equal(t, "最慢一条 2.35s（order，追踪 ID abc）；8/10 条主要耗在等待首字节（服务端处理）；7/10 条来自接口 order", slowLine(cn, samples, v))
	_, tw := stringsFor(ReportLangZhTW)
	assert.Contains(t, slowLine(tw, samples, v), "8/10 條主要耗在等待首位元組")
	_, en := stringsFor(ReportLangEn)
	assert.Contains(t, slowLine(en, samples, v), "8 of 10 spent most time in waiting for the first byte")
	assert.Equal(t, "最慢一条 900ms（order）", slowLine(cn, samples[1:], nil))
	assert.Empty(t, slowLine(cn, nil, nil))
}
