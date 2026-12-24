/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @FilePath: \go-stress\mcp\stress\cluster_test.go
 * @Description: 分布式集群 MCP 工具测试：列节点、指定 Slave 发压、进度与性能、停止
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package stress

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kamalyes/go-stress/internal/mcp/core"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fakeMaster 最小可用的 Master HTTP 假实现
type fakeMaster struct {
	mu          sync.Mutex
	configBody  string
	startBody   map[string]any
	stoppedTask string
}

func (f *fakeMaster) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/slaves":
			_, _ = w.Write([]byte(`{"total":2,"slaves":[` +
				`{"id":"a","state":"idle","region":"default","ip":"10.0.0.1","draining":false,` +
				`"resource_usage":{"cpu_percent":12.5,"memory_percent":40},"running_tasks":[]},` +
				`{"id":"b","state":"busy","region":"edge","ip":"10.0.0.2","draining":true,` +
				`"resource_usage":{"cpu_percent":80,"memory_percent":70},"running_tasks":["t0"]}]}`))

		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/tasks":
			var body struct {
				ConfigFile string `json:"config_file"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			f.mu.Lock()
			f.configBody = body.ConfigFile
			f.mu.Unlock()
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"task_id":"t1","message":"created"}`))

		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/tasks/t1/start":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			f.mu.Lock()
			f.startBody = body
			f.mu.Unlock()
			_, _ = w.Write([]byte(`{"message":"started"}`))

		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tasks/t1":
			started := time.Now().Add(-12 * time.Second).Format(time.RFC3339)
			_, _ = w.Write([]byte(`{"id":"t1","state":"running","protocol":"http",` +
				`"target":"http://127.0.0.1:3000","total_workers":200,"duration":60,` +
				`"assigned_slaves":["a"],"started_at":"` + started + `"}`))

		case r.Method == http.MethodGet && r.URL.Path == "/api/realtime/stats":
			_, _ = w.Write([]byte(`{"qps":123.4,"total_requests":1000,"success_requests":990,` +
				`"failed_requests":10,"success_rate":99,"p50_latency":8,"p95_latency":30,"p99_latency":50,` +
				`"by_slave":{"a":{"qps":60,"total_requests":500,"success_rate":99,"p95_latency":25}}}`))

		case r.Method == http.MethodDelete && r.URL.Path == "/api/v1/tasks/t1":
			f.mu.Lock()
			f.stoppedTask = "t1"
			f.mu.Unlock()
			_, _ = w.Write([]byte(`{"message":"Task stopped"}`))

		default:
			http.Error(w, "not found", http.StatusNotFound)
		}
	})
}

func newClusterRegistry() *core.Registry {
	registry := core.NewRegistry("test", ".", "runs")
	Register(registry)
	return registry
}

func callTool(t *testing.T, registry *core.Registry, name string, args map[string]any) map[string]any {
	t.Helper()
	tool, ok := registry.Get(name)
	require.True(t, ok, "工具 %s 未注册", name)

	payload, err := json.Marshal(args)
	require.NoError(t, err)

	result, err := tool.Call(context.Background(), payload)
	require.NoError(t, err)

	mapped, ok := result.(map[string]any)
	require.True(t, ok)
	return mapped
}

// 四个集群工具必须出现在注册表里，否则助手根本调不到
func TestClusterToolsRegistered(t *testing.T) {
	registry := newClusterRegistry()
	for _, name := range []string{
		"cluster_slaves", "cluster_run", "cluster_status", "cluster_stop", "cluster_tasks", "cluster_retry",
	} {
		_, ok := registry.Get(name)
		assert.True(t, ok, "缺少工具 %s", name)
	}
}

// 列任务：支持按状态过滤，默认按开始时间倒序
func TestClusterTasksTool(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tasks":
			_, _ = w.Write([]byte(`{"total":2,"tasks":[` +
				`{"id":"t-1","state":"completed","protocol":"http","target":"http://a","total_workers":10,` +
				`"started_at":"2026-05-16T01:00:00Z","completed_at":"2026-05-16T01:05:00Z"},` +
				`{"id":"t-2","state":"failed","protocol":"http","target":"http://b","total_workers":20,` +
				`"started_at":"2026-05-16T02:00:00Z"}` +
				`]}`))
		default:
			http.Error(w, "not found", http.StatusNotFound)
		}
	}))
	defer server.Close()

	registry := newClusterRegistry()
	out := callTool(t, registry, "cluster_tasks", map[string]any{"master": server.URL})
	assert.EqualValues(t, 2, out["returned"])
	tasks, ok := out["tasks"].([]map[string]any)
	require.True(t, ok)
	require.Len(t, tasks, 2)
	assert.Equal(t, "t-2", tasks[0]["id"], "新任务应排在前面")

	failed := callTool(t, registry, "cluster_tasks", map[string]any{"master": server.URL, "state": "failed"})
	assert.EqualValues(t, 1, failed["returned"])
}

// 重跑：复制失败任务建新任务并启动，带回首段指标
func TestClusterRetryTool(t *testing.T) {
	var started bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/tasks/t-old/retry":
			_, _ = w.Write([]byte(`{"original_task_id":"t-old","new_task_id":"t-new","state":"pending"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/tasks/t-new/start":
			started = true
			_, _ = w.Write([]byte(`{"message":"started"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tasks/t-new":
			_, _ = w.Write([]byte(`{"id":"t-new","state":"completed"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/realtime/stats":
			_, _ = w.Write([]byte(`{"qps":88,"success_rate":100}`))
		default:
			http.Error(w, "not found", http.StatusNotFound)
		}
	}))
	defer server.Close()

	registry := newClusterRegistry()
	out := callTool(t, registry, "cluster_retry", map[string]any{
		"task_id":      "t-old",
		"master":       server.URL,
		"wait_seconds": 1,
	})

	assert.Equal(t, "t-new", out["task_id"])
	assert.Equal(t, "t-old", out["original_task_id"])
	assert.True(t, started, "默认应立即启动新任务")
	progress, ok := out["progress"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "completed", progress["state"])
}

// 列节点：返回资源与在跑任务数，并支持按状态过滤
func TestClusterSlavesTool(t *testing.T) {
	fake := &fakeMaster{}
	server := httptest.NewServer(fake.handler())
	defer server.Close()
	registry := newClusterRegistry()

	all := callTool(t, registry, "cluster_slaves", map[string]any{"master": server.URL})
	assert.EqualValues(t, 2, all["total"])

	slaves := all["slaves"].([]map[string]any)
	assert.Equal(t, "a", slaves[0]["id"])
	assert.Equal(t, 12.5, slaves[0]["cpu_percent"])
	assert.True(t, slaves[1]["draining"].(bool))
	assert.EqualValues(t, 1, slaves[1]["running_tasks"])

	busy := callTool(t, registry, "cluster_slaves", map[string]any{"master": server.URL, "state": "busy"})
	assert.EqualValues(t, 1, busy["total"])
}

// 发压：配置原样交给 Master，启动时带上指定的 slave_ids
func TestClusterRunTool(t *testing.T) {
	fake := &fakeMaster{}
	server := httptest.NewServer(fake.handler())
	defer server.Close()
	registry := newClusterRegistry()

	result := callTool(t, registry, "cluster_run", map[string]any{
		"master": server.URL,
		"config": "protocol: http\nconcurrency: 10\nhost: http://127.0.0.1:3000\n",
		"slaves": []string{"a"},
	})

	assert.Equal(t, "t1", result["task_id"])
	assert.True(t, strings.Contains(fake.configBody, "concurrency: 10"))
	assert.Equal(t, []any{"a"}, fake.startBody["slave_ids"])
}

// 进度与性能：已运行 12s / 总时长 60s，进度约 20%，并带出每节点 QPS
// Master 单任务接口返回 {"task": {...}}，解析任务字段时必须解包，否则状态全是空值
func TestClusterStatusUnwrapsTaskEnvelope(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/tasks/t1":
			_, _ = w.Write([]byte(`{"task":{"id":"t1","state":"running","protocol":"http","duration":60,` +
				`"assigned_slaves":["a"],"started_at":"2026-12-24T10:00:00Z"}}`))
		case "/api/realtime/stats":
			_, _ = w.Write([]byte(`{"qps":10,"total_requests":20,"success_rate":100}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	out := callTool(t, newClusterRegistry(), "cluster_status", map[string]any{
		"master":  server.URL,
		"task_id": "t1",
	})
	task := out["task"].(map[string]any)
	assert.Equal(t, "t1", task["id"])
	assert.Equal(t, "running", task["state"])
	assert.Equal(t, "http", task["protocol"])
	assert.NotEmpty(t, task["assigned_slaves"])
	assert.EqualValues(t, 10, out["overall"].(map[string]any)["qps"])
}

func TestClusterStatusTool(t *testing.T) {
	fake := &fakeMaster{}
	server := httptest.NewServer(fake.handler())
	defer server.Close()
	registry := newClusterRegistry()

	result := callTool(t, registry, "cluster_status", map[string]any{"master": server.URL, "task_id": "t1"})

	progress := result["progress"].(map[string]any)
	assert.EqualValues(t, 60, progress["duration_seconds"])
	assert.InDelta(t, 20, progress["percent"].(float64), 3)
	assert.GreaterOrEqual(t, progress["elapsed_seconds"].(int), 11)

	overall := result["overall"].(map[string]any)
	assert.Equal(t, 123.4, overall["qps"])
	assert.Equal(t, 99.0, overall["success_rate"])

	bySlave := result["by_slave"].([]map[string]any)
	require.Len(t, bySlave, 1)
	assert.Equal(t, "a", bySlave[0]["slave_id"])
	assert.Equal(t, 12.5, bySlave[0]["cpu_percent"])
}

// 停止任务走 DELETE，并把 task_id 传下去
func TestClusterStopTool(t *testing.T) {
	fake := &fakeMaster{}
	server := httptest.NewServer(fake.handler())
	defer server.Close()
	registry := newClusterRegistry()

	callTool(t, registry, "cluster_stop", map[string]any{"master": server.URL, "task_id": "t1"})
	assert.Equal(t, "t1", fake.stoppedTask)
}
