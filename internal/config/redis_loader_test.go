/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-18 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-18 00:00:00
 * @FilePath: \go-stress\config\redis_loader_test.go
 * @Description: Redis 协议配置加载测试：command/args 继承与断言清理
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestRedisLoaderSingleAPI 单接口模式：command/args 落在顶层，默认状态码断言被清理
func TestRedisLoaderSingleAPI(t *testing.T) {
	yaml := `
protocol: redis
concurrency: 10
duration: 30s
command: "SET user:{{randomInt 1 1000}} {{randomUUID}} EX 60"
args:
  - extra-arg
redis:
  addr: 127.0.0.1:6379
  db: 2
  pool_size: 100
  dry_run: true
`
	cfg, err := NewLoader().LoadFromBytes([]byte(yaml), "yaml")
	require.NoError(t, err)
	assert.Equal(t, ProtocolRedis, cfg.Protocol)
	assert.Contains(t, cfg.Command, "SET user:")
	assert.Equal(t, []string{"extra-arg"}, cfg.Args)
	assert.Nil(t, cfg.Verify, "Redis 没有 HTTP 状态码，默认 STATUS_CODE 断言应被清掉")
	require.NotNil(t, cfg.Redis)
	assert.Equal(t, "127.0.0.1:6379", cfg.Redis.Addr)
	assert.Equal(t, 2, cfg.Redis.DB)
	assert.Equal(t, 100, cfg.Redis.PoolSize)
}

// TestRedisLoaderMultiAPI 多接口模式：command / args 支持顶层继承与接口覆盖
func TestRedisLoaderMultiAPI(t *testing.T) {
	yaml := `
protocol: redis
concurrency: 10
duration: 10s
command: GET shared
args: [top-arg]
redis:
  addr: 127.0.0.1:6379
apis:
  - name: inherit
  - name: override
    command: SET own {{.key}} {{.value}}
    args: [own-arg]
`
	cfg, err := NewLoader().LoadFromBytes([]byte(yaml), "yaml")
	require.NoError(t, err)
	require.Len(t, cfg.APIs, 2)
	assert.Equal(t, "GET shared", cfg.APIs[0].Command)
	assert.Equal(t, []string{"top-arg"}, cfg.APIs[0].Args)
	assert.Equal(t, "SET own {{.key}} {{.value}}", cfg.APIs[1].Command)
	assert.Equal(t, []string{"own-arg"}, cfg.APIs[1].Args)
}

// TestRedisLoaderRequiresCommand Redis 协议缺少 command 时启动即报错
func TestRedisLoaderRequiresCommand(t *testing.T) {
	yaml := `
protocol: redis
concurrency: 1
requests: 1
redis:
  addr: 127.0.0.1:6379
`
	_, err := NewLoader().LoadFromBytes([]byte(yaml), "yaml")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "command")
}

// TestRedisLoaderRequiresAddr Redis 协议缺少 addr 时启动即报错
func TestRedisLoaderRequiresAddr(t *testing.T) {
	yaml := `
protocol: redis
concurrency: 1
requests: 1
command: PING
redis: {}
`
	_, err := NewLoader().LoadFromBytes([]byte(yaml), "yaml")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "redis.addr")
}

// TestRedisLoaderRequiresRedisBlock 未写 redis 配置块时报错
func TestRedisLoaderRequiresRedisBlock(t *testing.T) {
	yaml := `
protocol: redis
concurrency: 1
requests: 1
command: PING
`
	_, err := NewLoader().LoadFromBytes([]byte(yaml), "yaml")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "redis 配置不能为空")
}

// TestRedisLoaderMultiAPIMissingCommand 多接口下某个 API 没有可继承的 command 时报错
func TestRedisLoaderMultiAPIMissingCommand(t *testing.T) {
	yaml := `
protocol: redis
concurrency: 1
requests: 1
redis:
  addr: 127.0.0.1:6379
apis:
  - name: no-command
`
	_, err := NewLoader().LoadFromBytes([]byte(yaml), "yaml")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "command")
}
