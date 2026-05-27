/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-26 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-26 00:00:00
 * @FilePath: \go-stress\pkg\statistics\deliverable_test.go
 * @Description: 交付级报告单测：Markdown / docx 结构、语言切换、属性与证据落盘
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package statistics

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kamalyes/go-stress/pkg/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// sampleDeliverableReport 构造一份带目标、错误与证据的报告
func sampleDeliverableReport() *Report {
	return &Report{
		TotalRequests: 1000, SuccessRequests: 980, FailedRequests: 20, SuccessRate: 98,
		QPS: 125.5, AvgLatency: 30 * time.Millisecond, P95Latency: 120 * time.Millisecond,
		P99Latency: 300 * time.Millisecond, TotalTime: 8 * time.Second,
		StatusCodes: map[int]uint64{200: 980, 500: 20},
		Errors:      map[string]uint64{"context deadline exceeded": 20},
		ErrorGroups: []ErrorGroup{{Pattern: "db <timeout> & retry", Count: 20, Example: "db <timeout>"}},
		Goal: &GoalResult{
			Status: GoalStatusUnmet, Summary: "1/2 项目标未达成",
			Criteria: []ThresholdResult{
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
		RunID: "run-1", Protocol: "http", Concurrency: 50,
	}
}

// TestBuildMarkdownReport 中文交付报告包含摘要、目标、指标、证据与建议
func TestBuildMarkdownReport(t *testing.T) {
	report := sampleDeliverableReport()
	md := BuildMarkdownReport(report, DeliverableOptions{
		Language: ReportLangZhCN, Project: "订单服务", Issuer: "压测团队", Operator: "kamalyes",
	})
	assert.Contains(t, md, "# 压测交付报告")
	assert.Contains(t, md, "订单服务")
	assert.Contains(t, md, "压测团队")
	assert.Contains(t, md, "## 摘要结论")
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
	en := BuildMarkdownReport(report, DeliverableOptions{Language: ReportLangEn, Project: "orders"})
	assert.Contains(t, en, "# Load Test Report")
	assert.Contains(t, en, "Goal Unmet")
	assert.Contains(t, en, "Recommendations")

	tw := BuildMarkdownReport(report, DeliverableOptions{Language: ReportLangZhTW})
	assert.Contains(t, tw, "# 壓測交付報告")
	assert.Contains(t, tw, "目標未達成")

	// 未知语言回落简体；空报告不 panic
	fallback := BuildMarkdownReport(nil, DeliverableOptions{Language: "xx"})
	assert.Contains(t, fallback, "# 压测交付报告")
	assert.Contains(t, fallback, "未配置目标")
}

// TestRecommendations 建议按可观测事实生成：超时、4xx、无异常
func TestRecommendations(t *testing.T) {
	timeout := recommendations(&Report{
		Errors: map[string]uint64{"context deadline exceeded": 3},
	})
	require.NotEmpty(t, timeout)
	assert.Contains(t, strings.Join(timeout, "\n"), "超时")

	client := recommendations(&Report{StatusCodes: map[int]uint64{401: 5}})
	assert.Contains(t, strings.Join(client, "\n"), "4xx")

	healthy := recommendations(&Report{TotalRequests: 10, SuccessRequests: 10})
	require.Len(t, healthy, 1)
	assert.Contains(t, healthy[0], "未发现")
	assert.Nil(t, recommendations(nil))
}

// TestBuildDocxReport 生成的 docx 是合法 zip，含所需部件且 XML 均可解析
func TestBuildDocxReport(t *testing.T) {
	report := sampleDeliverableReport()
	data, err := BuildDocxReport(report, DeliverableOptions{
		Language: ReportLangZhCN, Project: "订单服务", Issuer: "压测团队", Operator: "kamalyes",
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
	assert.Contains(t, document, "http_req_failed")
	assert.Contains(t, document, "db &lt;timeout&gt; &amp; retry")
	assert.Contains(t, document, "TOC \\o")
	assert.Contains(t, document, "curl -X POST")
	assert.Contains(t, files["word/footer1.xml"], "PAGE")

	// 英文版本标题不同
	enData, err := BuildDocxReport(report, DeliverableOptions{Language: ReportLangEn})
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

	_, err = BuildDocxReport(nil, DeliverableOptions{})
	assert.Error(t, err)
}

// TestExportDeliverableAndLoad 导出 Markdown 与 docx 到目录，并可重新读取报告
func TestExportDeliverableAndLoad(t *testing.T) {
	dir := t.TempDir()
	report := sampleDeliverableReport()

	// 先写 report.json 供 LoadReportFile 读取
	require.NoError(t, writeReportJSON(report, filepath.Join(dir, ArtifactJSON)))
	loaded, err := LoadReportFile(filepath.Join(dir, ArtifactJSON))
	require.NoError(t, err)
	assert.Equal(t, report.TotalRequests, loaded.TotalRequests)

	mdPath, docxPath, err := ExportDeliverable(report, dir, DeliverableOptions{Project: "订单服务"})
	require.NoError(t, err)
	mdData, err := os.ReadFile(mdPath)
	require.NoError(t, err)
	assert.Contains(t, string(mdData), "订单服务")
	docxData, err := os.ReadFile(docxPath)
	require.NoError(t, err)
	assert.Greater(t, len(docxData), 1000)

	_, _, err = ExportDeliverable(nil, dir, DeliverableOptions{})
	assert.Error(t, err)
	_, err = LoadReportFile(filepath.Join(dir, "missing.json"))
	assert.Error(t, err)
	require.NoError(t, os.WriteFile(filepath.Join(dir, "bad.json"), []byte("{bad"), 0o600))
	_, err = LoadReportFile(filepath.Join(dir, "bad.json"))
	assert.Error(t, err)
}
