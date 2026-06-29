/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\internal\config\jmeter_assert_test.go
 * @Description: 测试 jmeter_assert.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"fmt"
	"testing"
	"time"

	"github.com/kamalyes/go-stress/pkg/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// responseAssertionXML 拼一个 ResponseAssertion 片段
func responseAssertionXML(collection, field string, testType int, values ...string) string {
	items := ""
	for i, v := range values {
		items += fmt.Sprintf(`<stringProp name="%d">%s</stringProp>`, i, v)
	}
	typeProp := ""
	if testType >= 0 {
		typeProp = fmt.Sprintf(`<intProp name="Assertion.test_type">%d</intProp>`, testType)
	}
	return fmt.Sprintf(`<ResponseAssertion testname="断言">
		<collectionProp name="%s">%s</collectionProp>
		<stringProp name="Assertion.test_field">%s</stringProp>%s</ResponseAssertion>`,
		collection, items, field, typeProp)
}

func TestJMXReadResponseAssertion(t *testing.T) {
	const (
		code = "Assertion.response_code"
		data = "Assertion.response_data"
	)
	cases := []struct {
		name     string
		field    string
		testType int
		values   []string
		want     []VerifyConfig
		drops    int
	}{
		{"状态码等于", code, 8, []string{"200"},
			[]VerifyConfig{{Type: types.VerifyTypeStatusCode, Operator: types.OpEQ, Expect: "200", Description: "由 ResponseAssertion(response_code) 转换"}}, 0},
		{"状态码不等于", code, 12, []string{"500"},
			[]VerifyConfig{{Type: types.VerifyTypeStatusCode, Operator: types.OpNE, Expect: "500", Description: "由 ResponseAssertion(response_code) 转换"}}, 0},
		{"正文包含变量", data, 16, []string{"id=${uid}"},
			[]VerifyConfig{{Type: types.VerifyTypeContains, Operator: types.OpContains, Expect: "id={{.uid}}", Description: "由 ResponseAssertion(substring) 转换"}}, 0},
		{"正文 contains 位", data, 2, []string{"ok"},
			[]VerifyConfig{{Type: types.VerifyTypeContains, Operator: types.OpContains, Expect: "ok", Description: "由 ResponseAssertion(substring) 转换"}}, 0},
		{"正文不包含", data, 20, []string{"error"},
			[]VerifyConfig{{Type: types.VerifyTypeContains, Operator: types.OpNotContains, Expect: "error", Description: "由 ResponseAssertion(substring) 转换"}}, 0},
		{"缺 test_type 按 substring", data, -1, []string{"ok"},
			[]VerifyConfig{{Type: types.VerifyTypeContains, Operator: types.OpContains, Expect: "ok", Description: "由 ResponseAssertion(substring) 转换"}}, 0},
		{"正则匹配", data, 1, []string{`\d+`},
			[]VerifyConfig{{Type: types.VerifyTypeRegex, Expect: `\d+`, Description: "由 ResponseAssertion(matches) 转换"}}, 0},
		{"不匹配正则跳过", data, 5, []string{"x"}, nil, 1},
		{"全文相等跳过", data, 8, []string{"x"}, nil, 1},
		{"未知匹配方式跳过", data, 0, []string{"x"}, nil, 1},
		{"不支持的字段跳过", "Assertion.response_headers", 16, []string{"x"}, nil, 1},
		{"没有期望值", data, 16, []string{"  "}, nil, 1},
		{"或组合逐条转换", data, 16 | 32, []string{"a", "b"},
			[]VerifyConfig{
				{Type: types.VerifyTypeContains, Operator: types.OpContains, Expect: "a", Description: "由 ResponseAssertion(substring) 转换"},
				{Type: types.VerifyTypeContains, Operator: types.OpContains, Expect: "b", Description: "由 ResponseAssertion(substring) 转换"},
			}, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := newJMXTestConverter()
			n := mustJMXTestNode(t, responseAssertionXML("Asserion.test_strings", tc.field, tc.testType, tc.values...))
			got := c.readResponseAssertion(n)
			assert.Equal(t, tc.want, got)
			require.Len(t, c.report.Drops, tc.drops)
			for _, d := range c.report.Drops {
				assert.Equal(t, JMXDropWarn, d.Severity)
				assert.Equal(t, "ResponseAssertion", d.Element)
			}
		})
	}
}

func TestJMXReadResponseAssertionCorrectSpelling(t *testing.T) {
	// 拼写正确的集合名同样认
	c := newJMXTestConverter()
	n := mustJMXTestNode(t, responseAssertionXML("Assertion.test_strings", "Assertion.response_code", 8, "201"))
	got := c.readResponseAssertion(n)
	require.Len(t, got, 1)
	assert.Equal(t, "201", got[0].Expect)
}

func TestJMXReadJSONPathAssertion(t *testing.T) {
	cases := []struct {
		name  string
		props string
		want  *VerifyConfig
	}{
		{"缺路径", `<boolProp name="JSONVALIDATION">true</boolProp>`, nil},
		{"只校验存在", `<stringProp name="JSON_PATH">$.data.${k}</stringProp>`,
			&VerifyConfig{Type: types.VerifyTypeJSONPath, JSONPath: "$.data.{{.k}}", Operator: types.OpNotEmpty, Description: "由 JSONPathAssertion 转换"}},
		{"等于", `<stringProp name="JSON_PATH">$.code</stringProp><boolProp name="JSONVALIDATION">true</boolProp>
			<stringProp name="EXPECTED_VALUE">0</stringProp>`,
			&VerifyConfig{Type: types.VerifyTypeJSONPath, JSONPath: "$.code", Operator: types.OpEQ, Expect: "0", Description: "由 JSONPathAssertion 转换"}},
		{"取反", `<stringProp name="JSON_PATH">$.code</stringProp><boolProp name="JSONVALIDATION">true</boolProp>
			<stringProp name="EXPECTED_VALUE">1</stringProp><boolProp name="INVERT">true</boolProp>`,
			&VerifyConfig{Type: types.VerifyTypeJSONPath, JSONPath: "$.code", Operator: types.OpNE, Expect: "1", Description: "由 JSONPathAssertion 转换"}},
		{"正则优先于取反", `<stringProp name="JSON_PATH">$.id</stringProp><boolProp name="JSONVALIDATION">true</boolProp>
			<stringProp name="EXPECTED_VALUE">\d+</stringProp><boolProp name="ISREGEX">true</boolProp><boolProp name="INVERT">true</boolProp>`,
			&VerifyConfig{Type: types.VerifyTypeJSONPath, JSONPath: "$.id", Operator: types.OpRegex, Regex: true, Expect: `\d+`, Description: "由 JSONPathAssertion 转换"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := newJMXTestConverter()
			got := c.readJSONPathAssertion(mustJMXTestNode(t, `<JSONPathAssertion>`+tc.props+`</JSONPathAssertion>`))
			assert.Equal(t, tc.want, got)
			if tc.want == nil {
				assert.Len(t, c.report.Drops, 1)
			}
		})
	}
}

func TestJMXReadSizeAssertion(t *testing.T) {
	c := newJMXTestConverter()
	assert.Nil(t, c.readSizeAssertion(mustJMXTestNode(t, `<SizeAssertion/>`)))

	ops := map[string]types.ExpectOperator{
		"1": types.OpEQ, "2": types.OpNE, "3": types.OpGT, "4": types.OpLT,
		"5": types.OpGTE, "6": types.OpLTE, "9": types.OpEQ,
	}
	for raw, want := range ops {
		got := c.readSizeAssertion(mustJMXTestNode(t, `<SizeAssertion>
			<stringProp name="SizeAssertion.size">1024</stringProp>
			<intProp name="SizeAssertion.operator">`+raw+`</intProp></SizeAssertion>`))
		require.NotNil(t, got, raw)
		assert.Equal(t, want, got.Operator, raw)
		assert.Equal(t, 1024, got.Expect)
		assert.Equal(t, types.VerifyTypeResponseSize, got.Type)
	}
}

func TestJMXReadJSONExtractors(t *testing.T) {
	t.Run("多变量与默认值", func(t *testing.T) {
		c := newJMXTestConverter()
		got := c.readJSONExtractors(mustJMXTestNode(t, `<JSONPostProcessor>
			<stringProp name="JSONPostProcessor.referenceNames">token; uid</stringProp>
			<stringProp name="JSONPostProcessor.jsonPathExprs">$.data.token;$.users[${i}].id</stringProp>
			<stringProp name="JSONPostProcessor.defaultValues">NOT_FOUND</stringProp></JSONPostProcessor>`))
		assert.Equal(t, []ExtractorConfig{
			{Name: "token", Type: types.ExtractorTypeJSONPath, JSONPath: "$.data.token", Source: ExtractorSourceResponse, Default: "NOT_FOUND"},
			{Name: "uid", Type: types.ExtractorTypeJSONPath, JSONPath: "$.users[{{.i}}].id", Source: ExtractorSourceResponse},
		}, got)
		assert.Empty(t, c.report.Drops)
	})
	t.Run("数量不符按较少者", func(t *testing.T) {
		c := newJMXTestConverter()
		got := c.readJSONExtractors(mustJMXTestNode(t, `<JSONPostProcessor>
			<stringProp name="JSONPostProcessor.referenceNames">a;b;c</stringProp>
			<stringProp name="JSONPostProcessor.jsonPathExprs">$.a</stringProp></JSONPostProcessor>`))
		require.Len(t, got, 1)
		assert.Equal(t, "a", got[0].Name)
		require.Len(t, c.report.Drops, 1)
		assert.Contains(t, c.report.Drops[0].Reason, "3 个")
	})
	t.Run("缺字段忽略", func(t *testing.T) {
		c := newJMXTestConverter()
		got := c.readJSONExtractors(mustJMXTestNode(t, `<JSONPostProcessor>
			<stringProp name="JSONPostProcessor.referenceNames">a</stringProp></JSONPostProcessor>`))
		assert.Nil(t, got)
		assert.Len(t, c.report.Drops, 1)
	})
}

func TestJMXReadRegexExtractor(t *testing.T) {
	t.Run("完整转换保留原始空白", func(t *testing.T) {
		c := newJMXTestConverter()
		got := c.readRegexExtractor(mustJMXTestNode(t, `<RegexExtractor>
			<stringProp name="RegexExtractor.refname">sid</stringProp>
			<stringProp name="RegexExtractor.regex"> sid=(\w+) </stringProp>
			<stringProp name="RegexExtractor.match_number">2</stringProp>
			<stringProp name="RegexExtractor.default"> none </stringProp></RegexExtractor>`))
		require.NotNil(t, got)
		assert.Equal(t, ExtractorConfig{Name: "sid", Type: types.ExtractorTypeRegex, Regex: ` sid=(\w+) `,
			MatchNumber: 2, Source: ExtractorSourceResponse, Default: " none "}, *got)
		assert.Empty(t, c.report.Drops)
	})
	t.Run("缺 match_number 默认第一次", func(t *testing.T) {
		c := newJMXTestConverter()
		got := c.readRegexExtractor(mustJMXTestNode(t, `<RegexExtractor>
			<stringProp name="RegexExtractor.refname">x</stringProp>
			<stringProp name="RegexExtractor.regex">(.)</stringProp></RegexExtractor>`))
		require.NotNil(t, got)
		assert.Equal(t, 1, got.MatchNumber)
	})
	t.Run("非默认模板提示但仍转换", func(t *testing.T) {
		c := newJMXTestConverter()
		got := c.readRegexExtractor(mustJMXTestNode(t, `<RegexExtractor>
			<stringProp name="RegexExtractor.refname">x</stringProp>
			<stringProp name="RegexExtractor.regex">(a)(b)</stringProp>
			<stringProp name="RegexExtractor.template">$2$</stringProp></RegexExtractor>`))
		require.NotNil(t, got)
		require.Len(t, c.report.Drops, 1)
		assert.Contains(t, c.report.Drops[0].Reason, "$2$")
	})
	t.Run("缺表达式忽略", func(t *testing.T) {
		c := newJMXTestConverter()
		assert.Nil(t, c.readRegexExtractor(mustJMXTestNode(t, `<RegexExtractor>
			<stringProp name="RegexExtractor.refname">x</stringProp></RegexExtractor>`)))
		assert.Len(t, c.report.Drops, 1)
	})
}

func TestJMXReadBodyExtractorOptions(t *testing.T) {
	cases := []struct {
		name   string
		props  string
		defNum int
		want   int
		ok     bool
	}{
		{"缺省取默认值", ``, 3, 3, true},
		{"显式第 N 次", `<stringProp name="RegexExtractor.match_number">5</stringProp>`, 1, 5, true},
		{"随机匹配 0", `<stringProp name="RegexExtractor.match_number">0</stringProp>`, 1, 0, false},
		{"全部匹配 -1", `<stringProp name="RegexExtractor.match_number">-1</stringProp>`, 1, 0, false},
		{"动态匹配", `<stringProp name="RegexExtractor.match_number">${n}</stringProp>`, 1, 0, false},
		{"默认值 0 视为随机", ``, 0, 0, false},
		{"提取响应头", `<stringProp name="RegexExtractor.useHeaders">true</stringProp>`, 1, 0, false},
		{"变量作用域", `<stringProp name="Sample.scope">variable</stringProp>`, 1, 0, false},
		{"父采样器作用域", `<stringProp name="Sample.scope">parent</stringProp>`, 1, 1, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := newJMXTestConverter()
			got, ok := c.readBodyExtractorOptions(mustJMXTestNode(t, `<RegexExtractor>`+tc.props+`</RegexExtractor>`), tc.defNum)
			assert.Equal(t, tc.ok, ok)
			assert.Equal(t, tc.want, got)
			if tc.ok {
				assert.Empty(t, c.report.Drops)
			} else {
				assert.Len(t, c.report.Drops, 1)
			}
		})
	}
}

func TestJMXReadBoundaryExtractor(t *testing.T) {
	t.Run("完整转换", func(t *testing.T) {
		c := newJMXTestConverter()
		got := c.readBoundaryExtractor(mustJMXTestNode(t, `<BoundaryExtractor>
			<stringProp name="BoundaryExtractor.refname">tk</stringProp>
			<stringProp name="BoundaryExtractor.lboundary">token="</stringProp>
			<stringProp name="BoundaryExtractor.rboundary">"</stringProp>
			<stringProp name="BoundaryExtractor.match_number">1</stringProp>
			<stringProp name="BoundaryExtractor.default">-</stringProp></BoundaryExtractor>`))
		require.NotNil(t, got)
		assert.Equal(t, ExtractorConfig{Name: "tk", Type: types.ExtractorTypeBoundary, LeftBoundary: `token="`,
			RightBoundary: `"`, MatchNumber: 1, Source: ExtractorSourceResponse, Default: "-"}, *got)
		assert.Equal(t, []string{"边界提取器「tk」→ BOUNDARY，第 1 次匹配"}, c.report.Mapped)
	})
	for name, props := range map[string]string{
		"缺变量名":  `<stringProp name="BoundaryExtractor.match_number">1</stringProp>`,
		"缺匹配序号": `<stringProp name="BoundaryExtractor.refname">x</stringProp>`,
		"变量边界":  `<stringProp name="BoundaryExtractor.refname">x</stringProp><stringProp name="BoundaryExtractor.match_number">1</stringProp><stringProp name="BoundaryExtractor.lboundary">${left}</stringProp>`,
		"函数边界":  `<stringProp name="BoundaryExtractor.refname">x</stringProp><stringProp name="BoundaryExtractor.match_number">1</stringProp><stringProp name="BoundaryExtractor.rboundary">${__time()}</stringProp>`,
	} {
		t.Run(name, func(t *testing.T) {
			c := newJMXTestConverter()
			assert.Nil(t, c.readBoundaryExtractor(mustJMXTestNode(t, `<BoundaryExtractor>`+props+`</BoundaryExtractor>`)))
			assert.Len(t, c.report.Drops, 1)
			assert.Empty(t, c.report.Mapped)
		})
	}
}

func TestJMXReadEmbeddedResources(t *testing.T) {
	cases := []struct {
		name  string
		props string
		want  *EmbeddedResourcesConfig
	}{
		{"未勾选", `<boolProp name="HTTPSampler.image_parser">false</boolProp>`, nil},
		{"串行下载", `<boolProp name="HTTPSampler.image_parser">true</boolProp>
			<stringProp name="HTTPSampler.embedded_url_re">.*\.png</stringProp>`,
			&EmbeddedResourcesConfig{AllHosts: true, Concurrency: 1, Include: `.*\.png`}},
		{"并行指定池大小", `<boolProp name="HTTPSampler.image_parser">true</boolProp>
			<boolProp name="HTTPSampler.concurrentDwn">true</boolProp>
			<stringProp name="HTTPSampler.concurrentPool">3</stringProp>
			<stringProp name="HTTPSampler.embedded_url_exclude_re">cdn</stringProp>`,
			&EmbeddedResourcesConfig{AllHosts: true, Concurrency: 3, Exclude: "cdn"}},
		{"并行缺池大小取默认", `<boolProp name="HTTPSampler.image_parser">true</boolProp>
			<boolProp name="HTTPSampler.concurrentDwn">true</boolProp>`,
			&EmbeddedResourcesConfig{AllHosts: true, Concurrency: resourcesDefaultConcurrency}},
		{"非法正则", `<boolProp name="HTTPSampler.image_parser">true</boolProp>
			<stringProp name="HTTPSampler.embedded_url_re">(</stringProp>`, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := newJMXTestConverter()
			got := c.readEmbeddedResources(mustJMXTestNode(t, `<HTTPSamplerProxy testname="s">`+tc.props+`</HTTPSamplerProxy>`))
			assert.Equal(t, tc.want, got)
			if tc.want != nil {
				assert.Len(t, c.report.Mapped, 1)
			}
		})
	}
	c := newJMXTestConverter()
	c.readEmbeddedResources(mustJMXTestNode(t, `<HTTPSamplerProxy><boolProp name="HTTPSampler.image_parser">true</boolProp>
		<stringProp name="HTTPSampler.embedded_url_exclude_re">[</stringProp></HTTPSamplerProxy>`))
	require.Len(t, c.report.Drops, 1)
	assert.Contains(t, c.report.Drops[0].Reason, `"["`)
}

func TestJMXReadHTMLExtractor(t *testing.T) {
	t.Run("完整转换并裁剪属性空白", func(t *testing.T) {
		c := newJMXTestConverter()
		got := c.readHTMLExtractor(mustJMXTestNode(t, `<HtmlExtractor>
			<stringProp name="HtmlExtractor.refname">link</stringProp>
			<stringProp name="HtmlExtractor.expr">div.list > a</stringProp>
			<stringProp name="HtmlExtractor.attribute"> href </stringProp>
			<stringProp name="HtmlExtractor.match_number">2</stringProp>
			<stringProp name="HtmlExtractor.default">none</stringProp></HtmlExtractor>`))
		require.NotNil(t, got)
		assert.Equal(t, ExtractorConfig{Name: "link", Type: types.ExtractorTypeCSS, Selector: "div.list > a",
			Attribute: "href", MatchNumber: 2, Source: ExtractorSourceResponse, Default: "none"}, *got)
		assert.Equal(t, []string{"CSS 选择器提取器「link」→ CSS，第 2 次匹配"}, c.report.Mapped)
	})
	base := `<stringProp name="HtmlExtractor.refname">x</stringProp><stringProp name="HtmlExtractor.match_number">1</stringProp>`
	for name, props := range map[string]string{
		"缺变量名":  `<stringProp name="HtmlExtractor.expr">a</stringProp>`,
		"随机匹配":  `<stringProp name="HtmlExtractor.refname">x</stringProp><stringProp name="HtmlExtractor.expr">a</stringProp>`,
		"动态选择器": base + `<stringProp name="HtmlExtractor.expr">${sel}</stringProp>`,
		"兄弟组合符": base + `<stringProp name="HtmlExtractor.expr">a + b</stringProp>`,
		"空选择器":  base,
	} {
		t.Run(name, func(t *testing.T) {
			c := newJMXTestConverter()
			assert.Nil(t, c.readHTMLExtractor(mustJMXTestNode(t, `<HtmlExtractor>`+props+`</HtmlExtractor>`)))
			assert.Len(t, c.report.Drops, 1)
		})
	}
}

func TestJMXReadTimeout(t *testing.T) {
	cases := []struct {
		name    string
		props   string
		want    time.Duration
		dropped bool
	}{
		{"未设置", ``, 0, false},
		{"只有响应超时", `<stringProp name="HTTPSampler.response_timeout">1500</stringProp>`, 1500 * time.Millisecond, false},
		{"只有连接超时", `<stringProp name="HTTPSampler.connect_timeout">800</stringProp>`, 800 * time.Millisecond, false},
		{"两项相加", `<stringProp name="HTTPSampler.connect_timeout">1000</stringProp>
			<stringProp name="HTTPSampler.response_timeout">2000</stringProp>`, 3 * time.Second, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := newJMXTestConverter()
			got := c.readTimeout(mustJMXTestNode(t, `<HTTPSamplerProxy>`+tc.props+`</HTTPSamplerProxy>`), "src")
			assert.Equal(t, tc.want, got)
			if tc.want == 0 {
				assert.Empty(t, c.timeouts)
			} else {
				assert.Equal(t, []jmxTimeout{{source: "src", d: tc.want}}, c.timeouts)
			}
			assert.Equal(t, tc.dropped, len(c.report.Drops) == 1)
		})
	}
}

func TestJMXResolveTimeout(t *testing.T) {
	t.Run("无超时不动配置", func(t *testing.T) {
		c := newJMXTestConverter()
		cfg := &Config{Timeout: 7 * time.Second}
		c.resolveTimeout(cfg)
		assert.Equal(t, 7*time.Second, cfg.Timeout)
		assert.Empty(t, c.report.Mapped)
	})
	t.Run("一致时直接映射", func(t *testing.T) {
		c := newJMXTestConverter()
		c.timeouts = []jmxTimeout{{"a", time.Second}, {"b", time.Second}}
		cfg := &Config{}
		c.resolveTimeout(cfg)
		assert.Equal(t, time.Second, cfg.Timeout)
		assert.Equal(t, []string{"超时 1s → timeout"}, c.report.Mapped)
		assert.Empty(t, c.report.Drops)
	})
	t.Run("不一致取最大并说明来源", func(t *testing.T) {
		c := newJMXTestConverter()
		c.timeouts = []jmxTimeout{{"默认值", 2 * time.Second}, {"采样器「慢」", 5 * time.Second}, {"采样器「快」", time.Second}}
		cfg := &Config{}
		c.resolveTimeout(cfg)
		assert.Equal(t, 5*time.Second, cfg.Timeout)
		require.Len(t, c.report.Drops, 1)
		assert.Contains(t, c.report.Drops[0].Reason, "3 处")
		assert.Contains(t, c.report.Drops[0].Reason, "采样器「慢」")
	})
}
