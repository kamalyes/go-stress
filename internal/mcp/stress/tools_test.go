/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\internal\mcp\stress\tools_test.go
 * @Description: 测试 tools.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package stress

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/kamalyes/go-stress/internal/mcp/core"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// toolsRegistry 只注册 tools.go 中的工具
func toolsRegistry(t *testing.T) *core.Registry {
	t.Helper()
	registry := core.NewRegistry("test", t.TempDir(), "runs")
	registerTools(registry)
	return registry
}

// invokeTool 调用工具并返回原始结果与错误
func invokeTool(t *testing.T, registry *core.Registry, name string, args any) (any, error) {
	t.Helper()
	tool, ok := registry.Get(name)
	require.True(t, ok, "工具 %s 未注册", name)
	payload, err := json.Marshal(args)
	require.NoError(t, err)
	return tool.Call(context.Background(), payload)
}

// TestRegisterTools 全部工具注册且都可调用
func TestRegisterTools(t *testing.T) {
	registry := toolsRegistry(t)
	names := []string{
		"stress_config_schema", "stress_capabilities", "stress_examples", "stress_validate_config", "stress_run",
		"stress_parse_curl", "stress_har_analyze", "stress_har_build_config", "stress_normalize_config", "stress_plan",
		"stress_template_render", "stress_csv_inspect", "stress_import_jmeter", "stress_export_jmeter",
	}
	for _, name := range names {
		tool, ok := registry.Get(name)
		require.True(t, ok, name)
		assert.NotNil(t, tool.Call, name)
		assert.NotEmpty(t, tool.Description, name)
	}
	assert.Len(t, registry.Names(), len(names))
}

// TestConfigSchemaAndCapabilities 字段说明为文本；能力清单列出注册的断言类型与工具
func TestConfigSchemaAndCapabilities(t *testing.T) {
	registry := toolsRegistry(t)
	doc, err := invokeTool(t, registry, "stress_config_schema", map[string]any{})
	require.NoError(t, err)
	text, ok := doc.(string)
	require.True(t, ok)
	assert.Contains(t, text, configSchemaDoc)

	out, err := invokeTool(t, registry, "stress_capabilities", map[string]any{})
	require.NoError(t, err)
	caps := out.(map[string]any)
	assert.Equal(t, verifyTypeNames(), caps["verify_types"])
	assert.Contains(t, caps["tools"], "stress_run")
	assert.Contains(t, caps, "limitations")

	examples, err := invokeTool(t, registry, "stress_examples", map[string]any{})
	require.NoError(t, err)
	assert.Equal(t, configExamples, examples)
}

// TestValidateConfigTool 合法配置返回摘要；非法返回 ok=false；缺参数报错
func TestValidateConfigTool(t *testing.T) {
	registry := toolsRegistry(t)
	out, err := invokeTool(t, registry, "stress_validate_config", map[string]any{
		"config": "url: http://127.0.0.1:1/ping\nconcurrency: 2\nrequests: 3\n",
	})
	require.NoError(t, err)
	m := out.(map[string]any)
	assert.Equal(t, true, m["ok"])
	summary := m["summary"].(map[string]any)
	assert.EqualValues(t, 2, summary["concurrency"])

	out, err = invokeTool(t, registry, "stress_validate_config", map[string]any{"config": "{bad json"})
	require.NoError(t, err)
	assert.Equal(t, false, out.(map[string]any)["ok"])

	_, err = invokeTool(t, registry, "stress_validate_config", map[string]any{})
	assert.ErrorContains(t, err, "config 或 path 至少提供一个")
}

// TestParseCurlTool curl 转 YAML
func TestParseCurlTool(t *testing.T) {
	registry := toolsRegistry(t)
	out, err := invokeTool(t, registry, "stress_parse_curl", map[string]any{
		"curl": `curl -X POST http://127.0.0.1:1/api -H 'Content-Type: application/json' -d '{"a":1}'`,
	})
	require.NoError(t, err)
	m := out.(map[string]any)
	assert.Contains(t, m["yaml"], "127.0.0.1:1")
	assert.NotNil(t, m["summary"])

	_, err = invokeTool(t, registry, "stress_parse_curl", map[string]any{})
	assert.ErrorContains(t, err, "curl 或 path 至少提供一个")
}

// TestNormalizeConfigTool 输出 YAML、JSON 与摘要；从文件读取
func TestNormalizeConfigTool(t *testing.T) {
	registry := toolsRegistry(t)
	path := filepath.Join(registry.WorkDir(), "case.yaml")
	require.NoError(t, os.WriteFile(path, []byte("url: http://127.0.0.1:1/x\nconcurrency: 1\n"), 0o644))

	out, err := invokeTool(t, registry, "stress_normalize_config", map[string]any{"path": "case.yaml"})
	require.NoError(t, err)
	m := out.(map[string]any)
	assert.Contains(t, m["yaml"], "127.0.0.1:1")
	assert.True(t, json.Valid([]byte(m["json"].(string))))

	_, err = invokeTool(t, registry, "stress_normalize_config", map[string]any{"config": "{bad"})
	assert.Error(t, err)
}

// TestTemplateRenderAndCSVInspectTools 模板渲染与 CSV 预览走对应实现
func TestTemplateRenderAndCSVInspectTools(t *testing.T) {
	registry := toolsRegistry(t)
	out, err := invokeTool(t, registry, "stress_template_render", map[string]any{
		"template": "hi {{.name}}", "variables": map[string]any{"name": "go"},
	})
	require.NoError(t, err)
	assert.Contains(t, fmt.Sprint(out), "hi go")

	out, err = invokeTool(t, registry, "stress_csv_inspect", map[string]any{"content": "u,p\na,1\nb,2\n"})
	require.NoError(t, err)
	assert.Contains(t, fmt.Sprint(out), "u")

	_, err = invokeTool(t, registry, "stress_csv_inspect", map[string]any{})
	assert.ErrorContains(t, err, "csv 或 path 至少提供一个")
}

// TestToolsRejectBadJSON 参数 JSON 非法时统一报解析失败
func TestToolsRejectBadJSON(t *testing.T) {
	registry := toolsRegistry(t)
	for _, name := range []string{"stress_validate_config", "stress_run", "stress_parse_curl", "stress_har_analyze",
		"stress_har_build_config", "stress_normalize_config", "stress_plan", "stress_template_render",
		"stress_csv_inspect", "stress_import_jmeter", "stress_export_jmeter"} {
		tool, ok := registry.Get(name)
		require.True(t, ok)
		_, err := tool.Call(context.Background(), json.RawMessage(`{`))
		assert.ErrorContains(t, err, "参数解析失败", name)
	}
}

// TestRunToolGuards 并发、请求数、时长超过试跑上限直接拒绝
func TestRunToolGuards(t *testing.T) {
	registry := toolsRegistry(t)
	cases := []struct {
		name string
		args map[string]any
		want string
	}{
		{"并发超限", map[string]any{"concurrency": maxRunConcurrency + 1}, "并发数 1001 超过试跑上限 1000"},
		{"请求数超限", map[string]any{"requests": maxRunRequests + 1}, "请求数 2000001 超过试跑上限 2000000"},
		{"时长非法", map[string]any{"duration": "abc"}, `duration 解析失败: time: invalid duration "abc"`},
		{"时长超限", map[string]any{"duration": "6m"}, "时长 6m0s 超过试跑上限 5m0s"},
		{"缺配置", map[string]any{"concurrency": maxRunConcurrency, "duration": " 5m "}, "config 或 path 至少提供一个"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := runTool(registry, context.Background(), mustJSON(t, tc.args))
			assert.EqualError(t, err, tc.want)
		})
	}
}

// TestRunToolInvalidConfig 配置解析失败返回 ok=false 与诊断
func TestRunToolInvalidConfig(t *testing.T) {
	out, err := runTool(toolsRegistry(t), context.Background(), mustJSON(t, map[string]any{"config": "{bad", "format": "json"}))
	require.NoError(t, err)
	m := out.(map[string]any)
	assert.Equal(t, false, m["ok"])
	assert.NotEmpty(t, m["error"])
	assert.NotNil(t, m["diagnosis"])
}

// TestRunToolLocalServer 对本地服务试跑：返回摘要、忽略 outputs、失败请求附诊断
func TestRunToolLocalServer(t *testing.T) {
	var hits atomic.Int64
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if strings.HasSuffix(r.URL.Path, "/fail") {
			w.WriteHeader(http.StatusInternalServerError)
			return
		}
		_, _ = w.Write([]byte(`{"ok":true}`))
	}))
	defer server.Close()

	registry := toolsRegistry(t)
	out, err := runTool(registry, context.Background(), mustJSON(t, map[string]any{
		"config":      fmt.Sprintf("url: %s/ok\noutputs:\n  - type: stdout\n", server.URL),
		"concurrency": 1,
		"requests":    2,
	}))
	require.NoError(t, err)
	m := out.(map[string]any)
	require.NotContains(t, m, "error", "%v", m)
	assert.Equal(t, uint64(2), m["total_requests"])
	assert.Equal(t, uint64(0), m["failed_requests"])
	assert.Equal(t, "试跑已忽略 notify 与 outputs，避免产生外部副作用", m["note"])
	assert.NotContains(t, m, "diagnosis")
	assert.Contains(t, m, "threshold_failed")

	out, err = runTool(registry, context.Background(), mustJSON(t, map[string]any{
		"config":      fmt.Sprintf("url: %s/fail\n", server.URL),
		"concurrency": 1,
		"requests":    1,
	}))
	require.NoError(t, err)
	m = out.(map[string]any)
	assert.Equal(t, uint64(1), m["failed_requests"])
	assert.NotContains(t, m, "note")
	assert.NotNil(t, m["diagnosis"], "有失败请求附诊断")
	assert.GreaterOrEqual(t, hits.Load(), int64(3))
}

func mustJSON(t *testing.T, v any) json.RawMessage {
	t.Helper()
	data, err := json.Marshal(v)
	require.NoError(t, err)
	return data
}
