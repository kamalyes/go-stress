/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\internal\config\jmeter_sampler_test.go
 * @Description: 测试 jmeter_sampler.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/kamalyes/go-stress/pkg/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestJMXBuildAPI(t *testing.T) {
	c := newJMXTestConverter()
	sampler := mustJMXTestNode(t, `<HTTPSamplerProxy testname="user.get">
		<stringProp name="HTTPSampler.domain">api.test</stringProp>
		<stringProp name="HTTPSampler.path">/users/${uid}/${n}</stringProp>
		<stringProp name="HTTPSampler.method">post</stringProp>
		<stringProp name="HTTPSampler.response_timeout">3000</stringProp>
		<boolProp name="HTTPSampler.postBodyRaw">true</boolProp>
		<elementProp name="HTTPsampler.Arguments" elementType="Arguments">
			<collectionProp name="Arguments.arguments">
				<elementProp name="" elementType="HTTPArgument"><stringProp name="Argument.value">{"id":"${uid}"}</stringProp></elementProp>
			</collectionProp>
		</elementProp></HTTPSamplerProxy>`)
	tree := mustJMXTestNode(t, `<hashTree>
		<HeaderManager><collectionProp name="HeaderManager.headers">
			<elementProp name="" elementType="Header"><stringProp name="Header.name">X-Own</stringProp><stringProp name="Header.value">1</stringProp></elementProp>
			<elementProp name="" elementType="Header"><stringProp name="Header.name">X-Shared</stringProp><stringProp name="Header.value">own</stringProp></elementProp>
		</collectionProp></HeaderManager><hashTree/>
		<ResponseAssertion><collectionProp name="Asserion.test_strings"><stringProp name="1">200</stringProp></collectionProp>
			<stringProp name="Assertion.test_field">Assertion.response_code</stringProp><intProp name="Assertion.test_type">8</intProp></ResponseAssertion><hashTree/>
		<DurationAssertion><stringProp name="DurationAssertion.duration">500</stringProp></DurationAssertion><hashTree/>
		<JSONPostProcessor><stringProp name="JSONPostProcessor.referenceNames">tk</stringProp>
			<stringProp name="JSONPostProcessor.jsonPathExprs">$.tk</stringProp></JSONPostProcessor><hashTree/>
		<ConstantTimer><stringProp name="ConstantTimer.delay">200</stringProp></ConstantTimer><hashTree/>
		<SyncTimer><intProp name="groupSize">4</intProp><longProp name="timeoutInMs">1000</longProp></SyncTimer><hashTree/>
		<CounterConfig><stringProp name="CounterConfig.name">n</stringProp></CounterConfig><hashTree/>
		<XPathAssertion enabled="false" testname="停用"/><hashTree/>
		<DebugPostProcessor testname="调试"/><hashTree/>
	</hashTree>`)
	groupThink := &ThinkTimeConfig{Type: ThinkTimeConstant, Delay: time.Second}

	api := c.buildAPI(sampler, tree, map[string]string{"X-Shared": "group", "X-Group": "g"}, groupThink)
	require.NotNil(t, api)
	assert.Equal(t, "user_get", api.Name)
	assert.Equal(t, "POST", api.Method)
	// 计数器先于 URL 注册
	assert.Equal(t, "http://api.test/users/{{.uid}}/{{seq}}", api.URL)
	assert.Equal(t, `{"id":"{{.uid}}"}`, api.Body)
	assert.Equal(t, map[string]string{"X-Own": "1", "X-Shared": "own", "X-Group": "g"}, api.Headers)
	require.Len(t, api.Verify, 2)
	assert.Equal(t, types.VerifyTypeStatusCode, api.Verify[0].Type)
	assert.Equal(t, VerifyConfig{Type: types.VerifyTypeResponseTime, Operator: types.OpLTE, Expect: 500,
		Description: "由 DurationAssertion 转换"}, api.Verify[1])
	require.Len(t, api.Extractors, 1)
	assert.Equal(t, "tk", api.Extractors[0].Name)
	// 采样器自己的定时器覆盖组级
	assert.Equal(t, &ThinkTimeConfig{Type: ThinkTimeConstant, Delay: 200 * time.Millisecond}, api.ThinkTime)
	assert.Equal(t, &RendezvousConfig{Size: 4, Timeout: time.Second}, api.Rendezvous)
	assert.Nil(t, api.EmbeddedResources)
	assert.Equal(t, []jmxTimeout{{source: "采样器「user.get」", d: 3 * time.Second}}, c.timeouts)

	// 停用元素记 INFO，未知元素按 dropUnknown 定级
	require.Len(t, c.report.Drops, 2)
	assert.Equal(t, JMXDrop{Element: "XPathAssertion", Name: "停用", Reason: "元素在脚本中已禁用，JMeter 不会执行它", Severity: JMXDropInfo}, c.report.Drops[0])
	assert.Equal(t, "DebugPostProcessor", c.report.Drops[1].Element)
	assert.Equal(t, JMXDropWarn, c.report.Drops[1].Severity)
	last := c.report.Mapped[len(c.report.Mapped)-1]
	assert.Equal(t, "请求「user_get」POST http://api.test/users/{{.uid}}/{{seq}}（集合点 4 人、2 条验证、1 个提取器、思考时间 200ms）", last)
}

func TestJMXBuildAPIGroupFallback(t *testing.T) {
	c := newJMXTestConverter()
	c.groupSync = &RendezvousConfig{Size: 2, Timeout: time.Second}
	sampler := mustJMXTestNode(t, `<HTTPSamplerProxy testname="ping">
		<stringProp name="HTTPSampler.path">https://a.test/ping</stringProp></HTTPSamplerProxy>`)
	think := &ThinkTimeConfig{Type: ThinkTimeConstant, Delay: time.Second}
	api := c.buildAPI(sampler, nil, nil, think)
	require.NotNil(t, api)
	assert.Equal(t, "GET", api.Method)
	assert.Nil(t, api.Headers)
	assert.Same(t, think, api.ThinkTime)
	// 组级集合点按值复制，不共享指针
	require.NotNil(t, api.Rendezvous)
	assert.NotSame(t, c.groupSync, api.Rendezvous)
	assert.Equal(t, *c.groupSync, *api.Rendezvous)
}

func TestJMXBuildAPIMissingDomain(t *testing.T) {
	c := newJMXTestConverter()
	api := c.buildAPI(mustJMXTestNode(t, `<HTTPSamplerProxy testname="x">
		<stringProp name="HTTPSampler.path">/only/path</stringProp></HTTPSamplerProxy>`), nil, nil, nil)
	assert.Nil(t, api)
	require.Len(t, c.report.Drops, 1)
	assert.Equal(t, JMXDropFatal, c.report.Drops[0].Severity)
}

func TestJMXSamplerURL(t *testing.T) {
	defaults := mustJMXTestNode(t, `<ConfigTestElement>
		<stringProp name="HTTPSampler.protocol">https</stringProp>
		<stringProp name="HTTPSampler.domain">def.test</stringProp>
		<stringProp name="HTTPSampler.port">8443</stringProp></ConfigTestElement>`)
	cases := []struct {
		name     string
		props    string
		defaults *jmxNode
		want     string
		wantErr  bool
	}{
		{"完整 URL 写在 path", `<stringProp name="HTTPSampler.path">https://x.test/a?b=1</stringProp>`, nil, "https://x.test/a?b=1", false},
		{"默认 http 与补斜杠", `<stringProp name="HTTPSampler.domain">x.test</stringProp><stringProp name="HTTPSampler.path">a/b</stringProp>`, nil, "http://x.test/a/b", false},
		{"非法协议回落 http", `<stringProp name="HTTPSampler.protocol">ftp</stringProp><stringProp name="HTTPSampler.domain">x.test</stringProp>`, nil, "http://x.test", false},
		{"协议大小写", `<stringProp name="HTTPSampler.protocol">HTTPS</stringProp><stringProp name="HTTPSampler.domain">x.test</stringProp>`, nil, "https://x.test", false},
		{"http 默认端口省略", `<stringProp name="HTTPSampler.domain">x.test</stringProp><stringProp name="HTTPSampler.port">80</stringProp>`, nil, "http://x.test", false},
		{"https 默认端口省略", `<stringProp name="HTTPSampler.protocol">https</stringProp><stringProp name="HTTPSampler.domain">x.test</stringProp><stringProp name="HTTPSampler.port">443</stringProp>`, nil, "https://x.test", false},
		{"非默认端口保留", `<stringProp name="HTTPSampler.domain">x.test</stringProp><stringProp name="HTTPSampler.port">443</stringProp>`, nil, "http://x.test:443", false},
		{"变量域名", `<stringProp name="HTTPSampler.domain">${host}</stringProp><stringProp name="HTTPSampler.path">/p</stringProp>`, nil, "http://{{.host}}/p", false},
		{"空字段回落默认值", `<stringProp name="HTTPSampler.path">/v1</stringProp>`, defaults, "https://def.test:8443/v1", false},
		{"采样器字段优先", `<stringProp name="HTTPSampler.domain">own.test</stringProp><stringProp name="HTTPSampler.protocol">http</stringProp>`, defaults, "http://own.test:8443", false},
		{"缺 domain 报错", `<stringProp name="HTTPSampler.path">/x</stringProp>`, nil, "", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := newJMXTestConverter()
			c.httpDefaults = tc.defaults
			got, err := c.samplerURL(mustJMXTestNode(t, `<HTTPSamplerProxy>`+tc.props+`</HTTPSamplerProxy>`))
			if tc.wantErr {
				require.Error(t, err)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.want, got)
		})
	}
}

func TestJMXSamplerBody(t *testing.T) {
	args := func(name, items string) string {
		return `<elementProp name="` + name + `" elementType="Arguments"><collectionProp name="Arguments.arguments">` + items + `</collectionProp></elementProp>`
	}
	arg := func(name, value string) string {
		return `<elementProp name="" elementType="HTTPArgument"><stringProp name="Argument.name">` + name +
			`</stringProp><stringProp name="Argument.value">` + value + `</stringProp></elementProp>`
	}
	raw := `<boolProp name="HTTPSampler.postBodyRaw">true</boolProp>`
	cases := []struct {
		name  string
		props string
		want  string
		ok    bool
		drops int
	}{
		{"没有参数元素", ``, "", false, 0},
		{"参数为空", args("HTTPsampler.Arguments", ""), "", false, 0},
		{"原始报文保留空白", raw + args("HTTPsampler.Arguments", arg("", "  a=${x}\n")), "  a={{.x}}\n", true, 0},
		{"原始报文为空", raw + args("HTTPsampler.Arguments", arg("", "")), "", false, 0},
		{"无法翻译的函数提示", raw + args("HTTPsampler.Arguments", arg("", `${__time(yyyy)}`)), `${__time(yyyy)}`, true, 1},
		{"大写 S 的参数元素", args("HTTPSampler.Arguments", arg("a", "1")), "a=1", true, 0},
		{"表单参数拼接跳过空名", args("HTTPsampler.Arguments", arg("a", "1")+arg("", "x")+arg("b", "${v}")), "a=1&b={{.v}}", true, 0},
		{"表单参数全是空名", args("HTTPsampler.Arguments", arg("", "x")), "", false, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := newJMXTestConverter()
			got, ok := c.samplerBody(mustJMXTestNode(t, `<HTTPSamplerProxy testname="s">`+tc.props+`</HTTPSamplerProxy>`))
			assert.Equal(t, tc.ok, ok)
			assert.Equal(t, tc.want, got)
			assert.Len(t, c.report.Drops, tc.drops)
		})
	}
}

func TestJMXReadHeadersAndArguments(t *testing.T) {
	c := newJMXTestConverter()
	headers := c.readHeaders(mustJMXTestNode(t, `<HeaderManager><collectionProp name="HeaderManager.headers">
		<elementProp name="" elementType="Header"><stringProp name="Header.name">Authorization</stringProp><stringProp name="Header.value">Bearer ${token}</stringProp></elementProp>
		<elementProp name="" elementType="Header"><stringProp name="Header.name"></stringProp><stringProp name="Header.value">x</stringProp></elementProp>
		<elementProp name="" elementType="Header"><stringProp name="Header.name">X-Empty</stringProp></elementProp>
	</collectionProp></HeaderManager>`))
	assert.Equal(t, map[string]string{"Authorization": "Bearer {{.token}}", "X-Empty": ""}, headers)

	// 用户定义变量原样保留，不做 ${} 转换
	vars := c.readArguments(mustJMXTestNode(t, `<Arguments><collectionProp name="Arguments.arguments">
		<elementProp name="" elementType="Argument"><stringProp name="Argument.name">host</stringProp><stringProp name="Argument.value">${base}</stringProp></elementProp>
		<elementProp name="" elementType="Argument"><stringProp name="Argument.value">orphan</stringProp></elementProp>
	</collectionProp></Arguments>`))
	assert.Equal(t, map[string]string{"host": "${base}"}, vars)

	assert.Empty(t, c.readHeaders(mustJMXTestNode(t, `<HeaderManager/>`)))
}

func TestJMXReadSyncTimer(t *testing.T) {
	cases := []struct {
		name  string
		props string
		cfg   *Config
		want  RendezvousConfig
		drops int
	}{
		{"显式人数与超时", `<intProp name="groupSize">5</intProp><longProp name="timeoutInMs">2500</longProp>`, nil,
			RendezvousConfig{Size: 5, Timeout: 2500 * time.Millisecond}, 0},
		{"人数 0 取并发", `<intProp name="groupSize">0</intProp><longProp name="timeoutInMs">100</longProp>`, &Config{Concurrency: 8},
			RendezvousConfig{Size: 8, Timeout: 100 * time.Millisecond}, 0},
		{"无配置兜底 1 人并给默认超时", ``, nil,
			RendezvousConfig{Size: 1, Timeout: rendezvousDefaultTimeout}, 1},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			c := newJMXTestConverter()
			got := c.readSyncTimer(mustJMXTestNode(t, `<SyncTimer>`+tc.props+`</SyncTimer>`), tc.cfg)
			require.NotNil(t, got)
			assert.Equal(t, tc.want, *got)
			assert.Len(t, c.report.Drops, tc.drops)
		})
	}
}

func TestJMXReadTimer(t *testing.T) {
	cases := []struct {
		name string
		node string
		want *ThinkTimeConfig
	}{
		{"常量", `<ConstantTimer><stringProp name="ConstantTimer.delay">300.0</stringProp></ConstantTimer>`,
			&ThinkTimeConfig{Type: ThinkTimeConstant, Delay: 300 * time.Millisecond}},
		{"常量为 0", `<ConstantTimer><stringProp name="ConstantTimer.delay">0</stringProp></ConstantTimer>`, nil},
		{"均匀分布", `<UniformRandomTimer><stringProp name="ConstantDelayOffset">100</stringProp><stringProp name="RandomTimer.range">400</stringProp></UniformRandomTimer>`,
			&ThinkTimeConfig{Type: ThinkTimeUniform, Delay: 100 * time.Millisecond, Range: 400 * time.Millisecond}},
		{"均匀分布全 0", `<UniformRandomTimer/>`, nil},
		{"正态分布只有偏差", `<GaussianRandomTimer><stringProp name="RandomTimer.range">50</stringProp></GaussianRandomTimer>`,
			&ThinkTimeConfig{Type: ThinkTimeGaussian, Deviation: 50 * time.Millisecond}},
		{"正态分布全 0", `<GaussianRandomTimer/>`, nil},
		{"其他定时器", `<PoissonRandomTimer/>`, nil},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, newJMXTestConverter().readTimer(mustJMXTestNode(t, tc.node)))
		})
	}
}

func TestJMXApplyCSVDataSet(t *testing.T) {
	dir := t.TempDir()
	t.Run("相对路径与线程独立", func(t *testing.T) {
		c := newJMXTestConverter()
		c.baseDir = dir
		cfg := &Config{}
		c.applyCSVDataSet(mustJMXTestNode(t, `<CSVDataSet testname="用户">
			<stringProp name="filename">data/users.csv</stringProp>
			<stringProp name="variableNames"> user, ,pass </stringProp>
			<stringProp name="delimiter">;</stringProp>
			<boolProp name="recycle">false</boolProp>
			<boolProp name="ignoreFirstLine">true</boolProp>
			<stringProp name="shareMode">shareMode.thread</stringProp></CSVDataSet>`), cfg)
		require.NotNil(t, cfg.CSVData)
		recycle := false
		assert.Equal(t, &CSVDataConfig{Path: filepath.Join(dir, "data/users.csv"), Variables: []string{"user", "pass"},
			Delimiter: ";", Recycle: &recycle, IgnoreFirstLine: true, Sharing: CSVSharingWorker}, cfg.CSVData)
		assert.Empty(t, c.report.Drops)
		assert.Len(t, c.report.Mapped, 1)
	})
	t.Run("绝对路径与默认值", func(t *testing.T) {
		c := newJMXTestConverter()
		c.baseDir = "/ignored"
		abs := filepath.Join(dir, "a.csv")
		cfg := &Config{}
		c.applyCSVDataSet(mustJMXTestNode(t, `<CSVDataSet><stringProp name="filename">`+abs+`</stringProp></CSVDataSet>`), cfg)
		require.NotNil(t, cfg.CSVData)
		assert.Equal(t, abs, cfg.CSVData.Path)
		assert.Equal(t, ",", cfg.CSVData.Delimiter)
		assert.True(t, *cfg.CSVData.Recycle)
		assert.Equal(t, CSVSharingAll, cfg.CSVData.Sharing)
		assert.Nil(t, cfg.CSVData.Variables)
	})
	t.Run("组共享降级为全局并提示", func(t *testing.T) {
		c := newJMXTestConverter()
		cfg := &Config{}
		c.applyCSVDataSet(mustJMXTestNode(t, `<CSVDataSet><stringProp name="filename">/a.csv</stringProp>
			<stringProp name="shareMode">shareMode.group</stringProp></CSVDataSet>`), cfg)
		assert.Equal(t, CSVSharingAll, cfg.CSVData.Sharing)
		require.Len(t, c.report.Drops, 1)
		assert.Equal(t, JMXDropWarn, c.report.Drops[0].Severity)
	})
	t.Run("recycle 与 stopThread 同时开启", func(t *testing.T) {
		c := newJMXTestConverter()
		cfg := &Config{}
		c.applyCSVDataSet(mustJMXTestNode(t, `<CSVDataSet><stringProp name="filename">/a.csv</stringProp>
			<boolProp name="stopThread">true</boolProp></CSVDataSet>`), cfg)
		require.Len(t, c.report.Drops, 1)
		assert.Contains(t, c.report.Drops[0].Reason, "stopThread")
	})
	t.Run("缺文件名", func(t *testing.T) {
		c := newJMXTestConverter()
		cfg := &Config{}
		c.applyCSVDataSet(mustJMXTestNode(t, `<CSVDataSet/>`), cfg)
		assert.Nil(t, cfg.CSVData)
		require.Len(t, c.report.Drops, 1)
		assert.Equal(t, JMXDropFatal, c.report.Drops[0].Severity)
	})
	t.Run("第二个数据源拒绝", func(t *testing.T) {
		c := newJMXTestConverter()
		first := &CSVDataConfig{Path: "/first.csv"}
		cfg := &Config{CSVData: first}
		c.applyCSVDataSet(mustJMXTestNode(t, `<CSVDataSet><stringProp name="filename">/b.csv</stringProp></CSVDataSet>`), cfg)
		assert.Same(t, first, cfg.CSVData)
		require.Len(t, c.report.Drops, 1)
		assert.Equal(t, JMXDropFatal, c.report.Drops[0].Severity)
	})
}
