/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\assistant\model_catalog_route.go
 * @Description: 把模型目录的角色与回退链转成多通道配置，驱动助手实际路由与故障转移
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"os"
	"strings"

	"github.com/kamalyes/go-stress/internal/assistant/llm"
	"github.com/kamalyes/go-stress/internal/assistant/modelcatalog"
)

// catalogChannels 按模型目录生成通道：显式模型/别名优先，否则按角色回退链排序
//
// 只有 OpenAI 兼容协议的 Provider 会被转换；缺少密钥的云端 Provider 跳过，
// 本地端点（ollama 等）允许空密钥。优先级按候选顺序递减，路由失败时自动切到下一个回退模型
//
// [EN] Builds ordered channels from the catalog; OpenAI-compatible providers only, skipping
// [EN] cloud providers without keys while allowing local endpoints to run keyless.
func catalogChannels(settings Settings) []llm.Channel {
	catalog, err := modelcatalog.Load("")
	if err != nil {
		return nil
	}
	var resolved []modelcatalog.ResolvedModel
	if modelName := strings.TrimSpace(settings.Model); modelName != "" {
		if item, resolveErr := catalog.ResolveModel(modelName); resolveErr == nil {
			resolved = []modelcatalog.ResolvedModel{item}
		}
	}
	if len(resolved) == 0 {
		role := strings.TrimSpace(os.Getenv("GO_STRESS_LLM_ROLE"))
		if role == "" {
			role = "main"
		}
		resolved, err = catalog.Resolve(role)
		if err != nil {
			return nil
		}
	}
	genericKey := strings.TrimSpace(os.Getenv("GO_STRESS_LLM_API_KEY"))
	genericBase := strings.TrimSpace(os.Getenv("GO_STRESS_LLM_BASE_URL"))
	channels := make([]llm.Channel, 0, len(resolved))
	for i, item := range resolved {
		protocol := strings.ToLower(strings.TrimSpace(item.Provider.Protocol))
		if protocol != "" && protocol != "openai" {
			continue
		}
		baseURL, apiKey := providerEndpoint(item.Provider, genericBase, genericKey)
		if baseURL == "" {
			continue
		}
		if apiKey == "" && !isLocalEndpoint(baseURL) {
			continue
		}
		channels = append(channels, llm.Channel{
			ID:       item.Provider.ID + "::" + item.Model.ID,
			Name:     item.Provider.Name + " / " + item.Model.DisplayName,
			BaseURL:  baseURL,
			APIKey:   apiKey,
			Model:    item.Model.ID,
			Roles:    []string{llm.RoleMain, llm.RoleAgent},
			Priority: 100 - i,
			Weight:   1,
			Enabled:  true,
		})
	}
	return channels
}

// providerEndpoint 从 Provider 的 env_keys 读取端点与密钥，并支持通用 GO_STRESS_LLM_* 兜底
func providerEndpoint(provider modelcatalog.Provider, fallbackBase, fallbackKey string) (string, string) {
	baseURL := strings.TrimSpace(provider.BaseURL)
	apiKey := ""
	for _, key := range provider.EnvKeys {
		key = strings.TrimSpace(key)
		if key == "" {
			continue
		}
		value := strings.TrimSpace(os.Getenv(key))
		if value == "" {
			continue
		}
		switch {
		case strings.HasSuffix(key, "_BASE_URL"):
			baseURL = value
		case strings.HasSuffix(key, "_API_KEY"):
			apiKey = value
		}
	}
	if apiKey == "" {
		apiKey = fallbackKey
	}
	if baseURL == "" {
		baseURL = fallbackBase
	}
	return strings.TrimRight(baseURL, "/"), apiKey
}

// isLocalEndpoint 本地端点允许无密钥，方便 Ollama 等自托管模型
func isLocalEndpoint(baseURL string) bool {
	lower := strings.ToLower(baseURL)
	return strings.Contains(lower, "127.0.0.1") || strings.Contains(lower, "localhost") || strings.Contains(lower, "0.0.0.0")
}
