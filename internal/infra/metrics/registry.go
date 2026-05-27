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
// [EN] Cumulative bucket histogram; the last bucket is +Inf.
type Histogram struct {
	Count   int64
	Sum     float64
	Buckets []int64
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

func (h *Histogram) copy() Histogram {
	if h == nil {
		return Histogram{Buckets: make([]int64, len(LatencyBuckets)+1)}
	}
	return Histogram{
		Count:   h.Count,
		Sum:     h.Sum,
		Buckets: append([]int64(nil), h.Buckets...),
	}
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
// [EN] Runtime metrics snapshot merged with the cluster load-test snapshot.
type RuntimeStats struct {
	MCP       MCPStats
	MCPTools  []MCPToolStats
	Models    []ModelStats
	Tools     []ToolStats
	Approvals []ApprovalStats
	Knowledge []KnowledgeStats
	HTTP      []HTTPStats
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
}

var defaultRegistry = NewRegistry()

// DefaultRegistry 返回进程级指标注册表
//
// [EN] Returns the process-wide metrics registry.
func DefaultRegistry() *Registry { return defaultRegistry }

// RuntimeSnapshot 采集进程级运行时指标快照
//
// [EN] Collects the runtime metrics snapshot.
func RuntimeSnapshot() *RuntimeStats { return defaultRegistry.Snapshot() }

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
	if r == nil {
		return nil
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
	}
	for _, tool := range sortedKeys(r.mcpCalls) {
		entry := r.mcpCalls[tool]
		out.MCPTools = append(out.MCPTools, MCPToolStats{
			Tool:    tool,
			Calls:   entry.calls,
			Errors:  entry.errors,
			Latency: entry.latency.copy(),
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
			Latency:          entry.latency.copy(),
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
			Latency: entry.latency.copy(),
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
			Latency:   entry.latency.copy(),
		})
	}
	for _, key := range sortedKeys(r.http) {
		entry := r.http[key]
		parts := strings.Split(key, "\x1f")
		item := HTTPStats{Calls: entry.calls, Latency: entry.latency.copy()}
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
