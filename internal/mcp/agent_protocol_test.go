package mcp

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/kamalyes/go-logger"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func callJSON(t *testing.T, server *Server, name, args string) map[string]any {
	t.Helper()
	text, isErr, err := server.CallTool(context.Background(), name, json.RawMessage(args))
	require.NoError(t, err)
	require.False(t, isErr, text)
	var out map[string]any
	require.NoError(t, json.Unmarshal([]byte(text), &out))
	return out
}

func TestWorkflowProfilesComplete(t *testing.T) {
	// 每条内置工作流都要有识别画像，否则 workflow_match 的召回会出现盲区
	raw := callJSON(t, NewServer(logger.NewEmptyLogger(), "test"), "workflow_list", `{}`)
	workflows := raw["workflows"].([]any)
	require.GreaterOrEqual(t, len(workflows), 10)
	for _, item := range workflows {
		workflow := item.(map[string]any)
		id, _ := workflow["id"].(string)
		assert.NotEmpty(t, id)
		assert.NotEmpty(t, workflow["category"], id)
		keywords, _ := workflow["keywords"].([]any)
		assert.NotEmpty(t, keywords, id+" 缺 keywords")
		aliases, _ := workflow["aliases"].([]any)
		assert.NotEmpty(t, aliases, id+" 缺 aliases")
	}
	assert.Equal(t, "agent/v1", raw["schema_version"])
	assert.Equal(t, "workflow_list", raw["kind"])
}

func TestWorkflowMatchScenarios(t *testing.T) {
	server := NewServer(logger.NewEmptyLogger(), "test")
	cases := []struct {
		name       string
		query      string
		wantID     string
		wantConfid string
	}{
		{
			name:       "HAR 资产优先识别为导入",
			query:      "帮我把浏览器导出的 HAR 做成多步骤压测",
			wantID:     "har_to_case",
			wantConfid: "high",
		},
		{
			name:       "curl 含 login 路径仍识别为 curl 导入",
			query:      "curl -X POST https://api.example.com/login -d '{}'",
			wantID:     "curl_to_case",
			wantConfid: "high",
		},
		{
			name:       "报告归因",
			query:      "上次压测报告里 P95 很高，为什么不达标",
			wantID:     "diagnose_run",
			wantConfid: "high",
		},
		{
			name:       "登录依赖链",
			query:      "先登录拿 token，再压下单接口，token 要提取到变量",
			wantID:     "login_chain",
			wantConfid: "high",
		},
		{
			name:       "JMeter 迁移",
			query:      "把 .jmx 文件迁移成 go-stress 配置",
			wantID:     "jmeter_to_case",
			wantConfid: "high",
		},
		{
			name:       "Swagger 批量导入",
			query:      "swagger 文档批量生成接口用例",
			wantID:     "swagger_import",
			wantConfid: "high",
		},
		{
			name:       "集群放大",
			query:      "集群 35 个 slave 一起放大并发压测",
			wantID:     "cluster_load",
			wantConfid: "high",
		},
		{
			name:   "从零写用例兜底",
			query:  "帮我写一个下单接口的压测用例",
			wantID: "write_case",
		},
		{
			name:   "写用例附带领试跑仍识别为从零编写",
			query:  "帮我写一个下单接口的压测用例，先小流量试跑",
			wantID: "write_case",
		},
		{
			name:   "明确工作流 id 直接命中",
			query:  "按 login_chain 做",
			wantID: "login_chain",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			args, err := json.Marshal(map[string]any{"query": tc.query})
			require.NoError(t, err)
			out := callJSON(t, server, "workflow_match", string(args))
			assert.Equal(t, "agent/v1", out["schema_version"])
			assert.Equal(t, "workflow_match", out["kind"])
			recommended, ok := out["recommended"].(map[string]any)
			require.True(t, ok, "expected recommended for %q, got %v", tc.query, out)
			assert.Equal(t, tc.wantID, recommended["id"])
			assert.NotEmpty(t, recommended["reason"])
			assert.NotEmpty(t, recommended["matched_keywords"])
			if tc.wantConfid != "" {
				assert.Equal(t, tc.wantConfid, recommended["confidence"])
			}
		})
	}
}

func TestWorkflowMatchLowConfidenceAndPlan(t *testing.T) {
	server := NewServer(logger.NewEmptyLogger(), "test")

	out := callJSON(t, server, "workflow_match", `{"query":"你好，今天天气怎么样"}`)
	assert.Nil(t, out["recommended"])
	assert.Equal(t, "low", out["confidence"])
	assert.NotEmpty(t, out["hint"])

	out = callJSON(t, server, "workflow_match", `{"query":"把浏览器导出的 HAR 做成压测","include_plan":true}`)
	recommended, ok := out["recommended"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, "har_to_case", recommended["id"])
	template, ok := out["plan_template"].(map[string]any)
	require.True(t, ok)
	items, _ := template["items"].([]any)
	assert.GreaterOrEqual(t, len(items), 3)

	// 别名也能直接读取工作流
	detail := callJSON(t, server, "workflow_get", `{"id":"登录链路"}`)
	workflow := detail["workflow"].(map[string]any)
	assert.Equal(t, "login_chain", workflow["id"])
	assert.Equal(t, "agent/v1", detail["schema_version"])
}

func TestToolMetadataAnnotations(t *testing.T) {
	server := NewServer(logger.NewEmptyLogger(), "test")
	specs := map[string]ToolSpec{}
	for _, spec := range server.Specs() {
		specs[spec.Name] = spec
	}

	// 只读工具：可直接由 Agent 调用
	schema, ok := specs["stress_config_schema"]
	require.True(t, ok)
	assert.Equal(t, "配置字段说明", schema.Title)
	assert.Equal(t, true, schema.Annotations["readOnlyHint"])
	assert.Equal(t, false, schema.Annotations["destructiveHint"])
	assert.Equal(t, true, schema.Annotations["idempotentHint"])

	// 写工具：标记非只读与破坏性
	shell, ok := specs["shell_run"]
	require.True(t, ok)
	assert.Equal(t, false, shell.Annotations["readOnlyHint"])
	assert.Equal(t, true, shell.Annotations["destructiveHint"])
	assert.Equal(t, false, shell.Annotations["idempotentHint"])
	assert.Equal(t, true, shell.Annotations["openWorldHint"])

	// 工作流识别工具必须可被发现且只读
	if _, ok := specs["workflow_match"]; !ok {
		t.Fatalf("workflow_match 未注册")
	}
	assert.Equal(t, true, specs["workflow_match"].Annotations["readOnlyHint"])

	// tools/list 也要带上 title 与 annotations，方便外部 MCP 客户端识别
	ts := newTestServer(t)
	list := rpc(t, ts, 5, "tools/list", map[string]any{})
	tools := list["result"].(map[string]any)["tools"].([]any)
	found := false
	for _, item := range tools {
		tool := item.(map[string]any)
		if tool["name"] != "workflow_match" {
			continue
		}
		found = true
		assert.Equal(t, "识别匹配工作流", tool["title"])
		annotations, ok := tool["annotations"].(map[string]any)
		require.True(t, ok)
		assert.Equal(t, true, annotations["readOnlyHint"])
	}
	assert.True(t, found)
}
