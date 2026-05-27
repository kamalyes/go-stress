/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\model\model_tool_router.go
 * @Description: 工具路由领域模型：单工具调用统计与路由权重
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package model

import "time"

// ToolStat 单个工具的调用统计
//
// # Calls 总调用次数，Success 成功次数，Failures 失败次数，TotalMS 累计耗时毫秒
//
// [EN] Per-tool call statistics used to derive routing weights.
type ToolStat struct {
	Name       string    `json:"name"`
	Calls      int       `json:"calls"`
	Success    int       `json:"success"`
	Failures   int       `json:"failures"`
	TotalMS    int64     `json:"total_ms"`
	LastUsedAt time.Time `json:"last_used_at"`
}

// ToolWeight 工具路由权重：成功率为主，耗时越低加分越多
//
// [EN] Routing weight derived from success rate and average latency.
type ToolWeight struct {
	Name        string  `json:"name"`
	Weight      float64 `json:"weight"`
	SuccessRate float64 `json:"success_rate"`
	AvgMS       float64 `json:"avg_ms"`
	Calls       int     `json:"calls"`
}
