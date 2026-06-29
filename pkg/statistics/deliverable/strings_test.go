/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\pkg\statistics\deliverable\strings_test.go
 * @Description: 测试 deliverable_strings.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package deliverable

import (
	"fmt"
	"reflect"
	"regexp"
	"testing"
	"time"

	"github.com/kamalyes/go-stress/pkg/statistics"
	"github.com/kamalyes/go-stress/pkg/types"
	"github.com/stretchr/testify/assert"
)

// TestReportStringsAllFieldsFilled 每种语言的 reportStrings 字符串字段与映射都不为空
func TestReportStringsAllFieldsFilled(t *testing.T) {
	for _, lang := range []string{LangZhCN, LangZhTW, LangEn} {
		t.Run(lang, func(t *testing.T) {
			_, s := stringsFor(lang)
			v := reflect.ValueOf(s)
			typ := v.Type()
			for i := 0; i < typ.NumField(); i++ {
				field := typ.Field(i)
				value := v.Field(i)
				switch value.Kind() {
				case reflect.String:
					assert.NotEmpty(t, value.String(), "%s 缺少文案 %s", lang, field.Name)
				case reflect.Map:
					assert.NotZero(t, value.Len(), "%s 映射 %s 为空", lang, field.Name)
					for _, key := range value.MapKeys() {
						assert.NotEmpty(t, value.MapIndex(key).String(), "%s %s[%s] 为空", lang, field.Name, key.String())
					}
				default:
					t.Fatalf("未预期的字段类型 %s: %s", field.Name, value.Kind())
				}
			}
		})
	}
}

// TestReportStringsMapKeysComplete 枚举映射覆盖全部取值
func TestReportStringsMapKeysComplete(t *testing.T) {
	slowKeys := []statistics.SlowPhase{statistics.SlowPhaseQueue, statistics.SlowPhaseDNS, statistics.SlowPhaseConnect, statistics.SlowPhaseTLS, statistics.SlowPhaseSend, statistics.SlowPhaseWait, statistics.SlowPhaseReceive}
	errKeys := []statistics.ErrorTimelineKind{statistics.ErrorKindContinuous, statistics.ErrorKindStartup, statistics.ErrorKindLate, statistics.ErrorKindBurst, statistics.ErrorKindIntermittent}
	nodeKeys := []string{statistics.NodeIssueSlow, statistics.NodeIssueErrors, statistics.NodeIssueOverloaded, statistics.NodeIssueLight}
	for _, lang := range []string{LangZhCN, LangZhTW, LangEn} {
		_, s := stringsFor(lang)
		assert.Len(t, s.SlowPhases, len(slowKeys), lang)
		for _, k := range slowKeys {
			assert.Contains(t, s.SlowPhases, string(k), "%s SlowPhases 缺 %s", lang, k)
		}
		assert.Len(t, s.ErrKinds, len(errKeys), lang)
		for _, k := range errKeys {
			assert.Contains(t, s.ErrKinds, string(k), "%s ErrKinds 缺 %s", lang, k)
		}
		assert.Len(t, s.NodeIssues, len(nodeKeys), lang)
		for _, k := range nodeKeys {
			assert.Contains(t, s.NodeIssues, k, "%s NodeIssues 缺 %s", lang, k)
		}
	}
}

// simplifiedOnlyMarkers 简体专用写法：繁体与英文报告里都不应出现
var simplifiedOnlyMarkers = []string{
	"结论速览", "发现", "归因", "建议", "附录", "证据", "状态码", "耗时", "断言未通过",
	"协议", "并发", "跳过请求数", "生成时间", "生成工具", "目录", "个节点", "错误", "实际",
}

// cjkPattern 汉字与全角标点
var cjkPattern = regexp.MustCompile(`[\p{Han}\x{3000}-\x{303f}\x{ff00}-\x{ffef}]`)

// assertLocalizedText 繁体不含简体专用字样，英文不含任何汉字与全角标点
func assertLocalizedText(t *testing.T, lang, text string) {
	t.Helper()
	for _, marker := range simplifiedOnlyMarkers {
		assert.NotContains(t, text, marker, "%s 输出混入简体「%s」", lang, marker)
	}
	if lang == LangEn {
		assert.Empty(t, cjkPattern.FindAllString(text, 5), "英文输出混入中文字符")
	}
}

// localizedFixtureReport 覆盖结论速览、证据、附录、Apdex、容量、节点列表与修复建议的报告，数据本身只用 ASCII
func localizedFixtureReport() *statistics.Report {
	nodes := make([]string, 13)
	for i := range nodes {
		nodes[i] = fmt.Sprintf("n%d", i+1)
	}
	return &statistics.Report{
		RunID: "run-i18n", Protocol: "http", Concurrency: 8, SkippedRequests: 1,
		TotalRequests: 10, SuccessRequests: 7, FailedRequests: 3, SuccessRate: 70, QPS: 5,
		P95Latency: 100 * time.Millisecond, P99Latency: 200 * time.Millisecond, TotalTime: 2 * time.Second,
		StatusCodes: map[int]uint64{200: 7, 404: 1, 502: 2},
		Errors:      map[string]uint64{"read timeout": 3},
		Apdex:       &statistics.ApdexResult{TMs: 100, Score: 0.7, Satisfied: 7, Tolerating: 1, Frustrated: 2},
		Capacity:    &statistics.CapacityResult{PeakVU: 8, PeakQPS: 5, R2: 0.9},
		Goal: &statistics.GoalResult{Status: statistics.GoalStatusUnmet, Summary: "1/1 unmet",
			Criteria: []statistics.ThresholdResult{{Metric: "http_req_failed", Condition: "rate<0.01", Actual: 0.3}}},
		Execution: &statistics.ExecutionInfo{Mode: "master", WorkerCount: 8, NodeCount: 13, Nodes: nodes, Target: "http://h"},
		FailureSamples: []*types.RequestResult{{
			Method: "GET", URL: "http://h/x", StatusCode: 502, Duration: time.Second, TraceID: "t-1",
			ErrorMsg: "bad gateway", Curl: "curl http://h/x",
			Verifications: []types.VerificationResult{{Type: "JSONPATH", Message: "id mismatch"}},
		}},
	}
}

// TestReportStringsNoSimplifiedLeak 繁体文案不含简体专用写法，英文文案不含汉字与全角标点
func TestReportStringsNoSimplifiedLeak(t *testing.T) {
	for _, lang := range []string{LangZhTW, LangEn} {
		_, s := stringsFor(lang)
		v := reflect.ValueOf(s)
		for i := 0; i < v.NumField(); i++ {
			field := v.Type().Field(i).Name
			switch v.Field(i).Kind() {
			case reflect.String:
				t.Run(lang+"/"+field, func(t *testing.T) { assertLocalizedText(t, lang, v.Field(i).String()) })
			case reflect.Map:
				for _, key := range v.Field(i).MapKeys() {
					t.Run(lang+"/"+field+"/"+key.String(), func(t *testing.T) {
						assertLocalizedText(t, lang, v.Field(i).MapIndex(key).String())
					})
				}
			}
		}
	}
}
