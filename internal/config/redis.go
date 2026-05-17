/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-18 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-18 00:00:00
 * @FilePath: \go-stress\config\redis.go
 * @Description: Redis 协议配置（命令压测）：连接、连接池与安全护栏
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"fmt"
	"strings"
	"time"
)

// RedisConfig Redis 协议（命令压测）配置
//
// 协议定位：把每条请求渲染后的 command / args 作为一条 Redis 命令执行，
// 与 HTTP/gRPC/Kafka 共用并发、阶段限流、CSV 参数化、断言与报告能力
type RedisConfig struct {
	Addr       string     `json:"addr" yaml:"addr"`                                   // host:port，支持 ${ENV}
	Username   string     `json:"username,omitempty" yaml:"username,omitempty"`       // ACL 用户名（可选）
	Password   string     `json:"password,omitempty" yaml:"password,omitempty"`       // 密码，支持 ${ENV}
	DB         int        `json:"db,omitempty" yaml:"db,omitempty"`                   // 库序号
	ClientName string     `json:"client_name,omitempty" yaml:"client_name,omitempty"` // 客户端名称
	TLS        *TLSConfig `json:"tls,omitempty" yaml:"tls,omitempty"`                 // TLS 连接配置

	PoolSize     int           `json:"pool_size,omitempty" yaml:"pool_size,omitempty"`           // 连接池上限，0 取客户端默认值
	MinIdleConns int           `json:"min_idle_conns,omitempty" yaml:"min_idle_conns,omitempty"` // 最小空闲连接
	DialTimeout  time.Duration `json:"dial_timeout,omitempty" yaml:"dial_timeout,omitempty"`     // 建连超时
	ReadTimeout  time.Duration `json:"read_timeout,omitempty" yaml:"read_timeout,omitempty"`     // 读超时
	WriteTimeout time.Duration `json:"write_timeout,omitempty" yaml:"write_timeout,omitempty"`   // 写超时
	MaxRetries   int           `json:"max_retries,omitempty" yaml:"max_retries,omitempty"`       // 失败重试次数，0 取客户端默认值

	// DryRun 只解析命令与禁用命令校验，不真正连接与执行
	DryRun bool `json:"dry_run,omitempty" yaml:"dry_run,omitempty"`
}

// Validate 校验 Redis 协议配置
func (c *RedisConfig) Validate() error {
	if c == nil {
		return fmt.Errorf("redis 配置不能为空")
	}
	if strings.TrimSpace(c.Addr) == "" {
		return fmt.Errorf("redis.addr 不能为空")
	}
	if c.DB < 0 {
		return fmt.Errorf("redis.db 不能为负数: %d", c.DB)
	}
	if c.PoolSize < 0 {
		return fmt.Errorf("redis.pool_size 不能为负数: %d", c.PoolSize)
	}
	if c.MinIdleConns < 0 {
		return fmt.Errorf("redis.min_idle_conns 不能为负数: %d", c.MinIdleConns)
	}
	if c.DialTimeout < 0 {
		return fmt.Errorf("redis.dial_timeout 不能为负数: %v", c.DialTimeout)
	}
	if c.ReadTimeout < 0 {
		return fmt.Errorf("redis.read_timeout 不能为负数: %v", c.ReadTimeout)
	}
	if c.WriteTimeout < 0 {
		return fmt.Errorf("redis.write_timeout 不能为负数: %v", c.WriteTimeout)
	}
	if c.MaxRetries < 0 {
		return fmt.Errorf("redis.max_retries 不能为负数: %d", c.MaxRetries)
	}
	return nil
}
