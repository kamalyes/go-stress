/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\internal\core\testcase\cases_preview_test.go
 * @Description: 测试 cases_preview.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package testcase

import (
	"testing"

	consolepb "github.com/kamalyes/go-stress/apis/console"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/internal/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const richPreviewConfig = `protocol: http
host: https://example.com
concurrency: 1
requests: 1
variables:
  zeta: 1
  alpha: a
thresholds:
  http_req_duration:
    - p(95)<500
verify:
  type: status_code
  expect: 200
script:
  engine: js
  request: "ctx.set('a', 1)"
environments:
  prod:
    host: https://prod.example.com
  dev:
    host: https://dev.example.com
apis:
  - name: login
    path: /login
    method: POST
    body: '{"u":"a"}'
    once: true
    think_time:
      type: constant
      delay: 1500ms
    extractors:
      - name: token
        type: JSONPATH
        jsonpath: $.token
        default: none
  - name: query
    path: /query
    method: GET
    depends_on: [login]
    condition: "{{.token}}"
    weight: 2
    repeat: 3
    verify:
      - type: jsonpath
        jsonpath: $.code
        operator: eq
        expect: 0
        description: 业务码
`

// TestStorePreviewRich 预览带出接口编排、公共断言回落、脚本、变量、达标线与环境
func TestStorePreviewRich(t *testing.T) {
	store := newTestStore(t)
	c, err := store.createCase(&consolepb.CreateCaseRequest{Name: "丰富", Content: richPreviewConfig})
	require.NoError(t, err)

	preview, err := store.Preview(c.ID)
	require.NoError(t, err)
	require.True(t, preview.Validation.OK, preview.Validation.Error)
	assert.Equal(t, "丰富", preview.Name)
	require.Len(t, preview.APIs, 2)

	login := preview.APIs[0]
	assert.Equal(t, "login", login.Name)
	assert.True(t, login.Once)
	assert.Equal(t, int64(1500), login.ThinkTimeMS)
	assert.Equal(t, []model.CasePreviewVerify{{Type: "STATUS_CODE", Expect: "200"}}, login.Verify, "未写 verify 时回落公共断言")
	require.Len(t, login.Extractors, 1)
	assert.Equal(t, model.CasePreviewExtractor{Name: "token", Type: "JSONPATH", JSONPath: "$.token", Default: "none"}, login.Extractors[0])
	assert.Nil(t, login.Processors)

	query := preview.APIs[1]
	assert.Equal(t, []string{"login"}, query.DependsOn)
	assert.Equal(t, "{{.token}}", query.Condition)
	assert.Equal(t, 2, query.Weight)
	assert.Equal(t, 3, query.Repeat)
	assert.Equal(t, []model.CasePreviewVerify{{Type: "JSONPATH", JSONPath: "$.code", Operator: "eq", Expect: "0", Description: "业务码"}}, query.Verify)

	assert.True(t, preview.HasScript)
	assert.Equal(t, "js", preview.ScriptEngine)
	assert.Equal(t, "ctx.set('a', 1)", preview.ScriptRequest)
	assert.Equal(t, []string{"alpha", "zeta"}, preview.Variables)
	assert.Equal(t, map[string][]string{"http_req_duration": {"p(95)<500"}}, preview.Thresholds)
	assert.Equal(t, []string{"dev", "prod"}, preview.Environments)
	assert.Equal(t, 1, preview.RevisionCount)
}

// TestStorePreviewLoadFailure 解析失败只返回预检结果，不报错
func TestStorePreviewLoadFailure(t *testing.T) {
	store := newTestStore(t)
	c, err := store.createCase(&consolepb.CreateCaseRequest{Name: "坏脚本", Content: testCaseConfig})
	require.NoError(t, err)

	preview, err := store.Preview(c.ID)
	require.NoError(t, err)
	assert.False(t, preview.Validation.OK)
	assert.NotEmpty(t, preview.Validation.Error)
	assert.Empty(t, preview.APIs)
	assert.Equal(t, "坏脚本", preview.Name)

	_, err = store.Preview("missing")
	assert.Error(t, err)
}

// TestFormatAssertValue 数字去掉多余小数，对象数组转 JSON
func TestFormatAssertValue(t *testing.T) {
	cases := []struct {
		in   any
		want string
	}{
		{nil, ""},
		{"ok", "ok"},
		{float64(200), "200"},
		{1.5, "1.5"},
		{7, "7"},
		{int64(-3), "-3"},
		{true, "true"},
		{map[string]any{"a": 1}, `{"a":1}`},
		{[]any{1, "x"}, `[1,"x"]`},
		{make(chan int), ""},
	}
	for _, tc := range cases {
		got := FormatAssertValue(tc.in)
		if tc.want == "" && tc.in != nil {
			assert.NotEmpty(t, got, "无法 JSON 化时退回 %%v")
			continue
		}
		assert.Equal(t, tc.want, got)
	}
}

// TestFirstNonEmpty 返回第一个非空白值且保留原样
func TestFirstNonEmpty(t *testing.T) {
	assert.Equal(t, " b ", FirstNonEmpty("", "  ", " b ", "c"))
	assert.Equal(t, "", FirstNonEmpty())
	assert.Equal(t, "", FirstNonEmpty(" ", "\t"))
}

// TestPreviewVerifyRules 断言规则压成摘要
func TestPreviewVerifyRules(t *testing.T) {
	assert.Nil(t, previewVerifyRules(nil))
	got := previewVerifyRules([]config.VerifyConfig{{Type: config.VerifyTypeStatusCode, Expect: float64(201), ContinueOnFailure: true}})
	assert.Equal(t, []model.CasePreviewVerify{{Type: string(config.VerifyTypeStatusCode), Expect: "201", ContinueOnFailure: true}}, got)
}

// TestPreviewProcessors 顶层在前、接口级在后，语句取第一个非空字段
func TestPreviewProcessors(t *testing.T) {
	assert.Nil(t, previewProcessors(nil, &config.APIConfig{}))
	assert.Nil(t, previewProcessors(&config.Config{}, nil))
	assert.Nil(t, previewProcessors(&config.Config{}, &config.APIConfig{}))

	cfg := &config.Config{PreProcessors: []config.ProcessorConfig{{Name: "global", Type: "sql", Query: "select 1"}}}
	api := &config.APIConfig{
		PreProcessors:  []config.ProcessorConfig{{Name: "local", Type: "redis", Command: "GET k", OnError: "ignore"}},
		PostProcessors: []config.ProcessorConfig{{Name: "emit", Type: "kafka", Topic: "audit", Output: "out"}},
	}
	got := previewProcessors(cfg, api)
	require.NotNil(t, got)
	assert.Equal(t, []model.CasePreviewProcessor{
		{Name: "global", Type: "sql", Statement: "select 1"},
		{Name: "local", Type: "redis", OnError: "ignore", Statement: "GET k"},
	}, got.Pre)
	assert.Equal(t, []model.CasePreviewProcessor{{Name: "emit", Type: "kafka", Output: "out", Statement: "audit"}}, got.Post)
	assert.Len(t, cfg.PreProcessors, 1, "不改动入参")
}

// TestSummarizeProcessors 空列表返回 nil
func TestSummarizeProcessors(t *testing.T) {
	assert.Nil(t, summarizeProcessors(nil))
	assert.Equal(t, []model.CasePreviewProcessor{{Name: "n"}}, summarizeProcessors([]config.ProcessorConfig{{Name: "n"}}))
}

// TestPreviewExtractors 提取器摘要字段
func TestPreviewExtractors(t *testing.T) {
	assert.Nil(t, previewExtractors(nil))
	got := previewExtractors([]config.ExtractorConfig{{Name: "id", Type: "REGEX", Source: "request", Regex: `(\d+)`, Header: "X", Default: "0", JSONPath: "$.a"}})
	assert.Equal(t, []model.CasePreviewExtractor{{Name: "id", Type: "REGEX", Source: "request", Regex: `(\d+)`, Header: "X", Default: "0", JSONPath: "$.a"}}, got)
}

// TestFilterAPIsByName 保留目标接口及其依赖链，保持原顺序
func TestFilterAPIsByName(t *testing.T) {
	cfg := &config.Config{APIs: []config.APIConfig{
		{Name: "login"},
		{Name: "profile", DependsOn: []string{"login"}},
		{Name: "order", DependsOn: []string{"profile", "ghost"}},
		{Name: "other"},
		{Name: "cycle_a", DependsOn: []string{"cycle_b"}},
		{Name: "cycle_b", DependsOn: []string{"cycle_a"}},
	}}
	require.NoError(t, FilterAPIsByName(cfg, "order"))
	var names []string
	for _, api := range cfg.APIs {
		names = append(names, api.Name)
	}
	assert.Equal(t, []string{"login", "profile", "order"}, names)

	cyc := &config.Config{APIs: []config.APIConfig{{Name: "a", DependsOn: []string{"b"}}, {Name: "b", DependsOn: []string{"a"}}, {Name: "c"}}}
	require.NoError(t, FilterAPIsByName(cyc, "a"), "环形依赖不死循环")
	assert.Len(t, cyc.APIs, 2)

	assert.ErrorContains(t, FilterAPIsByName(&config.Config{}, "x"), "没有 apis 段")
	assert.ErrorContains(t, FilterAPIsByName(&config.Config{APIs: []config.APIConfig{{Name: "a"}}}, "x"), "没有名为 x 的接口")
}
