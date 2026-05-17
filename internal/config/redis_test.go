/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-18 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-18 00:00:00
 * @FilePath: \go-stress\config\redis_test.go
 * @Description: Redis 协议配置校验测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestRedisConfigValidate 覆盖各字段的合法与非法组合
func TestRedisConfigValidate(t *testing.T) {
	require.NoError(t, (&RedisConfig{Addr: "127.0.0.1:6379"}).Validate(), "最小合法配置应通过")

	cases := []struct {
		name    string
		mutate  func(*RedisConfig)
		wantErr string
	}{
		{"addr 为空", func(c *RedisConfig) { c.Addr = "" }, "redis.addr 不能为空"},
		{"db 为负", func(c *RedisConfig) { c.DB = -1 }, "redis.db 不能为负数"},
		{"pool_size 为负", func(c *RedisConfig) { c.PoolSize = -1 }, "redis.pool_size 不能为负数"},
		{"min_idle_conns 为负", func(c *RedisConfig) { c.MinIdleConns = -1 }, "redis.min_idle_conns 不能为负数"},
		{"dial_timeout 为负", func(c *RedisConfig) { c.DialTimeout = -time.Second }, "redis.dial_timeout 不能为负数"},
		{"read_timeout 为负", func(c *RedisConfig) { c.ReadTimeout = -time.Second }, "redis.read_timeout 不能为负数"},
		{"write_timeout 为负", func(c *RedisConfig) { c.WriteTimeout = -time.Second }, "redis.write_timeout 不能为负数"},
		{"max_retries 为负", func(c *RedisConfig) { c.MaxRetries = -1 }, "redis.max_retries 不能为负数"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cfg := &RedisConfig{Addr: "127.0.0.1:6379"}
			tc.mutate(cfg)
			err := cfg.Validate()
			require.Error(t, err)
			assert.Contains(t, err.Error(), tc.wantErr)
		})
	}

	var nilCfg *RedisConfig
	require.Error(t, nilCfg.Validate())

	t.Run("完整合法配置", func(t *testing.T) {
		cfg := &RedisConfig{
			Addr:         "127.0.0.1:6379",
			Username:     "user",
			Password:     "pass",
			DB:           2,
			ClientName:   "go-stress",
			TLS:          &TLSConfig{Enabled: true},
			PoolSize:     200,
			MinIdleConns: 10,
			DialTimeout:  time.Second,
			ReadTimeout:  2 * time.Second,
			WriteTimeout: 2 * time.Second,
			MaxRetries:   3,
			DryRun:       true,
		}
		require.NoError(t, cfg.Validate())
	})
}
