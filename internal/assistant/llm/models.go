/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 12:30:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 12:30:00
 * @FilePath: \go-stress\assistant\llm\models.go
 * @Description: 模型清单：OpenAI 兼容端点 GET /models
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package llm

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
)

// ListModels 列出端点支持的模型
//
// 各厂商都实现了 OpenAI 兼容的 GET /models；本地 Ollama/vLLM 也能返回，
// 拿不到时由调用方回落到「当前模型」即可，不影响切换功能
func (m *Client) ListModels(ctx context.Context) ([]string, error) {
	if strings.TrimSpace(m.BaseURL) == "" {
		return nil, fmt.Errorf("端点地址为空")
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, m.BaseURL+"/models", nil)
	if err != nil {
		return nil, fmt.Errorf("构造模型列表请求失败: %w", err)
	}
	if m.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+m.APIKey)
	}

	client := m.Client
	if client == nil {
		client = http.DefaultClient
	}
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("请求模型列表失败: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, fmt.Errorf("读取模型列表失败: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("模型列表返回 HTTP %d: %s", resp.StatusCode, truncate(string(body), 200))
	}

	var payload struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
		// 有些网关直接把数组放在顶层
		Models []string `json:"models"`
	}
	if err := json.Unmarshal(body, &payload); err != nil {
		return nil, fmt.Errorf("解析模型列表失败: %w", err)
	}

	seen := map[string]bool{}
	models := make([]string, 0, len(payload.Data)+len(payload.Models))
	for _, item := range payload.Data {
		if id := strings.TrimSpace(item.ID); id != "" && !seen[id] {
			seen[id] = true
			models = append(models, id)
		}
	}
	for _, id := range payload.Models {
		if id = strings.TrimSpace(id); id != "" && !seen[id] {
			seen[id] = true
			models = append(models, id)
		}
	}
	sort.Strings(models)
	return models, nil
}

func truncate(text string, max int) string {
	if len(text) <= max {
		return text
	}
	return text[:max] + "…"
}
