/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\core\graph\graph.go
 * @Description: 接口资产图与执行链路图：接口定义、用例、计划三层节点与引用/依赖/包含关系
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package graph

import (
	"fmt"
	"sort"
	"strings"

	"github.com/kamalyes/go-stress/internal/model"
)

// 节点类型
const (
	KindAPI  = "api"
	KindCase = "case"
	KindPlan = "plan"
)

// 边类型
const (
	EdgeReferences = "references" // 用例引用接口
	EdgeDependsOn  = "depends_on" // 接口依赖接口
	EdgeContains   = "contains"   // 计划包含用例
)

// API 接口输入
type API struct {
	ID        string
	Name      string
	Method    string
	Path      string
	DependsOn []string
}

// CaseAPI 用例内声明的接口
type CaseAPI struct {
	Name      string
	Method    string
	Path      string
	DependsOn []string
}

// Case 用例输入
type Case struct {
	ID   string
	Name string
	APIs []CaseAPI
}

// Plan 计划输入
type Plan struct {
	ID      string
	Name    string
	CaseIDs []string
}

// Input 构图输入
type Input struct {
	APIs  []API
	Cases []Case
	Plans []Plan
}

// Build 构建接口资产图与执行链路图
//
// 用例引用接口按「方法+路径」或「接口名称」匹配定义；匹配不到则落成本地接口节点并标记；
// 计划的阶段用例按 case_id 连接，找不到用例的边记为悬空边
//
// [EN] Builds the asset and execution-chain graph from definitions, cases and plans.
func Build(input Input) model.Graph {
	nodes := map[string]model.GraphNode{}
	edges := map[string]model.GraphEdge{}
	addNode := func(node model.GraphNode) {
		if _, exists := nodes[node.ID]; !exists {
			nodes[node.ID] = node
		}
	}
	addEdge := func(from, to, kind string) {
		if from == "" || to == "" || from == to {
			return
		}
		key := from + "|" + to + "|" + kind
		if _, exists := edges[key]; !exists {
			edges[key] = model.GraphEdge{From: from, To: to, Kind: kind}
		}
	}

	// 接口定义节点：按名称与 方法+路径 建索引，供用例引用匹配
	byName := map[string]string{}
	byRoute := map[string]string{}
	for _, api := range input.APIs {
		id := apiNodeID(api.ID)
		method := strings.ToUpper(strings.TrimSpace(api.Method))
		addNode(model.GraphNode{
			ID:     id,
			Kind:   KindAPI,
			Label:  strings.TrimSpace(method + " " + api.Path),
			Detail: api.Name,
			Meta:   map[string]string{"method": method, "path": api.Path, "name": api.Name},
		})
		if name := strings.ToLower(strings.TrimSpace(api.Name)); name != "" {
			byName[name] = id
		}
		if key := routeKey(method, api.Path); key != "" {
			byRoute[key] = id
		}
	}
	// 接口依赖边
	for _, api := range input.APIs {
		from := apiNodeID(api.ID)
		for _, dep := range api.DependsOn {
			if target, ok := byName[strings.ToLower(strings.TrimSpace(dep))]; ok {
				addEdge(from, target, EdgeDependsOn)
			}
		}
	}

	caseIDs := map[string]bool{}
	for _, c := range input.Cases {
		caseID := caseNodeID(c.ID)
		caseIDs[c.ID] = true
		addNode(model.GraphNode{ID: caseID, Kind: KindCase, Label: c.Name, Meta: map[string]string{"case_id": c.ID}})
		localByName := map[string]string{}
		for _, api := range c.APIs {
			method := strings.ToUpper(strings.TrimSpace(api.Method))
			target := ""
			if id, ok := byRoute[routeKey(method, api.Path)]; ok {
				target = id
			} else if id, ok := byName[strings.ToLower(strings.TrimSpace(api.Name))]; ok {
				target = id
			}
			if target == "" {
				// 用例内接口未命中定义：建本地接口节点，便于看清「用例里有哪些接口」
				localID := fmt.Sprintf("local:%s:%s", c.ID, sanitize(strings.TrimSpace(api.Name+" "+method+" "+api.Path)))
				addNode(model.GraphNode{
					ID:     localID,
					Kind:   KindAPI,
					Label:  strings.TrimSpace(method + " " + api.Path),
					Detail: api.Name + "（未关联接口定义）",
					Meta:   map[string]string{"method": method, "path": api.Path, "name": api.Name, "local": "true"},
				})
				target = localID
				if name := strings.ToLower(strings.TrimSpace(api.Name)); name != "" {
					localByName[name] = localID
				}
			}
			addEdge(caseID, target, EdgeReferences)
		}
		// 用例内接口依赖边
		for _, api := range c.APIs {
			from := ""
			if id, ok := byRoute[routeKey(strings.ToUpper(strings.TrimSpace(api.Method)), api.Path)]; ok {
				from = id
			} else if id, ok := byName[strings.ToLower(strings.TrimSpace(api.Name))]; ok {
				from = id
			} else if id, ok := localByName[strings.ToLower(strings.TrimSpace(api.Name))]; ok {
				from = id
			}
			for _, dep := range api.DependsOn {
				to := ""
				depKey := strings.ToLower(strings.TrimSpace(dep))
				if id, ok := byName[depKey]; ok {
					to = id
				} else if id, ok := localByName[depKey]; ok {
					to = id
				}
				addEdge(from, to, EdgeDependsOn)
			}
		}
	}

	for _, p := range input.Plans {
		planID := planNodeID(p.ID)
		addNode(model.GraphNode{ID: planID, Kind: KindPlan, Label: p.Name, Meta: map[string]string{"plan_id": p.ID}})
		for _, caseID := range p.CaseIDs {
			if !caseIDs[caseID] {
				continue
			}
			addEdge(planID, caseNodeID(caseID), EdgeContains)
		}
	}

	out := model.Graph{Nodes: make([]model.GraphNode, 0, len(nodes)), Edges: make([]model.GraphEdge, 0, len(edges))}
	for _, node := range nodes {
		out.Nodes = append(out.Nodes, node)
	}
	for _, edge := range edges {
		out.Edges = append(out.Edges, edge)
	}
	sort.Slice(out.Nodes, func(i, j int) bool {
		if out.Nodes[i].Kind != out.Nodes[j].Kind {
			return out.Nodes[i].Kind < out.Nodes[j].Kind
		}
		return out.Nodes[i].ID < out.Nodes[j].ID
	})
	sort.Slice(out.Edges, func(i, j int) bool {
		if out.Edges[i].From != out.Edges[j].From {
			return out.Edges[i].From < out.Edges[j].From
		}
		return out.Edges[i].To < out.Edges[j].To
	})
	out.Summary = summarize(out.Nodes, out.Edges)
	return out
}

// summarize 统计节点与边数量、孤立节点与悬空边
func summarize(nodes []model.GraphNode, edges []model.GraphEdge) model.GraphSummary {
	summary := model.GraphSummary{Edges: len(edges)}
	connected := map[string]bool{}
	for _, edge := range edges {
		connected[edge.From] = true
		connected[edge.To] = true
	}
	for _, node := range nodes {
		switch node.Kind {
		case KindAPI:
			summary.APIs++
		case KindCase:
			summary.Cases++
		case KindPlan:
			summary.Plans++
		}
		if !connected[node.ID] {
			summary.Orphans++
		}
	}
	// 悬空边：端点不在节点集合里
	known := make(map[string]bool, len(nodes))
	for _, node := range nodes {
		known[node.ID] = true
	}
	for _, edge := range edges {
		if !known[edge.From] || !known[edge.To] {
			summary.DanglingTo++
		}
	}
	return summary
}

// apiNodeID 接口定义节点 ID
func apiNodeID(id string) string { return "api:" + id }

// caseNodeID 用例节点 ID
func caseNodeID(id string) string { return "case:" + id }

// planNodeID 计划节点 ID
func planNodeID(id string) string { return "plan:" + id }

// routeKey 方法+路径索引键
func routeKey(method, path string) string {
	path = strings.TrimSpace(path)
	if path == "" {
		return ""
	}
	return strings.ToUpper(strings.TrimSpace(method)) + " " + path
}

// sanitize 节点 ID 清洗：去掉空白与分隔符
func sanitize(raw string) string {
	replacer := strings.NewReplacer(" ", "-", "/", "_", "|", "_")
	return strings.Trim(replacer.Replace(raw), "-_")
}
