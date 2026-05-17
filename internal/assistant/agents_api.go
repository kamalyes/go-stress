/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 12:40:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 12:40:00
 * @FilePath: \go-stress\assistant\agents_api.go
 * @Description: task 虚拟工具：主会话派生子 agent，结果回填后继续主线
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"

	llmx "github.com/kamalyes/go-llmx"
	"github.com/kamalyes/go-stress/internal/assistant/agent"
)

// taskToolName 主会话里派生子 agent 的虚拟工具名
const taskToolName = "task"

// taskToolDef task 工具定义：把角色清单写进描述，模型不用猜有哪些角色
func (s *Service) taskToolDef() llmx.ToolDef {
	list := s.agents.List()
	roles := make([]string, 0, len(list))
	for _, role := range list {
		roles = append(roles, fmt.Sprintf("%s（%s）", role.Name, role.Description))
	}
	return llmx.ToolDef{
		Name: taskToolName,
		Description: "派生一个子 agent 完成独立子任务可用角色：" + strings.Join(roles, "；") + "" +
			"把任务范围与验收标准写清楚；子 agent 有独立工具白名单与步数上限，结果会回填到这里继续主线" +
			"一步就能做完的小事不要用它，自己直接做",
		Parameters: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"role": map[string]any{
					"type":        "string",
					"description": "角色名：" + strings.Join(s.agents.Names(), " / "),
				},
				"task":    map[string]any{"type": "string", "description": "要子 agent 完成的具体任务与验收标准"},
				"context": map[string]any{"type": "string", "description": "已知上下文：文件路径、报错、期望行为"},
			},
			"required": []string{"role", "task"},
		},
	}
}

// runSubAgent 执行 task 调用，把结构化结果回填给主会话
//
// id 是父会话里这次 task 工具调用的 ID：子 agent 的过程事件都挂在它上面，
// 前端才能把「读了哪个文件、跑了什么命令」落到对应卡片里
func (s *Service) runSubAgent(ctx context.Context, id, arguments string) (string, bool, error) {
	if s.runner == nil || s.agents == nil {
		return "子 agent 未启用", true, nil
	}

	var in struct {
		Role    string `json:"role"`
		Task    string `json:"task"`
		Context string `json:"context"`
	}
	if err := json.Unmarshal([]byte(arguments), &in); err != nil {
		return "task 参数解析失败: " + err.Error(), true, nil
	}

	role, ok := s.agents.Get(in.Role)
	if !ok {
		return fmt.Sprintf("未知角色 %q，可用：%s", in.Role, strings.Join(s.agents.Names(), " / ")), true, nil
	}
	if strings.TrimSpace(in.Task) == "" {
		return "task 不能为空：请写清子任务与验收标准", true, nil
	}

	_, model := s.snapshot()
	if model == nil {
		return "模型未配置，无法派生子 agent", true, nil
	}

	emit, _ := emitFromContext(ctx)
	result := s.runner.Run(ctx, agent.Request{
		AgentID: id,
		Role:    role,
		Task:    in.Task,
		Context: in.Context,
		Model:   model,
		Tools:   s.tools,
		Trace:   agentTracer(emit, id, role.Name),
	})
	data, err := json.Marshal(result)
	if err != nil {
		return "", true, err
	}
	return string(data), result.Error != "", nil
}

// runExplicitAgent 用户直接点名角色：跳过主线模型，由该角色独立完成本轮
func (s *Service) runExplicitAgent(ctx context.Context, roleName string, turns []Turn, emit func(Event)) error {
	if s.runner == nil || s.agents == nil {
		emit(Event{Type: "error", Message: "子 agent 未启用"})
		return nil
	}

	role, ok := s.agents.Get(roleName)
	if !ok {
		emit(Event{Type: "error", Message: fmt.Sprintf(
			"未知角色 %q，可用：%s", roleName, strings.Join(s.agents.Names(), " / "))})
		return nil
	}
	task := lastUserContent(turns)
	if strings.TrimSpace(task) == "" {
		emit(Event{Type: "error", Message: "请先描述要这个角色做什么"})
		return nil
	}

	_, model := s.snapshot()
	if model == nil {
		emit(Event{Type: "error", Message: "模型未配置，无法派发子 agent"})
		return nil
	}

	id := fmt.Sprintf("agent_%d", s.toolSeq.Add(1))
	result := s.runner.Run(ctx, agent.Request{
		AgentID: id,
		Role:    role,
		Task:    task,
		Model:   model,
		Tools:   s.tools,
		Trace:   agentTracer(emit, id, role.Name),
	})
	if strings.TrimSpace(result.Answer) == "" {
		message := result.Error
		if message == "" {
			message = "子 agent 没有返回结论"
		}
		emit(Event{Type: "error", Message: message})
		return nil
	}
	emit(Event{Type: "done", Answer: result.Answer, Steps: result.Steps, ToolCalls: result.ToolCalls})
	return nil
}

// agentTracer 把子 agent 的过程回调翻成 SSE 事件；emit 为空时返回 nil，执行器就不回调
func agentTracer(emit func(Event), agentID, role string) func(agent.TraceEvent) {
	if emit == nil {
		return nil
	}
	return func(trace agent.TraceEvent) {
		switch trace.Kind {
		case "start":
			emit(Event{Type: "agent_start", AgentID: agentID, Role: role, Detail: trace.Detail})
		case "end":
			ok := trace.OK
			emit(Event{
				Type:      "agent_end",
				AgentID:   agentID,
				Role:      role,
				OK:        &ok,
				Answer:    trace.Detail,
				Message:   trace.Err,
				Steps:     trace.Steps,
				ToolCalls: trace.ToolCalls,
				ElapsedMS: trace.ElapsedMS,
			})
		default:
			// start 事件没有结论可带，OK 留空让前端知道这步还在跑
			var ok *bool
			if trace.Status == "end" {
				value := trace.OK
				ok = &value
			}
			emit(Event{
				Type:      "agent_step",
				AgentID:   agentID,
				Role:      role,
				Kind:      trace.Kind,
				Status:    trace.Status,
				Step:      trace.Step,
				Seq:       trace.Seq,
				Name:      trace.Tool,
				Detail:    trace.Detail,
				OK:        ok,
				Message:   trace.Err,
				ElapsedMS: trace.ElapsedMS,
			})
		}
	}
}

// HandleAgents GET /api/v1/assistant/agents：可用子 agent 角色（输入框角色选择器用）
func (s *Service) HandleAgents(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "只支持 GET"})
		return
	}
	list := s.agents.List()
	out := make([]map[string]any, 0, len(list))
	for _, role := range list {
		out = append(out, map[string]any{
			"name":        role.Name,
			"title":       role.Title,
			"description": role.Description,
			"tools":       role.Tools,
			"max_steps":   role.MaxSteps,
		})
	}
	writeJSON(w, http.StatusOK, map[string]any{"agents": out})
}
