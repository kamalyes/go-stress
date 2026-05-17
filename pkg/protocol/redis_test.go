/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-18 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-18 00:00:00
 * @FilePath: \go-stress\protocol\redis_test.go
 * @Description: Redis 客户端测试：命令解析、禁用命令、dry-run 与结果映射
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package protocol

import (
	"context"
	"testing"
	"time"

	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/pkg/types"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newTestRedisConfig(mutate func(*config.RedisConfig)) *config.Config {
	rc := &config.RedisConfig{
		Addr:   "127.0.0.1:6379",
		DryRun: true,
	}
	if mutate != nil {
		mutate(rc)
	}
	return &config.Config{
		Protocol: config.ProtocolRedis,
		Command:  "PING",
		Redis:    rc,
	}
}

// TestNewRedisClient 配置缺失与地址展开
func TestNewRedisClient(t *testing.T) {
	_, err := NewRedisClient(nil)
	require.Error(t, err)

	_, err = NewRedisClient(&config.Config{Protocol: config.ProtocolRedis})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "redis 配置不能为空")

	_, err = NewRedisClient(newTestRedisConfig(func(rc *config.RedisConfig) { rc.Addr = " " }))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "redis.addr")

	t.Setenv("REDIS_TEST_ADDR", "10.0.0.1:6379")
	client, err := NewRedisClient(newTestRedisConfig(func(rc *config.RedisConfig) {
		rc.Addr = "${REDIS_TEST_ADDR}"
	}))
	require.NoError(t, err)
	assert.Equal(t, "10.0.0.1:6379", client.(*RedisClient).addr, "addr 应支持 ${ENV} 展开")
}

// TestRedisDryRunSend dry-run 不连 Redis，解析整行命令与追加参数并返回成功响应
func TestRedisDryRunSend(t *testing.T) {
	client, err := NewRedisClient(newTestRedisConfig(nil))
	require.NoError(t, err)
	rc := client.(*RedisClient)

	resp, err := rc.Send(context.Background(), &types.Request{
		Command: `SET user:1 "hello world" EX 60`,
		Args:    []string{"tail-arg"},
	})
	require.NoError(t, err)
	assert.Equal(t, 200, resp.StatusCode)
	assert.Equal(t, "SET", resp.RequestMethod)
	assert.Equal(t, "SET", resp.Headers["X-Redis-Command"])
	assert.Equal(t, "nil", resp.Headers["X-Redis-Type"])
	assert.Empty(t, resp.Body, "dry-run 不执行命令，响应体为空")
	assert.Equal(t, "redis://127.0.0.1:6379/0", resp.RequestURL)
	assert.Equal(t, `SET user:1 hello world EX 60 tail-arg`, resp.RequestBody)
}

// TestRedisSendValidation 缺命令、引号不闭合、禁用命令都要在发压前拦住
func TestRedisSendValidation(t *testing.T) {
	client, err := NewRedisClient(newTestRedisConfig(nil))
	require.NoError(t, err)
	rc := client.(*RedisClient)

	_, err = rc.Send(context.Background(), &types.Request{Command: "  "})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "command 不能为空")

	_, err = rc.Send(context.Background(), &types.Request{Command: `SET k "unclosed`})
	require.Error(t, err)
	assert.Contains(t, err.Error(), "引号没有闭合")

	for _, cmd := range []string{"FLUSHALL", "flushdb", " CONFIG get *", "SHUTDOWN"} {
		_, err = rc.Send(context.Background(), &types.Request{Command: cmd})
		require.Error(t, err, "禁用命令 %q 应被拦截", cmd)
		assert.Contains(t, err.Error(), "禁止执行管理类 redis 命令")
	}
}

// TestRedisStringifyValue Redis 各类返回值转响应体文本
func TestRedisStringifyValue(t *testing.T) {
	cases := []struct {
		name     string
		value    any
		want     string
		wantType string
	}{
		{"nil", nil, "", "nil"},
		{"string", "OK", "OK", "string"},
		{"bytes", []byte("v"), "v", "string"},
		{"int64", int64(42), "42", "number"},
		{"float64", 3.5, "3.5", "number"},
		{"bool", true, "true", "bool"},
		{"array", []any{"a", "b"}, `["a","b"]`, "array"},
		{"map", map[string]any{"k": "v"}, `{"k":"v"}`, "map"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, stringifyRedisValue(tc.value))
			assert.Equal(t, tc.wantType, redisValueType(tc.value))
		})
	}
}

// TestNewGoRedisClientOptions 各连接池配置能正确构造 go-redis 客户端，不连接服务
func TestNewGoRedisClientOptions(t *testing.T) {
	cfg := newTestRedisConfig(func(rc *config.RedisConfig) {
		rc.DB = 3
		rc.Username = "u"
		rc.Password = "p"
		rc.ClientName = "stress"
		rc.PoolSize = 50
		rc.MinIdleConns = 5
		rc.DialTimeout = time.Second
		rc.ReadTimeout = 2 * time.Second
		rc.WriteTimeout = 2 * time.Second
		rc.MaxRetries = 2
		rc.TLS = &config.TLSConfig{Enabled: true, InsecureSkipVerify: true}
	})
	client, err := newGoRedisClient(cfg)
	require.NoError(t, err)
	require.NotNil(t, client)
	require.NoError(t, client.Close())
}
