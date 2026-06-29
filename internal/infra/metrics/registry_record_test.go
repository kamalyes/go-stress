/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\internal\infra\metrics\registry_record_test.go
 * @Description: 测试 registry_record.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package metrics

import (
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestRecordNilRegistry nil 注册表上调用记录函数不应 panic
func TestRecordNilRegistry(t *testing.T) {
	var r *Registry
	assert.NotPanics(t, func() {
		r.SetMCPHealth(true, true, 1, "x")
		r.RecordMCPCall("a", time.Second, nil)
		r.RecordModelCall("p", "m", "r", time.Second, nil, 1, 1)
		r.RecordToolCall("t", time.Second, nil)
		r.RecordApproval("allow")
		r.RecordKnowledge("search", time.Second, nil, 1)
		r.RecordHTTPRequest("GET", "/", 200, time.Second)
	})
}

// TestSetMCPHealth 健康状态字段原样写入快照
func TestSetMCPHealth(t *testing.T) {
	r := NewRegistry()
	r.SetMCPHealth(true, false, 7, "boom")
	mcp := r.Snapshot().MCP
	assert.True(t, mcp.Enabled)
	assert.False(t, mcp.Healthy)
	assert.Equal(t, 7, mcp.Tools)
	assert.Equal(t, "boom", mcp.LastError)
	assert.True(t, mcp.LastCallAt.IsZero(), "未调用工具时最近调用时间为零值")
}

// TestRecordMCPCall 空工具名归为 unknown，成功调用清空最近错误
func TestRecordMCPCall(t *testing.T) {
	r := NewRegistry()
	before := time.Now()
	r.RecordMCPCall("  ", 200*time.Millisecond, errors.New("fail"))
	assert.Equal(t, "fail", r.Snapshot().MCP.LastError)
	r.RecordMCPCall(" unknown ", 20*time.Millisecond, nil)

	snap := r.Snapshot()
	require.Len(t, snap.MCPTools, 1)
	tool := snap.MCPTools[0]
	assert.Equal(t, "unknown", tool.Tool)
	assert.EqualValues(t, 2, tool.Calls)
	assert.EqualValues(t, 1, tool.Errors)
	assert.EqualValues(t, 2, tool.Latency.Count)
	assert.InDelta(t, 0.22, tool.Latency.Sum, 1e-9)
	assert.Empty(t, snap.MCP.LastError, "成功调用应清空最近错误")
	assert.False(t, snap.MCP.LastCallAt.Before(before))
}

// TestRecordModelCall 标签回落默认值、token 累加、错误计数
func TestRecordModelCall(t *testing.T) {
	r := NewRegistry()
	r.RecordModelCall("", " ", "", time.Second, errors.New("x"), 10, 5)
	r.RecordModelCall("unknown", "unknown", "main", time.Second, nil, 3, 2)
	r.RecordModelCall("openai", "gpt", "judge", 500*time.Millisecond, nil, 1, 1)

	snap := r.Snapshot()
	require.Len(t, snap.Models, 2)
	// 按 key 排序：openai 在 unknown 之前
	assert.Equal(t, ModelStats{
		Provider: "openai", Model: "gpt", Role: "judge",
		Calls: 1, PromptTokens: 1, CompletionTokens: 1,
		Latency: snap.Models[0].Latency,
	}, snap.Models[0])
	def := snap.Models[1]
	assert.Equal(t, "unknown", def.Provider)
	assert.Equal(t, "unknown", def.Model)
	assert.Equal(t, "main", def.Role)
	assert.EqualValues(t, 2, def.Calls)
	assert.EqualValues(t, 1, def.Errors)
	assert.EqualValues(t, 13, def.PromptTokens)
	assert.EqualValues(t, 7, def.CompletionTokens)
	assert.EqualValues(t, 2, def.Latency.Count)
}

// TestRecordToolCall 工具名去空白并按名称聚合
func TestRecordToolCall(t *testing.T) {
	r := NewRegistry()
	r.RecordToolCall(" search ", time.Millisecond, nil)
	r.RecordToolCall("search", time.Millisecond, errors.New("e"))
	r.RecordToolCall("", time.Millisecond, nil)

	snap := r.Snapshot()
	require.Len(t, snap.Tools, 2)
	assert.Equal(t, "search", snap.Tools[0].Tool)
	assert.EqualValues(t, 2, snap.Tools[0].Calls)
	assert.EqualValues(t, 1, snap.Tools[0].Errors)
	assert.Equal(t, "unknown", snap.Tools[1].Tool)
	assert.EqualValues(t, 1, snap.Tools[1].Calls)
}

// TestRecordApproval 按裁决计数，空裁决归为 unknown
func TestRecordApproval(t *testing.T) {
	r := NewRegistry()
	for _, d := range []string{"allow", "deny", "allow", "", " "} {
		r.RecordApproval(d)
	}
	assert.Equal(t, []ApprovalStats{
		{Decision: "allow", Count: 2},
		{Decision: "deny", Count: 1},
		{Decision: "unknown", Count: 2},
	}, r.Snapshot().Approvals)
}

// TestRecordKnowledge 空操作归为 search，负命中数不扣减
func TestRecordKnowledge(t *testing.T) {
	r := NewRegistry()
	r.RecordKnowledge("", time.Millisecond, nil, 3)
	r.RecordKnowledge("search", time.Millisecond, errors.New("e"), -5)
	r.RecordKnowledge("rerank", time.Millisecond, nil, 0)

	snap := r.Snapshot()
	require.Len(t, snap.Knowledge, 2)
	assert.Equal(t, "rerank", snap.Knowledge[0].Operation)
	assert.EqualValues(t, 0, snap.Knowledge[0].Hits)
	s := snap.Knowledge[1]
	assert.Equal(t, "search", s.Operation)
	assert.EqualValues(t, 2, s.Calls)
	assert.EqualValues(t, 1, s.Errors)
	assert.EqualValues(t, 3, s.Hits)
}

// TestRecordHTTPRequest 方法转大写、空路由回落 /、状态码标签化
func TestRecordHTTPRequest(t *testing.T) {
	r := NewRegistry()
	r.RecordHTTPRequest("post", "/api", 201, time.Millisecond)
	r.RecordHTTPRequest("POST", "/api", 201, time.Millisecond)
	r.RecordHTTPRequest("", "", 0, time.Millisecond)
	r.RecordHTTPRequest("get", "/x", 42, time.Millisecond)

	snap := r.Snapshot()
	require.Len(t, snap.HTTP, 3)
	got := make([][4]any, 0, len(snap.HTTP))
	for _, item := range snap.HTTP {
		got = append(got, [4]any{item.Method, item.Route, item.Status, item.Calls})
	}
	assert.Equal(t, [][4]any{
		{"GET", "/", "0", int64(1)},
		{"GET", "/x", "unknown", int64(1)},
		{"POST", "/api", "201", int64(2)},
	}, got)
}

// TestRecordConcurrent 并发记录计数不丢失
func TestRecordConcurrent(t *testing.T) {
	r := NewRegistry()
	const n = 50
	var wg sync.WaitGroup
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r.RecordToolCall("t", time.Millisecond, nil)
			r.RecordApproval("allow")
			r.RecordHTTPRequest("GET", "/", 200, time.Millisecond)
		}()
	}
	wg.Wait()
	snap := r.Snapshot()
	assert.EqualValues(t, n, snap.Tools[0].Calls)
	assert.EqualValues(t, n, snap.Approvals[0].Count)
	assert.EqualValues(t, n, snap.HTTP[0].Calls)
}

// TestFallbackLabel 去空白后为空才回落
func TestFallbackLabel(t *testing.T) {
	cases := []struct{ in, fb, want string }{
		{"", "d", "d"},
		{"   ", "d", "d"},
		{" a ", "d", "a"},
		{"b", "d", "b"},
	}
	for _, c := range cases {
		assert.Equal(t, c.want, fallbackLabel(c.in, c.fb), "输入 %q", c.in)
	}
}

// TestStatusLabel 非正数为 0，1~99 为 unknown，其余原样
func TestStatusLabel(t *testing.T) {
	cases := map[int]string{
		-1:   "0",
		0:    "0",
		1:    "unknown",
		99:   "unknown",
		100:  "100",
		404:  "404",
		1000: "1000",
	}
	for in, want := range cases {
		assert.Equal(t, want, statusLabel(in), "状态码 %d", in)
	}
}

// TestItoa 与 strconv 结果一致
func TestItoa(t *testing.T) {
	cases := map[int]string{
		0:       "0",
		7:       "7",
		10:      "10",
		123456:  "123456",
		-1:      "-1",
		-90210:  "-90210",
		1 << 40: "1099511627776",
	}
	for in, want := range cases {
		assert.Equal(t, want, itoa(in))
	}
}
