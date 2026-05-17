/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 01:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 01:00:00
 * @FilePath: \go-stress\mcp\stress\import_run_test.go
 * @Description: 自动识别导入并建任务工具测试：格式识别、dry_run 转换、建任务并启动
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package stress

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const sampleYAMLConfig = `concurrency: 1
requests: 1
duration: 1s
apis:
  - name: ping
    url: http://127.0.0.1:1/ping
    method: GET
`

// 内容格式识别：HAR / JMX / JSON / curl / YAML 各走各的分支，显式指定优先
func TestDetectImportFormat(t *testing.T) {
	cases := []struct {
		name      string
		text      string
		requested string
		want      string
	}{
		{"HAR 自动识别", `{"log":{"entries":[{"request":{"url":"http://x"}}]}}`, "", "har"},
		{"JMX 自动识别", `<?xml version="1.0"?><jmeterTestPlan version="1.2"></jmeterTestPlan>`, "", "jmx"},
		{"JSON 配置", `{"concurrency":1}`, "", "json"},
		{"curl", `curl -X GET http://x`, "", "curl"},
		{"YAML", "concurrency: 1\napis: []\n", "", "yaml"},
		{"显式指定优先", "concurrency: 1", "yaml", "yaml"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, detectImportFormat(tc.text, tc.requested))
		})
	}
}

// dry_run 只转换不建任务：返回格式、YAML 与摘要
func TestImportRunDryRun(t *testing.T) {
	registry := newClusterRegistry()
	out := callTool(t, registry, "stress_import_run", map[string]any{
		"content": sampleYAMLConfig,
		"dry_run": true,
	})

	assert.Equal(t, "yaml", out["format"])
	assert.Contains(t, out["yaml"], "apis:")
	assert.Contains(t, out["summary"], "concurrency")
	_, hasTask := out["task_id"]
	assert.False(t, hasTask, "dry_run 不应创建任务")
}

// 默认行为：识别 YAML → 在 Master 建任务 → 立刻启动，并透传 Slave 选择
func TestImportRunCreatesAndStartsTask(t *testing.T) {
	fake := &fakeImportMaster{}
	server := httptest.NewServer(fake.handler())
	defer server.Close()

	registry := newClusterRegistry()
	out := callTool(t, registry, "stress_import_run", map[string]any{
		"content": sampleYAMLConfig,
		"master":  server.URL,
		"slaves":  []string{"node-1"},
	})

	require.Equal(t, "t-import", out["task_id"])
	assert.Equal(t, "yaml", out["format"])

	fake.mu.Lock()
	defer fake.mu.Unlock()
	assert.Contains(t, fake.configBody, "apis:")
	assert.Equal(t, []any{"node-1"}, fake.startBody["slave_ids"])
}

// fakeImportMaster 只实现建任务与启动两个接口
type fakeImportMaster struct {
	mu         sync.Mutex
	configBody string
	startBody  map[string]any
}

func (f *fakeImportMaster) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/tasks":
			var body struct {
				ConfigFile string `json:"config_file"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			f.mu.Lock()
			f.configBody = body.ConfigFile
			f.mu.Unlock()
			w.WriteHeader(http.StatusCreated)
			_, _ = w.Write([]byte(`{"task_id":"t-import"}`))
		case r.Method == http.MethodPost && r.URL.Path == "/api/v1/tasks/t-import/start":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			f.mu.Lock()
			f.startBody = body
			f.mu.Unlock()
			_, _ = w.Write([]byte(`{"message":"started"}`))
		default:
			http.Error(w, "not found", http.StatusNotFound)
		}
	})
}
