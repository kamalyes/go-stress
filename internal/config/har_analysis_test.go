/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 18:00:00
 * @FilePath: \go-stress\config\har_analysis_test.go
 * @Description: HAR 分析/装配（控制台向导后端）测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"encoding/json"
	"testing"

	"github.com/kamalyes/go-logger"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// harHeaders 把 map 转成 HAR 的 name/value 数组
func harHeaders(headers map[string]string) []map[string]any {
	out := make([]map[string]any, 0, len(headers))
	for name, value := range headers {
		out = append(out, map[string]any{"name": name, "value": value})
	}
	return out
}

// harEntryJSON 构造一条最小可用的 HAR 记录
func harEntryJSON(t *testing.T, method, url, reqBody string, status int, respHeaders map[string]string, respBody string) map[string]any {
	t.Helper()

	request := map[string]any{
		"method":  method,
		"url":     url,
		"headers": []any{},
	}
	if reqBody != "" {
		request["postData"] = map[string]any{"text": reqBody}
	}

	return map[string]any{
		"_resourceType": "xhr",
		"request":       request,
		"response": map[string]any{
			"status":  status,
			"headers": harHeaders(respHeaders),
			"content": map[string]any{"mimeType": "application/json", "text": respBody},
		},
	}
}

// harDocJSON 把记录组装成完整 HAR 文档
func harDocJSON(t *testing.T, entries ...map[string]any) []byte {
	t.Helper()
	data, err := json.Marshal(map[string]any{"log": map[string]any{"entries": entries}})
	require.NoError(t, err)
	return data
}

// TestAnalyzeHARReorder 录制顺序靠不住时，用户重排后步骤名与引用关系要跟着变
func TestAnalyzeHARReorder(t *testing.T) {
	data := harDocJSON(t,
		// 录制顺序：先用 token 查订单，再登录，最后查资料
		harEntryJSON(t, "GET", "https://api.example.com/orders?token=tok-abc123", "", 200, nil, "{}"),
		harEntryJSON(t, "POST", "https://api.example.com/login", `{"user":"a"}`, 200, nil, `{"token":"tok-abc123"}`),
		harEntryJSON(t, "GET", "https://api.example.com/profile", "", 200, nil, "{}"),
	)

	// 用户指定：登录第一步，订单第二步，资料第三步
	analysis, err := AnalyzeHAR(data, []int{1, 0, 2}, logger.NewEmptyLogger())
	require.NoError(t, err)
	require.Len(t, analysis.Steps, 3)

	assert.Equal(t, "step01_POST_login", analysis.Steps[0].Name)
	assert.Equal(t, "step02_GET_orders", analysis.Steps[1].Name)
	assert.Equal(t, "step03_GET_profile", analysis.Steps[2].Name)

	// token 只能被「排在它后面」的步骤引用
	require.Len(t, analysis.Variables, 1)
	candidate := analysis.Variables[0]
	assert.Equal(t, 1, candidate.StepIndex)
	assert.Equal(t, "token", candidate.Name)
	assert.Equal(t, "jsonpath", candidate.Source)
	assert.Equal(t, "$.token", candidate.JSONPath)
	require.Len(t, candidate.Occurrences, 1)
	assert.Equal(t, 2, candidate.Occurrences[0].StepIndex)
	assert.Equal(t, "url", candidate.Occurrences[0].Location)
}

// TestAnalyzeHAROrderWithoutDependencies 把来源步骤排到最后，就不该再有可注入变量
func TestAnalyzeHAROrderWithoutDependencies(t *testing.T) {
	data := harDocJSON(t,
		harEntryJSON(t, "GET", "https://api.example.com/orders?token=tok-abc123", "", 200, nil, "{}"),
		harEntryJSON(t, "POST", "https://api.example.com/login", "", 200, nil, `{"token":"tok-abc123"}`),
	)

	// 订单前置、登录后置：token 在「用它的步骤之后」才产生，无法注入
	analysis, err := AnalyzeHAR(data, []int{0, 1}, nil)
	require.NoError(t, err)
	assert.Empty(t, analysis.Variables)
}

// TestBuildHARConfig 按向导选择装配：步骤顺序、提取器、占位符、依赖链
func TestBuildHARConfig(t *testing.T) {
	data := harDocJSON(t,
		harEntryJSON(t, "GET", "https://api.example.com/orders?token=tok-abc123", "", 200, nil, "{}"),
		harEntryJSON(t, "POST", "https://api.example.com/login", "", 200, nil, `{"token":"tok-abc123"}`),
	)

	cfg, err := BuildHARConfig(data, []int{1, 0}, []HARVariableChoice{
		{
			StepIndex: 1,
			Name:      "auth_token",
			JSONPath:  "$.token",
			Occurrences: []HAROccurrenceChoice{
				{StepIndex: 2, Location: "url"},
			},
		},
	})
	require.NoError(t, err)
	require.Len(t, cfg.APIs, 2)

	login := cfg.APIs[0]
	assert.Equal(t, "step01_POST_login", login.Name)
	require.Len(t, login.Extractors, 1)
	assert.Equal(t, "auth_token", login.Extractors[0].Name)
	assert.Equal(t, "$.token", login.Extractors[0].JSONPath)

	orders := cfg.APIs[1]
	assert.Equal(t, "step02_GET_orders", orders.Name)
	assert.Equal(t, "https://api.example.com/orders?token={{.step01_POST_login.auth_token}}", orders.URL)
	assert.Equal(t, []string{"step01_POST_login"}, orders.DependsOn)
	require.Len(t, orders.Verify, 1)
	assert.Equal(t, 200, orders.Verify[0].Expect)
}

// TestBuildHARConfigOccurrenceRefersToOtherVar 注入位置可以改引用前面配置的其它提取器
func TestBuildHARConfigOccurrenceRefersToOtherVar(t *testing.T) {
	data := harDocJSON(t,
		harEntryJSON(t, "POST", "https://api.example.com/login", "", 200, nil, `{"token":"tok-abc123"}`),
		harEntryJSON(t, "GET", "https://api.example.com/session", "", 200, nil, `{"token":"sess-999"}`),
		harEntryJSON(t, "GET", "https://api.example.com/orders?a=tok-abc123&b=sess-999", "", 200, nil, "{}"),
	)

	cfg, err := BuildHARConfig(data, nil, []HARVariableChoice{
		{
			StepIndex: 1,
			Name:      "auth_token",
			JSONPath:  "$.token",
		},
		{
			StepIndex: 2,
			Name:      "session_token",
			JSONPath:  "$.token",
			// 第二处值虽然来自会话响应，但用户选择引用登录提取出的 token
			Occurrences: []HAROccurrenceChoice{
				{StepIndex: 3, Location: "url", RefStepIndex: 1, RefName: "auth_token"},
			},
		},
	})
	require.NoError(t, err)

	assert.Equal(t,
		"https://api.example.com/orders?a=tok-abc123&b={{.step01_POST_login.auth_token}}",
		cfg.APIs[2].URL)
}

// TestBuildHARConfigRejectsSameStepOccurrence 注入位置必须是来源步骤之后的步骤
func TestBuildHARConfigRejectsSameStepOccurrence(t *testing.T) {
	data := harDocJSON(t,
		harEntryJSON(t, "POST", "https://api.example.com/login", "", 200, nil, `{"token":"tok-abc123"}`),
	)

	_, err := BuildHARConfig(data, nil, []HARVariableChoice{
		{
			StepIndex: 1,
			Name:      "auth_token",
			JSONPath:  "$.token",
			Occurrences: []HAROccurrenceChoice{
				{StepIndex: 1, Location: "url"},
			},
		},
	})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "之后")
}

// TestBuildHARConfigRejectsBadInput 排序/变量不合法时要给出明确错误
func TestBuildHARConfigRejectsBadInput(t *testing.T) {
	data := harDocJSON(t,
		harEntryJSON(t, "POST", "https://api.example.com/login", "", 200, nil, `{"token":"tok-abc123"}`),
		harEntryJSON(t, "GET", "https://api.example.com/orders?token=tok-abc123", "", 200, nil, "{}"),
	)

	_, err := BuildHARConfig(data, []int{0, 0}, []HARVariableChoice{{StepIndex: 1, Name: "token", JSONPath: "$.token"}})
	require.Error(t, err, "重复的排序下标应报错")

	_, err = BuildHARConfig(data, nil, []HARVariableChoice{{StepIndex: 1, Name: "1token", JSONPath: "$.token"}})
	require.Error(t, err, "非法变量名应报错")

	_, err = BuildHARConfig(data, nil, []HARVariableChoice{{StepIndex: 1, Name: "token", JSONPath: "$.missing"}})
	require.Error(t, err, "找不到提取源应报错")
}
