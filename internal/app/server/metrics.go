/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\app\server\metrics.go
 * @Description: Prometheus 文本指标与运行时指标 JSON 端点
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package server

import (
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/kamalyes/go-stress/internal/infra/metrics"
)

// handleMetrics Prometheus 文本指标
//
// [EN] Serves Prometheus text metrics.
func (hs *consoleServer) handleMetrics(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(metrics.Render(hs.master.MetricsSnapshot())))
}

// handleObservabilityRuntime GET /api/v1/observability/runtime：进程内运行时指标快照
//
// 支持 window 查询参数（Go duration，如 5m / 15m / 30m / 60m），只影响趋势窗口；
// 控制台可观测页直接消费这份 JSON，字段与 metrics.RuntimeStats 一一对应，
// 与 Prometheus 文本端点共用同一个注册表，不额外维护第二份统计口径。
//
// [EN] Returns the runtime metrics snapshot as JSON; the optional window query parameter
// [EN] (Go duration) only trims the trend window. Shares one registry with /metrics.
func (hs *consoleServer) handleObservabilityRuntime(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		hs.writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "只支持 GET"})
		return
	}
	window, err := trendWindowFromQuery(r.URL.Query().Get("window"))
	if err != nil {
		hs.writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	snapshot := metrics.RuntimeSnapshotWindow(window)
	if snapshot == nil {
		// 注册表被显式清空时仍返回稳定结构，前端不必区分空对象
		// [EN] Keep the response shape stable even when the registry is empty.
		snapshot = &metrics.RuntimeStats{}
	}
	hs.writeJSON(w, http.StatusOK, snapshot)
}

// trendWindowFromQuery 解析趋势窗口参数：空值取默认 15 分钟，非法或越界直接报错
//
// 不静默截断越界值：调用方传 2h 却拿到 60m 数据，比直接报错更难排查
//
// [EN] Parses the trend window query parameter; empty uses the default and invalid or
// [EN] out-of-range values fail loudly instead of being silently clamped.
func trendWindowFromQuery(raw string) (time.Duration, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return metrics.DefaultTrendWindow, nil
	}
	window, err := time.ParseDuration(raw)
	if err != nil {
		return 0, fmt.Errorf("window 参数不合法: %q，示例 5m / 15m / 30m / 60m", raw)
	}
	if window <= 0 || window > metrics.MaxTrendWindow {
		return 0, fmt.Errorf("window 需在 (0, %s] 内，实际 %s", metrics.MaxTrendWindow, raw)
	}
	return window, nil
}
