/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-26 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-26 00:00:00
 * @FilePath: \go-stress\pkg\statistics\deliverable\lines.go
 * @Description: 交付报告各分析结论的一句话描述
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package deliverable

import (
	"fmt"
	"strings"

	"github.com/kamalyes/go-stress/pkg/statistics"
)

// driftStableSec 恒定负载段至少这么长，没有漂移才写一句「稳定」，与报告页 DRIFT_STABLE_SEC 一致
const driftStableSec = 300

// trendLine 与同配置历次运行对比的一行结论；历史不足 3 次时返回空串
//
// 有退化时只写退化项（改善放在一起会冲淡问题），没有退化时再写改善
func trendLine(s reportStrings, t *statistics.RunTrend) string {
	if t == nil || t.BaselineRuns < statistics.RunTrendMinBaseline {
		return ""
	}
	var worse, better []string
	for _, f := range t.Findings {
		var text string
		switch f.Metric {
		case statistics.RunMetricP95:
			text = fmt.Sprintf(s.TrendP95, f.Baseline, f.Current, f.ChangePct)
		case statistics.RunMetricQPS:
			text = fmt.Sprintf(s.TrendQPS, f.Baseline, f.Current, f.ChangePct)
		default:
			text = fmt.Sprintf(s.TrendErr, f.Baseline, f.Current)
		}
		if f.Worse {
			worse = append(worse, text)
		} else {
			better = append(better, text)
		}
	}
	switch {
	case len(worse) > 0:
		return fmt.Sprintf(s.TrendWorse, t.BaselineRuns, strings.Join(worse, s.CodesSep))
	case len(better) > 0:
		return fmt.Sprintf(s.TrendBetter, t.BaselineRuns, strings.Join(better, s.CodesSep))
	default:
		return fmt.Sprintf(s.TrendNone, t.BaselineRuns)
	}
}

// scenarioShortPct 固定速率场景实际不到目标的这个比例算没压到，与报告页 SCENARIO_SHORT_PCT 一致
const scenarioShortPct = 90

// scenarioLine 多场景的一行结论：各场景的实际速率、请求与失败率，没压到目标的点名
func scenarioLine(s reportStrings, list []statistics.ScenarioResult) string {
	if len(list) == 0 {
		return ""
	}
	items := make([]string, 0, len(list))
	var short []string
	for _, r := range list {
		item := fmt.Sprintf(s.ScnItem, r.Name, r.QPS, r.Requests, r.ErrPct)
		if r.Achieved > 0 {
			item += fmt.Sprintf(s.ScnTarget, r.TargetQPS, r.Achieved)
			if r.Achieved < scenarioShortPct {
				short = append(short, r.Name)
			}
		}
		items = append(items, item)
	}
	line := strings.Join(items, s.CodesSep)
	if len(short) > 0 {
		line += fmt.Sprintf(s.ScnShort, strings.Join(short, s.CodesSep))
	}
	return line
}

// rendezvousLine 集合点的一行结论：凑不齐的点名，否则说明每批多少人同时放行
func rendezvousLine(s reportStrings, list []statistics.RendezvousResult) string {
	parts := make([]string, 0, len(list))
	for _, r := range list {
		if r.Weak {
			parts = append(parts, fmt.Sprintf(s.RendezvousWeak, r.API, r.FullRate, r.TimedOut))
		} else {
			parts = append(parts, fmt.Sprintf(s.RendezvousOK, r.API, r.Size, r.Batches, r.AvgGatherMs))
		}
	}
	return strings.Join(parts, s.RendezvousSep)
}

// cacheLine HTTP 缓存的一行结论：整场省掉了多少请求、多少次 304；没有缓存活动时为空
func cacheLine(s reportStrings, list []statistics.CacheResult) string {
	var hits, reqs, notModified uint64
	for _, r := range list {
		hits += r.Hits
		reqs += r.Requests
		notModified += r.NotModified
	}
	visits := hits + reqs
	if visits == 0 {
		return ""
	}
	return fmt.Sprintf(s.CacheLine, visits, hits, statistics.RoundPct(float64(hits)/float64(visits)*100), notModified)
}

// networkLine 网络环境的一行说明：限速与附加时延、出口 IP 数；都没配时为空
func networkLine(s reportStrings, n *statistics.NetworkInfo) string {
	if n == nil {
		return ""
	}
	kbps := func(v int) string {
		switch {
		case v <= 0:
			return s.NetworkUnlimited
		case v >= 1000 && v%1000 == 0:
			return fmt.Sprintf("%d Mbps", v/1000)
		case v >= 1000:
			return fmt.Sprintf("%.1f Mbps", float64(v)/1000)
		default:
			return fmt.Sprintf("%d kbps", v)
		}
	}
	parts := make([]string, 0, 2)
	if n.DownloadKbps > 0 || n.UploadKbps > 0 || n.LatencyMs > 0 {
		line := fmt.Sprintf(s.NetworkShaped, kbps(n.DownloadKbps), kbps(n.UploadKbps), n.LatencyMs)
		if n.Profile != "" {
			line = strings.ToUpper(n.Profile) + " · " + line
		}
		parts = append(parts, line)
	}
	if n.SourceIPs > 0 {
		parts = append(parts, fmt.Sprintf(s.NetworkIPs, n.SourceIPs))
	}
	return strings.Join(parts, s.RendezvousSep)
}

// breakpointLine 破坏点测试的一行结论：崩在多大负载、此前最后健康负载；没崩时给最高健康吞吐
func breakpointLine(s reportStrings, bp *statistics.BreakpointResult) string {
	if bp == nil {
		return ""
	}
	if !bp.Broke {
		if bp.PeakGood == nil {
			return ""
		}
		return fmt.Sprintf(s.BpNone, bp.PeakGood.QPS, bp.PeakGood.VU)
	}
	var what string
	switch bp.Metric {
	case statistics.BreakpointMetricError:
		what = fmt.Sprintf(s.BpErr, bp.At.ErrRate*100)
	case statistics.BreakpointMetricP95:
		what = fmt.Sprintf(s.BpP95, bp.At.P95)
	default:
		what = s.BpStall
	}
	line := fmt.Sprintf(s.BpBroke, bp.At.Sec, bp.At.VU, what)
	if g := bp.LastGood; g != nil {
		line += fmt.Sprintf(s.BpLastGood, g.VU, g.QPS, g.P95)
	}
	if bp.Stopped {
		line += s.BpStopped
	}
	return line
}

// slowLine 最慢请求的一行结论：最慢那条是谁、多数慢在哪一段、是否集中在一个接口；没有样本时返回空串
func slowLine(s reportStrings, samples []statistics.SlowSample, v *statistics.SlowVerdict) string {
	if len(samples) == 0 {
		return ""
	}
	top := samples[0]
	name := top.API
	if name == "" {
		name = top.URL
	}
	trace := ""
	if top.TraceID != "" {
		trace = fmt.Sprintf(s.SlowTrace, top.TraceID)
	}
	parts := []string{fmt.Sprintf(s.SlowTop, statistics.SlowMs(top.DurationMs), statistics.TruncateRunes(name, 60), trace)}
	if v != nil && v.Phase != statistics.SlowPhaseUnknown {
		parts = append(parts, fmt.Sprintf(s.SlowPhase, v.PhaseCount, v.Total, s.SlowPhases[string(v.Phase)]))
	}
	if v != nil && v.API != "" {
		parts = append(parts, fmt.Sprintf(s.SlowAPI, v.APICount, v.Total, v.API))
	}
	return strings.Join(parts, s.CodesSep)
}

// errTimeMax 交付文档里最多列出的错误类型数
const errTimeMax = 3

// errTimeLine 错误时段的一行结论：前几类错误各自的形态、时段与峰值；没有时返回空串
func errTimeLine(s reportStrings, lanes []statistics.ErrorTimeline) string {
	parts := make([]string, 0, min(len(lanes), errTimeMax))
	for _, l := range lanes {
		if len(parts) == errTimeMax {
			break
		}
		kind := s.ErrKinds[string(l.Kind)]
		if kind == "" {
			continue
		}
		line := fmt.Sprintf(s.ErrTimeDetail, statistics.TruncateRunes(l.Label(), 60), kind, l.FirstSec, l.LastSec, l.PeakPerSec)
		if l.FirstVU > 0 && l.Kind == statistics.ErrorKindLate {
			line += fmt.Sprintf(s.ErrTimeVU, l.FirstVU)
		}
		parts = append(parts, line)
	}
	return strings.Join(parts, s.CodesSep)
}

// driftLine 稳定性漂移的一行结论；没有可说的返回空串
func driftLine(s reportStrings, d *statistics.DriftResult) string {
	if d == nil {
		return ""
	}
	if len(d.Findings) == 0 {
		if d.ToSec-d.FromSec < driftStableSec {
			return ""
		}
		return fmt.Sprintf(s.DriftStable, (d.ToSec-d.FromSec+30)/60)
	}
	parts := make([]string, 0, len(d.Findings))
	for _, f := range d.Findings {
		switch f.Metric {
		case statistics.DriftMetricP95:
			parts = append(parts, fmt.Sprintf(s.DriftP95, f.From, f.To, f.ChangePct))
		case statistics.DriftMetricQPS:
			parts = append(parts, fmt.Sprintf(s.DriftQPS, f.From, f.To, f.ChangePct))
		default:
			parts = append(parts, fmt.Sprintf(s.DriftErr, f.From, f.To))
		}
	}
	return strings.Join(parts, s.CodesSep) + s.DriftAdvice
}

// goalStatusLabel 目标状态文案
//
// [EN] Localized goal status label.
func goalStatusLabel(goal *statistics.GoalResult, s reportStrings) string {
	if goal == nil {
		return s.GoalSkipped
	}
	switch goal.Status {
	case statistics.GoalStatusMet:
		return s.GoalMet
	case statistics.GoalStatusUnmet:
		return s.GoalUnmet
	default:
		return s.GoalSkipped
	}
}

// recommendations 由报告数据推导修复建议
//
// 建议来自可观测事实（未达标项、5xx、4xx、超时），不是泛泛而谈的模板话术
//
// [EN] Derives recommendations from observable facts: unmet criteria, 5xx/4xx and timeouts.
func recommendations(report *statistics.Report, s reportStrings) []string {
	if report == nil {
		return nil
	}
	out := make([]string, 0, 4)
	if report.Goal != nil && report.Goal.Status == statistics.GoalStatusUnmet {
		for _, item := range report.Goal.Criteria {
			if !item.Passed {
				out = append(out, fmt.Sprintf(s.AdviceUnmet,
					item.Metric, item.Condition, item.Actual))
			}
		}
	}
	serverErrors := uint64(0)
	clientErrors := uint64(0)
	for code, count := range report.StatusCodes {
		switch {
		case code >= 500:
			serverErrors += count
		case code >= 400:
			clientErrors += count
		}
	}
	if serverErrors > 0 {
		out = append(out, fmt.Sprintf(s.Advice5xx, serverErrors))
	}
	if clientErrors > 0 {
		out = append(out, fmt.Sprintf(s.Advice4xx, clientErrors))
	}
	if len(report.Errors) > 0 {
		for msg, count := range report.Errors {
			lower := strings.ToLower(msg)
			if strings.Contains(lower, "timeout") || strings.Contains(msg, "超时") || strings.Contains(lower, "deadline") {
				out = append(out, fmt.Sprintf(s.AdviceTimeout, count, statistics.TruncateRunes(msg, 60)))
				break
			}
		}
	}
	if len(out) == 0 {
		out = append(out, s.AdviceHealthy)
	}
	return out
}

// kneeLine 交付文档里的拐点一句话
func kneeLine(s reportStrings, k *statistics.KneeResult) string {
	var line string
	switch {
	case !k.Found:
		return fmt.Sprintf(s.KneeNone, k.BaselineP95, k.PeakQPS)
	case k.Reason == "errors":
		line = fmt.Sprintf(s.KneeErrors, k.AtSec, k.ErrRate, k.QPS)
	default:
		line = fmt.Sprintf(s.KneeLatency, k.AtSec, k.BaselineP95, k.P95, k.QPS)
	}
	if k.VU > 0 {
		line += fmt.Sprintf(s.KneeVU, k.VU)
	}
	if k.API != "" {
		format := s.KneeAPILatency
		if k.Reason == "errors" {
			format = s.KneeAPIErrors
		}
		line += fmt.Sprintf(format, k.API, k.APIFrom, k.APITo)
	}
	return line
}

// targetLine 交付文档里的服务端指标一句话；没有可用数据时为空
func targetLine(s reportStrings, tm *statistics.TargetMetricsResult) string {
	if tm == nil {
		return ""
	}
	for _, m := range tm.Series {
		if m.Name == tm.Suspect && m.CorrP95 != nil {
			return fmt.Sprintf(s.TargetSuspect, m.Name, *m.CorrP95)
		}
	}
	for _, m := range tm.Series {
		if m.Error == "" {
			return s.TargetNone
		}
	}
	return ""
}
