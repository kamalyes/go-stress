/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-03-12 21:12:08
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-03-12 21:38:55
 * @FilePath: \go-stress\config\jmeter_roundtrip_test.go
 * @Description: JMeter 双向转换的往返一致性测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"encoding/xml"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/kamalyes/go-stress/pkg/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// roundTrip 把配置导出成 .jmx 再导回，返回还原出的配置与两侧报告
//
// 这是检验双向对称的唯一可靠手段：两个方向的元素名、属性名与位掩码只要
// 有一处对不上，失真都是静默的 —— 导出的脚本在 JMeter 里照样能跑，
// 只是跑的是另一种压力模型
func roundTrip(t *testing.T, cfg *Config) (*Config, *JMXReport, *JMXReport) {
	t.Helper()

	data, expReport, err := ExportJMeterPlan(cfg)
	require.NoError(t, err, "导出失败")
	require.NotEmpty(t, data)

	path := filepath.Join(t.TempDir(), "roundtrip.jmx")
	require.NoError(t, os.WriteFile(path, data, 0o644))

	back, impReport, err := LoadJMeterPlan(path, true)
	require.NoError(t, err, "导回失败，导出的脚本解析不了:\n%s", data)
	require.NotNil(t, back)

	if impReport != nil && impReport.HasFatal() {
		t.Fatalf("导回时出现致命丢弃，说明导出的脚本缺了必需元素:\n%s\n--- jmx ---\n%s",
			impReport.String(), data)
	}

	normalizeAPIs(back)
	return back, expReport, impReport
}

// normalizeAPIs 把顶层单接口写法摊平成 APIs，便于统一断言
//
// 导入侧对「单个采样器且无验证/提取/思考时间」会刻意折叠成顶层 url 写法
// （见 jmxConverter.convert 末尾），这是表示形式的差异而非语义差异
// 往返测试要比的是语义，所以在这里把两种写法归一
func normalizeAPIs(cfg *Config) {
	if cfg == nil || len(cfg.APIs) > 0 || cfg.URL == "" {
		return
	}
	cfg.APIs = []APIConfig{{
		Name:    "request",
		URL:     cfg.URL,
		Method:  cfg.Method,
		Body:    cfg.Body,
		Headers: cfg.Headers,
	}}
}

// baseCfg 一份覆盖面较广的配置
func baseCfg() *Config {
	recycle := true
	return &Config{
		Protocol:    "http",
		Concurrency: 16,
		Requests:    500,
		Timeout:     7 * time.Second,
		Headers:     map[string]string{"X-Env": "staging"},
		Advanced: &AdvancedConfig{
			RampUp:    30 * time.Second,
			TargetQPS: 250,
		},
		CSVData: &CSVDataConfig{
			Path:            "/tmp/users.csv",
			Variables:       []string{"username", "password"},
			Delimiter:       ",",
			Recycle:         &recycle,
			IgnoreFirstLine: true,
			Sharing:         CSVSharingAll,
		},
		APIs: []APIConfig{{
			Name:   "login",
			URL:    "https://api.example.com:8443/v1/login?from=jmx",
			Method: "POST",
			Body:   `{"user":"{{.username}}"}`,
			Headers: map[string]string{
				"Content-Type": "application/json",
			},
			Verify: []VerifyConfig{
				{Type: types.VerifyTypeStatusCode, Operator: types.OpEQ, Expect: 200},
				{Type: types.VerifyTypeContains, Operator: types.OpContains, Expect: `"code":0`},
				{Type: types.VerifyTypeJSONPath, JSONPath: "$.data.token", Operator: types.OpNotEmpty},
			},
			Extractors: []ExtractorConfig{
				{Name: "token", Type: types.ExtractorTypeJSONPath, JSONPath: "$.data.token", Default: "none"},
			},
		}},
	}
}

// TestRoundTripThreadGroup 线程组的三项负载参数必须原样回来
func TestRoundTripThreadGroup(t *testing.T) {
	cfg := baseCfg()
	back, _, _ := roundTrip(t, cfg)

	assert.EqualValues(t, cfg.Concurrency, back.Concurrency, "并发数")
	assert.EqualValues(t, cfg.Requests, back.Requests, "每并发请求数")
	require.NotNil(t, back.Advanced)
	assert.Equal(t, cfg.Advanced.RampUp, back.Advanced.RampUp, "ramp-up")
}

// TestRoundTripDurationMode 时长模式下 JMeter 忽略循环次数，请求数应为 0
func TestRoundTripDurationMode(t *testing.T) {
	cfg := baseCfg()
	cfg.Duration = 90 * time.Second
	cfg.Requests = 0

	back, _, _ := roundTrip(t, cfg)
	assert.Equal(t, 90*time.Second, back.Duration, "持续时长")
	assert.Zero(t, back.Requests, "时长模式下不该还原出请求数")
}

// TestRoundTripTargetQPS 速率经「每分钟」中转后不能漂移
//
// 导出写 qps*60，导入读 perMinute/60，calcMode 必须是 1（共享）——
// 写 0 会被按「每线程各跑这个速率」解释，总压力翻并发倍
func TestRoundTripTargetQPS(t *testing.T) {
	for _, qps := range []float64{250, 1, 33.5, 1000} {
		cfg := baseCfg()
		cfg.Advanced.TargetQPS = qps

		back, _, _ := roundTrip(t, cfg)
		require.NotNil(t, back.Advanced)
		assert.InDelta(t, qps, back.Advanced.TargetQPS, 1e-9, "qps=%v", qps)
	}
}

// TestRoundTripMethodAndBody 方法与原始请求体
func TestRoundTripMethodAndBody(t *testing.T) {
	cfg := baseCfg()
	back, _, _ := roundTrip(t, cfg)

	require.Len(t, back.APIs, 1)
	assert.Equal(t, "POST", back.APIs[0].Method)
	assert.Equal(t, `{"user":"{{.username}}"}`, back.APIs[0].Body,
		"变量引用要能 {{.x}} → ${x} → {{.x}} 地转回来")
}

// TestRoundTripHeaders 全局与接口级请求头都要还原
//
// 导入侧把线程组级的 HeaderManager 合并进每个采样器，故还原后
// 全局头会出现在接口头里，这是既有语义，断言按此写
func TestRoundTripHeaders(t *testing.T) {
	cfg := baseCfg()
	back, _, _ := roundTrip(t, cfg)

	require.Len(t, back.APIs, 1)
	got := back.APIs[0].Headers
	assert.Equal(t, "application/json", got["Content-Type"], "接口级请求头")
	assert.Equal(t, "staging", got["X-Env"], "全局请求头应合并进采样器")
}

// TestRoundTripVerifications 各类断言的类型、操作符与期望值
func TestRoundTripVerifications(t *testing.T) {
	cases := []struct {
		name string
		in   VerifyConfig
		want VerifyConfig
	}{
		{"状态码等于", VerifyConfig{Type: types.VerifyTypeStatusCode, Operator: types.OpEQ, Expect: 200},
			VerifyConfig{Type: types.VerifyTypeStatusCode, Operator: types.OpEQ, Expect: "200"}},
		{"状态码不等于", VerifyConfig{Type: types.VerifyTypeStatusCode, Operator: types.OpNE, Expect: 500},
			VerifyConfig{Type: types.VerifyTypeStatusCode, Operator: types.OpNE, Expect: "500"}},
		{"包含", VerifyConfig{Type: types.VerifyTypeContains, Operator: types.OpContains, Expect: "ok"},
			VerifyConfig{Type: types.VerifyTypeContains, Operator: types.OpContains, Expect: "ok"}},
		{"不包含", VerifyConfig{Type: types.VerifyTypeContains, Operator: types.OpNotContains, Expect: "error"},
			VerifyConfig{Type: types.VerifyTypeContains, Operator: types.OpNotContains, Expect: "error"}},
		{"正则", VerifyConfig{Type: types.VerifyTypeRegex, Expect: `"id":\d+`},
			VerifyConfig{Type: types.VerifyTypeRegex, Expect: `"id":\d+`}},
		{"响应时间", VerifyConfig{Type: types.VerifyTypeResponseTime, Operator: types.OpLTE, Expect: 800},
			VerifyConfig{Type: types.VerifyTypeResponseTime, Operator: types.OpLTE, Expect: 800}},
		{"响应大小等于", VerifyConfig{Type: types.VerifyTypeResponseSize, Operator: types.OpEQ, Expect: 1024},
			VerifyConfig{Type: types.VerifyTypeResponseSize, Operator: types.OpEQ, Expect: 1024}},
		{"响应大小大于", VerifyConfig{Type: types.VerifyTypeResponseSize, Operator: types.OpGT, Expect: 10},
			VerifyConfig{Type: types.VerifyTypeResponseSize, Operator: types.OpGT, Expect: 10}},
		{"响应大小不超过", VerifyConfig{Type: types.VerifyTypeResponseSize, Operator: types.OpLTE, Expect: 2048},
			VerifyConfig{Type: types.VerifyTypeResponseSize, Operator: types.OpLTE, Expect: 2048}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := baseCfg()
			cfg.CSVData = nil
			cfg.APIs = []APIConfig{{Name: "x", URL: "http://h/p", Method: "GET",
				Verify: []VerifyConfig{tc.in}}}

			back, _, _ := roundTrip(t, cfg)
			require.Len(t, back.APIs, 1)
			require.Len(t, back.APIs[0].Verify, 1, "应还原出恰好一条验证")

			got := back.APIs[0].Verify[0]
			assert.Equal(t, tc.want.Type, got.Type, "类型")
			assert.Equal(t, tc.want.Operator, got.Operator, "操作符")
			assert.EqualValues(t, tc.want.Expect, got.Expect, "期望值")
		})
	}
}

// TestRoundTripJSONPathAssertion JSON 断言的三种形态
func TestRoundTripJSONPathAssertion(t *testing.T) {
	cases := []struct {
		name string
		in   VerifyConfig
	}{
		{"仅校验存在", VerifyConfig{Type: types.VerifyTypeJSONPath, JSONPath: "$.data.token", Operator: types.OpNotEmpty}},
		{"等于", VerifyConfig{Type: types.VerifyTypeJSONPath, JSONPath: "$.code", Operator: types.OpEQ, Expect: "0"}},
		{"不等于", VerifyConfig{Type: types.VerifyTypeJSONPath, JSONPath: "$.code", Operator: types.OpNE, Expect: "1"}},
		{"正则", VerifyConfig{Type: types.VerifyTypeJSONPath, JSONPath: "$.id", Operator: types.OpRegex, Expect: `\d+`}},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := baseCfg()
			cfg.CSVData = nil
			cfg.APIs = []APIConfig{{Name: "x", URL: "http://h/p", Method: "GET",
				Verify: []VerifyConfig{tc.in}}}

			back, _, _ := roundTrip(t, cfg)
			require.Len(t, back.APIs[0].Verify, 1)
			got := back.APIs[0].Verify[0]

			assert.Equal(t, types.VerifyTypeJSONPath, got.Type)
			assert.Equal(t, tc.in.JSONPath, got.JSONPath)
			assert.Equal(t, tc.in.Operator, got.Operator, "操作符")
			if tc.in.Expect != nil {
				assert.EqualValues(t, tc.in.Expect, got.Expect)
			}
		})
	}
}

// TestRoundTripExtractors 两类提取器
func TestRoundTripExtractors(t *testing.T) {
	cfg := baseCfg()
	cfg.CSVData = nil
	cfg.APIs = []APIConfig{{Name: "x", URL: "http://h/p", Method: "GET",
		Extractors: []ExtractorConfig{
			{Name: "token", Type: types.ExtractorTypeJSONPath, JSONPath: "$.data.token", Default: "none"},
			{Name: "sid", Type: types.ExtractorTypeRegex, Regex: `sid=(\w+)`, Default: "x"},
		}}}

	back, _, _ := roundTrip(t, cfg)
	require.Len(t, back.APIs, 1)
	require.Len(t, back.APIs[0].Extractors, 2)

	byName := map[string]ExtractorConfig{}
	for _, e := range back.APIs[0].Extractors {
		byName[e.Name] = e
	}

	tok := byName["token"]
	assert.Equal(t, types.ExtractorTypeJSONPath, tok.Type)
	assert.Equal(t, "$.data.token", tok.JSONPath)
	assert.Equal(t, "none", tok.Default)

	sid := byName["sid"]
	assert.Equal(t, types.ExtractorTypeRegex, sid.Type)
	assert.Equal(t, `sid=(\w+)`, sid.Regex)
	assert.Equal(t, "x", sid.Default)
}

// TestRoundTripThinkTime 三种分布的思考时间
func TestRoundTripThinkTime(t *testing.T) {
	cases := []*ThinkTimeConfig{
		{Type: ThinkTimeConstant, Delay: 500 * time.Millisecond},
		{Type: ThinkTimeUniform, Delay: 200 * time.Millisecond, Range: 800 * time.Millisecond},
		{Type: ThinkTimeGaussian, Delay: 300 * time.Millisecond, Deviation: 100 * time.Millisecond},
	}

	for _, tt := range cases {
		t.Run(string(tt.Type), func(t *testing.T) {
			cfg := baseCfg()
			cfg.CSVData = nil
			cfg.APIs = []APIConfig{{Name: "x", URL: "http://h/p", Method: "GET", ThinkTime: tt}}

			back, _, _ := roundTrip(t, cfg)
			require.Len(t, back.APIs, 1)
			got := back.APIs[0].ThinkTime
			require.NotNil(t, got, "思考时间丢了")

			assert.Equal(t, tt.Type, got.Type, "分布类型")
			assert.Equal(t, tt.Delay, got.Delay, "基础延迟")
			assert.Equal(t, tt.Range, got.Range, "uniform 区间")
			assert.Equal(t, tt.Deviation, got.Deviation, "gaussian 标准差")
		})
	}
}

// TestRoundTripCSVDataSet CSV 数据源的每一项
func TestRoundTripCSVDataSet(t *testing.T) {
	for _, sharing := range []CSVSharing{CSVSharingAll, CSVSharingWorker} {
		recycle := false
		path := filepath.Join(t.TempDir(), "users.csv")
		cfg := baseCfg()
		cfg.CSVData = &CSVDataConfig{
			Path:            path,
			Variables:       []string{"username", "password"},
			Delimiter:       ";",
			Recycle:         &recycle,
			IgnoreFirstLine: true,
			Sharing:         sharing,
		}

		back, _, _ := roundTrip(t, cfg)
		require.NotNil(t, back.CSVData, "sharing=%s", sharing)

		assert.Equal(t, path, back.CSVData.Path)
		assert.Equal(t, []string{"username", "password"}, back.CSVData.Variables)
		assert.Equal(t, ";", back.CSVData.Delimiter)
		require.NotNil(t, back.CSVData.Recycle)
		assert.False(t, *back.CSVData.Recycle, "recycle=false 必须保住")
		assert.True(t, back.CSVData.IgnoreFirstLine)
		assert.Equal(t, sharing, back.CSVData.Sharing, "共享方式")
	}
}

// TestRoundTripMultipleAPIs 多接口的顺序与数量
func TestRoundTripMultipleAPIs(t *testing.T) {
	cfg := baseCfg()
	cfg.CSVData = nil
	cfg.APIs = []APIConfig{
		{Name: "login", URL: "http://h/login", Method: "POST", Body: `{"a":1}`},
		{Name: "orders", URL: "http://h/orders", Method: "GET"},
		{Name: "logout", URL: "http://h/logout", Method: "DELETE"},
	}

	back, _, _ := roundTrip(t, cfg)
	require.Len(t, back.APIs, 3)
	assert.Equal(t, []string{"login", "orders", "logout"},
		[]string{back.APIs[0].Name, back.APIs[1].Name, back.APIs[2].Name},
		"采样器顺序即依赖顺序，不能乱")
	assert.Equal(t, "DELETE", back.APIs[2].Method)
}

// TestRoundTripVariableFunctions 动态变量函数的双向翻译
func TestRoundTripVariableFunctions(t *testing.T) {
	cases := []string{
		"{{uuid}}",
		"{{timestamp}}",
		"{{unix}}",
		"{{randomInt 1 100}}",
		"{{randomString 8}}",
		"{{seq}}",
	}
	for _, src := range cases {
		t.Run(src, func(t *testing.T) {
			cfg := baseCfg()
			cfg.CSVData = nil
			cfg.APIs = []APIConfig{{Name: "x", URL: "http://h/p", Method: "POST",
				Body: `{"v":"` + src + `"}`}}

			back, _, _ := roundTrip(t, cfg)
			require.Len(t, back.APIs, 1)
			assert.Equal(t, `{"v":"`+src+`"}`, back.APIs[0].Body,
				"%s 应能翻成 JMeter 函数再翻回来", src)
		})
	}
}

// TestExportReportsUnmappable 没有对应物的配置项必须出现在报告里
func TestExportReportsUnmappable(t *testing.T) {
	cfg := baseCfg()
	cfg.Advanced.EnableRetry = true
	cfg.Advanced.EnableBreaker = true
	cfg.APIs[0].Extractors = append(cfg.APIs[0].Extractors, ExtractorConfig{
		Name: "ct", Type: types.ExtractorTypeHeader, Header: "Content-Type",
	})
	cfg.APIs[0].Verify = append(cfg.APIs[0].Verify, VerifyConfig{
		Type: types.VerifyTypeJSONSchema, Expect: "{}",
	})

	_, rep, _ := roundTrip(t, cfg)
	require.NotNil(t, rep)
	text := rep.String()

	assert.Contains(t, text, "enable_retry", "重试没有对应元素，必须报出来")
	assert.Contains(t, text, "enable_breaker")
	assert.Contains(t, text, "HEADER", "响应头提取器没有对应物")
	assert.Contains(t, text, "JSON_SCHEMA", "该验证类型没有对应断言")
	assert.False(t, rep.HasFatal(), "这些都只是丢失，不该定为致命")
}

// TestExportHeaderConflictStaysLocal 接口用不同值覆盖同名头时，该头不进组级
func TestExportHeaderConflictStaysLocal(t *testing.T) {
	cfg := baseCfg()
	cfg.CSVData = nil
	cfg.Headers = map[string]string{"X-Env": "staging"}
	cfg.APIs = []APIConfig{
		{Name: "a", URL: "http://h/a", Method: "GET", Headers: map[string]string{"X-Env": "prod"}},
		{Name: "b", URL: "http://h/b", Method: "GET", Headers: map[string]string{"X-Env": "staging"}},
	}

	back, _, _ := roundTrip(t, cfg)
	require.Len(t, back.APIs, 2)
	assert.Equal(t, "prod", back.APIs[0].Headers["X-Env"], "各自的取值不能被公共头冲掉")
	assert.Equal(t, "staging", back.APIs[1].Headers["X-Env"])
}

// genericNode 只为结构检查而设的通用节点
type genericNode struct {
	XMLName   xml.Name
	TestClass string        `xml:"testclass,attr"`
	Children  []genericNode `xml:",any"`
}

// TestRoundTripTimeout 超时必须能一路还原
//
// 回归用：导入侧原先只从 HTTP 请求默认值里读超时，从不读采样器自己的，
// 而 JMeter 的 HTTP Request 界面上就有 Connect/Response Timeout 两个输入框
// 结果是脚本里写了 10s，导进来却按 go-stress 的默认 30s 跑 —— 超时阈值
// 直接决定失败计数，这种静默差异最误导人
func TestRoundTripTimeout(t *testing.T) {
	for _, to := range []time.Duration{3 * time.Second, 10 * time.Second, 90 * time.Second} {
		cfg := baseCfg()
		cfg.CSVData = nil
		cfg.Timeout = to

		back, _, _ := roundTrip(t, cfg)
		assert.Equal(t, to, back.Timeout, "超时 %s 应原样还原", to)
	}
}

// TestImportSamplerTimeout 采样器上的超时也要被读到
func TestImportSamplerTimeout(t *testing.T) {
	jmx := `<?xml version="1.0" encoding="UTF-8"?>
<jmeterTestPlan version="1.2" properties="5.0" jmeter="5.6.3">
  <hashTree>
    <TestPlan guiclass="TestPlanGui" testclass="TestPlan" testname="p" enabled="true"/>
    <hashTree>
      <ThreadGroup guiclass="ThreadGroupGui" testclass="ThreadGroup" testname="g" enabled="true">
        <stringProp name="ThreadGroup.num_threads">2</stringProp>
        <stringProp name="ThreadGroup.ramp_time">0</stringProp>
        <elementProp name="ThreadGroup.main_controller" elementType="LoopController">
          <boolProp name="LoopController.continue_forever">false</boolProp>
          <stringProp name="LoopController.loops">5</stringProp>
        </elementProp>
        <boolProp name="ThreadGroup.scheduler">false</boolProp>
      </ThreadGroup>
      <hashTree>
        <HTTPSamplerProxy guiclass="HttpTestSampleGui" testclass="HTTPSamplerProxy" testname="s" enabled="true">
          <stringProp name="HTTPSampler.domain">api.example.com</stringProp>
          <stringProp name="HTTPSampler.protocol">https</stringProp>
          <stringProp name="HTTPSampler.path">/v1/x</stringProp>
          <stringProp name="HTTPSampler.method">GET</stringProp>
          <stringProp name="HTTPSampler.connect_timeout">2000</stringProp>
          <stringProp name="HTTPSampler.response_timeout">8000</stringProp>
        </HTTPSamplerProxy>
        <hashTree/>
      </hashTree>
    </hashTree>
  </hashTree>
</jmeterTestPlan>`

	path := filepath.Join(t.TempDir(), "t.jmx")
	require.NoError(t, os.WriteFile(path, []byte(jmx), 0o644))

	cfg, rep, err := LoadJMeterPlan(path, true)
	require.NoError(t, err, "报告:\n%s", rep)
	assert.Equal(t, 10*time.Second, cfg.Timeout,
		"采样器上的 connect 2s + response 8s 应折算为整体 10s")
	assert.Contains(t, rep.String(), "两者之和", "折算方式要说明")
}

// TestImportConflictingTimeouts 多处超时不一致时取最大并如实说明
func TestImportConflictingTimeouts(t *testing.T) {
	sampler := func(name, path, respMS string) string {
		return `<HTTPSamplerProxy guiclass="HttpTestSampleGui" testclass="HTTPSamplerProxy" testname="` + name + `" enabled="true">
          <stringProp name="HTTPSampler.domain">h</stringProp>
          <stringProp name="HTTPSampler.protocol">http</stringProp>
          <stringProp name="HTTPSampler.path">` + path + `</stringProp>
          <stringProp name="HTTPSampler.method">GET</stringProp>
          <stringProp name="HTTPSampler.response_timeout">` + respMS + `</stringProp>
        </HTTPSamplerProxy>
        <hashTree/>`
	}

	jmx := `<?xml version="1.0" encoding="UTF-8"?>
<jmeterTestPlan version="1.2" properties="5.0" jmeter="5.6.3">
  <hashTree>
    <TestPlan guiclass="TestPlanGui" testclass="TestPlan" testname="p" enabled="true"/>
    <hashTree>
      <ThreadGroup guiclass="ThreadGroupGui" testclass="ThreadGroup" testname="g" enabled="true">
        <stringProp name="ThreadGroup.num_threads">2</stringProp>
        <stringProp name="ThreadGroup.ramp_time">0</stringProp>
        <elementProp name="ThreadGroup.main_controller" elementType="LoopController">
          <boolProp name="LoopController.continue_forever">false</boolProp>
          <stringProp name="LoopController.loops">5</stringProp>
        </elementProp>
        <boolProp name="ThreadGroup.scheduler">false</boolProp>
      </ThreadGroup>
      <hashTree>
        ` + sampler("a", "/a", "3000") + `
        ` + sampler("b", "/b", "12000") + `
      </hashTree>
    </hashTree>
  </hashTree>
</jmeterTestPlan>`

	path := filepath.Join(t.TempDir(), "t.jmx")
	require.NoError(t, os.WriteFile(path, []byte(jmx), 0o644))

	cfg, rep, err := LoadJMeterPlan(path, true)
	require.NoError(t, err, "报告:\n%s", rep)
	assert.Equal(t, 12*time.Second, cfg.Timeout,
		"取最大：取最小会让本可跑更久的请求被提前判超时")
	assert.Contains(t, rep.String(), "不同的超时设定")
}

// 以下用例全部源自真实语料：从 GitHub 公开仓库取了 345 份 .jmx
// （0.8KB ~ 309KB），对每份做「导入 → 导出 → 再导入 → 再导出」
// 这批缺陷都不是手写 fixture 能想到的，而是真实脚本逼出来的

// TestImportNestedSamplers 采样器嵌在纯分组容器里也要能找到
//
// 真实脚本极少把采样器直接挂在线程组下语料里 345 份有 86 份只因为采样器
// 嵌在 TransactionController / GenericController 这类纯分组容器内，
// 就被判成「没有启用的 HTTP 采样器」而整份拒绝 —— 占全部语料的四分之一
func TestImportNestedSamplers(t *testing.T) {
	cfg, rep, err := LoadJMeterPlan(fixturePath("fixtures", "nested.jmx"), true)
	require.NoError(t, err, "报告:\n%s", rep)
	require.Len(t, cfg.APIs, 3, "事务控制器与简单控制器里的采样器都要被找到")

	assert.Equal(t, []string{"搜索", "详情", "裸主机"},
		[]string{cfg.APIs[0].Name, cfg.APIs[1].Name, cfg.APIs[2].Name},
		"展开后仍按脚本顺序")
	assert.Contains(t, rep.String(), "纯分组容器", "报告要说明容器是怎么处理的")
}

// TestImportPlanLevelHeaders 测试计划层的请求头要下发给每个采样器
//
// JMeter 里挂在 TestPlan 下的 HeaderManager 对计划内所有采样器生效
// 此前这些头只存进 cfg.Headers 就不管了，而把它合并进各 api 的
// mergeAPIsWithCommon 只在配置文件加载器里调用 —— -jmx 这条路径不走它
//
// 后果：脚本里写了 Authorization，压出来每个请求都 401，
// 而报告里只说「全局请求头 1 条 → headers」，看不出任何异常
func TestImportPlanLevelHeaders(t *testing.T) {
	cfg, rep, err := LoadJMeterPlan(fixturePath("fixtures", "nested.jmx"), true)
	require.NoError(t, err, "报告:\n%s", rep)
	require.Len(t, cfg.APIs, 3)

	for i, api := range cfg.APIs {
		assert.Equal(t, "Bearer plan-level-token", api.Headers["Authorization"],
			"第 %d 个请求（%s）没拿到计划层的认证头", i, api.Name)
	}
	// 采样器自己的头不受影响
	assert.Equal(t, "application/json", cfg.APIs[0].Headers["Content-Type"])
	assert.NotContains(t, cfg.APIs[1].Headers, "Content-Type",
		"采样器自己的头不该漏给别的请求")
}

// TestImportRejectionNamesTheRealCause 采样器被会改变负载的容器挡住时，
// 错误信息要指出是哪些容器
//
// 语料里 64 份脚本的采样器嵌在 If/Loop/OnceOnly 这类控制器内原先一律回
// 「没有启用的 HTTP 采样器」—— 字面没错，但使用者会以为文件损坏或版本不兼容，
// 而真正该看的是那些控制器
func TestImportRejectionNamesTheRealCause(t *testing.T) {
	jmx := `<?xml version="1.0" encoding="UTF-8"?>
<jmeterTestPlan version="1.2" properties="5.0" jmeter="5.6.3">
  <hashTree>
    <TestPlan guiclass="TestPlanGui" testclass="TestPlan" testname="p" enabled="true"/>
    <hashTree>
      <ThreadGroup guiclass="ThreadGroupGui" testclass="ThreadGroup" testname="g" enabled="true">
        <stringProp name="ThreadGroup.num_threads">2</stringProp>
        <stringProp name="ThreadGroup.ramp_time">0</stringProp>
        <elementProp name="ThreadGroup.main_controller" elementType="LoopController">
          <boolProp name="LoopController.continue_forever">false</boolProp>
          <stringProp name="LoopController.loops">3</stringProp>
        </elementProp>
        <boolProp name="ThreadGroup.scheduler">false</boolProp>
      </ThreadGroup>
      <hashTree>
        <IfController guiclass="IfControllerPanel" testclass="IfController" testname="仅当有货" enabled="true">
          <stringProp name="IfController.condition">${__jexl3(true)}</stringProp>
        </IfController>
        <hashTree>
          <HTTPSamplerProxy guiclass="HttpTestSampleGui" testclass="HTTPSamplerProxy" testname="s" enabled="true">
            <elementProp name="HTTPsampler.Arguments" elementType="Arguments">
              <collectionProp name="Arguments.arguments"/>
            </elementProp>
            <stringProp name="HTTPSampler.domain">h</stringProp>
            <stringProp name="HTTPSampler.protocol">http</stringProp>
            <stringProp name="HTTPSampler.path">/p</stringProp>
            <stringProp name="HTTPSampler.method">GET</stringProp>
          </HTTPSamplerProxy>
          <hashTree/>
        </hashTree>
      </hashTree>
    </hashTree>
  </hashTree>
</jmeterTestPlan>`

	path := filepath.Join(t.TempDir(), "guarded.jmx")
	require.NoError(t, os.WriteFile(path, []byte(jmx), 0o644))

	_, _, err := LoadJMeterPlan(path, true)
	require.Error(t, err, "条件控制器会决定请求是否发出，不该摊平导入")
	assert.Contains(t, err.Error(), "IfController", "要指名是哪个容器挡住了")
	assert.NotContains(t, err.Error(), "没有启用的 HTTP 采样器",
		"脚本里明明有采样器，这句话会把人引到错误的方向")
}

// genericClassNode 只取两个类名属性，用于遍历校验
type genericClassNode struct {
	XMLName   xml.Name
	TestClass string             `xml:"testclass,attr"`
	GUIClass  string             `xml:"guiclass,attr"`
	Children  []genericClassNode `xml:",any"`
}

// TestRoundTripRendezvous 集合点导出为 SyncTimer，导回人数与超时不变
func TestRoundTripRendezvous(t *testing.T) {
	cfg := baseCfg()
	cfg.Advanced.TargetQPS = 0
	cfg.APIs = []APIConfig{{Name: "buy", URL: "https://api.example.com/v1/buy", Method: "POST",
		Rendezvous: &RendezvousConfig{Size: 16, Timeout: 3 * time.Second}}}
	back, _, _ := roundTrip(t, cfg)
	require.Len(t, back.APIs, 1)
	require.NotNil(t, back.APIs[0].Rendezvous)
	assert.Equal(t, RendezvousConfig{Size: 16, Timeout: 3 * time.Second}, *back.APIs[0].Rendezvous)
}

// TestImportGroupSyncTimer 组级 SyncTimer 对作用域内每个采样器生效；groupSize 为 0 取线程数，没超时给警告
func TestImportGroupSyncTimer(t *testing.T) {
	jmx := `<?xml version="1.0" encoding="UTF-8"?>
<jmeterTestPlan version="1.2"><hashTree>
<TestPlan testname="plan" enabled="true"/><hashTree>
<ThreadGroup testname="g" enabled="true">
  <stringProp name="ThreadGroup.num_threads">40</stringProp>
  <elementProp name="ThreadGroup.main_controller" elementType="LoopController"><stringProp name="LoopController.loops">5</stringProp></elementProp>
</ThreadGroup><hashTree>
  <SyncTimer testname="sync" enabled="true"><intProp name="groupSize">0</intProp><longProp name="timeoutInMs">0</longProp></SyncTimer><hashTree/>
  <HTTPSamplerProxy testname="buy" enabled="true"><stringProp name="HTTPSampler.domain">api.example.com</stringProp><stringProp name="HTTPSampler.path">/buy</stringProp><stringProp name="HTTPSampler.method">POST</stringProp></HTTPSamplerProxy><hashTree/>
  <HTTPSamplerProxy testname="pay" enabled="true"><stringProp name="HTTPSampler.domain">api.example.com</stringProp><stringProp name="HTTPSampler.path">/pay</stringProp><stringProp name="HTTPSampler.method">POST</stringProp></HTTPSamplerProxy><hashTree>
    <SyncTimer testname="pay-sync" enabled="true"><intProp name="groupSize">10</intProp><longProp name="timeoutInMs">2000</longProp></SyncTimer><hashTree/>
  </hashTree>
</hashTree></hashTree></hashTree></jmeterTestPlan>`
	path := filepath.Join(t.TempDir(), "sync.jmx")
	require.NoError(t, os.WriteFile(path, []byte(jmx), 0o644))
	cfg, rep, err := LoadJMeterPlan(path, true)
	require.NoError(t, err)
	assert.False(t, rep.HasFatal(), rep.String())
	require.Len(t, cfg.APIs, 2)
	assert.Equal(t, RendezvousConfig{Size: 40, Timeout: 10 * time.Second}, *cfg.APIs[0].Rendezvous, "组级：取线程数，补默认超时")
	assert.Equal(t, RendezvousConfig{Size: 10, Timeout: 2 * time.Second}, *cfg.APIs[1].Rendezvous, "采样器自己的覆盖组级")
	assert.Contains(t, rep.String(), "没有设超时")
}
