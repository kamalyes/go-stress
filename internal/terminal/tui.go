/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\terminal\tui.go
 * @Description: 轻量终端 TUI 与 SSE 订阅：零 UI 框架，供完整二进制与终端精简二进制共用
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package terminal

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"sort"
	"strings"
	"time"

	"golang.org/x/term"
)

// Options 终端 TUI 启动参数
//
// [EN] Terminal TUI options.
type Options struct {
	URL      string
	Token    string
	Interval time.Duration
}

// WatchOptions 终端 SSE 订阅参数
//
// [EN] Terminal SSE watch options.
type WatchOptions struct {
	URL   string
	Token string
	Scope string
	Task  string
	Slave string
	Since string
}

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

// tuiView 终端里的功能视图标识：对应 /session /task 等斜杠命令
//
// [EN] Feature view identifiers mapped to slash commands.
type tuiView string

const (
	viewSession tuiView = "session"
	viewTask    tuiView = "task"
	viewPlan    tuiView = "plan"
	viewNode    tuiView = "node"
	viewNotify  tuiView = "notify"
	viewModel   tuiView = "model"
	viewAgent   tuiView = "agent"
)

// tuiViews 视图顺序：决定标签栏与数字键 1-7 的对应关系
var tuiViews = []tuiView{viewSession, viewTask, viewPlan, viewNode, viewNotify, viewModel, viewAgent}

var tuiViewLabels = map[tuiView]string{
	viewSession: "会话",
	viewTask:    "任务",
	viewPlan:    "计划",
	viewNode:    "节点",
	viewNotify:  "通知",
	viewModel:   "模型",
	viewAgent:   "角色",
}

// shiftTUIView 按偏移量循环切换视图
func shiftTUIView(view tuiView, delta int) tuiView {
	index := 0
	for i, candidate := range tuiViews {
		if candidate == view {
			index = i
			break
		}
	}
	total := len(tuiViews)
	index = ((index+delta)%total + total) % total
	return tuiViews[index]
}

// tuiActionKind 斜杠命令执行的动作类型
type tuiActionKind int

const (
	tuiActionNone tuiActionKind = iota
	tuiActionView
	tuiActionRefresh
	tuiActionReadAll
	tuiActionHelp
	tuiActionQuit
)

// tuiAction 命令解析结果
type tuiAction struct {
	Kind tuiActionKind
	View tuiView
}

// tuiHelpText 命令帮助文案
const tuiHelpText = "命令：/session /task /plan /node /notify /model /agent · /refresh · /readall · /help · /quit"

// tuiCommandViews 命令到视图的映射，兼容复数与简写
var tuiCommandViews = map[string]tuiView{
	"/session": viewSession, "/sessions": viewSession, "/s": viewSession,
	"/task": viewTask, "/tasks": viewTask, "/t": viewTask,
	"/plan": viewPlan, "/plans": viewPlan, "/p": viewPlan,
	"/node": viewNode, "/nodes": viewNode, "/n": viewNode,
	"/notify": viewNotify, "/notifications": viewNotify,
	"/model": viewModel, "/models": viewModel, "/m": viewModel,
	"/agent": viewAgent, "/agents": viewAgent, "/a": viewAgent,
}

// parseTUICommand 解析斜杠命令；允许省略前导 /，大小写不敏感
func parseTUICommand(input string) (tuiAction, error) {
	raw := strings.ToLower(strings.TrimSpace(input))
	if raw == "" || raw == "/" {
		return tuiAction{Kind: tuiActionNone}, nil
	}
	if !strings.HasPrefix(raw, "/") {
		raw = "/" + raw
	}
	command := strings.Fields(raw)[0]
	if view, ok := tuiCommandViews[command]; ok {
		return tuiAction{Kind: tuiActionView, View: view}, nil
	}
	switch command {
	case "/refresh", "/r":
		return tuiAction{Kind: tuiActionRefresh}, nil
	case "/readall", "/read":
		return tuiAction{Kind: tuiActionReadAll}, nil
	case "/help", "/h", "/?":
		return tuiAction{Kind: tuiActionHelp}, nil
	case "/quit", "/q", "/exit":
		return tuiAction{Kind: tuiActionQuit}, nil
	default:
		return tuiAction{}, fmt.Errorf("未知命令 %s，输入 /help 查看可用命令", command)
	}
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

// renderTUITabs 渲染顶部视图标签栏：当前视图反显
func renderTUITabs(active tuiView) string {
	parts := make([]string, 0, len(tuiViews))
	for i, view := range tuiViews {
		label := fmt.Sprintf("%d %s", i+1, tuiViewLabels[view])
		if view == active {
			parts = append(parts, "\x1b[7m "+label+" \x1b[0m")
		} else {
			parts = append(parts, " "+label+" ")
		}
	}
	return strings.Join(parts, " ")
}

// tuiFrame 一帧渲染所需的全部状态
type tuiFrame struct {
	Width       int
	Height      int
	View        tuiView
	URL         string
	Title       string
	Lines       []string
	Scroll      int
	ErrMsg      string
	CommandMode bool
	Command     string
	Message     string
	Updated     time.Time
}

// renderTUI 渲染整帧：顶部标签、内容区（可滚动）、底部提示与命令输入行
func renderTUI(frame tuiFrame) string {
	width, height := frame.Width, frame.Height
	if width < 40 {
		width = 40
	}
	if height < 12 {
		height = 12
	}
	var b strings.Builder
	b.WriteString("\x1b[H\x1b[2J")
	header := fmt.Sprintf(" go-stress TUI · %s · 刷新 %s", frame.URL, frame.Updated.Format("15:04:05"))
	b.WriteString("\x1b[1;36m" + truncateRunes(header, width) + "\x1b[0m\r\n")
	b.WriteString(truncateRunes(renderTUITabs(frame.View), width) + "\r\n")
	b.WriteString(strings.Repeat("─", minInt(width, 120)) + "\r\n")

	contentRows := height - 7
	if contentRows < 3 {
		contentRows = 3
	}
	body := make([]string, 0, contentRows)
	if frame.ErrMsg != "" {
		body = append(body, "\x1b[31m"+truncateRunes("⚠ "+frame.ErrMsg, width)+"\x1b[0m")
	} else if len(frame.Lines) == 0 {
		body = append(body, "（暂无数据）")
	} else {
		start := frame.Scroll
		if start < 0 {
			start = 0
		}
		if start > len(frame.Lines)-1 {
			start = len(frame.Lines) - 1
		}
		lineRows := contentRows - 1
		if lineRows < 1 {
			lineRows = 1
		}
		end := start + lineRows
		if end > len(frame.Lines) {
			end = len(frame.Lines)
		}
		title := frame.Title
		if len(frame.Lines) > lineRows {
			title += fmt.Sprintf("  [%d-%d/%d]", start+1, end, len(frame.Lines))
		}
		body = append(body, truncateRunes(title, width))
		for i := start; i < end && len(body) < contentRows; i++ {
			body = append(body, truncateRunes(frame.Lines[i], width))
		}
	}
	for _, line := range body {
		b.WriteString(line + "\r\n")
	}
	for len(body) < contentRows {
		b.WriteString("\r\n")
		body = append(body, "")
	}

	b.WriteString(strings.Repeat("─", minInt(width, 120)) + "\r\n")
	footer := " / 命令 · ←→ 切换会话/视图 · ↑↓ 滚动 · r 刷新 · a 全部已读 · q 退出"
	b.WriteString("\x1b[2m" + truncateRunes(footer, width) + "\x1b[0m\r\n")
	status := " 按 / 打开命令，/help 查看全部"
	if frame.CommandMode {
		status = " > " + frame.Command + "█"
	} else if frame.Message != "" {
		status = " " + frame.Message
	}
	b.WriteString(truncateRunes(status, width))
	return b.String()
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

// clampScroll 限制滚动位置在有效行范围内
func clampScroll(scroll, total int) int {
	if total <= 0 || scroll < 0 {
		return 0
	}
	if scroll >= total {
		return total - 1
	}
	return scroll
}

// tuiKeyKind 解析后的按键类型
type tuiKeyKind int

const (
	tuiKeyRune tuiKeyKind = iota
	tuiKeyUp
	tuiKeyDown
	tuiKeyLeft
	tuiKeyRight
	tuiKeyEnter
	tuiKeyEsc
	tuiKeyBackspace
	tuiKeyCtrlC
)

type tuiKey struct {
	kind tuiKeyKind
	r    rune
}

// readTUIKeys 把原始字节流解析成按键事件，支持方向键等 ESC 序列
func readTUIKeys(reader *bufio.Reader, out chan<- tuiKey) {
	defer close(out)
	for {
		b, err := reader.ReadByte()
		if err != nil {
			return
		}
		switch b {
		case 3:
			out <- tuiKey{kind: tuiKeyCtrlC}
		case 13, 10:
			out <- tuiKey{kind: tuiKeyEnter}
		case 127, 8:
			out <- tuiKey{kind: tuiKeyBackspace}
		case 27:
			// 单独的 Esc 没有后续字节；方向键会紧跟 CSI/SS3 序列
			if reader.Buffered() == 0 {
				time.Sleep(10 * time.Millisecond)
			}
			if reader.Buffered() == 0 {
				out <- tuiKey{kind: tuiKeyEsc}
				continue
			}
			next, readErr := reader.ReadByte()
			if readErr != nil {
				return
			}
			if next != '[' && next != 'O' {
				_ = reader.UnreadByte()
				out <- tuiKey{kind: tuiKeyEsc}
				continue
			}
			final := next
			for reader.Buffered() > 0 {
				current, seqErr := reader.ReadByte()
				if seqErr != nil {
					break
				}
				final = current
				if current >= '@' && current <= '~' {
					break
				}
			}
			switch final {
			case 'A':
				out <- tuiKey{kind: tuiKeyUp}
			case 'B':
				out <- tuiKey{kind: tuiKeyDown}
			case 'C':
				out <- tuiKey{kind: tuiKeyRight}
			case 'D':
				out <- tuiKey{kind: tuiKeyLeft}
			}
		default:
			if b >= 32 {
				out <- tuiKey{kind: tuiKeyRune, r: rune(b)}
			}
		}
	}
}

// tuiRunState 运行期界面状态
type tuiRunState struct {
	view         tuiView
	sessionIndex int
	scroll       int
	commandMode  bool
	command      string
	message      string
	title        string
	lines        []string
	errMsg       string
	updated      time.Time
}

// RunTUI 终端全屏仪表盘：支持斜杠命令、左右切换会话/视图与上下滚动
func RunTUI(opts Options) {
	token := opts.Token
	if token == "" {
		token = os.Getenv("GO_STRESS_API_TOKEN")
	}
	client := newTuiClient(opts.URL, token)
	interval := opts.Interval
	if interval < 500*time.Millisecond {
		interval = 500 * time.Millisecond
	}

	fd := int(os.Stdin.Fd())
	oldState, err := term.MakeRaw(fd)
	if err != nil {
		fmt.Fprintln(os.Stderr, "TUI 需要交互式终端；非交互场景请使用 go-stress watch / 现有子命令")
		return
	}
	defer func() {
		_, _ = fmt.Print("\x1b[?25h\x1b[?1049l")
		_ = term.Restore(fd, oldState)
	}()
	_, _ = fmt.Print("\x1b[?1049h\x1b[?25l")

	keys := make(chan tuiKey, 32)
	go readTUIKeys(bufio.NewReader(os.Stdin), keys)

	state := tuiRunState{view: viewSession}
	refresh := true
	render := func() {
		width, height, sizeErr := term.GetSize(fd)
		if sizeErr != nil || width <= 0 || height <= 0 {
			width, height = 120, 36
		}
		_, _ = fmt.Print(renderTUI(tuiFrame{
			Width:       width,
			Height:      height,
			View:        state.view,
			URL:         client.baseURL,
			Title:       state.title,
			Lines:       state.lines,
			Scroll:      state.scroll,
			ErrMsg:      state.errMsg,
			CommandMode: state.commandMode,
			Command:     state.command,
			Message:     state.message,
			Updated:     state.updated,
		}))
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		if refresh {
			refresh = false
			title, lines, errMsg := client.loadView(state.view, &state.sessionIndex)
			state.title, state.lines, state.errMsg = title, lines, errMsg
			state.updated = time.Now()
			state.scroll = clampScroll(state.scroll, len(state.lines))
			render()
		}
		select {
		case key, ok := <-keys:
			if !ok {
				return
			}
			switch key.kind {
			case tuiKeyCtrlC:
				return
			case tuiKeyEsc:
				if state.commandMode {
					state.commandMode = false
					state.command = ""
					state.message = ""
					render()
				} else {
					return
				}
			case tuiKeyEnter:
				if !state.commandMode {
					continue
				}
				input := state.command
				state.commandMode = false
				state.command = ""
				action, parseErr := parseTUICommand(input)
				if parseErr != nil {
					state.message = parseErr.Error()
					render()
					continue
				}
				switch action.Kind {
				case tuiActionQuit:
					return
				case tuiActionView:
					if state.view != action.View {
						state.view = action.View
						state.scroll = 0
						state.sessionIndex = 0
					}
					state.message = ""
					refresh = true
				case tuiActionRefresh:
					state.message = ""
					refresh = true
				case tuiActionReadAll:
					if markErr := client.markAllRead(); markErr != nil {
						state.errMsg = markErr.Error()
						render()
					} else {
						state.message = "已全部标记为已读"
						refresh = true
					}
				case tuiActionHelp:
					state.message = tuiHelpText
					render()
				default:
					render()
				}
			case tuiKeyBackspace:
				if state.commandMode && len(state.command) > 0 {
					runes := []rune(state.command)
					state.command = string(runes[:len(runes)-1])
					render()
				}
			case tuiKeyRune:
				if state.commandMode {
					state.command += string(key.r)
					render()
					continue
				}
				switch key.r {
				case 'q', 'Q':
					return
				case '/':
					state.commandMode = true
					state.command = "/"
					state.message = ""
					render()
				case 'r', 'R':
					refresh = true
				case 'a', 'A':
					if state.view == viewNotify {
						if markErr := client.markAllRead(); markErr != nil {
							state.errMsg = markErr.Error()
							render()
						} else {
							refresh = true
						}
					}
				case 'j':
					state.scroll = clampScroll(state.scroll+1, len(state.lines))
					render()
				case 'k':
					state.scroll = clampScroll(state.scroll-1, len(state.lines))
					render()
				default:
					if key.r >= '1' && key.r <= '9' {
						index := int(key.r - '1')
						if index < len(tuiViews) {
							next := tuiViews[index]
							if next != state.view {
								state.view = next
								state.scroll = 0
								state.sessionIndex = 0
								refresh = true
							}
						}
					}
				}
			case tuiKeyUp:
				if !state.commandMode {
					state.scroll = clampScroll(state.scroll-1, len(state.lines))
					render()
				}
			case tuiKeyDown:
				if !state.commandMode {
					state.scroll = clampScroll(state.scroll+1, len(state.lines))
					render()
				}
			case tuiKeyLeft:
				if state.commandMode {
					continue
				}
				if state.view == viewSession {
					state.sessionIndex--
					state.scroll = 0
					refresh = true
				} else {
					state.view = shiftTUIView(state.view, -1)
					state.scroll = 0
					refresh = true
				}
			case tuiKeyRight:
				if state.commandMode {
					continue
				}
				if state.view == viewSession {
					state.sessionIndex++
					state.scroll = 0
					refresh = true
				} else {
					state.view = shiftTUIView(state.view, 1)
					state.scroll = 0
					refresh = true
				}
			}
		case <-ticker.C:
			refresh = true
		}
	}
}

// runWatch 终端流式订阅 SSE：断线自动带 Last-Event-ID 续传
func RunWatch(opts WatchOptions) {
	token := opts.Token
	if token == "" {
		token = os.Getenv("GO_STRESS_API_TOKEN")
	}
	base := strings.TrimRight(strings.TrimSpace(opts.URL), "/")
	if base == "" {
		base = "http://127.0.0.1:8080"
	}
	lastID := strings.TrimSpace(opts.Since)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	for {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api/v1/stream", nil)
		if err != nil {
			fmt.Fprintln(os.Stderr, "watch 请求构造失败:", err)
			return
		}
		query := req.URL.Query()
		if opts.Scope != "" {
			query.Set("scope", opts.Scope)
		}
		if opts.Task != "" {
			query.Set("task_id", opts.Task)
		}
		if opts.Slave != "" {
			query.Set("slave_id", opts.Slave)
		}
		if lastID != "" {
			query.Set("since", lastID)
			req.Header.Set("Last-Event-ID", lastID)
		}
		req.URL.RawQuery = query.Encode()
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			fmt.Fprintln(os.Stderr, "watch 连接失败，2s 后重试:", err)
			time.Sleep(2 * time.Second)
			continue
		}
		scanner := bufio.NewScanner(resp.Body)
		scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
		for scanner.Scan() {
			line := scanner.Text()
			if strings.HasPrefix(line, "id: ") {
				lastID = strings.TrimSpace(strings.TrimPrefix(line, "id: "))
				continue
			}
			if strings.HasPrefix(line, "data: ") {
				fmt.Printf("\x1b[2m[%s]\x1b[0m %s\n", lastID, strings.TrimPrefix(line, "data: "))
			}
		}
		_ = resp.Body.Close()
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
	}
}
