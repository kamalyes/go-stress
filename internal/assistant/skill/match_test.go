/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 15:40:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 15:40:00
 * @FilePath: \go-stress\assistant\skill\match_test.go
 * @Description: 技能自动命中测试：按提问选技能，泛问题不乱选
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package skill

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestMatchBuiltinPicksSkillByQuestion(t *testing.T) {
	cases := []struct {
		input string
		want  string
	}{
		{input: "帮我压一下下单接口，并发 100", want: "service-test"},
		{input: "把这段 curl 转成用例", want: "api-case"},
		{input: "最近一次报告 p95 为什么涨了", want: "report"},
		{input: "k8s 上怎么扩 slave 节点", want: "k8s"},
		{input: "压不上去，QPS 打不满怎么排查", want: "debug"},
		{input: "打开这个页面登录一下抓包", want: "browser"},
		{input: "对着控制台做一次界面走查", want: "ui-check"},
		{input: "帮我写个脚本算 hmac 签名", want: "script"},
		{input: "grpc 服务开了反射，压一下 SayHello", want: "grpc"},
		{input: "用 csv 参数化跑一批多用户数据", want: "data-driven"},
		{input: "配一下 kafka 后置处理器回写结果", want: "datasource"},
		{input: "把压测接进 github actions 做门禁", want: "ci-gate"},
		{input: "注入 2% 错误率做故障注入", want: "chaos"},
		{input: "帮我估算一下要多少并发和节点", want: "capacity"},
		{input: "用 websocket 压一下长连接", want: "websocket"},
		{input: "kafka 灌一批消息", want: "kafka"},
		{input: "redis 压一下", want: "redis"},
		{input: "tcp 长连接网关怎么压", want: "socket"},
		{input: "这条 sql 查询超时了", want: "sql-slow"},
		{input: "把这个 jmx 导入进来", want: "jmeter"},
		{input: "用 openapi 文档生成用例", want: "swagger"},
		{input: "录制一下登录流程再回放", want: "record"},
		{input: "压测期间怎么用 prometheus 监控", want: "observability"},
		{input: "帮我建个性能基线，后面做回归对比", want: "baseline"},
		{input: "上线前帮我做下配置检查", want: "config-review"},
	}

	for _, item := range cases {
		t.Run(item.want, func(t *testing.T) {
			matched, ok := MatchBuiltin(item.input)
			require.True(t, ok, "应该命中技能: %s", item.input)
			assert.Equal(t, item.want, matched.Name)
		})
	}
}

func TestMatchBuiltinSkipsSmallTalk(t *testing.T) {
	for _, input := range []string{"", "你好", "谢谢", "ok"} {
		_, ok := MatchBuiltin(input)
		assert.False(t, ok, "闲聊不该自动启用技能: %s", input)
	}
}
