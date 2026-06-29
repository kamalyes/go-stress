/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\pkg\statistics\htmlreport\embed_test.go
 * @Description: 测试 embed.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package htmlreport

import (
	"strings"
	"testing"

	"github.com/kamalyes/go-stress/pkg/statistics"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestEmbeddedAssetsPresent 嵌入资源非空且带关键标记
func TestEmbeddedAssetsPresent(t *testing.T) {
	assert.True(t, strings.HasPrefix(reportHTML, "<!DOCTYPE html>"))
	assert.Contains(t, reportHTML, "{{if .IsRealtime}}")
	assert.Contains(t, reportHTML, `<script src="report.js"></script>`)

	css := GetReportCSS()
	assert.NotEmpty(t, css)
	assert.Equal(t, reportCSS, css)
	assert.Contains(t, css, "{")

	js := GetReportJS()
	for _, ph := range []string{"IS_REALTIME_PLACEHOLDER", "JSON_FILENAME_PLACEHOLDER", "SSE_STREAM_URL_PLACEHOLDER", "LOCAL_DETAILS_PLACEHOLDER"} {
		assert.Contains(t, js, ph, "原始 JS 应保留占位符 %s", ph)
	}
	assert.NotEmpty(t, GetReportActionsJS())
	assert.Equal(t, reportActionsJS, GetReportActionsJS())
	assert.True(t, strings.HasPrefix(FaviconSVG, "data:image/svg+xml,"))
}

// TestReportJSModeReplacesAll 四个占位符全部替换，SSE 地址按 Go 字面量加引号
func TestReportJSModeReplacesAll(t *testing.T) {
	out := string(reportJSMode("false", "data.json", `/s?a="b"`, false))
	for _, ph := range []string{"IS_REALTIME_PLACEHOLDER", "JSON_FILENAME_PLACEHOLDER", "SSE_STREAM_URL_PLACEHOLDER", "LOCAL_DETAILS_PLACEHOLDER"} {
		assert.NotContains(t, out, ph)
	}
	assert.Contains(t, out, `"/s?a=\"b\""`)
	assert.Contains(t, out, "data.json")
}

// TestRealtimeReportJSStreams 实时 JS 默认注入 /stream，可指定 SSE 地址
func TestRealtimeReportJSStreams(t *testing.T) {
	local := RealtimeReportJS()
	assert.Contains(t, local, `typeof "/stream" !== "undefined"`)
	assert.NotContains(t, local, "IS_REALTIME_PLACEHOLDER")

	custom := RealtimeReportJSWithStream("/api/v1/live")
	assert.Contains(t, custom, `typeof "/api/v1/live" !== "undefined"`)
	assert.NotContains(t, custom, `typeof "/stream"`)
}

// TestWithFaviconCaseAndOnce 大小写不敏感匹配多个旧图标，无 head 时原样返回
func TestWithFaviconCaseAndOnce(t *testing.T) {
	html := `<head><LINK REL='icon' href="a"><link rel="icon" href="b"></head>`
	out := WithFavicon(html)
	assert.Equal(t, 2, strings.Count(out, FaviconSVG))
	assert.NotContains(t, out, `href="a"`)
	assert.NotContains(t, out, `href="b"`)

	assert.Equal(t, "<body></body>", WithFavicon("<body></body>"))
	assert.Equal(t, WithFavicon("<head></head>"), injectFavicon("<head></head>"))
}

// TestGetRealtimeHTML 实时 HTML 走实时分支并注入图标
func TestGetRealtimeHTML(t *testing.T) {
	html, err := GetRealtimeHTML(&statistics.Report{TotalRequests: 3})
	require.NoError(t, err)
	assert.Contains(t, html, "Go-Stress 实时性能测试报告")
	assert.Contains(t, html, "实时监控 · 指标每秒刷新")
	assert.NotContains(t, html, "离线报告")
	assert.NotContains(t, html, "{{")
	assert.Equal(t, 1, strings.Count(html, `rel="icon"`))
	assert.Contains(t, html, FaviconSVG)
	assert.Less(t, strings.Index(html, `rel="icon"`), strings.Index(html, "</head>"))
}

// 历史报告里是旧图标：替换而不是追加，避免一个页面出现两个 icon
func TestWithFaviconReplacesOldIcon(t *testing.T) {
	html := `<html><head><link rel="icon" href="data:image/svg+xml,old"></head><body></body></html>`
	out := WithFavicon(html)

	assert.Contains(t, out, "GS%3C/text")
	assert.NotContains(t, out, "data:image/svg+xml,old")
	assert.Equal(t, 1, strings.Count(out, `rel="icon"`))
}

// 没有 icon 的页面插到 </head> 前
func TestWithFaviconInjectsWhenMissing(t *testing.T) {
	out := WithFavicon("<html><head></head><body></body></html>")

	assert.Contains(t, out, "GS%3C/text")
	assert.True(t, strings.Index(out, `rel="icon"`) < strings.Index(out, "</head>"))
}
