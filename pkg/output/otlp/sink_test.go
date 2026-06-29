/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 00:00:00
 * @FilePath: \go-stress\output\otlp\sink_test.go
 * @Description: OTel 输出适配器测试：用假 Collector 解出 OTLP 请求，核对指标值、标签、鉴权头与过期清理
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package otlp

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/pkg/output"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	colmetric "go.opentelemetry.io/proto/otlp/collector/metrics/v1"
	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	metricpb "go.opentelemetry.io/proto/otlp/metrics/v1"
	"google.golang.org/protobuf/proto"
)

// fakeCollector 解码收到的 OTLP/HTTP 请求
type fakeCollector struct {
	mu      sync.Mutex
	paths   []string
	auths   []string
	metrics []*metricpb.Metric
	status  int
}

func (f *fakeCollector) handler(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	var req colmetric.ExportMetricsServiceRequest
	_ = proto.Unmarshal(body, &req)
	f.mu.Lock()
	f.paths = append(f.paths, r.URL.Path)
	f.auths = append(f.auths, r.Header.Get("Authorization"))
	for _, rm := range req.ResourceMetrics {
		for _, sm := range rm.ScopeMetrics {
			f.metrics = append(f.metrics, sm.Metrics...)
		}
	}
	status := f.status
	f.mu.Unlock()
	if status == 0 {
		status = http.StatusOK
	}
	w.WriteHeader(status)
}

// points 取某个指标最后一次导出里，标签满足 match 的数据点值
func (f *fakeCollector) point(name string, match map[string]string) (float64, bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	val, found := 0.0, false
	for _, m := range f.metrics {
		if m.Name != name {
			continue
		}
		var dps []*metricpb.NumberDataPoint
		switch d := m.Data.(type) {
		case *metricpb.Metric_Sum:
			dps = d.Sum.DataPoints
		case *metricpb.Metric_Gauge:
			dps = d.Gauge.DataPoints
		}
		for _, dp := range dps {
			if !attrsMatch(dp.Attributes, match) {
				continue
			}
			found = true
			switch v := dp.Value.(type) {
			case *metricpb.NumberDataPoint_AsInt:
				val = float64(v.AsInt)
			case *metricpb.NumberDataPoint_AsDouble:
				val = v.AsDouble
			}
		}
	}
	return val, found
}

func (f *fakeCollector) histogramCount(name string) uint64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	var n uint64
	for _, m := range f.metrics {
		if h, ok := m.Data.(*metricpb.Metric_Histogram); ok && m.Name == name {
			n = 0
			for _, dp := range h.Histogram.DataPoints {
				n += dp.Count
			}
		}
	}
	return n
}

func attrsMatch(attrs []*commonpb.KeyValue, want map[string]string) bool {
	got := map[string]string{}
	for _, kv := range attrs {
		switch v := kv.Value.Value.(type) {
		case *commonpb.AnyValue_StringValue:
			got[kv.Key] = v.StringValue
		case *commonpb.AnyValue_BoolValue:
			if v.BoolValue {
				got[kv.Key] = "true"
			} else {
				got[kv.Key] = "false"
			}
		}
	}
	for k, v := range want {
		if got[k] != v {
			return false
		}
	}
	return true
}

func newCollector(t *testing.T) (*fakeCollector, string) {
	f := &fakeCollector{}
	srv := httptest.NewServer(http.HandlerFunc(f.handler))
	t.Cleanup(srv.Close)
	return f, srv.URL
}

func window(total, success int64) output.WindowRecord {
	return output.WindowRecord{
		Total: total, Success: success, Failed: total - success, QPS: 12.5,
		P50Ms: 10, P90Ms: 20, P95Ms: 30, P99Ms: 40,
		StatusCodes: map[int]int64{200: success, 500: total - success},
	}
}

// TestExportWindowMetrics 窗口快照按最新累计值导出，标签、分位数、错误率、鉴权头都对得上
func TestExportWindowMetrics(t *testing.T) {
	t.Setenv("OTEL_TEST_TOKEN", "secret-1")
	f, base := newCollector(t)
	s, err := New(config.OutputConfig{
		Type: config.OutputTypeOTel, URL: base, FlushInterval: time.Hour,
		Headers: map[string]string{"Authorization": "Bearer ${OTEL_TEST_TOKEN}"},
	}, logger.NewEmptyLogger())
	require.NoError(t, err)
	ctx := context.Background()
	require.NoError(t, output.EmitWindow(ctx, s, "run-1", "master", "distributed", output.WindowRecord{SlaveID: "slave-a", Total: 10, Success: 9, Failed: 1}))
	w := window(100, 90)
	w.SlaveID = "slave-a"
	require.NoError(t, output.EmitWindow(ctx, s, "run-1", "master", "distributed", w))
	require.NoError(t, output.EmitRun(ctx, s, output.TypeRunFinished, "run-1", "master", "distributed", output.RunRecord{Passed: true, Protocol: "http"}))
	require.NoError(t, s.Close(ctx))

	base1 := map[string]string{"run_id": "run-1", "node": "slave-a", "source": "distributed"}
	with := func(k, v string) map[string]string {
		m := map[string]string{k: v}
		for kk, vv := range base1 {
			m[kk] = vv
		}
		return m
	}
	v, ok := f.point(MetricRequests, with("outcome", "success"))
	require.True(t, ok)
	assert.Equal(t, 90.0, v, "累计值取最新窗口，不是两次相加")
	v, _ = f.point(MetricRequests, with("outcome", "failed"))
	assert.Equal(t, 10.0, v)
	v, _ = f.point(MetricResponses, with("status_code", "500"))
	assert.Equal(t, 10.0, v)
	v, _ = f.point(MetricLatency, with("quantile", "p99"))
	assert.Equal(t, 40.0, v)
	v, _ = f.point(MetricErrorRate, base1)
	assert.InDelta(t, 0.1, v, 1e-9)
	v, _ = f.point(MetricQPS, base1)
	assert.Equal(t, 12.5, v)
	v, ok = f.point(MetricRunPassed, map[string]string{"run_id": "run-1", "protocol": "http"})
	require.True(t, ok)
	assert.Equal(t, 1.0, v)

	f.mu.Lock()
	assert.Equal(t, "/v1/metrics", f.paths[0], "没写路径时补 /v1/metrics")
	assert.Equal(t, "Bearer secret-1", f.auths[0], "请求头里的环境变量被展开")
	f.mu.Unlock()
	assert.Positive(t, s.Stats().Produced)
	assert.Zero(t, s.Stats().Failed)
}

// TestDetailHistogram 明细按策略进直方图：默认不记，detail=all 全记
func TestDetailHistogram(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		detail string
		want   uint64
	}{{"", 0}, {"all", 3}, {"failed", 1}} {
		f, base := newCollector(t)
		s, err := New(config.OutputConfig{Type: config.OutputTypeOTel, URL: base, Detail: tc.detail, FlushInterval: time.Hour}, logger.NewEmptyLogger())
		require.NoError(t, err)
		for i, ok := range []bool{true, true, false} {
			require.NoError(t, s.Emit(ctx, output.Record{RunID: "r", NodeID: "n", Type: output.TypeRequest,
				Data: output.DetailRecord{APIName: "login", Method: "POST", StatusCode: 200, Success: ok, DurationMs: float64(10 * (i + 1))}}))
		}
		require.NoError(t, s.Close(ctx))
		assert.Equal(t, tc.want, f.histogramCount(MetricDuration), "detail=%q", tc.detail)
	}
}

// TestExportFailureCounted Collector 拒收时按数据点记失败
func TestExportFailureCounted(t *testing.T) {
	f, base := newCollector(t)
	f.status = http.StatusBadRequest
	s, err := New(config.OutputConfig{Type: config.OutputTypeOTel, URL: base, FlushInterval: time.Hour}, logger.NewEmptyLogger())
	require.NoError(t, err)
	require.NoError(t, output.EmitWindow(context.Background(), s, "r", "n", "standalone", window(10, 10)))
	_ = s.Close(context.Background())
	assert.Positive(t, s.Stats().Failed)
	assert.Zero(t, s.Stats().Produced)
}

// TestStaleWindowsDropped 长时间没更新的序列不再导出，常驻 Master 跑多轮不会越积越多
func TestStaleWindowsDropped(t *testing.T) {
	in := &instruments{windows: map[windowKey]*windowState{}, stale: time.Minute}
	in.update(windowKey{run: "old"}, window(1, 1))
	in.update(windowKey{run: "new"}, window(1, 1))
	in.windows[windowKey{run: "old"}].seen = time.Now().Add(-2 * time.Minute)
	snap := in.snapshot()
	assert.Len(t, snap, 1)
	assert.Contains(t, snap, windowKey{run: "new"})
	assert.Len(t, in.windows, 1)
}

// TestOTelConfig 地址校验与 -out 简写
func TestOTelConfig(t *testing.T) {
	assert.Error(t, (&config.OutputConfig{Type: config.OutputTypeOTel}).Validate())
	assert.Error(t, (&config.OutputConfig{Type: config.OutputTypeOTel, URL: "collector:4318"}).Validate())
	assert.NoError(t, (&config.OutputConfig{Type: config.OutputTypeOTel, URL: "http://collector:4318"}).Validate())

	cfg, err := config.ParseOutputURL("otel://collector:4318?flush=10s&detail=failed&header.X-Scope-OrgID=team-a")
	require.NoError(t, err)
	assert.Equal(t, config.OutputTypeOTel, cfg.Type)
	assert.Equal(t, "http://collector:4318", cfg.URL)
	assert.Equal(t, 10*time.Second, cfg.FlushInterval)
	assert.Equal(t, "failed", cfg.Detail)
	assert.Equal(t, "team-a", cfg.Headers["X-Scope-OrgID"])

	cfg, err = config.ParseOutputURL("otel://collector:4318/otlp/v1/metrics?tls=true")
	require.NoError(t, err)
	assert.Equal(t, "https://collector:4318/otlp/v1/metrics", cfg.URL)
}
