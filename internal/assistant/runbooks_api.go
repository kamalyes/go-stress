/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 05:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 05:00:00
 * @FilePath: \go-stress\internal\assistant\runbooks_api.go
 * @Description: 记忆清理与 Runbook 接口：质量体检清理、经验自动草稿生成与确认
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/kamalyes/go-stress/internal/assistant/memory"
	"github.com/kamalyes/go-stress/internal/runbook"
)

// maxRunbookBody Runbook 操作请求体上限
const maxRunbookBody = 64 << 10

// HandleMemoryCleanup POST 记忆体检清理：标记过期、合并重复，返回清理结果与最新体检
func (s *Service) HandleMemoryCleanup(w http.ResponseWriter, r *http.Request) {
	if s.memory == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "记忆未启用"})
		return
	}
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", "POST")
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "只支持 POST"})
		return
	}
	result := s.memory.Cleanup()
	writeJSON(w, http.StatusOK, map[string]any{
		"result": result,
		"health": s.memory.Health(),
	})
}

// HandleRunbooks GET 列表 / POST 生成草稿、确认或删除
func (s *Service) HandleRunbooks(w http.ResponseWriter, r *http.Request) {
	if s.runbooks == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "Runbook 未启用"})
		return
	}

	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]any{
			"runbooks": s.runbooks.List(),
			"drafts":   s.runbooks.ListDrafts(),
			"path":     s.runbooks.Path(),
		})

	case http.MethodPost:
		body, err := io.ReadAll(io.LimitReader(r.Body, maxRunbookBody))
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "读取请求体失败"})
			return
		}
		var input struct {
			Action  string          `json:"action"`
			ID      string          `json:"id"`
			Runbook runbook.Runbook `json:"runbook"`
		}
		if err := json.Unmarshal(body, &input); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请求体解析失败"})
			return
		}
		switch strings.ToLower(strings.TrimSpace(input.Action)) {
		case "generate":
			drafts := s.generateRunbookDrafts()
			if err := s.runbooks.ReplaceDrafts(drafts); err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{
				"ok":      true,
				"count":   len(drafts),
				"drafts":  s.runbooks.ListDrafts(),
				"message": "已根据经验/反思生成草稿，确认后才会作为正式 Runbook 使用",
			})
		case "approve":
			rb, err := s.runbooks.Approve(input.ID)
			if err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "runbook": rb})
		case "delete":
			if err := s.runbooks.Delete(input.ID); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		case "save":
			rb, err := s.runbooks.Upsert(input.Runbook)
			if err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "runbook": rb})
		default:
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "action 只支持 generate / approve / delete / save"})
		}

	default:
		w.Header().Set("Allow", "GET, POST")
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "只支持 GET / POST"})
	}
}

// generateRunbookDrafts 从记忆里的压测经验与反思生成 Runbook 草稿
func (s *Service) generateRunbookDrafts() []runbook.Runbook {
	if s.memory == nil {
		return nil
	}
	items := s.memory.List()
	sources := make([]runbook.MemorySource, 0, len(items))
	for _, item := range items {
		if item.Status != "" && item.Status != memory.StatusActive {
			continue
		}
		sources = append(sources, runbook.MemorySource{
			ID:        item.ID,
			Kind:      string(item.Kind),
			Text:      item.Text,
			Trigger:   item.Trigger,
			Rule:      item.Rule,
			Evidence:  item.Evidence,
			Scope:     string(item.Scope),
			Verified:  item.Verified,
			UpdatedAt: item.UpdatedAt,
		})
	}
	return runbook.GenerateDrafts(sources)
}
