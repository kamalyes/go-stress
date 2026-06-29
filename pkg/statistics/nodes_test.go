/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 21:40:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 21:40:00
 * @FilePath: \go-stress\pkg\statistics\nodes_test.go
 * @Description: 节点对比：每个节点与其他节点的中位数比，慢、错多、过载、发压少各自点名
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package statistics

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func node(id string, req uint64, succ, p95 float64) NodeStat {
	return NodeStat{ID: id, Requests: req, SuccessRate: succ, P95Ms: p95}
}

func TestFinalizeNodesFlagsOutliers(t *testing.T) {
	nodes := FinalizeNodes([]NodeStat{
		node("d", 1000, 100, 40),
		node("a", 1000, 100, 40),
		node("b", 1000, 100, 120), // 慢：120 > 40×1.5 且高出 80ms
		node("c", 1000, 90, 42),   // 失败率高出 10 个百分点
		node("e", 300, 100, 41),   // 只发了平均的 3 成多
	})
	require.Len(t, nodes, 5)
	assert.Equal(t, "a", nodes[0].ID, "按 ID 排序")
	byID := map[string]NodeStat{}
	for _, n := range nodes {
		byID[n.ID] = n
	}
	assert.Equal(t, []string{NodeIssueSlow}, byID["b"].Issues)
	assert.Equal(t, []string{NodeIssueErrors}, byID["c"].Issues)
	assert.Equal(t, []string{NodeIssueLight}, byID["e"].Issues)
	assert.Empty(t, byID["a"].Issues)
	assert.InDelta(t, 1000.0/4300*100, byID["a"].Share, 0.01)

	bad := NodeIssuesOf(nodes)
	assert.Len(t, bad, 3)
}

func TestFinalizeNodesSmallGapAndOverload(t *testing.T) {
	// 3ms 对 5ms：倍数够了但只差 2ms，不算慢
	nodes := FinalizeNodes([]NodeStat{node("a", 100, 100, 3), node("b", 100, 100, 5), node("c", 100, 100, 3)})
	for _, n := range nodes {
		assert.Empty(t, n.Issues, n.ID)
	}

	over := node("b", 100, 100, 3)
	over.Overloaded = true
	nodes = FinalizeNodes([]NodeStat{node("a", 100, 100, 3), over})
	assert.Equal(t, []string{NodeIssueOverloaded}, nodes[1].Issues)

	assert.Nil(t, FinalizeNodes([]NodeStat{node("a", 100, 100, 3)}), "单节点没有可比性")
}
