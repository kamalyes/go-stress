package statistics

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeProm 按 query 返回不同曲线：cpu 随 P95 一起在第 8 秒跳升，flat 恒定，split 两条序列需相加
func fakeProm(t *testing.T) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "/api/v1/query_range", r.URL.Path)
		assert.Equal(t, "Bearer t", r.Header.Get("Authorization"))
		start, _ := strconv.ParseInt(r.URL.Query().Get("start"), 10, 64)
		end, _ := strconv.ParseInt(r.URL.Query().Get("end"), 10, 64)
		q := r.URL.Query().Get("query")
		if q == "bad(" {
			w.WriteHeader(http.StatusBadRequest)
			fmt.Fprint(w, `{"status":"error","errorType":"bad_data","error":"parse error"}`)
			return
		}
		values := func(f func(i int64) float64) [][2]any {
			var out [][2]any
			for ts := start; ts <= end; ts++ {
				out = append(out, [2]any{float64(ts), strconv.FormatFloat(f(ts-start), 'f', -1, 64)})
			}
			return out
		}
		type series struct {
			Metric map[string]string `json:"metric"`
			Values [][2]any          `json:"values"`
		}
		var result []series
		switch q {
		case "cpu":
			result = []series{{Values: values(func(i int64) float64 {
				if i >= 8 {
					return 3.5
				}
				return 1 + float64(i%2)*0.1
			})}}
		case "flat":
			result = []series{{Values: values(func(int64) float64 { return 5 })}}
		case "split":
			result = []series{{Values: values(func(int64) float64 { return 1 })}, {Values: values(func(int64) float64 { return 2 })}}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"status": "success", "data": map[string]any{"resultType": "matrix", "result": result}})
	}))
}

func kneeReport() *Report {
	qps := []float64{1700, 1740, 1680, 1780, 1660, 1760, 1740, 1780, 140, 140, 120, 140, 120, 140}
	p95 := []float64{13, 13, 13, 12, 17, 13, 13, 12, 153, 153, 153, 154, 153, 154}
	ts := series(qps, p95, make([]uint64, len(qps)))
	return &Report{Timeseries: ts, Knee: DetectKnee(ts)}
}

func TestCollectTargetMetrics(t *testing.T) {
	srv := fakeProm(t)
	defer srv.Close()
	r := kneeReport()
	require.True(t, r.Knee.Found)

	res := CollectTargetMetrics(context.Background(), TargetMetricSource{
		URL:     srv.URL,
		Headers: map[string]string{"Authorization": "Bearer t"},
		Metrics: []TargetMetricQuery{{Name: "CPU", Query: "cpu", Unit: "cores"}, {Name: "恒定", Query: "flat"}, {Name: "合计", Query: "split"}, {Name: "写错", Query: "bad("}},
	}, r)
	require.NotNil(t, res)
	assert.EqualValues(t, 1, res.StepSec)
	assert.Equal(t, "CPU", res.Suspect, "与延迟同步跳升的指标被点名")

	cpu := res.Series[0]
	require.NotNil(t, cpu.CorrP95)
	assert.Greater(t, *cpu.CorrP95, 0.9)
	require.NotNil(t, cpu.CorrQPS)
	assert.Less(t, *cpu.CorrQPS, -0.9)
	require.NotNil(t, cpu.KneeChange)
	assert.Greater(t, *cpu.KneeChange, 200.0)
	assert.InDelta(t, 3.5, cpu.Max, 0.001)

	assert.Nil(t, res.Series[1].CorrP95, "恒定曲线没有相关度")
	assert.InDelta(t, 3, res.Series[2].Avg, 0.001, "多条序列按时间相加")
	assert.Equal(t, 2, res.Series[2].Series)
	assert.Contains(t, res.Series[3].Error, "parse error")
}

func TestCollectTargetMetricsUnreachable(t *testing.T) {
	res := CollectTargetMetrics(context.Background(), TargetMetricSource{
		URL: "http://127.0.0.1:1", Metrics: []TargetMetricQuery{{Name: "CPU", Query: "cpu"}},
	}, kneeReport())
	require.NotNil(t, res)
	assert.Contains(t, res.Series[0].Error, "查询 Prometheus 失败")
	assert.Empty(t, res.Suspect)
}

func TestCollectTargetMetricsNoSeries(t *testing.T) {
	assert.Nil(t, CollectTargetMetrics(context.Background(), TargetMetricSource{URL: "http://x", Metrics: []TargetMetricQuery{{Name: "a", Query: "a"}}}, &Report{}))
}

func TestRedactURL(t *testing.T) {
	assert.Equal(t, "http://prom:9090", redactURL("http://user:pass@prom:9090?token=x"))
}

func TestTargetLine(t *testing.T) {
	_, s := stringsFor(ReportLangZhCN)
	corr := 0.93
	assert.Equal(t, "「CPU」与延迟同涨同落（相关度 0.93），优先排查",
		targetLine(s, &TargetMetricsResult{Suspect: "CPU", Series: []TargetMetricSeries{{Name: "CPU", CorrP95: &corr}}}))
	assert.Equal(t, s.TargetNone, targetLine(s, &TargetMetricsResult{Series: []TargetMetricSeries{{Name: "CPU"}}}))
	assert.Empty(t, targetLine(s, &TargetMetricsResult{Series: []TargetMetricSeries{{Name: "CPU", Error: "x"}}}))
	assert.Empty(t, targetLine(s, nil))
}
