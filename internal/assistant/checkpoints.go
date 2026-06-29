/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 05:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 05:00:00
 * @FilePath: \go-stress\internal\assistant\checkpoints.go
 * @Description: 任务检查点接入：压缩前落盘、新会话注入续接提示与接口读写
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/kamalyes/go-stress/internal/checkpoint"
)

const (
	// checkpointMaxAge 超过该时间的未完成检查点不再自动注入，避免翻出很久以前的旧任务
	checkpointMaxAge = 72 * time.Hour
	// maxCheckpointBody 保存检查点的请求体上限
	maxCheckpointBody = 64 << 10
)

// projectName 当前项目名：取工作目录基名，用于检查点按项目优先匹配
func (s *Service) projectName() string {
	if s.tools == nil {
		return ""
	}
	workDir := strings.TrimSpace(s.tools.WorkDir())
	if workDir == "" {
		return ""
	}
	parts := strings.Split(strings.TrimRight(workDir, "/"), "/")
	if len(parts) == 0 {
		return ""
	}
	return parts[len(parts)-1]
}

// checkpointBlock 取最近未完成任务检查点并渲染成续接提示；没有或太旧返回空串
func (s *Service) checkpointBlock(ctx context.Context) string {
	if s.checkpoints == nil {
		return ""
	}
	card := s.checkpoints.LatestOpen(s.projectName())
	if card == nil {
		return ""
	}
	if time.Since(card.UpdatedAt) > checkpointMaxAge {
		return ""
	}
	// 当前会话自己的卡片不再重复注入：本轮上下文里已有进度，续接提示只服务新会话
	if current := sessionIDFromContext(ctx); current != "" && card.SessionID == current {
		return ""
	}
	return card.RenderBlock()
}

// saveCompactionCheckpoint 上下文压缩前自动落盘当前进度：同一会话复用一个未完成卡片
func (s *Service) saveCompactionCheckpoint(ctx context.Context, older []Turn) {
	if s.checkpoints == nil {
		return
	}
	sessionID := sessionIDFromContext(ctx)
	if sessionID == "" {
		return
	}
	title := ""
	if s.sessions != nil {
		if sess, err := s.sessions.Get(sessionID); err == nil && sess != nil {
			title = strings.TrimSpace(sess.Title)
		}
	}
	if title == "" {
		title = "会话续接 · " + sessionID
	}
	lastUser := ""
	for i := len(older) - 1; i >= 0; i-- {
		if older[i].Role == "user" && strings.TrimSpace(older[i].Content) != "" {
			lastUser = firstRunes(strings.TrimSpace(older[i].Content), 160)
			break
		}
	}
	card := checkpoint.Card{
		Title:     title,
		Goal:      lastUser,
		Project:   s.projectName(),
		SessionID: sessionID,
		Status:    checkpoint.StatusOpen,
		Source:    "compact",
		Evidence:  []string{"上下文压缩前自动落盘（已压缩 " + strconv.Itoa(len(older)) + " 条历史）"},
		Next:      []string{"从压缩点继续：先确认上次进度，再接着往下做"},
	}
	if _, err := s.checkpoints.Save(card); err != nil {
		s.log.WarnKV("保存压缩检查点失败", "session_id", sessionID, "error", err)
	}
}

// HandleCheckpoints GET 列表 / POST 保存 / DELETE 删除（?id=）
func (s *Service) HandleCheckpoints(w http.ResponseWriter, r *http.Request) {
	if s.checkpoints == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "检查点未启用"})
		return
	}
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]any{
			"cards": s.checkpoints.List(),
			"path":  s.checkpoints.Path(),
		})

	case http.MethodPost:
		body, err := io.ReadAll(io.LimitReader(r.Body, maxCheckpointBody))
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "读取请求体失败"})
			return
		}
		var input struct {
			checkpoint.Card
			Action string `json:"action"`
		}
		if err := json.Unmarshal(body, &input); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请求体解析失败"})
			return
		}
		if strings.EqualFold(strings.TrimSpace(input.Action), "close") && input.ID != "" {
			card, err := s.checkpoints.Close(input.ID)
			if err != nil {
				writeJSON(w, http.StatusNotFound, map[string]any{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, card)
			return
		}
		card, err := s.checkpoints.Save(input.Card)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, card)

	case http.MethodDelete:
		id := strings.TrimSpace(r.URL.Query().Get("id"))
		if id == "" {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "缺少 id"})
			return
		}
		if err := s.checkpoints.Delete(id); err != nil {
			writeJSON(w, http.StatusNotFound, map[string]any{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})

	default:
		w.Header().Set("Allow", "GET, POST, DELETE")
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "只支持 GET / POST / DELETE"})
	}
}
