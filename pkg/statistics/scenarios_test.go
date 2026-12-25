package statistics

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBuildScenarioResults(t *testing.T) {
	apis := []APIStat{
		{Name: "browse", Requests: 6000, Failed: 60, P95Ms: 40},
		{Name: "search", Requests: 6000, P95Ms: 90},
		{Name: "order", Requests: 900, Failed: 9, P95Ms: 300},
	}
	specs := []ScenarioSpec{
		{Name: "浏览", APIs: []string{"browse", "search"}, Concurrency: 20, PeakQPS: 200, DurationSec: 60},
		{Name: "下单", APIs: []string{"order"}, Concurrency: 5, PeakQPS: 50, Staged: true, StartSec: 10, DurationSec: 40},
		{Name: "截短", APIs: []string{"missing"}, StartSec: 50, DurationSec: 30},
	}
	got := BuildScenarioResults(specs, apis, 60)
	require.Len(t, got, 3)

	assert.Equal(t, uint64(12000), got[0].Requests)
	assert.Equal(t, uint64(60), got[0].Failed)
	assert.InDelta(t, 0.5, got[0].ErrPct, 1e-9)
	assert.InDelta(t, 200, got[0].QPS, 1e-9)
	assert.InDelta(t, 100, got[0].Achieved, 1e-9)
	assert.Equal(t, "search", got[0].SlowAPI)
	assert.Equal(t, 90.0, got[0].SlowP95Ms)

	assert.InDelta(t, 22.5, got[1].QPS, 1e-9, "按场景自己的 40 秒算，不是整轮 60 秒")
	assert.Zero(t, got[1].Achieved, "分阶段场景不算达成率")

	assert.Equal(t, 10.0, got[2].ActiveSec, "计划到 80 秒但整轮 60 秒就结束")
	assert.Zero(t, got[2].Requests)
	assert.Nil(t, BuildScenarioResults(nil, apis, 60))
}

func TestScenarioLine(t *testing.T) {
	_, cn := stringsFor(ReportLangZhCN)
	list := []ScenarioResult{
		{Name: "浏览", QPS: 150, Requests: 9000, ErrPct: 0.5, TargetQPS: 200, Achieved: 75},
		{Name: "下单", QPS: 22.5, Requests: 900, Staged: true},
	}
	assert.Equal(t, "浏览 150.0 QPS、9000 个请求、错误率 0.50%（目标 200.0，达成 75%）；下单 22.5 QPS、900 个请求、错误率 0.00%；未压到目标速率：浏览",
		scenarioLine(cn, list))
	assert.Empty(t, scenarioLine(cn, nil))
}
