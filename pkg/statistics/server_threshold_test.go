package statistics

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func serverReport() *Report {
	corr := 0.93
	return &Report{
		TotalRequests: 100,
		TargetMetrics: &TargetMetricsResult{Series: []TargetMetricSeries{
			{Name: "cpu", Avg: 1.8, Min: 0.5, Max: 3.6, CorrP95: &corr},
			{Name: "mem", Error: "query failed"},
		}},
	}
}

func TestServerThresholds(t *testing.T) {
	r := serverReport()
	res := EvaluateThresholds(map[string][]string{
		"server{metric=cpu}": {"max<4", "avg<1.5", "corr_p95<0.7"},
	}, r)
	require.Len(t, res, 3)
	byCond := map[string]ThresholdResult{}
	for _, x := range res {
		byCond[x.Condition] = x
	}
	assert.True(t, byCond["max<4"].Passed)
	assert.InDelta(t, 3.6, byCond["max<4"].Actual, 1e-9)
	assert.False(t, byCond["avg<1.5"].Passed)
	assert.False(t, byCond["corr_p95<0.7"].Passed)

	for metric, want := range map[string]string{
		"server{metric=mem}":  "拉取失败",
		"server{metric=disk}": "没有名为 disk",
	} {
		got := EvaluateThresholds(map[string][]string{metric: {"max<1"}}, r)[0]
		assert.False(t, got.Passed)
		assert.Contains(t, got.Message, want)
	}

	// 运行中还没有 monitor 数据：熔断不能因此触发
	live := &Report{TotalRequests: 1000}
	assert.Nil(t, CheckAbort(map[string][]string{"server{metric=cpu}": {"max<4"}}, live, time.Minute, AbortPolicy{}))
	final := EvaluateThresholds(map[string][]string{"server{metric=cpu}": {"max<4"}}, live)[0]
	assert.False(t, final.Passed, "配了却没有数据，结束时判红")
}

func TestServerThresholdSyntax(t *testing.T) {
	assert.NoError(t, ValidateThresholdCondition("server{metric=cpu}", "max<4"))
	assert.NoError(t, ValidateThresholdCondition("server{metric=cpu}", "knee_change<50"))
	assert.Error(t, ValidateThresholdCondition("server", "max<4"))
	assert.Error(t, ValidateThresholdCondition("server{api=cpu}", "max<4"))
	assert.Error(t, ValidateThresholdCondition("http_req_duration{metric=cpu}", "p(95)<4"))
	assert.Error(t, ValidateThresholdCondition("server{metric=cpu}", "p(95)<4"))
	assert.NoError(t, ValidateThresholdCondition("http_req_duration{api=login}", "p(95)<300"))
}
