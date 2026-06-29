/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\infra\metrics\registry_types.go
 * @Description: 指标快照的数据结构
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package metrics

import (
	"time"
)

// MCPStats MCP 服务健康概况
//
// [EN] MCP server health summary.
type MCPStats struct {
	Enabled    bool
	Healthy    bool
	Tools      int
	LastError  string
	LastCallAt time.Time
}

// MCPToolStats 单个 MCP 工具的调用次数与延迟
//
// [EN] Call count and latency of one MCP tool.
type MCPToolStats struct {
	Tool    string
	Calls   int64
	Errors  int64
	Latency Histogram
}

// ModelStats 单个模型通道（provider / model / role）的调用指标
//
// [EN] Call metrics for one model channel (provider/model/role).
type ModelStats struct {
	Provider         string
	Model            string
	Role             string
	Calls            int64
	Errors           int64
	PromptTokens     int64
	CompletionTokens int64
	Latency          Histogram
}

// ToolStats 单个助手工具的调用指标
//
// [EN] Call metrics of one assistant tool.
type ToolStats struct {
	Tool    string
	Calls   int64
	Errors  int64
	Latency Histogram
}

// ApprovalStats 审批裁决计数：allow / deny / timeout / auto_allow / auto_deny
//
// [EN] Approval decision counts.
type ApprovalStats struct {
	Decision string
	Count    int64
}

// KnowledgeStats 知识检索指标
//
// [EN] Knowledge retrieval metrics.
type KnowledgeStats struct {
	Operation string
	Calls     int64
	Errors    int64
	Hits      int64
	Latency   Histogram
}

// HTTPStats 控制面 HTTP 请求指标
//
// [EN] Control-plane HTTP request metrics.
type HTTPStats struct {
	Method  string
	Route   string
	Status  string
	Calls   int64
	Latency Histogram
}

// RuntimeStats 运行时指标快照：与集群压测快照合并后一起渲染
//
// 趋势采样：近 TrendWindowSeconds 内按分区聚合的 P95，供控制台画趋势小图
//
// [EN] Runtime metrics snapshot merged with the cluster load-test snapshot.
// [EN] Trend holds per-area aggregated P95 samples within TrendWindowSeconds for the console chart.
type RuntimeStats struct {
	MCP       MCPStats
	MCPTools  []MCPToolStats
	Models    []ModelStats
	Tools     []ToolStats
	Approvals []ApprovalStats
	Knowledge []KnowledgeStats
	HTTP      []HTTPStats
	Trend     []TrendPoint
	// 趋势元数据随快照下发，前端按清单动态渲染分区与窗口，不再维护平行硬编码
	TrendAreas           []TrendArea
	TrendWindowOptions   []int
	TrendWindowSeconds   int
	TrendIntervalSeconds int
}

// 趋势采样参数：10 秒一个点，采样环最多保留 60 分钟，接口按请求窗口裁剪
const (
	TrendInterval = 10 * time.Second
	// DefaultTrendWindow 默认返回近 15 分钟；够看短时劣化又不至于让快照过大
	DefaultTrendWindow = 15 * time.Minute
	// MaxTrendWindow 采样环保留上限；超过窗口的旧点直接丢弃
	MaxTrendWindow = 60 * time.Minute
)

// trendWindows 可选窗口清单：前端按钮按快照里的 TrendWindowOptions 动态渲染
var trendWindows = []time.Duration{5 * time.Minute, DefaultTrendWindow, 30 * time.Minute, MaxTrendWindow}

// TrendArea 趋势分区元数据：Key 对应 TrendPoint.Values 的键
//
// [EN] Trend area metadata; Key indexes the Values map of each TrendPoint.
type TrendArea struct {
	Key   string
	Label string
}

// TrendAreas 趋势分区清单：分区与实时指标一一对应，新增分区只在这里登记
//
// [EN] Trend area catalog: the single place to register a new trend area.
var TrendAreas = []TrendArea{
	{Key: "mcp", Label: "MCP 工具"},
	{Key: "model", Label: "模型通道"},
	{Key: "tool", Label: "助手工具"},
	{Key: "knowledge", Label: "知识检索"},
	{Key: "http", Label: "控制面 HTTP"},
}

// TrendPoint 一次采样的分区 P95（秒）：Values 的键集合与 TrendAreas 一致，
// 分区内所有直方图合并后求分位，与 PromQL sum by (le) + histogram_quantile 口径一致
//
// [EN] One sampled per-area P95 in seconds; Values is keyed by TrendAreas and each area
// [EN] merges its histograms first, matching PromQL sum by (le) + histogram_quantile.
type TrendPoint struct {
	At     time.Time
	Values map[string]float64
}

type mcpEntry struct {
	calls   int64
	errors  int64
	latency *Histogram
}

type modelEntry struct {
	calls            int64
	errors           int64
	promptTokens     int64
	completionTokens int64
	latency          *Histogram
}

type toolEntry struct {
	calls   int64
	errors  int64
	latency *Histogram
}

type knowledgeEntry struct {
	calls   int64
	errors  int64
	hits    int64
	latency *Histogram
}

type httpEntry struct {
	calls   int64
	latency *Histogram
}
