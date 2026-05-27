/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\app\server\audit_api_test.go
 * @Description: 操作审计接口测试：动作归类、过滤与非法方法
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	coreaudit "github.com/kamalyes/go-stress/internal/core/audit"
	"github.com/kamalyes/go-stress/internal/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestAuditActionClassification(t *testing.T) {
	cases := map[string]string{
		"/api/v1/auth/login":                  "auth.login",
		"/api/v1/auth/logout":                 "auth.logout",
		"/api/v1/assistant/settings":          "config.change",
		"/api/v1/assistant/channels":          "config.change",
		"/api/v1/assistant/approval-policies": "config.change",
		"/api/v1/assistant/agents":            "config.change",
		"/api/v1/assistant/approvals/abc":     "approval.verdict",
		"/api/v1/cases":                       "case.change",
		"/api/v1/assistant/sessions/abc":      "case.change",
		"/api/v1/plans":                       "plan.change",
		"/api/v1/secrets":                     "secret.operation",
		"/api/v1/update":                      "update.operation",
		"/api/v1/something-else":              "POST /something-else",
	}
	for path, want := range cases {
		method := http.MethodPost
		if path == "/api/v1/something-else" {
			assert.Equal(t, want, auditAction(method, path))
			continue
		}
		assert.Equal(t, want, auditAction(method, path), path)
	}
}

func TestHandleAuditFiltersEntries(t *testing.T) {
	log := coreaudit.NewAuditLog(10)
	log.Add(model.AuditEntry{Action: "auth.login", Allowed: true})
	log.Add(model.AuditEntry{Action: "config.change", Allowed: true})
	log.Add(model.AuditEntry{Action: "auth.login", Allowed: false})
	hs := &consoleServer{audit: log}

	recorder := httptest.NewRecorder()
	hs.handleAudit(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/audit?action=auth&allowed=true", nil))
	require.Equal(t, http.StatusOK, recorder.Code)
	var body struct {
		Entries []model.AuditEntry `json:"entries"`
	}
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &body))
	require.Len(t, body.Entries, 1)
	assert.Equal(t, "auth.login", body.Entries[0].Action)

	allRecorder := httptest.NewRecorder()
	hs.handleAudit(allRecorder, httptest.NewRequest(http.MethodGet, "/api/v1/audit?limit=2", nil))
	require.Equal(t, http.StatusOK, allRecorder.Code)
	require.NoError(t, json.Unmarshal(allRecorder.Body.Bytes(), &body))
	assert.Len(t, body.Entries, 2)

	postRecorder := httptest.NewRecorder()
	hs.handleAudit(postRecorder, httptest.NewRequest(http.MethodPost, "/api/v1/audit", nil))
	assert.Equal(t, http.StatusMethodNotAllowed, postRecorder.Code)
}
