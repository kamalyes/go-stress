/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\assistant\heal.go
 * @Description: 试跑失败自愈：收集诊断与补丁、用户确认后应用复跑、保留快照可回滚
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/kamalyes/go-stress/internal/mcp/stress"
)

// 自愈状态
//
// [EN] Self-healing lifecycle states.
const (
	HealStatusPending    = "pending"
	HealStatusApplied    = "applied"
	HealStatusRolledBack = "rolled_back"
)

// healState 一次待确认的修复：服务端保留原配置快照
type healState struct {
	ID        string
	SessionID string
	Diagnosis *stress.HealDiagnosis
	Status    string
	Result    string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// HealView 下发给前端的自愈视图：不含原配置快照，避免重复传输大段配置
type HealView struct {
	ID            string             `json:"id"`
	SessionID     string             `json:"session_id,omitempty"`
	Category      string             `json:"category"`
	Summary       string             `json:"summary"`
	Evidence      []string           `json:"evidence,omitempty"`
	Patches       []stress.HealPatch `json:"patches,omitempty"`
	Diff          string             `json:"diff,omitempty"`
	PatchedConfig string             `json:"patched_config,omitempty"`
	Format        string             `json:"format,omitempty"`
	AutoFixable   bool               `json:"auto_fixable"`
	Status        string             `json:"status"`
	Result        string             `json:"result,omitempty"`
	CreatedAt     time.Time          `json:"created_at,omitempty"`
	UpdatedAt     time.Time          `json:"updated_at,omitempty"`
}

// healToolContent 解析 stress_run 工具结果里的诊断
type healToolContent struct {
	OK        bool                  `json:"ok"`
	Error     string                `json:"error"`
	Diagnosis *stress.HealDiagnosis `json:"diagnosis"`
}

// storeHeal 从 stress_run 结果里提取诊断并登记为待确认修复
//
// 没有诊断时返回 nil：正常成功的试跑不会产生自愈卡片
func (s *Service) storeHeal(sessionID, content string) *HealView {
	var parsed healToolContent
	if err := json.Unmarshal([]byte(content), &parsed); err != nil {
		return nil
	}
	if parsed.Diagnosis == nil || strings.TrimSpace(parsed.Diagnosis.Category) == "" {
		return nil
	}
	now := s.now()
	state := &healState{
		ID:        "heal_" + randomHex(6),
		SessionID: sessionID,
		Diagnosis: parsed.Diagnosis,
		Status:    HealStatusPending,
		CreatedAt: now,
		UpdatedAt: now,
	}
	s.mu.Lock()
	if s.heals == nil {
		s.heals = make(map[string]*healState)
	}
	s.heals[state.ID] = state
	s.mu.Unlock()
	view := healViewOf(state)
	return &view
}

// healViewOf 生成自愈视图
func healViewOf(state *healState) HealView {
	if state == nil || state.Diagnosis == nil {
		return HealView{}
	}
	d := state.Diagnosis
	return HealView{
		ID:            state.ID,
		SessionID:     state.SessionID,
		Category:      d.Category,
		Summary:       d.Summary,
		Evidence:      d.Evidence,
		Patches:       d.Patches,
		Diff:          d.Diff,
		PatchedConfig: d.PatchedConfig,
		Format:        d.Format,
		AutoFixable:   d.AutoFixable,
		Status:        state.Status,
		Result:        state.Result,
		CreatedAt:     state.CreatedAt,
		UpdatedAt:     state.UpdatedAt,
	}
}

// getHeal 取一份自愈状态副本
func (s *Service) getHeal(id string) *healState {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.heals[id]
}

// applyHeal 应用补丁并以最小负载复跑验证；保留原配置快照供回滚
func (s *Service) applyHeal(ctx context.Context, id string) (HealView, error) {
	state := s.getHeal(id)
	if state == nil {
		return HealView{}, fmt.Errorf("自愈记录不存在: %s", id)
	}
	if state.Status == HealStatusRolledBack {
		return HealView{}, fmt.Errorf("该修复已回滚，不能再次应用")
	}
	if state.Diagnosis == nil || strings.TrimSpace(state.Diagnosis.PatchedConfig) == "" {
		return HealView{}, fmt.Errorf("该诊断没有可自动应用的补丁，请按建议人工修改")
	}
	format := state.Diagnosis.Format
	if strings.TrimSpace(format) == "" {
		format = "yaml"
	}
	args, err := json.Marshal(map[string]any{
		"config":      state.Diagnosis.PatchedConfig,
		"format":      format,
		"concurrency": 1,
		"requests":    1,
	})
	if err != nil {
		return HealView{}, err
	}
	content, isErr, callErr := s.tools.CallTool(ctx, "stress_run", args)
	result := content
	if callErr != nil {
		result = callErr.Error()
	}
	truncated, _ := truncateRunes(result, maxSavedToolRunes*2)
	s.mu.Lock()
	state.Status = HealStatusApplied
	state.Result = truncated
	state.UpdatedAt = s.now()
	if callErr != nil || isErr {
		state.Result = "复跑验证失败: " + truncated
	}
	view := healViewOf(state)
	s.mu.Unlock()
	return view, nil
}

// rollbackHeal 回滚到原配置快照：返回原始配置文本供前端重新使用
func (s *Service) rollbackHeal(id string) (HealView, string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	state := s.heals[id]
	if state == nil {
		return HealView{}, "", fmt.Errorf("自愈记录不存在: %s", id)
	}
	state.Status = HealStatusRolledBack
	state.UpdatedAt = s.now()
	original := ""
	if state.Diagnosis != nil {
		original = state.Diagnosis.SnapshotConfig
	}
	return healViewOf(state), original, nil
}

// HandleHeal GET 查看 / POST apply 应用复跑 / POST rollback 回滚
//
// 路径形如 /api/v1/assistant/heals/{id}[/{action}]
//
// [EN] Gets, applies or rolls back a pending self-healing fix.
func (s *Service) HandleHeal(w http.ResponseWriter, r *http.Request) {
	rest := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/assistant/heals/"), "/")
	if rest == "" {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "缺少自愈 ID"})
		return
	}
	id, action := rest, ""
	if slash := strings.Index(rest, "/"); slash >= 0 {
		id = rest[:slash]
		action = strings.Trim(rest[slash+1:], "/")
	}

	switch {
	case r.Method == http.MethodGet && action == "":
		state := s.getHeal(id)
		if state == nil {
			writeJSON(w, http.StatusNotFound, map[string]any{"error": "自愈记录不存在"})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"heal": healViewOf(state)})
	case r.Method == http.MethodPost && action == "apply":
		view, err := s.applyHeal(r.Context(), id)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "heal": view})
	case r.Method == http.MethodPost && action == "rollback":
		view, original, err := s.rollbackHeal(id)
		if err != nil {
			writeJSON(w, http.StatusNotFound, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "heal": view, "config": original})
	default:
		w.Header().Set("Allow", "GET, POST")
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "只支持 GET 或 POST apply / rollback"})
	}
}
