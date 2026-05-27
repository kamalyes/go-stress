/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\infra\observability\middleware.go
 * @Description: 控制面 HTTP 链路中间件：OpenTelemetry span + 请求计数与延迟指标
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package observability

import (
	"bufio"
	"errors"
	"net"
	"net/http"
	"strings"
	"time"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"

	"github.com/kamalyes/go-stress/internal/infra/metrics"
)

// HTTPMiddleware 控制面 HTTP 链路与指标中间件
//
// 为每个管理面请求创建 server span（遵循上游 traceparent），并记录请求次数、
// 状态码与耗时；静态产物、探针与指标抓取路径跳过，避免污染链路与指标基数
//
// [EN] Creates a server span per control-plane request and records count/status/latency.
func HTTPMiddleware(next http.Handler) http.Handler {
	traced := otelhttp.NewHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r)
	}), "control.http", otelhttp.WithSpanNameFormatter(func(_ string, r *http.Request) string {
		return r.Method + " " + RouteLabel(r.URL.Path)
	}), otelhttp.WithMetricAttributesFn(func(r *http.Request) []attribute.KeyValue {
		return []attribute.KeyValue{
			attribute.String("http.route", RouteLabel(r.URL.Path)),
		}
	}))

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if skipObservabilityPath(r.URL.Path) {
			next.ServeHTTP(w, r)
			return
		}
		started := time.Now()
		recorder := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		traced.ServeHTTP(recorder, r)
		metrics.DefaultRegistry().RecordHTTPRequest(
			r.Method,
			RouteLabel(r.URL.Path),
			recorder.status,
			time.Since(started),
		)
	})
}

// skipObservabilityPath 跳过探针、指标与报告静态产物
func skipObservabilityPath(path string) bool {
	switch path {
	case "/metrics", "/healthz", "/livez", "/readyz":
		return true
	}
	return strings.HasPrefix(path, "/runs/")
}

// RouteLabel 把具体路径归一化成低基数路由模板
//
// 例如 /api/v1/tasks/task-123 → /api/v1/tasks/:id，
// 避免按任务 ID 爆炸成大量时序；趋势等固定子路径保持原样
//
// [EN] Normalizes concrete paths into low-cardinality route templates.
func RouteLabel(path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return "/"
	}
	segments := strings.Split(strings.Trim(path, "/"), "/")
	for i := 1; i < len(segments); i++ {
		parent := segments[i-1]
		segment := segments[i]
		if segment == "" || strings.HasPrefix(segment, ":") {
			continue
		}
		switch parent {
		case "tasks", "slaves", "plans", "cases", "definitions", "sessions", "approvals", "agents", "heals", "channels", "remote", "policies":
			// 固定子路径保留：/plans/trend 不是计划 ID
			if parent == "plans" && segment == "trend" {
				continue
			}
			segments[i] = ":id"
		case "tools":
			segments[i] = ":id"
		}
	}
	return "/" + strings.Join(segments, "/")
}

// statusRecorder 捕获响应状态码，并保留流式与连接升级能力
type statusRecorder struct {
	http.ResponseWriter
	status int
	wrote  bool
}

func (r *statusRecorder) WriteHeader(status int) {
	if !r.wrote {
		r.status = status
		r.wrote = true
	}
	r.ResponseWriter.WriteHeader(status)
}

func (r *statusRecorder) Write(data []byte) (int, error) {
	if !r.wrote {
		r.status = http.StatusOK
		r.wrote = true
	}
	return r.ResponseWriter.Write(data)
}

// Flush 保留 SSE 流式刷新能力
func (r *statusRecorder) Flush() {
	if flusher, ok := r.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

// Hijack 保留 WebSocket / 连接升级能力
func (r *statusRecorder) Hijack() (net.Conn, *bufio.ReadWriter, error) {
	hijacker, ok := r.ResponseWriter.(http.Hijacker)
	if !ok {
		return nil, nil, errors.New("底层 ResponseWriter 不支持 Hijack")
	}
	return hijacker.Hijack()
}

// Unwrap 让 http.ResponseController 能拿到原始 ResponseWriter
func (r *statusRecorder) Unwrap() http.ResponseWriter {
	return r.ResponseWriter
}

// SpanContextFromRequest 读取请求上下文中的链路标识（日志与排障用）
func SpanContextFromRequest(r *http.Request) trace.SpanContext {
	if r == nil {
		return trace.SpanContext{}
	}
	return trace.SpanContextFromContext(r.Context())
}
