/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 00:00:00
 * @FilePath: \go-stress\internal\assistant\automation_test.go
 * @Description: 定时任务：排期计算、参数校验、CRUD 落盘与失败记录
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/assistant/memory"
	"github.com/kamalyes/go-stress/internal/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestNextAutomationRunDailyAndInterval 每日按 HH:MM 对齐到下一次，间隔从当前时间往后推
func TestNextAutomationRunDailyAndInterval(t *testing.T) {
	loc := time.FixedZone("CST", 8*3600)
	from := time.Date(2026, 12, 25, 8, 30, 0, 0, loc)
	daily := automationItem{Freq: automationFreqDaily, Time: "09:00"}
	assert.Equal(t, time.Date(2026, 12, 25, 9, 0, 0, 0, loc), nextAutomationRun(daily, from))

	after := time.Date(2026, 12, 25, 10, 0, 0, 0, loc)
	assert.Equal(t, time.Date(2026, 12, 26, 9, 0, 0, 0, loc), nextAutomationRun(daily, after))

	interval := automationItem{Freq: automationFreqInterval, IntervalMinutes: 30}
	assert.Equal(t, from.Add(30*time.Minute), nextAutomationRun(interval, from))
}

// TestNormalizeAutomationInputValidation 参数校验：缺提示词、非法时间、过小间隔与非法通知地址都要拒绝
func TestNormalizeAutomationInputValidation(t *testing.T) {
	now := time.Date(2026, 12, 25, 3, 0, 0, 0, time.Local)

	_, err := normalizeAutomationInput(automationInput{Freq: "daily", Time: "09:00"}, nil, now)
	require.Error(t, err)

	_, err = normalizeAutomationInput(automationInput{Prompt: "每天跑一次基线", Freq: "daily", Time: "25:00"}, nil, now)
	require.Error(t, err)

	_, err = normalizeAutomationInput(automationInput{Prompt: "每天跑一次基线", Freq: "interval", IntervalMinutes: 1}, nil, now)
	require.Error(t, err)

	_, err = normalizeAutomationInput(automationInput{
		Prompt: "每天跑一次基线", Freq: "daily", Time: "09:00", NotifyURL: "ftp://notify.example.com",
	}, nil, now)
	require.Error(t, err)

	item, err := normalizeAutomationInput(automationInput{
		Prompt:     "每天检查一遍延迟基线\n并汇总异常",
		Freq:       "daily",
		Time:       "09:05",
		NotifyKind: "wecom",
		NotifyURL:  "https://qyapi.weixin.qq.com/cgi-bin/webhook/send?key=test",
	}, nil, now)
	require.NoError(t, err)
	assert.NotEmpty(t, item.ID)
	assert.Equal(t, "每天检查一遍延迟基线", item.Name)
	assert.Equal(t, "09:05", item.Time)
	assert.True(t, item.Enabled)
	assert.True(t, item.NextRunAt.Equal(time.Date(2026, 12, 25, 9, 5, 0, 0, time.Local)))

	// 关闭后不排期
	off := false
	disabled, err := normalizeAutomationInput(automationInput{
		ID: item.ID, Prompt: item.Prompt, Freq: "interval", IntervalMinutes: 60, Enabled: &off,
	}, &item, now)
	require.NoError(t, err)
	assert.False(t, disabled.Enabled)
	assert.Equal(t, item.ID, disabled.ID)
	assert.True(t, disabled.NextRunAt.IsZero())
}

// TestHandleAutomationsCRUD 创建、列表、开关、落盘重载与删除走完整 HTTP 接口
func TestHandleAutomationsCRUD(t *testing.T) {
	path := filepath.Join(t.TempDir(), "automations.json")
	svc := New(Settings{}, mcp.NewServer(logger.NewEmptyLogger(), "test"), logger.NewEmptyLogger())
	svc.automations = newAutomationStore(path)
	now := time.Date(2026, 12, 25, 3, 0, 0, 0, time.Local)
	svc.now = func() time.Time { return now }

	post := func(payload string) *httptest.ResponseRecorder {
		request := httptest.NewRequest(http.MethodPost, "/api/v1/assistant/automations", strings.NewReader(payload))
		recorder := httptest.NewRecorder()
		svc.HandleAutomations(recorder, request)
		return recorder
	}

	rec := post(`{"action":"create","name":"早间基线","prompt":"跑一次 10 并发基线并总结","freq":"daily","time":"09:00","notify_kind":"dingtalk","notify_url":"https://oapi.dingtalk.com/robot/send?access_token=test"}`)
	require.Equal(t, http.StatusOK, rec.Code)
	var created struct {
		Automation automationItem `json:"automation"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &created))
	require.NotEmpty(t, created.Automation.ID)
	assert.Equal(t, "早间基线", created.Automation.Name)
	// JSON 往返后时间会落到所在时区的 Location：用 Equal 比较时刻本身，避免 CI（UTC）与本地时区差异
	assert.True(t, created.Automation.NextRunAt.Equal(time.Date(2026, 12, 25, 9, 0, 0, 0, time.Local)),
		"下次触发时间应为 09:00，实际 %s", created.Automation.NextRunAt)

	// 非法保存返回 400
	rec = post(`{"action":"create","prompt":"","freq":"daily","time":"09:00"}`)
	assert.Equal(t, http.StatusBadRequest, rec.Code)

	// 列表
	request := httptest.NewRequest(http.MethodGet, "/api/v1/assistant/automations", nil)
	rec = httptest.NewRecorder()
	svc.HandleAutomations(rec, request)
	require.Equal(t, http.StatusOK, rec.Code)
	var list struct {
		Automations []automationItem `json:"automations"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &list))
	require.Len(t, list.Automations, 1)

	// 落盘可重载：新存储实例读到同一条任务
	reloaded := newAutomationStore(path)
	require.Len(t, reloaded.List(), 1)

	// 开关：关闭后不排期，再次开启重新计算
	rec = post(`{"action":"toggle","id":"` + created.Automation.ID + `"}`)
	require.Equal(t, http.StatusOK, rec.Code)
	var toggled struct {
		Automation automationItem `json:"automation"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &toggled))
	assert.False(t, toggled.Automation.Enabled)

	rec = post(`{"action":"toggle","id":"` + created.Automation.ID + `"}`)
	require.Equal(t, http.StatusOK, rec.Code)
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &toggled))
	assert.True(t, toggled.Automation.Enabled)
	assert.True(t, toggled.Automation.NextRunAt.After(now))

	// 删除
	rec = post(`{"action":"delete","id":"` + created.Automation.ID + `"}`)
	require.Equal(t, http.StatusOK, rec.Code)
	assert.Empty(t, newAutomationStore(path).List())
}

// TestExecuteAutomationRecordsErrorWhenModelMissing 未配置模型时执行失败也要落 LastRun 并顺延下次触发
func TestExecuteAutomationRecordsErrorWhenModelMissing(t *testing.T) {
	svc := New(Settings{}, mcp.NewServer(logger.NewEmptyLogger(), "test"), logger.NewEmptyLogger())
	svc.automations = newAutomationStore("")
	now := time.Date(2026, 12, 25, 3, 0, 0, 0, time.Local)
	svc.now = func() time.Time { return now }

	item, err := normalizeAutomationInput(automationInput{
		Prompt: "生成一份巡检摘要，看看今天延迟是否异常",
		Freq:   "daily",
		Time:   "09:00",
	}, nil, now)
	require.NoError(t, err)
	require.NoError(t, svc.automations.Upsert(item))

	svc.executeAutomation(item.ID, automationSourceScheduled)

	updated, ok := svc.automations.Get(item.ID)
	require.True(t, ok)
	require.NotNil(t, updated.LastRun)
	assert.Equal(t, "error", updated.LastRun.Status)
	assert.Contains(t, updated.LastRun.Error, "模型未配置")
	assert.True(t, updated.NextRunAt.After(now))
}

// TestAutoMemoryKindsAndDigest 自动沉淀支持经验/反思，并把工具成败与目标判定带给提炼模型
func TestAutoMemoryKindsAndDigest(t *testing.T) {
	assert.Equal(t, memory.KindExperience, normalizeKind(memory.Kind("experience")))
	assert.Equal(t, memory.KindReflection, normalizeKind(memory.Kind(" REFLECTION ")))
	assert.Equal(t, memory.KindFact, normalizeKind(memory.Kind("unknown")))

	input := buildAutoMemoryInput(AutoMemoryDigest{
		Question:    "压测 200 并发为什么超时",
		Answer:      "瓶颈在连接池，调大后通过",
		Steps:       4,
		ToolCalls:   3,
		ToolNames:   []string{"stress_report_analyze"},
		FailedTools: []string{"stress_run"},
		GoalStatus:  "unmet",
		GoalSummary: "P99 超过 800ms",
	})
	assert.Contains(t, input, "模型步数 4")
	assert.Contains(t, input, "调用成功: stress_report_analyze")
	assert.Contains(t, input, "调用失败: stress_run")
	assert.Contains(t, input, "目标判定: unmet（P99 超过 800ms）")

	items := parseAutoMemories("```json\n[{\"kind\":\"experience\",\"text\":\"200 并发前先确认连接池够不够\"},{\"kind\":\"reflection\",\"text\":\"P99 不达标时先看连接池再调并发\"}]\n```")
	require.Len(t, items, 2)
	assert.Equal(t, memory.KindExperience, items[0].Kind)
	assert.Equal(t, memory.KindReflection, items[1].Kind)
}
