/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-18 10:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-18 10:00:00
 * @FilePath: \go-stress\internal\mcp\stress\quick_test.go
 * @Description: stress_quick_config 测试：快速生成、默认断言、依赖链与错误拦截
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package stress

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestQuickConfigSingleStep(t *testing.T) {
	registry := newClusterRegistry()
	out := callTool(t, registry, "stress_quick_config", map[string]any{
		"name":        "创建订单",
		"host":        "https://api.example.com",
		"headers":     map[string]any{"Authorization": "Bearer {{.token}}"},
		"path":        "/api/orders",
		"method":      "post",
		"body":        map[string]any{"sku": "A-1", "qty": 2},
		"concurrency": 5,
		"requests":    10,
		"qps":         100,
		"thresholds":  map[string]any{"http_req_duration": []string{"p(95)<300"}},
	})

	assert.Equal(t, true, out["ok"])
	assert.Equal(t, "yaml", out["format"])
	assert.Equal(t, "cases/创建订单.yaml", out["suggested_path"])
	yamlText, _ := out["yaml"].(string)
	assert.Contains(t, yamlText, "apis:")
	assert.Contains(t, yamlText, "STATUS_CODE")
	assert.Contains(t, yamlText, "expect: 200")
	assert.Contains(t, yamlText, "application/json")
	assert.Contains(t, yamlText, "target_qps: 100")
	summary, _ := out["summary"].(map[string]any)
	assert.NotNil(t, summary["apis"])
	assert.Equal(t, 100.0, summary["advanced"].(map[string]any)["target_qps"])
}

func TestQuickConfigDependencyChainAndJSON(t *testing.T) {
	registry := newClusterRegistry()
	out := callTool(t, registry, "stress_quick_config", map[string]any{
		"format": "json",
		"steps": []map[string]any{
			{
				"name":   "login",
				"method": "POST",
				"path":   "/api/login",
				"body":   `{"user":"{{.username}}"}`,
				"extractors": []map[string]any{
					{"name": "token", "type": "json-path", "jsonpath": "$.data.token"},
				},
				"verify": []map[string]any{
					{"type": "jsonpath", "jsonpath": "$.code", "operator": "==", "expect": 0},
				},
			},
			{
				"name":        "orders",
				"method":      "GET",
				"path":        "/api/orders",
				"depends_on":  []string{"login"},
				"headers":     map[string]any{"Authorization": "Bearer {{.login.token}}"},
				"status_code": 201,
			},
		},
		"variables": map[string]any{"username": "demo"},
	})

	assert.Equal(t, true, out["ok"])
	jsonText, _ := out["json"].(string)
	assert.Contains(t, jsonText, `"depends_on"`)
	assert.Contains(t, jsonText, `"STATUS_CODE"`)
	assert.Contains(t, jsonText, `"expect": 201`)
	assert.Contains(t, jsonText, "{{.login.token}}")
	assert.Equal(t, "cases/case.json", out["suggested_path"])
}

func TestQuickConfigRejectsBadSteps(t *testing.T) {
	registry := newClusterRegistry()

	dup := callTool(t, registry, "stress_quick_config", map[string]any{
		"steps": []map[string]any{
			{"name": "a", "path": "/a"},
			{"name": "a", "path": "/b"},
		},
	})
	assert.Equal(t, false, dup["ok"])
	assert.Contains(t, dup["error"], "重复")

	missing := callTool(t, registry, "stress_quick_config", map[string]any{
		"steps": []map[string]any{
			{"name": "a", "path": "/a", "depends_on": []string{"nope"}},
		},
	})
	assert.Equal(t, false, missing["ok"])
	assert.Contains(t, missing["error"], "不存在的步骤")

	cycle := callTool(t, registry, "stress_quick_config", map[string]any{
		"steps": []map[string]any{
			{"name": "a", "path": "/a", "depends_on": []string{"b"}},
			{"name": "b", "path": "/b", "depends_on": []string{"a"}},
		},
	})
	assert.Equal(t, false, cycle["ok"])
	assert.Contains(t, cycle["error"], "循环依赖")

	badVerify := callTool(t, registry, "stress_quick_config", map[string]any{
		"steps": []map[string]any{
			{"name": "a", "path": "/a", "verify": []map[string]any{{"type": "custom", "custom": "mine"}}},
		},
	})
	assert.Equal(t, false, badVerify["ok"])
	assert.Contains(t, badVerify["error"], "不支持")

	// 自定义断言未写状态码时仍自动补 200；status_code=0 可关闭
	withVerify := callTool(t, registry, "stress_quick_config", map[string]any{
		"steps": []map[string]any{
			{
				"name": "a", "path": "/a",
				"verify":     []map[string]any{{"jsonpath": "$.code", "expect": 0}},
				"think_time": map[string]any{"type": "uniform", "delay": "100ms", "range": "200ms"},
				"extractors": []map[string]any{
					{"name": "token", "type": "jsonpath", "jsonpath": "$.token", "transforms": []map[string]any{{"function": "trim"}}},
				},
			},
			{"name": "b", "path": "/b", "status_code": 0, "verify": []map[string]any{{"jsonpath": "$.ok", "expect": true}}},
		},
	})
	assert.Equal(t, true, withVerify["ok"], withVerify["error"])
	yamlText := fmt.Sprint(withVerify["yaml"])
	assert.Contains(t, yamlText, "type: STATUS_CODE\n")
	assert.Contains(t, yamlText, "think_time:")
	assert.Contains(t, yamlText, "transforms:")
	assert.NotContains(t, yamlText, "STATUS_CODE\n    expect: 0")
	// 未写 type 但给了 jsonpath 时按 JSONPATH 推断，不能落成带 jsonpath 的 STATUS_CODE
	assert.Contains(t, yamlText, "type: JSONPATH")
}

func TestQuickConfigVerifyTypeInference(t *testing.T) {
	registry := newClusterRegistry()
	out := callTool(t, registry, "stress_quick_config", map[string]any{
		"path": "/api/orders",
		"verify": []map[string]any{
			{"jsonpath": "$.code", "expect": 0},
		},
	})
	assert.Equal(t, true, out["ok"], out["error"])
	yamlText := fmt.Sprint(out["yaml"])
	assert.Contains(t, yamlText, "type: STATUS_CODE")
	assert.Contains(t, yamlText, "type: JSONPATH")
	assert.Contains(t, yamlText, "jsonpath: $.code")
	assert.Contains(t, yamlText, "expect: 200")
}

func TestQuickConfigCSVOptions(t *testing.T) {
	registry := newClusterRegistry()
	out := callTool(t, registry, "stress_quick_config", map[string]any{
		"path": "/api/orders",
		"csv": map[string]any{
			"path":              "data/orders.csv",
			"variables":         []string{"sku", "qty"},
			"sharing":           "worker",
			"recycle":           false,
			"bind_row":          true,
			"ignore_first_line": true,
			"rotate_rows":       2,
		},
	})
	assert.Equal(t, true, out["ok"], out["error"])
	yamlText := fmt.Sprint(out["yaml"])
	assert.Contains(t, yamlText, "recycle: false")
	assert.Contains(t, yamlText, "rotate_rows: 2")
	assert.Contains(t, yamlText, "sharing: worker")

	negative := callTool(t, registry, "stress_quick_config", map[string]any{
		"path": "/api/orders",
		"csv":  map[string]any{"path": "data/orders.csv", "rotate_rows": -1},
	})
	assert.Equal(t, false, negative["ok"])
	assert.Contains(t, negative["error"], "rotate_rows")
}
