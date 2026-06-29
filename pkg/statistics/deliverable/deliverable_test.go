/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-26 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-26 00:00:00
 * @FilePath: \go-stress\pkg\statistics\deliverable\deliverable_test.go
 * @Description: 交付级报告单测：Markdown / docx 结构、语言切换、属性与证据落盘
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package deliverable

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"encoding/xml"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kamalyes/go-stress/pkg/statistics"
	"github.com/kamalyes/go-stress/pkg/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// sampleDeliverableReport 构造一份带目标、错误与证据的报告
func sampleDeliverableReport() *statistics.Report {
	return &statistics.Report{
		TotalRequests: 1000, SuccessRequests: 980, FailedRequests: 20, SuccessRate: 98,
		QPS: 125.5, AvgLatency: 30 * time.Millisecond, P95Latency: 120 * time.Millisecond,
		P99Latency: 300 * time.Millisecond, TotalTime: 8 * time.Second,
		StatusCodes: map[int]uint64{200: 980, 500: 20},
		Errors:      map[string]uint64{"context deadline exceeded": 20},
		ErrorGroups: []statistics.ErrorGroup{{Pattern: "db <timeout> & retry", Count: 20, Example: "db <timeout>"}},
		Goal: &statistics.GoalResult{
			Status: statistics.GoalStatusUnmet, Summary: "1/2 项目标未达成",
			Criteria: []statistics.ThresholdResult{
				{Metric: "http_req_duration", Condition: "p(95)<300", Actual: 120, Passed: true},
				{Metric: "http_req_failed", Condition: "rate<0.01", Actual: 0.02, Passed: false},
			},
		},
		FailureSamples: []*types.RequestResult{{
			Method: "POST", URL: "https://api.example.com/orders", StatusCode: 500,
			Duration: 1500 * time.Millisecond, TraceID: "trace-1", ErrorMsg: "server error",
			Verifications: []types.VerificationResult{{Type: "JSONPATH", Success: false, Message: "id 不匹配"}},
			Curl:          "curl -X POST 'https://api.example.com/orders' --data-raw '{\"a\":1}'",
		}},
		RunID: "run-1", Protocol: "http", Concurrency: 200,
		APIStats: []statistics.APIStat{
			{Name: "下单", Method: "POST", URL: "https://api.example.com/orders", Requests: 600, Success: 590, Failed: 10, SuccessRate: 98.33, AvgMs: 90, P95Ms: 130, P99Ms: 400, QPS: 20},
			{Name: "查询订单", Method: "GET", URL: "https://api.example.com/orders/1", Requests: 400, Success: 390, Failed: 10, SuccessRate: 97.5, AvgMs: 80, P95Ms: 110, P99Ms: 350, QPS: 13.33},
		},
		Execution: &statistics.ExecutionInfo{
			Mode: "master", BinaryVersion: "v1.2.3", MasterVersion: "v1.2.3",
			MasterHTTPPort: 8080, MasterGRPCPort: 9090, WorkersPerSlave: 50, MinSlaveCount: 2,
			WorkerCount: 200, NodeCount: 4, WorkersPerNode: 50, Nodes: []string{"slave-1", "slave-2", "slave-3", "slave-4"},
			Target: "https://api.example.com", APICount: 2, RampUp: 5 * time.Second, Timeout: 10 * time.Second,
			StartedAt: time.Now().Add(-8 * time.Second), CompletedAt: time.Now(),
			HeartbeatInterval: 5 * time.Second, HeartbeatTimeout: 15 * time.Second, MaxFailures: 3,
		},
	}
}

// TestBuildMarkdownReport 中文交付报告包含摘要、目标、指标、证据与建议
func TestBuildMarkdownReport(t *testing.T) {
	report := sampleDeliverableReport()
	md := BuildMarkdown(report, Options{
		Language: LangZhCN, Project: "订单服务", Issuer: "压测团队", Operator: "kamalyes",
	})
	assert.Contains(t, md, "# 压测交付报告")
	assert.Contains(t, md, "订单服务")
	assert.Contains(t, md, "压测团队")
	assert.Contains(t, md, "## 摘要结论")
	assert.Contains(t, md, "## 执行环境与配置")
	assert.Contains(t, md, "| Worker 总数 | 200 |")
	assert.Contains(t, md, "| 节点数 | 4 |")
	assert.Contains(t, md, "| Master 监听端口 | HTTP :8080 / gRPC :9090 |")
	assert.Contains(t, md, "| 每 Slave Worker | 50 |")
	assert.Contains(t, md, "| 最小 Slave 数 | 2 |")
	assert.Contains(t, md, "## 延迟分布")
	assert.Contains(t, md, "## 接口统计明细")
	assert.Contains(t, md, "| 下单 | POST | 600 | 10 | 98.33% |")
	assert.Contains(t, md, "## 状态码分布")
	assert.Contains(t, md, "| 500 | 20 | 2.00% |")
	assert.Contains(t, md, "目标未达成：1/2 项目标未达成")
	assert.Contains(t, md, "## 目标闸门")
	assert.Contains(t, md, "| http_req_failed | rate<0.01 | 0.02 | 未通过 |")
	assert.Contains(t, md, "## 核心指标")
	assert.Contains(t, md, "## 错误统计")
	assert.Contains(t, md, `db <timeout> & retry`)
	assert.Contains(t, md, "## 失败证据")
	assert.Contains(t, md, "curl -X POST")
	assert.Contains(t, md, "## 修复建议")
	assert.Contains(t, md, "存在 20 个 5xx 响应")
	assert.Contains(t, md, "未达标项 http_req_failed rate<0.01")
	assert.Contains(t, md, "run-1")

	// 英文与繁体切换
	en := BuildMarkdown(report, Options{Language: LangEn, Project: "orders"})
	assert.Contains(t, en, "# Load Test Report")
	assert.Contains(t, en, "Goal Unmet")
	assert.Contains(t, en, "Recommendations")

	tw := BuildMarkdown(report, Options{Language: LangZhTW})
	assert.Contains(t, tw, "# 壓測交付報告")
	assert.Contains(t, tw, "目標未達成")

	// 未知语言回落简体；空报告不 panic
	fallback := BuildMarkdown(nil, Options{Language: "xx"})
	assert.Contains(t, fallback, "# 压测交付报告")
	assert.Contains(t, fallback, "未配置目标")
}

// TestBuildDocxReport 生成的 docx 是合法 zip，含所需部件且 XML 均可解析
func TestBuildDocxReport(t *testing.T) {
	report := sampleDeliverableReport()
	data, err := BuildDocx(report, Options{
		Language: LangZhCN, Project: "订单服务", Issuer: "压测团队", Operator: "kamalyes",
	})
	require.NoError(t, err)
	require.NotEmpty(t, data)

	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	require.NoError(t, err)
	files := make(map[string]string, len(reader.File))
	for _, file := range reader.File {
		rc, openErr := file.Open()
		require.NoError(t, openErr)
		content, readErr := io.ReadAll(rc)
		require.NoError(t, readErr)
		require.NoError(t, rc.Close())
		files[file.Name] = string(content)
	}
	for _, name := range []string{
		"[Content_Types].xml", "_rels/.rels", "word/_rels/document.xml.rels",
		"word/document.xml", "word/styles.xml", "word/footer1.xml",
		"docProps/core.xml", "docProps/app.xml",
	} {
		assert.Contains(t, files, name, "缺少部件 %s", name)
		if strings.HasSuffix(name, ".xml") || strings.HasSuffix(name, ".rels") {
			decoder := xml.NewDecoder(strings.NewReader(files[name]))
			for {
				_, decodeErr := decoder.Token()
				if decodeErr == io.EOF {
					break
				}
				require.NoError(t, decodeErr, "部件 %s XML 非法", name)
			}
		}
	}
	document := files["word/document.xml"]
	assert.Contains(t, document, "压测交付报告")
	assert.Contains(t, document, "订单服务")
	assert.Contains(t, document, "目标未达成")
	assert.Contains(t, document, "执行环境与配置")
	assert.Contains(t, document, "Master 监听端口")
	assert.Contains(t, document, "HTTP :8080 / gRPC :9090")
	assert.Contains(t, document, "接口统计明细")
	assert.Contains(t, document, "延迟分布")
	assert.Contains(t, document, "状态码分布")
	assert.Contains(t, document, "http_req_failed")
	assert.Contains(t, document, "db &lt;timeout&gt; &amp; retry")
	assert.Contains(t, document, "TOC \\o")
	assert.Contains(t, document, "curl -X POST")
	assert.Contains(t, files["word/footer1.xml"], "PAGE")

	// 英文版本标题不同
	enData, err := BuildDocx(report, Options{Language: LangEn})
	require.NoError(t, err)
	enReader, err := zip.NewReader(bytes.NewReader(enData), int64(len(enData)))
	require.NoError(t, err)
	foundTitle := false
	for _, file := range enReader.File {
		if file.Name != "word/document.xml" {
			continue
		}
		rc, openErr := file.Open()
		require.NoError(t, openErr)
		content, readErr := io.ReadAll(rc)
		require.NoError(t, readErr)
		require.NoError(t, rc.Close())
		foundTitle = strings.Contains(string(content), "Load Test Report")
	}
	assert.True(t, foundTitle)

	_, err = BuildDocx(nil, Options{})
	assert.Error(t, err)
}

// TestBuildPDFReport PDF 结构合法，包含中文字体资源与可被解析的对象表
func TestBuildPDFReport(t *testing.T) {
	report := sampleDeliverableReport()
	data, err := BuildPDF(report, Options{
		Language: LangZhCN, Project: "订单服务", Issuer: "压测团队", Operator: "kamalyes",
	})
	require.NoError(t, err)
	require.NotEmpty(t, data)
	assert.True(t, bytes.HasPrefix(data, []byte("%PDF-1.4")))
	assert.True(t, bytes.HasSuffix(data, []byte("%%EOF\n")))
	text := string(data)
	assert.Contains(t, text, "/BaseFont /STSong-Light")
	assert.Contains(t, text, "/Encoding /UniGB-UCS2-H")
	assert.Contains(t, text, "/Type /Catalog")
	assert.Contains(t, text, "/Info 6 0 R")
	assert.Contains(t, text, "xref")
	assert.Contains(t, text, "startxref")
	assert.Contains(t, text, "stream")
	assert.Contains(t, text, "endstream")
	// 中文与英文混排均应转成 UTF-16BE 十六进制串
	assert.Contains(t, text, pdfHex("压测交付报告"))
	assert.Contains(t, text, pdfHex("分布式 Master"))
	// 对象数量：固定 6 个 + 每页 2 个
	assert.Contains(t, text, "/Type /Pages")
	_, err = BuildPDF(nil, Options{})
	assert.Error(t, err)
}

// TestReportJSONUnmarshalLatencyCompatibility 报告 JSON 往返后耗时单位一致，兼容旧版纳秒整数
func TestReportJSONUnmarshalLatencyCompatibility(t *testing.T) {
	report := sampleDeliverableReport()
	data, err := json.Marshal(report)
	require.NoError(t, err)
	assert.Contains(t, string(data), `"avg_latency":30`)

	var decoded statistics.Report
	require.NoError(t, json.Unmarshal(data, &decoded))
	assert.Equal(t, report.AvgLatency, decoded.AvgLatency)
	assert.Equal(t, report.P95Latency, decoded.P95Latency)
	assert.Equal(t, report.P99Latency, decoded.P99Latency)
	assert.Equal(t, report.TotalTime, decoded.TotalTime)

	// 兼容旧数据：整数代表纳秒，小数代表毫秒
	var legacy statistics.Report
	require.NoError(t, json.Unmarshal([]byte(`{"avg_latency":55731882,"p95_latency":50.5,"min_latency":0}`), &legacy))
	assert.Equal(t, 55731882*time.Nanosecond, legacy.AvgLatency)
	assert.Equal(t, 50500*time.Microsecond, legacy.P95Latency)
	assert.Zero(t, legacy.MinLatency)
}

// TestExportDeliverableAndLoad 导出 Markdown 与 docx 到目录，并可重新读取报告
func TestExportDeliverableAndLoad(t *testing.T) {
	dir := t.TempDir()
	report := sampleDeliverableReport()

	// 先写 report.json 供 LoadReportFile 读取
	require.NoError(t, statistics.WriteReportJSON(report, filepath.Join(dir, statistics.ArtifactJSON)))
	loaded, err := statistics.LoadReportFile(filepath.Join(dir, statistics.ArtifactJSON))
	require.NoError(t, err)
	assert.Equal(t, report.TotalRequests, loaded.TotalRequests)

	mdPath, docxPath, err := Export(report, dir, Options{Project: "订单服务"})
	require.NoError(t, err)
	mdData, err := os.ReadFile(mdPath)
	require.NoError(t, err)
	assert.Contains(t, string(mdData), "订单服务")
	docxData, err := os.ReadFile(docxPath)
	require.NoError(t, err)
	assert.Greater(t, len(docxData), 1000)
	pdfData, err := os.ReadFile(filepath.Join(dir, ArtifactPDF))
	require.NoError(t, err)
	assert.True(t, bytes.HasPrefix(pdfData, []byte("%PDF-1.4")))

	_, _, err = Export(nil, dir, Options{})
	assert.Error(t, err)
	_, err = statistics.LoadReportFile(filepath.Join(dir, "missing.json"))
	assert.Error(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "bad.json"), []byte("{bad"), 0o600))
	_, err = statistics.LoadReportFile(filepath.Join(dir, "bad.json"))
	assert.Error(t, err)
}

func TestErrTimeLine(t *testing.T) {
	lanes := []statistics.ErrorTimeline{
		{Pattern: "context deadline exceeded", Kind: statistics.ErrorKindLate, FirstSec: 60, LastSec: 99, PeakPerSec: 7, FirstVU: 70},
		{Pattern: "HTTP <n>", Example: "HTTP 503", Kind: statistics.ErrorKindContinuous, FirstSec: 0, LastSec: 99, PeakPerSec: 2, FirstVU: 10},
		{Pattern: "no kind", FirstSec: 1, LastSec: 2},
	}
	for _, lang := range []string{LangZhCN, LangZhTW, LangEn} {
		_, s := stringsFor(lang)
		line := errTimeLine(s, lanes)
		assert.Contains(t, line, "context deadline exceeded", lang)
		assert.Contains(t, line, "70", "中途出现的写明首次出现时的并发："+lang)
		assert.NotContains(t, line, "no kind", "没有形态的不写："+lang)
	}
	_, s := stringsFor(LangZhCN)
	assert.Equal(t, "context deadline exceeded：中途出现后持续到结束，第 60～99 秒，峰值 7.0/秒，首次出现时并发 70；HTTP 503：大部分时间都在出，第 0～99 秒，峰值 2.0/秒", errTimeLine(s, lanes))
	assert.Empty(t, errTimeLine(s, nil))
}

func TestMarkdownReportContainsNarrativeSection(t *testing.T) {
	report := &statistics.Report{
		TotalRequests:  10,
		FailedRequests: 2,
		SuccessRate:    80,
		QPS:            5,
		P95Latency:     100 * time.Millisecond,
		P99Latency:     500 * time.Millisecond,
		Errors:         map[string]uint64{"connection refused": 2},
	}
	md := BuildMarkdown(report, Options{Language: LangZhCN})
	assert.Contains(t, md, "## 结论速览")
	assert.Contains(t, md, "未达标")
	assert.Contains(t, md, "连接被拒或被重置")
}

// TestOmissionLineLanguages 协调遗漏明显时交付文档点出校正后 P99，三种语言都有
func TestOmissionLineLanguages(t *testing.T) {
	report := &statistics.Report{TotalRequests: 100, P99Latency: 50 * time.Millisecond,
		Pacing: &statistics.PacingResult{Issued: 100, TargetQPS: 100, IntendedP99Ms: 230, HiddenP99Ms: 180, Omission: true}}
	zh := BuildMarkdown(report, Options{Language: LangZhCN})
	assert.Contains(t, zh, "协调遗漏：按计划发出时刻计 P99 为 230.00ms，实测 50.00ms（多 180.00ms）")
	assert.Contains(t, BuildMarkdown(report, Options{Language: LangEn}), "Coordinated omission")
	assert.Contains(t, BuildMarkdown(report, Options{Language: LangZhTW}), "協調遺漏")

	report.Pacing.Omission = false
	assert.NotContains(t, BuildMarkdown(report, Options{Language: LangZhCN}), "协调遗漏")
}

// TestRendezvousLineLanguages 交付文档：到齐的说明人数与批数，凑不齐的点名，三种语言都有
func TestRendezvousLineLanguages(t *testing.T) {
	list := []statistics.RendezvousResult{
		{API: "buy", Size: 200, Batches: 12, FullRate: 100, AvgGatherMs: 35},
		{API: "pay", Size: 50, Batches: 10, FullRate: 60, TimedOut: 4, Weak: true},
	}
	_, cn := stringsFor(LangZhCN)
	_, en := stringsFor(LangEn)
	_, tw := stringsFor(LangZhTW)
	assert.Equal(t, "buy 每批 200 人同时放行，共 12 批（平均集合 35ms）；pay 只有 60% 的批次凑齐（4 批超时放行）：并发不够或前面的接口太慢，尖峰没压到配置人数", rendezvousLine(cn, list))
	assert.Contains(t, rendezvousLine(en, list), "buy released 200 VUs together in 12 batches")
	assert.Contains(t, rendezvousLine(tw, list), "湊齊")
	assert.Empty(t, rendezvousLine(cn, nil))

	md := BuildMarkdown(&statistics.Report{TotalRequests: 10, Rendezvous: list}, Options{Language: LangZhCN})
	assert.Contains(t, md, "- 集合点：buy 每批 200 人")
}

// TestKneeLineWorstAPI 拐点归因到具体接口时，交付文案带上该接口的前后取值
func TestKneeLineWorstAPI(t *testing.T) {
	k := &statistics.KneeResult{Found: true, Reason: "latency", AtSec: 9, BaselineP95: 20, P95: 300, QPS: 900, API: "order", APIFrom: 30, APITo: 400}
	_, zh := stringsFor(LangZhCN)
	assert.Contains(t, kneeLine(zh, k), "劣化最明显的接口是 order（P95 30ms → 400ms）")
}
