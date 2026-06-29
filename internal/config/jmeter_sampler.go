/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-02-10 17:03:36
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-02-10 17:18:05
 * @FilePath: \go-stress\internal\config\jmeter_sampler.go
 * @Description: HTTP 取样器、请求头、计时器与 CSV 数据集转换
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"fmt"
	"path/filepath"
	"strings"

	"github.com/kamalyes/go-stress/pkg/types"
)

// buildAPI 把一个 HTTP 采样器及其子树转换为 APIConfig
func (c *jmxConverter) buildAPI(n, tree *jmxNode, groupHeaders map[string]string, groupThink *ThinkTimeConfig) *APIConfig {
	// 配置元件先于 URL/报文解析注册：采样器自身的 URL 就可能引用它们
	for _, p := range pairsOf(tree) {
		if p.Node.isEnabled() {
			switch p.Node.tag() {
			case "CounterConfig", "RandomVariableConfig":
				c.registerParamVar(p.Node)
			}
		}
	}

	// 采样器自身的超时同样登记为候选：JMeter 的 HTTP Request 界面上就有
	// Connect/Response Timeout，逐个采样器填写比写在默认值里更常见
	c.readTimeout(n, fmt.Sprintf("采样器「%s」", n.label()))

	rawURL, err := c.samplerURL(n)
	if err != nil {
		c.report.drop(JMXDropFatal, n.tag(), n.label(), err.Error())
		return nil
	}

	api := &APIConfig{
		Name:   sanitizeAPIName(n.label()),
		URL:    rawURL,
		Method: strings.ToUpper(n.propString("HTTPSampler.method", "GET")),
	}
	api.EmbeddedResources = c.readEmbeddedResources(n)

	// 请求头：组级为底，采样器自身的覆盖之
	headers := map[string]string{}
	for k, v := range groupHeaders {
		headers[k] = v
	}

	think := groupThink
	sync := c.groupSync
	var detail []string

	for _, p := range pairsOf(tree) {
		child := p.Node
		if !child.isEnabled() {
			c.report.drop(JMXDropInfo, child.tag(), child.label(), "元素在脚本中已禁用，JMeter 不会执行它")
			continue
		}

		switch child.tag() {
		case "HeaderManager":
			for k, v := range c.readHeaders(child) {
				headers[k] = v
			}

		case "ResponseAssertion":
			api.Verify = append(api.Verify, c.readResponseAssertion(child)...)
		case "JSONPathAssertion":
			if v := c.readJSONPathAssertion(child); v != nil {
				api.Verify = append(api.Verify, *v)
			}
		case "DurationAssertion":
			if ms := child.propInt("DurationAssertion.duration", 0); ms > 0 {
				api.Verify = append(api.Verify, VerifyConfig{
					Type:        types.VerifyTypeResponseTime,
					Operator:    types.OpLTE,
					Expect:      ms,
					Description: "由 DurationAssertion 转换",
				})
			}
		case "SizeAssertion":
			if v := c.readSizeAssertion(child); v != nil {
				api.Verify = append(api.Verify, *v)
			}

		case "JSONPostProcessor":
			api.Extractors = append(api.Extractors, c.readJSONExtractors(child)...)
		case "RegexExtractor":
			if e := c.readRegexExtractor(child); e != nil {
				api.Extractors = append(api.Extractors, *e)
			}
		case "BoundaryExtractor":
			if e := c.readBoundaryExtractor(child); e != nil {
				api.Extractors = append(api.Extractors, *e)
			}
		case "HtmlExtractor":
			if e := c.readHTMLExtractor(child); e != nil {
				api.Extractors = append(api.Extractors, *e)
			}

		case "ConstantTimer", "UniformRandomTimer", "GaussianRandomTimer":
			if tt := c.readTimer(child); tt != nil {
				think = tt
			}

		case "SyncTimer":
			sync = c.readSyncTimer(child, nil)

		case "CounterConfig", "RandomVariableConfig":
			// 已在 buildAPI 开头提前注册，这里跳过即可

		default:
			c.dropUnknown(child)
		}
	}

	if len(headers) > 0 {
		api.Headers = headers
	}
	if !think.IsZero() {
		api.ThinkTime = think
	}
	if sync != nil {
		r := *sync
		api.Rendezvous = &r
		detail = append(detail, fmt.Sprintf("集合点 %d 人", r.Size))
	}

	if body, ok := c.samplerBody(n); ok {
		api.Body = body
	}

	if len(api.Verify) > 0 {
		detail = append(detail, fmt.Sprintf("%d 条验证", len(api.Verify)))
	}
	if len(api.Extractors) > 0 {
		detail = append(detail, fmt.Sprintf("%d 个提取器", len(api.Extractors)))
	}
	if !api.ThinkTime.IsZero() {
		detail = append(detail, "思考时间 "+describeThinkTime(api.ThinkTime))
	}
	suffix := ""
	if len(detail) > 0 {
		suffix = "（" + strings.Join(detail, "、") + "）"
	}
	c.report.addMapped("请求「%s」%s %s%s", api.Name, api.Method, api.URL, suffix)

	return api
}

// samplerURL 由 protocol/domain/port/path 拼出完整 URL
func (c *jmxConverter) samplerURL(n *jmxNode) (string, error) {
	// 空字段回落到 HTTP 请求默认值，与 JMeter 的行为一致：
	// 默认值只填补采样器留空的字段，不做前缀拼接
	field := func(name string) string {
		if v := n.propString(name, ""); v != "" {
			return c.convertText(v)
		}
		if c.httpDefaults != nil {
			return c.convertText(c.httpDefaults.propString(name, ""))
		}
		return ""
	}

	path := field("HTTPSampler.path")
	domain := field("HTTPSampler.domain")

	// path 本身可能已是完整 URL（脚本里常直接写死）
	if strings.HasPrefix(path, "http://") || strings.HasPrefix(path, "https://") {
		return path, nil
	}

	if domain == "" {
		return "", fmt.Errorf("采样器与 HTTP 请求默认值里都没有 domain，" +
			"且 path 也不是完整 URL，无从得出请求地址")
	}

	scheme := strings.ToLower(field("HTTPSampler.protocol"))
	if scheme != "http" && scheme != "https" {
		scheme = "http"
	}

	host := domain
	if port := field("HTTPSampler.port"); port != "" && port != "0" {
		// 默认端口不写进 URL，保持与脚本观感一致
		if !(scheme == "http" && port == "80") && !(scheme == "https" && port == "443") {
			host = domain + ":" + port
		}
	}

	if path != "" && !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	return scheme + "://" + host + path, nil
}

// samplerBody 取请求体
//
// JMeter 有两种写法：postBodyRaw=true 时 Arguments 的首个值即原始报文；
// 否则 Arguments 是「名=值」的表单参数
func (c *jmxConverter) samplerBody(n *jmxNode) (string, bool) {
	args := n.element("HTTPsampler.Arguments")
	if args == nil {
		args = n.element("HTTPSampler.Arguments")
	}
	if args == nil {
		return "", false
	}

	items := args.collection("Arguments.arguments")
	if len(items) == 0 {
		return "", false
	}

	if n.propBool("HTTPSampler.postBodyRaw", false) {
		raw, _ := items[0].propRaw("Argument.value")
		if raw == "" {
			return "", false
		}
		converted := c.convertText(raw)
		if hasJMeterFunc(converted) {
			c.report.drop(JMXDropWarn, "HTTPSamplerProxy", n.label(),
				"请求体里的某些 JMeter 内置函数没有等价物（如带格式串的 __time），"+
					"已原样保留但不会被求值")
		}
		return converted, true
	}

	// 表单参数：拼成 a=1&b=2
	var parts []string
	for i := range items {
		name := items[i].propString("Argument.name", "")
		val := items[i].propString("Argument.value", "")
		if name == "" {
			continue
		}
		parts = append(parts, c.convertText(name)+"="+c.convertText(val))
	}
	if len(parts) == 0 {
		return "", false
	}
	return strings.Join(parts, "&"), true
}

// readHeaders 读 HeaderManager
func (c *jmxConverter) readHeaders(n *jmxNode) map[string]string {
	out := map[string]string{}
	for _, item := range n.collection("HeaderManager.headers") {
		name := item.propString("Header.name", "")
		if name == "" {
			continue
		}
		out[c.convertText(name)] = c.convertText(item.propString("Header.value", ""))
	}
	return out
}

// readArguments 读 Arguments / 用户定义变量
func (c *jmxConverter) readArguments(n *jmxNode) map[string]string {
	out := map[string]string{}
	for _, item := range n.collection("Arguments.arguments") {
		name := item.propString("Argument.name", "")
		if name == "" {
			continue
		}
		out[name] = item.propString("Argument.value", "")
	}
	return out
}

// readTimer 把 JMeter 的定时器转成思考时间
// readSyncTimer 读 JMeter 的 Synchronizing Timer
//
// groupSize 为 0 表示线程组的全部线程，取已导入的并发；timeoutInMs 为 0 表示一直等，
// 这里留给默认超时：按请求数压测时最后一批凑不满，一直等会让整轮卡死
func (c *jmxConverter) readSyncTimer(n *jmxNode, cfg *Config) *RendezvousConfig {
	size := int(n.propFloat("groupSize", 0))
	if size <= 0 && cfg != nil {
		size = int(cfg.Concurrency)
	}
	if size <= 0 {
		size = 1
	}
	r := &RendezvousConfig{Size: size, Timeout: msToDuration(n.propFloat("timeoutInMs", 0))}
	if r.Timeout == 0 {
		r.Timeout = rendezvousDefaultTimeout
		c.report.drop(JMXDropWarn, n.tag(), n.label(),
			fmt.Sprintf("集合点没有设超时（JMeter 会一直等），已按默认 %s 超时放行，避免最后一批凑不满时卡住", rendezvousDefaultTimeout))
	}
	return r
}

func (c *jmxConverter) readTimer(n *jmxNode) *ThinkTimeConfig {
	switch n.tag() {
	case "ConstantTimer":
		d := msToDuration(n.propFloat("ConstantTimer.delay", 0))
		if d <= 0 {
			return nil
		}
		return (&ThinkTimeConfig{Type: ThinkTimeConstant, Delay: d}).Normalize()

	case "UniformRandomTimer":
		// JMeter 的 UniformRandomTimer: delay 为固定偏移，range 为随机上界
		delay := msToDuration(n.propFloat("ConstantDelayOffset", 0))
		rng := msToDuration(n.propFloat("RandomTimer.range", 0))
		if delay <= 0 && rng <= 0 {
			return nil
		}
		return (&ThinkTimeConfig{Type: ThinkTimeUniform, Delay: delay, Range: rng}).Normalize()

	case "GaussianRandomTimer":
		delay := msToDuration(n.propFloat("ConstantDelayOffset", 0))
		dev := msToDuration(n.propFloat("RandomTimer.range", 0))
		if delay <= 0 && dev <= 0 {
			return nil
		}
		return (&ThinkTimeConfig{Type: ThinkTimeGaussian, Delay: delay, Deviation: dev}).Normalize()
	}
	return nil
}

// applyCSVDataSet 把 CSVDataSet 转成 CSV 数据源配置
func (c *jmxConverter) applyCSVDataSet(n *jmxNode, cfg *Config) {
	path := n.propString("filename", "")
	if path == "" {
		c.report.drop(JMXDropFatal, n.tag(), n.label(), "CSVDataSet 没有 filename，无法确定数据文件")
		return
	}
	// JMeter 脚本里多为相对 .jmx 的路径
	if !filepath.IsAbs(path) {
		path = filepath.Join(c.baseDir, path)
	}

	if cfg.CSVData != nil {
		c.report.drop(JMXDropFatal, n.tag(), n.label(),
			"存在多个 CSVDataSet，而 go-stress 目前只支持一个数据源；"+
				"多份数据会改变参数组合，请合并成一个 CSV 后再导入")
		return
	}

	var names []string
	if raw := n.propString("variableNames", ""); raw != "" {
		for _, s := range strings.Split(raw, ",") {
			if s = strings.TrimSpace(s); s != "" {
				names = append(names, s)
			}
		}
	}

	recycle := n.propBool("recycle", true)
	sharing := CSVSharingAll
	switch mode := n.propString("shareMode", ""); {
	case strings.Contains(mode, "thread") && !strings.Contains(mode, "group"):
		// shareMode.thread = 每线程独立
		sharing = CSVSharingWorker
	case mode != "" && !strings.Contains(mode, "all"):
		c.report.drop(JMXDropWarn, n.tag(), n.label(),
			fmt.Sprintf("shareMode=%q 没有完全对应的语义，已按全局共享处理", mode))
	}

	cfg.CSVData = &CSVDataConfig{
		Path:            path,
		Variables:       names,
		Delimiter:       n.propString("delimiter", ","),
		Recycle:         &recycle,
		IgnoreFirstLine: n.propBool("ignoreFirstLine", false),
		Sharing:         sharing,
	}

	if n.propBool("stopThread", false) && recycle {
		c.report.drop(JMXDropWarn, n.tag(), n.label(),
			"同时配了 recycle=true 与 stopThread=true，JMeter 以 recycle 优先，此处同样按回绕处理")
	}

	c.report.addMapped("CSVDataSet「%s」→ csv_data（%s，sharing=%s，recycle=%v）",
		n.label(), path, sharing, recycle)
}
