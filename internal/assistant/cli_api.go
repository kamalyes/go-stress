/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\assistant\cli_api.go
 * @Description: 终端会话出口：模型选择、子 agent 角色清单与显式角色执行
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"context"
	"fmt"
	"strings"

	"github.com/kamalyes/go-stress/internal/assistant/agent"
	"github.com/kamalyes/go-stress/internal/assistant/llm"
)

// ModelsView 可用模型列表与当前模型，供终端 /model 选择
//
// [EN] Available models and the current one for the terminal /model picker.
type ModelsView struct {
	Current string
	Models  []string
	// ErrMsg 端点 /models 拉取失败时的说明；配置里的模型清单仍然可用
	ErrMsg string
}

// Models 列出可用模型：配置清单优先，端点返回的作为补充
func (s *Service) Models() ModelsView {
	settings, _ := s.snapshot()
	current := strings.TrimSpace(settings.Model)
	view := ModelsView{Current: current}

	seen := make(map[string]bool)
	add := func(name string) {
		name = strings.TrimSpace(name)
		if name == "" || seen[name] {
			return
		}
		seen[name] = true
		view.Models = append(view.Models, name)
	}
	add(current)
	for _, model := range settings.Models {
		add(model)
	}

	ctx, cancel := context.WithTimeout(context.Background(), modelsTimeout)
	defer cancel()
	remote, err := llm.New(settings.BaseURL, settings.APIKey, current).ListModels(ctx)
	if err != nil {
		view.ErrMsg = err.Error()
	}
	for _, model := range remote {
		add(model)
	}
	return view
}

// SwitchModel 切换当前模型并落盘，与 Web 控制台的 POST /assistant/model 共用同一套逻辑
func (s *Service) SwitchModel(name string) error {
	model := strings.TrimSpace(name)
	if model == "" {
		return fmt.Errorf("模型名不能为空")
	}
	return s.setModel(model, "")
}

// Agents 列出子 agent 角色，供终端 /agent 选择
func (s *Service) Agents() []agent.Role {
	if s.agents == nil {
		return nil
	}
	return s.agents.List()
}

// FindAgent 按名称查子 agent 角色
func (s *Service) FindAgent(name string) (agent.Role, bool) {
	if s.agents == nil {
		return agent.Role{}, false
	}
	return s.agents.Get(strings.TrimPrefix(strings.TrimSpace(name), "/"))
}

// Tips 返回服务端配置的推荐词，终端启动横幅与 Web 底部提示同源
func (s *Service) Tips() []string {
	settings, _ := s.snapshot()
	return settings.Tips
}

// RunSessionWithOptions 终端一轮会话：roleName 非空时跳过主线模型，直接由该角色执行
//
// [EN] Runs one terminal turn; a non-empty roleName dispatches directly to that sub-agent.
func (s *Service) RunSessionWithOptions(ctx context.Context, turns []Turn, skillName, roleName string, emit func(Event)) error {
	if role := strings.TrimPrefix(strings.TrimSpace(roleName), "/"); role != "" {
		return s.runExplicitAgent(ctx, role, turns, emit)
	}
	return s.runSession(ctx, turns, skillName, emit)
}
