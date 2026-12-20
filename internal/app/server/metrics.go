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
	"net/http"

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
// 控制台可观测页直接消费这份 JSON，字段与 metrics.RuntimeStats 一一对应；
// 与 Prometheus 文本端点共用同一个注册表，不额外维护第二份统计口径。
//
// [EN] Returns the runtime metrics snapshot as JSON; the observability console page consumes it
// [EN] and it shares one registry with the Prometheus text endpoint.
func (hs *consoleServer) handleObservabilityRuntime(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		hs.writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "只支持 GET"})
		return
	}
	snapshot := metrics.RuntimeSnapshot()
	if snapshot == nil {
		// 注册表被显式清空时仍返回稳定结构，前端不必区分空对象
		// [EN] Keep the response shape stable even when the registry is empty.
		snapshot = &metrics.RuntimeStats{}
	}
	hs.writeJSON(w, http.StatusOK, snapshot)
}
