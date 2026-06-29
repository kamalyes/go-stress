/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 00:00:00
 * @FilePath: \go-stress\output\otlp\instruments.go
 * @Description: OTel 指标定义：窗口快照转成可观测计数器 / 仪表，请求明细进耗时直方图
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package otlp

import (
	"context"
	"strconv"
	"sync"
	"time"

	"github.com/kamalyes/go-stress/pkg/output"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
)

// 指标名：遵循 OTel 语义约定的点分写法，导到 Prometheus 后变成 go_stress_requests_total 等
const (
	MetricRequests  = "go_stress.requests"
	MetricResponses = "go_stress.responses"
	MetricQPS       = "go_stress.qps"
	MetricLatency   = "go_stress.latency"
	MetricErrorRate = "go_stress.error_rate"
	MetricDuration  = "go_stress.request.duration"
	MetricRunPassed = "go_stress.run.passed"
)

// windowKey 一个节点在一轮压测里的窗口序列
type windowKey struct{ run, node, source string }

type windowState struct {
	w    output.WindowRecord
	seen time.Time
}

// instruments 持有全部指标与最新窗口快照
//
// 窗口里的请求数是累计值，正好对应可观测计数器；QPS、分位数、错误率是瞬时值，用仪表；
// 每次导出时由回调读最新快照，Emit 只做一次 map 写入，不在发压路径上做聚合
type instruments struct {
	mu      sync.Mutex
	windows map[windowKey]*windowState
	stale   time.Duration

	duration metric.Float64Histogram
	passed   metric.Int64Gauge
}

func newInstruments(meter metric.Meter, stale time.Duration) (*instruments, error) {
	in := &instruments{windows: map[windowKey]*windowState{}, stale: stale}
	requests, err := meter.Int64ObservableCounter(MetricRequests,
		metric.WithUnit("{request}"), metric.WithDescription("累计请求数，outcome 区分成功与失败"))
	if err != nil {
		return nil, err
	}
	responses, err := meter.Int64ObservableCounter(MetricResponses,
		metric.WithUnit("{response}"), metric.WithDescription("按状态码累计的响应数"))
	if err != nil {
		return nil, err
	}
	qps, err := meter.Float64ObservableGauge(MetricQPS,
		metric.WithUnit("{request}/s"), metric.WithDescription("压测以来的平均吞吐"))
	if err != nil {
		return nil, err
	}
	latency, err := meter.Float64ObservableGauge(MetricLatency,
		metric.WithUnit("ms"), metric.WithDescription("耗时分位数，quantile 区分 p50 / p90 / p95 / p99"))
	if err != nil {
		return nil, err
	}
	errorRate, err := meter.Float64ObservableGauge(MetricErrorRate,
		metric.WithUnit("1"), metric.WithDescription("失败占比"))
	if err != nil {
		return nil, err
	}
	if in.duration, err = meter.Float64Histogram(MetricDuration,
		metric.WithUnit("ms"), metric.WithDescription("单请求耗时直方图，需开启明细投递")); err != nil {
		return nil, err
	}
	if in.passed, err = meter.Int64Gauge(MetricRunPassed,
		metric.WithDescription("压测结束时达标线是否全部通过，1 通过 0 未通过")); err != nil {
		return nil, err
	}

	_, err = meter.RegisterCallback(func(_ context.Context, o metric.Observer) error {
		for key, w := range in.snapshot() {
			base := []attribute.KeyValue{
				attribute.String("run_id", key.run),
				attribute.String("node", key.node),
				attribute.String("source", key.source),
			}
			o.ObserveInt64(requests, w.Success, metric.WithAttributes(append(base, attribute.String("outcome", "success"))...))
			o.ObserveInt64(requests, w.Failed, metric.WithAttributes(append(base, attribute.String("outcome", "failed"))...))
			for code, n := range w.StatusCodes {
				o.ObserveInt64(responses, n, metric.WithAttributes(append(base, attribute.String("status_code", strconv.Itoa(code)))...))
			}
			o.ObserveFloat64(qps, w.QPS, metric.WithAttributes(base...))
			for _, q := range []struct {
				name string
				v    float64
			}{{"p50", w.P50Ms}, {"p90", w.P90Ms}, {"p95", w.P95Ms}, {"p99", w.P99Ms}} {
				o.ObserveFloat64(latency, q.v, metric.WithAttributes(append(base, attribute.String("quantile", q.name))...))
			}
			rate := 0.0
			if w.Total > 0 {
				rate = float64(w.Failed) / float64(w.Total)
			}
			o.ObserveFloat64(errorRate, rate, metric.WithAttributes(base...))
		}
		return nil
	}, requests, responses, qps, latency, errorRate)
	if err != nil {
		return nil, err
	}
	return in, nil
}

// update 记下一个节点的最新窗口
func (in *instruments) update(key windowKey, w output.WindowRecord) {
	in.mu.Lock()
	in.windows[key] = &windowState{w: w, seen: time.Now()}
	in.mu.Unlock()
}

// snapshot 取当前快照并清掉长时间没更新的序列：Master 常驻跑很多轮，
// 不清理的话已结束的 run 会一直被导出，序列数只增不减
func (in *instruments) snapshot() map[windowKey]output.WindowRecord {
	in.mu.Lock()
	defer in.mu.Unlock()
	now := time.Now()
	out := make(map[windowKey]output.WindowRecord, len(in.windows))
	for key, st := range in.windows {
		if now.Sub(st.seen) > in.stale {
			delete(in.windows, key)
			continue
		}
		out[key] = st.w
	}
	return out
}

// recordDetail 单请求耗时进直方图：分位数由下游按桶算，任意分位都能查
func (in *instruments) recordDetail(ctx context.Context, rec output.Record, d output.DetailRecord) {
	node := d.NodeID
	if node == "" {
		node = rec.NodeID
	}
	in.duration.Record(ctx, d.DurationMs, metric.WithAttributes(
		attribute.String("run_id", rec.RunID),
		attribute.String("node", node),
		attribute.String("api", d.APIName),
		attribute.String("method", d.Method),
		attribute.String("status_code", strconv.Itoa(d.StatusCode)),
		attribute.Bool("success", d.Success),
	))
}

// recordRunFinished 记一轮压测是否达标
func (in *instruments) recordRunFinished(ctx context.Context, rec output.Record, r output.RunRecord) {
	v := int64(0)
	if r.Passed {
		v = 1
	}
	in.passed.Record(ctx, v, metric.WithAttributes(
		attribute.String("run_id", rec.RunID),
		attribute.String("node", rec.NodeID),
		attribute.String("protocol", r.Protocol),
	))
}
