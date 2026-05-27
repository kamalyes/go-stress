/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\assistant\notifications_api.go
 * @Description: 通知中心接口：GET 列表与未读过滤，POST 标记已读/全部已读/移除
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strconv"
	"strings"

	"github.com/kamalyes/go-stress/internal/infra/notify"
)

const maxNotificationBody = 64 << 10

// HandleNotifications 通知中心接口
//
// GET /api/v1/assistant/notifications?unread=1&limit= 返回最新通知列表；
// POST 支持 {"action":"read","id":"..."}、{"action":"all_read"}、{"action":"dismiss","id":"..."}，
// 也允许通过查询参数 action/id 传入
//
// [EN] Notification center endpoint: GET list (?unread=1&limit=), POST read/all_read/dismiss.
func (s *Service) HandleNotifications(w http.ResponseWriter, r *http.Request) {
	center := notify.Default()
	switch r.Method {
	case http.MethodGet:
		query := r.URL.Query()
		unreadOnly := parseNotificationFlag(query.Get("unread"))
		limit := 0
		if rawLimit := strings.TrimSpace(query.Get("limit")); rawLimit != "" {
			parsed, err := strconv.Atoi(rawLimit)
			if err != nil || parsed < 0 {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": "limit 必须是非负整数"})
				return
			}
			limit = parsed
		}
		items := center.List(limit, unreadOnly)
		writeJSON(w, http.StatusOK, map[string]any{"notifications": items, "count": len(items)})
	case http.MethodPost:
		var input struct {
			Action string `json:"action"`
			ID     string `json:"id"`
		}
		body, err := io.ReadAll(io.LimitReader(r.Body, maxNotificationBody))
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "读取请求体失败: " + err.Error()})
			return
		}
		if len(bytes.TrimSpace(body)) > 0 {
			if err := json.Unmarshal(body, &input); err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请求体解析失败: " + err.Error()})
				return
			}
		}
		action := strings.ToLower(strings.TrimSpace(input.Action))
		id := strings.TrimSpace(input.ID)
		if action == "" {
			query := r.URL.Query()
			action = strings.ToLower(strings.TrimSpace(query.Get("action")))
			if id == "" {
				id = strings.TrimSpace(query.Get("id"))
			}
		}
		switch action {
		case "read":
			if id == "" {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": "缺少 id"})
				return
			}
			if !center.MarkRead(id) {
				writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "通知不存在: " + id})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "action": "read", "id": id})
		case "all_read":
			updated := center.MarkAllRead()
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "action": "all_read", "updated": updated})
		case "dismiss":
			if id == "" {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": "缺少 id"})
				return
			}
			if !center.Dismiss(id) {
				writeJSON(w, http.StatusNotFound, map[string]any{"ok": false, "error": "通知不存在: " + id})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "action": "dismiss", "id": id})
		case "":
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "缺少 action"})
		default:
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "不支持的操作: " + action})
		}
	default:
		w.Header().Set("Allow", "GET, POST")
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "只支持 GET / POST"})
	}
}

// parseNotificationFlag 解析 1/true/yes/on 形式的布尔查询参数
func parseNotificationFlag(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}
