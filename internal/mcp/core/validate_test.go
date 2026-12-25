/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-12-25 10:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-12-25 10:00:00
 * @FilePath: \go-stress\internal\mcp\core\validate_test.go
 * @Description: 工具参数统一校验测试：别名归一、未知键拦截、必填提示与注册封装
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package core

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestNormalizeArgsRemapsAliases(t *testing.T) {
	schema := Object(map[string]any{
		"id": WithAliases(Prop("string", "工作流 ID"), "name", "workflow_id"),
	}, "id")

	// name 别名归一到 id
	out, err := NormalizeArgs(schema, json.RawMessage(`{"name":"login_chain"}`))
	require.NoError(t, err)
	var parsed map[string]string
	require.NoError(t, json.Unmarshal(out, &parsed))
	assert.Equal(t, "login_chain", parsed["id"])
	_, hasName := parsed["name"]
	assert.False(t, hasName, "别名键不能透传给业务逻辑")

	// 大小写变体也能归一
	out, err = NormalizeArgs(schema, json.RawMessage(`{"Name":"login_chain"}`))
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(out, &parsed))
	assert.Equal(t, "login_chain", parsed["id"])

	// 规范键已传时优先保留规范键
	out, err = NormalizeArgs(schema, json.RawMessage(`{"id":"canonical","name":"alias"}`))
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(out, &parsed))
	assert.Equal(t, "canonical", parsed["id"])

	// 即使没显式声明别名，id 主键默认也接受 name
	plain := Object(map[string]any{"id": Prop("string", "ID")}, "id")
	out, err = NormalizeArgs(plain, json.RawMessage(`{"name":"x"}`))
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(out, &parsed))
	assert.Equal(t, "x", parsed["id"])

	// 仅用 name 的工具（没有 id 属性）不受影响
	onlyName := Object(map[string]any{"name": Prop("string", "名称")}, "name")
	out, err = NormalizeArgs(onlyName, json.RawMessage(`{"name":"demo"}`))
	require.NoError(t, err)
	require.NoError(t, json.Unmarshal(out, &parsed))
	assert.Equal(t, "demo", parsed["name"])
}

func TestNormalizeArgsRejectsUnknownWithSuggestion(t *testing.T) {
	schema := Object(map[string]any{
		"id": WithAliases(Prop("string", "Runbook ID"), "name", "runbook_id"),
	}, "id")

	_, err := NormalizeArgs(schema, json.RawMessage(`{"runbookId":"cluster_load_loop"}`))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "未知参数")
	assert.Contains(t, err.Error(), "runbookId")
	assert.Contains(t, err.Error(), "是否想传 id")
	assert.Contains(t, err.Error(), "允许的参数：id（别名")

	// 完全无关的参数也要报清楚合法参数清单
	_, err = NormalizeArgs(schema, json.RawMessage(`{"foo":"bar"}`))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "未知参数 \"foo\"")
	assert.Contains(t, err.Error(), "允许的参数")
}

func TestNormalizeArgsMissingRequired(t *testing.T) {
	schema := Object(map[string]any{
		"id": WithAliases(Prop("string", "工作流 ID"), "name"),
	}, "id")

	_, err := NormalizeArgs(schema, json.RawMessage(`{}`))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "缺少必填参数 id（别名：name）")
	assert.Contains(t, err.Error(), "已收到参数：无")

	// 空串等同未填
	_, err = NormalizeArgs(schema, json.RawMessage(`{"id":""}`))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "缺少必填参数")
	assert.Contains(t, err.Error(), "已收到参数：id")

	// 无参调用（空串 / null）按空对象处理
	_, err = NormalizeArgs(schema, nil)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "缺少必填参数")

	// 非 JSON 对象给出可操作的提示
	_, err = NormalizeArgs(schema, json.RawMessage(`[]`))
	require.Error(t, err)
	assert.Contains(t, err.Error(), "参数解析失败")
}

// 注册表统一包校验：业务工具直接收到归一后的参数，未知参数在进业务前就被拦下
func TestRegistryWrapsArgsValidation(t *testing.T) {
	registry := NewRegistry("test", "", "")
	var received string
	called := false
	registry.Add(&Tool{
		Name: "demo_get",
		InputSchema: Object(map[string]any{
			"id": WithAliases(Prop("string", "ID"), "name", "demo_id"),
		}, "id"),
		Call: func(_ context.Context, args json.RawMessage) (any, error) {
			called = true
			var in struct {
				ID string `json:"id"`
			}
			if err := json.Unmarshal(args, &in); err != nil {
				return nil, err
			}
			received = in.ID
			return map[string]any{"ok": true}, nil
		},
	})

	tool, ok := registry.Get("demo_get")
	require.True(t, ok)

	_, err := tool.Call(context.Background(), json.RawMessage(`{"name":"abc"}`))
	require.NoError(t, err)
	assert.True(t, called)
	assert.Equal(t, "abc", received, "别名应在进入业务前归一为 id")

	called = false
	_, err = tool.Call(context.Background(), json.RawMessage(`{"foo":"bar"}`))
	require.Error(t, err)
	assert.False(t, called, "未知参数不应进入业务逻辑")
	assert.Contains(t, err.Error(), "未知参数")
}
