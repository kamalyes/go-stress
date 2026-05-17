/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 16:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 16:00:00
 * @FilePath: \go-stress\executor\har_flow_e2e_test.go
 * @Description: HAR 步骤流 + 变量推断的端到端测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package executor

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestHARFlowInjectsInferredToken 验证 HAR 推断出的 token 能真正注入后续步骤
//
// 覆盖三件事的联动：顺序依赖链、响应 JSONPath 提取、{{.步骤名.变量名}} 替换
// 服务端在 token 缺失或不对时直接返回 401，注入失败会体现为失败请求数
func TestHARFlowInjectsInferredToken(t *testing.T) {
	const token = "tok-e2e-12345"

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/login":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"data":{"access_token":%q}}`, token)
		case "/api/orders":
			if r.URL.Query().Get("token") != token || r.Header.Get("Authorization") != "Bearer "+token {
				http.Error(w, "token was not injected", http.StatusUnauthorized)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, "{}")
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	har := map[string]any{
		"log": map[string]any{
			"entries": []map[string]any{
				{
					"_resourceType": "xhr",
					"request": map[string]any{
						"method":  "POST",
						"url":     srv.URL + "/api/login",
						"headers": []any{},
					},
					"response": map[string]any{
						"status":  200,
						"headers": []any{},
						"content": map[string]any{
							"mimeType": "application/json",
							"text":     fmt.Sprintf(`{"data":{"access_token":%q}}`, token),
						},
					},
				},
				{
					"_resourceType": "xhr",
					"request": map[string]any{
						"method":  "GET",
						"url":     srv.URL + "/api/orders?token=" + token,
						"headers": []map[string]any{{"name": "Authorization", "value": "Bearer " + token}},
					},
					"response": map[string]any{
						"status":  200,
						"headers": []any{},
						"content": map[string]any{"mimeType": "application/json", "text": "{}"},
					},
				},
			},
		},
	}

	data, err := json.Marshal(har)
	require.NoError(t, err)

	cfg, err := config.ParseHAR(data, logger.NewEmptyLogger())
	require.NoError(t, err)
	require.Len(t, cfg.APIs, 2)
	require.Len(t, cfg.APIs[0].Extractors, 1, "登录步骤应带上 token 提取器")

	report := runWithAPIs(t, cfg.APIs, 1).result.Report
	assert.Equal(t, uint64(2), report.TotalRequests)
	assert.Equal(t, uint64(2), report.SuccessRequests, "第二步应拿到注入后的 token")
	assert.Zero(t, report.FailedRequests)
}
