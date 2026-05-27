/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\model\model_graph.go
 * @Description: 接口资产图领域模型：节点、边与概览
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package model

// GraphNode 资产图节点
//
// [EN] Asset graph node.
type GraphNode struct {
	ID     string            `json:"id"`
	Kind   string            `json:"kind"`
	Label  string            `json:"label"`
	Detail string            `json:"detail,omitempty"`
	Meta   map[string]string `json:"meta,omitempty"`
}

// GraphEdge 资产图边
//
// [EN] Asset graph edge.
type GraphEdge struct {
	From string `json:"from"`
	To   string `json:"to"`
	Kind string `json:"kind"`
}

// GraphSummary 资产图概览
//
// [EN] Asset graph summary.
type GraphSummary struct {
	APIs       int `json:"apis"`
	Cases      int `json:"cases"`
	Plans      int `json:"plans"`
	Edges      int `json:"edges"`
	Orphans    int `json:"orphans"`
	DanglingTo int `json:"dangling_edges"`
}

// Graph 资产图结果
//
// [EN] Built asset graph result.
type Graph struct {
	Nodes   []GraphNode  `json:"nodes"`
	Edges   []GraphEdge  `json:"edges"`
	Summary GraphSummary `json:"summary"`
}
