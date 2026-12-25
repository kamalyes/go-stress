package statistics

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPacingReport(t *testing.T) {
	assert.Nil(t, PacingReport(PacingSums{}, 100, 100, false), "没有放行记录不出结果")
	assert.Nil(t, PacingReport(PacingSums{Issued: 10}, 0, 10, false), "未定速不出结果")

	ok := PacingReport(PacingSums{Issued: 1000, Late: 5}, 100, 98, false)
	require.NotNil(t, ok)
	assert.False(t, ok.Insufficient, "迟发 0.5% 在容忍范围内")
	assert.Equal(t, 98.0, ok.Achievement)

	bad := PacingReport(PacingSums{Issued: 1000, Late: 200, Dropped: 30, LagSumNs: uint64(200 * 10 * time.Millisecond), LagMaxNs: uint64(50 * time.Millisecond)}, 500, 300, true)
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
	r := PacingReport(s, 400, 390, false)
	assert.False(t, r.Insufficient, "追赶期之后只有 5/980 迟发、0 少发")
	assert.InDelta(t, 0.51, r.SteadyLateRate, 0.01)
	assert.Equal(t, uint64(205), r.WarmLate)

	s.Late += 30 // 稳定期又迟发 30 个：35/980 > 1%
	assert.True(t, PacingReport(s, 400, 390, false).Insufficient)

	plain := PacingReport(PacingSums{Issued: 100, Late: 2}, 100, 100, false)
	assert.Equal(t, plain.LateRate, plain.SteadyLateRate, "未加并发时稳定期即全程")
	assert.True(t, plain.Insufficient)
}
