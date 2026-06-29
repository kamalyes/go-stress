/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\internal\config\jmeter_misc_test.go
 * @Description: 测试 jmeter_misc.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"encoding/xml"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// mustJMXTestNode 把单个 JMX 元素片段解析成节点
func mustJMXTestNode(t *testing.T, s string) *jmxNode {
	t.Helper()
	var n jmxNode
	require.NoError(t, xml.Unmarshal([]byte(s), &n))
	return &n
}

// newJMXTestConverter 只带报告的空转换器
func newJMXTestConverter() *jmxConverter {
	return &jmxConverter{report: &JMXReport{}}
}

func TestJMXDropUnknownSeverity(t *testing.T) {
	cases := []struct {
		tag       string
		sev       JMXDropSeverity
		container bool
	}{
		{"ResultCollector", JMXDropInfo, false},
		{"TestPlan", JMXDropInfo, false},
		{"IfController", JMXDropFatal, true},
		{"CookieManager", JMXDropFatal, false},
		{"InterleaveControl", JMXDropFatal, true},
		{"RunTime", JMXDropFatal, true},
		{"XPathAssertion", JMXDropWarn, false},
		{"TransactionController", JMXDropWarn, true},
		{"SomePluginElement", JMXDropFatal, false},
	}
	for _, tc := range cases {
		t.Run(tc.tag, func(t *testing.T) {
			c := newJMXTestConverter()
			c.dropUnknown(mustJMXTestNode(t, `<`+tc.tag+` testname="n1"/>`))
			require.Len(t, c.report.Drops, 1)
			d := c.report.Drops[0]
			assert.Equal(t, tc.sev, d.Severity)
			assert.Equal(t, tc.tag, d.Element)
			assert.Equal(t, "n1", d.Name)
			assert.NotEmpty(t, d.Reason)
			if tc.container {
				assert.Equal(t, []string{tc.tag}, c.skippedContainers)
			} else {
				assert.Empty(t, c.skippedContainers)
			}
		})
	}
}

func TestJMXMsToDuration(t *testing.T) {
	assert.Equal(t, time.Duration(0), msToDuration(0))
	assert.Equal(t, time.Duration(0), msToDuration(-5))
	assert.Equal(t, 1500*time.Millisecond, msToDuration(1500))
	assert.Equal(t, 1500*time.Microsecond, msToDuration(1.5))
}

func TestJMXSplitJMeterList(t *testing.T) {
	assert.Nil(t, splitJMeterList(""))
	assert.Nil(t, splitJMeterList("   "))
	assert.Equal(t, []string{"a"}, splitJMeterList("a"))
	assert.Equal(t, []string{"a", "b", ""}, splitJMeterList(" a ; b ;"))
}

func TestJMXSanitizeAPIName(t *testing.T) {
	cases := map[string]string{
		"":             "request",
		"   ":          "request",
		"login":        "login",
		" user.login ": "user_login",
		"get\tlist v2": "get_list_v2",
	}
	for in, want := range cases {
		assert.Equal(t, want, sanitizeAPIName(in), "输入 %q", in)
	}
}

func TestJMXDescribeThinkTime(t *testing.T) {
	assert.Equal(t, "无", describeThinkTime(nil))
	assert.Equal(t, "无", describeThinkTime(&ThinkTimeConfig{}))
	assert.Equal(t, "1s", describeThinkTime(&ThinkTimeConfig{Type: ThinkTimeConstant, Delay: time.Second}))
	assert.Equal(t, "1s + [0,2s) 均匀分布",
		describeThinkTime(&ThinkTimeConfig{Type: ThinkTimeUniform, Delay: time.Second, Range: 2 * time.Second}))
	assert.Equal(t, "1s ± 300ms 正态分布",
		describeThinkTime(&ThinkTimeConfig{Type: ThinkTimeGaussian, Delay: time.Second, Deviation: 300 * time.Millisecond}))
}

func TestJMXApplyThroughputTimer(t *testing.T) {
	t.Run("每分钟换算每秒", func(t *testing.T) {
		c := newJMXTestConverter()
		cfg := &Config{}
		c.applyThroughputTimer(mustJMXTestNode(t, `<ConstantThroughputTimer>
			<doubleProp name="throughput">600.0</doubleProp></ConstantThroughputTimer>`), cfg)
		require.NotNil(t, cfg.Advanced)
		assert.InDelta(t, 10.0, cfg.Advanced.TargetQPS, 1e-9)
		assert.Empty(t, c.report.Drops)
		assert.Len(t, c.report.Mapped, 1)
	})
	t.Run("PreciseThroughputTimer 字段", func(t *testing.T) {
		c := newJMXTestConverter()
		cfg := &Config{}
		c.applyThroughputTimer(mustJMXTestNode(t, `<PreciseThroughputTimer>
			<doubleProp name="throughputPeriod">120</doubleProp></PreciseThroughputTimer>`), cfg)
		assert.InDelta(t, 2.0, cfg.Advanced.TargetQPS, 1e-9)
	})
	t.Run("无速率忽略", func(t *testing.T) {
		c := newJMXTestConverter()
		cfg := &Config{}
		c.applyThroughputTimer(mustJMXTestNode(t, `<ConstantThroughputTimer/>`), cfg)
		assert.Nil(t, cfg.Advanced)
		require.Len(t, c.report.Drops, 1)
		assert.Equal(t, JMXDropWarn, c.report.Drops[0].Severity)
	})
	t.Run("calcMode=0 并发为 0 按 1 计", func(t *testing.T) {
		c := newJMXTestConverter()
		cfg := &Config{}
		c.applyThroughputTimer(mustJMXTestNode(t, `<ConstantThroughputTimer>
			<doubleProp name="throughput">60</doubleProp><intProp name="calcMode">0</intProp></ConstantThroughputTimer>`), cfg)
		assert.InDelta(t, 1.0, cfg.Advanced.TargetQPS, 1e-9)
		require.Len(t, c.report.Drops, 1)
	})
	t.Run("已有速率不覆盖", func(t *testing.T) {
		c := newJMXTestConverter()
		cfg := &Config{Advanced: &AdvancedConfig{TargetQPS: 5}}
		c.applyThroughputTimer(mustJMXTestNode(t, `<ConstantThroughputTimer>
			<doubleProp name="throughput">600</doubleProp></ConstantThroughputTimer>`), cfg)
		assert.InDelta(t, 5.0, cfg.Advanced.TargetQPS, 1e-9)
		require.Len(t, c.report.Drops, 1)
		assert.Contains(t, c.report.Drops[0].Reason, "被忽略")
	})
}

func TestJMXApplyHTTPDefaults(t *testing.T) {
	t.Run("无 HTTP 字段忽略", func(t *testing.T) {
		c := newJMXTestConverter()
		c.applyHTTPDefaults(mustJMXTestNode(t, `<ConfigTestElement>
			<stringProp name="other">x</stringProp></ConfigTestElement>`), &Config{})
		assert.Nil(t, c.httpDefaults)
		require.Len(t, c.report.Drops, 1)
	})
	t.Run("登记默认值与超时", func(t *testing.T) {
		c := newJMXTestConverter()
		n := mustJMXTestNode(t, `<ConfigTestElement testname="默认值">
			<stringProp name="HTTPSampler.protocol">https</stringProp>
			<stringProp name="HTTPSampler.domain">api.test</stringProp>
			<stringProp name="HTTPSampler.port">0</stringProp>
			<stringProp name="HTTPSampler.response_timeout">2000</stringProp></ConfigTestElement>`)
		c.applyHTTPDefaults(n, &Config{})
		assert.Same(t, n, c.httpDefaults)
		require.Len(t, c.timeouts, 1)
		assert.Equal(t, 2*time.Second, c.timeouts[0].d)
		require.Len(t, c.report.Mapped, 1)
		assert.Equal(t, "HTTP 请求默认值「默认值」→ protocol=https domain=api.test timeout=2s", c.report.Mapped[0])
	})
	t.Run("重复默认值只保留第一份", func(t *testing.T) {
		c := newJMXTestConverter()
		first := mustJMXTestNode(t, `<ConfigTestElement><stringProp name="HTTPSampler.domain">a</stringProp></ConfigTestElement>`)
		second := mustJMXTestNode(t, `<ConfigTestElement><stringProp name="HTTPSampler.domain">b</stringProp></ConfigTestElement>`)
		c.applyHTTPDefaults(first, &Config{})
		c.applyHTTPDefaults(second, &Config{})
		assert.Same(t, first, c.httpDefaults)
		require.Len(t, c.report.Drops, 1)
		assert.Contains(t, c.report.Drops[0].Reason, "多份")
	})
}

func TestJMXUniqueStrings(t *testing.T) {
	assert.Equal(t, []string{}, uniqueStrings(nil))
	assert.Equal(t, []string{"b", "a", "c"}, uniqueStrings([]string{"b", "a", "b", "c", "a"}))
}
