/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\app\server\metrics.go
 * @Description: Prometheus 文本指标端点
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
