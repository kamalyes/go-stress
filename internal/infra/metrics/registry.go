/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\infra\metrics\registry.go
 * @Description: 进程内运行时指标注册表：MCP 健康与延迟、模型/工具/审批/知识检索与控制面 HTTP 指标
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package metrics

import (
	"sort"
	"strings"
	"sync"
	"time"
)

// LatencyBuckets 延迟直方图桶边界（秒），与 PromQL histogram_quantile 配套
//
// [EN] Latency histogram bucket bounds in seconds, matching PromQL histogram_quantile.
var LatencyBuckets = []float64{0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10}

// Histogram 累计桶直方图：Buckets 长度固定为 len(LatencyBuckets)+1（最后一个是 +Inf）
//
// P50 / P95 在生成快照时按 Prometheus histogram_quantile 的桶内线性插值算好，
// 控制台直接展示，不再让前端硬编码一份分桶边界与算法
//
// [EN] Cumulative bucket histogram; the last bucket is +Inf. P50/P95 are precomputed in the
// [EN] snapshot with the same in-bucket interpolation as Prometheus histogram_quantile.
type Histogram struct {
	Count   int64
	Sum     float64
	Buckets []int64
	P50     float64
	P95     float64
}

func newHistogram() *Histogram {
	return &Histogram{Buckets: make([]int64, len(LatencyBuckets)+1)}
}

func (h *Histogram) observe(seconds float64) {
	if h == nil {
		return
	}
	if len(h.Buckets) != len(LatencyBuckets)+1 {
		h.Buckets = make([]int64, len(LatencyBuckets)+1)
	}
	for i, bound := range LatencyBuckets {
		if seconds <= bound {
			h.Buckets[i]++
		}
	}
	h.Buckets[len(LatencyBuckets)]++
	h.Count++
	h.Sum += seconds
}

// Quantile 计算分位数（秒）：与 Prometheus histogram_quantile 一致，命中桶内按 rank 线性插值
//
// 落进 +Inf 桶时只能返回最后一个有限边界，这是累计桶直方图的固有上界
//
// [EN] Returns the quantile in seconds with the same interpolation as Prometheus
// [EN] histogram_quantile; values landing in +Inf fall back to the last finite bound.
func (h *Histogram) Quantile(q float64) float64 {
	if h == nil || h.Count <= 0 || q <= 0 {
		return 0
	}
	if q > 1 {
		q = 1
	}
	if len(h.Buckets) != len(LatencyBuckets)+1 {
		return 0
	}
	rank := q * float64(h.Count)
	// 默认落进 +Inf 桶：此时上下界都取最后一个有限边界
	idx := len(LatencyBuckets)
	for i := range LatencyBuckets {
		if float64(h.Buckets[i]) >= rank {
			idx = i
			break
		}
	}
	var prev int64
	lower := 0.0
	if idx > 0 {
		prev = h.Buckets[idx-1]
		lower = LatencyBuckets[idx-1]
	}
	upper := LatencyBuckets[len(LatencyBuckets)-1]
	if idx < len(LatencyBuckets) {
		upper = LatencyBuckets[idx]
	}
	inBucket := float64(h.Buckets[idx] - prev)
	if inBucket <= 0 {
		return upper
	}
	return lower + (upper-lower)*(rank-float64(prev))/inBucket
}

// snapshot 生成对外快照：拷贝累计桶并算好 P50 / P95
//
// [EN] Builds the exported snapshot, copying buckets and computing P50/P95.
func (h *Histogram) snapshot() Histogram {
	if h == nil {
		return Histogram{Buckets: make([]int64, len(LatencyBuckets)+1)}
	}
	out := Histogram{
		Count:   h.Count,
		Sum:     h.Sum,
		Buckets: append([]int64(nil), h.Buckets...),
	}
	out.P50 = out.Quantile(0.5)
	out.P95 = out.Quantile(0.95)
	return out
}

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

// Registry 进程内指标注册表：所有组件只写指标，渲染统一走 Snapshot + Render
//
// [EN] Process-wide metrics registry: components record events, Snapshot + Render produce text.
type Registry struct {
	mu sync.Mutex

	mcpEnabled   bool
	mcpHealthy   bool
	mcpTools     int
	mcpLastError string
	mcpLastCall  time.Time
	mcpCalls     map[string]*mcpEntry
	models       map[string]*modelEntry
	tools        map[string]*toolEntry
	approvals    map[string]int64
	knowledge    map[string]*knowledgeEntry
	http         map[string]*httpEntry

	// trend 是采样环：只追加采样点，超过窗口的旧点直接丢弃
	trend     []TrendPoint
	trendOnce sync.Once
}

var defaultRegistry = NewRegistry()

// DefaultRegistry 返回进程级指标注册表
//
// [EN] Returns the process-wide metrics registry.
func DefaultRegistry() *Registry { return defaultRegistry }

// RuntimeSnapshot 采集进程级运行时指标快照（默认近 15 分钟趋势）
//
// 首次调用时启动趋势采样器：只有真正有人读指标才常驻这一个 goroutine
//
// [EN] Collects the runtime metrics snapshot and lazily starts the trend sampler on first use.
func RuntimeSnapshot() *RuntimeStats {
	return RuntimeSnapshotWindow(DefaultTrendWindow)
}

// RuntimeSnapshotWindow 按指定窗口采集进程级快照：window<=0 取默认，超过上限按上限截断
//
// [EN] Collects the runtime snapshot for the given window; non-positive falls back to the
// [EN] default and values above MaxTrendWindow are clamped.
func RuntimeSnapshotWindow(window time.Duration) *RuntimeStats {
	defaultRegistry.startTrendSampler()
	return defaultRegistry.SnapshotWindow(window)
}

// NewRegistry 创建独立注册表（测试用）
func NewRegistry() *Registry {
	return &Registry{
		mcpCalls:  make(map[string]*mcpEntry),
		models:    make(map[string]*modelEntry),
		tools:     make(map[string]*toolEntry),
		approvals: make(map[string]int64),
		knowledge: make(map[string]*knowledgeEntry),
		http:      make(map[string]*httpEntry),
	}
}

// Reset 清空注册表，测试隔离用
func (r *Registry) Reset() {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.mcpEnabled = false
	r.mcpHealthy = false
	r.mcpTools = 0
	r.mcpLastError = ""
	r.mcpLastCall = time.Time{}
	r.mcpCalls = make(map[string]*mcpEntry)
	r.models = make(map[string]*modelEntry)
	r.tools = make(map[string]*toolEntry)
	r.approvals = make(map[string]int64)
	r.knowledge = make(map[string]*knowledgeEntry)
	r.http = make(map[string]*httpEntry)
	r.trend = nil
}

// startTrendSampler 启动趋势采样器：启动即采一点，之后每 TrendInterval 采一次
//
// 注册表随进程存活，采样器不需要额外停止逻辑；窗口裁剪保证快照不会无限增长
//
// [EN] Starts the trend sampler: samples immediately, then every TrendInterval.
func (r *Registry) startTrendSampler() {
	if r == nil {
		return
	}
	r.trendOnce.Do(func() {
		r.sampleTrend()
		go func() {
			ticker := time.NewTicker(TrendInterval)
			defer ticker.Stop()
			for range ticker.C {
				r.sampleTrend()
			}
		}()
	})
}

// sampleTrend 记录一次分区 P95 采样，并裁掉 MaxTrendWindow 之外的旧点
//
// [EN] Records one per-area P95 sample and trims points outside MaxTrendWindow.
func (r *Registry) sampleTrend() {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	r.trend = append(r.trend, TrendPoint{
		At:     now,
		Values: r.areaP95(),
	})
	cutoff := now.Add(-MaxTrendWindow)
	kept := r.trend[:0]
	for _, point := range r.trend {
		if !point.At.Before(cutoff) {
			kept = append(kept, point)
		}
	}
	r.trend = kept
}

// areaP95 汇总各分区的合并 P95：键与 TrendAreas 一一对应，调用方持有 r.mu
//
// [EN] Builds the per-area merged P95 map keyed by TrendAreas; caller holds r.mu.
func (r *Registry) areaP95() map[string]float64 {
	return map[string]float64{
		"mcp":       aggregateP95(latenciesOf(r.mcpCalls, func(entry *mcpEntry) *Histogram { return entry.latency })),
		"model":     aggregateP95(latenciesOf(r.models, func(entry *modelEntry) *Histogram { return entry.latency })),
		"tool":      aggregateP95(latenciesOf(r.tools, func(entry *toolEntry) *Histogram { return entry.latency })),
		"knowledge": aggregateP95(latenciesOf(r.knowledge, func(entry *knowledgeEntry) *Histogram { return entry.latency })),
		"http":      aggregateP95(latenciesOf(r.http, func(entry *httpEntry) *Histogram { return entry.latency })),
	}
}

// latenciesOf 收集同一类条目的延迟直方图
//
// [EN] Collects latency histograms from one entry map.
func latenciesOf[V any](m map[string]V, pick func(V) *Histogram) []*Histogram {
	out := make([]*Histogram, 0, len(m))
	for _, entry := range m {
		out = append(out, pick(entry))
	}
	return out
}

// aggregateP95 合并分区内全部直方图后求 P95：分桶先相加再插值，不是平均各自的分位数
//
// [EN] Merges every histogram in an area before computing P95; buckets are summed, not averaged.
func aggregateP95(histograms []*Histogram) float64 {
	merged := Histogram{Buckets: make([]int64, len(LatencyBuckets)+1)}
	for _, hist := range histograms {
		if hist == nil || hist.Count <= 0 || len(hist.Buckets) != len(LatencyBuckets)+1 {
			continue
		}
		merged.Count += hist.Count
		merged.Sum += hist.Sum
		for i, value := range hist.Buckets {
			merged.Buckets[i] += value
		}
	}
	return merged.Quantile(0.95)
}

// SetMCPHealth 更新 MCP 服务健康状态
//
// [EN] Updates MCP server health gauges.
func (r *Registry) SetMCPHealth(enabled, healthy bool, tools int, lastError string) {
	if r == nil {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.mcpEnabled = enabled
	r.mcpHealthy = healthy
	r.mcpTools = tools
	r.mcpLastError = lastError
}

// RecordMCPCall 记录一次 MCP 工具调用延迟与错误
//
// [EN] Records one MCP tool call latency and error.
func (r *Registry) RecordMCPCall(tool string, duration time.Duration, err error) {
	if r == nil {
		return
	}
	tool = strings.TrimSpace(tool)
	if tool == "" {
		tool = "unknown"
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	entry := r.mcpCalls[tool]
	if entry == nil {
		entry = &mcpEntry{latency: newHistogram()}
		r.mcpCalls[tool] = entry
	}
	entry.calls++
	// 健康状态由 MCP 服务自身维护：单次工具报错只计入错误数，不把整体服务标成不可用
	if err != nil {
		entry.errors++
		r.mcpLastError = err.Error()
	} else {
		r.mcpLastError = ""
	}
	entry.latency.observe(duration.Seconds())
	r.mcpLastCall = time.Now()
}

// RecordModelCall 记录一次模型调用延迟、错误与 token 用量
//
// [EN] Records one model call latency, error and token usage.
func (r *Registry) RecordModelCall(provider, model, role string, duration time.Duration, err error, promptTokens, completionTokens int) {
	if r == nil {
		return
	}
	provider = fallbackLabel(provider, "unknown")
	model = fallbackLabel(model, "unknown")
	role = fallbackLabel(role, "main")
	key := strings.Join([]string{provider, model, role}, "\x1f")
	r.mu.Lock()
	defer r.mu.Unlock()
	entry := r.models[key]
	if entry == nil {
		entry = &modelEntry{latency: newHistogram()}
		r.models[key] = entry
	}
	entry.calls++
	if err != nil {
		entry.errors++
	}
	entry.promptTokens += int64(promptTokens)
	entry.completionTokens += int64(completionTokens)
	entry.latency.observe(duration.Seconds())
}

// RecordToolCall 记录一次助手工具调用延迟与错误
//
// [EN] Records one assistant tool call latency and error.
func (r *Registry) RecordToolCall(tool string, duration time.Duration, err error) {
	if r == nil {
		return
	}
	tool = fallbackLabel(tool, "unknown")
	r.mu.Lock()
	defer r.mu.Unlock()
	entry := r.tools[tool]
	if entry == nil {
		entry = &toolEntry{latency: newHistogram()}
		r.tools[tool] = entry
	}
	entry.calls++
	if err != nil {
		entry.errors++
	}
	entry.latency.observe(duration.Seconds())
}

// RecordApproval 记录一次审批裁决
//
// [EN] Records one approval decision.
func (r *Registry) RecordApproval(decision string) {
	if r == nil {
		return
	}
	decision = fallbackLabel(decision, "unknown")
	r.mu.Lock()
	defer r.mu.Unlock()
	r.approvals[decision]++
}

// RecordKnowledge 记录一次知识检索调用
//
// [EN] Records one knowledge retrieval call.
func (r *Registry) RecordKnowledge(operation string, duration time.Duration, err error, hits int) {
	if r == nil {
		return
	}
	operation = fallbackLabel(operation, "search")
	r.mu.Lock()
	defer r.mu.Unlock()
	entry := r.knowledge[operation]
	if entry == nil {
		entry = &knowledgeEntry{latency: newHistogram()}
		r.knowledge[operation] = entry
	}
	entry.calls++
	if err != nil {
		entry.errors++
	}
	if hits > 0 {
		entry.hits += int64(hits)
	}
	entry.latency.observe(duration.Seconds())
}

// RecordHTTPRequest 记录一次控制面 HTTP 请求
//
// [EN] Records one control-plane HTTP request.
func (r *Registry) RecordHTTPRequest(method, route string, status int, duration time.Duration) {
	if r == nil {
		return
	}
	method = fallbackLabel(strings.ToUpper(method), "GET")
	route = fallbackLabel(route, "/")
	statusText := statusLabel(status)
	key := strings.Join([]string{method, route, statusText}, "\x1f")
	r.mu.Lock()
	defer r.mu.Unlock()
	entry := r.http[key]
	if entry == nil {
		entry = &httpEntry{latency: newHistogram()}
		r.http[key] = entry
	}
	entry.calls++
	entry.latency.observe(duration.Seconds())
}

func fallbackLabel(value, fallback string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return fallback
	}
	return value
}

func statusLabel(status int) string {
	if status <= 0 {
		return "0"
	}
	switch {
	case status < 100:
		return "unknown"
	default:
		return itoa(status)
	}
}

func itoa(v int) string {
	if v == 0 {
		return "0"
	}
	negative := v < 0
	if negative {
		v = -v
	}
	var buf [20]byte
	i := len(buf)
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if negative {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

// Snapshot 生成稳定的运行时指标快照（按标签排序便于 diff 与测试）
//
// [EN] Produces a deterministic runtime metrics snapshot sorted by labels.
func (r *Registry) Snapshot() *RuntimeStats {
	return r.SnapshotWindow(DefaultTrendWindow)
}

// SnapshotWindow 按窗口生成快照：趋势只返回窗口内的采样点，其余分区不受影响
//
// [EN] Produces the snapshot filtered to the requested trend window.
func (r *Registry) SnapshotWindow(window time.Duration) *RuntimeStats {
	if r == nil {
		return nil
	}
	if window <= 0 {
		window = DefaultTrendWindow
	}
	if window > MaxTrendWindow {
		window = MaxTrendWindow
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	out := &RuntimeStats{
		MCP: MCPStats{
			Enabled:    r.mcpEnabled,
			Healthy:    r.mcpHealthy,
			Tools:      r.mcpTools,
			LastError:  r.mcpLastError,
			LastCallAt: r.mcpLastCall,
		},
		TrendAreas:           append([]TrendArea(nil), TrendAreas...),
		TrendWindowOptions:   trendWindowSeconds(),
		TrendWindowSeconds:   int(window / time.Second),
		TrendIntervalSeconds: int(TrendInterval / time.Second),
	}
	for _, tool := range sortedKeys(r.mcpCalls) {
		entry := r.mcpCalls[tool]
		out.MCPTools = append(out.MCPTools, MCPToolStats{
			Tool:    tool,
			Calls:   entry.calls,
			Errors:  entry.errors,
			Latency: entry.latency.snapshot(),
		})
	}
	for _, key := range sortedKeys(r.models) {
		entry := r.models[key]
		parts := strings.Split(key, "\x1f")
		item := ModelStats{
			Calls:            entry.calls,
			Errors:           entry.errors,
			PromptTokens:     entry.promptTokens,
			CompletionTokens: entry.completionTokens,
			Latency:          entry.latency.snapshot(),
		}
		if len(parts) > 0 {
			item.Provider = parts[0]
		}
		if len(parts) > 1 {
			item.Model = parts[1]
		}
		if len(parts) > 2 {
			item.Role = parts[2]
		}
		out.Models = append(out.Models, item)
	}
	for _, tool := range sortedKeys(r.tools) {
		entry := r.tools[tool]
		out.Tools = append(out.Tools, ToolStats{
			Tool:    tool,
			Calls:   entry.calls,
			Errors:  entry.errors,
			Latency: entry.latency.snapshot(),
		})
	}
	for _, decision := range sortedKeysInt64(r.approvals) {
		out.Approvals = append(out.Approvals, ApprovalStats{Decision: decision, Count: r.approvals[decision]})
	}
	for _, operation := range sortedKeys(r.knowledge) {
		entry := r.knowledge[operation]
		out.Knowledge = append(out.Knowledge, KnowledgeStats{
			Operation: operation,
			Calls:     entry.calls,
			Errors:    entry.errors,
			Hits:      entry.hits,
			Latency:   entry.latency.snapshot(),
		})
	}
	for _, key := range sortedKeys(r.http) {
		entry := r.http[key]
		parts := strings.Split(key, "\x1f")
		item := HTTPStats{Calls: entry.calls, Latency: entry.latency.snapshot()}
		if len(parts) > 0 {
			item.Method = parts[0]
		}
		if len(parts) > 1 {
			item.Route = parts[1]
		}
		if len(parts) > 2 {
			item.Status = parts[2]
		}
		out.HTTP = append(out.HTTP, item)
	}
	if len(r.trend) > 0 {
		// 拷贝窗口内采样点与值表，避免页面渲染期间采样器追加导致数据被并发改写
		// [EN] Copy samples and value maps inside the window so the sampler can keep appending.
		cutoff := time.Now().Add(-window)
		for _, point := range r.trend {
			if point.At.Before(cutoff) {
				continue
			}
			values := make(map[string]float64, len(point.Values))
			for area, p95 := range point.Values {
				values[area] = p95
			}
			out.Trend = append(out.Trend, TrendPoint{At: point.At, Values: values})
		}
	}
	return out
}

// trendWindowSeconds 把可选窗口换算成秒，随快照下发给控制台
//
// [EN] Converts selectable windows into seconds for the console snapshot.
func trendWindowSeconds() []int {
	out := make([]int, 0, len(trendWindows))
	for _, window := range trendWindows {
		out = append(out, int(window/time.Second))
	}
	return out
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func sortedKeysInt64(m map[string]int64) []string {
	return sortedKeys(m)
}
