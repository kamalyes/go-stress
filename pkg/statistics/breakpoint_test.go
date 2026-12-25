package statistics

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// rampPoints 并发每秒 +10，从第 brokeAt 秒起 P95 飙到 2s、错误率 20%
func rampPoints(n, brokeAt int) []TimeSeriesPoint {
	points := make([]TimeSeriesPoint, n)
	for i := range points {
		p := TimeSeriesPoint{T: int64(1000 + i), VU: uint64(10 * (i + 1)), Req: 100 + uint64(i)*10, P95: 50}
		p.QPS = float64(p.Req)
		if i >= brokeAt {
			p.P95, p.Err = 2000, p.Req/5
		}
		points[i] = p
	}
	return points
}

func TestJudgeBreakpointFindsFirstSustainedBreach(t *testing.T) {
	res := JudgeBreakpoint(rampPoints(30, 20), 1, 0, BreakpointSpec{P95Ms: 500, Sustain: 3 * time.Second})
	require.True(t, res.Broke)
	assert.Equal(t, BreakpointMetricP95, res.Metric)
	assert.Equal(t, 20.0, res.At.Sec)
	assert.Equal(t, uint64(210), res.At.VU)
	require.NotNil(t, res.LastGood)
	assert.Equal(t, 19.0, res.LastGood.Sec)
	assert.Equal(t, uint64(200), res.LastGood.VU)
	assert.Equal(t, 290.0, res.PeakGood.QPS)
	assert.Contains(t, res.Reason, "第 20 秒")
}

func TestJudgeBreakpointErrorRateTakesPrecedence(t *testing.T) {
	res := JudgeBreakpoint(rampPoints(30, 20), 1, 0, BreakpointSpec{P95Ms: 500, ErrorRate: 0.05, Sustain: 2 * time.Second})
	require.True(t, res.Broke)
	assert.Equal(t, BreakpointMetricError, res.Metric)
	assert.InDelta(t, 0.2, res.At.ErrRate, 0.01)
}

func TestJudgeBreakpointIgnoresShortSpikesAndWarmup(t *testing.T) {
	points := rampPoints(30, 100)
	points[3].P95 = 5000  // 预热期内
	points[15].P95 = 5000 // 单秒抖动
	points[16].P95 = 5000
	res := JudgeBreakpoint(points, 1, 0, BreakpointSpec{P95Ms: 500, Sustain: 3 * time.Second})
	assert.False(t, res.Broke)
	assert.Nil(t, res.At)
	assert.Equal(t, 390.0, res.PeakGood.QPS)
	assert.Equal(t, 500.0, res.LimitP95Ms)
	assert.Equal(t, 3.0, res.SustainSec)
}

func TestJudgeBreakpointStallCounts(t *testing.T) {
	points := rampPoints(25, 100)
	for i := 18; i < 25; i++ {
		points[i].Req, points[i].QPS = 0, 0
	}
	res := JudgeBreakpoint(points, 1, 0, BreakpointSpec{Sustain: 3 * time.Second})
	require.True(t, res.Broke)
	assert.Equal(t, BreakpointMetricStall, res.Metric)
	assert.Equal(t, 18.0, res.At.Sec)
	assert.Equal(t, DefaultBreakpointErrorRate, res.LimitErrorRate)
}

func TestJudgeBreakpointWiderWindows(t *testing.T) {
	// 降采样后窗口 2s：持续 3s 需要 2 个窗口
	points := rampPoints(20, 15)
	for i := range points {
		points[i].T = 1000 + int64(i)*2
	}
	res := JudgeBreakpoint(points, 2, 0, BreakpointSpec{P95Ms: 500, Sustain: 3 * time.Second})
	require.True(t, res.Broke)
	assert.Equal(t, 30.0, res.At.Sec)
}

func TestSetBreakpointPrefersLive(t *testing.T) {
	r := &Report{Timeseries: &TimeSeriesData{IntervalSec: 1, Points: rampPoints(30, 20)}}
	spec := BreakpointSpec{P95Ms: 500}
	r.SetBreakpoint(spec, nil)
	require.True(t, r.Breakpoint.Broke)
	assert.False(t, r.Breakpoint.Stopped)

	live := JudgeBreakpoint(rampPoints(25, 20), 1, 0, spec)
	r.SetBreakpoint(spec, live)
	assert.True(t, r.Breakpoint.Stopped)
	assert.Same(t, live, r.Breakpoint)

	empty := &Report{}
	empty.SetBreakpoint(spec, nil)
	assert.False(t, empty.Breakpoint.Broke)
	assert.Equal(t, 500.0, empty.Breakpoint.LimitP95Ms)
}

func TestBreakpointLineLanguages(t *testing.T) {
	broke := JudgeBreakpoint(rampPoints(30, 20), 1, 0, BreakpointSpec{P95Ms: 500})
	broke.Stopped = true
	_, cn := stringsFor(ReportLangZhCN)
	_, en := stringsFor(ReportLangEn)
	_, tw := stringsFor(ReportLangZhTW)
	zh := breakpointLine(cn, broke)
	assert.Contains(t, zh, "第 20 秒、并发 210 时撑不住：P95 升到 2000ms")
	assert.Contains(t, zh, "此前最后健康负载：并发 200")
	assert.Contains(t, zh, "已自动停止")
	assert.Contains(t, breakpointLine(en, broke), "broke at second 20 with 210 VUs")

	held := JudgeBreakpoint(rampPoints(30, 100), 1, 0, BreakpointSpec{P95Ms: 500})
	assert.Contains(t, breakpointLine(tw, held), "壓到結束也沒有撐不住")
	assert.Empty(t, breakpointLine(cn, nil))
}
