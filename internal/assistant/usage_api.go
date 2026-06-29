/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-26 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-26 00:00:00
 * @FilePath: \go-stress\internal\assistant\usage_api.go
 * @Description: Token 用量与成本分析接口：按时间区间、模型与供应商聚合，供用量面板展示
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"net/http"
	"time"

	"github.com/kamalyes/go-stress/internal/assistant/modelcatalog"
)

// HandleUsage GET /api/v1/assistant/usage：返回 token 用量与估算成本聚合
//
// 查询参数：range=today|7d|30d|90d|month|all（默认 all）、granularity=daily|monthly（默认 daily）。
// 只读统计，不触发模型调用；没有会话时返回零值而不是错误
//
// [EN] Returns aggregated token usage and estimated cost; never triggers model calls.
func (s *Service) HandleUsage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "只支持 GET"})
		return
	}
	params := r.URL.Query()
	query, err := normalizeUsageQuery(UsageQuery{
		Range:       params.Get("range"),
		Granularity: params.Get("granularity"),
	})
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	// 目录加载失败不阻断统计：未知模型按未计价处理
	catalog, loadErr := modelcatalog.Load("")
	if loadErr != nil {
		catalog = nil
	}
	report := buildUsageReport(s.sessions.UsageRecords(), catalog, query, time.Now())
	writeJSON(w, http.StatusOK, map[string]any{
		"usage": report,
	})
}
