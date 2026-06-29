/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\infra\observability\middleware_test.go
 * @Description: 控制面链路与指标中间件单测：路由归一化、traceparent 透传与 HTTP 指标
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package observability

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/propagation"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"

	"github.com/kamalyes/go-stress/internal/infra/metrics"
)

func TestRouteLabel(t *testing.T) {
	cases := map[string]string{
		"/api/v1/tasks/task-1":                 "/api/v1/tasks/:id",
		"/api/v1/plans/trend":                  "/api/v1/plans/trend",
		"/api/v1/plans/plan-1":                 "/api/v1/plans/:id",
		"/api/v1/assistant/heals/heal-1/apply": "/api/v1/assistant/heals/:id/apply",
		"/api/v1/assistant/sessions/s-1":       "/api/v1/assistant/sessions/:id",
		"/api/v1/assistant/tools/run-1/cancel": "/api/v1/assistant/tools/:id/cancel",
		"/api/v1/cases":                        "/api/v1/cases",
		"/":                                    "/",
	}
	for input, want := range cases {
		if got := RouteLabel(input); got != want {
			t.Errorf("RouteLabel(%q) = %q, want %q", input, got, want)
		}
	}
}

func TestHTTPMiddlewareTracesAndRecords(t *testing.T) {
	metrics.DefaultRegistry().Reset()
	defer metrics.DefaultRegistry().Reset()

	exporter := tracetest.NewInMemoryExporter()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSyncer(exporter))
	previous := otel.GetTracerProvider()
	previousPropagator := otel.GetTextMapPropagator()
	otel.SetTracerProvider(provider)
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(propagation.TraceContext{}, propagation.Baggage{}))
	defer func() {
		otel.SetTracerProvider(previous)
		otel.SetTextMapPropagator(previousPropagator)
	}()

	handler := HTTPMiddleware(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusCreated)
		_, _ = w.Write([]byte("ok"))
	}))
	req := httptest.NewRequest(http.MethodPost, "/api/v1/plans/plan-9", nil)
	req.Header.Set("traceparent", "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01")
	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, req)
	if recorder.Code != http.StatusCreated {
		t.Fatalf("响应状态码不符: %d", recorder.Code)
	}

	spans := exporter.GetSpans()
	if len(spans) != 1 {
		t.Fatalf("应生成 1 个 span，实际 %d", len(spans))
	}
	if spans[0].Name != "POST /api/v1/plans/:id" {
		t.Fatalf("span 名称不符: %s", spans[0].Name)
	}
	wantTraceID, err := trace.TraceIDFromHex("4bf92f3577b34da6a3ce929d0e0e4736")
	if err != nil {
		t.Fatalf("解析 trace id 失败: %v", err)
	}
	if spans[0].SpanContext.TraceID() != wantTraceID {
		t.Fatalf("未透传上游 trace id: %s", spans[0].SpanContext.TraceID())
	}

	snapshot := metrics.DefaultRegistry().Snapshot()
	if len(snapshot.HTTP) != 1 {
		t.Fatalf("HTTP 指标数量不符: %+v", snapshot.HTTP)
	}
	item := snapshot.HTTP[0]
	if item.Method != http.MethodPost || item.Route != "/api/v1/plans/:id" || item.Status != "201" || item.Calls != 1 {
		t.Fatalf("HTTP 指标不符: %+v", item)
	}
}

func TestSetupTracingDisabledAndInvalid(t *testing.T) {
	t.Setenv("OTEL_TRACES_EXPORTER", "")
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "")
	shutdown, enabled, err := SetupTracing(context.Background(), Config{ServiceName: "test", Version: "1.0"})
	if err != nil || enabled {
		t.Fatalf("未配置导出器时应保持关闭: enabled=%v err=%v", enabled, err)
	}
	if err := shutdown(context.Background()); err != nil {
		t.Fatalf("关闭无导出器失败: %v", err)
	}

	t.Setenv("OTEL_TRACES_EXPORTER", "kafka")
	if _, _, err := SetupTracing(context.Background(), Config{}); err == nil {
		t.Fatal("不支持的导出器应返回错误")
	}
}
