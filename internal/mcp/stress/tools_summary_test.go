/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\internal\mcp\stress\tools_summary_test.go
 * @Description: 测试 tools_summary.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package stress

import (
	"testing"
	"time"

	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/pkg/statistics"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestLoadConfigTextFormats 空文本报错；未指定格式时按首字符判断 JSON/YAML
func TestLoadConfigTextFormats(t *testing.T) {
	_, err := loadConfigText("  \n", "")
	assert.EqualError(t, err, "配置不能为空")

	cfg, err := loadConfigText(` {"url":"http://127.0.0.1:1/j","concurrency":3}`, "")
	require.NoError(t, err)
	assert.Equal(t, uint64(3), cfg.Concurrency)

	cfg, err = loadConfigText("url: http://127.0.0.1:1/y\nconcurrency: 4\n", "")
	require.NoError(t, err)
	assert.Equal(t, uint64(4), cfg.Concurrency)

	// 显式格式优先于自动判断
	_, err = loadConfigText("url: http://127.0.0.1:1/y\n", "json")
	assert.Error(t, err)
}

// TestSummarizeConfigNil nil 配置返回 nil
func TestSummarizeConfigNil(t *testing.T) {
	assert.Nil(t, summarizeConfig(nil))
}

// TestSummarizeConfigFields 接口、断言、提取器、变量排序与可选分区
func TestSummarizeConfigFields(t *testing.T) {
	cfg := &config.Config{
		Protocol:    "http",
		Concurrency: 5,
		Requests:    10,
		Duration:    30 * time.Second,
		Timeout:     2 * time.Second,
		URL:         "http://u",
		Host:        "http://h",
		Topic:       "tp",
		Command:     "GET k",
		Variables:   map[string]any{"b": 1, "a": 2},
		Thresholds:  map[string][]string{"http_req_duration": {"p(95)<300"}},
		APIs: []config.APIConfig{{
			Name: "login", Method: "POST", URL: "/login", DependsOn: []string{"init"},
			Verify: []config.VerifyConfig{
				{Type: "JSONPATH", JSONPath: "$.code", Operator: "=", Expect: 0},
				{Type: "STATUS_CODE", Expect: 200},
			},
			Extractors: []config.ExtractorConfig{
				{Name: "token", Type: "JSONPATH", JSONPath: "$.t"},
				{Name: "csrf", Type: "CSS", Selector: "input", Attribute: "value"},
				{Name: "sid", Type: "HEADER", Header: "X-Sid"},
			},
		}},
		CSVData:  &config.CSVDataConfig{Path: "u.csv", Variables: []string{"u"}},
		Notify:   &config.NotifyConfig{Kind: "wecom", On: "failure"},
		Advanced: &config.AdvancedConfig{TargetQPS: 50, RampUp: 10 * time.Second},
	}
	s := summarizeConfig(cfg)

	assert.Equal(t, "http", s["protocol"])
	assert.Equal(t, uint64(5), s["concurrency"])
	assert.Equal(t, uint64(10), s["requests"])
	assert.Equal(t, "30s", s["duration"])
	assert.Equal(t, "2s", s["timeout"])
	assert.Equal(t, []string{"a", "b"}, s["variables"])
	assert.Equal(t, cfg.Thresholds, s["thresholds"])
	assert.Equal(t, "http://u", s["url"])
	assert.Equal(t, "http://h", s["host"])
	assert.Equal(t, "tp", s["topic"])
	assert.Equal(t, "GET k", s["command"])
	assert.Equal(t, map[string]any{"path": "u.csv", "variables": []string{"u"}}, s["csv_data"])
	assert.Equal(t, map[string]any{"kind": "wecom", "on": "failure"}, s["notify"])
	advanced := s["advanced"].(map[string]any)
	assert.Equal(t, 50.0, advanced["target_qps"])
	assert.Equal(t, "10s", advanced["ramp_up"])

	apis := s["apis"].([]map[string]any)
	require.Len(t, apis, 1)
	assert.Equal(t, "login", apis[0]["name"])
	assert.Equal(t, []string{"init"}, apis[0]["depends_on"])
	assert.Equal(t, []map[string]any{
		{"type": "JSONPATH", "jsonpath": "$.code", "operator": "=", "expect": 0},
		{"type": "STATUS_CODE", "expect": 200},
	}, apis[0]["verify"])
	assert.Equal(t, []map[string]any{
		{"name": "token", "type": "JSONPATH", "jsonpath": "$.t"},
		{"name": "csrf", "type": "CSS", "selector": "input", "attribute": "value"},
		{"name": "sid", "type": "HEADER", "header": "X-Sid"},
	}, apis[0]["extractors"])
}

// TestSummarizeConfigOmitsEmpty 空白字段与空分区不写入
func TestSummarizeConfigOmitsEmpty(t *testing.T) {
	s := summarizeConfig(&config.Config{URL: "  ", Host: ""})
	for _, key := range []string{"url", "host", "topic", "command", "csv_data", "notify", "advanced"} {
		assert.NotContains(t, s, key)
	}
	assert.Equal(t, []map[string]any{}, s["apis"])
	assert.Equal(t, []string{}, s["variables"])
}

// TestSummarizeReport 延迟换算毫秒、错误取 Top、无 Goal 时由达标线推导
func TestSummarizeReport(t *testing.T) {
	report := &statistics.Report{
		TotalRequests: 10, SuccessRequests: 8, FailedRequests: 2, SkippedRequests: 1,
		SuccessRate: 80, QPS: 5.5,
		AvgLatency: 1234567 * time.Nanosecond, P99Latency: 20 * time.Millisecond,
		StatusCodes: map[int]uint64{200: 8, 500: 2},
		Errors:      map[string]uint64{"b": 1, "a": 1, "c": 3},
		Thresholds: []statistics.ThresholdResult{
			{Metric: "http_req_duration", Condition: "p(95)<10", Actual: 15, Passed: false},
		},
	}
	s := summarizeReport(report)
	assert.Equal(t, uint64(10), s["total_requests"])
	assert.Equal(t, uint64(1), s["skipped_requests"])
	assert.Equal(t, 1.23, s["avg_ms"])
	assert.Equal(t, 20.0, s["p99_ms"])
	assert.Equal(t, map[int]uint64{200: 8, 500: 2}, s["status_codes"])
	assert.Equal(t, []map[string]any{{"metric": "http_req_duration", "condition": "p(95)<10", "actual": 15.0, "passed": false}}, s["thresholds"])
	assert.Equal(t, false, s["goal_met"])
	assert.Equal(t, "unmet", s["goal"].(map[string]any)["status"])

	errs := s["errors"].([]map[string]any)
	require.Len(t, errs, 3)
	assert.Equal(t, map[string]any{"error": "c", "count": uint64(3)}, errs[0])
	assert.Equal(t, "a", errs[1]["error"], "次数相同按文本排序")

	// 报告自带 Goal 时直接使用
	report.Goal = &statistics.GoalResult{Status: statistics.GoalStatusMet, Summary: "自带"}
	s = summarizeReport(report)
	assert.Equal(t, true, s["goal_met"])
	assert.Equal(t, "自带", s["goal"].(map[string]any)["summary"])
}

// TestGoalView nil 视为 skipped；有目标项时带 criteria
func TestGoalView(t *testing.T) {
	assert.Equal(t, map[string]any{"status": "skipped", "summary": "未配置目标标准"}, goalView(nil))

	view := goalView(&statistics.GoalResult{Status: statistics.GoalStatusSkipped, Summary: "s"})
	assert.Equal(t, map[string]any{"status": "skipped", "summary": "s", "met": true}, view)

	view = goalView(&statistics.GoalResult{Status: statistics.GoalStatusUnmet, Summary: "u",
		Criteria: []statistics.ThresholdResult{{Metric: "qps", Condition: ">10", Actual: 5, Passed: false}}})
	assert.Equal(t, false, view["met"])
	assert.Equal(t, []map[string]any{{"metric": "qps", "condition": ">10", "actual": 5.0, "passed": false}}, view["criteria"])
}
