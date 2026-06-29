/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 11:20:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 11:20:00
 * @FilePath: \go-stress\executor\processor_test.go
 * @Description: 前后置处理器执行器测试（连接不可达、结果归一化、变量注入）
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package executor

import (
	"context"
	"testing"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newProcessorTestConfig 构造一份指向不可达端口的处理器配置
//
// 端口 1 必然被拒绝（不是被防火墙挂起），因此这些用例既快又不需要真实服务
func newProcessorTestConfig(pre config.ProcessorConfig) *config.Config {
	cfg := config.DefaultConfig()
	cfg.URL = "http://localhost:3000"
	cfg.Connections = map[string]config.ConnConfig{
		"cache": {Type: "redis", Addr: "127.0.0.1:1"},
	}
	pre.Connection = "cache"
	if pre.Type == "" {
		pre.Type = config.ProcessorTypeRedis
	}
	if pre.Command == "" {
		pre.Command = "GET"
	}
	pre.Timeout = 500 * time.Millisecond
	cfg.PreProcessors = []config.ProcessorConfig{pre}
	return cfg
}

func TestProcessorRunnerStopPolicy(t *testing.T) {
	cfg := newProcessorTestConfig(config.ProcessorConfig{Name: "取缓存", OnError: config.ProcessorErrorStop})
	runner := NewProcessorRunner(cfg, logger.NewEmptyLogger())
	defer runner.Close()

	err := runner.Run(context.Background(), config.ProcessorPhasePre, nil,
		map[string]string{}, NewVariableReplacer(cfg.VarResolver, map[string]string{}, logger.NewEmptyLogger()))
	require.Error(t, err, "stop 策略下连接失败必须上抛，用于终止本次请求")
	assert.Contains(t, err.Error(), "取缓存")
}

func TestProcessorRunnerContinuePolicy(t *testing.T) {
	cfg := newProcessorTestConfig(config.ProcessorConfig{Name: "取缓存", OnError: config.ProcessorErrorContinue})
	runner := NewProcessorRunner(cfg, logger.NewEmptyLogger())
	defer runner.Close()

	err := runner.Run(context.Background(), config.ProcessorPhasePre, nil,
		map[string]string{}, NewVariableReplacer(cfg.VarResolver, map[string]string{}, logger.NewEmptyLogger()))
	assert.NoError(t, err, "continue 策略下处理器失败不能影响发压")
}

func TestProcessorRunnerDisabled(t *testing.T) {
	cfg := config.DefaultConfig()
	runner := NewProcessorRunner(cfg, logger.NewEmptyLogger())
	assert.False(t, runner.Enabled())
	assert.False(t, runner.HasPhase(config.ProcessorPhasePre))
	assert.False(t, runner.HasPhase(config.ProcessorPhasePost))

	vars := map[string]string{"keep": "1"}
	require.NoError(t, runner.Run(context.Background(), config.ProcessorPhasePre, nil, vars,
		NewVariableReplacer(nil, vars, nil)))
	assert.Equal(t, "1", vars["keep"], "无处理器时变量表不应被改动")
}

// TestProcessorsForMergesScopes 顶层处理器先于 API 级处理器执行
func TestProcessorsForMergesScopes(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.Connections = map[string]config.ConnConfig{"cache": {Type: "redis", Addr: "127.0.0.1:1"}}
	cfg.PreProcessors = []config.ProcessorConfig{{Name: "global", Type: config.ProcessorTypeRedis, Connection: "cache", Command: "GET"}}
	cfg.APIs = []config.APIConfig{{
		Name:           "main",
		URL:            "http://localhost:3000",
		PreProcessors:  []config.ProcessorConfig{{Name: "api", Type: config.ProcessorTypeRedis, Connection: "cache", Command: "GET"}},
		PostProcessors: []config.ProcessorConfig{},
	}}
	runner := NewProcessorRunner(cfg, logger.NewEmptyLogger())

	merged := runner.processorsFor(config.ProcessorPhasePre, &cfg.APIs[0])
	require.Len(t, merged, 2)
	assert.Equal(t, "global", merged[0].Name)
	assert.Equal(t, "api", merged[1].Name)

	assert.Empty(t, runner.processorsFor(config.ProcessorPhasePost, &cfg.APIs[0]))
	assert.True(t, runner.HasPhase(config.ProcessorPhasePre))
	assert.False(t, runner.HasPhase(config.ProcessorPhasePost))
}

func TestSeedResponse(t *testing.T) {
	cfg := config.DefaultConfig()
	// 模板里引用了 response_body，才会注入整段响应体
	cfg.PostProcessors = []config.ProcessorConfig{{
		Name:       "回写",
		Type:       config.ProcessorTypeRedis,
		Connection: "cache",
		Command:    "SET",
		Args:       []string{"last", "{{.response_body}}"},
	}}
	runner := NewProcessorRunner(cfg, logger.NewEmptyLogger())

	vars := map[string]string{"id": "42"}
	restore := runner.SeedResponse(vars, &Response{StatusCode: 201, Body: []byte(`{"ok":true}`)})
	assert.Equal(t, `{"ok":true}`, vars[ProcessorVarResponseBody])
	assert.Equal(t, "201", vars[ProcessorVarResponseStatus])

	restore()
	assert.NotContains(t, vars, ProcessorVarResponseBody, "还原后大响应体不能继续挂在变量表上")
	assert.NotContains(t, vars, ProcessorVarResponseStatus)
	assert.Equal(t, "42", vars["id"])
}

// TestSeedResponseSkipsBodyWhenUnused 模板没引用 response_body 时不做整串拷贝
func TestSeedResponseSkipsBodyWhenUnused(t *testing.T) {
	cfg := config.DefaultConfig()
	cfg.PostProcessors = []config.ProcessorConfig{{
		Name:       "计数",
		Type:       config.ProcessorTypeRedis,
		Connection: "cache",
		Command:    "INCR",
		Args:       []string{"hits"},
	}}
	runner := NewProcessorRunner(cfg, logger.NewEmptyLogger())
	require.False(t, runner.injectBody)

	vars := map[string]string{}
	restore := runner.SeedResponse(vars, &Response{StatusCode: 201, Body: []byte(`{"ok":true}`)})
	assert.NotContains(t, vars, ProcessorVarResponseBody)
	assert.Equal(t, "201", vars[ProcessorVarResponseStatus])
	restore()
	assert.Empty(t, vars)
}

func TestNormalizeSQLDSN(t *testing.T) {
	assert.Equal(t,
		"root:pwd@tcp(127.0.0.1:3306)/shop?charset=utf8mb4",
		config.NormalizeSQLDSN("mysql", "mysql://root:pwd@127.0.0.1:3306/shop?charset=utf8mb4"))

	// 原生 DSN 与 postgres URL 原样透传
	native := "root:pwd@tcp(127.0.0.1:3306)/shop"
	assert.Equal(t, native, config.NormalizeSQLDSN("mysql", native))
	pg := "postgres://user:pass@127.0.0.1:5432/shop?sslmode=disable"
	assert.Equal(t, pg, config.NormalizeSQLDSN("postgres", pg))
}

func TestSQLResultString(t *testing.T) {
	// 单行单列取标量：拼进 URL 时不该带 JSON 引号
	assert.Equal(t, "7", sqlResultString([]map[string]any{{"id": int64(7)}}))
	// 单行多列取对象
	assert.JSONEq(t, `{"id":1,"name":"a"}`,
		sqlResultString([]map[string]any{{"id": 1, "name": "a"}}))
	// 多行取数组
	assert.JSONEq(t, `[{"id":1},{"id":2}]`,
		sqlResultString([]map[string]any{{"id": 1}, {"id": 2}}))
}

func TestStringifyValue(t *testing.T) {
	assert.Equal(t, "", stringifyValue(nil))
	assert.Equal(t, "abc", stringifyValue([]byte("abc")))
	assert.Equal(t, "1.5", stringifyValue(1.5))
	assert.JSONEq(t, `["x","y"]`, stringifyValue([]any{"x", "y"}))
	// 时间统一按 RFC3339 输出：期望值必须与下面构造的日期一致
	assert.Equal(t, "2026-11-17T10:00:00Z",
		stringifyValue(time.Date(2026, 11, 17, 10, 0, 0, 0, time.UTC)))
}
