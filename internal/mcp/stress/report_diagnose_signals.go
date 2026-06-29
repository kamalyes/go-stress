/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 10:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 10:00:00
 * @FilePath: \go-stress\internal\mcp\stress\report_diagnose_signals.go
 * @Description: 诊断规则：慢请求、错误时间线、容量、节点、状态码与负载
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package stress

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
)

// slowPhaseAdvice 慢请求主耗阶段的说法与排查方向，键与 statistics.SlowPhase 一致
var slowPhaseAdvice = map[string][2]string{
	"blocked": {"等连接", "最慢的请求多数在等可用连接：调大连接池或降低单机并发，确认被测服务没有限制连接数"},
	"dns":     {"DNS 解析", "最慢的请求多数卡在 DNS：检查解析服务，或让压测复用连接"},
	"connect": {"TCP 建连", "最慢的请求多数卡在建 TCP 连接：确认 keep-alive 生效，排查网络与服务端 backlog"},
	"tls":     {"TLS 握手", "最慢的请求多数卡在 TLS 握手：确认连接复用，检查证书链与服务端 TLS 开销"},
	"send":    {"发送请求", "最慢的请求多数卡在发送：请求体过大或上行带宽不足"},
	"wait":    {"等待首字节", "最慢的请求多数慢在服务端处理：拿样本里的追踪 ID 去服务端链路查这几条慢在哪个依赖"},
	"receive": {"接收响应", "最慢的请求多数卡在下载响应：响应体过大或下行带宽不足，考虑压缩或分页"},
}

// diagnoseSlow 最慢请求：最慢那条与共性（多数慢在哪一段、是否集中在一个接口）
func diagnoseSlow(diagnosis, suggestions []string, samples []map[string]any, v map[string]any) ([]string, []string) {
	top := samples[0]
	name := asString(top, "api")
	if name == "" {
		name = asString(top, "url")
	}
	line := fmt.Sprintf("最慢一条 %.0fms（%s", asFloat(top, "duration_ms"), name)
	if tid := asString(top, "trace_id"); tid != "" {
		line += "，追踪 ID " + tid
	}
	line += "）"
	if adv, ok := slowPhaseAdvice[asString(v, "phase")]; ok {
		line += fmt.Sprintf("；最慢的 %.0f 条里 %.0f 条主要耗在%s", asFloat(v, "total"), asFloat(v, "phase_count"), adv[0])
		suggestions = append(suggestions, adv[1])
	}
	if api := asString(v, "api"); api != "" {
		line += fmt.Sprintf("；%.0f 条来自接口 %s", asFloat(v, "api_count"), api)
	}
	diagnosis = append(diagnosis, line)
	return diagnosis, suggestions
}

// errKindAdvice 各种错误形态的说法与排查方向，键与 statistics.ErrorTimelineKind 一致
var errKindAdvice = map[string][2]string{
	"continuous":   {"大部分时间都在出", "错误贯穿全程，多是容量或配置问题：核对超时、连接池与限流配置，看服务端在压测开始后是否一直有该错误日志"},
	"startup":      {"只在开头出现", "错误只在开头出现，多是预热、冷启动或连接建立：加预热阶段或放缓加压后复跑，确认稳定期是否干净"},
	"late":         {"中途出现后持续到结束", "错误在中途出现后一直持续，说明压力过了某个点服务就撑不住：以首次出现时的并发为容量参考，对照该时刻服务端的资源与依赖"},
	"burst":        {"集中突发", "错误集中在一小段，多是瞬时故障、限流窗口或上游抖动：对照该时段服务端与依赖的日志、发布与告警记录"},
	"intermittent": {"断续出现", "错误断续出现，偶发为主：从失败样本看是否集中在特定参数或特定节点"},
}

// diagnoseErrTimeline 错误时间线：每类错误的形态、时段、峰值，按形态给排查方向（每种形态只建议一次）
func diagnoseErrTimeline(diagnosis, suggestions []string, lanes []map[string]any) ([]string, []string) {
	parts := make([]string, 0, 3)
	advised := map[string]bool{}
	for _, l := range lanes {
		kind := asString(l, "kind")
		adv, ok := errKindAdvice[kind]
		if !ok {
			continue
		}
		if len(parts) < 3 {
			name := asString(l, "example")
			if name == "" {
				name = asString(l, "pattern")
			}
			line := fmt.Sprintf("「%s」%s（第 %.0f～%.0f 秒，峰值 %.1f/秒", name, adv[0], asFloat(l, "first_sec"), asFloat(l, "last_sec"), asFloat(l, "peak_per_sec"))
			if kind == "late" && asFloat(l, "first_vu") > 0 {
				line += fmt.Sprintf("，首次出现时并发 %.0f", asFloat(l, "first_vu"))
			}
			parts = append(parts, line+"）")
		}
		if !advised[kind] {
			advised[kind] = true
			suggestions = append(suggestions, adv[1])
		}
	}
	if len(parts) > 0 {
		diagnosis = append(diagnosis, "错误时段："+strings.Join(parts, "；"))
	}
	return diagnosis, suggestions
}

// diagnoseCapacity 容量曲线：越过峰值、仍在上升、接近峰值三种结论；σ、κ 谁大说明瓶颈的性质
func diagnoseCapacity(diagnosis, suggestions []string, c map[string]any) ([]string, []string) {
	peakVU, peakQPS := asFloat(c, "peak_vu"), asFloat(c, "peak_qps")
	switch {
	case asBool(c, "retrograde"):
		diagnosis = append(diagnosis, fmt.Sprintf("已越过容量峰值：约 %.0f 并发时吞吐最高（约 %.0f QPS），实测加到 %d 并发后吞吐反而下降", peakVU, peakQPS, asUint(c, "max_vu")))
	case asBool(c, "extrapolated"):
		diagnosis = append(diagnosis, fmt.Sprintf("实测最高 %d 并发、%.0f QPS 仍在上升段，按 USL 外推吞吐上限约 %.0f QPS（超出实测范围，仅供参考）", asUint(c, "max_vu"), asFloat(c, "max_qps"), peakQPS))
	default:
		diagnosis = append(diagnosis, fmt.Sprintf("约 %.0f 并发时吞吐到顶（约 %.0f QPS），再加并发收益很小", peakVU, peakQPS))
	}
	if asFloat(c, "kappa") > 0 && asBool(c, "retrograde") {
		suggestions = append(suggestions, "吞吐过峰回落说明有一致性开销（κ）：节点间协调、分布式锁、缓存频繁失效或连接数过多互相争抢；生产并发控制在峰值附近，扩容前先消除这类交叉通信")
	} else if asFloat(c, "sigma") > 0.1 {
		suggestions = append(suggestions, "吞吐增长很快放缓说明争用（σ）偏高：排查串行段、全局锁、单点数据库或连接池上限")
	}
	return diagnosis, suggestions
}

// nodeIssueText 节点异常类别的文字，键与 statistics.NodeIssue* 一致
var nodeIssueText = map[string]string{
	"slow":       "延迟明显高于其他节点",
	"errors":     "失败率明显高于其他节点",
	"overloaded": "压测机 CPU 或内存打满",
	"light":      "发出的请求明显少于平均",
}

// diagnoseNodes 分布式各节点对比：点名拖累整体结果的压测机
func diagnoseNodes(diagnosis, suggestions []string, nodes []any) ([]string, []string) {
	var parts []string
	slow := false
	for _, raw := range nodes {
		n, _ := raw.(map[string]any)
		issues, _ := n["issues"].([]any)
		if len(issues) == 0 {
			continue
		}
		texts := make([]string, 0, len(issues))
		for _, i := range issues {
			key, _ := i.(string)
			if key == "" {
				continue
			}
			text, known := nodeIssueText[key]
			if !known {
				// 未收录的类别原样显示名字
				text = key
			}
			texts = append(texts, text)
			slow = slow || key == "slow" || key == "overloaded"
		}
		if len(texts) == 0 {
			continue
		}
		parts = append(parts, fmt.Sprintf("%s（%s）", asString(n, "id"), strings.Join(texts, "、")))
	}
	if len(parts) == 0 {
		return append(diagnosis, fmt.Sprintf("%d 个压测节点表现一致，没有哪台压测机拖累整体结果", len(nodes))), suggestions
	}
	diagnosis = append(diagnosis, "压测节点异常："+strings.Join(parts, "；"))
	if slow {
		suggestions = append(suggestions, "延迟偏高或过载的节点会把整体 P95 拉高：检查该机到被测服务的网络（同机房、带宽）与自身负载，排除后复跑再下结论")
	} else {
		suggestions = append(suggestions, "失败偏多或发压偏少的节点：查看该节点日志，确认它到被测服务的连通性、DNS 与是否中途掉线重连")
	}
	return diagnosis, suggestions
}

// diagnoseBimodal 延迟双峰：平均值与 P95 落在两峰之间，描述的是不存在的请求
func diagnoseBimodal(diagnosis, suggestions []string, bm map[string]any) ([]string, []string) {
	rng := func(from, to float64) string {
		if to <= 0 {
			return fmt.Sprintf("> %gms", from)
		}
		return fmt.Sprintf("%g~%gms", from, to)
	}
	diagnosis = append(diagnosis, fmt.Sprintf("延迟呈双峰：%.1f%% 的请求在 %s，%.1f%% 在 %s，平均值与 P95 落在两峰之间，不代表任何一群请求",
		asFloat(bm, "low_share"), rng(asFloat(bm, "low_from_ms"), asFloat(bm, "low_to_ms")),
		asFloat(bm, "high_share"), rng(asFloat(bm, "high_from_ms"), asFloat(bm, "high_to_ms"))))
	suggestions = append(suggestions, "请求走了两条不同的路径：按接口拆开看是不是某个接口独占慢峰；同一接口内则排查缓存命中率、重试、连接池等待或某个慢依赖")
	return diagnosis, suggestions
}

// codeOnsets 4xx/5xx 状态码各自从第几秒开始出现，按出现先后排序，最多 5 个
//
// 口径与 statistics.CodeOnsets 一致（此处不引统计包，理由同 reportFileName）
func codeOnsets(report map[string]any) []map[string]any {
	ts, _ := report["timeseries"].(map[string]any)
	raw, _ := ts["points"].([]any)
	// 非对象元素跳过，起点取第一个有效点
	points := make([]map[string]any, 0, len(raw))
	for _, item := range raw {
		if p, ok := item.(map[string]any); ok {
			points = append(points, p)
		}
	}
	if len(points) == 0 {
		return nil
	}
	interval := max(asFloat(ts, "interval_sec"), 1)
	first := int64(asFloat(points[0], "t"))
	byCode := map[string]map[string]any{}
	var out []map[string]any
	for _, p := range points {
		codes, _ := p["codes"].(map[string]any)
		sec := interval
		if req, qps := asFloat(p, "req"), asFloat(p, "qps"); req > 0 && qps > 0 {
			sec = req / qps
		}
		for code, v := range codes {
			n, _ := v.(float64)
			c, err := strconv.Atoi(code)
			if err != nil || c < 400 || n <= 0 {
				continue
			}
			o, ok := byCode[code]
			if !ok {
				o = map[string]any{"code": c, "at_sec": int64(asFloat(p, "t")) - first, "total": uint64(0), "peak_per_sec": 0.0}
				byCode[code] = o
				out = append(out, o)
			}
			o["total"] = o["total"].(uint64) + uint64(n)
			o["peak_per_sec"] = max(o["peak_per_sec"].(float64), round2(n/sec))
		}
	}
	sort.SliceStable(out, func(i, j int) bool {
		ai, aj := out[i]["at_sec"].(int64), out[j]["at_sec"].(int64)
		if ai != aj {
			return ai < aj
		}
		return out[i]["code"].(int) < out[j]["code"].(int)
	})
	if len(out) > 5 {
		out = out[:5]
	}
	return out
}

// diagnoseCodes 错误状态码的结论：哪个码从第几秒开始出现；不是开头就有的，提示对照那一刻的服务端
func diagnoseCodes(diagnosis, suggestions []string, onsets []map[string]any) ([]string, []string) {
	parts := make([]string, 0, len(onsets))
	late := map[string]any(nil)
	for _, o := range onsets {
		parts = append(parts, fmt.Sprintf("%d 自第 %d 秒起出现（共 %d 次，峰值 %.1f/秒）", o["code"], o["at_sec"], o["total"], o["peak_per_sec"]))
		if late == nil && o["at_sec"].(int64) > 0 {
			late = o
		}
	}
	diagnosis = append(diagnosis, "错误状态码："+strings.Join(parts, "；"))
	if late != nil {
		suggestions = append(suggestions, fmt.Sprintf("%d 在压测进行到第 %d 秒才出现，说明是压力上来后才触发：对照那一刻的服务端连接池、线程池、限流配置与网关日志", late["code"], late["at_sec"]))
	}
	return diagnosis, suggestions
}

// checksBrief 汇总各接口的断言通过率，列出失败最多的 5 条；没有断言时返回 nil
//
// 口径与 statistics.SummarizeChecks 一致（此处不引统计包，理由同 reportFileName）
func checksBrief(report map[string]any) map[string]any {
	raw, _ := report["api_stats"].([]any)
	var pass, fail uint64
	rules := 0
	var failed []map[string]any
	for _, item := range raw {
		api, _ := item.(map[string]any)
		checks, _ := api["checks"].([]any)
		for _, c := range checks {
			check, _ := c.(map[string]any)
			if check == nil {
				continue
			}
			p, f := asUint(check, "pass"), asUint(check, "fail")
			pass += p
			fail += f
			rules++
			if f > 0 {
				failed = append(failed, map[string]any{
					"api":       asString(api, "name"),
					"check":     checkLabel(check),
					"fail":      f,
					"pass_rate": round2(asFloat(check, "pass_rate")),
				})
			}
		}
	}
	if pass+fail == 0 {
		return nil
	}
	sort.SliceStable(failed, func(i, j int) bool { return failed[i]["fail"].(uint64) > failed[j]["fail"].(uint64) })
	if len(failed) > 5 {
		failed = failed[:5]
	}
	return map[string]any{
		"rules":     rules,
		"total":     pass + fail,
		"fail":      fail,
		"pass_rate": round2(float64(pass) / float64(pass+fail) * 100),
		"failed":    failed,
	}
}

// checkLabel 断言的可读名称，口径与 statistics.CheckLabel 一致
func checkLabel(check map[string]any) string {
	if d := asString(check, "description"); d != "" {
		return d
	}
	parts := make([]string, 0, 3)
	for _, k := range []string{"type", "field", "operator"} {
		if v := asString(check, k); v != "" {
			parts = append(parts, v)
		}
	}
	return strings.Join(parts, " ")
}

// diagnoseChecks 断言的结论：先给整体通过率，有失败时点名失败最多的那条
func diagnoseChecks(diagnosis, suggestions []string, checks map[string]any) ([]string, []string) {
	diagnosis = append(diagnosis, fmt.Sprintf("断言 %d 条规则共执行 %d 次，通过率 %.2f%%",
		checks["rules"], checks["total"], checks["pass_rate"]))
	failed, _ := checks["failed"].([]map[string]any)
	if len(failed) == 0 {
		return diagnosis, suggestions
	}
	top := failed[0]
	suggestions = append(suggestions, fmt.Sprintf("断言失败最多的是 %s 接口的「%s」（失败 %d 次）：请求本身成功但返回内容不符合预期，查看该接口的失败明细对比实际返回",
		top["api"], top["check"], top["fail"]))
	return diagnosis, suggestions
}

// netBusyMbps 单方向峰值带宽超过这个值就提示可能是网络瓶颈：千兆网卡扣掉协议开销后实际约 940 Mbps
const netBusyMbps = 800.0

// diagnoseNet 网络吞吐接近千兆上限时提示带宽可能是瓶颈
func diagnoseNet(diagnosis, suggestions []string, net map[string]any) ([]string, []string) {
	rx, tx := asFloat(net, "peak_rx_bps")*8/1e6, asFloat(net, "peak_tx_bps")*8/1e6
	if max(rx, tx) < netBusyMbps {
		return diagnosis, suggestions
	}
	diagnosis = append(diagnosis, fmt.Sprintf("网络带宽峰值接收 %.0f Mbps、发送 %.0f Mbps，已接近千兆网卡上限；QPS 上不去或延迟上涨可能是带宽打满，而不是服务端处理能力不足", rx, tx))
	suggestions = append(suggestions, fmt.Sprintf("每请求平均接收 %.0f 字节：开启 gzip、精简返回字段，或把压测机换到更高带宽的网络、增加 Slave 分摊流量后复跑",
		asFloat(net, "avg_rx_per_req")))
	return diagnosis, suggestions
}

// diagnoseKnee 补充性能拐点的结论
func diagnoseKnee(diagnosis, suggestions []string, knee map[string]any) ([]string, []string) {
	if !asBool(knee, "found") {
		return append(diagnosis, fmt.Sprintf("全程没有出现拐点：P95 稳定在 %.0fms 附近，三秒平均峰值吞吐 %.2f QPS",
			asFloat(knee, "baseline_p95"), asFloat(knee, "peak_qps"))), suggestions
	}
	cause := fmt.Sprintf("P95 从 %.0fms 升到 %.0fms", asFloat(knee, "baseline_p95"), asFloat(knee, "p95"))
	if asString(knee, "reason") == "errors" {
		cause = fmt.Sprintf("错误率升到 %.2f%%", asFloat(knee, "err_rate"))
	}
	at := fmt.Sprintf("第 %d 秒", asInt(knee, "at_sec"))
	if vu := asUint(knee, "vu"); vu > 0 {
		at += fmt.Sprintf("（%d 并发）", vu)
	}
	if api := asString(knee, "api"); api != "" {
		if asString(knee, "reason") == "errors" {
			cause += fmt.Sprintf("，劣化最明显的接口是 %s（错误率 %.2f%% → %.2f%%）", api, asFloat(knee, "api_from"), asFloat(knee, "api_to"))
		} else {
			cause += fmt.Sprintf("，劣化最明显的接口是 %s（P95 %.0fms → %.0fms）", api, asFloat(knee, "api_from"), asFloat(knee, "api_to"))
		}
	}
	diagnosis = append(diagnosis, fmt.Sprintf("%s出现拐点：%s，拐点前稳定承载约 %.2f QPS", at, cause, asFloat(knee, "qps")))
	suggestions = append(suggestions, "把拐点前的吞吐当作当前容量上限；逐步加压时拐点即瓶颈出现的时刻，对照该时刻的服务端 CPU、连接池与慢查询定位")
	return diagnosis, suggestions
}

// diagnoseLoad 补充定速发压与耗时拆解的结论
//
// 发压不足放在最前：压测机没按计划发出请求时，延迟和吞吐都会偏乐观，后面的结论都要打折
func diagnoseLoad(diagnosis, suggestions []string, phases, pacing map[string]any) ([]string, []string) {
	scaled := asUint(pacing, "scaled")
	if asBool(pacing, "insufficient") {
		msg := fmt.Sprintf("发压不足：目标 %.0f QPS，实际 %.2f QPS，%.2f%% 的请求晚于计划时间发出（最大滞后 %.0fms）",
			asFloat(pacing, "target_qps"), asFloat(pacing, "achieved_qps"), asFloat(pacing, "steady_late_rate"),
			asFloat(pacing, "max_lag_ms"))
		// 稳态少发 = 总丢弃 - 预热期丢弃；数据异常（预热大于总数）时不出该句
		if dropped, warm := asUint(pacing, "dropped"), asUint(pacing, "warm_dropped"); dropped > warm {
			msg += fmt.Sprintf("，少发约 %d 个", dropped-warm)
		}
		advice := "设置 advanced.max_concurrency 让定速压测自动加并发，或手动加大并发（并发 ≥ 目标 QPS × 平均耗时秒数 × 1.5）/增加 Slave 后复跑，确认发压达标再看延迟"
		if scaled > 0 {
			msg += fmt.Sprintf("，已自动加并发 %d 个仍未追上", scaled)
			advice = "调高 advanced.max_concurrency 或增加 Slave 后复跑；若压测机 CPU 已经很高，加并发也无济于事，应加节点"
		}
		diagnosis = append([]string{msg + "；本轮延迟与吞吐偏乐观，不能当作目标负载下的结果"}, diagnosis...)
		suggestions = append([]string{advice}, suggestions...)
	} else if scaled > 0 {
		diagnosis = append(diagnosis, fmt.Sprintf("定速压测自动加并发 %d 个后追上了目标速率；追赶期迟发 %d 个，已排除在判定之外",
			scaled, asUint(pacing, "warm_late")))
	}
	if asBool(pacing, "omission") {
		diagnosis = append(diagnosis, fmt.Sprintf("协调遗漏：按计划发出时刻计 P99 为 %.2fms，比实测多 %.2fms；请求排队等待发出的时间没算进实测延迟，判断延迟应以 pacing.intended_p99_ms 为准",
			asFloat(pacing, "intended_p99_ms"), asFloat(pacing, "hidden_p99_ms")))
	}
	if asUint(phases, "samples") == 0 {
		return diagnosis, suggestions
	}
	names := []struct{ key, label string }{
		{"blocked_ms", "等待连接"}, {"dns_ms", "DNS 解析"}, {"connect_ms", "TCP 建连"}, {"tls_ms", "TLS 握手"},
		{"send_ms", "发送请求"}, {"wait_ms", "等待首字节"}, {"receive_ms", "接收响应"},
	}
	total, hotKey, hotLabel, hotVal := 0.0, "", "", 0.0
	for _, n := range names {
		v := asFloat(phases, n.key)
		total += v
		if v > hotVal {
			hotKey, hotLabel, hotVal = n.key, n.label, v
		}
	}
	if total <= 0 {
		return diagnosis, suggestions
	}
	diagnosis = append(diagnosis, fmt.Sprintf("耗时拆解：%s 占 %.0f%%（平均 %.2fms），连接复用率 %.2f%%",
		hotLabel, hotVal/total*100, hotVal, asFloat(phases, "conn_reuse_rate")))
	switch hotKey {
	case "wait_ms":
		suggestions = append(suggestions, "时间主要花在等服务端首字节：瓶颈在被测服务或其下游，去看服务端慢日志与依赖耗时")
	case "blocked_ms":
		suggestions = append(suggestions, "时间主要花在等空闲连接：压测端连接池不够用，调大连接数或降低并发后对照")
	case "dns_ms", "connect_ms", "tls_ms":
		suggestions = append(suggestions, "时间主要花在建连：检查是否关闭了长连接（复用率低）或网关频繁断开连接")
	case "receive_ms":
		suggestions = append(suggestions, "时间主要花在接收响应体：响应过大或带宽不足，考虑压缩或分页")
	}
	return diagnosis, suggestions
}
