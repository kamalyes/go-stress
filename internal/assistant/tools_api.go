/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 11:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 11:00:00
 * @FilePath: \go-stress\assistant\tools_api.go
 * @Description: 单条工具调用的取消入口：不必中止整轮对话，只停掉卡住的那条命令
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/kamalyes/go-stress/internal/assistant/skill"
)

// toolsPathPrefix 单条工具调用的路由前缀
const toolsPathPrefix = "/api/v1/assistant/tools/"

// callTool 执行一次工具调用，并登记它的取消函数
//
// 控制台可以只停掉某一条正在跑的命令（比如一条 sleep 卡住了整轮对话），
// 而不必中止整轮会话；取消后工具按普通错误返回，模型可以继续往下走
func (s *Service) callTool(ctx context.Context, id, name, arguments string) (string, bool, error) {
	toolCtx, cancel := context.WithCancel(ctx)

	s.toolCancelMu.Lock()
	s.toolCancels[id] = cancel
	s.toolCancelMu.Unlock()

	defer func() {
		s.toolCancelMu.Lock()
		delete(s.toolCancels, id)
		s.toolCancelMu.Unlock()
		cancel()
	}()

	// task 是虚拟工具：不走 MCP，交给子 agent 执行器
	if name == taskToolName {
		return s.runSubAgent(toolCtx, id, arguments)
	}

	// 技能沙箱：当前技能声明了沙箱时，工具调用先过路径/命令/网络/输出校验
	if active, ok := skill.ActiveFromContext(ctx); ok && active.Sandbox != nil {
		if err := active.Sandbox.CheckToolCall(name, json.RawMessage(arguments), s.workspaceBaseDir()); err != nil {
			s.recordSandboxViolation(name, err)
			if emit, ok := emitFromContext(ctx); ok {
				emit(Event{Type: "sandbox", Name: name, Message: err.Error(), Sandbox: active.Sandbox})
			}
			return err.Error(), true, nil
		}
		output, failed, err := s.tools.CallTool(toolCtx, name, json.RawMessage(arguments))
		return active.Sandbox.TruncateOutput(output), failed, err
	}

	return s.tools.CallTool(toolCtx, name, json.RawMessage(arguments))
}

// cancelTool 取消某一条正在执行的工具调用；返回是否命中
func (s *Service) cancelTool(id string) bool {
	s.toolCancelMu.Lock()
	cancel, ok := s.toolCancels[id]
	s.toolCancelMu.Unlock()
	if !ok {
		return false
	}
	cancel()
	return true
}

// HandleCancelTool POST /api/v1/assistant/tools/{id}/cancel：只停这一条
func (s *Service) HandleCancelTool(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "只支持 POST"})
		return
	}

	rest := strings.TrimPrefix(r.URL.Path, toolsPathPrefix)
	id, matched := strings.CutSuffix(rest, "/cancel")
	if !matched || strings.TrimSpace(id) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{
			"error": "路径应为 /api/v1/assistant/tools/{id}/cancel",
		})
		return
	}

	if !s.cancelTool(id) {
		writeJSON(w, http.StatusNotFound, map[string]any{"error": "该工具调用已结束或不存在"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "id": id})
}
