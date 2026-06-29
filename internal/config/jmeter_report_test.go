/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\internal\config\jmeter_report_test.go
 * @Description: 测试 jmeter_report.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestJMXDropSeverityString(t *testing.T) {
	assert.Equal(t, "INFO", JMXDropInfo.String())
	assert.Equal(t, "WARN", JMXDropWarn.String())
	assert.Equal(t, "FATAL", JMXDropFatal.String())
	assert.Equal(t, "INFO", JMXDropSeverity(99).String())
}

func TestJMXDropSeverityJSON(t *testing.T) {
	data, err := json.Marshal(JMXDrop{Element: "E", Name: "N", Reason: "R", Severity: JMXDropFatal})
	require.NoError(t, err)
	assert.JSONEq(t, `{"element":"E","name":"N","reason":"R","severity":"FATAL"}`, string(data))

	cases := map[string]JMXDropSeverity{
		`"FATAL"`: JMXDropFatal,
		`"warn"`:  JMXDropWarn,
		`"INFO"`:  JMXDropInfo,
		`"other"`: JMXDropInfo,
		`2`:       JMXDropFatal,
		`1`:       JMXDropWarn,
	}
	for raw, want := range cases {
		var s JMXDropSeverity
		require.NoError(t, json.Unmarshal([]byte(raw), &s), raw)
		assert.Equal(t, want, s, raw)
	}

	var s JMXDropSeverity
	assert.Error(t, json.Unmarshal([]byte(`true`), &s))
}

func TestJMXReportFatal(t *testing.T) {
	r := &JMXReport{}
	assert.False(t, r.HasFatal())
	assert.Nil(t, r.FatalDrops())

	r.drop(JMXDropWarn, "W", "", "w")
	r.drop(JMXDropFatal, "F1", "n1", "f1")
	r.drop(JMXDropInfo, "I", "", "i")
	r.drop(JMXDropFatal, "F2", "", "f2")
	assert.True(t, r.HasFatal())
	fatal := r.FatalDrops()
	require.Len(t, fatal, 2)
	assert.Equal(t, JMXDrop{Element: "F1", Name: "n1", Reason: "f1", Severity: JMXDropFatal}, fatal[0])
	assert.Equal(t, "F2", fatal[1].Element)
}

func TestJMXReportAddMapped(t *testing.T) {
	r := &JMXReport{}
	r.addMapped("超时 %s → %d", "1s", 2)
	r.addMapped("纯文本")
	assert.Equal(t, []string{"超时 1s → 2", "纯文本"}, r.Mapped)
}

func TestJMXReportStringRender(t *testing.T) {
	r := &JMXReport{Source: "plan.jmx", JMeterVersion: "5.6"}
	r.addMapped("请求「a」")
	r.drop(JMXDropFatal, "IfController", "条件", "会多发请求")
	r.drop(JMXDropWarn, "XPathAssertion", "XPathAssertion", "不支持")
	r.drop(JMXDropInfo, "ResultCollector", "", "监听器")

	out := r.String()
	lines := strings.Split(out, "\n")
	assert.Equal(t, "JMeter 脚本转换报告: plan.jmx (JMeter 5.6)", lines[0])
	assert.Equal(t, strings.Repeat("─", 60), lines[1])
	assert.Contains(t, out, "  ✓ 请求「a」\n")
	assert.Contains(t, out, "\n  未能导入:\n")
	// 名称与标签不同才显示名称
	assert.Contains(t, out, "  ✗ [FATAL] IfController 「条件」\n      会多发请求\n")
	assert.Contains(t, out, "  ✗ [WARN] XPathAssertion\n      不支持\n")
	assert.Contains(t, out, "  ✗ [INFO] ResultCollector\n      监听器\n")
}

func TestJMXReportStringWithoutDrops(t *testing.T) {
	r := &JMXReport{Source: "x.jmx"}
	out := r.String()
	assert.True(t, strings.HasPrefix(out, "JMeter 脚本转换报告: x.jmx\n"))
	assert.NotContains(t, out, "(JMeter")
	assert.NotContains(t, out, "未能导入")
}
