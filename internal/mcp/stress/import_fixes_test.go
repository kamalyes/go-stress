package stress

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestParseCurlDefaultsValidate curl 转换结果必须自带可运行的最小负载参数，
// 否则用户拿返回的 YAML 直接 validate / 建任务会被并发数校验拒绝
func TestParseCurlDefaultsValidate(t *testing.T) {
	registry := newClusterRegistry()
	out := callTool(t, registry, "stress_parse_curl", map[string]any{
		"curl": "curl -X POST 'https://api.example.com/v1/orders' -H 'Content-Type: application/json' -d '{\"id\":1}'",
	})
	yamlText, _ := out["yaml"].(string)
	require.NotEmpty(t, yamlText)
	assert.Contains(t, yamlText, "concurrency: 1")
	assert.Contains(t, yamlText, "requests: 1")

	validated := callTool(t, registry, "stress_validate_config", map[string]any{"config": yamlText})
	assert.Equal(t, true, validated["ok"], "curl 产物应通过配置校验")
}

// TestImportRunCurlSingleTarget single-request 配置没有 apis 字段，
// stress_import_run 不能误判为「没有可用接口」，摘要也要带上 url 与默认并发。
func TestImportRunCurlSingleTarget(t *testing.T) {
	registry := newClusterRegistry()
	out := callTool(t, registry, "stress_import_run", map[string]any{
		"content": "curl -X GET https://api.example.com/v1/ping",
		"format":  "curl",
		"dry_run": true,
	})
	assert.Nil(t, out["error"], "curl 单请求配置不应被判为没有可用接口")
	summary, _ := out["summary"].(map[string]any)
	require.NotNil(t, summary)
	assert.Equal(t, "https://api.example.com/v1/ping", summary["url"])
	assert.EqualValues(t, 1, summary["concurrency"])
	assert.EqualValues(t, 1, summary["requests"])

	yamlText, _ := out["yaml"].(string)
	validated := callTool(t, registry, "stress_validate_config", map[string]any{"config": yamlText})
	assert.Equal(t, true, validated["ok"])
}

// TestSchemasDoNotRequireOptionalFields 校验声明与实现一致：
// HAR 变量可省略、stress_record 的 action 有默认 status，都不应列入 required。
func TestSchemasDoNotRequireOptionalFields(t *testing.T) {
	registry := newClusterRegistry()
	for name, forbidden := range map[string]string{
		"stress_har_build_config": "variables",
		"stress_record":           "action",
	} {
		tool, ok := registry.Get(name)
		require.True(t, ok, "缺少工具 %s", name)
		required := map[string]bool{}
		switch list := tool.InputSchema["required"].(type) {
		case []string:
			for _, field := range list {
				required[field] = true
			}
		case []any:
			for _, field := range list {
				if text, isText := field.(string); isText {
					required[text] = true
				}
			}
		}
		assert.False(t, required[forbidden], "%s 不应要求 %s", name, forbidden)
	}
}
