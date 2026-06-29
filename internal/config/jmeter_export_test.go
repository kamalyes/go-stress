/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-03-12 21:12:08
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-03-12 21:38:55
 * @FilePath: \go-stress\internal\config\jmeter_export_test.go
 * @Description: 测试 jmeter_export.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"encoding/xml"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kamalyes/go-stress/pkg/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestExportRejectsNonHTTP 非 HTTP 协议导出不了，必须定为致命
func TestExportRejectsNonHTTP(t *testing.T) {
	cfg := baseCfg()
	cfg.Protocol = "websocket"

	_, rep, err := ExportJMeterPlan(cfg)
	require.NoError(t, err)
	require.NotNil(t, rep)
	assert.True(t, rep.HasFatal(), "WebSocket 没有等价采样器，应为致命")
}

// TestExportDeterministic 同一份配置每次导出的字节必须完全一致
//
// 请求头来自 map，遍历顺序随机；不排序的话两次导出的脚本会不一样，
// 放进版本库就会无谓地产生差异
func TestExportDeterministic(t *testing.T) {
	cfg := baseCfg()
	cfg.Headers = map[string]string{"A": "1", "B": "2", "C": "3", "D": "4", "E": "5"}
	cfg.APIs[0].Headers = map[string]string{"X": "1", "Y": "2", "Z": "3"}

	first, _, err := ExportJMeterPlan(cfg)
	require.NoError(t, err)
	for i := 0; i < 20; i++ {
		again, _, err := ExportJMeterPlan(cfg)
		require.NoError(t, err)
		require.Equal(t, string(first), string(again), "第 %d 次导出与首次不一致", i+1)
	}
}

// TestExportEmptyConfig 没有任何采样器来源时应报错而不是产出空脚本
func TestExportEmptyConfig(t *testing.T) {
	_, _, err := ExportJMeterPlan(&Config{Protocol: "http", Concurrency: 1, Requests: 1})
	require.Error(t, err)

	_, _, err = ExportJMeterPlan(nil)
	require.Error(t, err)
}

// TestJMXToJMXStable 真实脚本 → 配置 → 脚本 → 配置，两次导入必须一致
//
// 与前面的用例方向相反：那些从配置出发，这个从 JMeter 自己的脚本出发
// 两个方向都要测，因为失真可能只在其中一侧 —— 导出漏写某个属性，
// 只有从真实脚本出发才会暴露
func TestJMXToJMXStable(t *testing.T) {
	for _, name := range []string{"simple.jmx", "defaults.jmx", "lossy.jmx"} {
		t.Run(name, func(t *testing.T) {
			first, _, err := LoadJMeterPlan(fixturePath("fixtures", name), true)
			if err != nil {
				t.Skipf("该脚本本就导入不了，不在本用例范围内: %v", err)
			}
			require.NotNil(t, first)
			normalizeAPIs(first)

			data, _, err := ExportJMeterPlan(first)
			require.NoError(t, err, "把导入结果再导出失败")

			path := filepath.Join(t.TempDir(), "again.jmx")
			require.NoError(t, os.WriteFile(path, data, 0o644))

			second, rep, err := LoadJMeterPlan(path, true)
			require.NoError(t, err, "导出的脚本重新导入失败:\n%s", data)
			require.NotNil(t, second)
			require.False(t, rep.HasFatal(), "重新导入出现致命丢弃:\n%s", rep.String())
			normalizeAPIs(second)

			assertConfigEquivalent(t, first, second)
		})
	}
}

// assertConfigEquivalent 比对两份配置在可映射字段上的等价性
func assertConfigEquivalent(t *testing.T, want, got *Config) {
	t.Helper()

	assert.EqualValues(t, want.Concurrency, got.Concurrency, "并发数")
	assert.EqualValues(t, want.Requests, got.Requests, "每并发请求数")
	assert.Equal(t, want.Duration, got.Duration, "持续时长")

	wantQPS, gotQPS := 0.0, 0.0
	wantRamp, gotRamp := time.Duration(0), time.Duration(0)
	if want.Advanced != nil {
		wantQPS, wantRamp = want.Advanced.TargetQPS, want.Advanced.RampUp
	}
	if got.Advanced != nil {
		gotQPS, gotRamp = got.Advanced.TargetQPS, got.Advanced.RampUp
	}
	assert.InDelta(t, wantQPS, gotQPS, 1e-9, "目标速率")
	assert.Equal(t, wantRamp, gotRamp, "ramp-up")

	require.Equal(t, len(want.APIs), len(got.APIs), "接口数量")
	for i := range want.APIs {
		w, g := want.APIs[i], got.APIs[i]
		assert.Equal(t, w.URL, g.URL, "第 %d 个接口的地址", i)
		assert.Equal(t, strings.ToUpper(w.Method), strings.ToUpper(g.Method), "第 %d 个接口的方法", i)
		assert.Equal(t, w.Body, g.Body, "第 %d 个接口的请求体", i)
		assert.Equal(t, len(w.Verify), len(g.Verify), "第 %d 个接口的验证条数", i)
		assert.Equal(t, len(w.Extractors), len(g.Extractors), "第 %d 个接口的提取器个数", i)

		for j := range w.Verify {
			assert.Equal(t, w.Verify[j].Type, g.Verify[j].Type,
				"接口 %d 第 %d 条验证的类型", i, j)
			assert.Equal(t, w.Verify[j].Operator, g.Verify[j].Operator,
				"接口 %d 第 %d 条验证的操作符", i, j)
			assert.EqualValues(t, w.Verify[j].Expect, g.Verify[j].Expect,
				"接口 %d 第 %d 条验证的期望值", i, j)
		}
		for j := range w.Extractors {
			assert.Equal(t, w.Extractors[j].Name, g.Extractors[j].Name,
				"接口 %d 第 %d 个提取器的变量名", i, j)
			assert.Equal(t, w.Extractors[j].Type, g.Extractors[j].Type,
				"接口 %d 第 %d 个提取器的类型", i, j)
		}

		if w.ThinkTime.IsZero() {
			assert.True(t, g.ThinkTime.IsZero(), "第 %d 个接口不该凭空多出思考时间", i)
		} else {
			require.NotNil(t, g.ThinkTime, "第 %d 个接口的思考时间丢了", i)
			assert.Equal(t, w.ThinkTime.Type, g.ThinkTime.Type, "第 %d 个接口的分布类型", i)
			assert.Equal(t, w.ThinkTime.Delay, g.ThinkTime.Delay, "第 %d 个接口的基础延迟", i)
		}
	}

	if want.CSVData == nil {
		assert.Nil(t, got.CSVData, "不该凭空多出 CSV 数据源")
	} else {
		require.NotNil(t, got.CSVData, "CSV 数据源丢了")
		// 比对解析后的路径：导出会把相对路径转绝对，使脚本换目录后仍指向同一文件，
		// 两者表示形式不同但指的是同一个文件
		assert.Equal(t, mustAbs(t, want.CSVData.Path), mustAbs(t, got.CSVData.Path),
			"CSV 路径应指向同一个文件")
		assert.Equal(t, want.CSVData.Variables, got.CSVData.Variables)
		assert.Equal(t, want.CSVData.Sharing, got.CSVData.Sharing)
	}
}

// mustAbs 取绝对路径，便于比较表示形式不同但指向同一文件的两个路径
func mustAbs(t *testing.T, p string) string {
	t.Helper()
	abs, err := filepath.Abs(p)
	require.NoError(t, err)
	return abs
}

// TestExportHeaderDeduplication 共有的请求头只写一份
//
// 回归用：配置加载器会把顶层 headers 合并进每个 api，若导出时组级与采样器级
// 各写一遍，同一个头会在脚本里出现 1 + N 次JMeter 对同名头在父子
// HeaderManager 之间的取舍并不明确，重复写出去是在给使用者埋坑
func TestExportHeaderDeduplication(t *testing.T) {
	cfg := baseCfg()
	cfg.CSVData = nil
	cfg.Headers = map[string]string{"X-Env": "staging"}
	cfg.APIs = []APIConfig{
		// 模拟加载器合并后的形态：顶层头已在每个 api 里
		{Name: "a", URL: "http://h/a", Method: "GET", Headers: map[string]string{
			"X-Env": "staging", "X-Only-A": "1",
		}},
		{Name: "b", URL: "http://h/b", Method: "GET", Headers: map[string]string{
			"X-Env": "staging",
		}},
	}

	data, _, err := ExportJMeterPlan(cfg)
	require.NoError(t, err)

	assert.Equal(t, 1, strings.Count(string(data), "X-Env"),
		"共有的头只该出现一次，实际脚本:\n%s", data)
	assert.Equal(t, 1, strings.Count(string(data), "X-Only-A"),
		"独有的头出现在它自己的采样器下")

	// 语义不能因为去重而改变
	back, _, _ := roundTrip(t, cfg)
	require.Len(t, back.APIs, 2)
	for i := range back.APIs {
		assert.Equal(t, "staging", back.APIs[i].Headers["X-Env"],
			"第 %d 个接口仍应拿到公共头", i)
	}
	assert.Equal(t, "1", back.APIs[0].Headers["X-Only-A"])
	assert.NotContains(t, back.APIs[1].Headers, "X-Only-A",
		"独有的头不该漏给别的接口")
}

// TestExportCSVPathIsAbsolute 导出的 CSV 路径必须是绝对的
//
// 回归用：相对路径在导入侧是按 .jmx 所在目录解析的，原样写回相对路径的话，
// 脚本一旦另存到别的目录，CSV 就指到不存在的位置，而 JMeter 只在运行时才报错
func TestExportCSVPathIsAbsolute(t *testing.T) {
	cfg := baseCfg()
	cfg.CSVData = &CSVDataConfig{Path: fixturePath("fixtures", "users.csv"), Variables: []string{"username"}}

	data, rep, err := ExportJMeterPlan(cfg)
	require.NoError(t, err)

	abs, err := filepath.Abs(fixturePath("fixtures", "users.csv"))
	require.NoError(t, err)
	assert.Contains(t, string(data), abs, "脚本里应写绝对路径")
	assert.Contains(t, rep.String(), "解析为", "路径被改写过，报告里要说明")
}

// TestExportStructuralInvariants 导出的脚本必须满足 JMeter 的结构不变量
//
// 本机没有 JMeter，无法断言「JMeter 真的能打开」但 .jmx 的层级不是靠嵌套
// 表达的：每个测试元素的子元素放在它后面那个兄弟 <hashTree> 里缺了这个兄弟
// 节点，JMeter 加载时会把后续元素错挂到别的父节点下，甚至直接报错
//
// 这一条是能在无 JMeter 环境下做的最强检查，也正是本项目导入侧 pairsOf 依赖的前提
func TestExportStructuralInvariants(t *testing.T) {
	cfg := baseCfg()
	cfg.APIs = append(cfg.APIs, APIConfig{
		Name: "orders", URL: "http://h/orders", Method: "GET",
		ThinkTime: &ThinkTimeConfig{Type: ThinkTimeConstant, Delay: time.Second},
		Verify: []VerifyConfig{
			{Type: types.VerifyTypeResponseTime, Operator: types.OpLTE, Expect: 800},
			{Type: types.VerifyTypeResponseSize, Operator: types.OpGT, Expect: 10},
		},
		Extractors: []ExtractorConfig{
			{Name: "sid", Type: types.ExtractorTypeRegex, Regex: `sid=(\w+)`},
		},
	})

	data, _, err := ExportJMeterPlan(cfg)
	require.NoError(t, err)

	// 逐层检查「元素 + 紧随其后的 hashTree」配对
	var walk func(nodes []genericNode, path string)
	walk = func(nodes []genericNode, path string) {
		for i := 0; i < len(nodes); i++ {
			tag := nodes[i].XMLName.Local
			if tag == "hashTree" {
				walk(nodes[i].Children, path+"/hashTree")
				continue
			}
			require.Less(t, i+1, len(nodes),
				"%s/%s 后面没有任何节点，缺少配对的 hashTree", path, tag)
			require.Equal(t, "hashTree", nodes[i+1].XMLName.Local,
				"%s/%s 后面跟的是 %s 而不是 hashTree", path, tag, nodes[i+1].XMLName.Local)
			require.NotEmpty(t, nodes[i].TestClass,
				"%s/%s 缺少 testclass 属性，JMeter 据此实例化元素", path, tag)
			i++ // 配对的 hashTree 已消费，由上面的递归分支之外单独处理
			walk(nodes[i].Children, path+"/"+tag)
		}
	}

	var root genericNode
	require.NoError(t, xml.Unmarshal(data, &root), "导出的内容不是合法 XML")
	require.Len(t, root.Children, 1, "jmeterTestPlan 下应恰好一个 hashTree")
	walk(root.Children[0].Children, "")
}

// TestRoundTripConverges 来回转换必须收敛，而不是每转一次就改写一次脚本
//
// 第一轮导出与第二轮往往不同（导入侧会把组级元素下发给采样器，是既定语义），
// 但从第二轮起必须稳定下来否则使用者在两个工具间同步时，每次都会看到
// 一堆与自己无关的结构改动，久而久之就不敢再信任这个转换
func TestRoundTripConverges(t *testing.T) {
	cfg := baseCfg()
	cfg.ThinkTime = &ThinkTimeConfig{Type: ThinkTimeUniform,
		Delay: 200 * time.Millisecond, Range: 800 * time.Millisecond}
	cfg.APIs = append(cfg.APIs, APIConfig{
		Name: "orders", URL: "https://api.example.com/v1/orders", Method: "GET",
		Verify: []VerifyConfig{
			{Type: types.VerifyTypeContains, Operator: types.OpContains, Expect: `"code":0`},
		},
	})

	dir := t.TempDir()
	exportTo := func(c *Config, file string) []byte {
		data, _, err := ExportJMeterPlan(c)
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(filepath.Join(dir, file), data, 0o644))
		return data
	}
	importFrom := func(file string) *Config {
		back, rep, err := LoadJMeterPlan(filepath.Join(dir, file), true)
		require.NoError(t, err)
		require.False(t, rep.HasFatal(), "重新导入出现致命丢弃:\n%s", rep.String())
		normalizeAPIs(back)
		return back
	}

	exportTo(cfg, "r1.jmx")
	second := exportTo(importFrom("r1.jmx"), "r2.jmx")
	third := exportTo(importFrom("r2.jmx"), "r3.jmx")
	fourth := exportTo(importFrom("r3.jmx"), "r4.jmx")

	require.Equal(t, string(second), string(third), "第二轮与第三轮应完全一致")
	require.Equal(t, string(third), string(fourth), "第三轮与第四轮应完全一致")
}

// TestRoundTripPreservesCRLF 请求体里的回车必须活着走完往返
//
// XML 规范要求解析器把字面的 \r\n 与 \r 一律归一成 \n，所以导出时原样写出的
// 回车在再次解析时会静默消失语料里 84 份脚本的请求体因此变短过 ——
// CRLF 的报文过一遍转换就成了 LF，Content-Length 随之改变
func TestRoundTripPreservesCRLF(t *testing.T) {
	cfg, _, err := LoadJMeterPlan(fixturePath("fixtures", "nested.jmx"), true)
	require.NoError(t, err)
	require.NotEmpty(t, cfg.APIs)

	body := cfg.APIs[0].Body
	require.Contains(t, body, "\r\n", "fixture 本身应含 CRLF，否则这个用例测不到东西")

	data, _, err := ExportJMeterPlan(cfg)
	require.NoError(t, err)
	assert.Contains(t, string(data), "&#xd;", "回车必须转义成实体才能活过 XML 解析")

	path := filepath.Join(t.TempDir(), "crlf.jmx")
	require.NoError(t, os.WriteFile(path, data, 0o644))
	back, _, err := LoadJMeterPlan(path, true)
	require.NoError(t, err)
	require.NotEmpty(t, back.APIs)

	assert.Equal(t, body, back.APIs[0].Body, "请求体应逐字节还原")
}

// TestRoundTripPathNotReEncoded 路径不得被重新做百分号编码
//
// 走 url.Parse 再取 EscapedPath 会把 {{.id}} 编码成 %7B%7B.id%7D%7D，
// JMeter 拿到的就是一个字面的编码串而非变量引用，请求直接打到错误的路径上
// 语料里 27 份地址因此被改写，另有 1 份的中文路径被整段编码
func TestRoundTripPathNotReEncoded(t *testing.T) {
	cases := []string{
		"https://api.example.com/v1/items/{{.itemId}}",
		"http://127.0.0.1:5000/中文路径",
		"https://api.example.com/a%20b/c",       // 已编码的要保持编码
		"https://api.example.com/q?s={{.term}}", // 查询串里的变量
	}
	for _, raw := range cases {
		t.Run(raw, func(t *testing.T) {
			cfg := baseCfg()
			cfg.CSVData = nil
			cfg.APIs = []APIConfig{{Name: "x", URL: raw, Method: "GET"}}

			data, _, err := ExportJMeterPlan(cfg)
			require.NoError(t, err)
			assert.NotContains(t, string(data), "%7B", "模板变量不得被编码")

			back, _, _ := roundTrip(t, cfg)
			require.Len(t, back.APIs, 1)
			assert.Equal(t, raw, back.APIs[0].URL, "地址应逐字还原")
		})
	}
}

// TestRoundTripBareHostNoTrailingSlash 裸主机地址不该被补上斜杠
//
// 语料里 12 份地址因此多了一个尾随斜杠虽然多数服务等价看待，
// 但转换不该擅自改写使用者写下的地址
func TestRoundTripBareHostNoTrailingSlash(t *testing.T) {
	cfg, _, err := LoadJMeterPlan(fixturePath("fixtures", "nested.jmx"), true)
	require.NoError(t, err)
	require.Len(t, cfg.APIs, 3)
	require.Equal(t, "http://example.com", cfg.APIs[2].URL, "导入时就不该补斜杠")

	data, _, err := ExportJMeterPlan(cfg)
	require.NoError(t, err)
	path := filepath.Join(t.TempDir(), "bare.jmx")
	require.NoError(t, os.WriteFile(path, data, 0o644))

	back, _, err := LoadJMeterPlan(path, true)
	require.NoError(t, err)
	require.Len(t, back.APIs, 3)
	assert.Equal(t, "http://example.com", back.APIs[2].URL, "往返后也不该补斜杠")
}

// TestRoundTripNestedConverges 嵌套结构的往返同样收敛
func TestRoundTripNestedConverges(t *testing.T) {
	cfg, _, err := LoadJMeterPlan(fixturePath("fixtures", "nested.jmx"), true)
	require.NoError(t, err)

	dir := t.TempDir()
	cycle := func(c *Config, name string) (*Config, []byte) {
		data, _, err := ExportJMeterPlan(c)
		require.NoError(t, err)
		p := filepath.Join(dir, name)
		require.NoError(t, os.WriteFile(p, data, 0o644))
		back, rep, err := LoadJMeterPlan(p, true)
		require.NoError(t, err)
		require.False(t, rep.HasFatal(), "重新导入出现致命丢弃:\n%s", rep.String())
		return back, data
	}

	c1, _ := cycle(cfg, "n1.jmx")
	c2, d2 := cycle(c1, "n2.jmx")
	_, d3 := cycle(c2, "n3.jmx")
	assert.Equal(t, string(d2), string(d3), "第二轮与第三轮导出应完全一致")
}

// TestExportUsesOnlyKnownJMeterClasses 导出的每个 testclass / guiclass 都必须是 JMeter 认得的类别名
//
// JMeter 读 .jmx 时靠 XStream 按 bin/saveservice.properties 里的别名把 XML
// 标签映射回具体的类发出表外的名字，JMeter 直接打不开这份脚本 ——
// 而最容易犯的正是这种错：新增一种元素时把 guiclass 拼错，导出看着一切正常，
// 直到有人拿去 JMeter 里打开
//
// 本机没有 JMeter，这份清单是离线环境下能做的最接近的校验
func TestExportUsesOnlyKnownJMeterClasses(t *testing.T) {
	known := loadJMeterAliases(t)

	// 覆盖面尽量铺开：各类断言、提取器、定时器、CSV、多接口都要出现在产物里
	cfg := baseCfg()
	cfg.ThinkTime = &ThinkTimeConfig{Type: ThinkTimeConstant, Delay: time.Second}
	cfg.APIs = append(cfg.APIs,
		APIConfig{Name: "b", URL: "http://h/b", Method: "GET",
			ThinkTime: &ThinkTimeConfig{Type: ThinkTimeUniform, Delay: time.Second, Range: time.Second},
			Verify: []VerifyConfig{
				{Type: types.VerifyTypeContains, Operator: types.OpContains, Expect: "ok"},
				{Type: types.VerifyTypeRegex, Expect: `\d+`},
				{Type: types.VerifyTypeResponseTime, Operator: types.OpLTE, Expect: 800},
				{Type: types.VerifyTypeResponseSize, Operator: types.OpGT, Expect: 10},
			},
			Extractors: []ExtractorConfig{
				{Name: "sid", Type: types.ExtractorTypeRegex, Regex: `sid=(\w+)`},
			}},
		APIConfig{Name: "c", URL: "http://h/c", Method: "GET",
			ThinkTime: &ThinkTimeConfig{Type: ThinkTimeGaussian, Delay: time.Second, Deviation: time.Second}},
	)

	data, _, err := ExportJMeterPlan(cfg)
	require.NoError(t, err)

	var root genericClassNode
	require.NoError(t, xml.Unmarshal(data, &root))

	seen := map[string]bool{}
	var walk func(n genericClassNode)
	walk = func(n genericClassNode) {
		for _, attr := range []string{n.TestClass, n.GUIClass} {
			if attr == "" {
				continue
			}
			seen[attr] = true
			assert.True(t, known[attr],
				"%q 不在 JMeter 的类别名表里，JMeter 打不开这份脚本", attr)
		}
		for _, c := range n.Children {
			walk(c)
		}
	}
	walk(root)

	// 确认这个用例真的扫到了东西，而不是因为产物为空而空过
	require.Greater(t, len(seen), 10, "应该扫到十几种元素，否则用例没覆盖到什么")
	for _, must := range []string{
		"TestPlan", "ThreadGroup", "HTTPSamplerProxy", "LoopController",
		"HeaderManager", "CSVDataSet", "ConstantThroughputTimer",
		"ResponseAssertion", "JSONPathAssertion", "DurationAssertion", "SizeAssertion",
		"JSONPostProcessor", "RegexExtractor",
		"ConstantTimer", "UniformRandomTimer", "GaussianRandomTimer",
		"HttpTestSampleGui", "ThreadGroupGui", "HeaderPanel",
	} {
		assert.True(t, seen[must], "产物里应出现 %s，否则该元素的类名没被校验到", must)
	}
}

// loadJMeterAliases 读入 JMeter 的类别名清单
func loadJMeterAliases(t *testing.T) map[string]bool {
	t.Helper()
	data, err := os.ReadFile(fixturePath("fixtures", "jmeter_aliases.txt"))
	require.NoError(t, err)

	known := map[string]bool{}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		known[line] = true
	}
	require.Greater(t, len(known), 200, "别名清单看起来不完整")
	return known
}
