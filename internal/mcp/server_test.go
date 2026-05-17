/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 21:50:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 21:50:00
 * @FilePath: \go-stress\mcp\server_test.go
 * @Description: MCP HTTP 传输与工具测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package mcp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/kamalyes/go-logger"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	server := NewServer(logger.NewEmptyLogger(), "test")
	ts := httptest.NewServer(server.Handler())
	t.Cleanup(ts.Close)
	return ts
}

// rpc 发一条 JSON-RPC 请求并解出响应
func rpc(t *testing.T, ts *httptest.Server, id int, method string, params any) map[string]any {
	t.Helper()

	payload, err := json.Marshal(map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"method":  method,
		"params":  params,
	})
	require.NoError(t, err)

	resp, err := http.Post(ts.URL, "application/json", bytes.NewReader(payload))
	require.NoError(t, err)
	defer resp.Body.Close()
	require.Equal(t, http.StatusOK, resp.StatusCode)

	var out map[string]any
	require.NoError(t, json.NewDecoder(resp.Body).Decode(&out))
	return out
}

// callTool 调用工具并返回文本结果
func callTool(t *testing.T, ts *httptest.Server, name string, args any) (string, bool) {
	t.Helper()

	out := rpc(t, ts, 2, "tools/call", map[string]any{"name": name, "arguments": args})
	require.Nil(t, out["error"], "tools/call 不应返回协议错误: %v", out["error"])

	result, ok := out["result"].(map[string]any)
	require.True(t, ok, "result 应为对象")
	content, ok := result["content"].([]any)
	require.True(t, ok)
	require.NotEmpty(t, content)

	first := content[0].(map[string]any)
	text, ok := first["text"].(string)
	require.True(t, ok)
	isError, _ := result["isError"].(bool)
	return text, isError
}

func TestInitializeAndListTools(t *testing.T) {
	ts := newTestServer(t)

	init := rpc(t, ts, 1, "initialize", map[string]any{
		"protocolVersion": "2025-03-26",
		"clientInfo":      map[string]any{"name": "test", "version": "0"},
	})
	result := init["result"].(map[string]any)
	assert.Equal(t, "2025-03-26", result["protocolVersion"])
	serverInfo := result["serverInfo"].(map[string]any)
	assert.Equal(t, "go-stress", serverInfo["name"])

	list := rpc(t, ts, 3, "tools/list", map[string]any{})
	tools := list["result"].(map[string]any)["tools"].([]any)
	require.GreaterOrEqual(t, len(tools), 30)

	names := make([]string, 0, len(tools))
	for _, item := range tools {
		names = append(names, item.(map[string]any)["name"].(string))
	}
	for _, want := range []string{
		"stress_config_schema", "stress_capabilities", "stress_examples", "stress_validate_config",
		"stress_normalize_config", "stress_plan", "stress_run", "stress_template_render",
		"stress_csv_inspect", "stress_parse_curl", "stress_import_jmeter",
		"stress_export_jmeter", "stress_har_analyze", "stress_har_build_config",
		"workspace_read", "workspace_write", "workspace_edit", "workspace_list", "workspace_grep",
		"shell_run", "stress_read_config", "task_plan", "stress_about", "skill_list", "skill_create",
		"ecosystem_search", "skill_import",
		"ops_k8s_overview", "ops_k8s_resources", "ops_k8s_events", "ops_k8s_logs", "ops_k8s_describe",
		"ops_net_probe", "ops_dns_lookup",
		"ops_system_metrics", "ops_process_top", "ops_log_tail",
	} {
		assert.Contains(t, names, want)
	}
}

func TestConfigSchemaAndExamples(t *testing.T) {
	ts := newTestServer(t)

	schema, isError := callTool(t, ts, "stress_config_schema", map[string]any{})
	assert.False(t, isError)
	assert.Contains(t, schema, "顶层字段")
	assert.Contains(t, schema, "当前可用内置函数")

	examples, isError := callTool(t, ts, "stress_examples", map[string]any{})
	assert.False(t, isError)
	assert.Contains(t, examples, "示例 2")
}

func TestCapabilitiesTool(t *testing.T) {
	ts := newTestServer(t)

	text, isError := callTool(t, ts, "stress_capabilities", map[string]any{})
	require.False(t, isError, "能力查询失败: %s", text)

	var result map[string]any
	require.NoError(t, json.Unmarshal([]byte(text), &result))
	assert.NotEmpty(t, result["verify_types"])
	assert.Contains(t, fmt.Sprint(result["protocols"]), "grpc")
	assert.Contains(t, fmt.Sprint(result["tools"]), "stress_run")
}

func TestValidateConfigTool(t *testing.T) {
	ts := newTestServer(t)

	text, isError := callTool(t, ts, "stress_validate_config", map[string]any{
		"config": "protocol: http\nurl: https://api.example.com/users\nconcurrency: 2\nrequests: 1\n",
	})
	require.False(t, isError)
	var okResult map[string]any
	require.NoError(t, json.Unmarshal([]byte(text), &okResult))
	assert.Equal(t, true, okResult["ok"])

	text, isError = callTool(t, ts, "stress_validate_config", map[string]any{
		"config": "protocol: http\nurl: https://api.example.com\nunknown_field: 1\n",
	})
	require.False(t, isError)
	var badResult map[string]any
	require.NoError(t, json.Unmarshal([]byte(text), &badResult))
	assert.Equal(t, false, badResult["ok"])
	assert.NotEmpty(t, badResult["error"])
}

func TestRunTool(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"ok":true}`)
	}))
	t.Cleanup(target.Close)

	ts := newTestServer(t)
	configText := fmt.Sprintf("protocol: http\nurl: %s/ok\nconcurrency: 2\nrequests: 1\ntimeout: 5s\n", target.URL)

	text, isError := callTool(t, ts, "stress_run", map[string]any{"config": configText})
	require.False(t, isError, "试跑失败: %s", text)

	var summary map[string]any
	require.NoError(t, json.Unmarshal([]byte(text), &summary))
	assert.EqualValues(t, 2, summary["total_requests"])
	assert.EqualValues(t, 2, summary["success_requests"])
	assert.EqualValues(t, 0, summary["failed_requests"])
}

func TestParseCurlTool(t *testing.T) {
	ts := newTestServer(t)

	curlCmd := `curl -X POST 'https://api.example.com/login' -H 'Content-Type: application/json' -d '{"u":"a"}'`
	text, isError := callTool(t, ts, "stress_parse_curl", map[string]any{"curl": curlCmd})
	require.False(t, isError, "解析失败: %s", text)

	var result map[string]any
	require.NoError(t, json.Unmarshal([]byte(text), &result))
	yamlText := result["yaml"].(string)
	assert.Contains(t, yamlText, "https://api.example.com/login")
	assert.Contains(t, yamlText, "POST")
}

func TestHARAnalyzeTool(t *testing.T) {
	har := `{"log":{"entries":[
	  {"_resourceType":"xhr",
	   "request":{"method":"POST","url":"https://api.example.com/login","headers":[]},
	   "response":{"status":200,"headers":[],
	               "content":{"mimeType":"application/json","text":"{\"token\":\"tok-abc12345\"}"}}},
	  {"_resourceType":"xhr",
	   "request":{"method":"GET","url":"https://api.example.com/orders?token=tok-abc12345","headers":[]},
	   "response":{"status":200,"headers":[],"content":{"mimeType":"application/json","text":"{}"}}}
	]}}`

	ts := newTestServer(t)
	text, isError := callTool(t, ts, "stress_har_analyze", map[string]any{"har": har})
	require.False(t, isError, "分析失败: %s", text)

	var analysis map[string]any
	require.NoError(t, json.Unmarshal([]byte(text), &analysis))
	assert.Len(t, analysis["steps"], 2)
	assert.Len(t, analysis["variables"], 1)
}

func TestPlanTool(t *testing.T) {
	ts := newTestServer(t)

	configText := "protocol: http\nconcurrency: 250\nrequests: 4\n" +
		"apis:\n  - name: users\n    url: https://api.example.com/users\n" +
		"  - name: orders\n    url: https://api.example.com/orders\n    depends_on: [users]\n"
	text, isError := callTool(t, ts, "stress_plan", map[string]any{"config": configText})
	require.False(t, isError, "体检失败: %s", text)

	var plan map[string]any
	require.NoError(t, json.Unmarshal([]byte(text), &plan))
	assert.EqualValues(t, 1000, plan["estimated_requests"])
	assert.EqualValues(t, 3, plan["suggested_slaves"])

	warnings := plan["warnings"].([]any)
	require.NotEmpty(t, warnings)
	joined := fmt.Sprint(warnings)
	assert.Contains(t, joined, "只有默认的状态码 200 断言")
	assert.Contains(t, joined, "thresholds")
}

func TestTemplateRenderTool(t *testing.T) {
	ts := newTestServer(t)

	text, isError := callTool(t, ts, "stress_template_render", map[string]any{
		"template":  `{"id":"{{randomUUID}}","token":"{{.login.token}}","t":{{timestamp}}}`,
		"variables": map[string]any{"login.token": "tok-1"},
		"repeat":    2,
	})
	require.False(t, isError, "渲染失败: %s", text)

	var result map[string]any
	require.NoError(t, json.Unmarshal([]byte(text), &result))
	rendered := result["rendered"].([]any)
	require.Len(t, rendered, 2)
	first := rendered[0].(string)
	assert.Contains(t, first, "tok-1")
	assert.NotEqual(t, first, rendered[1].(string), "randomUUID 两次渲染应不同")
}

func TestCSVInspectTool(t *testing.T) {
	ts := newTestServer(t)

	text, isError := callTool(t, ts, "stress_csv_inspect", map[string]any{
		"content":      "sku,qty\nA,1\nB,2\nC,3\n",
		"preview_rows": 2,
	})
	require.False(t, isError, "CSV 检查失败: %s", text)

	var result map[string]any
	require.NoError(t, json.Unmarshal([]byte(text), &result))
	assert.EqualValues(t, 3, result["total_rows"])
	assert.Len(t, result["columns"], 2)
	assert.Len(t, result["preview"], 2)
}

func TestNormalizeTool(t *testing.T) {
	ts := newTestServer(t)

	text, isError := callTool(t, ts, "stress_normalize_config", map[string]any{
		"config": "protocol: http\nurl: https://api.example.com/users\n",
	})
	require.False(t, isError, "规范化失败: %s", text)

	var result map[string]any
	require.NoError(t, json.Unmarshal([]byte(text), &result))
	assert.Contains(t, result["yaml"].(string), "https://api.example.com/users")
	assert.Contains(t, result["json"].(string), `"protocol": "http"`)
}

func TestJMeterRoundTripTools(t *testing.T) {
	// 文件工具被限制在工作目录内：先把工作目录切到临时目录，
	// 再创建 server，它会把当时的 cwd 记为 workDir
	dir := t.TempDir()
	t.Chdir(dir)
	ts := newTestServer(t)

	configText := "protocol: http\nurl: https://api.example.com/login\nmethod: POST\nbody: '{\"u\":\"a\"}'\n"
	text, isError := callTool(t, ts, "stress_export_jmeter", map[string]any{"config": configText})
	require.False(t, isError, "导出失败: %s", text)

	var exported map[string]any
	require.NoError(t, json.Unmarshal([]byte(text), &exported))
	jmx := exported["jmx"].(string)
	assert.Contains(t, jmx, "jmeterTestPlan")

	path := filepath.Join(dir, "plan.jmx")
	require.NoError(t, os.WriteFile(path, []byte(jmx), 0o600))

	text, isError = callTool(t, ts, "stress_import_jmeter", map[string]any{"path": path, "allow_lossy": true})
	require.False(t, isError, "导入失败: %s", text)

	var imported map[string]any
	require.NoError(t, json.Unmarshal([]byte(text), &imported))
	assert.Contains(t, imported["yaml"].(string), "https://api.example.com/login")
}

func TestNotificationReturnsAccepted(t *testing.T) {
	ts := newTestServer(t)

	payload := bytes.NewBufferString(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)
	resp, err := http.Post(ts.URL, "application/json", payload)
	require.NoError(t, err)
	defer resp.Body.Close()
	assert.Equal(t, http.StatusAccepted, resp.StatusCode)
}

func TestNonPostRejected(t *testing.T) {
	ts := newTestServer(t)

	resp, err := http.Get(ts.URL)
	require.NoError(t, err)
	defer resp.Body.Close()
	assert.Equal(t, http.StatusMethodNotAllowed, resp.StatusCode)

	data, err := io.ReadAll(resp.Body)
	require.NoError(t, err)
	assert.Contains(t, string(data), "POST")
}
