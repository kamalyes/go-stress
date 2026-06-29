/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\infra\metrics\registry_record.go
 * @Description: 各类调用的指标记录
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package metrics

import (
	"strings"
	"time"
)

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
