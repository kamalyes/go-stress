/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\terminal\tui_client.go
 * @Description: 终端面板的接口客户端与各视图数据拉取
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package terminal

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"
)

type tuiClient struct {
	baseURL string
	token   string
	client  *http.Client
}

func newTuiClient(baseURL, token string) *tuiClient {
	baseURL = strings.TrimRight(strings.TrimSpace(baseURL), "/")
	if baseURL == "" {
		baseURL = "http://127.0.0.1:8080"
	}
	return &tuiClient{
		baseURL: baseURL,
		token:   strings.TrimSpace(token),
		client:  &http.Client{Timeout: 8 * time.Second},
	}
}

func (c *tuiClient) do(method, path string, body any) ([]byte, error) {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, c.baseURL+path, reader)
	if err != nil {
		return nil, err
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("HTTP %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	return raw, nil
}

// extractItems 从列表响应中取数组：兼容 snake_case / camelCase 与直接数组
func extractItems(raw []byte, keys ...string) ([]map[string]any, error) {
	var root any
	if err := json.Unmarshal(raw, &root); err != nil {
		return nil, err
	}
	var list []any
	switch typed := root.(type) {
	case []any:
		list = typed
	case map[string]any:
		for _, key := range keys {
			if value, ok := typed[key].([]any); ok {
				list = value
				break
			}
		}
	}
	items := make([]map[string]any, 0, len(list))
	for _, item := range list {
		if row, ok := item.(map[string]any); ok {
			items = append(items, row)
		}
	}
	return items, nil
}

func pickAny(item map[string]any, keys ...string) any {
	for _, key := range keys {
		if value, ok := item[key]; ok && value != nil {
			return value
		}
	}
	return nil
}

func pickText(item map[string]any, keys ...string) string {
	value := pickAny(item, keys...)
	switch typed := value.(type) {
	case nil:
		return ""
	case string:
		return typed
	case bool:
		if typed {
			return "是"
		}
		return "否"
	case float64:
		if typed == float64(int64(typed)) {
			return fmt.Sprintf("%d", int64(typed))
		}
		return fmt.Sprintf("%.2f", typed)
	default:
		return fmt.Sprintf("%v", typed)
	}
}

// nestedText 读取嵌套对象里的字段，用于模型目录里 model.id 这类结构
func nestedText(item map[string]any, key string, fields ...string) string {
	if nested, ok := item[key].(map[string]any); ok {
		return pickText(nested, fields...)
	}
	return pickText(item, key)
}

func truncateRunes(text string, width int) string {
	if width <= 0 {
		return ""
	}
	runes := []rune(text)
	if len(runes) <= width {
		return text
	}
	if width <= 1 {
		return string(runes[:width])
	}
	return string(runes[:width-1]) + "…"
}

// fetchSessions 拉取助手会话列表
func (c *tuiClient) fetchSessions() ([]map[string]any, error) {
	raw, err := c.do(http.MethodGet, "/api/v1/assistant/sessions", nil)
	if err != nil {
		return nil, err
	}
	return extractItems(raw, "sessions")
}

// fetchSessionLines 拉取单个会话的对话轮次并折叠成可滚动行
func (c *tuiClient) fetchSessionLines(id string) ([]string, error) {
	raw, err := c.do(http.MethodGet, "/api/v1/assistant/sessions/"+url.PathEscape(id), nil)
	if err != nil {
		return nil, err
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return nil, err
	}
	turns, _ := payload["turns"].([]any)
	lines := make([]string, 0, len(turns))
	for _, item := range turns {
		turn, ok := item.(map[string]any)
		if !ok {
			continue
		}
		role := pickText(turn, "role")
		prefix := "[消息] "
		switch role {
		case "user":
			prefix = "[用户] "
		case "assistant":
			prefix = "[助手] "
		default:
			if role != "" {
				prefix = "[" + role + "] "
			}
		}
		content := strings.Join(strings.Fields(pickText(turn, "content")), " ")
		if content == "" {
			content = "（空）"
		}
		line := prefix + truncateRunes(content, 200)
		if usage, ok := turn["usage"].(map[string]any); ok {
			total := pickText(usage, "total_tokens")
			if total != "" && total != "0" {
				if model := pickText(turn, "model"); model != "" {
					line += fmt.Sprintf("  (%s · %s tok)", model, total)
				} else {
					line += fmt.Sprintf("  (%s tok)", total)
				}
			}
		}
		lines = append(lines, line)
	}
	if len(lines) == 0 {
		lines = []string{"（该会话暂无消息）"}
	}
	return lines, nil
}

// sortedKeys 取 map 的稳定键顺序，避免角色/模型列表每次刷新顺序跳动
func sortedKeys(items map[string]any) []string {
	keys := make([]string, 0, len(items))
	for key := range items {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// fetchView 拉取指定视图的数据并生成可渲染行
func (c *tuiClient) fetchView(view tuiView) (string, []string, error) {
	switch view {
	case viewTask:
		raw, err := c.do(http.MethodGet, "/api/v1/tasks", nil)
		if err != nil {
			return "任务", nil, err
		}
		items, err := extractItems(raw, "tasks")
		if err != nil {
			return "任务", nil, err
		}
		lines := make([]string, 0, len(items))
		for _, item := range items {
			id := pickText(item, "task_id", "taskId", "id")
			state := pickText(item, "state", "status")
			target := pickText(item, "target", "url")
			lines = append(lines, fmt.Sprintf("%-26s %-10s %s", truncateRunes(id, 26), truncateRunes(state, 10), target))
		}
		return fmt.Sprintf("任务（%d）", len(items)), lines, nil
	case viewPlan:
		raw, err := c.do(http.MethodGet, "/api/v1/plans", nil)
		if err != nil {
			return "计划", nil, err
		}
		items, err := extractItems(raw, "plans")
		if err != nil {
			return "计划", nil, err
		}
		lines := make([]string, 0, len(items))
		for _, item := range items {
			id := pickText(item, "id")
			name := pickText(item, "name")
			running := pickText(item, "running")
			stage := pickText(item, "current_stage", "currentStage")
			lastErr := pickText(item, "last_error", "lastError")
			line := fmt.Sprintf("%-16s %-18s 运行:%-4s 阶段:%-12s", truncateRunes(id, 16), truncateRunes(name, 18), running, truncateRunes(stage, 12))
			if lastErr != "" {
				line += " 错误: " + truncateRunes(lastErr, 40)
			}
			lines = append(lines, line)
		}
		return fmt.Sprintf("计划（%d）", len(items)), lines, nil
	case viewNode:
		raw, err := c.do(http.MethodGet, "/api/v1/slaves", nil)
		if err != nil {
			return "节点", nil, err
		}
		items, err := extractItems(raw, "slaves")
		if err != nil {
			return "节点", nil, err
		}
		lines := make([]string, 0, len(items))
		for _, item := range items {
			id := pickText(item, "slave_id", "slaveId", "id")
			state := pickText(item, "state", "status")
			host := pickText(item, "host", "ip", "address")
			region := pickText(item, "region")
			lines = append(lines, fmt.Sprintf("%-22s %-10s %-22s %s", truncateRunes(id, 22), truncateRunes(state, 10), truncateRunes(host, 22), region))
		}
		return fmt.Sprintf("节点（%d）", len(items)), lines, nil
	case viewNotify:
		raw, err := c.do(http.MethodGet, "/api/v1/assistant/notifications?limit=50", nil)
		if err != nil {
			return "通知", nil, err
		}
		items, err := extractItems(raw, "notifications", "items")
		if err != nil {
			return "通知", nil, err
		}
		lines := make([]string, 0, len(items))
		for _, item := range items {
			level := pickText(item, "level")
			title := pickText(item, "title")
			message := pickText(item, "message")
			source := pickText(item, "source")
			read := pickText(item, "read")
			lines = append(lines, fmt.Sprintf("[%-7s] %-28s %-30s 来源:%-10s 已读:%s", truncateRunes(level, 7), truncateRunes(title, 28), truncateRunes(message, 30), truncateRunes(source, 10), read))
		}
		return fmt.Sprintf("通知（%d）", len(items)), lines, nil
	case viewModel:
		return c.fetchModelView()
	case viewAgent:
		return c.fetchAgentView()
	default:
		return "", nil, nil
	}
}

// fetchModelView 模型目录：供应商、模型单价与角色回退链
func (c *tuiClient) fetchModelView() (string, []string, error) {
	raw, err := c.do(http.MethodGet, "/api/v1/assistant/model-catalog", nil)
	if err != nil {
		return "模型", nil, err
	}
	var payload map[string]any
	if err := json.Unmarshal(raw, &payload); err != nil {
		return "模型", nil, err
	}
	lines := make([]string, 0, 16)
	catalog, _ := payload["catalog"].(map[string]any)
	providers, _ := catalog["providers"].([]any)
	models, _ := catalog["models"].([]any)
	lines = append(lines, fmt.Sprintf("Provider %d 个 · Model %d 个", len(providers), len(models)))
	for _, item := range providers {
		row, ok := item.(map[string]any)
		if !ok {
			continue
		}
		lines = append(lines, fmt.Sprintf("  供应商 %-18s %-12s %s",
			truncateRunes(pickText(row, "id"), 18),
			truncateRunes(pickText(row, "name"), 12),
			pickText(row, "base_url")))
	}
	for _, item := range models {
		row, ok := item.(map[string]any)
		if !ok {
			continue
		}
		lines = append(lines, fmt.Sprintf("  模型   %-22s 供应商:%-18s 单价:$%s/$%s 每百万 token",
			truncateRunes(pickText(row, "id"), 22),
			truncateRunes(pickText(row, "provider"), 18),
			pickText(row, "input_price_per_m"),
			pickText(row, "output_price_per_m")))
	}
	if roles, ok := payload["resolved_roles"].(map[string]any); ok {
		for _, role := range sortedKeys(roles) {
			list, _ := roles[role].([]any)
			names := make([]string, 0, len(list))
			for _, item := range list {
				row, ok := item.(map[string]any)
				if !ok {
					continue
				}
				modelID := nestedText(row, "model", "id")
				if modelID == "" {
					modelID = pickText(row, "model", "id")
				}
				if alias := pickText(row, "alias"); alias != "" && alias != modelID {
					modelID = fmt.Sprintf("%s(%s)", alias, modelID)
				}
				if modelID != "" {
					names = append(names, modelID)
				}
			}
			lines = append(lines, fmt.Sprintf("  角色   %-12s → %s", role, strings.Join(names, " → ")))
		}
	}
	return fmt.Sprintf("模型目录（Provider %d · Model %d）", len(providers), len(models)), lines, nil
}

// fetchAgentView 子 agent 角色清单：模型、步数、超时、预算与工具白名单
func (c *tuiClient) fetchAgentView() (string, []string, error) {
	raw, err := c.do(http.MethodGet, "/api/v1/assistant/agents", nil)
	if err != nil {
		return "角色", nil, err
	}
	items, err := extractItems(raw, "agents")
	if err != nil {
		return "角色", nil, err
	}
	lines := make([]string, 0, len(items)*2)
	for _, item := range items {
		name := pickText(item, "name")
		title := pickText(item, "title")
		model := pickText(item, "model")
		if model == "" {
			model = "默认"
		}
		steps := pickText(item, "max_steps")
		if steps == "" || steps == "0" {
			steps = "默认"
		}
		timeout := pickText(item, "timeout_seconds")
		if timeout == "" || timeout == "0" {
			timeout = "默认"
		} else {
			timeout += "s"
		}
		budget := pickText(item, "token_budget")
		if budget == "" || budget == "0" {
			budget = "不限"
		}
		tools := "继承全部"
		if list, ok := item["tools"].([]any); ok && len(list) > 0 {
			names := make([]string, 0, len(list))
			for _, tool := range list {
				if text, ok := tool.(string); ok {
					names = append(names, text)
				}
			}
			if len(names) > 0 {
				tools = strings.Join(names, ",")
			}
		}
		lines = append(lines, fmt.Sprintf("%-12s %-14s 模型:%-10s 步数:%-4s 超时:%-5s 预算:%-6s 内置:%-3s 工具:%s",
			truncateRunes(name, 12), truncateRunes(title, 14), truncateRunes(model, 10),
			steps, timeout, budget, pickText(item, "builtin"), truncateRunes(tools, 60)))
		if description := pickText(item, "description"); description != "" {
			lines = append(lines, "  "+description)
		}
	}
	return fmt.Sprintf("角色（%d）", len(items)), lines, nil
}

// loadView 按视图拉取数据；会话视图维护选中索引并支持左右切换
func (c *tuiClient) loadView(view tuiView, sessionIndex *int) (string, []string, string) {
	if view != viewSession {
		title, lines, err := c.fetchView(view)
		if err != nil {
			return title, nil, err.Error()
		}
		return title, lines, ""
	}
	sessions, err := c.fetchSessions()
	if err != nil {
		return "会话", nil, err.Error()
	}
	if len(sessions) == 0 {
		*sessionIndex = 0
		return "会话（0）", []string{"（暂无会话）"}, ""
	}
	index := *sessionIndex
	index = ((index % len(sessions)) + len(sessions)) % len(sessions)
	*sessionIndex = index
	selected := sessions[index]
	sessionID := pickText(selected, "id")
	sessionTitle := pickText(selected, "title")
	if sessionTitle == "" {
		sessionTitle = sessionID
	}
	title := fmt.Sprintf("会话 %d/%d · %s（←/→ 切换会话）", index+1, len(sessions), sessionTitle)
	lines, err := c.fetchSessionLines(sessionID)
	if err != nil {
		return title, nil, err.Error()
	}
	return title, lines, ""
}

func (c *tuiClient) markAllRead() error {
	_, err := c.do(http.MethodPost, "/api/v1/assistant/notifications", map[string]string{"action": "all_read"})
	return err
}
