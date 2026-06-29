/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 00:00:00
 * @FilePath: \go-stress\output\otlp\sink.go
 * @Description: OpenTelemetry 输出适配器：压测指标按 OTLP/HTTP 定时推给 Collector
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package otlp

import (
	"context"
	"crypto/tls"
	"fmt"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/pkg/output"
	"github.com/kamalyes/go-stress/pkg/statistics"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	"go.opentelemetry.io/otel/sdk/resource"
	semconv "go.opentelemetry.io/otel/semconv/v1.26.0"
)

const (
	defaultExportInterval = 5 * time.Second
	exportTimeout         = 10 * time.Second
	// minStale 窗口序列多久没更新就不再导出，至少一分钟，避免慢节点的序列被误清
	minStale = time.Minute
)

func init() {
	output.Register(config.OutputTypeOTel, func(cfg config.OutputConfig, log logger.ILogger) (output.Sink, error) {
		return New(cfg, log)
	})
}

// Sink OpenTelemetry 输出适配器
//
// 与 InfluxDB 按窗口逐点写不同，OTel 走 SDK 的定时读取：Emit 只更新内存快照，
// 导出周期到了由 SDK 统一采集并推送，发压路径上没有网络 IO
type Sink struct {
	provider *sdkmetric.MeterProvider
	in       *instruments
	detail   string
	sample   float64

	closed   atomic.Bool
	produced atomic.Int64
	failed   atomic.Int64
	logger   logger.ILogger
}

// New 创建 OTel 输出适配器
func New(cfg config.OutputConfig, log logger.ILogger) (*Sink, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	s := &Sink{logger: log, sample: cfg.SampleRate, detail: strings.ToLower(cfg.Detail)}
	if s.detail == "" {
		s.detail = "none"
	}
	exporter, err := newExporter(cfg)
	if err != nil {
		return nil, err
	}
	interval := cfg.FlushInterval
	if interval <= 0 {
		interval = defaultExportInterval
	}
	res := resource.NewSchemaless(
		semconv.ServiceName("go-stress"),
		semconv.ServiceInstanceID(output.NodeID()),
	)
	s.provider = sdkmetric.NewMeterProvider(
		sdkmetric.WithResource(res),
		sdkmetric.WithReader(sdkmetric.NewPeriodicReader(&countingExporter{Exporter: exporter, sink: s},
			sdkmetric.WithInterval(interval), sdkmetric.WithTimeout(exportTimeout))),
	)
	s.in, err = newInstruments(s.provider.Meter("github.com/kamalyes/go-stress"), max(minStale, 3*interval))
	if err != nil {
		_ = s.provider.Shutdown(context.Background())
		return nil, fmt.Errorf("注册 OTel 指标失败: %w", err)
	}
	return s, nil
}

// newExporter 按地址组装 OTLP/HTTP 导出器：没写路径补 /v1/metrics，http 地址不走 TLS
func newExporter(cfg config.OutputConfig) (sdkmetric.Exporter, error) {
	raw, err := config.ExpandEnv(strings.TrimSpace(cfg.URL))
	if err != nil {
		return nil, fmt.Errorf("outputs.url 解析失败: %w", err)
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" {
		return nil, fmt.Errorf("outputs.url 应形如 http://collector:4318，实际 %q", raw)
	}
	if u.Path == "" || u.Path == "/" {
		u.Path = "/v1/metrics"
	}
	opts := []otlpmetrichttp.Option{otlpmetrichttp.WithEndpointURL(u.String())}
	if len(cfg.Headers) > 0 {
		headers := make(map[string]string, len(cfg.Headers))
		for k, v := range cfg.Headers {
			if headers[k], err = config.ExpandEnv(v); err != nil {
				return nil, fmt.Errorf("outputs.headers.%s 解析失败: %w", k, err)
			}
		}
		opts = append(opts, otlpmetrichttp.WithHeaders(headers))
	}
	if u.Scheme == "https" && cfg.InsecureSkipVerify {
		opts = append(opts, otlpmetrichttp.WithTLSClientConfig(&tls.Config{InsecureSkipVerify: true})) //nolint:gosec // 由用户显式开启
	}
	return otlpmetrichttp.New(context.Background(), opts...)
}

// Name 适配器名
func (s *Sink) Name() string { return config.OutputTypeOTel }

// ShouldDetail 这条请求要不要进耗时直方图
func (s *Sink) ShouldDetail(r *statistics.RequestResult) bool {
	if s == nil || s.closed.Load() || r == nil {
		return false
	}
	return output.DetailWanted(s.detail, s.sample, r.Success, r.Skipped)
}

// Emit 更新快照或记直方图，不做网络 IO
func (s *Sink) Emit(ctx context.Context, rec output.Record) error {
	if s == nil || s.closed.Load() {
		return nil
	}
	switch data := rec.Data.(type) {
	case output.WindowRecord:
		node := data.SlaveID
		if node == "" {
			node = rec.NodeID
		}
		s.in.update(windowKey{run: rec.RunID, node: node, source: rec.Source}, data)
	case output.DetailRecord:
		if output.DetailWanted(s.detail, s.sample, data.Success, data.Skipped) {
			s.in.recordDetail(ctx, rec, data)
		}
	case output.RunRecord:
		if rec.Type == output.TypeRunFinished {
			s.in.recordRunFinished(ctx, rec, data)
		}
	}
	return nil
}

// Stats 导出计数（按数据点）
func (s *Sink) Stats() output.Stats {
	if s == nil {
		return output.Stats{}
	}
	return output.Stats{Produced: s.produced.Load(), Failed: s.failed.Load()}
}

// Close 最后导出一次再关闭
func (s *Sink) Close(ctx context.Context) error {
	if s == nil || !s.closed.CompareAndSwap(false, true) {
		return nil
	}
	if err := s.provider.Shutdown(ctx); err != nil {
		return fmt.Errorf("关闭 OTel 导出失败: %w", err)
	}
	return nil
}

// countingExporter 包一层导出器，按数据点记成功与失败，供 Stats 与日志使用
type countingExporter struct {
	sdkmetric.Exporter
	sink *Sink
}

func (e *countingExporter) Export(ctx context.Context, rm *metricdata.ResourceMetrics) error {
	n := countPoints(rm)
	if err := e.Exporter.Export(ctx, rm); err != nil {
		e.sink.failed.Add(n)
		e.sink.logger.WarnKV("OTel 指标导出失败", "points", n, "error", err)
		return err
	}
	e.sink.produced.Add(n)
	return nil
}

func countPoints(rm *metricdata.ResourceMetrics) int64 {
	var n int64
	for _, sm := range rm.ScopeMetrics {
		for _, m := range sm.Metrics {
			switch d := m.Data.(type) {
			case metricdata.Sum[int64]:
				n += int64(len(d.DataPoints))
			case metricdata.Sum[float64]:
				n += int64(len(d.DataPoints))
			case metricdata.Gauge[int64]:
				n += int64(len(d.DataPoints))
			case metricdata.Gauge[float64]:
				n += int64(len(d.DataPoints))
			case metricdata.Histogram[float64]:
				n += int64(len(d.DataPoints))
			}
		}
	}
	return n
}
