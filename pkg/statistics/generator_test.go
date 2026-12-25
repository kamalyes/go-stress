package statistics

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGeneratorResult(t *testing.T) {
	var g GeneratorSums
	for _, c := range []float64{30, 40, 50} {
		g.Record(c, 40)
	}
	r := g.Result()
	require.NotNil(t, r)
	assert.InDelta(t, 40, r.CPUAvg, 0.01)
	assert.InDelta(t, 50, r.CPUMax, 0.01)
	assert.False(t, r.Overloaded)

	// 10 秒里 4 秒 CPU ≥ 85%：占比 40%，判过载
	var hot GeneratorSums
	for i := 0; i < 10; i++ {
		c := 50.0
		if i >= 6 {
			c = 97
		}
		hot.Record(c, 50)
	}
	r = hot.Result()
	assert.EqualValues(t, 4, r.HotSamples)
	assert.InDelta(t, 40, r.HotRate, 0.01)
	assert.True(t, r.Overloaded)

	// 单个尖峰不算过载
	var spike GeneratorSums
	for i := 0; i < 10; i++ {
		spike.Record(map[bool]float64{true: 99, false: 20}[i == 5], 30)
	}
	assert.False(t, spike.Result().Overloaded)

	// 内存逼近上限直接判过载
	var memHigh GeneratorSums
	for i := 0; i < 5; i++ {
		memHigh.Record(20, 95)
	}
	assert.True(t, memHigh.Result().Overloaded)

	// 采样太少不下结论
	var short GeneratorSums
	short.Record(99, 99)
	assert.Nil(t, short.Result())
}

func TestGeneratorSumsAdd(t *testing.T) {
	a := GeneratorSums{Samples: 2, Hot: 1, CPUSum: 10000, CPUMax: 9000, MemMax: 4000}
	a.Add(GeneratorSums{Samples: 3, Hot: 0, CPUSum: 6000, CPUMax: 3000, MemMax: 7000})
	assert.Equal(t, GeneratorSums{Samples: 5, Hot: 1, CPUSum: 16000, CPUMax: 9000, MemMax: 7000}, a)
}

// TestHostSampler 首次只建基线，之后返回 0~100 的读数
func TestHostSampler(t *testing.T) {
	var h HostSampler
	_, _, ok := h.Sample()
	assert.False(t, ok)
	// CPU 时间的精度在部分平台只有 0.1 秒，间隔太短时读数不变、拿不到结果，最多等 2 秒
	var c, m float64
	for i := 0; i < 10 && !ok; i++ {
		time.Sleep(200 * time.Millisecond)
		c, m, ok = h.Sample()
	}
	require.True(t, ok)
	assert.GreaterOrEqual(t, c, 0.0)
	assert.LessOrEqual(t, c, 100.0)
	assert.Greater(t, m, 0.0)
}

// TestReportVerdictGenerator 压测机过载时达标结论不可信；未达标与发压不足优先
func TestReportVerdictGenerator(t *testing.T) {
	_, s := stringsFor(ReportLangZhCN)
	hot := &GeneratorResult{Overloaded: true}

	v, st := reportVerdict(&Report{Generator: hot, Goal: &GoalResult{Status: GoalStatusMet}}, s)
	assert.Equal(t, s.VerdictGenerator, v)
	assert.Equal(t, "fail", st)

	v, _ = reportVerdict(&Report{Generator: hot, Goal: &GoalResult{Status: GoalStatusUnmet}}, s)
	assert.Equal(t, s.VerdictFail, v)

	v, _ = reportVerdict(&Report{Generator: hot, Pacing: &PacingResult{Insufficient: true}}, s)
	assert.Equal(t, s.VerdictPacing, v)

	v, _ = reportVerdict(&Report{Generator: &GeneratorResult{}, Goal: &GoalResult{Status: GoalStatusMet}}, s)
	assert.Equal(t, s.VerdictPass, v)
}
