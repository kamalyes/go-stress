/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-12-25 21:40:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-12-25 21:40:00
 * @FilePath: \go-stress\pkg\statistics\nodes.go
 * @Description: 分布式压测按节点对比：某台压测机网络差、过载或分到的量太少时单独点名
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package statistics

import (
	"slices"
	"strings"
)

// 节点异常的类别
const (
	NodeIssueSlow       = "slow"       // 延迟明显高于其他节点
	NodeIssueErrors     = "errors"     // 失败率明显高于其他节点
	NodeIssueOverloaded = "overloaded" // 压测机自身 CPU 或内存打满
	NodeIssueLight      = "light"      // 发出的请求明显少于平均
)

// 节点异常判定参数
const (
	// nodeSlowRatio 节点 P95 超过其他节点中位数的倍数
	nodeSlowRatio = 1.5
	// nodeSlowMinGapMs 且至少高出这么多毫秒：几毫秒级的接口里 1.5 倍可能只是 2ms 的抖动
	nodeSlowMinGapMs = 20.0
	// nodeErrorGap 节点失败率比其他节点中位数高出的百分点
	nodeErrorGap = 5.0
	// nodeLightRatio 节点请求数低于平均值的比例
	nodeLightRatio = 0.5
)

// NodeStat 单个压测节点的表现
type NodeStat struct {
	ID          string   `json:"id"`
	Requests    uint64   `json:"requests"`
	Failed      uint64   `json:"failed"`
	SuccessRate float64  `json:"success_rate"` // 成功率（百分比）
	Share       float64  `json:"share"`        // 占全部请求的比例（百分比）
	AvgMs       float64  `json:"avg_ms"`
	P50Ms       float64  `json:"p50_ms"`
	P95Ms       float64  `json:"p95_ms"`
	P99Ms       float64  `json:"p99_ms"`
	QPS         float64  `json:"qps"`
	CPUAvg      float64  `json:"cpu_avg,omitempty"` // 压测机平均 CPU（%）
	CPUMax      float64  `json:"cpu_max,omitempty"` // 压测机 CPU 峰值（%）
	MemMax      float64  `json:"mem_max,omitempty"` // 压测机内存峰值（%）
	Issues      []string `json:"issues,omitempty"`  // 异常类别，见 NodeIssue*
	// Overloaded 压测机过载，口径同 GeneratorResult.Overloaded；结论体现在 Issues 里，不单独输出
	Overloaded bool `json:"-"`
}

// FinalizeNodes 补全占比、按 ID 排序并标出异常节点；不足两个节点时没有可比性，返回 nil
//
// 每个节点都跟「其他节点」的中位数比，而不是跟全体：一台慢机会把全体的数拉高，
// 自己跟自己比就显得不那么慢了
func FinalizeNodes(nodes []NodeStat) []NodeStat {
	if len(nodes) < 2 {
		return nil
	}
	var total uint64
	for _, n := range nodes {
		total += n.Requests
	}
	if total == 0 {
		return nil
	}
	slices.SortFunc(nodes, func(a, b NodeStat) int { return strings.Compare(a.ID, b.ID) })
	avgReq := float64(total) / float64(len(nodes))
	for i := range nodes {
		n := &nodes[i]
		n.Share = float64(n.Requests) / float64(total) * 100
		n.Issues = nil
		others := make([]NodeStat, 0, len(nodes)-1)
		others = append(append(others, nodes[:i]...), nodes[i+1:]...)
		p95 := medianNode(others, func(o NodeStat) float64 { return o.P95Ms })
		if n.P95Ms > p95*nodeSlowRatio && n.P95Ms-p95 >= nodeSlowMinGapMs {
			n.Issues = append(n.Issues, NodeIssueSlow)
		}
		failRate := 100 - n.SuccessRate
		if n.Requests > 0 && failRate-medianNode(others, func(o NodeStat) float64 { return 100 - o.SuccessRate }) >= nodeErrorGap {
			n.Issues = append(n.Issues, NodeIssueErrors)
		}
		if n.Overloaded {
			n.Issues = append(n.Issues, NodeIssueOverloaded)
		}
		if float64(n.Requests) < avgReq*nodeLightRatio {
			n.Issues = append(n.Issues, NodeIssueLight)
		}
	}
	return nodes
}

// medianNode 取节点某项指标的中位数；偶数个时取中间两个的均值
func medianNode(nodes []NodeStat, value func(NodeStat) float64) float64 {
	if len(nodes) == 0 {
		return 0
	}
	vs := make([]float64, len(nodes))
	for i, n := range nodes {
		vs[i] = value(n)
	}
	slices.Sort(vs)
	mid := len(vs) / 2
	if len(vs)%2 == 1 {
		return vs[mid]
	}
	return (vs[mid-1] + vs[mid]) / 2
}

// NodeIssuesOf 有异常的节点，按异常条数从多到少
func NodeIssuesOf(nodes []NodeStat) []NodeStat {
	var out []NodeStat
	for _, n := range nodes {
		if len(n.Issues) > 0 {
			out = append(out, n)
		}
	}
	slices.SortStableFunc(out, func(a, b NodeStat) int { return len(b.Issues) - len(a.Issues) })
	return out
}
