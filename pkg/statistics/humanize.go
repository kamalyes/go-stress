/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\pkg\statistics\humanize.go
 * @Description: 报告结论人话化：先给判断再用数字支撑，避免套话与模板化叙述
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package statistics

import (
	"fmt"
	"sort"
	"strings"
	"time"
)

// Narrative 报告的人话版结论
//
// Verdict 只给明确判断：达标 / 未达标 / 未设置目标；Findings、Attribution、Actions 都带具体数字
//
// [EN] Plain-language narrative of a report with verdict, findings, attribution and actions.
type Narrative struct {
	Verdict     string   `json:"verdict"`
	Headline    string   `json:"headline"`
	Findings    []string `json:"findings,omitempty"`
	Attribution []string `json:"attribution,omitempty"`
	Actions     []string `json:"actions,omitempty"`
}

// bannedFlavorPhrases 套话清单：结论里出现这些词说明在凑字数而不是说事实
//
// [EN] Filler phrases that must not appear in humanized conclusions.
var bannedFlavorPhrases = []string{
	"综上所述", "总而言之", "值得注意的是", "赋能", "闭环", "抓手",
	"深度融合", "显著提升", "显而易见", "不言而喻", "众所周知",
}

// HumanizeReport 把报告指标翻译成人话：先判断再依据，最后给能落地的动作
//
// [EN] Turns report metrics into a plain-language narrative with concrete numbers.
func HumanizeReport(report *Report) *Narrative {
	if report == nil {
		return &Narrative{Verdict: "未设置目标", Headline: "没有可分析的压测数据"}
	}
	narrative := &Narrative{}
	// 1. 结论：优先看目标闸门，其次看失败数
	switch {
	case report.Goal != nil && report.Goal.Status == GoalStatusMet:
		narrative.Verdict = "达标"
	case report.Goal != nil && report.Goal.Status == GoalStatusUnmet:
		narrative.Verdict = "未达标"
	case report.FailedRequests > 0:
		narrative.Verdict = "未达标"
	default:
		narrative.Verdict = "未设置目标"
	}

	successRate := report.SuccessRate
	if successRate <= 0 && report.TotalRequests > 0 {
		successRate = float64(report.SuccessRequests) / float64(report.TotalRequests) * 100
	}
	narrative.Headline = fmt.Sprintf("%s：共发 %d 次请求，成功 %d 次（%.2f%%），失败 %d 次，QPS %.1f，p95 %.1fms，p99 %.1fms",
		narrative.Verdict, report.TotalRequests, report.SuccessRequests, successRate,
		report.FailedRequests, report.QPS, durationToMS(report.P95Latency), durationToMS(report.P99Latency))

	// 2. 关键发现：按数据严重程度排序，不写没有数字支撑的空话
	if report.FailedRequests > 0 {
		narrative.Findings = append(narrative.Findings,
			fmt.Sprintf("有 %d 次请求失败，占总量 %.2f%%", report.FailedRequests, 100-successRate))
	} else if report.TotalRequests > 0 {
		narrative.Findings = append(narrative.Findings, "本次没有失败请求，成功率 100%")
	}
	if report.P95Latency > 0 {
		ratio := float64(report.P99Latency) / float64(report.P95Latency)
		if ratio >= 3 {
			narrative.Findings = append(narrative.Findings,
				fmt.Sprintf("p99（%.1fms）是 p95（%.1fms）的 %.1f 倍，存在明显长尾",
					durationToMS(report.P99Latency), durationToMS(report.P95Latency), ratio))
		} else {
			narrative.Findings = append(narrative.Findings,
				fmt.Sprintf("p95 与 p99 分别为 %.1fms 与 %.1fms，延迟分布较平稳",
					durationToMS(report.P95Latency), durationToMS(report.P99Latency)))
		}
	}
	if report.Goal != nil && len(report.Goal.Criteria) > 0 {
		unmet := make([]string, 0, len(report.Goal.Criteria))
		for _, item := range report.Goal.Criteria {
			if !item.Passed {
				unmet = append(unmet, fmt.Sprintf("%s（实际 %.2f，要求 %s）", item.Metric, item.Actual, item.Condition))
			}
		}
		if len(unmet) > 0 {
			narrative.Findings = append(narrative.Findings, "未达标项："+strings.Join(unmet, "；"))
		}
	}

	// 3. 归因：按错误计数取 Top，给出直接原因判断
	topErrors := topErrorKeys(report.Errors, 3)
	if len(topErrors) > 0 {
		parts := make([]string, 0, len(topErrors))
		for _, message := range topErrors {
			parts = append(parts, fmt.Sprintf("%s ×%d", message, report.Errors[message]))
		}
		narrative.Attribution = append(narrative.Attribution, "错误集中在："+strings.Join(parts, "，"))
		if hasErrorKeyword(report.Errors, "429") {
			narrative.Attribution = append(narrative.Attribution, "429 说明被服务端限流，当前目标 QPS 超过限流阈值")
		}
		if hasErrorKeyword(report.Errors, "502", "504", "timeout", "deadline") {
			narrative.Attribution = append(narrative.Attribution, "5xx 或超时说明下游处理不过来，瓶颈不在压测端")
		}
		if hasErrorKeyword(report.Errors, "connection refused", "reset", "EOF") {
			narrative.Attribution = append(narrative.Attribution, "连接被拒或被重置，优先查连接数与文件描述符上限")
		}
	}

	// 4. 动作：每条都能直接执行，不写空泛口号
	switch {
	case report.FailedRequests > 0 && hasErrorKeyword(report.Errors, "429"):
		narrative.Actions = append(narrative.Actions, "下调并发或 QPS 到限流阈值以内，再逐步试探真实上限")
	case report.FailedRequests > 0:
		narrative.Actions = append(narrative.Actions, "用失败样本里的复现命令单独重发，确认是服务端问题还是压测数据问题")
	}
	if report.P95Latency > 0 && report.P99Latency >= report.P95Latency*3 {
		narrative.Actions = append(narrative.Actions, "按接口拆分 p99，定位尖刺接口后再看慢 SQL、锁等待与连接池")
	}
	if report.Goal != nil && report.Goal.Status == GoalStatusUnmet {
		narrative.Actions = append(narrative.Actions, "先修复未达标项再复跑同一配置，确认指标回到达标线内")
	}
	if len(narrative.Actions) == 0 {
		narrative.Actions = append(narrative.Actions, "保持当前配置并开启定时计划，持续观察指标漂移")
	}
	return narrative
}

// durationToMS 纳秒时长转毫秒
func durationToMS(d time.Duration) float64 {
	return float64(d) / float64(time.Millisecond)
}

// topErrorKeys 按计数倒序取错误消息
func topErrorKeys(errors map[string]uint64, limit int) []string {
	if len(errors) == 0 {
		return nil
	}
	keys := make([]string, 0, len(errors))
	for key := range errors {
		keys = append(keys, key)
	}
	sort.SliceStable(keys, func(i, j int) bool {
		if errors[keys[i]] != errors[keys[j]] {
			return errors[keys[i]] > errors[keys[j]]
		}
		return keys[i] < keys[j]
	})
	if limit > 0 && len(keys) > limit {
		keys = keys[:limit]
	}
	return keys
}

// hasErrorKeyword 判断错误消息里是否出现任一关键字
func hasErrorKeyword(errors map[string]uint64, keywords ...string) bool {
	for message := range errors {
		lower := strings.ToLower(message)
		for _, keyword := range keywords {
			if strings.Contains(lower, strings.ToLower(keyword)) {
				return true
			}
		}
	}
	return false
}

// ContainsFlavorPhrase 检查文本是否含套话：测试与审查使用
func ContainsFlavorPhrase(text string) bool {
	for _, phrase := range bannedFlavorPhrases {
		if strings.Contains(text, phrase) {
			return true
		}
	}
	return false
}
