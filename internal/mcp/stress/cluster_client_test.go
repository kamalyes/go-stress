/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\internal\mcp\stress\cluster_client_test.go
 * @Description: 测试 cluster_client.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package stress

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// capturedRequest 记录 Master 收到的请求
type capturedRequest struct {
	Method string
	Path   string
	Auth   string
	CType  string
	Body   map[string]any
}

// recordingMaster 按路径返回固定响应并记录请求
type recordingMaster struct {
	mu       sync.Mutex
	requests []capturedRequest
	routes   map[string]func(w http.ResponseWriter)
}

func (m *recordingMaster) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	data, _ := io.ReadAll(r.Body)
	var body map[string]any
	_ = json.Unmarshal(data, &body)
	m.mu.Lock()
	m.requests = append(m.requests, capturedRequest{r.Method, r.URL.Path, r.Header.Get("Authorization"),
		r.Header.Get("Content-Type"), body})
	m.mu.Unlock()
	if route, ok := m.routes[r.Method+" "+r.URL.Path]; ok {
		route(w)
		return
	}
	http.Error(w, "not found", http.StatusNotFound)
}

func reply(body string) func(http.ResponseWriter) {
	return func(w http.ResponseWriter) { _, _ = w.Write([]byte(body)) }
}

func newRecordingMaster(t *testing.T, routes map[string]func(http.ResponseWriter)) (*recordingMaster, string) {
	t.Helper()
	m := &recordingMaster{routes: routes}
	server := httptest.NewServer(m)
	t.Cleanup(server.Close)
	return m, server.URL
}

// TestStartClusterTask 先建任务再带节点与区域启动
func TestStartClusterTask(t *testing.T) {
	m, base := newRecordingMaster(t, map[string]func(http.ResponseWriter){
		"POST /api/v1/tasks":           reply(`{"task_id":"t-1"}`),
		"POST /api/v1/tasks/t-1/start": reply(`{"message":"started"}`),
	})
	id, start, err := startClusterTask(context.Background(), base, "name: x", []string{"s1"}, "cn")
	require.NoError(t, err)
	assert.Equal(t, "t-1", id)
	assert.Equal(t, "started", start["message"])
	require.Len(t, m.requests, 2)
	assert.Equal(t, "name: x", m.requests[0].Body["config_file"])
	assert.Equal(t, []any{"s1"}, m.requests[1].Body["slave_ids"])
	assert.Equal(t, "cn", m.requests[1].Body["slave_region"])
}

// TestStartClusterTaskErrors 建任务失败、缺 task_id、启动失败
func TestStartClusterTaskErrors(t *testing.T) {
	_, base := newRecordingMaster(t, map[string]func(http.ResponseWriter){
		"POST /api/v1/tasks": func(w http.ResponseWriter) { http.Error(w, "bad yaml", http.StatusBadRequest) },
	})
	_, _, err := startClusterTask(context.Background(), base, "x", nil, "")
	assert.ErrorContains(t, err, "Master 返回 400: bad yaml")

	_, base = newRecordingMaster(t, map[string]func(http.ResponseWriter){
		"POST /api/v1/tasks": reply(`{"id":"t-1"}`),
	})
	_, _, err = startClusterTask(context.Background(), base, "x", nil, "")
	assert.ErrorContains(t, err, "Master 未返回 task_id")

	_, base = newRecordingMaster(t, map[string]func(http.ResponseWriter){
		"POST /api/v1/tasks": reply(`{"task_id":"t-2"}`),
	})
	id, start, err := startClusterTask(context.Background(), base, "x", nil, "")
	assert.Equal(t, "t-2", id, "启动失败仍返回已建好的 task_id")
	assert.Nil(t, start)
	assert.ErrorContains(t, err, "Master 返回 404")
}

// TestClusterTaskPayload 解包 task 字段，否则原样返回
func TestClusterTaskPayload(t *testing.T) {
	nested := map[string]any{"state": "running"}
	assert.Equal(t, nested, clusterTaskPayload(map[string]any{"task": nested}))
	flat := map[string]any{"state": "done", "task": "not-a-map"}
	assert.Equal(t, flat, clusterTaskPayload(flat))
}

// TestStartExistingClusterTask 未指定节点与区域时请求体为空对象
func TestStartExistingClusterTask(t *testing.T) {
	m, base := newRecordingMaster(t, map[string]func(http.ResponseWriter){
		"POST /api/v1/tasks/t-9/start": reply(``),
	})
	out, err := startExistingClusterTask(context.Background(), base, "t-9", nil, "")
	require.NoError(t, err)
	assert.Equal(t, map[string]any{}, out)
	require.Len(t, m.requests, 1)
	assert.Equal(t, map[string]any{}, m.requests[0].Body)
	assert.Equal(t, "application/json", m.requests[0].CType)
}

// TestWaitClusterTask 秒数非正返回 nil；终态立即返回指标；查询失败带出错误
func TestWaitClusterTask(t *testing.T) {
	assert.Nil(t, waitClusterTask(context.Background(), "http://unused", "t", 0))

	_, base := newRecordingMaster(t, map[string]func(http.ResponseWriter){
		"GET /api/v1/tasks/t-1":   reply(`{"task":{"state":"failed"}}`),
		"GET /api/realtime/stats": reply(`{"qps":12.5,"total_requests":100,"success_rate":90,"p95_latency":30,"status_codes":{"200":90}}`),
	})
	out := waitClusterTask(context.Background(), base, "t-1", 100)
	assert.Equal(t, "failed", out["state"])
	assert.Equal(t, 12.5, out["qps"])
	assert.Equal(t, 100.0, out["total_requests"])
	assert.Equal(t, 90.0, out["success_rate"])
	assert.Equal(t, 30.0, out["p95_latency"])
	assert.Equal(t, map[string]any{"200": 90.0}, out["status_codes"])

	out = waitClusterTask(context.Background(), base, "missing", 1)
	assert.Contains(t, out["error"], "Master 返回 404")
}

// TestWaitClusterTaskStopsOnCancel 运行中任务在 ctx 取消时返回最近一次指标
func TestWaitClusterTaskStopsOnCancel(t *testing.T) {
	_, base := newRecordingMaster(t, map[string]func(http.ResponseWriter){
		"GET /api/v1/tasks/t-1": reply(`{"state":"running"}`),
	})
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	defer cancel()
	started := time.Now()
	out := waitClusterTask(ctx, base, "t-1", 30)
	assert.Less(t, time.Since(started), 2*time.Second)
	assert.Equal(t, "running", out["state"])
	assert.Zero(t, out["qps"], "实时接口失败时指标为 0")
}

// TestClusterCallRaw 返回原始响应；错误状态码带出响应体
func TestClusterCallRaw(t *testing.T) {
	t.Setenv("GO_STRESS_API_TOKEN", " secret ")
	m, base := newRecordingMaster(t, map[string]func(http.ResponseWriter){
		"GET /har": reply(`{"log":{}}`),
		"GET /bad": func(w http.ResponseWriter) { http.Error(w, " oops ", http.StatusInternalServerError) },
	})
	data, err := clusterCallRaw(context.Background(), http.MethodGet, base+"/har")
	require.NoError(t, err)
	assert.Equal(t, `{"log":{}}`, string(data))
	assert.Equal(t, "Bearer secret", m.requests[0].Auth)

	_, err = clusterCallRaw(context.Background(), http.MethodGet, base+"/bad")
	assert.EqualError(t, err, "Master 返回 500: oops")

	_, err = clusterCallRaw(context.Background(), "BAD METHOD", base)
	assert.ErrorContains(t, err, "构造请求失败")
}

// TestClusterAuth 令牌为空不加头
func TestClusterAuth(t *testing.T) {
	t.Setenv("GO_STRESS_API_TOKEN", "  ")
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	clusterAuth(req)
	assert.Empty(t, req.Header.Get("Authorization"))

	t.Setenv("GO_STRESS_API_TOKEN", "tk")
	clusterAuth(req)
	assert.Equal(t, "Bearer tk", req.Header.Get("Authorization"))
}

// TestClusterMasterURL 入参优先，其次环境变量，最后默认值；去掉尾部斜杠
func TestClusterMasterURL(t *testing.T) {
	t.Setenv("GO_STRESS_MASTER_URL", "")
	assert.Equal(t, defaultMasterURL, clusterMasterURL(" "))

	t.Setenv("GO_STRESS_MASTER_URL", " http://env:1/ ")
	assert.Equal(t, "http://env:1", clusterMasterURL(""))
	assert.Equal(t, "http://arg:2", clusterMasterURL(" http://arg:2// "))
}

// TestClusterCall 解析 JSON、空响应、非法 JSON 与序列化失败
func TestClusterCall(t *testing.T) {
	t.Setenv("GO_STRESS_API_TOKEN", "")
	m, base := newRecordingMaster(t, map[string]func(http.ResponseWriter){
		"GET /ok":     reply(`{"a":1}`),
		"GET /empty":  reply("  \n"),
		"GET /broken": reply(`not json`),
		"GET /409":    func(w http.ResponseWriter) { http.Error(w, "busy", http.StatusConflict) },
	})
	ctx := context.Background()

	out, err := clusterCall(ctx, http.MethodGet, base+"/ok", nil)
	require.NoError(t, err)
	assert.Equal(t, map[string]any{"a": 1.0}, out)
	assert.Empty(t, m.requests[0].CType, "无请求体不带 Content-Type")
	assert.Empty(t, m.requests[0].Auth)

	out, err = clusterCall(ctx, http.MethodGet, base+"/empty", nil)
	require.NoError(t, err)
	assert.Equal(t, map[string]any{}, out)

	_, err = clusterCall(ctx, http.MethodGet, base+"/broken", nil)
	assert.ErrorContains(t, err, "解析 Master 响应失败")

	_, err = clusterCall(ctx, http.MethodGet, base+"/409", nil)
	assert.EqualError(t, err, "Master 返回 409: busy")

	_, err = clusterCall(ctx, http.MethodPost, base+"/ok", map[string]any{"f": func() {}})
	assert.ErrorContains(t, err, "序列化请求失败")

	_, err = clusterCall(ctx, http.MethodGet, "http://127.0.0.1:1/unreachable", nil)
	assert.ErrorContains(t, err, "连接 Master 失败")
}

// TestClusterProgress 无开始时间、按请求数、已收尾与进度封顶
func TestClusterProgress(t *testing.T) {
	ago := func(d time.Duration) string { return time.Now().Add(-d).Format(time.RFC3339) }
	cases := []struct {
		name        string
		task        map[string]any
		duration    int
		wantElapsed int
		wantPercent float64
	}{
		{"无开始时间", map[string]any{}, 60, 0, -1},
		{"时间非法", map[string]any{"started_at": "bad"}, 60, 0, -1},
		{"零值时间", map[string]any{"started_at": "0001-01-01T00:00:00Z"}, 60, 0, -1},
		{"按请求数", map[string]any{"started_at": ago(10 * time.Second)}, 0, 10, -1},
		{"已完成", map[string]any{"started_at": ago(10 * time.Second), "state": "completed"}, 100, 10, 100},
		{"已失败", map[string]any{"started_at": ago(10 * time.Second), "state": "failed"}, 100, 10, 100},
		{"运行中", map[string]any{"started_at": ago(30 * time.Second), "state": "running"}, 60, 30, 50},
		{"超时封顶", map[string]any{"started_at": ago(90 * time.Second)}, 60, 90, 100},
		{"未来时间", map[string]any{"started_at": ago(-time.Hour)}, 60, 0, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			elapsed, percent := clusterProgress(tc.task, tc.duration)
			assert.InDelta(t, tc.wantElapsed, elapsed, 1)
			assert.InDelta(t, tc.wantPercent, percent, 2)
		})
	}
}

// TestClusterSlaveResources 解析节点资源；接口失败返回空表
func TestClusterSlaveResources(t *testing.T) {
	_, base := newRecordingMaster(t, map[string]func(http.ResponseWriter){
		"GET /api/v1/slaves": reply(`{"slaves":[
			{"id":"s1","state":"busy","resource_usage":{"cpu_percent":55.5,"memory_percent":40},"running_tasks":["a","b"]},
			{"id":"s2","state":"idle"},
			"junk"]}`),
	})
	out := clusterSlaveResources(context.Background(), base)
	require.Len(t, out, 2)
	assert.Equal(t, map[string]any{"state": "busy", "cpu_percent": 55.5, "memory_percent": 40.0, "running_tasks": 2}, out["s1"])
	assert.Equal(t, map[string]any{"state": "idle", "cpu_percent": 0.0, "memory_percent": 0.0, "running_tasks": 0}, out["s2"])

	_, empty := newRecordingMaster(t, nil)
	assert.Empty(t, clusterSlaveResources(context.Background(), empty))
}

// TestClusterAccessors 类型不符时返回零值
func TestClusterAccessors(t *testing.T) {
	m := map[string]any{"m": map[string]any{"k": 1}, "s": "x", "n": 2.5, "i": 3, "b": true, "l": []any{1}}
	assert.Equal(t, map[string]any{"k": 1}, clusterMap(m["m"]))
	assert.Nil(t, clusterMap("x"))
	assert.Equal(t, []any{1}, clusterSlice(m, "l"))
	assert.Nil(t, clusterSlice(m, "s"))
	assert.Equal(t, "x", clusterString(m, "s"))
	assert.Empty(t, clusterString(m, "n"))
	assert.Equal(t, 2.5, clusterNumber(m, "n"))
	assert.Zero(t, clusterNumber(m, "i"), "只认 float64")
	assert.True(t, clusterBool(m, "b"))
	assert.False(t, clusterBool(m, "s"))
}

// TestClusterUsage 无 resource_usage 返回 0
func TestClusterUsage(t *testing.T) {
	assert.Zero(t, clusterUsage(map[string]any{}, "cpu_percent"))
	assert.Equal(t, 12.0, clusterUsage(map[string]any{"resource_usage": map[string]any{"cpu_percent": 12.0}}, "cpu_percent"))
}
