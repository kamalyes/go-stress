/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-02-10 17:03:36
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-02-10 17:18:05
 * @FilePath: \go-stress\internal\config\jmeter_misc.go
 * @Description: 未知元素丢弃、吞吐定时器、HTTP 默认值与小工具
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"fmt"
	"strings"
	"time"
)

// dropUnknown 记录一个未支持的元素，并按其是否影响负载定级
func (c *jmxConverter) dropUnknown(n *jmxNode) {
	tag := n.tag()

	// 会改变施加的负载：静默忽略必然得出错误结论
	fatal := map[string]string{
		"PoissonRandomTimer":        "泊松分布定时器没有对应的思考时间类型",
		"ThroughputController":      "吞吐量控制器按比例裁剪请求，忽略它会改变各请求的占比",
		"IfController":              "条件控制器决定请求是否发出，忽略它会多发请求",
		"WhileController":           "循环控制器决定请求发几次，忽略它会改变请求总数",
		"LoopController":            "嵌套循环控制器会改变请求总数",
		"ForeachController":         "遍历控制器按数据条数决定请求次数，忽略它会改变请求总数",
		"RandomController":          "随机控制器每轮只执行其中一个子项，忽略它会把全部子项都发出去",
		"RandomOrderController":     "随机顺序控制器会改变请求顺序",
		"InterleaveControl":         "交替控制器每轮只执行一个子项，忽略它会把全部子项都发出去",
		"SwitchController":          "分支控制器每轮只执行一个子项",
		"RunTime":                   "运行时间控制器限定子项的执行时长",
		"JSR223PreProcessor":        "脚本前置处理器可改写请求内容，无法转换",
		"JSR223PostProcessor":       "脚本后置处理器可改写提取结果，无法转换",
		"JSR223Sampler":             "脚本采样器自行发起请求，无法转换",
		"BeanShellPreProcessor":     "BeanShell 前置处理器可改写请求内容，无法转换",
		"BeanShellPostProcessor":    "BeanShell 后置处理器可改写提取结果，无法转换",
		"BeanShellSampler":          "BeanShell 采样器自行发起请求，无法转换",
		"AuthManager":               "HTTP 授权管理器会自动附加认证头，缺了它请求可能全部被拒",
		"CookieManager":             "Cookie 管理器维护会话，缺了它依赖登录态的请求会失败",
		"ModuleController":          "模块控制器引用别处的可控制器，内容不在本处",
		"IncludeController":         "包含控制器引用外部 .jmx 文件，内容不在本处",
		"TestFragmentController":    "测试片段需由模块控制器引用才会执行",
		"CriticalSectionController": "临界区控制器会串行化子项的执行",
	}

	// 只影响校验强度或统计呈现，不改变发出的请求
	warn := map[string]string{
		// 这三个纯分组容器在 walkGroupTree 里会被下探，正常不会走到这里；
		// 若出现在不该出现的层级（如直接挂在测试计划下），只提示口径差异
		"TransactionController": "事务控制器的子请求已逐个导入，但「一次事务」的合并耗时统计不复现",
		"GenericController":     "简单控制器的子请求已逐个导入",
		"RecordingController":   "录制容器的子请求已逐个导入",
		"XPathAssertion":        "XPath 断言不受支持（go-stress 面向 JSON，无 XML 路径验证）",
		"XPath2Assertion":       "XPath2 断言不受支持",
		"HTMLAssertion":         "HTML 合法性断言不受支持",
		"MD5HexAssertion":       "MD5 断言不受支持",
		"SMIMEAssertion":        "SMIME 断言不受支持",
		"CompareAssertion":      "比较断言不受支持",
		"XPathExtractor":        "XPath 提取器不受支持",
		"XPath2Extractor":       "XPath2 提取器不受支持",
		"DebugPostProcessor":    "调试后置处理器只产出调试信息，无需转换",
		"DebugSampler":          "调试采样器不发真实请求",
		"UserParameters":        "用户参数（按线程轮换的变量）不受支持，可改用 CSV 数据源",
		"DNSCacheManager":       "DNS 缓存管理器不受支持",
		"KeystoreConfig":        "密钥库配置不受支持",
		"LoginConfig":           "登录配置不受支持",
	}

	// 纯粹的结果收集与展示，对负载没有任何影响
	info := map[string]bool{
		"ResultCollector": true, "ViewResultsFullVisualizer": true,
		"SummaryReport": true, "StatVisualizer": true, "TableVisualizer": true,
		"GraphVisualizer": true, "SplineVisualizer": true, "MonitorHealthVisualizer": true,
		"SimpleDataWriter": true, "AssertionVisualizer": true, "ComparisonVisualizer": true,
		"MailerResultCollector": true, "BackendListener": true, "TestPlan": true,
		"WorkBench": true, "kg.apc.jmeter.vizualizers.CorrectedResultCollector": true,
	}

	// 记下被跳过的容器类元素，供「一个采样器都没找到」时给出有用的原因
	if strings.HasSuffix(tag, "Controller") || tag == "InterleaveControl" || tag == "RunTime" {
		c.skippedContainers = append(c.skippedContainers, tag)
	}

	switch {
	case info[tag]:
		c.report.drop(JMXDropInfo, tag, n.label(), "监听器/结果展示元素，不影响施加的负载")
	case fatal[tag] != "":
		c.report.drop(JMXDropFatal, tag, n.label(), fatal[tag])
	case warn[tag] != "":
		c.report.drop(JMXDropWarn, tag, n.label(), warn[tag])
	default:
		// 认不出来的一律按会影响负载处理：宁可挡下让人确认，不可默默放过
		c.report.drop(JMXDropFatal, tag, n.label(),
			"未知元素，无法判断它是否影响施加的负载；请确认后决定是否忽略")
	}
}

// msToDuration 把 JMeter 的毫秒数转为 Duration
func msToDuration(ms float64) time.Duration {
	if ms <= 0 {
		return 0
	}
	return time.Duration(ms * float64(time.Millisecond))
}

// splitJMeterList 拆分 JMeter 的分号分隔列表
func splitJMeterList(s string) []string {
	if strings.TrimSpace(s) == "" {
		return nil
	}
	parts := strings.Split(s, ";")
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		out = append(out, strings.TrimSpace(p))
	}
	return out
}

// sanitizeAPIName 把采样器名整理成可用作变量前缀的 API 名
// 提取变量以 "apiName.varName" 为键，名字里带点号会把键切错
func sanitizeAPIName(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "request"
	}
	s = strings.NewReplacer(".", "_", " ", "_", "\t", "_").Replace(s)
	return s
}

// describeThinkTime 渲染思考时间用于报告
func describeThinkTime(c *ThinkTimeConfig) string {
	if c.IsZero() {
		return "无"
	}
	switch c.Type {
	case ThinkTimeUniform:
		return fmt.Sprintf("%s + [0,%s) 均匀分布", c.Delay, c.Range)
	case ThinkTimeGaussian:
		return fmt.Sprintf("%s ± %s 正态分布", c.Delay, c.Deviation)
	default:
		return c.Delay.String()
	}
}

// applyThroughputTimer 把吞吐量定时器转为目标速率
//
// JMeter 的 throughput 单位是「每分钟请求数」，此处换成每秒
// 它与思考时间是两套机制：思考时间约束的是单个虚拟用户的操作间隔（闭环），
// 吞吐量定时器约束的是全局到达率（开环），两者可以共存
func (c *jmxConverter) applyThroughputTimer(n *jmxNode, cfg *Config) {
	perMinute := n.propFloat("throughput", 0)
	if perMinute <= 0 {
		// PreciseThroughputTimer 用的是另一组字段名
		perMinute = n.propFloat("throughputPeriod", 0)
		if perMinute <= 0 {
			c.report.drop(JMXDropWarn, n.tag(), n.label(), "吞吐量定时器没有有效的速率值，已忽略")
			return
		}
	}

	qps := perMinute / 60

	// calcMode 决定脚本里的速率是「全局共享」还是「每线程各自」：
	//   0 = 仅当前线程（每个线程各跑这个速率）
	//   1~4 = 当前线程组内/全部线程共享（含 shared 变体）
	// go-stress 的限流器是全局共享的，对应 1 及以上mode=0 时总到达率应为
	// 速率 × 并发数，据此换算而非原样照搬——照搬会让实际压力小到并发倍数分之一
	if n.propInt("calcMode", 1) == 0 {
		threads := cfg.Concurrency
		if threads == 0 {
			threads = 1
		}
		total := qps * float64(threads)
		c.report.drop(JMXDropWarn, n.tag(), n.label(),
			fmt.Sprintf("calcMode=0 表示每个线程各跑 %.2f/s，而 go-stress 只有全局速率；"+
				"已按并发 %d 换算为全局 %.2f/s", qps, threads, total))
		qps = total
	}

	if cfg.Advanced == nil {
		cfg.Advanced = &AdvancedConfig{}
	}
	if cfg.Advanced.TargetQPS > 0 {
		c.report.drop(JMXDropWarn, n.tag(), n.label(),
			fmt.Sprintf("已有目标速率 %.2f/s，此处的 %.2f/s 被忽略；go-stress 只有一个全局速率",
				cfg.Advanced.TargetQPS, qps))
		return
	}

	cfg.Advanced.TargetQPS = qps

	c.report.addMapped("%s → 定速 %.2f 请求/秒（脚本写的是 %.0f/分钟）", n.tag(), qps, perMinute)
}

// applyHTTPDefaults 记录 HTTP 请求默认值（ConfigTestElement / HttpDefaultsGui）
//
// JMeter 脚本极常把域名、端口、协议统一写在这里，采样器只填 path
// 之前把它判为无法导入，等于让这类脚本的全部采样器都因缺 domain 而失败
func (c *jmxConverter) applyHTTPDefaults(n *jmxNode, cfg *Config) {
	// ConfigTestElement 是个通用标签，HTTP 默认值只是它的一种用法；
	// 靠是否带 HTTPSampler.* 字段来判别，比认 guiclass 更宽容
	hasHTTPFields := false
	for _, name := range []string{
		"HTTPSampler.domain", "HTTPSampler.port", "HTTPSampler.protocol",
		"HTTPSampler.path", "HTTPSampler.response_timeout", "HTTPSampler.connect_timeout",
	} {
		if v, ok := n.prop(name); ok && v != "" {
			hasHTTPFields = true
			break
		}
	}
	if !hasHTTPFields {
		c.report.drop(JMXDropWarn, n.tag(), n.label(),
			"该配置元件没有 HTTP 相关字段，无法判断其作用，已忽略")
		return
	}

	if c.httpDefaults != nil {
		c.report.drop(JMXDropWarn, n.tag(), n.label(),
			"存在多份 HTTP 请求默认值，后者已忽略；go-stress 只保留一份")
		return
	}
	c.httpDefaults = n

	var parts []string
	if v := n.propString("HTTPSampler.protocol", ""); v != "" {
		parts = append(parts, "protocol="+v)
	}
	if v := n.propString("HTTPSampler.domain", ""); v != "" {
		parts = append(parts, "domain="+v)
	}
	if v := n.propString("HTTPSampler.port", ""); v != "" && v != "0" {
		parts = append(parts, "port="+v)
	}

	// 超时登记为候选，由 resolveTimeout 统一取舍
	if d := c.readTimeout(n, "HTTP 请求默认值"); d > 0 {
		parts = append(parts, "timeout="+d.String())
	}

	c.report.addMapped("HTTP 请求默认值「%s」→ %s", n.label(), strings.Join(parts, " "))
}

// uniqueStrings 去重且保持原序
func uniqueStrings(in []string) []string {
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		if seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}
