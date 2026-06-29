/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\assistant\notifications_api_test.go
 * @Description: 通知中心接口测试：列表过滤、已读/全部已读/移除与错误分支
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kamalyes/go-stress/internal/infra/notify"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func resetNotificationCenter(t *testing.T) *notify.Center {
	t.Helper()
	center := notify.Default()
	for _, item := range center.List(0, false) {
		center.Dismiss(item.ID)
	}
	center.MarkAllRead()
	return center
}

func TestHandleNotificationsListAndActions(t *testing.T) {
	center := resetNotificationCenter(t)
	service := &Service{}

	first := center.Publish(notify.Notification{Title: "一", Source: "test"})
	second := center.Publish(notify.Notification{Title: "二", Source: "test", Level: notify.LevelError})
	third := center.Publish(notify.Notification{Title: "三", Source: "test"})

	// GET 列表：最新在前
	recorder := httptest.NewRecorder()
	service.HandleNotifications(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/assistant/notifications", nil))
	require.Equal(t, http.StatusOK, recorder.Code)
	var listResp struct {
		Notifications []notify.Notification `json:"notifications"`
		Count         int                   `json:"count"`
	}
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &listResp))
	assert.Equal(t, 3, listResp.Count)
	require.Len(t, listResp.Notifications, 3)
	assert.Equal(t, []string{third.ID, second.ID, first.ID}, []string{
		listResp.Notifications[0].ID, listResp.Notifications[1].ID, listResp.Notifications[2].ID,
	})

	// limit 限制
	limited := httptest.NewRecorder()
	service.HandleNotifications(limited, httptest.NewRequest(http.MethodGet, "/api/v1/assistant/notifications?limit=2", nil))
	require.Equal(t, http.StatusOK, limited.Code)
	listResp.Notifications = nil
	require.NoError(t, json.Unmarshal(limited.Body.Bytes(), &listResp))
	assert.Equal(t, 2, listResp.Count)

	// 标记单条已读
	readRecorder := httptest.NewRecorder()
	service.HandleNotifications(readRecorder, httptest.NewRequest(http.MethodPost, "/api/v1/assistant/notifications",
		strings.NewReader(`{"action":"read","id":"`+second.ID+`"}`)))
	require.Equal(t, http.StatusOK, readRecorder.Code)
	assert.Contains(t, readRecorder.Body.String(), `"ok":true`)

	unreadRecorder := httptest.NewRecorder()
	service.HandleNotifications(unreadRecorder, httptest.NewRequest(http.MethodGet, "/api/v1/assistant/notifications?unread=1", nil))
	require.Equal(t, http.StatusOK, unreadRecorder.Code)
	listResp.Notifications = nil
	require.NoError(t, json.Unmarshal(unreadRecorder.Body.Bytes(), &listResp))
	assert.Equal(t, 2, listResp.Count)
	for _, item := range listResp.Notifications {
		assert.False(t, item.Read)
	}

	// 全部已读
	allReadRecorder := httptest.NewRecorder()
	service.HandleNotifications(allReadRecorder, httptest.NewRequest(http.MethodPost, "/api/v1/assistant/notifications",
		strings.NewReader(`{"action":"all_read"}`)))
	require.Equal(t, http.StatusOK, allReadRecorder.Code)
	assert.Contains(t, allReadRecorder.Body.String(), `"updated":2`)

	emptyUnread := httptest.NewRecorder()
	service.HandleNotifications(emptyUnread, httptest.NewRequest(http.MethodGet, "/api/v1/assistant/notifications?unread=true", nil))
	require.Equal(t, http.StatusOK, emptyUnread.Code)
	listResp.Notifications = nil
	require.NoError(t, json.Unmarshal(emptyUnread.Body.Bytes(), &listResp))
	assert.Equal(t, 0, listResp.Count)

	// 移除：JSON 与查询参数两种方式
	dismissRecorder := httptest.NewRecorder()
	service.HandleNotifications(dismissRecorder, httptest.NewRequest(http.MethodPost, "/api/v1/assistant/notifications",
		strings.NewReader(`{"action":"dismiss","id":"`+first.ID+`"}`)))
	require.Equal(t, http.StatusOK, dismissRecorder.Code)

	queryDismiss := httptest.NewRecorder()
	service.HandleNotifications(queryDismiss, httptest.NewRequest(http.MethodPost,
		"/api/v1/assistant/notifications?action=dismiss&id="+third.ID, nil))
	require.Equal(t, http.StatusOK, queryDismiss.Code)

	finalRecorder := httptest.NewRecorder()
	service.HandleNotifications(finalRecorder, httptest.NewRequest(http.MethodGet, "/api/v1/assistant/notifications", nil))
	require.Equal(t, http.StatusOK, finalRecorder.Code)
	listResp.Notifications = nil
	require.NoError(t, json.Unmarshal(finalRecorder.Body.Bytes(), &listResp))
	assert.Equal(t, 1, listResp.Count)
	assert.Equal(t, second.ID, listResp.Notifications[0].ID)
}

func TestHandleNotificationsErrors(t *testing.T) {
	resetNotificationCenter(t)
	service := &Service{}

	cases := []struct {
		name   string
		method string
		target string
		body   string
		status int
		want   string
	}{
		{name: "bad limit", method: http.MethodGet, target: "/api/v1/assistant/notifications?limit=-1", status: http.StatusBadRequest, want: "limit"},
		{name: "method not allowed", method: http.MethodPut, target: "/api/v1/assistant/notifications", status: http.StatusMethodNotAllowed, want: "GET / POST"},
		{name: "bad json", method: http.MethodPost, target: "/api/v1/assistant/notifications", body: `{`, status: http.StatusBadRequest, want: "解析失败"},
		{name: "missing action", method: http.MethodPost, target: "/api/v1/assistant/notifications", body: `{}`, status: http.StatusBadRequest, want: "action"},
		{name: "unknown action", method: http.MethodPost, target: "/api/v1/assistant/notifications", body: `{"action":"nope"}`, status: http.StatusBadRequest, want: "不支持"},
		{name: "read missing id", method: http.MethodPost, target: "/api/v1/assistant/notifications", body: `{"action":"read"}`, status: http.StatusBadRequest, want: "缺少 id"},
		{name: "read not found", method: http.MethodPost, target: "/api/v1/assistant/notifications", body: `{"action":"read","id":"ntf-x"}`, status: http.StatusNotFound, want: "不存在"},
		{name: "dismiss missing id", method: http.MethodPost, target: "/api/v1/assistant/notifications", body: `{"action":"dismiss"}`, status: http.StatusBadRequest, want: "缺少 id"},
		{name: "dismiss not found", method: http.MethodPost, target: "/api/v1/assistant/notifications", body: `{"action":"dismiss","id":"ntf-x"}`, status: http.StatusNotFound, want: "不存在"},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			recorder := httptest.NewRecorder()
			request := httptest.NewRequest(item.method, item.target, strings.NewReader(item.body))
			service.HandleNotifications(recorder, request)
			require.Equal(t, item.status, recorder.Code)
			assert.Contains(t, recorder.Body.String(), item.want)
		})
	}
}
