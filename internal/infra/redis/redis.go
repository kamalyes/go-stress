/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\infra\redis\redis.go
 * @Description: Redis 命令台：把一条命令原样发给外部 Redis，回显结果与耗时
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package redis

import (
	"context"
	"crypto/tls"
	"fmt"
	"strings"
	"time"

	"github.com/kamalyes/go-stress/internal/config"
	goredis "github.com/redis/go-redis/v9"
)

// commandTimeout 单条命令的上限
const commandTimeout = 5 * time.Second

// RedisForbiddenCommands 禁止执行的管理类命令
//
// FLUSHALL / FLUSHDB 这类命令一旦笔误就会清空被测缓存，处理器与 Redis 协议压测统一拦截
var RedisForbiddenCommands = map[string]struct{}{
	"FLUSHALL": {}, "FLUSHDB": {}, "SHUTDOWN": {}, "DEBUG": {},
	"SLAVEOF": {}, "REPLICAOF": {}, "CONFIG": {}, "MODULE": {},
	"SCRIPT": {}, "MIGRATE": {}, "SAVE": {}, "BGSAVE": {},
}

// IsForbiddenCommand 判断命令是否属于禁用管理类命令（大小写不敏感）
func IsForbiddenCommand(command string) bool {
	_, forbidden := RedisForbiddenCommands[strings.ToUpper(strings.TrimSpace(command))]
	return forbidden
}

// SplitCommand 拆分命令：支持 '单引号'、"双引号" 与反斜杠转义
func SplitCommand(input string) ([]string, error) {
	return splitCommand(input)
}

// Result 命令执行结果
type Result struct {
	Command string `json:"command"`
	// Type string / array / number / nil
	Type      string  `json:"type"`
	Value     any     `json:"value"`
	ElapsedMs float64 `json:"elapsed_ms"`
}

// Exec 执行一条 Redis 命令（支持引号包裹的参数）
func Exec(ctx context.Context, conn config.ConnConfig, command string) (Result, error) {
	if strings.ToLower(strings.TrimSpace(conn.Type)) != string(config.ProcessorTypeRedis) {
		return Result{}, fmt.Errorf("连接不是 Redis 类型")
	}
	args, err := splitCommand(command)
	if err != nil {
		return Result{}, err
	}
	if len(args) == 0 {
		return Result{}, fmt.Errorf("命令不能为空")
	}

	addr, err := config.ExpandEnv(conn.Addr)
	if err != nil {
		return Result{}, fmt.Errorf("addr 解析失败: %w", err)
	}
	password, err := config.ExpandEnv(conn.Password)
	if err != nil {
		return Result{}, fmt.Errorf("密码解析失败: %w", err)
	}
	options := &goredis.Options{Addr: addr, Username: conn.Username, Password: password, DB: conn.DB}
	if conn.TLS {
		options.TLSConfig = &tls.Config{MinVersion: tls.VersionTLS12}
	}
	client := goredis.NewClient(options)
	defer client.Close()

	ctx, cancel := context.WithTimeout(ctx, commandTimeout)
	defer cancel()

	start := time.Now()
	commandArgs := make([]any, len(args))
	for index, arg := range args {
		commandArgs[index] = arg
	}
	value, err := client.Do(ctx, commandArgs...).Result()
	elapsed := float64(time.Since(start).Microseconds()) / 1000
	if err != nil && err != goredis.Nil {
		return Result{Command: command, ElapsedMs: elapsed}, err
	}

	result := Result{Command: command, Value: value, ElapsedMs: elapsed, Type: "string"}
	switch value.(type) {
	case nil:
		result.Type = "nil"
	case []any:
		result.Type = "array"
	case map[string]string, map[string]any:
		result.Type = "map"
	case int64, float64:
		result.Type = "number"
	case bool:
		result.Type = "bool"
	}
	return result, nil
}

// splitCommand 拆分命令：支持 '单引号'、"双引号" 与反斜杠转义
func splitCommand(input string) ([]string, error) {
	var (
		args    []string
		buffer  strings.Builder
		quote   rune
		escaped bool
	)
	flush := func() {
		if buffer.Len() > 0 {
			args = append(args, buffer.String())
			buffer.Reset()
		}
	}
	for _, char := range strings.TrimSpace(input) {
		if escaped {
			buffer.WriteRune(char)
			escaped = false
			continue
		}
		switch {
		case char == '\\':
			escaped = true
		case quote != 0:
			if char == quote {
				quote = 0
				flush()
			} else {
				buffer.WriteRune(char)
			}
		case char == '\'' || char == '"':
			quote = char
		case char == ' ' || char == '\t' || char == '\n':
			flush()
		default:
			buffer.WriteRune(char)
		}
	}
	if quote != 0 {
		return nil, fmt.Errorf("引号没有闭合")
	}
	flush()
	return args, nil
}
