/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\pkg\statistics\deliverable\rows_test.go
 * @Description: 测试 deliverable_rows.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package deliverable

import (
	"fmt"
	"testing"
	"time"

	"github.com/kamalyes/go-stress/pkg/statistics"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestFallbackTextAndPickNonEmpty 空白兜底与取首个非空
func TestFallbackTextAndPickNonEmpty(t *testing.T) {
	assert.Equal(t, "-", fallbackText("", "-"))
	assert.Equal(t, "-", fallbackText("  \t", "-"))
	assert.Equal(t, " a ", fallbackText(" a ", "-"))

	assert.Equal(t, "b", pickNonEmpty("", "  ", "b", "c"))
	assert.Equal(t, "", pickNonEmpty())
	assert.Equal(t, "", pickNonEmpty(" ", ""))
}

// TestEscapeMarkdown 竖线转义，换行折成空格
func TestEscapeMarkdown(t *testing.T) {
	assert.Equal(t, `a\|b c d`, escapeMarkdown("a|b\nc\rd"))
	assert.Equal(t, "plain", escapeMarkdown("plain"))
}

// TestModeDisplay 运行模式文案，执行信息优先于报告字段
func TestModeDisplay(t *testing.T) {
	_, s := stringsFor(LangZhCN)
	tests := []struct {
		name   string
		report *statistics.Report
		want   string
	}{
		{"空为单机", &statistics.Report{}, s.ModeStandalone},
		{"cli 为单机", &statistics.Report{RunMode: "cli"}, s.ModeStandalone},
		{"file 为单机", &statistics.Report{RunMode: "file"}, s.ModeStandalone},
		{"master 大小写", &statistics.Report{RunMode: " MASTER "}, s.ModeMaster},
		{"执行信息优先", &statistics.Report{RunMode: "cli", Execution: &statistics.ExecutionInfo{Mode: "master"}}, s.ModeMaster},
		{"执行信息空白不覆盖", &statistics.Report{RunMode: "master", Execution: &statistics.ExecutionInfo{Mode: " "}}, s.ModeMaster},
		{"未知原样", &statistics.Report{RunMode: "slave"}, "slave"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, modeDisplay(tt.report, s))
		})
	}
}

// TestReportVerdict 熔断 > 未达标 > 发压不足 > 压测机过载 > 达标 > 无闸门
func TestReportVerdict(t *testing.T) {
	_, s := stringsFor(LangEn)
	met := &statistics.GoalResult{Status: statistics.GoalStatusMet}
	unmet := &statistics.GoalResult{Status: statistics.GoalStatusUnmet}
	tests := []struct {
		name       string
		report     *statistics.Report
		wantText   string
		wantStatus string
	}{
		{"nil", nil, s.VerdictSkipped, "skipped"},
		{"无目标", &statistics.Report{}, s.VerdictSkipped, "skipped"},
		{"达标", &statistics.Report{Goal: met}, s.VerdictPass, "pass"},
		{"未达标", &statistics.Report{Goal: unmet}, s.VerdictFail, "fail"},
		{"熔断优先于达标", &statistics.Report{Goal: met, Aborted: &statistics.AbortInfo{Reason: "x"}}, s.VerdictAborted, "fail"},
		{"熔断优先于未达标", &statistics.Report{Goal: unmet, Aborted: &statistics.AbortInfo{}}, s.VerdictAborted, "fail"},
		{"未达标优先于发压不足", &statistics.Report{Goal: unmet, Pacing: &statistics.PacingResult{Insufficient: true}}, s.VerdictFail, "fail"},
		{"发压不足推翻达标", &statistics.Report{Goal: met, Pacing: &statistics.PacingResult{Insufficient: true}}, s.VerdictPacing, "fail"},
		{"发压充足不影响", &statistics.Report{Goal: met, Pacing: &statistics.PacingResult{}}, s.VerdictPass, "pass"},
		{"压测机过载推翻达标", &statistics.Report{Goal: met, Generator: &statistics.GeneratorResult{Overloaded: true}}, s.VerdictGenerator, "fail"},
		{"发压不足优先于过载", &statistics.Report{Pacing: &statistics.PacingResult{Insufficient: true}, Generator: &statistics.GeneratorResult{Overloaded: true}}, s.VerdictPacing, "fail"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			text, status := reportVerdict(tt.report, s)
			assert.Equal(t, tt.wantText, text)
			assert.Equal(t, tt.wantStatus, status)
		})
	}
}

// TestApdexRows 有 Apdex 才出一行，格式固定
func TestApdexRows(t *testing.T) {
	_, cn := stringsFor(LangZhCN)
	assert.Nil(t, apdexRows(nil, cn))
	assert.Nil(t, apdexRows(&statistics.Report{}, cn))
	report := &statistics.Report{Apdex: &statistics.ApdexResult{TMs: 500, Score: 0.875, Satisfied: 7, Tolerating: 2, Frustrated: 1}}
	rows := apdexRows(report, cn)
	require.Len(t, rows, 1)
	assert.Equal(t, "Apdex", rows[0].Label)
	assert.Equal(t, "0.88（T=500ms，7/2/1）", rows[0].Value)
	// 英文用半角括号与逗号
	_, en := stringsFor(LangEn)
	assert.Equal(t, "0.88 (T=500ms, 7/2/1)", apdexRows(report, en)[0].Value)
}

// TestFormatExecTimeDurationNodes 时间、时长、节点列表的格式化
func TestFormatExecTimeDurationNodes(t *testing.T) {
	assert.Equal(t, "-", formatExecTime(time.Time{}))
	assert.Equal(t, "2026-12-26 18:00:05", formatExecTime(time.Date(2026, 12, 26, 18, 0, 5, 0, time.Local)))

	assert.Equal(t, "-", formatExecDuration(0))
	assert.Equal(t, "-", formatExecDuration(-time.Second))
	assert.Equal(t, "1m30s", formatExecDuration(90*time.Second))

	_, cn := stringsFor(LangZhCN)
	assert.Equal(t, "-", formatNodes(nil, cn))
	assert.Equal(t, "a, b", formatNodes([]string{"a", "b"}, cn))
	nodes := make([]string, 13)
	for i := range nodes {
		nodes[i] = fmt.Sprintf("n%d", i+1)
	}
	assert.Equal(t, "n1, n2, n3, n4, n5, n6, n7, n8, n9, n10, n11, n12", formatNodes(nodes[:12], cn))
	assert.Equal(t, "n1, n2, n3, n4, n5, n6, n7, n8, n9, n10, n11, n12 等共 13 个节点", formatNodes(nodes, cn))
	_, tw := stringsFor(LangZhTW)
	assert.Equal(t, "n1, n2, n3, n4, n5, n6, n7, n8, n9, n10, n11, n12 等共 13 個節點", formatNodes(nodes, tw))
	_, en := stringsFor(LangEn)
	assert.Equal(t, "n1, n2, n3, n4, n5, n6, n7, n8, n9, n10, n11, n12 and others (13 nodes in total)", formatNodes(nodes, en))
}

// kvMap 键值行转 map 便于断言
func kvMap(rows []kvPair) map[string]string {
	out := make(map[string]string, len(rows))
	for _, r := range rows {
		out[r.Label] = r.Value
	}
	return out
}

// TestExecutionRows 无执行信息走兜底，有执行信息按字段出行
func TestExecutionRows(t *testing.T) {
	_, s := stringsFor(LangZhCN)

	t.Run("无执行信息", func(t *testing.T) {
		rows := executionRows(&statistics.Report{Concurrency: 8}, s)
		assert.Equal(t, []kvPair{
			{Label: s.ModeLabel, Value: s.ModeStandalone},
			{Label: s.WorkersLabel, Value: "8"},
			{Label: s.NodesLabel, Value: "1"},
			{Label: s.TargetLabel, Value: "-"},
		}, rows)
	})

	t.Run("WorkerCount 为零回落并发数", func(t *testing.T) {
		m := kvMap(executionRows(&statistics.Report{Concurrency: 16, Execution: &statistics.ExecutionInfo{}}, s))
		assert.Equal(t, "16", m[s.WorkersLabel])
		assert.NotContains(t, m, s.TargetLabel)
		assert.NotContains(t, m, s.MasterListen)
	})

	t.Run("单机完整", func(t *testing.T) {
		start := time.Date(2026, 12, 26, 10, 0, 0, 0, time.Local)
		m := kvMap(executionRows(&statistics.Report{Protocol: "http", Execution: &statistics.ExecutionInfo{
			BinaryVersion: "v9", WorkerCount: 4, APICount: 3, RampUp: 2 * time.Second,
			Timeout: 5 * time.Second, StartedAt: start, CompletedAt: start.Add(time.Minute),
		}}, s))
		assert.Equal(t, "v9", m[s.BinaryVersion])
		assert.Equal(t, "4", m[s.WorkersLabel])
		assert.Equal(t, "-", m[s.TargetLabel])
		assert.Equal(t, "http", m[s.ProtocolLabel])
		assert.Equal(t, "3", m[s.APICountLabel])
		assert.Equal(t, "2s", m[s.RampUpLabel])
		assert.Equal(t, "5s", m[s.TimeoutLabel])
		assert.Equal(t, "2026-12-26 10:00:00", m[s.StartedLabel])
		assert.Equal(t, "2026-12-26 10:01:00", m[s.CompletedLabel])
	})

	t.Run("分布式配置", func(t *testing.T) {
		m := kvMap(executionRows(&statistics.Report{Execution: &statistics.ExecutionInfo{
			Mode: "master", MasterVersion: "v2", MasterHTTPPort: 80, WorkerID: 3,
			HeartbeatInterval: time.Second, MaxFailures: 2, NodeCount: 2, WorkersPerNode: 5,
			Nodes: []string{"s1", "s2"}, Target: "http://t",
		}}, s))
		assert.Equal(t, s.ModeMaster, m[s.ModeLabel])
		assert.Equal(t, "v2", m[s.MasterVersion])
		assert.Equal(t, "HTTP :80 / gRPC :0", m[s.MasterListen])
		assert.Equal(t, "3", m["Worker ID"])
		assert.Equal(t, "1s / -", m[s.HeartbeatLabel])
		assert.Equal(t, "2", m[s.MaxFailuresLabel])
		assert.Equal(t, "2", m[s.NodesLabel])
		assert.Equal(t, "5", m[s.WorkersPerNode])
		assert.Equal(t, "s1, s2", m[s.NodesListLabel])
		assert.Equal(t, "http://t", m[s.TargetLabel])
	})
}

// TestLatencyRowsAndHeaders 延迟行顺序固定，接口表头 9 列
func TestLatencyRowsAndHeaders(t *testing.T) {
	_, s := stringsFor(LangEn)
	rows := latencyRows(&statistics.Report{MinLatency: time.Millisecond, P50Latency: 2 * time.Millisecond, MaxLatency: time.Second}, s)
	require.Len(t, rows, 7)
	assert.Equal(t, kvPair{Label: s.MinLatency, Value: "1ms"}, rows[0])
	assert.Equal(t, kvPair{Label: s.P50Label, Value: "2ms"}, rows[1])
	assert.Equal(t, kvPair{Label: s.MaxLatency, Value: "1s"}, rows[5])
	assert.Equal(t, kvPair{Label: s.AvgLatency, Value: "0s"}, rows[6])

	headers := apiStatHeaders(s)
	assert.Equal(t, []string{"API", "Method", "Requests", "Failed Requests", "Success Rate", "QPS", "Avg Latency", "P95 Latency", "P99 Latency"}, headers)
}

// TestAPIStatRows 按请求数降序、限条、名称回落 URL
func TestAPIStatRows(t *testing.T) {
	_, s := stringsFor(LangEn)
	assert.Nil(t, apiStatRows(nil, s, 0))
	assert.Nil(t, apiStatRows(&statistics.Report{}, s, 0))

	report := &statistics.Report{APIStats: []statistics.APIStat{
		{Name: "a", Method: "GET", Requests: 1},
		{URL: "http://u/b", Requests: 30, Failed: 3, SuccessRate: 90, QPS: 1.234, AvgMs: 5, P95Ms: 9.5, P99Ms: 12},
		{Requests: 10},
	}}
	rows := apiStatRows(report, s, 0)
	require.Len(t, rows, 3)
	assert.Equal(t, []string{"http://u/b", "-", "30", "3", "90.00%", "1.23", "5.00 ms", "9.50 ms", "12.00 ms"}, rows[0])
	assert.Equal(t, "-", rows[1][0])
	assert.Equal(t, "a", rows[2][0])
	// 原切片不被重排
	assert.Equal(t, "a", report.APIStats[0].Name)

	limited := apiStatRows(report, s, 2)
	require.Len(t, limited, 2)
	assert.Equal(t, "10", limited[1][2])
}

// TestStatusCodeRows 状态码升序，占比按总请求数
func TestStatusCodeRows(t *testing.T) {
	_, s := stringsFor(LangZhCN)
	assert.Nil(t, statusCodeRows(nil, s))
	assert.Nil(t, statusCodeRows(&statistics.Report{}, s))

	rows := statusCodeRows(&statistics.Report{TotalRequests: 8, StatusCodes: map[int]uint64{500: 2, 200: 5, 404: 1}}, s)
	assert.Equal(t, [][]string{
		{"200", "5", "62.50%"},
		{"404", "1", "12.50%"},
		{"500", "2", "25.00%"},
	}, rows)

	zero := statusCodeRows(&statistics.Report{StatusCodes: map[int]uint64{200: 3}}, s)
	assert.Equal(t, [][]string{{"200", "3", "0.00%"}}, zero)
}

// TestReportVerdictGenerator 压测机过载时达标结论不可信；未达标与发压不足优先
func TestReportVerdictGenerator(t *testing.T) {
	_, s := stringsFor(LangZhCN)
	hot := &statistics.GeneratorResult{Overloaded: true}

	v, st := reportVerdict(&statistics.Report{Generator: hot, Goal: &statistics.GoalResult{Status: statistics.GoalStatusMet}}, s)
	assert.Equal(t, s.VerdictGenerator, v)
	assert.Equal(t, "fail", st)

	v, _ = reportVerdict(&statistics.Report{Generator: hot, Goal: &statistics.GoalResult{Status: statistics.GoalStatusUnmet}}, s)
	assert.Equal(t, s.VerdictFail, v)

	v, _ = reportVerdict(&statistics.Report{Generator: hot, Pacing: &statistics.PacingResult{Insufficient: true}}, s)
	assert.Equal(t, s.VerdictPacing, v)

	v, _ = reportVerdict(&statistics.Report{Generator: &statistics.GeneratorResult{}, Goal: &statistics.GoalResult{Status: statistics.GoalStatusMet}}, s)
	assert.Equal(t, s.VerdictPass, v)
}

// TestReportVerdictPacing 发压不足压过「已通过」，但不盖过「未通过」与熔断；没配闸门时也要提示
func TestReportVerdictPacing(t *testing.T) {
	_, s := stringsFor(LangZhCN)
	under := &statistics.PacingResult{Insufficient: true}

	v, st := reportVerdict(&statistics.Report{Pacing: under}, s)
	assert.Equal(t, s.VerdictPacing, v)
	assert.Equal(t, "fail", st)

	v, _ = reportVerdict(&statistics.Report{Pacing: under, Goal: &statistics.GoalResult{Status: statistics.GoalStatusMet}}, s)
	assert.Equal(t, s.VerdictPacing, v, "达标结论在发压不足时不可信")

	v, _ = reportVerdict(&statistics.Report{Pacing: under, Goal: &statistics.GoalResult{Status: statistics.GoalStatusUnmet}}, s)
	assert.Equal(t, s.VerdictFail, v)

	v, _ = reportVerdict(&statistics.Report{Pacing: &statistics.PacingResult{}, Goal: &statistics.GoalResult{Status: statistics.GoalStatusMet}}, s)
	assert.Equal(t, s.VerdictPass, v)
}
