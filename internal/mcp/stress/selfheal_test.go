/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\mcp\stress\selfheal_test.go
 * @Description: 试跑失败自愈测试：错误归类、变量补丁、依赖重排与不可自动修复场景
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package stress

import (
	"errors"
	"net"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const healSampleConfig = `host: https://api.example.com
concurrency: 1
requests: 1
apis:
  - name: orders
    path: /api/orders
    method: GET
    depends_on: [login]
    headers:
      Authorization: "Bearer {{.token}}"
  - name: login
    path: /api/login
    method: POST
`

func TestDiagnoseClassifiesErrors(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want string
	}{
		{name: "变量未定义", err: errors.New(`变量 "token" 未定义`), want: HealVariableUndefined},
		{name: "脚本异常", err: errors.New("goja runtime error: script failed"), want: HealScriptError},
		{name: "目标不可达", err: errors.New("dial tcp 127.0.0.1:8080: connection refused"), want: HealTargetUnreachable},
		{name: "依赖顺序", err: errors.New("循环依赖: login -> orders"), want: HealDependencyOrder},
		{name: "断言不匹配", err: errors.New("断言 JSONPATH $.code 期望 0 实际 500"), want: HealAssertionMismatch},
		{name: "未知错误", err: errors.New("something odd happened"), want: HealUnknown},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			diagnosis := DiagnoseRunFailure(healSampleConfig, "yaml", tc.err, nil)
			require.NotNil(t, diagnosis)
			assert.Equal(t, tc.want, diagnosis.Category)
			assert.NotEmpty(t, diagnosis.Summary)
			assert.Equal(t, healSampleConfig, diagnosis.SnapshotConfig)
			assert.NotEmpty(t, diagnosis.Evidence)
		})
	}
}

func TestDiagnoseVariableUndefinedBuildsPatch(t *testing.T) {
	diagnosis := DiagnoseRunFailure(healSampleConfig, "yaml", errors.New(`变量 "token" 未定义`), nil)
	require.Equal(t, HealVariableUndefined, diagnosis.Category)
	assert.True(t, diagnosis.AutoFixable)
	require.NotEmpty(t, diagnosis.Patches)
	assert.Equal(t, "variables.token", diagnosis.Patches[0].Field)
	assert.Contains(t, diagnosis.PatchedConfig, "token:")
	assert.NotEmpty(t, diagnosis.Diff)
	assert.Contains(t, diagnosis.Diff, "+++ 修复后配置")
}

func TestDiagnoseDependencyOrderReordersAPIs(t *testing.T) {
	diagnosis := DiagnoseRunFailure(healSampleConfig, "yaml", errors.New("depends_on 依赖顺序不满足"), nil)
	require.Equal(t, HealDependencyOrder, diagnosis.Category)
	assert.True(t, diagnosis.AutoFixable)
	require.NotEmpty(t, diagnosis.Patches)
	assert.Equal(t, "apis", diagnosis.Patches[0].Field)
	assert.Contains(t, diagnosis.Patches[0].Before, "orders, login")
	assert.Contains(t, diagnosis.Patches[0].After, "login, orders")
	assert.Contains(t, diagnosis.PatchedConfig, "name: login")
}

func TestDiagnoseFailureSummaryClassifies(t *testing.T) {
	summary := map[string]any{
		"failed_requests": uint64(3),
		"errors":          map[string]uint64{"断言失败: STATUS_CODE 期望 200 实际 500": 3},
	}
	diagnosis := DiagnoseRunFailure(healSampleConfig, "yaml", nil, summary)
	require.NotNil(t, diagnosis)
	assert.Equal(t, HealAssertionMismatch, diagnosis.Category)
	assert.False(t, diagnosis.AutoFixable)
	assert.Empty(t, diagnosis.PatchedConfig)
}

func TestDiagnoseThresholdFailed(t *testing.T) {
	diagnosis := DiagnoseRunFailure(healSampleConfig, "yaml", nil, map[string]any{
		"failed_requests":  uint64(0),
		"goal_met":         false,
		"threshold_failed": true,
	})
	assert.Equal(t, HealThresholdFailed, diagnosis.Category)
}

func TestBuildHealDiffOnlyCoversChangedLines(t *testing.T) {
	diff := buildHealDiff("a\nb\nc\n", "a\nB\nc\n")
	assert.Contains(t, diff, "-b")
	assert.Contains(t, diff, "+B")
	assert.NotContains(t, diff, "-a")
	assert.NotContains(t, diff, "+c")
	assert.Empty(t, buildHealDiff("same\n", "same\n"))
}

func TestResourceToolsSearchAndRead(t *testing.T) {
	registry := newClusterRegistry()

	searchOut := callTool(t, registry, "stress_resource_search", map[string]any{
		"query": "登录 token 依赖链 模板", "top_k": 2,
	})
	require.NotNil(t, searchOut)
	hits, ok := searchOut["hits"].([]map[string]any)
	require.True(t, ok, "检索结果应包含 hits")
	require.NotEmpty(t, hits)
	assert.Equal(t, "templates/login-chain.yaml", hits[0]["id"])

	readOut := callTool(t, registry, "stress_resource_read", map[string]any{"id": "templates/login-chain.yaml"})
	require.NotNil(t, readOut)
	assert.Equal(t, true, readOut["ok"])
	assert.Contains(t, readOut["content"], "depends_on")

	missingOut := callTool(t, registry, "stress_resource_read", map[string]any{"id": "nope"})
	assert.Equal(t, false, missingOut["ok"])
}

// closedLocalURL 本机刚关闭的端口，连接立即被拒，不访问外网
func closedLocalURL(t *testing.T) string {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	addr := ln.Addr().String()
	require.NoError(t, ln.Close())
	return "http://" + addr
}

func TestRunToolFailureReturnsDiagnosis(t *testing.T) {
	registry := newClusterRegistry()
	out := callTool(t, registry, "stress_run", map[string]any{
		"config":      "host: " + closedLocalURL(t) + "\napis:\n  - name: login\n    path: /login\n    headers:\n      Authorization: \"Bearer {{.missing_token}}\"\n",
		"concurrency": 1,
		"requests":    1,
	})
	require.NotNil(t, out)
	diagnosis, ok := out["diagnosis"].(*HealDiagnosis)
	require.True(t, ok, "失败结果必须带诊断")
	assert.NotEmpty(t, diagnosis.Category)
	assert.NotEmpty(t, diagnosis.SnapshotConfig)
}
