/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\pkg\statistics\deliverable\markdown_test.go
 * @Description: 测试 deliverable_markdown.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package deliverable

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/kamalyes/go-stress/pkg/statistics"
	"github.com/kamalyes/go-stress/pkg/types"
	"github.com/stretchr/testify/assert"
)

// TestBuildMarkdownReportSummaryLines 摘要里的熔断、发压不足、协调遗漏、过载、事务、容量行
func TestBuildMarkdownReportSummaryLines(t *testing.T) {
	_, s := stringsFor(LangZhCN)
	report := &statistics.Report{
		TotalRequests: 100, SuccessRate: 99.5, QPS: 12.345, P95Latency: 40 * time.Millisecond,
		P99Latency: 50 * time.Millisecond,
		Aborted:    &statistics.AbortInfo{Reason: "错误率超线"},
		Pacing: &statistics.PacingResult{
			Insufficient: true, Dropped: 30, WarmDropped: 10, SteadyLateRate: 12.5, Scaled: 4,
			Omission: true, IntendedP99Ms: 80, HiddenP99Ms: 30,
		},
		Generator:    &statistics.GeneratorResult{Overloaded: true, CPUAvg: 90, CPUMax: 99, HotRate: 70, MemMax: 40},
		Transactions: &statistics.TransactionResult{Steps: 3, Total: 20, SuccessRate: 95, TPS: 2, AvgMs: 10, P95Ms: 20, P99Ms: 30},
		Capacity:     &statistics.CapacityResult{PeakVU: 50, PeakQPS: 900, R2: 0.98},
	}
	md := BuildMarkdown(report, Options{})

	pacing := fmt.Sprintf(s.PacingDetail, uint64(20), 12.5) + fmt.Sprintf(s.PacingScaled, uint64(4))
	assert.Contains(t, md, "- "+s.VerdictAborted+"：错误率超线\n")
	assert.Contains(t, md, "- "+s.VerdictPacing+"："+pacing+"\n")
	assert.Contains(t, md, "- "+s.OmissionLabel+"："+fmt.Sprintf(s.OmissionDetail, 80.0, 50.0, 30.0))
	assert.Contains(t, md, "- "+s.VerdictGenerator+"："+fmt.Sprintf(s.GeneratorDetail, 90.0, 99.0, 70.0, 40.0))
	assert.Contains(t, md, "- "+s.TxnLabel+"："+fmt.Sprintf(s.TxnDetail, 3, uint64(20), 95.0, 2.0, 10.0, 20.0, 30.0))
	assert.Contains(t, md, "- "+s.CapLabel+"："+fmt.Sprintf(s.CapNearPeak, 50.0, 900.0)+"（USL R² 0.98）")
	assert.Contains(t, md, "- 总请求数：100\n")
	assert.Contains(t, md, "- 成功率：99.50%\n")
	assert.Contains(t, md, "- QPS：12.35\n")
	assert.Contains(t, md, "- P95 耗时：40ms\n")
	// 未配置目标时摘要显示未配置
	assert.Contains(t, md, "- "+s.GoalSection+"："+goalStatusLabel(nil, s)+"\n")
	// 未配置目标没有闸门表
	assert.NotContains(t, md, "## "+s.GoalSection)
}

// TestBuildMarkdownReportCapacityVariants 容量三种结论各走各的文案
func TestBuildMarkdownReportCapacityVariants(t *testing.T) {
	_, s := stringsFor(LangEn)
	tests := []struct {
		name string
		cap  *statistics.CapacityResult
		want string
	}{
		{"回落", &statistics.CapacityResult{Retrograde: true, PeakVU: 40, PeakQPS: 800, MaxVU: 60}, fmt.Sprintf(s.CapRetrograde, 40.0, 800.0, uint64(60))},
		{"外推", &statistics.CapacityResult{Extrapolated: true, MaxVU: 20, MaxQPS: 300, PeakQPS: 1000}, fmt.Sprintf(s.CapExtrapolated, uint64(20), 300.0, 1000.0)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			md := BuildMarkdown(&statistics.Report{Capacity: tt.cap}, Options{Language: LangEn})
			assert.Contains(t, md, "- "+s.CapLabel+": "+tt.want+" (USL R² 0.00)\n", "英文用半角冒号与括号")
		})
	}
}

// TestBuildMarkdownReportTables Apdex 行、无分组时按错误映射出表、表格单元转义
func TestBuildMarkdownReportTables(t *testing.T) {
	report := &statistics.Report{
		TotalRequests: 10, FailedRequests: 2, TotalTime: 3 * time.Second,
		Apdex:  &statistics.ApdexResult{TMs: 100, Score: 0.9, Satisfied: 8, Tolerating: 1, Frustrated: 1},
		Errors: map[string]uint64{"bad|pipe\nline": 2},
		APIStats: []statistics.APIStat{
			{Name: "a|b", Method: "GET", Requests: 10, SuccessRate: 80, QPS: 3.333, AvgMs: 1, P95Ms: 2, P99Ms: 3},
		},
		Execution: &statistics.ExecutionInfo{Target: "http://x|y"},
	}
	md := BuildMarkdown(report, Options{Project: "订单", Issuer: "iss", Operator: "op"})
	assert.Contains(t, md, "| Apdex | 0.90（T=100ms，8/1/1） |\n")
	assert.Contains(t, md, "| bad\\|pipe line | 2 | - |\n")
	assert.Contains(t, md, "| a\\|b | GET | 10 | 0 | 80.00% | 3.33 | 1.00 ms | 2.00 ms | 3.00 ms |\n")
	assert.Contains(t, md, "| 目标地址 | http://x\\|y |")
	assert.Contains(t, md, "| 失败请求数 | 2 |\n")
	assert.Contains(t, md, "| 测试时长 | 3s |\n")
	assert.Contains(t, md, "| 项目 | 订单 |\n")
	assert.Contains(t, md, "| 出具方 | iss |\n")
	assert.Contains(t, md, "| 执行人 | op |\n")
	// 表头分隔与列数一致
	assert.Contains(t, md, "|"+strings.Repeat("---|", 9)+"\n")
}

// TestBuildMarkdownReportEvidenceLimit 失败证据最多 5 条，无 curl 时不输出复现命令
func TestBuildMarkdownReportEvidenceLimit(t *testing.T) {
	samples := make([]*types.RequestResult, 7)
	for i := range samples {
		samples[i] = &types.RequestResult{Method: "GET", URL: fmt.Sprintf("http://h/%d", i), StatusCode: 502, Duration: time.Second}
	}
	samples[0].ErrorMsg = "boom|x"
	md := BuildMarkdown(&statistics.Report{FailureSamples: samples}, Options{})
	assert.Contains(t, md, "### #5 GET http://h/4")
	assert.NotContains(t, md, "### #6")
	assert.Contains(t, md, "- 状态码：502；耗时：1s；trace_id：-\n")
	assert.Contains(t, md, "- 错误：boom\\|x\n")
	assert.NotContains(t, md, "```bash")
}

// TestBuildMarkdownReportAppendix 附录带 RunID、协议、并发、跳过数与运行模式
func TestBuildMarkdownReportAppendix(t *testing.T) {
	md := BuildMarkdown(&statistics.Report{RunID: "r-9", Protocol: "grpc", Concurrency: 7, SkippedRequests: 3, RunMode: "master"}, Options{})
	assert.Contains(t, md, "- RunID：r-9\n")
	assert.Contains(t, md, "- 协议：grpc；并发：7\n")
	assert.Contains(t, md, "- 跳过请求数：3；")
	assert.Contains(t, md, "- 运行模式：分布式 Master\n")
	// 章节顺序：执行环境在摘要之前，附录在最后
	assert.Less(t, strings.Index(md, "## 执行环境与配置"), strings.Index(md, "## 摘要结论"))
	assert.Less(t, strings.Index(md, "## 修复建议"), strings.Index(md, "## 附录"))
}

// TestBuildMarkdownLocalizedNoSimplified 英文与繁体 Markdown 不混入简体：结论速览、证据、附录、Apdex、节点列表都走文案表
func TestBuildMarkdownLocalizedNoSimplified(t *testing.T) {
	report := localizedFixtureReport()
	en := BuildMarkdown(report, Options{Language: LangEn})
	assertLocalizedText(t, LangEn, en)
	assert.NotContains(t, en, "## 结论速览")
	assert.Contains(t, en, "- Status 502; duration 1s; trace_id t-1\n")
	assert.Contains(t, en, "- Assertion failed: id mismatch\n")
	assert.Contains(t, en, "- Protocol: http; Concurrency: 8\n")
	assert.Contains(t, en, "- Skipped requests: 1; Generated At: ")
	assert.Contains(t, en, "| Apdex | 0.70 (T=100ms, 7/1/2) |")
	assert.Contains(t, en, "and others (13 nodes in total)")
	assert.Contains(t, en, "(USL R² 0.90)\n")

	tw := BuildMarkdown(report, Options{Language: LangZhTW})
	assertLocalizedText(t, LangZhTW, tw)
	assert.Contains(t, tw, "## 失敗證據")
	assert.Contains(t, tw, "- 狀態碼：502；耗時：1s；trace_id：t-1\n")
	assert.Contains(t, tw, "- 斷言未通過：id mismatch\n")
	assert.Contains(t, tw, "## 附錄")
	assert.Contains(t, tw, "- 協定：http；併發：8\n")
	assert.Contains(t, tw, "- 跳過請求數：1；產生時間：")
	assert.Contains(t, tw, "等共 13 個節點")
	assert.Contains(t, tw, "出現 3 次逾時（read timeout）")
	assert.NotContains(t, tw, "結論速覽", "HumanizeReport 只有简体叙述，繁体不输出该节")

	// 简体仍输出结论速览
	cn := BuildMarkdown(report, Options{Language: LangZhCN})
	assert.Contains(t, cn, "## 结论速览\n")
	assert.Contains(t, cn, "- 发现：")
}

// TestBuildMarkdownEscapesMetaAndNarrative 项目、出具方、执行人与结论速览条目里的竖线、换行被转义
func TestBuildMarkdownEscapesMetaAndNarrative(t *testing.T) {
	md := BuildMarkdown(&statistics.Report{TotalRequests: 1}, Options{Project: "p|q", Issuer: "a\nb", Operator: "x|y"})
	assert.Contains(t, md, "| 项目 | p\\|q |\n")
	assert.Contains(t, md, "| 出具方 | a b |\n")
	assert.Contains(t, md, "| 执行人 | x\\|y |\n")

	md = BuildMarkdown(&statistics.Report{FailedRequests: 2, TotalRequests: 10, Errors: map[string]uint64{"bad|pipe\nline": 2}}, Options{})
	section := md[strings.Index(md, "## 结论速览"):]
	section = section[:strings.Index(section, "\n\n## ")]
	assert.Contains(t, section, "bad\\|pipe line")
	for _, line := range strings.Split(section, "\n")[2:] {
		assert.True(t, strings.HasPrefix(line, "- "), "列表被换行打断: %q", line)
	}
}
