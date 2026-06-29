/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\infra\observability\tracing.go
 * @Description: 控制面 OpenTelemetry 链路初始化：按环境变量选择导出器，未配置时保持无导出
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package observability

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/exporters/stdout/stdouttrace"
	"go.opentelemetry.io/otel/propagation"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
)

// Config 链路初始化参数
//
// [EN] Tracing bootstrap configuration.
type Config struct {
	ServiceName string
	Version     string
}

// SetupTracing 初始化 OpenTelemetry TracerProvider
//
// 导出器由环境变量决定：
//   - OTEL_TRACES_EXPORTER=stdout：标准输出（本地调试）
//   - OTEL_TRACES_EXPORTER=otlp 或配置了 OTEL_EXPORTER_OTLP_ENDPOINT：OTLP/HTTP
//   - 未配置：不导出 span，但仍设置 W3C 传播器，链路头可透传
//
// 采样率由 OTEL_TRACES_SAMPLER_ARG 控制（0-1，默认 1.0）
//
// [EN] Initializes the OpenTelemetry TracerProvider based on environment variables.
func SetupTracing(ctx context.Context, cfg Config) (func(context.Context) error, bool, error) {
	// W3C TraceContext + Baggage：即使不导出也要透传上游链路头
	otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(
		propagation.TraceContext{},
		propagation.Baggage{},
	))

	exporterName := strings.ToLower(strings.TrimSpace(os.Getenv("OTEL_TRACES_EXPORTER")))
	endpoint := strings.TrimSpace(os.Getenv("OTEL_EXPORTER_OTLP_ENDPOINT"))
	if exporterName == "" && endpoint != "" {
		exporterName = "otlp"
	}
	if exporterName == "" || exporterName == "none" || exporterName == "off" {
		return func(context.Context) error { return nil }, false, nil
	}

	var (
		exporter sdktrace.SpanExporter
		err      error
	)
	switch exporterName {
	case "stdout":
		exporter, err = stdouttrace.New(stdouttrace.WithPrettyPrint())
	case "otlp":
		exporter, err = otlptracehttp.New(ctx)
	default:
		return nil, false, fmt.Errorf("不支持的 OTEL_TRACES_EXPORTER: %s", exporterName)
	}
	if err != nil {
		return nil, false, fmt.Errorf("创建 OpenTelemetry 导出器失败: %w", err)
	}

	serviceName := strings.TrimSpace(cfg.ServiceName)
	if serviceName == "" {
		serviceName = "go-stress-master"
	}
	attrs := []attribute.KeyValue{attribute.String("service.name", serviceName)}
	if version := strings.TrimSpace(cfg.Version); version != "" {
		attrs = append(attrs, attribute.String("service.version", version))
	}
	res := resource.NewSchemaless(attrs...)

	ratio := 1.0
	if raw := strings.TrimSpace(os.Getenv("OTEL_TRACES_SAMPLER_ARG")); raw != "" {
		if parsed, parseErr := strconv.ParseFloat(raw, 64); parseErr == nil && parsed >= 0 && parsed <= 1 {
			ratio = parsed
		}
	}

	provider := sdktrace.NewTracerProvider(
		sdktrace.WithBatcher(exporter),
		sdktrace.WithResource(res),
		sdktrace.WithSampler(sdktrace.ParentBased(sdktrace.TraceIDRatioBased(ratio))),
	)
	otel.SetTracerProvider(provider)
	shutdown := func(shutdownCtx context.Context) error {
		return provider.Shutdown(shutdownCtx)
	}
	return shutdown, true, nil
}
