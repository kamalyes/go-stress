/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\core\graph\graph_test.go
 * @Description: 接口资产图测试：引用匹配、依赖边、计划链路与孤立/悬空统计
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package graph

import (
	"testing"

	"github.com/kamalyes/go-stress/internal/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestBuildGraph(t *testing.T) {
	g := Build(Input{
		APIs: []API{
			{ID: "def-login", Name: "登录", Method: "POST", Path: "/login"},
			{ID: "def-order", Name: "下单", Method: "POST", Path: "/orders", DependsOn: []string{"登录"}},
			{ID: "def-orphan", Name: "孤立接口", Method: "GET", Path: "/ping"},
		},
		Cases: []Case{
			{
				ID:   "case-1",
				Name: "下单主链路",
				APIs: []CaseAPI{
					{Name: "登录", Method: "POST", Path: "/login"},
					{Name: "下单", Method: "POST", Path: "/orders", DependsOn: []string{"登录"}},
					{Name: "支付", Method: "POST", Path: "/pay"},
				},
			},
		},
		Plans: []Plan{{ID: "plan-1", Name: "日常巡检", CaseIDs: []string{"case-1", "case-missing"}}},
	})

	// 接口定义 3 + 本地接口 1 + 用例 1 + 计划 1
	assert.Equal(t, 4, g.Summary.APIs, "3 个定义 + 1 个用例内未关联定义的本地接口")
	assert.Equal(t, 1, g.Summary.Cases)
	assert.Equal(t, 1, g.Summary.Plans)
	assert.Equal(t, 0, g.Summary.DanglingTo)

	var refs, deps, contains int
	hasPayLocal := false
	for _, edge := range g.Edges {
		switch edge.Kind {
		case EdgeReferences:
			refs++
		case EdgeDependsOn:
			deps++
		case EdgeContains:
			contains++
		}
	}
	assert.Equal(t, 3, refs)
	assert.Equal(t, 1, deps, "定义依赖与用例内依赖指向同一对接口，去重后保留一条")
	assert.Equal(t, 1, contains, "不存在的用例不建边")
	for _, node := range g.Nodes {
		if node.Meta["local"] == "true" {
			hasPayLocal = true
			assert.Contains(t, node.Label, "/pay")
		}
	}
	assert.True(t, hasPayLocal)
	assert.Equal(t, 1, g.Summary.Orphans, "孤立接口没有任何边")
	require.NotEmpty(t, g.Nodes)
}

func TestBuildEmptyAndSelfDependency(t *testing.T) {
	g := Build(Input{})
	assert.Empty(t, g.Nodes)
	assert.Empty(t, g.Edges)
	assert.Equal(t, model.GraphSummary{}, g.Summary)

	g = Build(Input{
		APIs:  []API{{ID: "a", Name: "A", Method: "GET", Path: "/a", DependsOn: []string{"A", "不存在"}}},
		Cases: []Case{{ID: "c", Name: "C"}},
	})
	for _, edge := range g.Edges {
		assert.NotEqual(t, edge.From, edge.To, "自依赖不应建边")
	}
	assert.Equal(t, 0, g.Summary.Edges)
}
