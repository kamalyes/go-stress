/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-26 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-26 00:00:00
 * @FilePath: \go-stress\internal\assistant\channels_api.go
 * @Description: 多模型通道管理接口：列表、保存、统计与预算查询
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/kamalyes/go-stress/internal/assistant/llm"
)

// channelStats 返回通道运行统计；单通道模式下合成一条统计
//
// [EN] Returns channel runtime stats; single-channel mode synthesizes one entry.
func (s *Service) channelStats() []llm.ChannelStats {
	s.mu.RLock()
	router := s.router
	settings := s.settings
	s.mu.RUnlock()
	if router != nil {
		return router.Stats()
	}
	if strings.TrimSpace(settings.BaseURL) == "" || strings.TrimSpace(settings.Model) == "" {
		return nil
	}
	return []llm.ChannelStats{{
		ID:      "single",
		Name:    "默认通道",
		BaseURL: settings.BaseURL,
		Model:   settings.Model,
		Roles:   []string{llm.RoleMain},
		Enabled: true,
	}}
}

// checkBudget 校验 token 预算：今日与本月用量超过上限时拒绝新会话
//
// [EN] Rejects new sessions when today's or this month's token usage exceeds the budget.
func (s *Service) checkBudget() error {
	settings, _ := s.snapshot()
	if settings.DailyTokenLimit <= 0 && settings.MonthlyTokenLimit <= 0 {
		return nil
	}
	totals := s.sessions.UsageTotals()
	if settings.DailyTokenLimit > 0 && totals.TodayTokens >= settings.DailyTokenLimit {
		return fmt.Errorf("今日 token 用量已达上限（%d/%d），请在模型设置中调整额度",
			totals.TodayTokens, settings.DailyTokenLimit)
	}
	if settings.MonthlyTokenLimit > 0 && totals.MonthTokens >= settings.MonthlyTokenLimit {
		return fmt.Errorf("本月 token 用量已达上限（%d/%d），请在模型设置中调整额度",
			totals.MonthTokens, settings.MonthlyTokenLimit)
	}
	return nil
}

// HandleChannels GET 返回通道（脱敏）与运行统计，POST 保存通道列表并热生效
//
// [EN] GET returns masked channels with stats; POST saves channels and applies them live.
func (s *Service) HandleChannels(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		settings, _ := s.snapshot()
		writeJSON(w, http.StatusOK, map[string]any{
			"channels":          maskChannels(settings.Channels),
			"active_channel_id": settings.ActiveChannelID,
			"stats":             s.channelStats(),
			"budget": map[string]any{
				"daily_token_limit":   settings.DailyTokenLimit,
				"monthly_token_limit": settings.MonthlyTokenLimit,
				"session_token_limit": settings.SessionTokenLimit,
			},
		})
	case http.MethodPost, http.MethodPut:
		body, err := io.ReadAll(io.LimitReader(r.Body, maxSettingsBody*2))
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "读取请求体失败: " + err.Error()})
			return
		}
		var input struct {
			Channels []llm.Channel `json:"channels"`
			// DailyTokenLimit / MonthlyTokenLimit / SessionTokenLimit 预算；nil 表示不修改，0 表示不限制
			DailyTokenLimit   *int `json:"daily_token_limit"`
			MonthlyTokenLimit *int `json:"monthly_token_limit"`
			SessionTokenLimit *int `json:"session_token_limit"`
		}
		if err := json.Unmarshal(body, &input); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请求体解析失败: " + err.Error()})
			return
		}
		for label, value := range map[string]*int{
			"每日 token 上限": input.DailyTokenLimit,
			"每月 token 上限": input.MonthlyTokenLimit,
			"单轮 token 上限": input.SessionTokenLimit,
		} {
			if value != nil && *value < 0 {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": label + "不能为负数"})
				return
			}
		}
		current, _ := s.snapshot()
		channels, err := normalizeChannels(input.Channels, current.Channels)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		daily := current.DailyTokenLimit
		if input.DailyTokenLimit != nil {
			daily = *input.DailyTokenLimit
		}
		monthly := current.MonthlyTokenLimit
		if input.MonthlyTokenLimit != nil {
			monthly = *input.MonthlyTokenLimit
		}
		sessionLimit := current.SessionTokenLimit
		if input.SessionTokenLimit != nil {
			sessionLimit = *input.SessionTokenLimit
		}

		// 保存后保持当前选中通道有效：被删/停用时清空；通道模型改了同步当前模型
		active := strings.TrimSpace(current.ActiveChannelID)
		model := strings.TrimSpace(current.Model)
		if active != "" {
			matched := false
			for _, channel := range channels {
				if channel.ID == active && channel.Enabled {
					matched = true
					if strings.TrimSpace(channel.Model) != "" {
						model = channel.Model
					}
					break
				}
			}
			if !matched {
				active = ""
			}
		}

		// 先落盘再热生效：写失败就不动运行时，避免「界面改了、重启后丢了」
		path := s.settingsPath()
		if path != "" {
			stored, _, loadErr := loadStored(path)
			if loadErr != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]any{"error": loadErr.Error()})
				return
			}
			stored.Channels = channels
			stored.ActiveChannelID = active
			stored.Model = model
			stored.DailyTokenLimit = daily
			stored.MonthlyTokenLimit = monthly
			stored.SessionTokenLimit = sessionLimit
			stored.UpdatedAt = s.now()
			if saveErr := saveStored(path, stored); saveErr != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]any{"error": saveErr.Error()})
				return
			}
		}

		s.mu.Lock()
		s.settings.Channels = channels
		s.settings.ActiveChannelID = active
		s.settings.Model = model
		s.settings.DailyTokenLimit = daily
		s.settings.MonthlyTokenLimit = monthly
		s.settings.SessionTokenLimit = sessionLimit
		s.applyModel()
		s.source = "file"
		s.mu.Unlock()

		s.log.InfoKV("模型通道已更新", "channels", len(channels))
		writeJSON(w, http.StatusOK, map[string]any{
			"channels":          maskChannels(channels),
			"active_channel_id": active,
			"stats":             s.channelStats(),
			"budget": map[string]any{
				"daily_token_limit":   daily,
				"monthly_token_limit": monthly,
				"session_token_limit": sessionLimit,
			},
			"status": s.Status(),
		})
	default:
		w.Header().Set("Allow", "GET, POST, PUT")
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "只支持 GET / POST / PUT"})
	}
}
