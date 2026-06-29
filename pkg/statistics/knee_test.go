package statistics

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// series 按给定的每秒请求数、P95 与错误数造时序；末尾追加一个零头窗口
func series(qps []float64, p95 []float64, errs []uint64) *TimeSeriesData {
	ts := &TimeSeriesData{IntervalSec: 1}
	for i := range qps {
		ts.Points = append(ts.Points, TimeSeriesPoint{
			T: 1000 + int64(i), Req: uint64(qps[i]), QPS: qps[i], P95: p95[i], Err: errs[i],
		})
	}
	ts.Points = append(ts.Points, TimeSeriesPoint{T: 1000 + int64(len(qps)), Req: 1, QPS: 4, P95: 9999})
	return ts
}

func TestDetectKneeLatency(t *testing.T) {
	// 爬坡：前 10 秒 P95 稳在 20ms，第 10 秒起飙到 200ms 并持续
	qps := []float64{100, 200, 300, 400, 500, 600, 700, 800, 900, 1000, 1050, 1060, 1055, 1058}
	p95 := []float64{20, 21, 19, 20, 22, 20, 21, 23, 22, 210, 260, 300, 320, 330}
	k := DetectKnee(series(qps, p95, make([]uint64, len(qps))))
	require.NotNil(t, k)
	require.True(t, k.Found)
	assert.Equal(t, "latency", k.Reason)
	assert.EqualValues(t, 9, k.AtSec)
	assert.InDelta(t, 800, k.QPS, 0.01) // 第 7~9 秒平均
	assert.InDelta(t, 20, k.BaselineP95, 0.01)
	assert.InDelta(t, 260, k.P95, 0.01)
	assert.InDelta(t, 1057.67, k.PeakQPS, 0.01)
}

func TestDetectKneeErrors(t *testing.T) {
	qps := []float64{500, 500, 500, 500, 500, 500, 500, 500, 500, 500}
	p95 := []float64{30, 30, 30, 30, 30, 30, 30, 30, 30, 30}
	errs := []uint64{0, 0, 0, 0, 0, 0, 50, 60, 70, 80}
	k := DetectKnee(series(qps, p95, errs))
	require.NotNil(t, k)
	require.True(t, k.Found)
	assert.Equal(t, "errors", k.Reason)
	assert.EqualValues(t, 6, k.AtSec)
	assert.InDelta(t, 12, k.ErrRate, 0.01)
}

func TestDetectKneeNoise(t *testing.T) {
	// 单个毛刺与最后的零头都不算拐点
	qps := []float64{500, 500, 500, 500, 500, 500, 500, 500, 500, 500}
	p95 := []float64{30, 31, 29, 400, 30, 30, 31, 400, 400, 30}
	k := DetectKnee(series(qps, p95, make([]uint64, len(qps))))
	require.NotNil(t, k)
	assert.False(t, k.Found)
	assert.InDelta(t, 500, k.PeakQPS, 0.01)
}

func TestDetectKneeTooShort(t *testing.T) {
	assert.Nil(t, DetectKnee(nil))
	assert.Nil(t, DetectKnee(series([]float64{1, 2, 3}, []float64{1, 1, 1}, []uint64{0, 0, 0})))
}

// TestDetectKneeWorstAPI 拐点归因到涨幅最大的接口
func TestDetectKneeWorstAPI(t *testing.T) {
	qps := []float64{100, 200, 300, 400, 500, 600, 700, 800, 900, 1000, 1050, 1060, 1055, 1058}
	p95 := []float64{20, 21, 19, 20, 22, 20, 21, 23, 22, 210, 260, 300, 320, 330}
	ts := series(qps, p95, make([]uint64, len(qps)))
	for i := range qps {
		slow := 30.0
		if i >= 9 {
			slow = 400
		}
		ts.Points[i].API = []APIPoint{
			{Name: "login", Req: 10, P95: 15},
			{Name: "order", Req: 10, P95: slow},
		}
	}
	k := DetectKnee(ts)
	require.True(t, k.Found)
	assert.Equal(t, "order", k.API)
	assert.InDelta(t, 30, k.APIFrom, 0.01)
	assert.InDelta(t, 400, k.APITo, 0.01)
}
