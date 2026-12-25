package statistics

import (
	"testing"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/pkg/storage"
	"github.com/kamalyes/go-stress/pkg/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPacingReport(t *testing.T) {
	assert.Nil(t, PacingReport(PacingSums{}, 100, 100, false, 0), "没有放行记录不出结果")
	assert.Nil(t, PacingReport(PacingSums{Issued: 10}, 0, 10, false, 0), "未定速不出结果")

	ok := PacingReport(PacingSums{Issued: 1000, Late: 5}, 100, 98, false, 0)
	require.NotNil(t, ok)
	assert.False(t, ok.Insufficient, "迟发 0.5% 在容忍范围内")
	assert.Equal(t, 98.0, ok.Achievement)

	bad := PacingReport(PacingSums{Issued: 1000, Late: 200, Dropped: 30, LagSumNs: uint64(200 * 10 * time.Millisecond), LagMaxNs: uint64(50 * time.Millisecond)}, 500, 300, true, 0)
	require.NotNil(t, bad)
	assert.True(t, bad.Insufficient)
	assert.Equal(t, 20.0, bad.LateRate)
	assert.Equal(t, 10.0, bad.AvgLagMs)
	assert.Equal(t, 50.0, bad.MaxLagMs)
	assert.Zero(t, bad.Achievement, "分阶段不给达成率")
}

// TestPacingSumsAddSub 节点合并相加、最大值取大；窗口增量与累计一致
func TestPacingSumsAddSub(t *testing.T) {
	a := PacingSums{Issued: 10, Late: 2, Dropped: 1, LagSumNs: 30, LagMaxNs: 20}
	b := PacingSums{Issued: 5, Late: 1, LagSumNs: 50, LagMaxNs: 50}
	a.Add(b)
	assert.Equal(t, PacingSums{Issued: 15, Late: 3, Dropped: 1, LagSumNs: 80, LagMaxNs: 50}, a)
	assert.Equal(t, PacingSums{Issued: 5, Late: 1, LagSumNs: 50, LagMaxNs: 50}, a.Sub(PacingSums{Issued: 10, Late: 2, Dropped: 1, LagSumNs: 30, LagMaxNs: 20}))
}

// TestReportVerdictPacing 发压不足压过「已通过」，但不盖过「未通过」与熔断；没配闸门时也要提示
func TestReportVerdictPacing(t *testing.T) {
	_, s := stringsFor(ReportLangZhCN)
	under := &PacingResult{Insufficient: true}

	v, st := reportVerdict(&Report{Pacing: under}, s)
	assert.Equal(t, s.VerdictPacing, v)
	assert.Equal(t, "fail", st)

	v, _ = reportVerdict(&Report{Pacing: under, Goal: &GoalResult{Status: GoalStatusMet}}, s)
	assert.Equal(t, s.VerdictPacing, v, "达标结论在发压不足时不可信")

	v, _ = reportVerdict(&Report{Pacing: under, Goal: &GoalResult{Status: GoalStatusUnmet}}, s)
	assert.Equal(t, s.VerdictFail, v)

	v, _ = reportVerdict(&Report{Pacing: &PacingResult{}, Goal: &GoalResult{Status: GoalStatusMet}}, s)
	assert.Equal(t, s.VerdictPass, v)
}

// TestPacingReportSteadyAfterScaling 自动加过并发时只按最后一次加并发之后判定
func TestPacingReportSteadyAfterScaling(t *testing.T) {
	s := PacingSums{Issued: 1200, Late: 210, Dropped: 30, Scaled: 11, WarmIssued: 220, WarmLate: 205, WarmDropped: 30}
	r := PacingReport(s, 400, 390, false, 0)
	assert.False(t, r.Insufficient, "追赶期之后只有 5/980 迟发、0 少发")
	assert.InDelta(t, 0.51, r.SteadyLateRate, 0.01)
	assert.Equal(t, uint64(205), r.WarmLate)

	s.Late += 30 // 稳定期又迟发 30 个：35/980 > 1%
	assert.True(t, PacingReport(s, 400, 390, false, 0).Insufficient)

	plain := PacingReport(PacingSums{Issued: 100, Late: 2}, 100, 100, false, 0)
	assert.Equal(t, plain.LateRate, plain.SteadyLateRate, "未加并发时稳定期即全程")
	assert.True(t, plain.Insufficient)
}

// TestCollectorIntendedLatency 定速时校正直方图记「耗时 + 晚于计划的时长」，与实测直方图同一批请求
func TestCollectorIntendedLatency(t *testing.T) {
	c := NewCollector(storage.NewMemoryStorage("test-node", logger.NewEmptyLogger()), logger.NewEmptyLogger())
	defer c.Close()

	// 没接发压来源：不记校正直方图
	c.Collect(&RequestResult{Success: true, Duration: 10 * time.Millisecond, Lateness: types.Lateness{Delay: time.Second}})
	_, ok := c.PacingSums()
	assert.False(t, ok)

	c.SetPacingSource(func() PacingSums { return PacingSums{Issued: 100} }, 100, false)
	// 90 个按时发出、耗时 10ms；10 个晚了 200ms 才发出、耗时同样 10ms
	for i := 0; i < 90; i++ {
		c.Collect(&RequestResult{Success: true, Duration: 10 * time.Millisecond})
	}
	for i := 0; i < 10; i++ {
		c.Collect(&RequestResult{Success: true, Duration: 10 * time.Millisecond, Lateness: types.Lateness{Delay: 200 * time.Millisecond}})
	}
	sums, ok := c.PacingSums()
	require.True(t, ok)
	var n uint64
	for _, v := range sums.Hist {
		n += v
	}
	assert.Equal(t, uint64(100), n, "接入之后的每条请求都记一次，接入之前的不算")

	r := c.pacingReport(100, 10*time.Millisecond)
	require.NotNil(t, r)
	assert.InDelta(t, 10, r.IntendedP50Ms, 0.2, "按时发出的请求校正前后一样")
	assert.InDelta(t, 210, r.IntendedP99Ms, 2, "晚发的请求把等待加回来")
	assert.InDelta(t, 200, r.HiddenP99Ms, 2)
	assert.True(t, r.Omission)

	// 换一个限流器即新一轮：校正直方图从零记
	c.SetPacingSource(func() PacingSums { return PacingSums{Issued: 1} }, 100, false)
	sums, _ = c.PacingSums()
	assert.Empty(t, sums.Hist)
}

// TestPacingIntendedOmissionThreshold 多出的部分既要够比例又要够绝对值才判协调遗漏
func TestPacingIntendedOmissionThreshold(t *testing.T) {
	hist := func(d time.Duration) []uint64 {
		h := NewLatencyHistogram()
		for i := 0; i < 100; i++ {
			h.Record(d)
		}
		return h.Snapshot()
	}
	base := PacingSums{Issued: 100}

	base.Hist = hist(13 * time.Millisecond)
	r := PacingReport(base, 100, 100, false, 10*time.Millisecond)
	assert.False(t, r.Omission, "多 3ms 不到绝对值下限")

	base.Hist = hist(1030 * time.Millisecond)
	r = PacingReport(base, 100, 100, false, time.Second)
	assert.False(t, r.Omission, "多 30ms 但只占 3%")

	base.Hist = hist(80 * time.Millisecond)
	r = PacingReport(base, 100, 100, false, 50*time.Millisecond)
	assert.True(t, r.Omission)
	assert.InDelta(t, 30, r.HiddenP99Ms, 1)

	r = PacingReport(PacingSums{Issued: 100}, 100, 100, false, 50*time.Millisecond)
	assert.Zero(t, r.IntendedP99Ms, "没有校正直方图就不填")
	assert.False(t, r.Omission)
}

// TestPacingSumsHistAddSub 校正直方图跟着计数一起按窗口差分、跨节点累加
func TestPacingSumsHistAddSub(t *testing.T) {
	prev := PacingSums{Issued: 10, Hist: []uint64{1, 2, 0}}
	cur := PacingSums{Issued: 15, Hist: []uint64{3, 2, 4}}
	d := cur.Sub(prev)
	assert.Equal(t, []uint64{2, 0, 4}, d.Hist)

	var sum PacingSums
	sum.Add(d)
	sum.Add(PacingSums{Issued: 1, Hist: []uint64{1, 1, 1}})
	assert.Equal(t, []uint64{3, 1, 5}, sum.Hist)
	assert.Equal(t, []uint64{2, 0, 4}, d.Hist, "累加不能写穿到来源")
}

// TestOmissionLineLanguages 协调遗漏明显时交付文档点出校正后 P99，三种语言都有
func TestOmissionLineLanguages(t *testing.T) {
	report := &Report{TotalRequests: 100, P99Latency: 50 * time.Millisecond,
		Pacing: &PacingResult{Issued: 100, TargetQPS: 100, IntendedP99Ms: 230, HiddenP99Ms: 180, Omission: true}}
	zh := BuildMarkdownReport(report, DeliverableOptions{Language: ReportLangZhCN})
	assert.Contains(t, zh, "协调遗漏：按计划发出时刻计 P99 为 230.00ms，实测 50.00ms（多 180.00ms）")
	assert.Contains(t, BuildMarkdownReport(report, DeliverableOptions{Language: ReportLangEn}), "Coordinated omission")
	assert.Contains(t, BuildMarkdownReport(report, DeliverableOptions{Language: ReportLangZhTW}), "協調遺漏")

	report.Pacing.Omission = false
	assert.NotContains(t, BuildMarkdownReport(report, DeliverableOptions{Language: ReportLangZhCN}), "协调遗漏")
}

// TestRecordIntendedBackfill 被跳过的计划请求按 Delay - k×Step 补记，推算到不再晚为止
func TestRecordIntendedBackfill(t *testing.T) {
	h := NewLatencyHistogram()
	recordIntended(h, time.Millisecond, types.Lateness{Delay: 100 * time.Millisecond, Missed: 9, Step: 10 * time.Millisecond})
	var n uint64
	for _, v := range h.Snapshot() {
		n += v
	}
	assert.Equal(t, uint64(10), n, "本请求 1 条 + 补记 9 条")
	ps := h.Percentiles(0, 100)
	assert.InDelta(t, 11, DurationMillis(ps[0]), 0.2, "最后一个被跳过的只晚 10ms")
	assert.InDelta(t, 101, DurationMillis(ps[1]), 1)

	h2 := NewLatencyHistogram()
	recordIntended(h2, time.Millisecond, types.Lateness{Delay: 20 * time.Millisecond, Missed: 50, Step: 10 * time.Millisecond})
	n = 0
	for _, v := range h2.Snapshot() {
		n += v
	}
	assert.Equal(t, uint64(2), n, "推算到不晚就停，不凭空多记")
}
