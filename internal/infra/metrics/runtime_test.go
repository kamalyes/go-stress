/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\infra\metrics\runtime_test.go
 * @Description: 运行时指标单测：MCP、模型、工具、审批、知识检索与控制面 HTTP 渲染
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package metrics

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestRuntimeMetricsRender(t *testing.T) {
	registry := NewRegistry()
	registry.SetMCPHealth(true, true, 12, "")
	registry.RecordMCPCall("stress_run", 120*time.Millisecond, nil)
	registry.RecordMCPCall("stress_run", 80*time.Millisecond, errors.New("boom"))
	registry.RecordModelCall("api.example.com", "gpt-x", "main", 2*time.Second, nil, 100, 50)
	registry.RecordModelCall("api.example.com", "gpt-x", "main", 3*time.Second, errors.New("timeout"), 10, 0)
	registry.RecordToolCall("stress_run", 150*time.Millisecond, nil)
	registry.RecordToolCall("stress_run", 50*time.Millisecond, errors.New("bad args"))
	registry.RecordApproval("allow")
	registry.RecordApproval("timeout")
	registry.RecordKnowledge("search", 30*time.Millisecond, nil, 3)
	registry.RecordHTTPRequest("GET", "/api/v1/plans/:id", 200, 40*time.Millisecond)

	text := Render(Snapshot{Runtime: registry.Snapshot()})
	expects := []string{
		"go_stress_mcp_up 1",
		"go_stress_mcp_tools 12",
		`go_stress_mcp_tool_calls_total{tool="stress_run",status="ok"} 1`,
		`go_stress_mcp_tool_calls_total{tool="stress_run",status="error"} 1`,
		"go_stress_mcp_tool_call_duration_seconds_bucket{tool=\"stress_run\",le=\"0.1\"} 1",
		"go_stress_mcp_tool_call_duration_seconds_bucket{tool=\"stress_run\",le=\"+Inf\"} 2",
		"go_stress_mcp_tool_call_duration_seconds_sum{tool=\"stress_run\"} 0.200000",
		"go_stress_mcp_tool_call_duration_seconds_count{tool=\"stress_run\"} 2",
		`go_stress_llm_calls_total{provider="api.example.com",model="gpt-x",role="main",status="ok"} 1`,
		`go_stress_llm_calls_total{provider="api.example.com",model="gpt-x",role="main",status="error"} 1`,
		`go_stress_llm_tokens_total{provider="api.example.com",model="gpt-x",role="main",type="prompt"} 110`,
		`go_stress_llm_tokens_total{provider="api.example.com",model="gpt-x",role="main",type="completion"} 50`,
		`go_stress_assistant_tool_calls_total{tool="stress_run",status="ok"} 1`,
		`go_stress_assistant_tool_calls_total{tool="stress_run",status="error"} 1`,
		`go_stress_assistant_approvals_total{decision="allow"} 1`,
		`go_stress_assistant_approvals_total{decision="timeout"} 1`,
		`go_stress_knowledge_retrieval_total{operation="search",status="ok"} 1`,
		`go_stress_knowledge_retrieval_hits_total{operation="search"} 3`,
		`go_stress_control_http_requests_total{method="GET",route="/api/v1/plans/:id",status="200"} 1`,
		`go_stress_control_http_request_duration_seconds_count{method="GET",route="/api/v1/plans/:id",status="200"} 1`,
	}
	for _, expect := range expects {
		if !strings.Contains(text, expect) {
			t.Errorf("渲染结果缺少 %q\n%s", expect, text)
		}
	}
}

func TestRegistryResetAndMCPHealth(t *testing.T) {
	registry := NewRegistry()
	registry.SetMCPHealth(true, true, 1, "")
	registry.RecordMCPCall("browser_open", time.Millisecond, errors.New("down"))
	registry.RecordApproval("deny")
	snapshot := registry.Snapshot()
	if !snapshot.MCP.Healthy || snapshot.MCP.LastError != "down" {
		t.Fatalf("工具报错不应改变 MCP 健康状态，仅记录最近错误: %+v", snapshot.MCP)
	}
	if len(snapshot.MCPTools) != 1 || snapshot.MCPTools[0].Errors != 1 {
		t.Fatalf("MCP 工具统计不符: %+v", snapshot.MCPTools)
	}
	registry.Reset()
	empty := registry.Snapshot()
	if len(empty.MCPTools) != 0 || len(empty.Approvals) != 0 {
		t.Fatalf("重置后应清空统计: %+v", empty)
	}
}
