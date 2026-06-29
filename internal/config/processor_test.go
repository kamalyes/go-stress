/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 11:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 11:00:00
 * @FilePath: \go-stress\config\processor_test.go
 * @Description: 前后置处理器配置解析与校验测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// processorConfigFixture 一份带连接与前后置处理器的完整配置
const processorConfigFixture = `
protocol: http
url: http://localhost:3000/api/health
concurrency: 2
requests: 4
connections:
  shop_db:
    type: sql
    driver: mysql
    dsn: "mysql://root:${MYSQL_PASSWORD}@127.0.0.1:3306/shop"
  cache:
    type: redis
    addr: 127.0.0.1:6379
    password: "${REDIS_PASSWORD}"
  mq:
    type: kafka
    brokers: ["127.0.0.1:9092"]
pre_processors:
  - name: 取用户
    type: sql
    connection: shop_db
    query: "SELECT id, name FROM users WHERE id = {{randomInt 1 1000}} LIMIT 1"
    output_variables: [id, name]
    on_error: stop
post_processors:
  - name: 回写缓存
    type: redis
    connection: cache
    command: SETEX
    args: ["user:{{id}}", "60", "{{name}}"]
    output: cache_reply
  - name: 投递结果
    type: kafka
    connection: mq
    topic: stress-result
    key: "{{id}}"
    value: '{"id":"{{id}}"}'
`

func TestLoadProcessors(t *testing.T) {
	t.Setenv("MYSQL_PASSWORD", "secret")
	t.Setenv("REDIS_PASSWORD", "redis-secret")

	cfg, err := NewLoader().LoadFromBytes([]byte(processorConfigFixture), "yaml")
	require.NoError(t, err)

	require.Len(t, cfg.Connections, 3)
	// 连接池默认值在归一化阶段补齐
	shopDB := cfg.Connections["shop_db"]
	assert.Equal(t, 4, shopDB.MaxOpenConns)
	assert.Equal(t, "mysql", shopDB.SQLDriver())

	require.Len(t, cfg.PreProcessors, 1)
	pre := cfg.PreProcessors[0]
	assert.Equal(t, ProcessorTypeSQL, pre.Type)
	assert.Equal(t, ProcessorErrorStop, pre.OnError)
	assert.Equal(t, DefaultProcessorTimeout, pre.Timeout, "缺省超时应在加载时补齐")
	assert.Equal(t, 1, pre.MaxRows)
	assert.True(t, pre.IsEnabled())

	require.Len(t, cfg.PostProcessors, 2)
	assert.Equal(t, KafkaModeProduce, cfg.PostProcessors[1].Mode, "kafka 缺省模式为 produce")
	assert.Equal(t, ProcessorErrorContinue, cfg.PostProcessors[0].ErrorPolicy())
}

func TestProcessorValidationRejects(t *testing.T) {
	base := func() *Config {
		cfg := DefaultConfig()
		cfg.URL = "http://localhost:3000"
		cfg.Connections = map[string]ConnConfig{
			"cache": {Type: "redis", Addr: "127.0.0.1:6379"},
			"db":    {Type: "sql", DSN: "127.0.0.1:3306/shop"},
		}
		return cfg
	}

	cases := []struct {
		name string
		pre  ProcessorConfig
		want string
	}{
		{
			name: "引用不存在的连接",
			pre:  ProcessorConfig{Type: ProcessorTypeRedis, Connection: "missing", Command: "GET", Args: []string{"k"}},
			want: "不存在的连接",
		},
		{
			name: "连接类型与处理器类型不一致",
			pre:  ProcessorConfig{Type: ProcessorTypeRedis, Connection: "db", Command: "GET"},
			want: "不一致",
		},
		{
			name: "SQL 缺语句",
			pre:  ProcessorConfig{Type: ProcessorTypeSQL, Connection: "db", OutputVariables: []string{"id"}},
			want: "query 不能为空",
		},
		{
			name: "SQL 无输出位置",
			pre:  ProcessorConfig{Type: ProcessorTypeSQL, Connection: "db", Query: "SELECT 1"},
			want: "output",
		},
		{
			name: "Redis 缺命令",
			pre:  ProcessorConfig{Type: ProcessorTypeRedis, Connection: "cache", Command: ""},
			want: "command 不能为空",
		},
		{
			name: "失败策略非法",
			pre:  ProcessorConfig{Type: ProcessorTypeRedis, Connection: "cache", Command: "GET", OnError: "panic"},
			want: "on_error",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := base()
			cfg.PreProcessors = []ProcessorConfig{tc.pre}
			err := ValidateProcessors(cfg.Connections, cfg.PreProcessors, "pre_processors")
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.want)
		})
	}
}

func TestKafkaProcessorModeValidation(t *testing.T) {
	connections := map[string]ConnConfig{
		"mq": {Type: "kafka", Brokers: []string{"127.0.0.1:9092"}},
	}

	produceMissingValue := ProcessorConfig{Type: ProcessorTypeKafka, Connection: "mq", Topic: "t"}
	err := produceMissingValue.Validate(connections, "post_processors[1]")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "value")

	consumeMissingOutput := ProcessorConfig{
		Type: ProcessorTypeKafka, Connection: "mq", Topic: "t", Mode: KafkaModeConsume,
	}
	err = consumeMissingOutput.Validate(connections, "post_processors[1]")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "output")

	ok := ProcessorConfig{
		Type: ProcessorTypeKafka, Connection: "mq", Topic: "t",
		Mode: KafkaModeConsume, Output: "msg",
	}
	assert.NoError(t, ok.Validate(connections, "post_processors[1]"))
}

func TestExpandEnv(t *testing.T) {
	t.Setenv("GO_STRESS_TEST_TOKEN", "token-value")

	got, err := ExpandEnv("Bearer ${GO_STRESS_TEST_TOKEN}")
	require.NoError(t, err)
	assert.Equal(t, "Bearer token-value", got)

	_, err = ExpandEnv("${GO_STRESS_TEST_MISSING_VAR}")
	require.Error(t, err, "未定义的环境变量必须报错，不能静默变成空串")
}
