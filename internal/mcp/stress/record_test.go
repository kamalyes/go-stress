/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 02:20:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 02:20:00
 * @FilePath: \go-stress\mcp\stress\record_test.go
 * @Description: 录制代理工具测试：状态、分析、一键发压
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package stress

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// sampleRecordHAR 录制导出的一段最小 HAR：两个接口，第二个可以压出依赖链
const sampleRecordHAR = `{"log":{"version":"1.2","creator":{"name":"go-stress-recorder","version":"1.0"},"entries":[` +
	`{"startedDateTime":"2026-05-16T00:00:00Z","time":10,` +
	`"request":{"method":"GET","url":"http://example.com/api/items","headers":[{"name":"Accept","value":"application/json"}]},` +
	`"response":{"status":200,"headers":[],"content":{"mimeType":"application/json","text":"{\"id\":7}"}}},` +
	`{"startedDateTime":"2026-05-16T00:00:01Z","time":20,` +
	`"request":{"method":"POST","url":"http://example.com/api/orders","headers":[],` +
	`"postData":{"mimeType":"application/json","text":"{\"item_id\":7}"}},` +
	`"response":{"status":201,"headers":[],"content":{"mimeType":"application/json","text":"{\"ok\":true}"}}}` +
	`]}}`

// fakeRecordMaster 只实现录制与建任务相关接口
type fakeRecordMaster struct {
	mu         sync.Mutex
	startBodys []map[string]any
	tasks      int
}

func (f *fakeRecordMaster) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/record/status":
			_, _ = w.Write([]byte(`{"available":true,"enabled":true,"addr":"127.0.0.1:8899",` +
				`"entries":2,"cert_path":"/tmp/ca.pem","recent":[{"seq":1,"method":"GET","url":"http://example.com/api/items"}]}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/record/start":
			_, _ = w.Write([]byte(`{"available":true,"enabled":true,"addr":"127.0.0.1:8899","entries":0}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/record/snapshot":
			_, _ = w.Write([]byte(sampleRecordHAR))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/tasks":
			f.mu.Lock()
			f.tasks++
			f.mu.Unlock()
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"task_id":"r-1"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/tasks/r-1/start":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			f.mu.Lock()
			f.startBodys = append(f.startBodys, body)
			f.mu.Unlock()
			_, _ = w.Write([]byte(`{"message":"started"}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/v1/tasks/r-1":
			// 直接给终态，waitClusterTask 立刻返回首段指标
			_, _ = w.Write([]byte(`{"id":"r-1","state":"completed","duration":10}`))
		case r.Method == http.MethodGet && r.URL.Path == "/api/realtime/stats":
			_, _ = w.Write([]byte(`{"qps":120,"total_requests":240,"success_rate":99.5,"p95_latency":18}`))
		default:
			http.Error(w, "not found", http.StatusNotFound)
		}
	})
}

// 状态：带上代理地址与最近请求，方便直接告诉用户代理该指哪
func TestRecordStatusTool(t *testing.T) {
	server := httptest.NewServer((&fakeRecordMaster{}).handler())
	defer server.Close()

	registry := newClusterRegistry()
	out := callTool(t, registry, "stress_record", map[string]any{
		"action": "status",
		"master": server.URL,
	})

	assert.Equal(t, server.URL, out["master"])
	assert.EqualValues(t, 2, out["entries"])
	assert.Equal(t, "127.0.0.1:8899", out["proxy"])
	assert.NotEmpty(t, out["recent"])
}

// Master 录制接口返回 {"status": {...}}，解析代理地址/条数时要解包
func TestRecordStatusUnwrapsEnvelope(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"status":{"available":true,"enabled":true,"addr":"127.0.0.1:8899",` +
			`"entries":3,"cert_path":"/tmp/ca.pem","recent":[{"seq":1,"method":"GET","url":"http://example.com/api"}]}}`))
	}))
	defer server.Close()

	out := callTool(t, newClusterRegistry(), "stress_record", map[string]any{
		"action": "status",
		"master": server.URL,
	})
	assert.EqualValues(t, 3, out["entries"])
	assert.Equal(t, "127.0.0.1:8899", out["proxy"])
	assert.Equal(t, true, out["enabled"])
	assert.Equal(t, "/tmp/ca.pem", out["cert_path"])
	assert.NotEmpty(t, out["recent"])
}

// Master 快照接口包了一层 {"har":"..."}，analyze/run 前必须解包，否则永远读到 0 条
func TestRecordAnalyzeUnwrapsSnapshotEnvelope(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/api/v1/record/snapshot":
			_ = json.NewEncoder(w).Encode(map[string]string{"har": sampleRecordHAR})
		default:
			http.Error(w, "not found", http.StatusNotFound)
		}
	}))
	defer server.Close()

	out := callTool(t, newClusterRegistry(), "stress_record", map[string]any{
		"action": "analyze",
		"master": server.URL,
	})
	assert.EqualValues(t, 2, out["steps"])
	assert.NotNil(t, out["analysis"])
}

// 分析：把录到的两条请求转成步骤链
func TestRecordAnalyzeTool(t *testing.T) {
	server := httptest.NewServer((&fakeRecordMaster{}).handler())
	defer server.Close()

	registry := newClusterRegistry()
	out := callTool(t, registry, "stress_record", map[string]any{
		"action": "analyze",
		"master": server.URL,
	})

	assert.EqualValues(t, 2, out["steps"])
	assert.NotNil(t, out["analysis"])
}

// 发压：录制内容转配置后建任务、启动，并把首段指标带回来
func TestRecordRunTool(t *testing.T) {
	fake := &fakeRecordMaster{}
	server := httptest.NewServer(fake.handler())
	defer server.Close()

	registry := newClusterRegistry()
	out := callTool(t, registry, "stress_record", map[string]any{
		"action":       "run",
		"master":       server.URL,
		"concurrency":  3,
		"duration":     "20s",
		"wait_seconds": 1,
	})

	require.Equal(t, "r-1", out["task_id"])
	assert.Contains(t, out["yaml"], "apis:")
	progress, ok := out["progress"].(map[string]any)
	require.True(t, ok, "应带回首段指标")
	assert.Equal(t, "completed", progress["state"])
	assert.EqualValues(t, 120, progress["qps"])

	fake.mu.Lock()
	defer fake.mu.Unlock()
	assert.EqualValues(t, 1, fake.tasks)
}

// dry_run 不建任务
func TestRecordRunDryRun(t *testing.T) {
	fake := &fakeRecordMaster{}
	server := httptest.NewServer(fake.handler())
	defer server.Close()

	registry := newClusterRegistry()
	out := callTool(t, registry, "stress_record", map[string]any{
		"action":  "run",
		"master":  server.URL,
		"dry_run": true,
	})

	assert.Contains(t, out["yaml"], "apis:")
	_, hasTask := out["task_id"]
	assert.False(t, hasTask)

	fake.mu.Lock()
	defer fake.mu.Unlock()
	assert.EqualValues(t, 0, fake.tasks)
}

// 未启用录制代理时，错误信息要告诉用户怎么开
func TestRecordHintOnUnavailable(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "录制代理未启用", http.StatusServiceUnavailable)
	}))
	defer server.Close()

	registry := newClusterRegistry()
	tool, ok := registry.Get("stress_record")
	require.True(t, ok)

	args, err := json.Marshal(map[string]any{"action": "status", "master": server.URL})
	require.NoError(t, err)
	_, err = tool.Call(context.Background(), args)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "GO_STRESS_RECORD_PORT")
}
