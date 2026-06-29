/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-03-12 20:38:12
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-03-12 21:05:36
 * @FilePath: \go-stress\config\jmeter_export.go
 * @Description: 把 go-stress 配置导出为 JMeter .jmx 脚本
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/kamalyes/go-stress/pkg/types"
)

// 导出是导入的逆向，两侧的元素与字段必须严格对称
//
// 每一处 emit 都对着 jmeter.go 里对应的 read/apply 写：导入侧读哪个
// propName、按哪个位掩码判断匹配方式，这里就写哪一个不对称的后果不是
// 报错而是静默失真 —— 导出的脚本在 JMeter 里跑出另一种压力模型
//
// 对称性由 jmeter_roundtrip_test.go 守住：配置 → .jmx → 配置，逐字段比对

// jmeterExportVersion 导出脚本声明的 JMeter 版本
//
// 写 5.6.3 而非更高：高版本 JMeter 能打开低版本脚本，反之则可能报
// 元素不识别导出的脚本首要目的是「别人能用 JMeter 打开」
const jmeterExportVersion = "5.6.3"

// ExportJMeterPlan 把配置导出为 .jmx 内容
//
// 返回的 JMXReport 记录哪些配置项在 JMeter 里没有对应物 —— 与导入方向一样，
// 丢失必须被说出来，而不是让使用者以为两边等价
func ExportJMeterPlan(cfg *Config) ([]byte, *JMXReport, error) {
	if cfg == nil {
		return nil, nil, fmt.Errorf("配置为空")
	}

	apis := cfg.APIs
	if len(apis) == 0 {
		// 单接口模式：顶层 URL 等价于只有一个 API
		if cfg.URL == "" {
			return nil, nil, fmt.Errorf("配置里既没有 apis 也没有 url，无从导出采样器")
		}
		single := APIConfig{
			Name:   "request",
			URL:    cfg.URL,
			Method: cfg.Method,
			Body:   cfg.Body,
		}
		// 顶层 verify 是单条指针，APIConfig 上是切片
		if cfg.Verify != nil {
			single.Verify = []VerifyConfig{*cfg.Verify}
		}
		apis = []APIConfig{single}
	}

	e := &jmxExporter{cfg: cfg, report: &JMXReport{}}
	e.checkUnmappable(apis)

	w := &jmxWriter{}
	w.raw(`<?xml version="1.0" encoding="UTF-8"?>`)
	w.open("jmeterTestPlan", "version", "1.2", "properties", "5.0", "jmeter", jmeterExportVersion)
	w.open("hashTree")

	e.emitTestPlan(w)
	w.open("hashTree")
	e.emitThreadGroup(w, apis)
	w.close("hashTree")

	w.close("hashTree")
	w.close("jmeterTestPlan")

	return w.bytes(), e.report, nil
}

// jmxExporter 导出过程中的状态
type jmxExporter struct {
	cfg    *Config
	report *JMXReport

	// shared 各接口共有且同值的请求头，只在线程组级别写一份
	shared map[string]string
	// sharedThink 各接口共有的思考时间，同样只写一份
	sharedThink *ThinkTimeConfig
}

// groupThinkTime 算出该放在线程组级别的思考时间
//
// 顶层 think_time，或每个接口都配了同一套思考时间时（导入侧把组级定时器
// 下发给采样器后正是这种形态），都提到组级
func (e *jmxExporter) groupThinkTime(apis []APIConfig) *ThinkTimeConfig {
	allSame := len(apis) > 0
	for i := range apis {
		if apis[i].ThinkTime.IsZero() || !sameThinkTime(apis[i].ThinkTime, apis[0].ThinkTime) {
			allSame = false
			break
		}
	}
	if allSame {
		return apis[0].ThinkTime
	}
	return e.cfg.ThinkTime
}

// sameThinkTime 两份思考时间是否完全一致
func sameThinkTime(a, b *ThinkTimeConfig) bool {
	if a.IsZero() || b.IsZero() {
		return a.IsZero() && b.IsZero()
	}
	return a.Type == b.Type && a.Delay == b.Delay &&
		a.Range == b.Range && a.Deviation == b.Deviation
}

// groupHeaders 算出该放在线程组级别的请求头
//
// 两个来源：顶层 headers，以及各接口共有且同值的头
//
// 后者不可省：配置加载器会把顶层 headers 合并进每个 api
// （mergeAPIsWithCommon），经它处理过的配置顶层与接口级都有同一批头，
// 只看顶层会漏掉；而直接构造的配置（嵌入式调用、测试）只有顶层有，
// 只看接口级又会把它整个丢掉两个来源都要取
//
// 某个接口用不同的值覆盖了顶层的同名头时，该头不进组级 —— JMeter 对
// 同名头在父子 HeaderManager 间的取舍并不明确，留在各自采样器里才无歧义
func (e *jmxExporter) groupHeaders(apis []APIConfig) map[string]string {
	out := sharedHeaders(apis)
	if out == nil {
		out = map[string]string{}
	}

	for k, v := range e.cfg.Headers {
		if _, ok := out[k]; ok {
			continue // 接口级已有同名头，以接口级的取值为准
		}
		conflict := false
		for i := range apis {
			if got, ok := apis[i].Headers[k]; ok && got != v {
				conflict = true
				break
			}
		}
		if !conflict {
			out[k] = v
		}
	}

	if len(out) == 0 {
		return nil
	}
	return out
}

// sharedHeaders 取所有接口共有且取值相同的请求头
//
// 只有「每个接口都有、且值完全一样」的头才算共有：值不同的头留在各自采样器里，
// 避免同名头在父子 HeaderManager 之间产生取舍歧义
func sharedHeaders(apis []APIConfig) map[string]string {
	if len(apis) == 0 {
		return nil
	}

	shared := map[string]string{}
	for k, v := range apis[0].Headers {
		shared[k] = v
	}
	for i := 1; i < len(apis) && len(shared) > 0; i++ {
		for k, v := range shared {
			if got, ok := apis[i].Headers[k]; !ok || got != v {
				delete(shared, k)
			}
		}
	}
	if len(shared) == 0 {
		return nil
	}
	return shared
}

// subtractHeaders 取 headers 里不在 shared 中（或取值不同）的部分
func subtractHeaders(headers, shared map[string]string) map[string]string {
	if len(headers) == 0 {
		return nil
	}
	out := map[string]string{}
	for k, v := range headers {
		if got, ok := shared[k]; ok && got == v {
			continue
		}
		out[k] = v
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// checkUnmappable 先把没有对应物的配置项一次性报出来
//
// 放在生成之前而不是边生成边报：使用者一眼能看到「这份脚本比原配置少了什么」，
// 不必在一长串 mapped 记录里找
func (e *jmxExporter) checkUnmappable(apis []APIConfig) {
	c := e.cfg

	if c.Protocol != "" && !strings.EqualFold(string(c.Protocol), "http") {
		e.report.drop(JMXDropFatal, "protocol", string(c.Protocol),
			"JMeter 的 .jmx 只覆盖 HTTP 采样器，gRPC/WebSocket 没有等价元素")
	}

	if adv := c.Advanced; adv != nil {
		if adv.EnableBreaker {
			e.report.drop(JMXDropWarn, "advanced.enable_breaker", "",
				"熔断器是 go-stress 独有的，JMeter 没有对应元素，已忽略")
		}
		if adv.EnableRetry {
			e.report.drop(JMXDropWarn, "advanced.enable_retry", "",
				"失败重试没有对应元素，已忽略")
		}
	}

	for i := range apis {
		api := &apis[i]
		for _, ex := range api.Extractors {
			switch ex.Type {
			case types.ExtractorTypeJSONPath, types.ExtractorTypeRegex, types.ExtractorTypeBoundary, types.ExtractorTypeCSS, "":
				// 有对应元素
			default:
				e.report.drop(JMXDropWarn, "extractor", api.Name,
					fmt.Sprintf("提取器 %q 的类型 %s 在 JMeter 里没有直接对应的后置处理器，已忽略",
						ex.Name, ex.Type))
			}
			if ex.Source != "" && ex.Source != ExtractorSourceResponse {
				e.report.drop(JMXDropWarn, "extractor", api.Name,
					fmt.Sprintf("提取器 %q 的 source=%q 无法映射到响应后置处理器，已忽略", ex.Name, ex.Source))
			}
			if len(ex.Transforms) > 0 {
				e.report.drop(JMXDropWarn, "extractor", api.Name,
					fmt.Sprintf("提取器 %q 的 transforms 转换管道无对应元素，导出仅保留原始提取", ex.Name))
			}
		}
		for _, v := range api.Verify {
			if !exportableVerify(v.Type) {
				e.report.drop(JMXDropWarn, "verify", api.Name,
					fmt.Sprintf("验证类型 %s 在 JMeter 里没有对应断言，已忽略", v.Type))
			}
		}
		if len(api.DependsOn) > 0 {
			e.report.drop(JMXDropWarn, "depends_on", api.Name,
				"依赖关系靠采样器在线程组里的先后顺序表达；"+
					"JMeter 没有「依赖失败则跳过」的语义，前置失败时后续仍会发出")
		}
	}
}

// exportableVerify 该验证类型是否有对应的 JMeter 断言
func exportableVerify(t VerifyType) bool {
	switch t {
	case types.VerifyTypeStatusCode, types.VerifyTypeContains,
		types.VerifyTypeRegex, types.VerifyTypeJSONPath,
		types.VerifyTypeResponseTime, types.VerifyTypeResponseSize:
		return true
	}
	return false
}

// emitTestPlan 写 TestPlan 元素
func (e *jmxExporter) emitTestPlan(w *jmxWriter) {
	w.open("TestPlan",
		"guiclass", "TestPlanGui", "testclass", "TestPlan",
		"testname", "go-stress 导出的测试计划", "enabled", "true")
	w.prop("boolProp", "TestPlan.functional_mode", "false")
	w.prop("boolProp", "TestPlan.serialize_threadgroups", "false")
	w.prop("boolProp", "TestPlan.tearDown_on_shutdown", "true")
	w.prop("stringProp", "TestPlan.comments",
		"由 go-stress 导出；仅包含两边都有对应物的元素")

	// 用户定义变量留空：go-stress 的动态变量函数在 JMeter 里对应的是
	// 内置函数调用而非变量，已在各字段里就地翻译
	w.open("elementProp", "name", "TestPlan.user_defined_variables",
		"elementType", "Arguments", "guiclass", "ArgumentsPanel",
		"testclass", "Arguments", "testname", "用户定义的变量", "enabled", "true")
	w.selfClose("collectionProp", "name", "Arguments.arguments")
	w.close("elementProp")

	w.close("TestPlan")
}

// emitThreadGroup 写线程组及其下属元素
func (e *jmxExporter) emitThreadGroup(w *jmxWriter, apis []APIConfig) {
	c := e.cfg

	threads := c.Concurrency
	if threads < 1 {
		threads = 1
	}

	w.open("ThreadGroup",
		"guiclass", "ThreadGroupGui", "testclass", "ThreadGroup",
		"testname", "go-stress 线程组", "enabled", "true")
	w.prop("stringProp", "ThreadGroup.on_sample_error", "continue")
	w.prop("stringProp", "ThreadGroup.num_threads", strconv.FormatUint(threads, 10))

	rampUp := 0
	if c.Advanced != nil && c.Advanced.RampUp > 0 {
		rampUp = int(c.Advanced.RampUp.Seconds())
	}
	w.prop("stringProp", "ThreadGroup.ramp_time", strconv.Itoa(rampUp))

	// 时长模式与次数模式二选一，与导入侧 applyThreadGroup 的判断对称：
	// scheduler=true 时 JMeter 忽略循环次数，故此时循环写 -1（永远）
	byDuration := c.Duration > 0
	loops := "-1"
	if !byDuration {
		n := c.Requests
		if n < 1 {
			n = 1
		}
		loops = strconv.FormatUint(n, 10)
	}

	w.open("elementProp", "name", "ThreadGroup.main_controller",
		"elementType", "LoopController", "guiclass", "LoopControlPanel",
		"testclass", "LoopController", "testname", "循环控制器", "enabled", "true")
	w.prop("boolProp", "LoopController.continue_forever", "false")
	w.prop("stringProp", "LoopController.loops", loops)
	w.close("elementProp")

	w.prop("boolProp", "ThreadGroup.scheduler", strconv.FormatBool(byDuration))
	if byDuration {
		w.prop("stringProp", "ThreadGroup.duration",
			strconv.Itoa(int(c.Duration.Seconds())))
		w.prop("stringProp", "ThreadGroup.delay", "0")
	}
	w.close("ThreadGroup")

	// 线程组的子树
	w.open("hashTree")

	// 共有的请求头只在组级写一份，各采样器只写自己多出来的那些
	//
	// 不能把 cfg.Headers 原样放组级再让各采样器照抄一遍：配置加载器已经把
	// 全局头合并进了每个 api（mergeAPIsWithCommon），照抄会让同一个头在脚本里
	// 出现 1 + N 次JMeter 对同名头在父子 HeaderManager 间的取舍并不明确，
	// 重复写出去是在给使用者埋坑
	e.shared = e.groupHeaders(apis)
	if len(e.shared) > 0 {
		e.emitHeaderManager(w, "公共请求头", e.shared)
	}
	if c.CSVData != nil {
		e.emitCSVDataSet(w, c.CSVData)
	}
	if c.HTTP != nil && c.HTTP.Cache != nil {
		e.emitCacheManager(w, c.HTTP.Cache)
	}
	if c.Advanced != nil && c.Advanced.TargetQPS > 0 {
		e.emitThroughputTimer(w, c.Advanced.TargetQPS)
	}
	// 共有的思考时间上提到组级，与请求头同理
	//
	// 导入侧会把组级定时器下发给每个采样器（JMeter 的作用域规则），
	// 若导出时逐个采样器各写一份，来回转换一次脚本的结构就变一次 ——
	// 使用者在两个工具间同步时会看到无谓的改动
	e.sharedThink = e.groupThinkTime(apis)
	if !e.sharedThink.IsZero() {
		e.emitTimer(w, e.sharedThink, "公共思考时间")
	}

	for i := range apis {
		e.emitSampler(w, &apis[i])
	}

	w.close("hashTree")
}

// ---- 文本与 URL 工具 ----

// ---- 极简 XML 写入器 ----
