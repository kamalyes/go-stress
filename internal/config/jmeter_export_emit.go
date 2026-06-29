/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-03-12 20:38:12
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-03-12 21:05:36
 * @FilePath: \go-stress\internal\config\jmeter_export_emit.go
 * @Description: JMX 导出：取样器、断言、提取器等元素输出
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/kamalyes/go-stress/pkg/types"
)

// emitHeaderManager 写请求头管理器
func (e *jmxExporter) emitHeaderManager(w *jmxWriter, name string, headers map[string]string) {
	w.open("HeaderManager",
		"guiclass", "HeaderPanel", "testclass", "HeaderManager",
		"testname", name, "enabled", "true")
	w.open("collectionProp", "name", "HeaderManager.headers")
	for _, k := range sortedKeys(headers) {
		w.open("elementProp", "name", "", "elementType", "Header")
		w.prop("stringProp", "Header.name", toJMeterVars(k))
		w.prop("stringProp", "Header.value", toJMeterVars(headers[k]))
		w.close("elementProp")
	}
	w.close("collectionProp")
	w.close("HeaderManager")
	w.emptyTree()
	e.report.addMapped("请求头 %d 项 → HeaderManager「%s」", len(headers), name)
}

// emitCacheManager 写 HTTP 缓存管理器；max_entries 留空时按 JMeter 的默认 5000 处理
func (e *jmxExporter) emitCacheManager(w *jmxWriter, hc *HTTPCacheConfig) {
	w.open("CacheManager",
		"guiclass", "CacheManagerGui", "testclass", "CacheManager",
		"testname", "HTTP 缓存", "enabled", "true")
	w.prop("boolProp", "clearEachIteration", strconv.FormatBool(hc.ClearEachIteration))
	w.prop("boolProp", "useExpires", strconv.FormatBool(!hc.AlwaysRevalidate))
	if hc.MaxEntries > 0 {
		w.prop("intProp", "maxSize", strconv.Itoa(hc.MaxEntries))
	}
	w.close("CacheManager")
	w.emptyTree()
	e.report.addMapped("http.cache → CacheManager（每轮清空=%v，总是验证=%v）", hc.ClearEachIteration, hc.AlwaysRevalidate)
}

// emitCSVDataSet 写 CSV 数据源
func (e *jmxExporter) emitCSVDataSet(w *jmxWriter, csv *CSVDataConfig) {
	recycle := true
	if csv.Recycle != nil {
		recycle = *csv.Recycle
	}
	share := "shareMode.all"
	if csv.Sharing == CSVSharingWorker {
		share = "shareMode.thread"
	}
	delim := csv.Delimiter
	if delim == "" {
		delim = ","
	}

	// 相对路径必须在这里解析成绝对路径
	//
	// 导入侧把 .jmx 里的相对 filename 解析为「相对该 .jmx 所在目录」，
	// 若原样写回相对路径，导出的脚本一旦放到别的目录（JMeter 用户几乎一定会
	// 另存），CSV 就指到不存在的位置 —— 而 JMeter 只会在运行时报找不到文件
	// go-stress 自己的配置把相对路径按当前工作目录解析，故按此转绝对
	path := csv.Path
	if path != "" && !filepath.IsAbs(path) {
		if abs, err := filepath.Abs(path); err == nil {
			e.report.addMapped("csv_data 的相对路径 %q 已按当前目录解析为 %q，"+
				"使导出的脚本换目录后依然指向同一个文件", csv.Path, abs)
			path = abs
		} else {
			e.report.drop(JMXDropWarn, "CSVDataSet", csv.Path,
				fmt.Sprintf("相对路径无法解析为绝对路径（%v），已原样写出；"+
					"脚本换目录后可能找不到该文件", err))
		}
	}

	w.open("CSVDataSet",
		"guiclass", "TestBeanGUI", "testclass", "CSVDataSet",
		"testname", "CSV 数据源", "enabled", "true")
	w.prop("stringProp", "filename", path)
	w.prop("stringProp", "fileEncoding", "UTF-8")
	w.prop("stringProp", "variableNames", strings.Join(csv.Variables, ","))
	w.prop("stringProp", "delimiter", delim)
	w.prop("boolProp", "quotedData", "false")
	w.prop("boolProp", "recycle", strconv.FormatBool(recycle))
	w.prop("boolProp", "stopThread", "false")
	w.prop("boolProp", "ignoreFirstLine", strconv.FormatBool(csv.IgnoreFirstLine))
	w.prop("stringProp", "shareMode", share)
	w.close("CSVDataSet")
	w.emptyTree()
	e.report.addMapped("csv_data → CSVDataSet（%s，shareMode=%s，recycle=%v）",
		path, share, recycle)
}

// emitThroughputTimer 写吞吐量定时器
//
// calcMode 固定写 1（线程组内共享）：go-stress 的限流器本就是全局的，
// 写 0 会被 JMeter 解释成「每个线程各跑这个速率」，总压力翻并发倍
func (e *jmxExporter) emitThroughputTimer(w *jmxWriter, qps float64) {
	perMinute := qps * 60
	w.open("ConstantThroughputTimer",
		"guiclass", "TestBeanGUI", "testclass", "ConstantThroughputTimer",
		"testname", "固定吞吐量定时器", "enabled", "true")
	w.prop("intProp", "calcMode", "1")
	// throughput 用嵌套式 doubleProp：JMeter 自己就是这么存的
	w.openNested("doubleProp")
	w.rawNested("name", "throughput")
	w.rawNested("value", strconv.FormatFloat(perMinute, 'f', -1, 64))
	w.closeNested("doubleProp")
	w.close("ConstantThroughputTimer")
	w.emptyTree()
	e.report.addMapped("target_qps %.2f/s → ConstantThroughputTimer %.0f/分钟（calcMode=1 共享）",
		qps, perMinute)
}

// emitTimer 按分布类型写定时器
func (e *jmxExporter) emitTimer(w *jmxWriter, tt *ThinkTimeConfig, name string) {
	ms := func(d interface{ Milliseconds() int64 }) string {
		return strconv.FormatInt(d.Milliseconds(), 10)
	}

	switch tt.Type {
	case ThinkTimeUniform:
		w.open("UniformRandomTimer",
			"guiclass", "UniformRandomTimerGui", "testclass", "UniformRandomTimer",
			"testname", name, "enabled", "true")
		w.prop("stringProp", "ConstantDelayOffset", ms(tt.Delay))
		w.prop("stringProp", "RandomTimer.range", ms(tt.Range))
		w.close("UniformRandomTimer")

	case ThinkTimeGaussian:
		w.open("GaussianRandomTimer",
			"guiclass", "GaussianRandomTimerGui", "testclass", "GaussianRandomTimer",
			"testname", name, "enabled", "true")
		w.prop("stringProp", "ConstantDelayOffset", ms(tt.Delay))
		w.prop("stringProp", "RandomTimer.range", ms(tt.Deviation))
		w.close("GaussianRandomTimer")

	default:
		w.open("ConstantTimer",
			"guiclass", "ConstantTimerGui", "testclass", "ConstantTimer",
			"testname", name, "enabled", "true")
		w.prop("stringProp", "ConstantTimer.delay", ms(tt.Delay))
		w.close("ConstantTimer")
	}
	w.emptyTree()
	e.report.addMapped("think_time → %s「%s」", describeThinkTime(tt), name)
}

// emitSampler 写一个 HTTP 采样器及其下属的断言、提取器与定时器
func (e *jmxExporter) emitSampler(w *jmxWriter, api *APIConfig) {
	scheme, host, port, path := splitURLForJMX(api.URL, api.Host, api.Path)
	// 先按原始地址拆分，再把各段里的模板变量转成 JMeter 写法
	host, path = toJMeterVars(host), toJMeterVars(path)

	method := strings.ToUpper(api.Method)
	if method == "" {
		method = "GET"
	}

	name := api.Name
	if name == "" {
		name = path
	}

	w.open("HTTPSamplerProxy",
		"guiclass", "HttpTestSampleGui", "testclass", "HTTPSamplerProxy",
		"testname", name, "enabled", "true")

	if api.Body != "" {
		// postBodyRaw=true 时 Arguments 的首个值即原始报文，
		// 与导入侧 samplerBody 的读法对称
		w.prop("boolProp", "HTTPSampler.postBodyRaw", "true")
		w.open("elementProp", "name", "HTTPsampler.Arguments",
			"elementType", "Arguments")
		w.open("collectionProp", "name", "Arguments.arguments")
		w.open("elementProp", "name", "", "elementType", "HTTPArgument")
		w.prop("boolProp", "HTTPArgument.always_encode", "false")
		w.prop("stringProp", "Argument.value", toJMeterVars(api.Body))
		w.prop("stringProp", "Argument.metadata", "=")
		w.close("elementProp")
		w.close("collectionProp")
		w.close("elementProp")
	} else {
		w.open("elementProp", "name", "HTTPsampler.Arguments",
			"elementType", "Arguments", "guiclass", "HTTPArgumentsPanel",
			"testclass", "Arguments", "testname", "用户定义的变量", "enabled", "true")
		w.selfClose("collectionProp", "name", "Arguments.arguments")
		w.close("elementProp")
	}

	w.prop("stringProp", "HTTPSampler.domain", host)
	w.prop("stringProp", "HTTPSampler.port", port)
	w.prop("stringProp", "HTTPSampler.protocol", scheme)
	w.prop("stringProp", "HTTPSampler.path", path)
	w.prop("stringProp", "HTTPSampler.method", method)
	w.prop("boolProp", "HTTPSampler.follow_redirects", strconv.FormatBool(e.followRedirects()))
	w.prop("boolProp", "HTTPSampler.use_keepalive", strconv.FormatBool(e.keepAlive()))
	w.prop("boolProp", "HTTPSampler.DO_MULTIPART_POST", "false")
	if r := api.EmbeddedResources; r != nil {
		e.emitEmbeddedResources(w, r, host, name)
	}
	if to := e.cfg.Timeout; to > 0 {
		w.prop("stringProp", "HTTPSampler.response_timeout",
			strconv.FormatInt(to.Milliseconds(), 10))
	}
	w.close("HTTPSamplerProxy")

	// 采样器的子树
	w.open("hashTree")
	if own := subtractHeaders(api.Headers, e.shared); len(own) > 0 {
		e.emitHeaderManager(w, name+" 的请求头", own)
	}
	for _, v := range api.Verify {
		e.emitAssertion(w, v, name)
	}
	for _, ex := range api.Extractors {
		e.emitExtractor(w, ex, name)
	}
	// 与组级相同的思考时间不再重复写
	if !api.ThinkTime.IsZero() && !sameThinkTime(api.ThinkTime, e.sharedThink) {
		e.emitTimer(w, api.ThinkTime, name+" 的思考时间")
	}
	if r := api.Rendezvous; r != nil {
		w.open("SyncTimer", "guiclass", "TestBeanGUI", "testclass", "SyncTimer",
			"testname", name+" 的集合点", "enabled", "true")
		w.prop("intProp", "groupSize", strconv.Itoa(r.Size))
		w.prop("longProp", "timeoutInMs", strconv.FormatInt(r.Timeout.Milliseconds(), 10))
		w.close("SyncTimer")
		w.emptyTree()
		e.report.addMapped("api「%s」的集合点 → SyncTimer（%d 人）", name, r.Size)
	}
	w.close("hashTree")

	e.report.addMapped("api「%s」→ HTTPSamplerProxy（%s %s）", name, method, api.URL)
}

// followRedirects 取 HTTP 配置里的跟随重定向，缺省为 true
func (e *jmxExporter) followRedirects() bool {
	if e.cfg.HTTP != nil {
		return e.cfg.HTTP.FollowRedirects
	}
	return true
}

// keepAlive 取 HTTP 配置里的长连接，缺省为 true
func (e *jmxExporter) keepAlive() bool {
	if e.cfg.HTTP != nil {
		return e.cfg.HTTP.KeepAlive
	}
	return true
}

// emitAssertion 把一条验证写成对应的 JMeter 断言
//
// 位掩码与导入侧 readResponseAssertion 的常量一一对应：
// MATCH=1 CONTAINS=2 NOT=4 EQUALS=8 SUBSTRING=16 OR=32
func (e *jmxExporter) emitAssertion(w *jmxWriter, v VerifyConfig, apiName string) {
	const (
		flagMatch     = 1
		flagNot       = 4
		flagEquals    = 8
		flagSubstring = 16
	)

	switch v.Type {
	case types.VerifyTypeStatusCode:
		testType := flagEquals
		if v.Operator == types.OpNE {
			testType |= flagNot
		} else if v.Operator != "" && v.Operator != types.OpEQ {
			e.report.drop(JMXDropWarn, "verify", apiName,
				fmt.Sprintf("状态码验证的操作符 %s 在 ResponseAssertion 里只有等于/不等于，已按等于导出", v.Operator))
		}
		e.writeResponseAssertion(w, "Assertion.response_code", testType, expectString(v.Expect), apiName)

	case types.VerifyTypeContains:
		testType := flagSubstring
		if v.Operator == types.OpNotContains {
			testType |= flagNot
		}
		e.writeResponseAssertion(w, "Assertion.response_data", testType, expectString(v.Expect), apiName)

	case types.VerifyTypeRegex:
		e.writeResponseAssertion(w, "Assertion.response_data", flagMatch, expectString(v.Expect), apiName)

	case types.VerifyTypeJSONPath:
		e.writeJSONPathAssertion(w, v, apiName)

	case types.VerifyTypeResponseTime:
		ms := expectString(v.Expect)
		if v.Operator != "" && v.Operator != types.OpLTE && v.Operator != types.OpLT {
			e.report.drop(JMXDropWarn, "verify", apiName,
				fmt.Sprintf("DurationAssertion 只能表达「不超过」，操作符 %s 已按不超过导出", v.Operator))
		}
		w.open("DurationAssertion",
			"guiclass", "DurationAssertionGui", "testclass", "DurationAssertion",
			"testname", "响应时间断言", "enabled", "true")
		w.prop("stringProp", "DurationAssertion.duration", ms)
		w.close("DurationAssertion")
		w.emptyTree()

	case types.VerifyTypeResponseSize:
		// SizeAssertion.operator: 1=等于 2=不等于 3=大于 4=小于 5=大于等于 6=小于等于
		op := 1
		switch v.Operator {
		case types.OpNE:
			op = 2
		case types.OpGT:
			op = 3
		case types.OpLT:
			op = 4
		case types.OpGTE:
			op = 5
		case types.OpLTE:
			op = 6
		}
		w.open("SizeAssertion",
			"guiclass", "SizeAssertionGui", "testclass", "SizeAssertion",
			"testname", "响应大小断言", "enabled", "true")
		w.prop("stringProp", "SizeAssertion.size", expectString(v.Expect))
		w.prop("intProp", "SizeAssertion.operator", strconv.Itoa(op))
		w.prop("stringProp", "Assertion.scope", "all")
		w.close("SizeAssertion")
		w.emptyTree()
	}
}

// writeResponseAssertion 写 ResponseAssertion
func (e *jmxExporter) writeResponseAssertion(w *jmxWriter, field string, testType int, value, apiName string) {
	if value == "" {
		e.report.drop(JMXDropWarn, "verify", apiName, "期望值为空，该条断言未导出")
		return
	}
	w.open("ResponseAssertion",
		"guiclass", "AssertionGui", "testclass", "ResponseAssertion",
		"testname", "响应断言", "enabled", "true")
	// 集合名沿用 JMeter 自己拼错的 Asserion.test_strings，与其产物保持一致
	w.open("collectionProp", "name", "Asserion.test_strings")
	w.prop("stringProp", hashOf(value), toJMeterVars(value))
	w.close("collectionProp")
	w.prop("stringProp", "Assertion.test_field", field)
	w.prop("boolProp", "Assertion.assume_success", "false")
	w.prop("intProp", "Assertion.test_type", strconv.Itoa(testType))
	w.close("ResponseAssertion")
	w.emptyTree()
}

// writeJSONPathAssertion 写 JSON 断言
func (e *jmxExporter) writeJSONPathAssertion(w *jmxWriter, v VerifyConfig, apiName string) {
	if v.JSONPath == "" {
		e.report.drop(JMXDropWarn, "verify", apiName, "JSONPath 为空，该条断言未导出")
		return
	}

	// 只校验路径存在（operator=not_empty 且没有期望值）时 JSONVALIDATION=false，
	// 与导入侧 readJSONPathAssertion 对称
	validate := !(v.Operator == types.OpNotEmpty && expectString(v.Expect) == "")
	isRegex := v.Regex || v.Operator == types.OpRegex
	invert := v.Operator == types.OpNE

	if validate && !isRegex && !invert && v.Operator != "" && v.Operator != types.OpEQ {
		e.report.drop(JMXDropWarn, "verify", apiName,
			fmt.Sprintf("JSON 断言的操作符 %s 在 JMeter 里只有等于/不等于/正则，已按等于导出", v.Operator))
	}

	w.open("JSONPathAssertion",
		"guiclass", "JSONPathAssertionGui", "testclass", "JSONPathAssertion",
		"testname", "JSON 断言", "enabled", "true")
	w.prop("stringProp", "JSON_PATH", toJMeterVars(v.JSONPath))
	w.prop("stringProp", "EXPECTED_VALUE", toJMeterVars(expectString(v.Expect)))
	w.prop("boolProp", "JSONVALIDATION", strconv.FormatBool(validate))
	w.prop("boolProp", "EXPECT_NULL", "false")
	w.prop("boolProp", "INVERT", strconv.FormatBool(invert))
	w.prop("boolProp", "ISREGEX", strconv.FormatBool(isRegex))
	w.close("JSONPathAssertion")
	w.emptyTree()
}

// emitExtractor 把提取器写成对应的后置处理器
func (e *jmxExporter) emitExtractor(w *jmxWriter, ex ExtractorConfig, apiName string) {
	if ex.Source != "" && ex.Source != ExtractorSourceResponse {
		return
	}
	if (ex.Type == types.ExtractorTypeRegex || ex.Type == types.ExtractorTypeBoundary || ex.Type == types.ExtractorTypeCSS) && ex.MatchNumber < 0 {
		e.report.drop(JMXDropWarn, "extractor", apiName,
			fmt.Sprintf("提取器 %q 的 match_number=%d 非法，未导出", ex.Name, ex.MatchNumber))
		return
	}
	switch ex.Type {
	case types.ExtractorTypeJSONPath, "":
		if ex.JSONPath == "" {
			e.report.drop(JMXDropWarn, "extractor", apiName,
				fmt.Sprintf("提取器 %q 没有 JSONPath，未导出", ex.Name))
			return
		}
		w.open("JSONPostProcessor",
			"guiclass", "JSONPostProcessorGui", "testclass", "JSONPostProcessor",
			"testname", "JSON 提取器 "+ex.Name, "enabled", "true")
		w.prop("stringProp", "JSONPostProcessor.referenceNames", ex.Name)
		w.prop("stringProp", "JSONPostProcessor.jsonPathExprs", toJMeterVars(ex.JSONPath))
		w.prop("stringProp", "JSONPostProcessor.match_numbers", "1")
		w.prop("stringProp", "JSONPostProcessor.defaultValues", ex.Default)
		w.close("JSONPostProcessor")
		w.emptyTree()

	case types.ExtractorTypeRegex:
		if ex.Regex == "" {
			e.report.drop(JMXDropWarn, "extractor", apiName,
				fmt.Sprintf("提取器 %q 没有正则表达式，未导出", ex.Name))
			return
		}
		w.open("RegexExtractor",
			"guiclass", "RegexExtractorGui", "testclass", "RegexExtractor",
			"testname", "正则提取器 "+ex.Name, "enabled", "true")
		w.prop("stringProp", "RegexExtractor.useHeaders", "false")
		w.prop("stringProp", "RegexExtractor.refname", ex.Name)
		w.prop("stringProp", "RegexExtractor.regex", ex.Regex)
		w.prop("stringProp", "RegexExtractor.template", "$1$")
		w.prop("stringProp", "RegexExtractor.default", ex.Default)
		w.prop("stringProp", "RegexExtractor.match_number", strconv.Itoa(max(ex.MatchNumber, 1)))
		w.close("RegexExtractor")
		w.emptyTree()

	case types.ExtractorTypeBoundary:
		w.open("BoundaryExtractor",
			"guiclass", "BoundaryExtractorGui", "testclass", "BoundaryExtractor",
			"testname", "边界提取器 "+ex.Name, "enabled", "true")
		w.prop("stringProp", "BoundaryExtractor.useHeaders", "false")
		w.prop("stringProp", "BoundaryExtractor.refname", ex.Name)
		w.prop("stringProp", "BoundaryExtractor.lboundary", ex.LeftBoundary)
		w.prop("stringProp", "BoundaryExtractor.rboundary", ex.RightBoundary)
		w.prop("stringProp", "BoundaryExtractor.default", ex.Default)
		w.prop("boolProp", "BoundaryExtractor.default_empty_value", "true")
		w.prop("stringProp", "BoundaryExtractor.match_number", strconv.Itoa(max(ex.MatchNumber, 1)))
		w.close("BoundaryExtractor")
		w.emptyTree()

	case types.ExtractorTypeCSS:
		w.open("HtmlExtractor",
			"guiclass", "HtmlExtractorGui", "testclass", "HtmlExtractor",
			"testname", "CSS 选择器提取器 "+ex.Name, "enabled", "true")
		w.prop("stringProp", "HtmlExtractor.refname", ex.Name)
		w.prop("stringProp", "HtmlExtractor.expr", ex.Selector)
		w.prop("stringProp", "HtmlExtractor.attribute", ex.Attribute)
		w.prop("stringProp", "HtmlExtractor.default", ex.Default)
		w.prop("boolProp", "HtmlExtractor.default_empty_value", "true")
		w.prop("stringProp", "HtmlExtractor.match_number", strconv.Itoa(max(ex.MatchNumber, 1)))
		w.prop("stringProp", "HtmlExtractor.extractor_impl", "JSOUP")
		w.close("HtmlExtractor")
		w.emptyTree()
	}
}

// emitEmbeddedResources 写出「Retrieve All Embedded Resources」
//
// JMeter 没有同域开关：只拉同主机时把主机写进 URL 正则；已有 include 时两者无法合成一条正则，按 include 导出并提示
func (e *jmxExporter) emitEmbeddedResources(w *jmxWriter, r *EmbeddedResourcesConfig, host, apiName string) {
	include := r.Include
	if !r.AllHosts {
		if include == "" && host != "" && !strings.Contains(host, "${") {
			include = `https?://` + regexp.QuoteMeta(host) + `(:\d+)?/.*`
		} else {
			e.report.drop(JMXDropWarn, "embedded_resources", apiName,
				"JMeter 没有「只拉同主机」开关，导出后也会下载其他域名的资源")
		}
	}
	concurrency := r.Concurrency
	if concurrency <= 0 {
		concurrency = resourcesDefaultConcurrency
	}
	w.prop("boolProp", "HTTPSampler.image_parser", "true")
	w.prop("boolProp", "HTTPSampler.concurrentDwn", strconv.FormatBool(concurrency > 1))
	w.prop("stringProp", "HTTPSampler.concurrentPool", strconv.Itoa(concurrency))
	if include != "" {
		w.prop("stringProp", "HTTPSampler.embedded_url_re", include)
	}
	if r.Exclude != "" {
		w.prop("stringProp", "HTTPSampler.embedded_url_exclude_re", r.Exclude)
	}
	if r.Max > 0 && r.Max != resourcesDefaultMax {
		e.report.drop(JMXDropWarn, "embedded_resources", apiName,
			fmt.Sprintf("JMeter 不限制每页资源数，max=%d 未导出", r.Max))
	}
}
