/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\assistant\heal_test.go
 * @Description: 试跑失败自愈接口测试：登记诊断、无补丁拒绝应用与回滚快照
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newHealService() *Service {
	return New(Settings{}, mcp.NewServer(logger.NewEmptyLogger(), "test"), logger.NewEmptyLogger())
}

func TestStoreHealFromToolContent(t *testing.T) {
	service := newHealService()
	content := `{"ok":false,"error":"变量 \"token\" 未定义","diagnosis":{` +
		`"category":"variable_undefined","summary":"配置引用了未定义的变量","auto_fixable":true,` +
		`"patches":[{"field":"variables.token","after":"\"\"","reason":"补齐占位"}],` +
		`"diff":"--- 原配置\n+++ 修复后配置\n","patched_config":"variables:\n  token: \"\"\n",` +
		`"snapshot_config":"host: https://api.example.com\n"}}`
	view := service.storeHeal("sess-1", content)
	require.NotNil(t, view)
	assert.Equal(t, "variable_undefined", view.Category)
	assert.True(t, view.AutoFixable)
	assert.Equal(t, HealStatusPending, view.Status)
	assert.Equal(t, "sess-1", view.SessionID)
	assert.NotContains(t, view.Diff, "snapshot_config")
}

func TestStoreHealIgnoresNormalResult(t *testing.T) {
	service := newHealService()
	assert.Nil(t, service.storeHeal("sess-1", `{"total_requests":10,"failed_requests":0}`))
	assert.Nil(t, service.storeHeal("sess-1", "not json"))
	assert.Nil(t, service.storeHeal("sess-1", `{"ok":false,"diagnosis":null}`))
}

func TestHandleHealApplyRejectsNonFixable(t *testing.T) {
	service := newHealService()
	view := service.storeHeal("sess-1", `{"ok":false,"diagnosis":{"category":"target_unreachable","summary":"不可达"}}`)
	require.NotNil(t, view)

	recorder := httptest.NewRecorder()
	service.HandleHeal(recorder, httptest.NewRequest(
		http.MethodPost, "/api/v1/assistant/heals/"+view.ID+"/apply", nil))
	assert.Equal(t, http.StatusBadRequest, recorder.Code)
	var body map[string]any
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &body))
	assert.Contains(t, body["error"], "没有可自动应用的补丁")
}

func TestHandleHealRollbackRestoresSnapshot(t *testing.T) {
	service := newHealService()
	content := `{"ok":false,"diagnosis":{"category":"variable_undefined","summary":"变量缺失",` +
		`"auto_fixable":true,"patched_config":"variables:\n  token: \"\"\n",` +
		`"snapshot_config":"host: https://api.example.com\n"}}`
	view := service.storeHeal("sess-1", content)
	require.NotNil(t, view)

	recorder := httptest.NewRecorder()
	service.HandleHeal(recorder, httptest.NewRequest(
		http.MethodPost, "/api/v1/assistant/heals/"+view.ID+"/rollback", nil))
	require.Equal(t, http.StatusOK, recorder.Code)
	var body struct {
		OK     bool     `json:"ok"`
		Config string   `json:"config"`
		Heal   HealView `json:"heal"`
	}
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &body))
	assert.True(t, body.OK)
	assert.Equal(t, "host: https://api.example.com\n", body.Config)
	assert.Equal(t, HealStatusRolledBack, body.Heal.Status)

	// 回滚后不能再次应用
	applyRecorder := httptest.NewRecorder()
	service.HandleHeal(applyRecorder, httptest.NewRequest(
		http.MethodPost, "/api/v1/assistant/heals/"+view.ID+"/apply", nil))
	assert.Equal(t, http.StatusBadRequest, applyRecorder.Code)
}

func TestHandleHealGetAndNotFound(t *testing.T) {
	service := newHealService()
	view := service.storeHeal("sess-1", `{"ok":false,"diagnosis":{"category":"unknown","summary":"未知"}}`)
	require.NotNil(t, view)

	getRecorder := httptest.NewRecorder()
	service.HandleHeal(getRecorder, httptest.NewRequest(
		http.MethodGet, "/api/v1/assistant/heals/"+view.ID, nil))
	require.Equal(t, http.StatusOK, getRecorder.Code)

	notFound := httptest.NewRecorder()
	service.HandleHeal(notFound, httptest.NewRequest(
		http.MethodGet, "/api/v1/assistant/heals/heal_missing", nil))
	assert.Equal(t, http.StatusNotFound, notFound.Code)

	badMethod := httptest.NewRecorder()
	service.HandleHeal(badMethod, httptest.NewRequest(
		http.MethodDelete, "/api/v1/assistant/heals/"+view.ID, nil))
	assert.Equal(t, http.StatusMethodNotAllowed, badMethod.Code)
}
