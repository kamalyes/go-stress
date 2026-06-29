/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\assistant\sandbox_tools.go
 * @Description: 技能沙箱工具包装：主会话与子 agent 的工具调用统一走路径/命令/网络/输出校验
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/kamalyes/go-stress/internal/assistant/agent"
	"github.com/kamalyes/go-stress/internal/assistant/skill"
	"github.com/kamalyes/go-stress/internal/mcp"
	"github.com/kamalyes/go-stress/internal/model"
)

// workspaceBaseDir 沙箱相对路径的基准目录：优先配置所在目录，其次进程工作目录
func (s *Service) workspaceBaseDir() string {
	s.mu.RLock()
	configPath := s.settings.ConfigPath
	s.mu.RUnlock()
	if configPath != "" {
		if dir := filepath.Dir(configPath); dir != "" {
			return dir
		}
	}
	if dir, err := os.Getwd(); err == nil {
		return dir
	}
	return "."
}

// recordSandboxViolation 越界访问写入审计：审计未接线时静默跳过
func (s *Service) recordSandboxViolation(toolName string, err error) {
	if s.approvalAudit == nil {
		return
	}
	s.approvalAudit(model.AuditEntry{
		Time:    s.now(),
		Actor:   "assistant",
		Action:  "sandbox.violation",
		Target:  toolName,
		Allowed: false,
		Reason:  err.Error(),
	})
}

// toolsForContext 按当前上下文里的活跃技能返回带沙箱的工具集
func (s *Service) toolsForContext(ctx context.Context) agent.ToolCaller {
	active, ok := skill.ActiveFromContext(ctx)
	if !ok || active.Sandbox == nil {
		return s.tools
	}
	return sandboxedTools{
		inner:     s.tools,
		sandbox:   active.Sandbox,
		baseDir:   s.workspaceBaseDir(),
		onViolate: s.recordSandboxViolation,
	}
}

// sandboxedTools 给子 agent 的工具集套上同一份技能沙箱
type sandboxedTools struct {
	inner     agent.ToolCaller
	sandbox   *skill.Sandbox
	baseDir   string
	onViolate func(toolName string, err error)
}

// Specs 透传工具清单
func (w sandboxedTools) Specs() []mcp.ToolSpec { return w.inner.Specs() }

// CallTool 先校验沙箱再执行，输出按上限截断
func (w sandboxedTools) CallTool(ctx context.Context, name string, args json.RawMessage) (string, bool, error) {
	if err := w.sandbox.CheckToolCall(name, args, w.baseDir); err != nil {
		if w.onViolate != nil {
			w.onViolate(name, err)
		}
		return err.Error(), true, nil
	}
	output, failed, err := w.inner.CallTool(ctx, name, args)
	return w.sandbox.TruncateOutput(output), failed, err
}
