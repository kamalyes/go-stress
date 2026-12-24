/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\assistant\usage_report_test.go
 * @Description: 用量与成本分析聚合、区间过滤与费用估算单测
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"
	"time"

	"github.com/kamalyes/go-stress/internal/assistant/modelcatalog"
	"github.com/kamalyes/go-stress/internal/assistant/session"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// loadDefaultCatalogForTest 只加载内置目录，忽略用户覆盖文件，保证价格断言稳定
func loadDefaultCatalogForTest(t *testing.T) *modelcatalog.Catalog {
	t.Helper()
	catalog, err := modelcatalog.Load(filepath.Join(t.TempDir(), "missing-models.json"))
	require.NoError(t, err)
	return catalog
}

func usageTestRecords(now time.Time) []session.UsageRecord {
	return []session.UsageRecord{
		{SessionID: "s1", SessionTitle: "压测归因", Model: "gpt-4.1", At: now,
			PromptTokens: 1000, CompletionTokens: 500, TotalTokens: 1500},
		{SessionID: "s1", SessionTitle: "压测归因", Model: "deepseek-chat", At: now.Add(-2 * time.Hour),
			PromptTokens: 2000, CompletionTokens: 1000, TotalTokens: 3000},
		{SessionID: "s2", SessionTitle: "本地调试", Model: "qwen2.5:7b", At: now.Add(-3 * 24 * time.Hour),
			PromptTokens: 400, CompletionTokens: 100, TotalTokens: 500},
		{SessionID: "s3", SessionTitle: "旧会话", Model: "unknown-model", At: now.Add(-40 * 24 * time.Hour),
			PromptTokens: 100, CompletionTokens: 100, TotalTokens: 200},
		{SessionID: "s2", SessionTitle: "本地调试", Model: "fast", At: now.Add(-10 * 24 * time.Hour),
			PromptTokens: 1000, CompletionTokens: 1000, TotalTokens: 2000},
	}
}

// TestNormalizeUsageQuery 默认值与非法参数
func TestNormalizeUsageQuery(t *testing.T) {
	query, err := normalizeUsageQuery(UsageQuery{})
	require.NoError(t, err)
	assert.Equal(t, UsageRangeAll, query.Range)
	assert.Equal(t, UsageGranularityDaily, query.Granularity)

	query, err = normalizeUsageQuery(UsageQuery{Range: " 7D ", Granularity: " Monthly "})
	require.NoError(t, err)
	assert.Equal(t, UsageRange7D, query.Range)
	assert.Equal(t, UsageGranularityMonthly, query.Granularity)

	_, err = normalizeUsageQuery(UsageQuery{Range: "2w"})
	assert.Error(t, err)
	_, err = normalizeUsageQuery(UsageQuery{Granularity: "hourly"})
	assert.Error(t, err)
}

// TestBuildUsageReportAll 全量统计：费用估算、未计价模型、供应商占比与日序列
func TestBuildUsageReportAll(t *testing.T) {
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.Local)
	catalog := loadDefaultCatalogForTest(t)
	report := buildUsageReport(usageTestRecords(now), catalog, UsageQuery{
		Range: UsageRangeAll, Granularity: UsageGranularityDaily,
	}, now)

	assert.Equal(t, UsageRangeAll, report.Range)
	assert.Equal(t, 3, report.Sessions)
	assert.Equal(t, 5, report.Turns)
	assert.Equal(t, 4500, report.PromptTokens)
	assert.Equal(t, 2700, report.CompletionTokens)
	assert.Equal(t, 7200, report.TotalTokens)
	assert.Equal(t, 4500, report.TodayTokens)
	assert.Equal(t, 7000, report.MonthTokens)
	assert.InDelta(t, 0.00964, report.TotalCostUSD, 1e-9)
	assert.InDelta(t, 0.00764, report.TodayCostUSD, 1e-9)
	assert.InDelta(t, 0.00964, report.MonthCostUSD, 1e-9)
	assert.Equal(t, 4, report.ActiveDays)
	assert.InDelta(t, 1800, report.TokensPerActiveDay, 0.01)
	assert.Equal(t, 6500, report.PricedTokens)
	assert.Equal(t, 700, report.UnpricedTokens)
	assert.InDelta(t, 90.28, report.CostQuality.ModelPriced, 0.01)
	assert.InDelta(t, 9.72, report.CostQuality.Unpriced, 0.01)

	require.Len(t, report.ByModel, 5)
	gpt := report.ByModel["gpt-4.1"]
	assert.Equal(t, "openai-compatible", gpt.Provider)
	assert.True(t, gpt.Priced)
	assert.Equal(t, 1500, gpt.TotalTokens)
	assert.InDelta(t, 0.006, gpt.CostUSD, 1e-9)
	assert.Equal(t, 1, gpt.Turns)

	deepseek := report.ByModel["deepseek-chat"]
	assert.Equal(t, "deepseek", deepseek.Provider)
	assert.InDelta(t, 0.00164, deepseek.CostUSD, 1e-9)

	local := report.ByModel["qwen2.5:7b"]
	assert.Equal(t, "ollama", local.Provider)
	assert.False(t, local.Priced)
	assert.Zero(t, local.CostUSD)

	unknown := report.ByModel["unknown-model"]
	assert.Equal(t, unknownProviderID, unknown.Provider)
	assert.False(t, unknown.Priced)

	// 别名 fast 解析到 gpt-4.1-mini，仍按实际记录的模型名分组
	alias := report.ByModel["fast"]
	assert.Equal(t, "openai-compatible", alias.Provider)
	assert.True(t, alias.Priced)
	assert.InDelta(t, 0.002, alias.CostUSD, 1e-9)

	require.Len(t, report.ByProvider, 4)
	assert.Equal(t, "openai-compatible", report.ByProvider[0].Provider)
	assert.Equal(t, 3500, report.ByProvider[0].Tokens)
	assert.InDelta(t, 48.61, report.ByProvider[0].Share, 0.01)
	assert.Equal(t, "deepseek", report.ByProvider[1].Provider)
	assert.Equal(t, 3000, report.ByProvider[1].Tokens)
	assert.Equal(t, "ollama", report.ByProvider[2].Provider)
	assert.Equal(t, "Ollama 本地", report.ByProvider[2].Name)
	assert.Equal(t, unknownProviderID, report.ByProvider[3].Provider)

	require.Len(t, report.TimeSeries, 4)
	assert.Equal(t, now.Format("2006-01-02"), report.TimeSeries[3].Date)
	assert.Equal(t, 4500, report.TimeSeries[3].TotalTokens)
	assert.InDelta(t, 0.00764, report.TimeSeries[3].CostUSD, 1e-9)
	for index := 1; index < len(report.TimeSeries); index++ {
		assert.Less(t, report.TimeSeries[index-1].Date, report.TimeSeries[index].Date)
	}

	require.Len(t, report.TopSessions, 3)
	assert.Equal(t, "s1", report.TopSessions[0].ID)
	assert.Equal(t, 4500, report.TopSessions[0].TotalTokens)
	assert.InDelta(t, 0.00764, report.TopSessions[0].CostUSD, 1e-9)
	assert.Equal(t, 2, report.TopSessions[0].Turns)
}

// TestBuildUsageReportRangeFilters 区间只影响汇总与明细，今日/本月口径保持全局
func TestBuildUsageReportRangeFilters(t *testing.T) {
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.Local)
	catalog := loadDefaultCatalogForTest(t)
	records := usageTestRecords(now)

	sevenDays := buildUsageReport(records, catalog, UsageQuery{
		Range: UsageRange7D, Granularity: UsageGranularityDaily,
	}, now)
	assert.Equal(t, 2, sevenDays.Sessions)
	assert.Equal(t, 3, sevenDays.Turns)
	assert.Equal(t, 5000, sevenDays.TotalTokens)
	assert.InDelta(t, 0.00764, sevenDays.TotalCostUSD, 1e-9)
	assert.Equal(t, 2, sevenDays.ActiveDays)
	assert.Equal(t, 4500, sevenDays.TodayTokens)
	assert.Equal(t, 7000, sevenDays.MonthTokens)

	today := buildUsageReport(records, catalog, UsageQuery{
		Range: UsageRangeToday, Granularity: UsageGranularityDaily,
	}, now)
	assert.Equal(t, 1, today.Sessions)
	assert.Equal(t, 2, today.Turns)
	assert.Equal(t, 4500, today.TotalTokens)
	assert.InDelta(t, 0.00764, today.TotalCostUSD, 1e-9)
	assert.Len(t, today.TimeSeries, 1)

	month := buildUsageReport(records, catalog, UsageQuery{
		Range: UsageRangeMonth, Granularity: UsageGranularityMonthly,
	}, now)
	assert.Equal(t, 2, month.Sessions)
	assert.Equal(t, 4, month.Turns)
	assert.Equal(t, 7000, month.TotalTokens)
	require.Len(t, month.TimeSeries, 1)
	assert.Equal(t, "2026-12", month.TimeSeries[0].Date)

	monthlyAll := buildUsageReport(records, catalog, UsageQuery{
		Range: UsageRangeAll, Granularity: UsageGranularityMonthly,
	}, now)
	require.Len(t, monthlyAll.TimeSeries, 2)
	assert.Equal(t, "2026-11", monthlyAll.TimeSeries[0].Date)
	assert.Equal(t, 200, monthlyAll.TimeSeries[0].TotalTokens)
	assert.Equal(t, "2026-12", monthlyAll.TimeSeries[1].Date)
	assert.Equal(t, 7000, monthlyAll.TimeSeries[1].TotalTokens)
}

// TestBuildUsageReportYearAndDailyModels 年度区间包含 365 天内记录，并按日拆分模型 token
func TestBuildUsageReportYearAndDailyModels(t *testing.T) {
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.Local)
	catalog := loadDefaultCatalogForTest(t)
	records := []session.UsageRecord{
		{SessionID: "s1", SessionTitle: "近期", Model: "gpt-4.1", At: now,
			PromptTokens: 600, CompletionTokens: 400, TotalTokens: 1000},
		{SessionID: "s1", SessionTitle: "近期", Model: "deepseek-chat", At: now.Add(-1 * time.Hour),
			PromptTokens: 500, CompletionTokens: 500, TotalTokens: 1000},
		{SessionID: "s2", SessionTitle: "更早", Model: "gpt-4.1", At: now.Add(-400 * 24 * time.Hour),
			PromptTokens: 100, CompletionTokens: 100, TotalTokens: 200},
	}

	query, err := normalizeUsageQuery(UsageQuery{Range: UsageRangeYear})
	require.NoError(t, err)
	assert.Equal(t, UsageRangeYear, query.Range)

	year := buildUsageReport(records, catalog, query, now)
	assert.Equal(t, 1, year.Sessions)
	assert.Equal(t, 2, year.Turns)
	assert.Equal(t, 2000, year.TotalTokens)
	require.Len(t, year.TimeSeries, 1)
	assert.Equal(t, now.Format("2006-01-02"), year.TimeSeries[0].Date)
	assert.Equal(t, map[string]int{"gpt-4.1": 1000, "deepseek-chat": 1000}, year.TimeSeries[0].Models)

	// 按月聚合不填 models：避免前端把月度桶当成每日序列画热力图
	monthly := buildUsageReport(records, catalog, UsageQuery{
		Range: UsageRangeYear, Granularity: UsageGranularityMonthly,
	}, now)
	require.NotEmpty(t, monthly.TimeSeries)
	assert.Nil(t, monthly.TimeSeries[0].Models)

	// all 区间仍覆盖 365 天之外的旧记录
	all := buildUsageReport(records, catalog, UsageQuery{
		Range: UsageRangeAll, Granularity: UsageGranularityDaily,
	}, now)
	assert.Equal(t, 3, all.Turns)
	assert.Equal(t, 2200, all.TotalTokens)
}

// TestBuildUsageReportEmptyAndNilCatalog 空数据与目录缺失时不产生 NaN
func TestBuildUsageReportEmptyAndNilCatalog(t *testing.T) {
	now := time.Date(2026, 12, 19, 12, 0, 0, 0, time.Local)
	empty := buildUsageReport(nil, nil, UsageQuery{
		Range: UsageRangeAll, Granularity: UsageGranularityDaily,
	}, now)
	assert.Zero(t, empty.TotalTokens)
	assert.Zero(t, empty.TotalCostUSD)
	assert.Zero(t, empty.CostQuality.ModelPriced)
	assert.Empty(t, empty.TimeSeries)

	records := []session.UsageRecord{{
		SessionID: "s1", SessionTitle: "无目录", Model: "gpt-4.1", At: now,
		PromptTokens: 100, CompletionTokens: 50, TotalTokens: 150,
	}}
	report := buildUsageReport(records, nil, UsageQuery{
		Range: UsageRangeAll, Granularity: UsageGranularityDaily,
	}, now)
	assert.Zero(t, report.TotalCostUSD)
	assert.Equal(t, 150, report.UnpricedTokens)
	assert.Equal(t, 0.0, report.CostQuality.ModelPriced)
	assert.Equal(t, 100.0, report.CostQuality.Unpriced)
	require.Len(t, report.ByProvider, 1)
	assert.Equal(t, unknownProviderID, report.ByProvider[0].Provider)
}

// TestHandleUsage 接口返回报告并校验区间参数
func TestHandleUsage(t *testing.T) {
	t.Setenv("GO_STRESS_MODEL_CATALOG", filepath.Join(t.TempDir(), "missing-models.json"))
	store := session.NewStore(t.TempDir())
	sess, err := store.Create("用量接口")
	require.NoError(t, err)
	now := time.Now()
	_, err = store.Append(sess.ID, session.Turn{
		Role: "assistant", Content: "a", At: now, Model: "gpt-4.1",
		Usage: &session.Usage{PromptTokens: 1000, CompletionTokens: 500, TotalTokens: 1500},
	})
	require.NoError(t, err)

	service := New(Settings{}, nil, nil)
	service.sessions = store

	recorder := httptest.NewRecorder()
	service.HandleUsage(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/assistant/usage?range=7d", nil))
	require.Equal(t, http.StatusOK, recorder.Code)
	var body struct {
		Usage UsageReport `json:"usage"`
	}
	require.NoError(t, json.Unmarshal(recorder.Body.Bytes(), &body))
	assert.Equal(t, UsageRange7D, body.Usage.Range)
	assert.Equal(t, UsageGranularityDaily, body.Usage.Granularity)
	assert.Equal(t, 1500, body.Usage.TotalTokens)
	assert.InDelta(t, 0.006, body.Usage.TotalCostUSD, 1e-9)

	badRecorder := httptest.NewRecorder()
	service.HandleUsage(badRecorder, httptest.NewRequest(http.MethodGet, "/api/v1/assistant/usage?range=2w", nil))
	assert.Equal(t, http.StatusBadRequest, badRecorder.Code)

	methodRecorder := httptest.NewRecorder()
	service.HandleUsage(methodRecorder, httptest.NewRequest(http.MethodPost, "/api/v1/assistant/usage", nil))
	assert.Equal(t, http.StatusMethodNotAllowed, methodRecorder.Code)
}
