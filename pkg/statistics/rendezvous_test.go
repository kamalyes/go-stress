package statistics

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestRendezvousReport 到齐率、平均人数与集合时长；到齐率低于 90% 判尖峰不足
func TestRendezvousReport(t *testing.T) {
	assert.Nil(t, RendezvousReport(nil))
	assert.Nil(t, RendezvousReport([]RendezvousSums{{API: "idle"}}), "没有放行记录不出结果")

	got := RendezvousReport([]RendezvousSums{
		{API: "pay", Size: 10, Batches: 10, Full: 8, TimedOut: 2, Arrivals: 90, GatherNs: uint64(10 * 50 * time.Millisecond), GatherMax: uint64(2 * time.Second)},
		{API: "buy", Size: 20, Batches: 4, Full: 4, Arrivals: 80, GatherNs: uint64(4 * 30 * time.Millisecond), GatherMax: uint64(40 * time.Millisecond)},
	})
	require.Len(t, got, 2)
	buy, pay := got[0], got[1]
	assert.Equal(t, "buy", buy.API, "按接口名排序")
	assert.Equal(t, 100.0, buy.FullRate)
	assert.Equal(t, 20.0, buy.AvgBatch)
	assert.Equal(t, 30.0, buy.AvgGatherMs)
	assert.False(t, buy.Weak)

	assert.Equal(t, 80.0, pay.FullRate)
	assert.Equal(t, 9.0, pay.AvgBatch)
	assert.Equal(t, 2000.0, pay.MaxGatherMs)
	assert.True(t, pay.Weak)
}

// TestRendezvousDelta 只上报有新批次的接口；最大值沿用当前值
func TestRendezvousDelta(t *testing.T) {
	prev := map[string]RendezvousSums{"buy": {API: "buy", Batches: 2, Full: 2, Arrivals: 20, GatherMax: 5}}
	cur := []RendezvousSums{
		{API: "buy", Batches: 5, Full: 4, TimedOut: 1, Arrivals: 48, GatherMax: 9},
		{API: "pay", Batches: 0},
	}
	d := RendezvousDelta(cur, prev)
	require.Len(t, d, 1)
	assert.Equal(t, RendezvousSums{API: "buy", Batches: 3, Full: 2, TimedOut: 1, Arrivals: 28, GatherMax: 9}, d[0])
	assert.Empty(t, RendezvousDelta(cur[:1], map[string]RendezvousSums{"buy": cur[0]}))
}
