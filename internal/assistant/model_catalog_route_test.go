/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\assistant\model_catalog_route_test.go
 * @Description: 模型目录路由单测：角色回退链转通道、显式别名优先与本地无密钥端点
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"testing"

	"github.com/kamalyes/go-stress/internal/assistant/llm"
)

func TestCatalogChannelsRoleFallback(t *testing.T) {
	t.Setenv("GO_STRESS_MODEL_CATALOG", "")
	t.Setenv("GO_STRESS_LLM_ROLE", "main")
	t.Setenv("OPENAI_API_KEY", "sk-openai")
	t.Setenv("DEEPSEEK_API_KEY", "sk-deepseek")
	t.Setenv("ANTHROPIC_API_KEY", "")
	t.Setenv("GO_STRESS_LLM_API_KEY", "")
	t.Setenv("GO_STRESS_LLM_BASE_URL", "")

	channels := catalogChannels(Settings{})
	if len(channels) != 2 {
		t.Fatalf("main 角色应生成 openai + deepseek 两个通道，实际 %+v", channels)
	}
	if channels[0].Model != "gpt-4.1" || channels[1].Model != "deepseek-chat" {
		t.Fatalf("通道顺序应符合回退链: %+v", channels)
	}
	if channels[0].Priority <= channels[1].Priority {
		t.Fatalf("主模型优先级应高于回退模型: %+v", channels)
	}
	if channels[0].APIKey != "sk-openai" || channels[1].APIKey != "sk-deepseek" {
		t.Fatalf("应按 Provider 的 env_keys 取密钥: %+v", channels)
	}
}

func TestCatalogChannelsExplicitModelAlias(t *testing.T) {
	t.Setenv("GO_STRESS_MODEL_CATALOG", "")
	t.Setenv("DEEPSEEK_API_KEY", "sk-deepseek")
	t.Setenv("GO_STRESS_LLM_API_KEY", "")
	t.Setenv("GO_STRESS_LLM_BASE_URL", "")

	channels := catalogChannels(Settings{Model: "deepseek"})
	if len(channels) != 1 || channels[0].Model != "deepseek-chat" {
		t.Fatalf("显式别名应解析到 deepseek-chat: %+v", channels)
	}
	if channels[0].BaseURL != "https://api.deepseek.com/v1" {
		t.Fatalf("端点应取 Provider 默认 BaseURL: %q", channels[0].BaseURL)
	}
}

func TestCatalogChannelsLocalEndpointWithoutKey(t *testing.T) {
	t.Setenv("GO_STRESS_MODEL_CATALOG", "")
	t.Setenv("GO_STRESS_LLM_ROLE", "summarize")
	t.Setenv("OPENAI_API_KEY", "")
	t.Setenv("OLLAMA_BASE_URL", "")
	t.Setenv("GO_STRESS_LLM_API_KEY", "")
	t.Setenv("GO_STRESS_LLM_BASE_URL", "")

	channels := catalogChannels(Settings{})
	if len(channels) != 1 || channels[0].Model != "qwen2.5:7b" {
		t.Fatalf("summarize 回退到本地模型时应允许无密钥: %+v", channels)
	}
	if channels[0].BaseURL != "http://127.0.0.1:11434/v1" {
		t.Fatalf("本地端点不符: %q", channels[0].BaseURL)
	}
}

func TestApplyModelUsesCatalogWhenNoExplicitEndpoint(t *testing.T) {
	t.Setenv("GO_STRESS_MODEL_CATALOG", "")
	t.Setenv("GO_STRESS_LLM_ROLE", "eval")
	t.Setenv("DEEPSEEK_API_KEY", "sk-deepseek")
	t.Setenv("OPENAI_API_KEY", "")
	t.Setenv("GO_STRESS_LLM_API_KEY", "")
	t.Setenv("GO_STRESS_LLM_BASE_URL", "")

	svc := &Service{settings: Settings{Model: "deepseek-v4.1-flash"}}
	svc.applyModel()
	if svc.model == nil || svc.router == nil {
		t.Fatal("未显式配置端点时应由模型目录生成路由器")
	}
	stats := svc.router.Stats()
	if len(stats) == 0 || stats[0].Model != "deepseek-chat" {
		t.Fatalf("应按 eval 角色优先选 deepseek-chat: %+v", stats)
	}
	_ = llm.RoleMain
}
