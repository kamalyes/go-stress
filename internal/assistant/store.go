/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 15:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 15:00:00
 * @FilePath: \go-stress\assistant\store.go
 * @Description: 模型配置落盘：Web 设置面板改完即生效，不必重启 Master
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/kamalyes/go-stress/internal/assistant/llm"
)

// configFileName 默认文件名（与录制 CA 同放 ~/.go-stress/）
const configFileName = "llm.json"

// storedSettings 落盘的模型配置
//
// APIKey 用指针区分「没配过」和「主动清空」：前者回退到环境变量，
// 后者就是不要密钥（本地 Ollama 等场景）
type storedSettings struct {
	BaseURL        string  `json:"base_url"`
	APIKey         *string `json:"api_key,omitempty"`
	Model          string  `json:"model"`
	MaxSteps       int     `json:"max_steps,omitempty"`
	TimeoutSeconds int     `json:"timeout_seconds,omitempty"`
	// ApprovalMode 工具审批模式；留空回落到 manual
	ApprovalMode string `json:"approval_mode,omitempty"`
	// Models 可选模型列表；留空时从端点 /models 拉取
	Models []string `json:"models,omitempty"`
	// Tips 底部推荐词；留空回落到内置文案
	Tips []string `json:"tips,omitempty"`
	// Language 助手回复语言：zh-CN / zh-TW / en；留空回落 zh-CN
	Language string `json:"language,omitempty"`
	// Channels 多模型通道配置
	Channels []llm.Channel `json:"channels,omitempty"`
	// ActiveChannelID 当前选中的模型通道：切厂商/模型时记录，重启后仍优先生效
	ActiveChannelID string `json:"active_channel_id,omitempty"`
	// DailyTokenLimit / MonthlyTokenLimit / SessionTokenLimit token 预算上限，0 表示不限制
	DailyTokenLimit   int       `json:"daily_token_limit,omitempty"`
	MonthlyTokenLimit int       `json:"monthly_token_limit,omitempty"`
	SessionTokenLimit int       `json:"session_token_limit,omitempty"`
	UpdatedAt         time.Time `json:"updated_at"`
}

// defaultSettingsPath 配置路径：GO_STRESS_LLM_CONFIG 可覆盖，默认 ~/.go-stress/llm.json
func defaultSettingsPath() string {
	if path := strings.TrimSpace(os.Getenv("GO_STRESS_LLM_CONFIG")); path != "" {
		return path
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return configFileName
	}
	return filepath.Join(home, ".go-stress", configFileName)
}

// loadStored 读取落盘配置；不存在时返回 found=false
func loadStored(path string) (storedSettings, bool, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return storedSettings{}, false, nil
		}
		return storedSettings{}, false, fmt.Errorf("读取模型配置失败: %w", err)
	}

	var stored storedSettings
	if err := json.Unmarshal(data, &stored); err != nil {
		return storedSettings{}, false, fmt.Errorf("解析模型配置失败: %w", err)
	}
	return stored, true, nil
}

// saveStored 原子写入：先写临时文件再改名，避免写一半被读到
func saveStored(path string, stored storedSettings) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("创建配置目录失败: %w", err)
	}

	data, err := json.MarshalIndent(stored, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化模型配置失败: %w", err)
	}

	temp := path + ".tmp"
	if err := os.WriteFile(temp, data, 0o600); err != nil {
		return fmt.Errorf("写入模型配置失败: %w", err)
	}
	if err := os.Rename(temp, path); err != nil {
		_ = os.Remove(temp)
		return fmt.Errorf("保存模型配置失败: %w", err)
	}
	return nil
}

// mergeStored 文件优先、环境变量兜底：Web 改过就以文件为准
func mergeStored(base Settings, stored storedSettings) Settings {
	merged := base
	if stored.BaseURL != "" {
		merged.BaseURL = stored.BaseURL
	}
	if stored.Model != "" {
		merged.Model = stored.Model
	}
	if stored.APIKey != nil {
		merged.APIKey = *stored.APIKey
	}
	if stored.MaxSteps > 0 {
		merged.MaxSteps = stored.MaxSteps
	}
	if stored.TimeoutSeconds > 0 {
		merged.Timeout = time.Duration(stored.TimeoutSeconds) * time.Second
	}
	if mode, ok := normalizeApprovalMode(stored.ApprovalMode); ok {
		merged.ApprovalMode = mode
	}
	if len(stored.Models) > 0 {
		merged.Models = normalizeModelList(stored.Models, merged.Model)
	}
	if len(stored.Tips) > 0 {
		merged.Tips = normalizeTips(stored.Tips)
	}
	if len(stored.Channels) > 0 {
		merged.Channels = append([]llm.Channel(nil), stored.Channels...)
	}
	if active := strings.TrimSpace(stored.ActiveChannelID); active != "" {
		merged.ActiveChannelID = active
	}
	if stored.DailyTokenLimit > 0 {
		merged.DailyTokenLimit = stored.DailyTokenLimit
	}
	if stored.MonthlyTokenLimit > 0 {
		merged.MonthlyTokenLimit = stored.MonthlyTokenLimit
	}
	if stored.SessionTokenLimit > 0 {
		merged.SessionTokenLimit = stored.SessionTokenLimit
	}
	if stored.Language != "" {
		merged.Language = normalizeLanguage(stored.Language)
	}
	return merged
}
