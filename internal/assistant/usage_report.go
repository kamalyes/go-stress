/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\assistant\usage_report.go
 * @Description: 用量与成本分析：按时间区间、模型与供应商聚合 token 与估算费用
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/kamalyes/go-stress/internal/assistant/modelcatalog"
	"github.com/kamalyes/go-stress/internal/assistant/session"
)

// 用量统计的时间区间与聚合粒度取值
//
// [EN] Time range and granularity values for usage analytics.
const (
	UsageRangeToday         = "today"
	UsageRange7D            = "7d"
	UsageRange30D           = "30d"
	UsageRange90D           = "90d"
	UsageRangeYear          = "year"
	UsageRangeMonth         = "month"
	UsageRangeAll           = "all"
	UsageGranularityDaily   = "daily"
	UsageGranularityMonthly = "monthly"
)

// unknownProviderID 目录里查不到模型时的供应商占位
//
// [EN] Provider placeholder when the model is absent from the catalog.
const unknownProviderID = "unknown"

// UsageQuery 用量分析的查询参数
//
// [EN] Query parameters for usage analytics.
type UsageQuery struct {
	Range       string
	Granularity string
}

// UsageCostQuality 费用可估算程度的 token 占比（百分比）
//
// [EN] Percentage of tokens whose cost is priced vs unpriced.
type UsageCostQuality struct {
	ModelPriced float64 `json:"model_priced"`
	Unpriced    float64 `json:"unpriced"`
}

// UsageModelBreakdown 单个模型的 token 与估算费用
//
// 保留 prompt_tokens / completion_tokens / total_tokens 字段，与旧版 by_model 口径兼容
//
// [EN] Token usage and estimated cost of one model; keeps legacy token field names.
type UsageModelBreakdown struct {
	Provider         string  `json:"provider,omitempty"`
	PromptTokens     int     `json:"prompt_tokens"`
	CompletionTokens int     `json:"completion_tokens"`
	TotalTokens      int     `json:"total_tokens"`
	CostUSD          float64 `json:"cost_usd"`
	Priced           bool    `json:"priced"`
	Turns            int     `json:"turns"`
}

// UsageProviderBreakdown 单个供应商的 token、费用与占比
//
// [EN] Token usage, cost and share of one provider.
type UsageProviderBreakdown struct {
	Provider string  `json:"provider"`
	Name     string  `json:"name"`
	Tokens   int     `json:"tokens"`
	CostUSD  float64 `json:"cost_usd"`
	Share    float64 `json:"share"`
	Turns    int     `json:"turns"`
}

// UsageTimePoint 一个时间桶（天或月）的 token 与费用
//
// Models 记录该桶内各模型的 token，供前端画按模型堆叠的趋势柱；
// 按月聚合时不填，避免把月度数据误当每日序列画
//
// [EN] Token usage and cost of one day or month bucket. Models holds per-model
// [EN] tokens for stacked daily bars; omitted for monthly buckets.
type UsageTimePoint struct {
	Date             string         `json:"date"`
	PromptTokens     int            `json:"prompt_tokens"`
	CompletionTokens int            `json:"completion_tokens"`
	TotalTokens      int            `json:"total_tokens"`
	CostUSD          float64        `json:"cost_usd"`
	Models           map[string]int `json:"models,omitempty"`
}

// UsageSessionCost 单个会话的 token 与费用
//
// [EN] Token usage and cost of one session.
type UsageSessionCost struct {
	ID          string  `json:"id"`
	Title       string  `json:"title"`
	TotalTokens int     `json:"total_tokens"`
	Turns       int     `json:"turns"`
	CostUSD     float64 `json:"cost_usd"`
}

// UsageReport 用量与成本分析报告
//
// 汇总与明细只统计所选时间区间；TodayTokens / MonthTokens / TodayCostUSD / MonthCostUSD
// 始终按全局的今日与本月计算，用于预算提示，不随区间变化
//
// [EN] Usage and cost report. Summary and breakdowns cover the selected range only;
// [EN] Today*/Month* always reflect the global today/month for budget hints.
type UsageReport struct {
	Range              string                         `json:"range"`
	Granularity        string                         `json:"granularity"`
	Sessions           int                            `json:"sessions"`
	Turns              int                            `json:"turns"`
	PromptTokens       int                            `json:"prompt_tokens"`
	CompletionTokens   int                            `json:"completion_tokens"`
	TotalTokens        int                            `json:"total_tokens"`
	TodayTokens        int                            `json:"today_tokens"`
	MonthTokens        int                            `json:"month_tokens"`
	TotalCostUSD       float64                        `json:"total_cost_usd"`
	TodayCostUSD       float64                        `json:"today_cost_usd"`
	MonthCostUSD       float64                        `json:"month_cost_usd"`
	ActiveDays         int                            `json:"active_days"`
	TokensPerActiveDay float64                        `json:"tokens_per_active_day"`
	PricedTokens       int                            `json:"priced_tokens"`
	UnpricedTokens     int                            `json:"unpriced_tokens"`
	CostQuality        UsageCostQuality               `json:"cost_quality"`
	ByModel            map[string]UsageModelBreakdown `json:"by_model,omitempty"`
	ByProvider         []UsageProviderBreakdown       `json:"by_provider,omitempty"`
	TimeSeries         []UsageTimePoint               `json:"time_series,omitempty"`
	TopSessions        []UsageSessionCost             `json:"top_sessions,omitempty"`
}

// normalizeUsageQuery 归一化并校验查询参数
//
// [EN] Normalizes and validates usage query parameters.
func normalizeUsageQuery(query UsageQuery) (UsageQuery, error) {
	normalized := UsageQuery{
		Range:       strings.ToLower(strings.TrimSpace(query.Range)),
		Granularity: strings.ToLower(strings.TrimSpace(query.Granularity)),
	}
	if normalized.Range == "" {
		normalized.Range = UsageRangeAll
	}
	switch normalized.Range {
	case UsageRangeToday, UsageRange7D, UsageRange30D, UsageRange90D, UsageRangeYear, UsageRangeMonth, UsageRangeAll:
	default:
		return UsageQuery{}, fmt.Errorf("不支持的时间区间 %q，可选 today / 7d / 30d / 90d / year / month / all", query.Range)
	}
	if normalized.Granularity == "" {
		normalized.Granularity = UsageGranularityDaily
	}
	switch normalized.Granularity {
	case UsageGranularityDaily, UsageGranularityMonthly:
	default:
		return UsageQuery{}, fmt.Errorf("不支持的聚合粒度 %q，可选 daily / monthly", query.Granularity)
	}
	return normalized, nil
}

// usageRangeStart 计算时间区间起点；all 返回零值表示不过滤
//
// [EN] Computes the range start; all returns the zero time meaning no filtering.
func usageRangeStart(rangeKey string, now time.Time) time.Time {
	location := now.Location()
	switch rangeKey {
	case UsageRangeToday:
		return time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, location)
	case UsageRange7D:
		return now.Add(-7 * 24 * time.Hour)
	case UsageRange30D:
		return now.Add(-30 * 24 * time.Hour)
	case UsageRange90D:
		return now.Add(-90 * 24 * time.Hour)
	case UsageRangeYear:
		return now.Add(-365 * 24 * time.Hour)
	case UsageRangeMonth:
		return time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, location)
	default:
		return time.Time{}
	}
}

// usagePrice 单个模型的计价信息
//
// [EN] Pricing info resolved for one model.
type usagePrice struct {
	ProviderID   string
	ProviderName string
	InputPerM    float64
	OutputPerM   float64
	Priced       bool
}

// resolveUsagePrice 按模型目录解析供应商与单价；未知模型按未计价处理
//
// [EN] Resolves provider and per-million prices from the catalog; unknown models are unpriced.
func resolveUsagePrice(catalog *modelcatalog.Catalog, model string) usagePrice {
	price := usagePrice{ProviderID: unknownProviderID, ProviderName: "未知"}
	if catalog == nil {
		return price
	}
	resolved, err := catalog.ResolveModel(model)
	if err != nil {
		return price
	}
	price.ProviderID = resolved.Provider.ID
	price.ProviderName = resolved.Provider.Name
	if price.ProviderName == "" {
		price.ProviderName = price.ProviderID
	}
	price.InputPerM = resolved.Model.InputPricePerM
	price.OutputPerM = resolved.Model.OutputPricePerM
	price.Priced = price.InputPerM > 0 || price.OutputPerM > 0
	return price
}

// estimateCost 按每百万 token 单价估算一次轮次费用
//
// [EN] Estimates one turn's cost from per-million token prices.
func estimateCost(promptTokens, completionTokens int, price usagePrice) float64 {
	if !price.Priced {
		return 0
	}
	return (float64(promptTokens)*price.InputPerM + float64(completionTokens)*price.OutputPerM) / 1_000_000
}

// roundUsageValue 统一保留小数位，避免浮点尾数让 JSON 与展示抖动
//
// [EN] Rounds to fixed decimals so float noise does not leak into JSON output.
func roundUsageValue(value float64, digits int) float64 {
	factor := math.Pow(10, float64(digits))
	return math.Round(value*factor) / factor
}

// buildUsageReport 聚合用量与成本报告
//
// [EN] Aggregates the usage and cost report from raw turn records.
func buildUsageReport(records []session.UsageRecord, catalog *modelcatalog.Catalog, query UsageQuery, now time.Time) UsageReport {
	location := now.Location()
	todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, location)
	monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, location)
	rangeStart := usageRangeStart(query.Range, now)

	report := UsageReport{
		Range:       query.Range,
		Granularity: query.Granularity,
		ByModel:     make(map[string]UsageModelBreakdown),
	}
	priceCache := make(map[string]usagePrice)
	priceOf := func(model string) usagePrice {
		if cached, ok := priceCache[model]; ok {
			return cached
		}
		price := resolveUsagePrice(catalog, model)
		priceCache[model] = price
		return price
	}

	providerIndex := make(map[string]int)
	sessionIndex := make(map[string]int)
	seriesIndex := make(map[string]int)
	activeDays := make(map[string]bool)
	var series []UsageTimePoint

	for _, record := range records {
		price := priceOf(record.Model)
		cost := estimateCost(record.PromptTokens, record.CompletionTokens, price)

		// 今日/本月口径覆盖全部记录，不受查询区间影响
		if !record.At.Before(todayStart) {
			report.TodayTokens += record.TotalTokens
			report.TodayCostUSD += cost
		}
		if !record.At.Before(monthStart) {
			report.MonthTokens += record.TotalTokens
			report.MonthCostUSD += cost
		}
		if !rangeStart.IsZero() && record.At.Before(rangeStart) {
			continue
		}

		report.Turns++
		report.PromptTokens += record.PromptTokens
		report.CompletionTokens += record.CompletionTokens
		report.TotalTokens += record.TotalTokens
		report.TotalCostUSD += cost
		if price.Priced {
			report.PricedTokens += record.TotalTokens
		} else {
			report.UnpricedTokens += record.TotalTokens
		}

		local := record.At.In(location)
		activeDays[local.Format("2006-01-02")] = true

		model := report.ByModel[record.Model]
		model.Provider = price.ProviderID
		model.Priced = price.Priced
		model.PromptTokens += record.PromptTokens
		model.CompletionTokens += record.CompletionTokens
		model.TotalTokens += record.TotalTokens
		model.CostUSD += cost
		model.Turns++
		report.ByModel[record.Model] = model

		providerPosition, ok := providerIndex[price.ProviderID]
		if !ok {
			providerPosition = len(report.ByProvider)
			providerIndex[price.ProviderID] = providerPosition
			report.ByProvider = append(report.ByProvider, UsageProviderBreakdown{
				Provider: price.ProviderID, Name: price.ProviderName,
			})
		}
		report.ByProvider[providerPosition].Tokens += record.TotalTokens
		report.ByProvider[providerPosition].CostUSD += cost
		report.ByProvider[providerPosition].Turns++

		bucket := local.Format("2006-01-02")
		if query.Granularity == UsageGranularityMonthly {
			bucket = local.Format("2006-01")
		}
		pointPosition, ok := seriesIndex[bucket]
		if !ok {
			pointPosition = len(series)
			seriesIndex[bucket] = pointPosition
			series = append(series, UsageTimePoint{Date: bucket})
		}
		series[pointPosition].PromptTokens += record.PromptTokens
		series[pointPosition].CompletionTokens += record.CompletionTokens
		series[pointPosition].TotalTokens += record.TotalTokens
		series[pointPosition].CostUSD += cost
		if query.Granularity == UsageGranularityDaily {
			if series[pointPosition].Models == nil {
				series[pointPosition].Models = make(map[string]int)
			}
			series[pointPosition].Models[record.Model] += record.TotalTokens
		}

		sessionPosition, ok := sessionIndex[record.SessionID]
		if !ok {
			sessionPosition = len(report.TopSessions)
			sessionIndex[record.SessionID] = sessionPosition
			report.TopSessions = append(report.TopSessions, UsageSessionCost{
				ID: record.SessionID, Title: record.SessionTitle,
			})
		}
		report.TopSessions[sessionPosition].TotalTokens += record.TotalTokens
		report.TopSessions[sessionPosition].Turns++
		report.TopSessions[sessionPosition].CostUSD += cost
	}

	report.Sessions = len(report.TopSessions)
	report.ActiveDays = len(activeDays)
	if report.ActiveDays > 0 {
		report.TokensPerActiveDay = roundUsageValue(float64(report.TotalTokens)/float64(report.ActiveDays), 1)
	}
	if report.TotalTokens > 0 {
		pricedShare := float64(report.PricedTokens) / float64(report.TotalTokens) * 100
		report.CostQuality.ModelPriced = roundUsageValue(pricedShare, 2)
		report.CostQuality.Unpriced = roundUsageValue(100-pricedShare, 2)
	}
	for modelKey, item := range report.ByModel {
		item.CostUSD = roundUsageValue(item.CostUSD, 6)
		report.ByModel[modelKey] = item
	}
	for index := range report.ByProvider {
		item := &report.ByProvider[index]
		item.CostUSD = roundUsageValue(item.CostUSD, 6)
		if report.TotalTokens > 0 {
			item.Share = roundUsageValue(float64(item.Tokens)/float64(report.TotalTokens)*100, 2)
		}
	}
	sort.SliceStable(report.ByProvider, func(i, j int) bool {
		if report.ByProvider[i].Tokens != report.ByProvider[j].Tokens {
			return report.ByProvider[i].Tokens > report.ByProvider[j].Tokens
		}
		return report.ByProvider[i].Provider < report.ByProvider[j].Provider
	})
	for index := range series {
		series[index].CostUSD = roundUsageValue(series[index].CostUSD, 6)
	}
	sort.SliceStable(series, func(i, j int) bool { return series[i].Date < series[j].Date })
	report.TimeSeries = series
	sort.SliceStable(report.TopSessions, func(i, j int) bool {
		if report.TopSessions[i].TotalTokens != report.TopSessions[j].TotalTokens {
			return report.TopSessions[i].TotalTokens > report.TopSessions[j].TotalTokens
		}
		return report.TopSessions[i].ID < report.TopSessions[j].ID
	})
	if len(report.TopSessions) > 5 {
		report.TopSessions = report.TopSessions[:5]
	}
	for index := range report.TopSessions {
		report.TopSessions[index].CostUSD = roundUsageValue(report.TopSessions[index].CostUSD, 6)
	}
	report.TotalCostUSD = roundUsageValue(report.TotalCostUSD, 6)
	report.TodayCostUSD = roundUsageValue(report.TodayCostUSD, 6)
	report.MonthCostUSD = roundUsageValue(report.MonthCostUSD, 6)
	return report
}
