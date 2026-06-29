/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\internal\config\jmeter_export_emit_test.go
 * @Description: 测试 jmeter_export_emit.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"encoding/xml"
	"fmt"
	"path/filepath"
	"testing"
	"time"

	"github.com/kamalyes/go-stress/pkg/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newJMXTestExporter 只带配置与报告的导出器
func newJMXTestExporter(cfg *Config) *jmxExporter {
	if cfg == nil {
		cfg = &Config{}
	}
	return &jmxExporter{cfg: cfg, report: &JMXReport{}}
}

// emitJMXFragment 执行一次输出并把片段解析成节点，根节点的子节点即输出的各元素
func emitJMXFragment(t *testing.T, emit func(w *jmxWriter)) *jmxNode {
	t.Helper()
	w := &jmxWriter{}
	emit(w)
	var root jmxNode
	require.NoError(t, xml.Unmarshal([]byte("<root>"+string(w.bytes())+"</root>"), &root))
	return &root
}

// jmxChildTags 列出直接子节点标签
func jmxChildTags(n *jmxNode) []string {
	out := make([]string, 0, len(n.Children))
	for i := range n.Children {
		out = append(out, n.Children[i].tag())
	}
	return out
}

// jmxChildByTag 取第一个指定标签的直接子节点
func jmxChildByTag(t *testing.T, n *jmxNode, tag string) *jmxNode {
	t.Helper()
	for i := range n.Children {
		if n.Children[i].tag() == tag {
			return &n.Children[i]
		}
	}
	require.Failf(t, "缺少子节点", "标签 %s，现有 %v", tag, jmxChildTags(n))
	return nil
}

func TestJMXEmitHeaderManager(t *testing.T) {
	e := newJMXTestExporter(nil)
	root := emitJMXFragment(t, func(w *jmxWriter) {
		e.emitHeaderManager(w, "公共头", map[string]string{"X-B": "2", "Authorization": "Bearer {{.token}}"})
	})
	assert.Equal(t, []string{"HeaderManager", "hashTree"}, jmxChildTags(root))
	hm := jmxChildByTag(t, root, "HeaderManager")
	assert.Equal(t, "公共头", hm.TestName)
	items := hm.collection("HeaderManager.headers")
	require.Len(t, items, 2)
	// 按键排序输出
	assert.Equal(t, "Authorization", items[0].propString("Header.name", ""))
	assert.Equal(t, "Bearer ${token}", items[0].propString("Header.value", ""))
	assert.Equal(t, "X-B", items[1].propString("Header.name", ""))
	assert.Equal(t, []string{"请求头 2 项 → HeaderManager「公共头」"}, e.report.Mapped)
}

func TestJMXEmitCacheManager(t *testing.T) {
	cases := []struct {
		name string
		hc   HTTPCacheConfig
		max  int
	}{
		{"默认", HTTPCacheConfig{}, -1},
		{"全部开启", HTTPCacheConfig{ClearEachIteration: true, AlwaysRevalidate: true, MaxEntries: 300}, 300},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newJMXTestExporter(nil)
			root := emitJMXFragment(t, func(w *jmxWriter) { e.emitCacheManager(w, &tc.hc) })
			cm := jmxChildByTag(t, root, "CacheManager")
			assert.Equal(t, tc.hc.ClearEachIteration, cm.propBool("clearEachIteration", !tc.hc.ClearEachIteration))
			assert.Equal(t, !tc.hc.AlwaysRevalidate, cm.propBool("useExpires", tc.hc.AlwaysRevalidate))
			assert.Equal(t, tc.max, cm.propInt("maxSize", -1))
			assert.Len(t, e.report.Mapped, 1)
		})
	}
}

func TestJMXEmitCSVDataSet(t *testing.T) {
	t.Run("相对路径转绝对与默认值", func(t *testing.T) {
		e := newJMXTestExporter(nil)
		root := emitJMXFragment(t, func(w *jmxWriter) {
			e.emitCSVDataSet(w, &CSVDataConfig{Path: "data/u.csv", Variables: []string{"u", "p"}})
		})
		csv := jmxChildByTag(t, root, "CSVDataSet")
		abs, err := filepath.Abs("data/u.csv")
		require.NoError(t, err)
		assert.Equal(t, abs, csv.propString("filename", ""))
		assert.Equal(t, "u,p", csv.propString("variableNames", ""))
		assert.Equal(t, ",", csv.propString("delimiter", ""))
		assert.True(t, csv.propBool("recycle", false))
		assert.False(t, csv.propBool("ignoreFirstLine", true))
		assert.Equal(t, "shareMode.all", csv.propString("shareMode", ""))
		// 一条路径解析说明 + 一条映射
		assert.Len(t, e.report.Mapped, 2)
		// 说明里路径按 %q 输出，Windows 反斜杠会被转义
		assert.Contains(t, e.report.Mapped[0], fmt.Sprintf("%q", abs))
	})
	t.Run("绝对路径与线程独立", func(t *testing.T) {
		e := newJMXTestExporter(nil)
		abs := filepath.Join(t.TempDir(), "x.csv")
		recycle := false
		root := emitJMXFragment(t, func(w *jmxWriter) {
			e.emitCSVDataSet(w, &CSVDataConfig{Path: abs, Delimiter: "\t", Recycle: &recycle,
				IgnoreFirstLine: true, Sharing: CSVSharingWorker})
		})
		csv := jmxChildByTag(t, root, "CSVDataSet")
		assert.Equal(t, abs, csv.propString("filename", ""))
		raw, _ := csv.propRaw("delimiter")
		assert.Equal(t, "\t", raw)
		assert.False(t, csv.propBool("recycle", true))
		assert.True(t, csv.propBool("ignoreFirstLine", false))
		assert.Equal(t, "shareMode.thread", csv.propString("shareMode", ""))
		assert.Len(t, e.report.Mapped, 1)
	})
}

func TestJMXEmitThroughputTimer(t *testing.T) {
	e := newJMXTestExporter(nil)
	root := emitJMXFragment(t, func(w *jmxWriter) { e.emitThroughputTimer(w, 2.5) })
	timer := jmxChildByTag(t, root, "ConstantThroughputTimer")
	assert.Equal(t, 1, timer.propInt("calcMode", 0))
	// 嵌套式 doubleProp 也能读回
	assert.InDelta(t, 150.0, timer.propFloat("throughput", 0), 1e-9)
	assert.Equal(t, []string{"target_qps 2.50/s → ConstantThroughputTimer 150/分钟（calcMode=1 共享）"}, e.report.Mapped)
}

func TestJMXEmitTimer(t *testing.T) {
	cases := []struct {
		name  string
		tt    ThinkTimeConfig
		tag   string
		props map[string]string
	}{
		{"常量", ThinkTimeConfig{Type: ThinkTimeConstant, Delay: 1500 * time.Millisecond}, "ConstantTimer",
			map[string]string{"ConstantTimer.delay": "1500"}},
		{"缺类型按常量", ThinkTimeConfig{Delay: time.Second}, "ConstantTimer",
			map[string]string{"ConstantTimer.delay": "1000"}},
		{"均匀分布", ThinkTimeConfig{Type: ThinkTimeUniform, Delay: 100 * time.Millisecond, Range: 400 * time.Millisecond}, "UniformRandomTimer",
			map[string]string{"ConstantDelayOffset": "100", "RandomTimer.range": "400"}},
		{"正态分布", ThinkTimeConfig{Type: ThinkTimeGaussian, Delay: 200 * time.Millisecond, Deviation: 50 * time.Millisecond}, "GaussianRandomTimer",
			map[string]string{"ConstantDelayOffset": "200", "RandomTimer.range": "50"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newJMXTestExporter(nil)
			root := emitJMXFragment(t, func(w *jmxWriter) { e.emitTimer(w, &tc.tt, "思考") })
			assert.Equal(t, []string{tc.tag, "hashTree"}, jmxChildTags(root))
			node := jmxChildByTag(t, root, tc.tag)
			assert.Equal(t, "思考", node.TestName)
			for k, v := range tc.props {
				assert.Equal(t, v, node.propString(k, ""), k)
			}
			assert.Len(t, e.report.Mapped, 1)
		})
	}
}

func TestJMXEmitSampler(t *testing.T) {
	e := newJMXTestExporter(&Config{Timeout: 3 * time.Second, HTTP: &HTTPConfig{FollowRedirects: false, KeepAlive: true}})
	e.shared = map[string]string{"X-Shared": "1"}
	e.sharedThink = &ThinkTimeConfig{Type: ThinkTimeConstant, Delay: time.Second}
	api := &APIConfig{
		Name:    "创建",
		URL:     "https://api.test:8443/items/7?q=1",
		Method:  "post",
		Body:    `{"n":"{{.name}}"}`,
		Headers: map[string]string{"X-Shared": "1", "X-Own": "a"},
		Verify:  []VerifyConfig{{Type: types.VerifyTypeStatusCode, Operator: types.OpEQ, Expect: 201}},
		Extractors: []ExtractorConfig{
			{Name: "id", Type: types.ExtractorTypeJSONPath, JSONPath: "$.id"},
		},
		ThinkTime:  &ThinkTimeConfig{Type: ThinkTimeConstant, Delay: 2 * time.Second},
		Rendezvous: &RendezvousConfig{Size: 3, Timeout: 1500 * time.Millisecond},
	}
	root := emitJMXFragment(t, func(w *jmxWriter) { e.emitSampler(w, api) })
	require.Equal(t, []string{"HTTPSamplerProxy", "hashTree"}, jmxChildTags(root))

	s := jmxChildByTag(t, root, "HTTPSamplerProxy")
	assert.Equal(t, "创建", s.TestName)
	assert.Equal(t, "api.test", s.propString("HTTPSampler.domain", ""))
	assert.Equal(t, "8443", s.propString("HTTPSampler.port", ""))
	assert.Equal(t, "https", s.propString("HTTPSampler.protocol", ""))
	assert.Equal(t, "/items/7?q=1", s.propString("HTTPSampler.path", ""))
	assert.Equal(t, "POST", s.propString("HTTPSampler.method", ""))
	assert.False(t, s.propBool("HTTPSampler.follow_redirects", true))
	assert.True(t, s.propBool("HTTPSampler.use_keepalive", false))
	assert.Equal(t, 3000, s.propInt("HTTPSampler.response_timeout", 0))
	assert.True(t, s.propBool("HTTPSampler.postBodyRaw", false))
	body := s.element("HTTPsampler.Arguments").collection("Arguments.arguments")
	require.Len(t, body, 1)
	assert.Equal(t, `{"n":"${name}"}`, body[0].propString("Argument.value", ""))

	// 子树：只写本接口独有的头；思考时间与组级不同所以写出
	tree := jmxChildByTag(t, root, "hashTree")
	assert.Equal(t, []string{
		"HeaderManager", "hashTree", "ResponseAssertion", "hashTree", "JSONPostProcessor", "hashTree",
		"ConstantTimer", "hashTree", "SyncTimer", "hashTree",
	}, jmxChildTags(tree))
	headers := jmxChildByTag(t, tree, "HeaderManager").collection("HeaderManager.headers")
	require.Len(t, headers, 1)
	assert.Equal(t, "X-Own", headers[0].propString("Header.name", ""))
	sync := jmxChildByTag(t, tree, "SyncTimer")
	assert.Equal(t, 3, sync.propInt("groupSize", 0))
	assert.Equal(t, 1500, sync.propInt("timeoutInMs", 0))
	assert.Equal(t, "api「创建」→ HTTPSamplerProxy（POST https://api.test:8443/items/7?q=1）",
		e.report.Mapped[len(e.report.Mapped)-1])
}

func TestJMXEmitSamplerMinimal(t *testing.T) {
	e := newJMXTestExporter(nil)
	e.sharedThink = &ThinkTimeConfig{Type: ThinkTimeConstant, Delay: time.Second}
	api := &APIConfig{URL: "http://h.test/ping", ThinkTime: &ThinkTimeConfig{Type: ThinkTimeConstant, Delay: time.Second}}
	root := emitJMXFragment(t, func(w *jmxWriter) { e.emitSampler(w, api) })
	s := jmxChildByTag(t, root, "HTTPSamplerProxy")
	// 名称缺省取路径，方法缺省 GET，HTTP 配置缺省跟随重定向与长连接
	assert.Equal(t, "/ping", s.TestName)
	assert.Equal(t, "GET", s.propString("HTTPSampler.method", ""))
	assert.True(t, s.propBool("HTTPSampler.follow_redirects", false))
	assert.True(t, s.propBool("HTTPSampler.use_keepalive", false))
	assert.False(t, s.propBool("HTTPSampler.postBodyRaw", false))
	_, hasTimeout := s.prop("HTTPSampler.response_timeout")
	assert.False(t, hasTimeout)
	// 与组级相同的思考时间不重复写
	assert.Empty(t, jmxChildByTag(t, root, "hashTree").Children)
}

func TestJMXExporterHTTPDefaults(t *testing.T) {
	e := newJMXTestExporter(nil)
	assert.True(t, e.followRedirects())
	assert.True(t, e.keepAlive())
	e.cfg.HTTP = &HTTPConfig{}
	assert.False(t, e.followRedirects())
	assert.False(t, e.keepAlive())
	e.cfg.HTTP = &HTTPConfig{FollowRedirects: true, KeepAlive: true}
	assert.True(t, e.followRedirects())
	assert.True(t, e.keepAlive())
}

func TestJMXEmitAssertionResponse(t *testing.T) {
	cases := []struct {
		name     string
		v        VerifyConfig
		field    string
		testType int
		value    string
		drops    int
	}{
		{"状态码等于", VerifyConfig{Type: types.VerifyTypeStatusCode, Expect: 200.0}, "Assertion.response_code", 8, "200", 0},
		{"状态码不等于", VerifyConfig{Type: types.VerifyTypeStatusCode, Operator: types.OpNE, Expect: "500"}, "Assertion.response_code", 12, "500", 0},
		{"状态码大于降级", VerifyConfig{Type: types.VerifyTypeStatusCode, Operator: types.OpGT, Expect: 199}, "Assertion.response_code", 8, "199", 1},
		{"包含", VerifyConfig{Type: types.VerifyTypeContains, Expect: "{{.k}}"}, "Assertion.response_data", 16, "${k}", 0},
		{"不包含", VerifyConfig{Type: types.VerifyTypeContains, Operator: types.OpNotContains, Expect: "err"}, "Assertion.response_data", 20, "err", 0},
		{"正则", VerifyConfig{Type: types.VerifyTypeRegex, Expect: `\d+`}, "Assertion.response_data", 1, `\d+`, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newJMXTestExporter(nil)
			root := emitJMXFragment(t, func(w *jmxWriter) { e.emitAssertion(w, tc.v, "api") })
			ra := jmxChildByTag(t, root, "ResponseAssertion")
			assert.Equal(t, tc.field, ra.propString("Assertion.test_field", ""))
			assert.Equal(t, tc.testType, ra.propInt("Assertion.test_type", -1))
			items := ra.collection("Asserion.test_strings")
			require.Len(t, items, 1)
			assert.Equal(t, tc.value, items[0].Text)
			assert.Equal(t, hashOf(expectString(tc.v.Expect)), items[0].Name)
			assert.Len(t, e.report.Drops, tc.drops)
		})
	}
}

func TestJMXEmitAssertionDurationAndSize(t *testing.T) {
	t.Run("响应时间", func(t *testing.T) {
		e := newJMXTestExporter(nil)
		root := emitJMXFragment(t, func(w *jmxWriter) {
			e.emitAssertion(w, VerifyConfig{Type: types.VerifyTypeResponseTime, Operator: types.OpLT, Expect: 300}, "api")
		})
		assert.Equal(t, 300, jmxChildByTag(t, root, "DurationAssertion").propInt("DurationAssertion.duration", 0))
		assert.Empty(t, e.report.Drops)
	})
	t.Run("响应时间大于降级", func(t *testing.T) {
		e := newJMXTestExporter(nil)
		emitJMXFragment(t, func(w *jmxWriter) {
			e.emitAssertion(w, VerifyConfig{Type: types.VerifyTypeResponseTime, Operator: types.OpGT, Expect: 300}, "api")
		})
		assert.Len(t, e.report.Drops, 1)
	})
	ops := map[types.ExpectOperator]int{
		"": 1, types.OpEQ: 1, types.OpNE: 2, types.OpGT: 3, types.OpLT: 4, types.OpGTE: 5, types.OpLTE: 6,
	}
	for op, want := range ops {
		e := newJMXTestExporter(nil)
		root := emitJMXFragment(t, func(w *jmxWriter) {
			e.emitAssertion(w, VerifyConfig{Type: types.VerifyTypeResponseSize, Operator: op, Expect: 2048}, "api")
		})
		sa := jmxChildByTag(t, root, "SizeAssertion")
		assert.Equal(t, want, sa.propInt("SizeAssertion.operator", 0), string(op))
		assert.Equal(t, 2048, sa.propInt("SizeAssertion.size", 0))
	}
	// 不认识的类型不输出
	e := newJMXTestExporter(nil)
	root := emitJMXFragment(t, func(w *jmxWriter) {
		e.emitAssertion(w, VerifyConfig{Type: types.VerifyType("HEADER"), Expect: "x"}, "api")
	})
	assert.Empty(t, root.Children)
}

func TestJMXWriteResponseAssertionEmpty(t *testing.T) {
	e := newJMXTestExporter(nil)
	root := emitJMXFragment(t, func(w *jmxWriter) { e.writeResponseAssertion(w, "Assertion.response_data", 16, "", "api") })
	assert.Empty(t, root.Children)
	require.Len(t, e.report.Drops, 1)
	assert.Equal(t, JMXDrop{Element: "verify", Name: "api", Reason: "期望值为空，该条断言未导出", Severity: JMXDropWarn}, e.report.Drops[0])
}

func TestJMXWriteJSONPathAssertion(t *testing.T) {
	cases := []struct {
		name                    string
		v                       VerifyConfig
		validate, invert, regex bool
		expect                  string
		drops                   int
	}{
		{"只校验存在", VerifyConfig{JSONPath: "$.id", Operator: types.OpNotEmpty}, false, false, false, "", 0},
		{"等于", VerifyConfig{JSONPath: "$.code", Operator: types.OpEQ, Expect: 0}, true, false, false, "0", 0},
		{"缺操作符按等于", VerifyConfig{JSONPath: "$.code", Expect: "ok"}, true, false, false, "ok", 0},
		{"不等于", VerifyConfig{JSONPath: "$.code", Operator: types.OpNE, Expect: 1}, true, true, false, "1", 0},
		{"正则标志", VerifyConfig{JSONPath: "$.id", Regex: true, Expect: `\d+`}, true, false, true, `\d+`, 0},
		{"正则操作符", VerifyConfig{JSONPath: "$.id", Operator: types.OpRegex, Expect: `\w`}, true, false, true, `\w`, 0},
		{"不支持的操作符降级", VerifyConfig{JSONPath: "$.n", Operator: types.OpGT, Expect: 5}, true, false, false, "5", 1},
		{"非空但带期望值仍校验", VerifyConfig{JSONPath: "$.n", Operator: types.OpNotEmpty, Expect: "x"}, true, false, false, "x", 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newJMXTestExporter(nil)
			root := emitJMXFragment(t, func(w *jmxWriter) { e.writeJSONPathAssertion(w, tc.v, "api") })
			ja := jmxChildByTag(t, root, "JSONPathAssertion")
			assert.Equal(t, tc.v.JSONPath, ja.propString("JSON_PATH", ""))
			assert.Equal(t, tc.expect, ja.propString("EXPECTED_VALUE", ""))
			assert.Equal(t, tc.validate, ja.propBool("JSONVALIDATION", !tc.validate))
			assert.Equal(t, tc.invert, ja.propBool("INVERT", !tc.invert))
			assert.Equal(t, tc.regex, ja.propBool("ISREGEX", !tc.regex))
			assert.Len(t, e.report.Drops, tc.drops)
		})
	}
	e := newJMXTestExporter(nil)
	root := emitJMXFragment(t, func(w *jmxWriter) { e.writeJSONPathAssertion(w, VerifyConfig{}, "api") })
	assert.Empty(t, root.Children)
	assert.Len(t, e.report.Drops, 1)
}

func TestJMXEmitExtractor(t *testing.T) {
	t.Run("JSONPath 与缺省类型", func(t *testing.T) {
		for _, kind := range []types.ExtractorType{types.ExtractorTypeJSONPath, ""} {
			e := newJMXTestExporter(nil)
			root := emitJMXFragment(t, func(w *jmxWriter) {
				e.emitExtractor(w, ExtractorConfig{Name: "tk", Type: kind, JSONPath: "$.a[{{.i}}]", Default: "-"}, "api")
			})
			jp := jmxChildByTag(t, root, "JSONPostProcessor")
			assert.Equal(t, "tk", jp.propString("JSONPostProcessor.referenceNames", ""))
			assert.Equal(t, "$.a[${i}]", jp.propString("JSONPostProcessor.jsonPathExprs", ""))
			assert.Equal(t, "-", jp.propString("JSONPostProcessor.defaultValues", ""))
		}
	})
	t.Run("正则 match 0 写成 1", func(t *testing.T) {
		e := newJMXTestExporter(nil)
		root := emitJMXFragment(t, func(w *jmxWriter) {
			e.emitExtractor(w, ExtractorConfig{Name: "s", Type: types.ExtractorTypeRegex, Regex: `s=(\w+)`}, "api")
		})
		re := jmxChildByTag(t, root, "RegexExtractor")
		assert.Equal(t, `s=(\w+)`, re.propString("RegexExtractor.regex", ""))
		assert.Equal(t, "$1$", re.propString("RegexExtractor.template", ""))
		assert.Equal(t, 1, re.propInt("RegexExtractor.match_number", 0))
	})
	t.Run("边界", func(t *testing.T) {
		e := newJMXTestExporter(nil)
		root := emitJMXFragment(t, func(w *jmxWriter) {
			e.emitExtractor(w, ExtractorConfig{Name: "b", Type: types.ExtractorTypeBoundary, LeftBoundary: "<i>",
				RightBoundary: "</i>", MatchNumber: 3, Source: ExtractorSourceResponse}, "api")
		})
		be := jmxChildByTag(t, root, "BoundaryExtractor")
		assert.Equal(t, "<i>", be.propString("BoundaryExtractor.lboundary", ""))
		assert.Equal(t, "</i>", be.propString("BoundaryExtractor.rboundary", ""))
		assert.Equal(t, 3, be.propInt("BoundaryExtractor.match_number", 0))
	})
	t.Run("CSS", func(t *testing.T) {
		e := newJMXTestExporter(nil)
		root := emitJMXFragment(t, func(w *jmxWriter) {
			e.emitExtractor(w, ExtractorConfig{Name: "c", Type: types.ExtractorTypeCSS, Selector: "a.x", Attribute: "href", MatchNumber: 2}, "api")
		})
		he := jmxChildByTag(t, root, "HtmlExtractor")
		assert.Equal(t, "a.x", he.propString("HtmlExtractor.expr", ""))
		assert.Equal(t, "href", he.propString("HtmlExtractor.attribute", ""))
		assert.Equal(t, 2, he.propInt("HtmlExtractor.match_number", 0))
		assert.Equal(t, "JSOUP", he.propString("HtmlExtractor.extractor_impl", ""))
	})
	skipped := []struct {
		name  string
		ex    ExtractorConfig
		drops int
	}{
		{"请求侧提取不导出", ExtractorConfig{Name: "r", Source: ExtractorSourceRequest, JSONPath: "$.a"}, 0},
		{"非法匹配序号", ExtractorConfig{Name: "r", Type: types.ExtractorTypeRegex, Regex: "(.)", MatchNumber: -1}, 1},
		{"缺 JSONPath", ExtractorConfig{Name: "j"}, 1},
		{"缺正则", ExtractorConfig{Name: "r", Type: types.ExtractorTypeRegex}, 1},
		{"响应头提取无对应", ExtractorConfig{Name: "h", Type: types.ExtractorTypeHeader, Header: "X"}, 0},
	}
	for _, tc := range skipped {
		t.Run(tc.name, func(t *testing.T) {
			e := newJMXTestExporter(nil)
			root := emitJMXFragment(t, func(w *jmxWriter) { e.emitExtractor(w, tc.ex, "api") })
			assert.Empty(t, root.Children)
			assert.Len(t, e.report.Drops, tc.drops)
		})
	}
}

func TestJMXEmitEmbeddedResources(t *testing.T) {
	cases := []struct {
		name    string
		r       EmbeddedResourcesConfig
		host    string
		include string
		exclude string
		pool    int
		conc    bool
		drops   int
	}{
		{"同主机写成正则", EmbeddedResourcesConfig{Concurrency: 4}, "a.test", `https?://a\.test(:\d+)?/.*`, "", 4, true, 0},
		{"全部主机", EmbeddedResourcesConfig{AllHosts: true, Concurrency: 1, Exclude: "cdn"}, "a.test", "", "cdn", 1, false, 0},
		{"同主机但已有 include", EmbeddedResourcesConfig{Include: ".*png"}, "a.test", ".*png", "", resourcesDefaultConcurrency, true, 1},
		{"变量主机无法写正则", EmbeddedResourcesConfig{}, "${host}", "", "", resourcesDefaultConcurrency, true, 1},
		{"max 非默认提示", EmbeddedResourcesConfig{AllHosts: true, Max: 10}, "a.test", "", "", resourcesDefaultConcurrency, true, 1},
		{"max 为默认不提示", EmbeddedResourcesConfig{AllHosts: true, Max: resourcesDefaultMax}, "a.test", "", "", resourcesDefaultConcurrency, true, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			e := newJMXTestExporter(nil)
			root := emitJMXFragment(t, func(w *jmxWriter) { e.emitEmbeddedResources(w, &tc.r, tc.host, "api") })
			assert.True(t, root.propBool("HTTPSampler.image_parser", false))
			assert.Equal(t, tc.conc, root.propBool("HTTPSampler.concurrentDwn", !tc.conc))
			assert.Equal(t, tc.pool, root.propInt("HTTPSampler.concurrentPool", 0))
			inc, hasInc := root.propRaw("HTTPSampler.embedded_url_re")
			assert.Equal(t, tc.include, inc)
			assert.Equal(t, tc.include != "", hasInc)
			exc, _ := root.propRaw("HTTPSampler.embedded_url_exclude_re")
			assert.Equal(t, tc.exclude, exc)
			assert.Len(t, e.report.Drops, tc.drops)
		})
	}
}

// TestJMXEmitSamplerURLVars 采样器的 domain 与 path 里的模板变量转成 JMeter 写法，往返后还原
func TestJMXEmitSamplerURLVars(t *testing.T) {
	e := newJMXTestExporter(nil)
	api := &APIConfig{URL: "https://{{.host}}:8080/items/{{.id}}?q={{.term}}"}
	root := emitJMXFragment(t, func(w *jmxWriter) { e.emitSampler(w, api) })
	s := jmxChildByTag(t, root, "HTTPSamplerProxy")
	assert.Equal(t, "${host}", s.propString("HTTPSampler.domain", ""))
	assert.Equal(t, "8080", s.propString("HTTPSampler.port", ""))
	assert.Equal(t, "/items/${id}?q=${term}", s.propString("HTTPSampler.path", ""))

	for _, raw := range []string{"https://h/items/{{.id}}", "https://{{.host}}/a/{{.id}}"} {
		cfg := baseCfg()
		cfg.CSVData = nil
		cfg.APIs = []APIConfig{{Name: "x", URL: raw, Method: "GET"}}
		data, _, err := ExportJMeterPlan(cfg)
		require.NoError(t, err)
		assert.NotContains(t, string(data), "{{.", "导出的 JMX 不应残留 go-stress 模板")
		back, _, _ := roundTrip(t, cfg)
		require.Len(t, back.APIs, 1)
		assert.Equal(t, raw, back.APIs[0].URL)
	}
}
