/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-02-10 17:03:36
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-02-10 17:18:05
 * @FilePath: \go-stress\internal\config\jmeter_assert.go
 * @Description: 断言、提取器与超时读取
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/kamalyes/go-stress/pkg/cssselect"
	"github.com/kamalyes/go-stress/pkg/types"
)

// readResponseAssertion 转换 ResponseAssertion
//
// JMeter 用位掩码表达匹配方式：MATCH=1 CONTAINS=2 NOT=4 EQUALS=8 SUBSTRING=16 OR=32
func (c *jmxConverter) readResponseAssertion(n *jmxNode) []VerifyConfig {
	const (
		flagMatch     = 1
		flagContains  = 2
		flagNot       = 4
		flagEquals    = 8
		flagSubstring = 16
		flagOr        = 32
	)

	field := n.propString("Assertion.test_field", "Assertion.response_data")
	testType := n.propInt("Assertion.test_type", flagSubstring)
	negate := testType&flagNot != 0

	// JMeter 的 collectionProp 名字确实拼错成 Asserion，两种都认
	items := n.collection("Asserion.test_strings")
	if items == nil {
		items = n.collection("Assertion.test_strings")
	}

	var values []string
	for i := range items {
		if v := strings.TrimSpace(items[i].Text); v != "" {
			values = append(values, c.convertText(v))
		}
	}
	if len(values) == 0 {
		c.report.drop(JMXDropWarn, n.tag(), n.label(), "断言没有填任何期望值，已忽略")
		return nil
	}

	if testType&flagOr != 0 && len(values) > 1 {
		c.report.drop(JMXDropWarn, n.tag(), n.label(),
			"断言用了「或」组合多个期望值，而 go-stress 的多条验证之间是「与」；"+
				"已逐条转换，校验会比脚本更严格")
	}

	var out []VerifyConfig
	for _, v := range values {
		switch field {
		case "Assertion.response_code":
			op := types.OpEQ
			if negate {
				op = types.OpNE
			}
			out = append(out, VerifyConfig{
				Type:        types.VerifyTypeStatusCode,
				Operator:    op,
				Expect:      v,
				Description: "由 ResponseAssertion(response_code) 转换",
			})

		case "Assertion.response_data":
			switch {
			case testType&flagMatch != 0:
				if negate {
					c.report.drop(JMXDropWarn, n.tag(), n.label(),
						"「不匹配正则」没有对应的验证类型，该条已跳过")
					continue
				}
				out = append(out, VerifyConfig{
					Type:        types.VerifyTypeRegex,
					Expect:      v,
					Description: "由 ResponseAssertion(matches) 转换",
				})
			case testType&(flagSubstring|flagContains) != 0:
				op := types.OpContains
				if negate {
					op = types.OpNotContains
				}
				out = append(out, VerifyConfig{
					Type:        types.VerifyTypeContains,
					Operator:    op,
					Expect:      v,
					Description: "由 ResponseAssertion(substring) 转换",
				})
			case testType&flagEquals != 0:
				c.report.drop(JMXDropWarn, n.tag(), n.label(),
					"「响应体全文相等」没有对应的验证类型，该条已跳过")
				continue
			default:
				c.report.drop(JMXDropWarn, n.tag(), n.label(),
					fmt.Sprintf("无法识别的断言匹配方式 test_type=%d，该条已跳过", testType))
				continue
			}

		default:
			c.report.drop(JMXDropWarn, n.tag(), n.label(),
				fmt.Sprintf("断言作用于 %s，go-stress 只支持 response_code 与 response_data，该条已跳过", field))
			continue
		}
	}
	return out
}

// readJSONPathAssertion 转换 JSON Assertion
func (c *jmxConverter) readJSONPathAssertion(n *jmxNode) *VerifyConfig {
	path := n.propString("JSON_PATH", "")
	if path == "" {
		c.report.drop(JMXDropWarn, n.tag(), n.label(), "JSON 断言没有填 JSONPath，已忽略")
		return nil
	}

	v := VerifyConfig{
		Type:        types.VerifyTypeJSONPath,
		JSONPath:    c.convertText(path),
		Description: "由 JSONPathAssertion 转换",
	}

	if !n.propBool("JSONVALIDATION", false) {
		// 只校验路径存在，没有期望值
		v.Operator = types.OpNotEmpty
		return &v
	}

	expect := c.convertText(n.propString("EXPECTED_VALUE", ""))
	if n.propBool("ISREGEX", false) {
		v.Operator = types.OpRegex
		v.Regex = true
	} else if n.propBool("INVERT", false) {
		v.Operator = types.OpNE
	} else {
		v.Operator = types.OpEQ
	}
	v.Expect = expect
	return &v
}

// readSizeAssertion 转换 SizeAssertion
func (c *jmxConverter) readSizeAssertion(n *jmxNode) *VerifyConfig {
	size := n.propInt("SizeAssertion.size", -1)
	if size < 0 {
		return nil
	}

	// SizeAssertion.operator: 1=等于 2=不等于 3=大于 4=小于 5=大于等于 6=小于等于
	var op types.ExpectOperator
	switch n.propInt("SizeAssertion.operator", 1) {
	case 2:
		op = types.OpNE
	case 3:
		op = types.OpGT
	case 4:
		op = types.OpLT
	case 5:
		op = types.OpGTE
	case 6:
		op = types.OpLTE
	default:
		op = types.OpEQ
	}

	return &VerifyConfig{
		Type:        types.VerifyTypeResponseSize,
		Operator:    op,
		Expect:      size,
		Description: "由 SizeAssertion 转换",
	}
}

// readJSONExtractors 转换 JSON Extractor（一个元素可声明多个变量，以分号分隔）
func (c *jmxConverter) readJSONExtractors(n *jmxNode) []ExtractorConfig {
	names := splitJMeterList(n.propString("JSONPostProcessor.referenceNames", ""))
	paths := splitJMeterList(n.propString("JSONPostProcessor.jsonPathExprs", ""))
	defaults := splitJMeterList(n.propString("JSONPostProcessor.defaultValues", ""))

	if len(names) == 0 || len(paths) == 0 {
		c.report.drop(JMXDropWarn, n.tag(), n.label(), "JSON 提取器缺少变量名或 JSONPath，已忽略")
		return nil
	}
	if len(names) != len(paths) {
		c.report.drop(JMXDropWarn, n.tag(), n.label(),
			fmt.Sprintf("变量名 %d 个与 JSONPath %d 个数量不符，按较少者转换", len(names), len(paths)))
	}

	count := min(len(names), len(paths))
	out := make([]ExtractorConfig, 0, count)
	for i := 0; i < count; i++ {
		e := ExtractorConfig{
			Name:     names[i],
			Type:     types.ExtractorTypeJSONPath,
			JSONPath: c.convertText(paths[i]),
			Source:   ExtractorSourceResponse,
		}
		if i < len(defaults) {
			e.Default = defaults[i]
		}
		out = append(out, e)
	}
	return out
}

// readRegexExtractor 转换正则提取器
func (c *jmxConverter) readRegexExtractor(n *jmxNode) *ExtractorConfig {
	name := n.propString("RegexExtractor.refname", "")
	expr, _ := n.propRaw("RegexExtractor.regex")
	if name == "" || expr == "" {
		c.report.drop(JMXDropWarn, n.tag(), n.label(), "正则提取器缺少变量名或表达式，已忽略")
		return nil
	}

	match, ok := c.readBodyExtractorOptions(n, 1)
	if !ok {
		return nil
	}
	if tpl := n.propString("RegexExtractor.template", "$1$"); tpl != "$1$" {
		c.report.drop(JMXDropWarn, n.tag(), n.label(),
			fmt.Sprintf("模板 %q 不受支持，只取第一个捕获组", tpl))
	}

	defaultValue, _ := n.propRaw("RegexExtractor.default")
	return &ExtractorConfig{
		Name:        name,
		Type:        types.ExtractorTypeRegex,
		Regex:       expr,
		MatchNumber: match,
		Source:      ExtractorSourceResponse,
		Default:     defaultValue,
	}
}

// readBodyExtractorOptions 只映射响应正文上的确定性匹配，无法等价转换的模式明确跳过
func (c *jmxConverter) readBodyExtractorOptions(n *jmxNode, defaultMatch int) (int, bool) {
	if field := n.propString(n.tag()+".useHeaders", "false"); field != "false" {
		c.report.drop(JMXDropWarn, n.tag(), n.label(),
			fmt.Sprintf("提取源 useHeaders=%q 不受支持，该提取器已跳过", field))
		return 0, false
	}
	if scope := n.propString("Sample.scope", "parent"); scope != "parent" {
		c.report.drop(JMXDropWarn, n.tag(), n.label(),
			fmt.Sprintf("提取作用域 %q 不受支持，该提取器已跳过", scope))
		return 0, false
	}
	raw := n.propString(n.tag()+".match_number", strconv.Itoa(defaultMatch))
	match, err := strconv.Atoi(raw)
	if err != nil || match <= 0 {
		c.report.drop(JMXDropWarn, n.tag(), n.label(),
			fmt.Sprintf("match_number=%q 不支持；仅支持正整数第 N 次匹配，随机/全部/动态匹配已跳过", raw))
		return 0, false
	}
	return match, true
}

func (c *jmxConverter) readBoundaryExtractor(n *jmxNode) *ExtractorConfig {
	name := n.propString("BoundaryExtractor.refname", "")
	if name == "" {
		c.report.drop(JMXDropWarn, n.tag(), n.label(), "边界提取器缺少变量名，已忽略")
		return nil
	}
	match, ok := c.readBodyExtractorOptions(n, 0)
	if !ok {
		return nil
	}
	left, _ := n.propRaw("BoundaryExtractor.lboundary")
	right, _ := n.propRaw("BoundaryExtractor.rboundary")
	if jmxVarPattern.MatchString(left+right) || hasJMeterFunc(left+right) {
		c.report.drop(JMXDropWarn, n.tag(), n.label(), "动态边界不受支持，该提取器已跳过")
		return nil
	}
	defaultValue, _ := n.propRaw("BoundaryExtractor.default")
	c.report.addMapped("边界提取器「%s」→ BOUNDARY，第 %d 次匹配", name, match)
	return &ExtractorConfig{Name: name, Type: types.ExtractorTypeBoundary,
		LeftBoundary: left, RightBoundary: right, MatchNumber: match,
		Source: ExtractorSourceResponse, Default: defaultValue}
}

// readEmbeddedResources 导入「Retrieve All Embedded Resources」
//
// JMeter 不限制域名，只按 URL 正则过滤，所以导入为 all_hosts；没勾并行下载时逐个拉，即并发 1
func (c *jmxConverter) readEmbeddedResources(n *jmxNode) *EmbeddedResourcesConfig {
	if !n.propBool("HTTPSampler.image_parser", false) {
		return nil
	}
	cfg := &EmbeddedResourcesConfig{AllHosts: true, Concurrency: 1}
	if n.propBool("HTTPSampler.concurrentDwn", false) {
		cfg.Concurrency = n.propInt("HTTPSampler.concurrentPool", resourcesDefaultConcurrency)
	}
	cfg.Include, _ = n.propRaw("HTTPSampler.embedded_url_re")
	cfg.Exclude, _ = n.propRaw("HTTPSampler.embedded_url_exclude_re")
	for _, expr := range []string{cfg.Include, cfg.Exclude} {
		if _, err := regexp.Compile(expr); err != nil {
			c.report.drop(JMXDropWarn, n.tag(), n.label(), fmt.Sprintf("内嵌资源 URL 正则 %q 不合法，已不下载内嵌资源", expr))
			return nil
		}
	}
	c.report.addMapped("采样器「%s」下载内嵌资源 → embedded_resources，并发 %d", n.label(), cfg.Concurrency)
	return cfg
}

// readHTMLExtractor 导入 CSS 选择器提取器；选择器按运行期同一套规则校验，不支持的写法导入时就跳过
func (c *jmxConverter) readHTMLExtractor(n *jmxNode) *ExtractorConfig {
	name := n.propString("HtmlExtractor.refname", "")
	if name == "" {
		c.report.drop(JMXDropWarn, n.tag(), n.label(), "CSS 选择器提取器缺少变量名，已忽略")
		return nil
	}
	match, ok := c.readBodyExtractorOptions(n, 0)
	if !ok {
		return nil
	}
	expr, _ := n.propRaw("HtmlExtractor.expr")
	attribute, _ := n.propRaw("HtmlExtractor.attribute")
	if jmxVarPattern.MatchString(expr+attribute) || hasJMeterFunc(expr+attribute) {
		c.report.drop(JMXDropWarn, n.tag(), n.label(), "动态选择器不受支持，该提取器已跳过")
		return nil
	}
	if _, err := cssselect.Parse(expr); err != nil {
		c.report.drop(JMXDropWarn, n.tag(), n.label(), err.Error()+"，该提取器已跳过")
		return nil
	}
	defaultValue, _ := n.propRaw("HtmlExtractor.default")
	c.report.addMapped("CSS 选择器提取器「%s」→ CSS，第 %d 次匹配", name, match)
	return &ExtractorConfig{Name: name, Type: types.ExtractorTypeCSS,
		Selector: expr, Attribute: strings.TrimSpace(attribute), MatchNumber: match,
		Source: ExtractorSourceResponse, Default: defaultValue}
}

// readTimeout 从元素上读超时并登记为候选，返回登记的时长（0 表示没有）
//
// go-stress 的 Timeout 是整个请求的截止时间，而 JMeter 把连接与等待响应
// 分成两个值，最坏情况是两者之和，故按和登记
func (c *jmxConverter) readTimeout(n *jmxNode, source string) time.Duration {
	connect := time.Duration(n.propInt("HTTPSampler.connect_timeout", 0)) * time.Millisecond
	response := time.Duration(n.propInt("HTTPSampler.response_timeout", 0)) * time.Millisecond
	total := connect + response
	if total <= 0 {
		return 0
	}

	// 两项都填了才需要解释：go-stress 没有独立的连接超时，
	// 按「连接 + 等待」之和折算成整体截止时间
	if connect > 0 && response > 0 {
		c.report.drop(JMXDropWarn, n.tag(), n.label(),
			fmt.Sprintf("连接超时 %s 与响应超时 %s 没有各自独立的配置项，"+
				"已按两者之和 %s 并入请求整体超时 —— 只取响应超时会让"+
				"「连接慢但各自未超限」的请求被提前判失败", connect, response, total))
	}

	c.timeouts = append(c.timeouts, jmxTimeout{source: source, d: total})
	return total
}

// resolveTimeout 把收集到的多处超时归并成一个全局 timeout
//
// 取最大值而非最小：取最小会让本来允许跑更久的请求被提前判超时，
// 凭空制造失败，而失败计数是压测结论里最敏感的那个数
func (c *jmxConverter) resolveTimeout(cfg *Config) {
	if len(c.timeouts) == 0 {
		return
	}

	max := c.timeouts[0]
	differ := false
	for _, t := range c.timeouts[1:] {
		if t.d != max.d {
			differ = true
		}
		if t.d > max.d {
			max = t
		}
	}

	cfg.Timeout = max.d
	if differ {
		c.report.drop(JMXDropWarn, "timeout", "",
			fmt.Sprintf("脚本里有 %d 处不同的超时设定，而 go-stress 只有一个全局 timeout；"+
				"已取最大的 %s（来自%s）—— 取最小会让本可跑更久的请求被提前判超时",
				len(c.timeouts), max.d, max.source))
	} else {
		c.report.addMapped("超时 %s → timeout", max.d)
	}
}
