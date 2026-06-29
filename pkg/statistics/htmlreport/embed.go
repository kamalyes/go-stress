/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-01-09 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-01-09 11:15:00
 * @FilePath: \go-stress\pkg\statistics\htmlreport\embed.go
 * @Description: 报告JavaScript脚本模板 - 使用embed嵌入JS文件
 *
 * Copyright (c) 2025 by kamalyes, All Rights Reserved.
 */
package htmlreport

import (
	"github.com/kamalyes/go-stress/pkg/statistics"

	_ "embed"
	"regexp"
	"strconv"
	"strings"
)

// FaviconSVG 通用 Favicon SVG 图标：与控制台侧边栏同一枚 GS 标记
const FaviconSVG = `data:image/svg+xml,%3Csvg%20xmlns='http://www.w3.org/2000/svg'%20viewBox='0%200%2032%2032'%3E%3Crect%20width='32'%20height='32'%20rx='8'%20fill='%231e293b'/%3E%3Ctext%20x='16'%20y='16'%20text-anchor='middle'%20dominant-baseline='central'%20font-family='Inter,-apple-system,Segoe%20UI,Arial,sans-serif'%20font-size='13'%20font-weight='700'%20fill='white'%3EGS%3C/text%3E%3C/svg%3E`

//go:embed  report.js
var reportJS string

//go:embed report_actions.js
var reportActionsJS string

//go:embed report.css
var reportCSS string

//go:embed report.html
var reportHTML string

// GetRealtimeHTML 返回实时报告 HTML（用于分布式模式）
func GetRealtimeHTML(report *statistics.Report) (string, error) {
	formatter := &HTMLFormatter{
		IsRealtime:   true,
		JSONFilename: "", // 实时模式不需要 JSON 文件
	}
	htmlBytes, err := formatter.Format(report)
	if err != nil {
		return "", err
	}

	html := string(htmlBytes)

	// 注入 Favicon
	html = injectFavicon(html)

	return html, nil
}

// ===== 静态资源访问函数 =====

// GetReportCSS 返回实时报告的 CSS 内容
func GetReportCSS() string {
	return reportCSS
}

// GetReportJS 返回未做占位符替换的原始 JS 内容
//
// 直接把它当实时报告的脚本发出去是错的：report.js 靠
// IS_REALTIME_PLACEHOLDER 判断自己跑在实时还是静态模式，不替换的话
// 浏览器里那是个未声明的标识符，typeof 为 "undefined"，于是 isRealtime
// 恒为 false —— 页面退回静态模式去 fetch 一个并不存在的 index.json，
// 指标恒为 0、明细恒为「加载中」，而且不报任何错
//
// 实时页面请用 RealtimeReportJS
func GetReportJS() string {
	return reportJS
}

// RealtimeReportJS 返回已切到实时模式的 JS 内容
//
// Master 与 Slave 的实时服务器都必须走这里：占位符替换此前在 Slave 侧
// 是内联写的，Master 侧则整个漏掉了，同一份前端在两处行为不同
func RealtimeReportJS() string {
	return string(reportJSMode("true", "", "/stream", true))
}

// RealtimeReportJSWithStream 指定 SSE 取数地址的实时报告 JS
//
// Master 已经没有独立的 /stream，改由控制台实时通道统一提供，
// 这里把地址注入前端，避免同一份 report.js 在两处硬编码同一路径
func RealtimeReportJSWithStream(streamURL string) string {
	return string(reportJSMode("true", "", streamURL, false))
}

// reportJSMode 替换 report.js 的运行模式、数据文件名、SSE 地址与明细持有标记
//
// 实时与静态两种模式只有这几个取值不同，占位符名称集中在这里，
// 避免一处改了名字、另一处仍按旧名替换而静默失效
//
// localDetails 表示当前服务自身是否持有可查询的请求明细：单机与 Slave 的
// RealtimeServer 为 true，Master 控制台为 false（只有节点视图带 slave_id 时才可取明细）
func reportJSMode(realtimeMode, jsonFilename, streamURL string, localDetails bool) []byte {
	js := strings.ReplaceAll(reportJS, "IS_REALTIME_PLACEHOLDER", realtimeMode)
	js = strings.ReplaceAll(js, "JSON_FILENAME_PLACEHOLDER", jsonFilename)
	js = strings.ReplaceAll(js, "SSE_STREAM_URL_PLACEHOLDER", strconv.Quote(streamURL))
	detailsFlag := "false"
	if localDetails {
		detailsFlag = "true"
	}
	return []byte(strings.ReplaceAll(js, "LOCAL_DETAILS_PLACEHOLDER", detailsFlag))
}

// GetReportActionsJS 返回实时报告的操作 JS 内容
func GetReportActionsJS() string {
	return reportActionsJS
}

// ===== 内嵌辅助函数 =====

// faviconLinkPattern 匹配已有的 <link rel="icon" ...>
var faviconLinkPattern = regexp.MustCompile(`(?i)<link[^>]+rel=["']icon["'][^>]*>`)

// WithFavicon 统一页面图标：已有 link 就替换，没有就插到 </head> 前
//
// 报告产物是任务完成时写死的，历史文件里还带着旧图标；
// 服务时统一替换一次，比要求用户重跑任务现实
func WithFavicon(html string) string {
	faviconTag := `<link rel="icon" type="image/svg+xml" href="` + FaviconSVG + `">`
	if faviconLinkPattern.MatchString(html) {
		return faviconLinkPattern.ReplaceAllString(html, faviconTag)
	}
	// 只替换第一个 </head>：文档里只有一个，用标准库即可
	return strings.Replace(html, "</head>", "    "+faviconTag+"\n</head>", 1)
}

// injectFavicon 注入 Favicon 到 HTML <head> 中
func injectFavicon(html string) string {
	return WithFavicon(html)
}
