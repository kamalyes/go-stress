/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-18 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-18 00:00:00
 * @FilePath: \go-stress\protocol\redis.go
 * @Description: Redis 协议客户端实现（命令压测：命令解析、禁用命令护栏、共享连接池、结果映射）
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package protocol

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/kamalyes/go-stress/internal/config"
	infraredis "github.com/kamalyes/go-stress/internal/infra/redis"
	goredis "github.com/redis/go-redis/v9"
)

const (
	// defaultRedisPingTimeout 建连探测超时
	defaultRedisPingTimeout = 5 * time.Second
)

// redisShared 同一份配置共享的 go-redis 客户端
//
// 每个 Worker 各持一个 RedisClient，但连接池是重资源；按配置实例引用计数共享，
// Worker 全部关闭后统一释放
type redisShared struct {
	client *goredis.Client
	refs   int
}

var (
	redisSharedMu      sync.Mutex
	redisSharedClients = map[*config.Config]*redisShared{}
)

// RedisClient Redis 协议客户端
type RedisClient struct {
	config *config.Config
	redis  *config.RedisConfig
	addr   string
	db     int
	dryRun bool

	// mu 保护连接状态与共享引用计数
	mu        sync.Mutex
	client    *goredis.Client
	connected bool
}

// NewRedisClient 创建 Redis 客户端
func NewRedisClient(cfg *config.Config) (Client, error) {
	if cfg == nil {
		return nil, fmt.Errorf("config cannot be nil")
	}
	if cfg.Redis == nil {
		return nil, fmt.Errorf("redis 配置不能为空")
	}
	if err := cfg.Redis.Validate(); err != nil {
		return nil, err
	}
	addr, err := config.ExpandEnv(cfg.Redis.Addr)
	if err != nil {
		return nil, fmt.Errorf("redis.addr 解析失败: %w", err)
	}
	return &RedisClient{
		config: cfg,
		redis:  cfg.Redis,
		addr:   addr,
		db:     cfg.Redis.DB,
		dryRun: cfg.Redis.DryRun,
	}, nil
}

// Connect 建立 Redis 连接（dry_run 模式不真正连接）
func (c *RedisClient) Connect(ctx context.Context) error {
	if c.dryRun {
		return nil
	}
	_, err := c.ensureClient(ctx)
	return err
}

// Send 执行一条 Redis 命令
//
// 请求 command 为整行命令（支持引号包裹），args 为追加参数（已渲染，保留参数内空格）；
// 结果写入响应体：字符串原样、数字/布尔转文本、数组/映射转 JSON、不存在的键返回空体
func (c *RedisClient) Send(ctx context.Context, req *Request) (*Response, error) {
	start := time.Now()
	if req == nil {
		req = &Request{}
	}

	args, err := c.resolveCommandArgs(req)
	if err != nil {
		return &Response{Duration: time.Since(start), Error: err}, err
	}
	command := strings.ToUpper(args[0])
	if infraredis.IsForbiddenCommand(command) {
		err = fmt.Errorf("禁止执行管理类 redis 命令 %s", command)
		return c.errorResponse(req, args, err, start), err
	}

	if c.dryRun {
		return c.successResponse(req, args, nil, start), nil
	}

	client, err := c.ensureClient(ctx)
	if err != nil {
		return c.errorResponse(req, args, err, start), err
	}

	rawArgs := make([]any, len(args))
	for i, arg := range args {
		rawArgs[i] = arg
	}
	value, err := client.Do(ctx, rawArgs...).Result()
	if err != nil && !errors.Is(err, goredis.Nil) {
		wrapped := fmt.Errorf("执行 Redis 命令 %s 失败: %w", command, err)
		return c.errorResponse(req, args, wrapped, start), wrapped
	}
	return c.successResponse(req, args, value, start), nil
}

// ensureClient 懒获取共享客户端（引用计数 +1）
func (c *RedisClient) ensureClient(ctx context.Context) (*goredis.Client, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.connected && c.client != nil {
		return c.client, nil
	}
	client, err := acquireRedisClient(ctx, c.config)
	if err != nil {
		return nil, err
	}
	c.client = client
	c.connected = true
	return client, nil
}

// Close 释放共享客户端（引用计数 -1，归零时关闭）
//
// 不置永久关闭标记：Worker 结束后客户端会归还池中复用，下次 Connect/Send 时重新获取
func (c *RedisClient) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if !c.connected {
		return nil
	}
	releaseRedisClient(c.config)
	c.client = nil
	c.connected = false
	return nil
}

// Type 返回协议类型
func (c *RedisClient) Type() ProtocolType {
	return ProtocolRedis
}

// resolveCommandArgs 解析并校验本次命令参数
func (c *RedisClient) resolveCommandArgs(req *Request) ([]string, error) {
	command := strings.TrimSpace(req.Command)
	if command == "" {
		return nil, fmt.Errorf("redis command 不能为空")
	}
	args, err := infraredis.SplitCommand(command)
	if err != nil {
		return nil, fmt.Errorf("解析 redis command 失败: %w", err)
	}
	for _, arg := range req.Args {
		args = append(args, arg)
	}
	if len(args) == 0 {
		return nil, fmt.Errorf("redis command 不能为空")
	}
	return args, nil
}

// successResponse 构造成功响应
func (c *RedisClient) successResponse(req *Request, args []string, value any, start time.Time) *Response {
	command := strings.ToUpper(args[0])
	return &Response{
		StatusCode: 200,
		Headers: map[string]string{
			"X-Redis-Command": command,
			"X-Redis-Type":    redisValueType(value),
		},
		Body:           []byte(stringifyRedisValue(value)),
		Duration:       time.Since(start),
		RequestURL:     c.requestURL(),
		RequestMethod:  command,
		RequestHeaders: req.Headers,
		RequestBody:    strings.Join(args, " "),
	}
}

// errorResponse 构造失败响应，保留命令信息便于排查
func (c *RedisClient) errorResponse(req *Request, args []string, err error, start time.Time) *Response {
	command := ""
	if len(args) > 0 {
		command = strings.ToUpper(args[0])
	}
	return &Response{
		StatusCode:     0,
		Headers:        map[string]string{"X-Redis-Command": command},
		Duration:       time.Since(start),
		Error:          err,
		RequestURL:     c.requestURL(),
		RequestMethod:  command,
		RequestHeaders: req.Headers,
		RequestBody:    strings.Join(args, " "),
	}
}

// requestURL 拼出不含凭据的连接标识
func (c *RedisClient) requestURL() string {
	return fmt.Sprintf("redis://%s/%d", c.addr, c.db)
}

// stringifyRedisValue 把 Redis 返回值转成响应体文本
func stringifyRedisValue(value any) string {
	switch v := value.(type) {
	case nil:
		return ""
	case string:
		return v
	case []byte:
		return string(v)
	case int64:
		return strconv.FormatInt(v, 10)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(v)
	default:
		raw, err := json.Marshal(v)
		if err != nil {
			return fmt.Sprint(v)
		}
		return string(raw)
	}
}

// redisValueType Redis 返回值类型名，放进响应头便于断言与排查
func redisValueType(value any) string {
	switch value.(type) {
	case nil:
		return "nil"
	case string, []byte:
		return "string"
	case int64, float64:
		return "number"
	case bool:
		return "bool"
	case []any:
		return "array"
	case map[string]string, map[string]any:
		return "map"
	default:
		return "string"
	}
}

// acquireRedisClient 获取（或创建）配置对应的共享客户端，引用计数 +1
func acquireRedisClient(ctx context.Context, cfg *config.Config) (*goredis.Client, error) {
	redisSharedMu.Lock()
	defer redisSharedMu.Unlock()
	if shared, ok := redisSharedClients[cfg]; ok {
		shared.refs++
		return shared.client, nil
	}
	client, err := newGoRedisClient(cfg)
	if err != nil {
		return nil, err
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = defaultRedisPingTimeout
	}
	pingCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	if err := client.Ping(pingCtx).Err(); err != nil {
		_ = client.Close()
		return nil, fmt.Errorf("连接 Redis 失败: %w", err)
	}
	redisSharedClients[cfg] = &redisShared{client: client, refs: 1}
	return client, nil
}

// releaseRedisClient 释放共享客户端，引用计数归零时关闭
func releaseRedisClient(cfg *config.Config) {
	redisSharedMu.Lock()
	defer redisSharedMu.Unlock()
	shared, ok := redisSharedClients[cfg]
	if !ok {
		return
	}
	shared.refs--
	if shared.refs <= 0 {
		_ = shared.client.Close()
		delete(redisSharedClients, cfg)
	}
}

// newGoRedisClient 按配置构造 go-redis 客户端
func newGoRedisClient(cfg *config.Config) (*goredis.Client, error) {
	rc := cfg.Redis
	addr, err := config.ExpandEnv(rc.Addr)
	if err != nil {
		return nil, fmt.Errorf("redis.addr 解析失败: %w", err)
	}
	username, err := config.ExpandEnv(rc.Username)
	if err != nil {
		return nil, fmt.Errorf("redis.username 解析失败: %w", err)
	}
	password, err := config.ExpandEnv(rc.Password)
	if err != nil {
		return nil, fmt.Errorf("redis.password 解析失败: %w", err)
	}

	options := &goredis.Options{
		Addr:       addr,
		Username:   username,
		Password:   password,
		DB:         rc.DB,
		ClientName: rc.ClientName,
	}
	if rc.TLS != nil && rc.TLS.Enabled {
		tlsCfg, err := buildTLSConfig(rc.TLS)
		if err != nil {
			return nil, err
		}
		options.TLSConfig = tlsCfg
	}
	if rc.PoolSize > 0 {
		options.PoolSize = rc.PoolSize
	}
	if rc.MinIdleConns > 0 {
		options.MinIdleConns = rc.MinIdleConns
	}
	if rc.DialTimeout > 0 {
		options.DialTimeout = rc.DialTimeout
	}
	if rc.ReadTimeout > 0 {
		options.ReadTimeout = rc.ReadTimeout
	}
	if rc.WriteTimeout > 0 {
		options.WriteTimeout = rc.WriteTimeout
	}
	if rc.MaxRetries > 0 {
		options.MaxRetries = rc.MaxRetries
	}
	return goredis.NewClient(options), nil
}
