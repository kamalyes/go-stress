/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 15:20:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 15:20:00
 * @FilePath: \go-stress\assistant\settings_api.go
 * @Description: 模型设置接口：Web 面板读写配置，保存后热生效并做一次连通性验证
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	llmx "github.com/kamalyes/go-llmx"

	"github.com/kamalyes/go-stress/internal/assistant/llm"
)

const (
	maxSettingsBody   = 64 << 10
	maxStepsLimit     = 64
	minTimeoutSeconds = 10
	maxTimeoutSeconds = 600
	// verifyTimeout 保存后连通性验证的超时；不跟随用户设的长超时，避免保存卡住
	verifyTimeout = 15 * time.Second
	// verifyErrorLimit 验证失败信息回传上限
	verifyErrorLimit = 300
	// modelsTimeout 模型列表超时：端点不可用时尽快回落到当前模型
	modelsTimeout = 5 * time.Second
	// maxModelListSize 模型列表上限，避免配置被写爆
	maxModelListSize = 50
	// maxModelNameLength 单个模型名上限
	maxModelNameLength = 120
)

// settingsInput Web 面板提交的配置；api_key 留空表示保持原值
type settingsInput struct {
	BaseURL        string `json:"base_url"`
	Model          string `json:"model"`
	APIKey         string `json:"api_key"`
	ClearAPIKey    bool   `json:"clear_api_key"`
	MaxSteps       int    `json:"max_steps"`
	TimeoutSeconds int    `json:"timeout_seconds"`
	// ApprovalMode 审批模式；留空表示不修改
	ApprovalMode string `json:"approval_mode"`
	// Models 可选模型列表；nil 表示不修改，空数组表示清空（回落到端点枚举）
	Models []string `json:"models"`
}

// HandleSettings GET 读配置（脱敏）、PUT 保存并热生效
func (s *Service) HandleSettings(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, s.SettingsView())
	case http.MethodPut, http.MethodPost:
		s.updateSettings(w, r)
	default:
		w.Header().Set("Allow", "GET, PUT")
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "只支持 GET / PUT"})
	}
}

// SettingsView 返回可展示的配置（永远不带密钥原文）
func (s *Service) SettingsView() map[string]any {
	settings, _ := s.snapshot()

	s.mu.RLock()
	source := s.source
	s.mu.RUnlock()

	return map[string]any{
		"base_url":        settings.BaseURL,
		"model":           settings.Model,
		"max_steps":       settings.MaxSteps,
		"timeout_seconds": int(settings.Timeout / time.Second),
		"approval_mode":   s.ApprovalMode(),
		"models":          settings.Models,
		"api_key_set":     strings.TrimSpace(settings.APIKey) != "",
		"source":          source,
		"config_path":     s.settingsPath(),
	}
}

func (s *Service) updateSettings(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(io.LimitReader(r.Body, maxSettingsBody))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "读取请求体失败: " + err.Error()})
		return
	}

	var input settingsInput
	if err := json.Unmarshal(body, &input); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请求体解析失败: " + err.Error()})
		return
	}

	next, err := s.mergeInput(input)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}

	// 先落盘再热生效：写文件失败就不改运行时，避免「当前能用、重启后失效」
	path := s.settingsPath()
	if path != "" {
		key := next.APIKey
		stored := storedSettings{
			BaseURL:        next.BaseURL,
			APIKey:         &key,
			Model:          next.Model,
			MaxSteps:       next.MaxSteps,
			TimeoutSeconds: int(next.Timeout / time.Second),
			ApprovalMode:   next.ApprovalMode,
			Models:         next.Models,
			// 推荐词不在这个表单里改，原样带回去，免得保存模型配置时被清掉
			Tips:      next.Tips,
			UpdatedAt: s.now(),
		}
		if err := saveStored(path, stored); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
			return
		}
	}

	s.mu.Lock()
	s.settings = next
	s.applyModel()
	s.source = "file"
	s.mu.Unlock()

	s.log.InfoKV("AI 助手模型配置已更新",
		"base_url", next.BaseURL, "model", next.Model, "api_key_set", next.APIKey != "")

	verified, verifyErr := s.verify(r.Context(), next)
	result := map[string]any{
		"saved":    true,
		"verified": verified,
		"status":   s.Status(),
	}
	if verifyErr != "" {
		result["verify_error"] = verifyErr
	}
	writeJSON(w, http.StatusOK, result)
}

// mergeInput 校验并合并提交的配置
func (s *Service) mergeInput(input settingsInput) (Settings, error) {
	current, _ := s.snapshot()
	next := current

	baseURL := strings.TrimSpace(input.BaseURL)
	if baseURL == "" {
		return next, fmt.Errorf("端点地址不能为空")
	}
	if !strings.HasPrefix(baseURL, "http://") && !strings.HasPrefix(baseURL, "https://") {
		return next, fmt.Errorf("端点地址必须以 http:// 或 https:// 开头")
	}
	next.BaseURL = strings.TrimRight(baseURL, "/")

	model := strings.TrimSpace(input.Model)
	if model == "" {
		return next, fmt.Errorf("模型名不能为空")
	}
	next.Model = model

	switch {
	case input.ClearAPIKey:
		next.APIKey = ""
	case strings.TrimSpace(input.APIKey) != "":
		next.APIKey = strings.TrimSpace(input.APIKey)
	}

	steps := input.MaxSteps
	if steps <= 0 {
		steps = current.MaxSteps
	}
	if steps <= 0 {
		steps = 26
	}
	if steps > maxStepsLimit {
		steps = maxStepsLimit
	}
	next.MaxSteps = steps

	seconds := input.TimeoutSeconds
	if seconds <= 0 {
		seconds = int(current.Timeout / time.Second)
	}
	if seconds <= 0 {
		seconds = 120
	}
	if seconds < minTimeoutSeconds {
		seconds = minTimeoutSeconds
	}
	if seconds > maxTimeoutSeconds {
		seconds = maxTimeoutSeconds
	}
	next.Timeout = time.Duration(seconds) * time.Second

	if raw := strings.TrimSpace(input.ApprovalMode); raw != "" {
		mode, ok := normalizeApprovalMode(raw)
		if !ok {
			return next, fmt.Errorf("审批模式只支持 manual / auto / full / custom")
		}
		next.ApprovalMode = mode
	}

	if input.Models != nil {
		next.Models = normalizeModelList(input.Models, next.Model)
	}

	return next, nil
}

// normalizeModelList 去空、去重、限长：当前模型始终排在第一位
//
// 列表是给输入框胶囊用的，脏数据（空格、重复、超长）在这里一次收敛，
// 避免每个调用方各写一遍清洗逻辑
func normalizeModelList(models []string, current string) []string {
	seen := make(map[string]bool, len(models)+1)
	result := make([]string, 0, len(models)+1)

	add := func(name string) {
		name = strings.TrimSpace(name)
		if name == "" || seen[name] {
			return
		}
		if runes := []rune(name); len(runes) > maxModelNameLength {
			name = string(runes[:maxModelNameLength])
		}
		seen[name] = true
		result = append(result, name)
	}

	add(current)
	for _, model := range models {
		add(model)
	}
	if len(result) > maxModelListSize {
		result = result[:maxModelListSize]
	}
	return result
}

// HandleModels GET 列出可用模型：端点不可用时只返回当前模型与错误说明
func (s *Service) HandleModels(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "只支持 GET"})
		return
	}

	settings, _ := s.snapshot()
	current := strings.TrimSpace(settings.Model)
	result := map[string]any{
		"current": current,
		"models":  []string{current},
	}

	ctx, cancel := context.WithTimeout(r.Context(), modelsTimeout)
	defer cancel()

	client := llm.New(settings.BaseURL, settings.APIKey, current)
	remote, err := client.ListModels(ctx)
	if err != nil {
		result["error"] = err.Error()
	}

	// 配置的模型清单优先展示，端点返回的作为补充：内网模型未必在 /models 里
	merged := make([]string, 0, len(settings.Models)+len(remote)+1)
	seen := map[string]bool{}
	add := func(name string) {
		name = strings.TrimSpace(name)
		if name == "" || seen[name] {
			return
		}
		seen[name] = true
		merged = append(merged, name)
	}
	add(current)
	for _, model := range settings.Models {
		add(model)
	}
	for _, model := range remote {
		add(model)
	}
	result["models"] = merged
	writeJSON(w, http.StatusOK, result)
}

// HandleModel POST 切换模型并落盘，不触发连通性验证（切换本身要快）
func (s *Service) HandleModel(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "只支持 POST"})
		return
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, maxSettingsBody))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "读取请求体失败: " + err.Error()})
		return
	}
	var input struct {
		Model string `json:"model"`
	}
	if err := json.Unmarshal(body, &input); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请求体解析失败: " + err.Error()})
		return
	}

	model := strings.TrimSpace(input.Model)
	if model == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "模型名不能为空"})
		return
	}
	if err := s.setModel(model); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
		return
	}

	s.log.InfoKV("AI 助手模型已切换", "model", model)
	writeJSON(w, http.StatusOK, map[string]any{"model": model})
}

// setModel 热更新模型并落盘；失败时回滚，避免界面与重启后的配置不一致
func (s *Service) setModel(model string) error {
	s.mu.Lock()
	previous := s.settings.Model
	s.settings.Model = model
	s.applyModel()
	s.mu.Unlock()

	path := s.settingsPath()
	if path == "" {
		return nil
	}
	stored, _, err := loadStored(path)
	if err != nil {
		s.rollbackModel(previous)
		return err
	}
	stored.Model = model
	stored.UpdatedAt = s.now()
	if err := saveStored(path, stored); err != nil {
		s.rollbackModel(previous)
		return err
	}
	return nil
}

func (s *Service) rollbackModel(previous string) {
	s.mu.Lock()
	s.settings.Model = previous
	s.applyModel()
	s.mu.Unlock()
}

// verify 用刚保存的配置发一次极小请求，确认端点与密钥可用
func (s *Service) verify(ctx context.Context, settings Settings) (bool, string) {
	model := llm.New(settings.BaseURL, settings.APIKey, settings.Model)

	timeout := verifyTimeout
	if settings.Timeout > 0 && settings.Timeout < timeout {
		timeout = settings.Timeout
	}
	verifyCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	_, err := model.GenerateContent(verifyCtx, []llmx.Message{llmx.User("ping")},
		llmx.WithMaxTokens(8), llmx.WithTimeout(timeout))
	if err != nil {
		return false, truncateRunesText(err.Error(), verifyErrorLimit)
	}
	return true, ""
}

func (s *Service) settingsPath() string {
	settings, _ := s.snapshot()
	if path := strings.TrimSpace(settings.ConfigPath); path != "" {
		return path
	}
	return defaultSettingsPath()
}

func truncateRunesText(text string, max int) string {
	runes := []rune(text)
	if len(runes) <= max {
		return text
	}
	return string(runes[:max]) + "…"
}
