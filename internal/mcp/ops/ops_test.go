/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 11:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 11:00:00
 * @FilePath: \go-stress\mcp\ops\ops_test.go
 * @Description: 运维工具测试：注册完整性、参数校验、本地探测与无 kubectl 降级
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package ops

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/kamalyes/go-stress/internal/mcp/core"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newRegistry 构造只注册运维工具的注册表
func newRegistry(t *testing.T) *core.Registry {
	t.Helper()
	registry := core.NewRegistry("test", "", "")
	Register(registry)
	return registry
}

// callTool 调用工具并解析成 map
func callTool(t *testing.T, registry *core.Registry, name string, args any) (map[string]any, error) {
	t.Helper()
	tool, ok := registry.Get(name)
	require.True(t, ok, "工具未注册: %s", name)

	raw, err := json.Marshal(args)
	require.NoError(t, err)

	out, callErr := tool.Call(context.Background(), raw)
	if callErr != nil {
		return nil, callErr
	}
	data, err := json.Marshal(out)
	require.NoError(t, err)

	var parsed map[string]any
	require.NoError(t, json.Unmarshal(data, &parsed))
	return parsed, nil
}

func TestRegisterOpsTools(t *testing.T) {
	registry := newRegistry(t)
	for _, name := range []string{
		"ops_k8s_overview", "ops_k8s_resources", "ops_k8s_events", "ops_k8s_logs", "ops_k8s_describe",
		"ops_net_probe", "ops_dns_lookup",
		"ops_system_metrics", "ops_process_top", "ops_log_tail",
	} {
		_, ok := registry.Get(name)
		assert.True(t, ok, "缺少工具 %s", name)
	}
}

func TestNetProbeValidatesInput(t *testing.T) {
	registry := newRegistry(t)

	_, err := callTool(t, registry, "ops_net_probe", map[string]any{})
	assert.Error(t, err, "缺少 target 应报错")

	_, err = callTool(t, registry, "ops_net_probe", map[string]any{"target": "example.com", "mode": "nmap"})
	assert.Error(t, err, "未知 mode 应报错")

	_, err = callTool(t, registry, "ops_net_probe", map[string]any{"target": "example.com", "port": 70000})
	assert.Error(t, err, "端口越界应报错")
}

// TestNetProbeTCPLocal 探测本机监听端口，验证连通与耗时字段
func TestNetProbeTCPLocal(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	defer func() { _ = listener.Close() }()

	port := listener.Addr().(*net.TCPAddr).Port
	registry := newRegistry(t)
	report, err := callTool(t, registry, "ops_net_probe", map[string]any{
		"target": "127.0.0.1", "port": port,
	})
	require.NoError(t, err)
	assert.Equal(t, true, report["reachable"])
	assert.Equal(t, "tcp", report["mode"])
	assert.Contains(t, report["address"], strconv.Itoa(port))
}

// TestNetProbeSavesBodyToWorkDir 抓前端 bundle 落盘：save_path 用工作目录相对路径
func TestNetProbeSavesBodyToWorkDir(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("const api='/api/login';"))
	}))
	defer server.Close()

	registry := newRegistry(t)
	workDir := t.TempDir()
	registry.SetWorkDir(workDir)

	report, err := callTool(t, registry, "ops_net_probe", map[string]any{
		"target": server.URL, "mode": "http", "path": "/assets/app.js", "save_path": "tmp/app.js",
	})
	require.NoError(t, err)
	assert.Equal(t, "tmp/app.js", report["saved_path"])
	assert.Contains(t, report["body_head"], "/api/login")

	saved, err := os.ReadFile(filepath.Join(workDir, "tmp", "app.js"))
	require.NoError(t, err)
	assert.Contains(t, string(saved), "/api/login")
}

// TestDNSPopulateLocalhost 解析 localhost，确认至少拿到回环地址
func TestDNSLookupLocalhost(t *testing.T) {
	registry := newRegistry(t)
	report, err := callTool(t, registry, "ops_dns_lookup", map[string]any{
		"name": "localhost", "type": "A",
	})
	require.NoError(t, err)
	assert.Equal(t, true, report["ok"])
	records, _ := report["records"].([]any)
	require.NotEmpty(t, records)
	assert.Contains(t, records, "127.0.0.1")
}

// TestLogTailReturnsLastLines 只返回末尾 N 行，并标记读的是尾部
func TestLogTailReturnsLastLines(t *testing.T) {
	path := filepath.Join(t.TempDir(), "app.log")
	lines := make([]string, 0, 100)
	for i := 1; i <= 100; i++ {
		lines = append(lines, "line-"+strconv.Itoa(i))
	}
	require.NoError(t, os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644))

	registry := newRegistry(t)
	report, err := callTool(t, registry, "ops_log_tail", map[string]any{"path": path, "lines": 5})
	require.NoError(t, err)

	got, _ := report["lines"].([]any)
	require.Len(t, got, 5)
	assert.Equal(t, "line-96", got[0])
	assert.Equal(t, "line-100", got[4])
}

// TestLogTailRejectsSensitiveFiles 私钥类文件不通过日志工具暴露
func TestLogTailRejectsSensitiveFiles(t *testing.T) {
	path := filepath.Join(t.TempDir(), "server.key")
	require.NoError(t, os.WriteFile(path, []byte("secret"), 0o600))

	registry := newRegistry(t)
	_, err := callTool(t, registry, "ops_log_tail", map[string]any{"path": path})
	assert.Error(t, err)
}

// TestClusterToolsDegradeWithoutKubectl 没有 kubectl 时返回可操作的提示而不是报错
func TestClusterToolsDegradeWithoutKubectl(t *testing.T) {
	t.Setenv("PATH", t.TempDir())

	registry := newRegistry(t)
	report, err := callTool(t, registry, "ops_k8s_overview", map[string]any{})
	require.NoError(t, err)
	assert.Equal(t, false, report["available"])
	assert.Contains(t, report["error"], "kubectl")
}

// TestSlidesListRejectsUnknownKind 资源类型白名单拦截拼错与危险输入
func TestK8sResourcesRejectsUnknownKind(t *testing.T) {
	registry := newRegistry(t)
	_, err := callTool(t, registry, "ops_k8s_resources", map[string]any{"kind": "secrets;rm -rf /"})
	assert.Error(t, err)
}

// TestSystemMetricsLocal 本机指标至少返回 CPU 与内存
func TestSystemMetricsLocal(t *testing.T) {
	registry := newRegistry(t)
	report, err := callTool(t, registry, "ops_system_metrics", map[string]any{})
	require.NoError(t, err)
	assert.Equal(t, true, report["ok"])
	assert.NotNil(t, report["memory"])
	assert.NotNil(t, report["cpu_logical"])
}

// TestLogTailRelativePathUsesWorkDir 相对日志路径按工作目录解析，而不是进程当前目录
func TestLogTailRelativePathUsesWorkDir(t *testing.T) {
	workDir := t.TempDir()
	require.NoError(t, os.MkdirAll(filepath.Join(workDir, "logs"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(workDir, "logs", "app.log"), []byte("line-1\nline-2\n"), 0o644))

	registry := core.NewRegistry("test", workDir, "")
	Register(registry)
	report, err := callTool(t, registry, "ops_log_tail", map[string]any{"path": "logs/app.log"})
	require.NoError(t, err)
	assert.Equal(t, true, report["ok"])
	assert.Equal(t, []any{"line-1", "line-2"}, report["lines"])
	realWorkDir, err := filepath.EvalSymlinks(workDir)
	require.NoError(t, err)
	assert.Equal(t, filepath.Join(realWorkDir, "logs", "app.log"), report["path"])
}
