/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 10:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 10:00:00
 * @FilePath: \go-stress\internal\mcp\stress\report_diagnose.go
 * @Description: 压测报告的诊断规则与建议
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package stress

import (
	"fmt"
	"strconv"
	"strings"
)

// diagnose 把指标翻译成人能读的结论与下一步动作
func diagnose(metrics map[string]any, statusCodes map[string]uint64, errors map[string]uint64,
	thresholds []map[string]any, thresholdsPassed bool) ([]string, []string) {

	diagnosis := make([]string, 0, 4)
	suggestions := make([]string, 0, 4)

	total := asUint(metrics, "total_requests")
	successRate := asFloat(metrics, "success_rate")
	p50 := asFloat(metrics, "p50_ms")
	p99 := asFloat(metrics, "p99_ms")
	qps := asFloat(metrics, "qps")

	if total == 0 {
		return []string{"报告里没有任何请求记录，这一轮没有真正发压"}, []string{"确认任务是否启动成功、Slave 是否在线"}
	}

	if successRate >= 99.99 && len(errors) == 0 {
		diagnosis = append(diagnosis, fmt.Sprintf("成功率 %.2f%%，本轮没有失败请求", successRate))
	} else {
		diagnosis = append(diagnosis, fmt.Sprintf("成功率 %.2f%%，失败 %d 次",
			successRate, asUint(metrics, "failed_requests")))
	}

	// 状态码：先把 5xx / 4xx 的分档说清楚
	var serverErr, clientErr uint64
	for code, count := range statusCodes {
		value, err := strconv.Atoi(code)
		switch {
		case err == nil && value >= 500:
			serverErr += count
		case err == nil && value >= 400:
			clientErr += count
		}
	}
	switch {
	case serverErr > 0:
		diagnosis = append(diagnosis, fmt.Sprintf("服务端错误（5xx）%d 次：目标服务自身或下游依赖扛不住当前压力", serverErr))
		suggestions = append(suggestions, "先用更低并发复跑一次，确认 5xx 随并发上升而不是恒定出现；若随并发上升即为容量拐点")
	case clientErr > 0:
		diagnosis = append(diagnosis, fmt.Sprintf("客户端错误（4xx）%d 次：更像用例问题（参数、鉴权、变量未渲染）而非服务端容量", clientErr))
		suggestions = append(suggestions, "检查接口参数与 {{.变量}} 是否都已定义、鉴权 Token 是否有效")
	}

	// 错误文本归类：超时与连接层要分开看
	timeoutCount, connCount := uint64(0), uint64(0)
	for message, count := range errors {
		lower := strings.ToLower(message)
		if strings.Contains(lower, "timeout") || strings.Contains(lower, "deadline") {
			timeoutCount += count
		}
		if strings.Contains(lower, "refused") || strings.Contains(lower, "reset") || strings.Contains(lower, "eof") ||
			strings.Contains(lower, "no such host") || strings.Contains(lower, "broken pipe") {
			connCount += count
		}
	}
	if timeoutCount > 0 {
		diagnosis = append(diagnosis, fmt.Sprintf("超时 %d 次：请求在超时时间内没有返回，可能是排队/慢查询/下游阻塞", timeoutCount))
		suggestions = append(suggestions, "看最慢接口的 p95：若已接近 timeout，先把超时放宽做一次对照，再定位慢在服务端还是下游")
	}
	if connCount > 0 {
		diagnosis = append(diagnosis, fmt.Sprintf("连接层错误 %d 次：连接被拒/被重置，常见于端口耗尽、网关限流或实例扩缩容", connCount))
		suggestions = append(suggestions, "确认压测机 ulimit、TIME_WAIT 数量与目标网关的连接上限")
	}

	// 长尾：p99 远高于 p50 说明少数请求被卡住
	if p50 > 0 && p99 > p50*5 {
		diagnosis = append(diagnosis, fmt.Sprintf("长尾明显：p99 %.0fms 是 p50 %.0fms 的 %.1f 倍", p99, p50, p99/p50))
		suggestions = append(suggestions, "长尾通常来自连接池等待、GC 或锁竞争；把并发阶梯（50/100/200）跑一遍看 p99 何时抬升")
	}
	if qps > 0 {
		diagnosis = append(diagnosis, fmt.Sprintf("实测吞吐 %.2f QPS", qps))
	}

	if len(thresholds) == 0 {
		suggestions = append(suggestions, "本轮没有配置 thresholds 达标线，无法自动判定是否达标；建议补充 p(95)、http_req_failed 两条")
	} else if !thresholdsPassed {
		failed := make([]string, 0, len(thresholds))
		for _, item := range thresholds {
			if asBool(item, "passed") {
				continue
			}
			failed = append(failed, fmt.Sprintf("%s %s（实际 %.2f）",
				asString(item, "metric"), asString(item, "condition"), asFloat(item, "actual")))
		}
		diagnosis = append(diagnosis, "达标线未通过: "+strings.Join(failed, "；"))
		suggestions = append(suggestions, "把未通过的指标作为回归基线，修复后复跑同一份配置对比")
	} else {
		diagnosis = append(diagnosis, "全部达标线通过")
	}

	if len(suggestions) == 0 {
		suggestions = append(suggestions, "指标正常，可以按 1.5~2 倍并发继续阶梯加压，观察拐点")
	}
	return diagnosis, suggestions
}

// targetMetricsBrief 服务端指标去掉逐点曲线，只留模型需要的统计与相关度
func targetMetricsBrief(tm map[string]any) map[string]any {
	out := map[string]any{"source": tm["source"], "suspect": tm["suspect"]}
	raw, _ := tm["series"].([]any)
	series := make([]map[string]any, 0, len(raw))
	for _, item := range raw {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		brief := map[string]any{}
		for _, k := range []string{"name", "unit", "query", "avg", "max", "corr_p95", "corr_qps", "knee_change", "error"} {
			if v, ok := m[k]; ok {
				brief[k] = v
			}
		}
		series = append(series, brief)
	}
	out["series"] = series
	return out
}

// diagnoseTargetMetrics 点名与延迟同步变化的服务端指标，或报告指标全部查询失败
func diagnoseTargetMetrics(diagnosis, suggestions []string, tm map[string]any) ([]string, []string) {
	raw, _ := tm["series"].([]any)
	okCount := 0
	for _, item := range raw {
		m, _ := item.(map[string]any)
		if asString(m, "error") == "" {
			okCount++
		}
		if name := asString(tm, "suspect"); name != "" && asString(m, "name") == name {
			msg := fmt.Sprintf("服务端指标「%s」与延迟同涨同落（相关度 %.2f）", name, asFloat(m, "corr_p95"))
			if _, has := m["knee_change"]; has {
				msg += fmt.Sprintf("，拐点后变化 %+.1f%%", asFloat(m, "knee_change"))
			}
			diagnosis = append(diagnosis, msg)
			suggestions = append(suggestions, fmt.Sprintf("优先排查「%s」对应的资源：它是延迟上涨时同步变化最明显的服务端指标", name))
		}
	}
	if len(raw) > 0 && okCount == 0 {
		diagnosis = append(diagnosis, "配置的服务端指标全部没有查到数据")
		suggestions = append(suggestions, "检查 monitor.prometheus 地址、鉴权头与 PromQL 标签选择器是否匹配被测服务")
	}
	return diagnosis, suggestions
}

// diagnoseGenerator 压测机过载时放在结论最前：延迟里混着压测机自身的排队，其余结论都要打折
func diagnoseGenerator(diagnosis, suggestions []string, gen map[string]any) ([]string, []string) {
	if !asBool(gen, "overloaded") {
		return diagnosis, suggestions
	}
	msg := fmt.Sprintf("压测机过载：平均 CPU %.1f%%，峰值 %.1f%%，%.1f%% 的时间高于 85%%，内存峰值 %.1f%%；本轮延迟偏高、吞吐偏低，不能当作被测服务的真实表现",
		asFloat(gen, "cpu_avg"), asFloat(gen, "cpu_max"), asFloat(gen, "hot_rate"), asFloat(gen, "mem_max"))
	diagnosis = append([]string{msg}, diagnosis...)
	suggestions = append([]string{"降低单机并发或增加 Slave 分摊压力，确认压测机 CPU 低于 85% 后再看延迟"}, suggestions...)
	return diagnosis, suggestions
}

// diagnoseTxn 业务事务的结论：先给每秒完成多少笔，再看有多少笔没走完全链路
//
// 接口成功率高而事务成功率明显更低，说明失败集中在链路后段：前面的步骤都成功了，用户却没办完事
func diagnoseTxn(diagnosis, suggestions []string, txn map[string]any) ([]string, []string) {
	rate := asFloat(txn, "success_rate")
	diagnosis = append(diagnosis, fmt.Sprintf("业务事务（%d 步一笔）每秒完成 %.2f 笔，成功率 %.2f%%，耗时 P95 %.0fms（不含思考时间）",
		asInt(txn, "steps"), asFloat(txn, "tps"), rate, asFloat(txn, "p95_ms")))
	if rate < 99 {
		suggestions = append(suggestions, fmt.Sprintf("有 %d 笔事务没走完全链路：按接口看失败集中在哪一步，后段步骤失败多说明前面的步骤成功了但用户没办完事",
			asUint(txn, "failed")))
	}
	return diagnosis, suggestions
}

// diagnoseDrift 稳定性漂移：恒定负载下指标单调变差，提示泄漏与堆积；长时间平稳也说一句
func diagnoseDrift(diagnosis, suggestions []string, d map[string]any) ([]string, []string) {
	findings, _ := d["findings"].([]any)
	span := asFloat(d, "to_sec") - asFloat(d, "from_sec")
	if len(findings) == 0 {
		if span >= 300 {
			diagnosis = append(diagnosis, fmt.Sprintf("恒定负载 %.0f 分钟内延迟、吞吐、错误率都没有持续漂移，服务运行平稳", span/60))
		}
		return diagnosis, suggestions
	}
	parts := make([]string, 0, len(findings))
	for _, raw := range findings {
		f, _ := raw.(map[string]any)
		switch asString(f, "metric") {
		case "p95":
			parts = append(parts, fmt.Sprintf("P95 从 %.0fms 爬到 %.0fms（%+.0f%%，每小时 %+.0fms）", asFloat(f, "from"), asFloat(f, "to"), asFloat(f, "change_pct"), asFloat(f, "per_hour")))
		case "qps":
			parts = append(parts, fmt.Sprintf("QPS 从 %.0f 降到 %.0f（%+.0f%%）", asFloat(f, "from"), asFloat(f, "to"), asFloat(f, "change_pct")))
		default:
			parts = append(parts, fmt.Sprintf("错误率从 %.2f%% 升到 %.2f%%", asFloat(f, "from"), asFloat(f, "to")))
		}
	}
	diagnosis = append(diagnosis, "恒定负载下出现持续漂移（趋势检验 p<0.01）："+strings.Join(parts, "；"))
	suggestions = append(suggestions, "负载不变而指标单调变差，常见于内存泄漏、连接或队列堆积、缓存膨胀：延长压测时间并对照服务端内存、GC、连接数与队列长度的走势")
	return diagnosis, suggestions
}

// diagnoseScenarios 多场景：逐个场景报实际速率，固定速率没压到九成的点名并给出方向
func diagnoseScenarios(diagnosis, suggestions []string, list []any) ([]string, []string) {
	parts := make([]string, 0, len(list))
	var short []string
	for _, raw := range list {
		sc, _ := raw.(map[string]any)
		part := fmt.Sprintf("%s %.1f QPS、失败率 %.2f%%", asString(sc, "name"), asFloat(sc, "qps"), asFloat(sc, "err_pct"))
		if a := asFloat(sc, "achieved"); a > 0 {
			part += fmt.Sprintf("（目标 %.1f，达成 %.0f%%）", asFloat(sc, "target_qps"), a)
			if a < 90 {
				short = append(short, asString(sc, "name"))
			}
		}
		if api := asString(sc, "slow_api"); api != "" {
			part += fmt.Sprintf("，最慢接口 %s P95 %.0fms", api, asFloat(sc, "slow_p95_ms"))
		}
		parts = append(parts, part)
	}
	diagnosis = append(diagnosis, fmt.Sprintf("%d 个场景并行：%s", len(list), strings.Join(parts, "；")))
	if len(short) > 0 {
		suggestions = append(suggestions, fmt.Sprintf("场景 %s 没压到目标速率：调大该场景的 concurrency，或先看它的接口是不是变慢了（并发 = 目标速率 × 单次耗时）", strings.Join(short, "、")))
	}
	return diagnosis, suggestions
}

// diagnoseRendezvous 集合点：每批多少人同时放行；多数批次凑不满的点名，尖峰没压到配置人数
func diagnoseRendezvous(diagnosis, suggestions []string, list []any) ([]string, []string) {
	parts := make([]string, 0, len(list))
	var weak []string
	for _, raw := range list {
		r, _ := raw.(map[string]any)
		api := asString(r, "api")
		parts = append(parts, fmt.Sprintf("%s 每批 %.0f 人、%d 批、到齐率 %.1f%%、平均集合 %.0fms",
			api, asFloat(r, "size"), asUint(r, "batches"), asFloat(r, "full_rate"), asFloat(r, "avg_gather_ms")))
		if asBool(r, "weak") {
			weak = append(weak, api)
		}
	}
	diagnosis = append(diagnosis, "集合点："+strings.Join(parts, "；"))
	if len(weak) > 0 {
		suggestions = append(suggestions, fmt.Sprintf("集合点 %s 多数批次没凑齐就超时放行，尖峰没压到配置人数：调大并发、调小 rendezvous.size，或检查前面的接口是否太慢", strings.Join(weak, "、")))
	}
	return diagnosis, suggestions
}

// diagnoseNetwork 网络环境模拟：延迟里有刻意加上的时延和限速，不能直接当服务端性能下结论
func diagnoseNetwork(diagnosis, suggestions []string, n map[string]any) ([]string, []string) {
	down, up, rtt := asFloat(n, "download_kbps"), asFloat(n, "upload_kbps"), asFloat(n, "latency_ms")
	if down > 0 || up > 0 || rtt > 0 {
		kbps := func(v float64) string {
			if v <= 0 {
				return "不限"
			}
			return fmt.Sprintf("%.0f kbps", v)
		}
		profile := asString(n, "profile")
		if profile != "" {
			profile = strings.ToUpper(profile) + " 档，"
		}
		diagnosis = append(diagnosis, fmt.Sprintf("网络环境模拟：%s每条连接下行 %s / 上行 %s，往返另加 %.0fms", profile, kbps(down), kbps(up), rtt))
		suggestions = append(suggestions, "这次延迟里含模拟的网络时延与限速，代表弱网用户的体验；判断服务端本身的处理能力要另跑一次不开 http.network 的对照")
	}
	if ips := asFloat(n, "source_ips"); ips > 0 {
		diagnosis = append(diagnosis, fmt.Sprintf("出口 IP：配置 %.0f 个，按新建连接轮流绑定（各节点只用本机网卡上有的），被测服务按 IP 限流或做负载均衡时按这些来源计", ips))
	}
	return diagnosis, suggestions
}

// diagnoseBreakpoint 破坏点测试：崩在多大负载、此前最后健康负载，给出容量建议
func diagnoseBreakpoint(diagnosis, suggestions []string, bp map[string]any) ([]string, []string) {
	good, _ := bp["last_good"].(map[string]any)
	peak, _ := bp["peak_good"].(map[string]any)
	if !asBool(bp, "broke") {
		if len(peak) > 0 {
			diagnosis = append(diagnosis, fmt.Sprintf("破坏点测试压到结束也没有撑不住，最高健康吞吐 %.0f QPS（并发 %.0f）", asFloat(peak, "qps"), asFloat(peak, "vu")))
			suggestions = append(suggestions, "还没找到破坏点：提高 stages 的目标速率或 ramp_up 的并发上限再跑一次")
		}
		return diagnosis, suggestions
	}
	at, _ := bp["at"].(map[string]any)
	var what string
	switch asString(bp, "metric") {
	case "error":
		what = fmt.Sprintf("错误率升到 %.1f%%", asFloat(at, "err_rate")*100)
	case "p95":
		what = fmt.Sprintf("P95 升到 %.0fms", asFloat(at, "p95"))
	default:
		what = "有并发但没有请求完成（服务无响应）"
	}
	line := fmt.Sprintf("破坏点：第 %.0f 秒、并发 %.0f、%.0f QPS 时撑不住，%s", asFloat(at, "sec"), asFloat(at, "vu"), asFloat(at, "qps"), what)
	if len(good) > 0 {
		line += fmt.Sprintf("；此前最后健康负载为并发 %.0f、%.0f QPS、P95 %.0fms", asFloat(good, "vu"), asFloat(good, "qps"), asFloat(good, "p95"))
	}
	diagnosis = append(diagnosis, line)
	if len(peak) > 0 && asFloat(peak, "qps") > asFloat(at, "qps")*1.2 && asFloat(peak, "vu") < asFloat(at, "vu") {
		diagnosis = append(diagnosis, fmt.Sprintf("吞吐在并发 %.0f 时就到顶（%.0f QPS），之后加并发只让延迟变长：系统在那之后已经过载排队", asFloat(peak, "vu"), asFloat(peak, "qps")))
	}
	if len(good) > 0 {
		suggestions = append(suggestions, fmt.Sprintf("容量规划以最后健康负载 %.0f QPS 为上限并留 30%% 余量；拿撑不住那几秒的服务端 CPU、连接池、线程池与依赖指标找出最先打满的资源", asFloat(good, "qps")))
	}
	return diagnosis, suggestions
}

// diagnoseRunTrend 与同配置历次运行对比：退化项写进诊断并建议对照变更；历史不足 3 次不下结论
func diagnoseRunTrend(diagnosis, suggestions []string, tr map[string]any) ([]string, []string) {
	n := asFloat(tr, "baseline_runs")
	if n < 3 {
		return diagnosis, suggestions
	}
	findings, _ := tr["findings"].([]any)
	var worse []string
	for _, raw := range findings {
		f, _ := raw.(map[string]any)
		if !asBool(f, "worse") {
			continue
		}
		switch asString(f, "metric") {
		case "p95":
			worse = append(worse, fmt.Sprintf("P95 %.0fms → %.0fms（%+.0f%%）", asFloat(f, "baseline"), asFloat(f, "current"), asFloat(f, "change_pct")))
		case "qps":
			worse = append(worse, fmt.Sprintf("QPS %.0f → %.0f（%+.0f%%）", asFloat(f, "baseline"), asFloat(f, "current"), asFloat(f, "change_pct")))
		default:
			worse = append(worse, fmt.Sprintf("失败率 %.2f%% → %.2f%%", asFloat(f, "baseline"), asFloat(f, "current")))
		}
	}
	if len(worse) == 0 {
		diagnosis = append(diagnosis, fmt.Sprintf("与同配置近 %.0f 次运行相比没有退化", n))
		return diagnosis, suggestions
	}
	diagnosis = append(diagnosis, fmt.Sprintf("与同配置近 %.0f 次运行的中位数相比退化：%s", n, strings.Join(worse, "；")))
	suggestions = append(suggestions, "配置没变而结果变差，问题多半出在被测服务或环境：对照上次正常运行之后的发布、配置变更与依赖状态，确认压测机与网络没有变化后复跑一次排除偶然")
	return diagnosis, suggestions
}
