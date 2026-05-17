/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\core\flow\validate.go
 * @Description: 流程 IR 结构校验：节点配置、依赖引用、环路与布局
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package flow

import (
	"fmt"
	"sort"
	"strings"

	consolepb "github.com/kamalyes/go-stress/apis/console"
)

// Validate 校验流程 IR，返回全部问题（空表示通过）
//
// [EN] Validates flow IR and returns every issue found (empty means valid).
func Validate(flow *consolepb.Flow) []*consolepb.FlowIssue {
	return validateFlow(flow, nil, 0)
}

func validateFlow(flow *consolepb.Flow, prefix []string, depth int) []*consolepb.FlowIssue {
	if flow == nil {
		return []*consolepb.FlowIssue{{Message: "流程为空"}}
	}
	if depth > 8 {
		return []*consolepb.FlowIssue{{Message: "子流程嵌套层级过深"}}
	}
	var issues []*consolepb.FlowIssue
	add := func(nodeID, field, message string) {
		id := strings.Join(append(append([]string(nil), prefix...), nodeID), "/")
		issues = append(issues, &consolepb.FlowIssue{NodeId: id, Field: field, Message: message})
	}

	layout := flow.GetLayout()
	if layout != "" && layout != "apis" && layout != "single" {
		add("", "layout", fmt.Sprintf("不支持的布局 %q（可选 apis / single）", layout))
	}

	// 节点 ID 唯一且非空
	seenID := map[string]bool{}
	for _, node := range flow.GetNodes() {
		if node == nil {
			add("", "nodes", "存在空节点")
			continue
		}
		id := strings.TrimSpace(node.GetId())
		if id == "" {
			add("", "nodes", "节点缺少 ID")
			continue
		}
		if seenID[id] {
			add(id, "id", fmt.Sprintf("节点 ID 重复: %s", id))
		}
		seenID[id] = true
	}

	// 变量名唯一
	if _, err := mapFromVariables(flow.GetVariables()); err != nil {
		add("", "variables", err.Error())
	}

	requestCount := 0
	requestNames := map[string]string{}
	for _, node := range flow.GetNodes() {
		if node == nil || strings.TrimSpace(node.GetId()) == "" {
			continue
		}
		id := node.GetId()
		if node.GetType() == consolepb.FlowNodeType_FLOW_NODE_TYPE_UNSPECIFIED {
			add(id, "type", "节点类型未设置")
			continue
		}
		if isRequestType(node.GetType()) {
			requestCount++
			if _, err := requestConfigOfTypedNode(node); err != nil {
				add(id, "config", err.Error())
			} else {
				name := compileName(node)
				if other, dup := requestNames[name]; dup {
					add(id, "name", fmt.Sprintf("接口名重复: %s（与节点 %s 冲突）", name, other))
				} else {
					requestNames[name] = id
				}
			}
		} else if msg := checkNonRequestNode(node); msg != "" {
			add(id, "config", msg)
		}
	}

	if len(flow.GetNodes()) == 0 {
		add("", "nodes", "流程没有任何节点")
	}
	if layout == "single" && requestCount != 1 {
		add("", "layout", fmt.Sprintf("single 布局必须且只能包含一个请求节点，当前 %d 个", requestCount))
	}

	// 依赖引用检查（depends_on 与边）
	for _, node := range flow.GetNodes() {
		if node == nil {
			continue
		}
		for _, dep := range node.GetDependsOn() {
			if strings.TrimSpace(dep) == "" {
				add(node.GetId(), "depends_on", "依赖不能为空")
				continue
			}
			target, ok := findNode(flow.GetNodes(), dep)
			if !ok {
				add(node.GetId(), "depends_on", fmt.Sprintf("依赖的节点 %s 不存在", dep))
				continue
			}
			if target.GetId() == node.GetId() {
				add(node.GetId(), "depends_on", fmt.Sprintf("节点 %s 不能依赖自身", node.GetId()))
			}
		}
	}
	seenEdge := map[string]bool{}
	for i, edge := range flow.GetEdges() {
		if edge == nil {
			add("", "edges", fmt.Sprintf("第 %d 条边为空", i+1))
			continue
		}
		from, okFrom := findNode(flow.GetNodes(), edge.GetFrom())
		to, okTo := findNode(flow.GetNodes(), edge.GetTo())
		if !okFrom {
			add("", "edges", fmt.Sprintf("边起点 %s 不存在", edge.GetFrom()))
		}
		if !okTo {
			add("", "edges", fmt.Sprintf("边终点 %s 不存在", edge.GetTo()))
		}
		if !okFrom || !okTo {
			continue
		}
		if from.GetId() == to.GetId() {
			add(to.GetId(), "edges", fmt.Sprintf("节点 %s 不能连向自身", to.GetId()))
			continue
		}
		key := from.GetId() + "->" + to.GetId()
		if seenEdge[key] {
			add(to.GetId(), "edges", fmt.Sprintf("重复的边: %s -> %s", from.GetId(), to.GetId()))
		}
		seenEdge[key] = true
	}

	// 环路检测
	issues = append(issues, checkCycles(flow, prefix)...)

	// 子流程递归校验
	for _, node := range flow.GetNodes() {
		if node == nil || node.GetType() != consolepb.FlowNodeType_FLOW_NODE_TYPE_SUBFLOW {
			continue
		}
		if sub := node.GetSubflow(); sub != nil && sub.GetFlow() != nil {
			issues = append(issues, validateFlow(sub.GetFlow(), append(append([]string(nil), prefix...), node.GetId()), depth+1)...)
		}
	}
	return issues
}

func checkNonRequestNode(node *consolepb.FlowNode) string {
	switch node.GetType() {
	case consolepb.FlowNodeType_FLOW_NODE_TYPE_WAIT:
		cfg, ok := node.GetConfig().(*consolepb.FlowNode_Wait)
		if !ok || cfg.Wait == nil {
			return "WAIT 节点缺少 wait 配置"
		}
		if durOf(cfg.Wait.GetDuration()) <= 0 {
			return "WAIT 节点的等待时长必须大于 0"
		}
	case consolepb.FlowNodeType_FLOW_NODE_TYPE_SCRIPT:
		cfg, ok := node.GetConfig().(*consolepb.FlowNode_Script)
		if !ok || cfg.Script == nil {
			return "SCRIPT 节点缺少 script 配置"
		}
	case consolepb.FlowNodeType_FLOW_NODE_TYPE_EXTRACT:
		cfg, ok := node.GetConfig().(*consolepb.FlowNode_Extract)
		if !ok || cfg.Extract == nil {
			return "EXTRACT 节点缺少 extract 配置"
		}
		if strings.TrimSpace(cfg.Extract.GetName()) == "" {
			return "EXTRACT 节点缺少提取变量名"
		}
	case consolepb.FlowNodeType_FLOW_NODE_TYPE_ASSERT:
		cfg, ok := node.GetConfig().(*consolepb.FlowNode_Assert)
		if !ok || cfg.Assert == nil {
			return "ASSERT 节点缺少 assert 配置"
		}
		if len(cfg.Assert.GetRules()) == 0 {
			return "ASSERT 节点至少需要一条断言规则"
		}
		for i, rule := range cfg.Assert.GetRules() {
			if rule == nil || strings.TrimSpace(rule.GetType()) == "" {
				return fmt.Sprintf("ASSERT 第 %d 条断言缺少 type", i+1)
			}
		}
	case consolepb.FlowNodeType_FLOW_NODE_TYPE_SET_VARIABLE:
		cfg, ok := node.GetConfig().(*consolepb.FlowNode_SetVariable)
		if !ok || cfg.SetVariable == nil {
			return "SET_VARIABLE 节点缺少 set_variable 配置"
		}
		if len(cfg.SetVariable.GetVariables()) == 0 {
			return "SET_VARIABLE 节点至少需要一个变量"
		}
		if _, err := mapFromVariables(cfg.SetVariable.GetVariables()); err != nil {
			return err.Error()
		}
	case consolepb.FlowNodeType_FLOW_NODE_TYPE_LOOP:
		cfg, ok := node.GetConfig().(*consolepb.FlowNode_Loop)
		if !ok || cfg.Loop == nil {
			return "LOOP 节点缺少 loop 配置"
		}
		if cfg.Loop.GetTimes() <= 0 {
			return "LOOP 节点的循环次数必须大于 0"
		}
	case consolepb.FlowNodeType_FLOW_NODE_TYPE_BRANCH:
		cfg, ok := node.GetConfig().(*consolepb.FlowNode_Branch)
		if !ok || cfg.Branch == nil {
			return "BRANCH 节点缺少 branch 配置"
		}
		if strings.TrimSpace(cfg.Branch.GetCondition()) == "" {
			return "BRANCH 节点缺少条件表达式"
		}
	case consolepb.FlowNodeType_FLOW_NODE_TYPE_PARALLEL:
		cfg, ok := node.GetConfig().(*consolepb.FlowNode_Parallel)
		if !ok || cfg.Parallel == nil {
			return "PARALLEL 节点缺少 parallel 配置"
		}
		if cfg.Parallel.GetConcurrency() < 0 {
			return "PARALLEL 节点的并行度不能为负数"
		}
	case consolepb.FlowNodeType_FLOW_NODE_TYPE_ONCE:
		if node.GetConfig() != nil {
			if _, ok := node.GetConfig().(*consolepb.FlowNode_Once); !ok {
				return "ONCE 节点的配置类型不匹配"
			}
		}
	case consolepb.FlowNodeType_FLOW_NODE_TYPE_SUBFLOW:
		cfg, ok := node.GetConfig().(*consolepb.FlowNode_Subflow)
		if !ok || cfg.Subflow == nil {
			return "SUBFLOW 节点缺少 subflow 配置"
		}
		if strings.TrimSpace(cfg.Subflow.GetFlowId()) == "" && cfg.Subflow.GetFlow() == nil {
			return "SUBFLOW 节点需要 flow_id 或内嵌 flow"
		}
	case consolepb.FlowNodeType_FLOW_NODE_TYPE_CHAOS_INJECT:
		cfg, ok := node.GetConfig().(*consolepb.FlowNode_Chaos)
		if !ok || cfg.Chaos == nil {
			return "CHAOS_INJECT 节点缺少 chaos 配置"
		}
	default:
		return fmt.Sprintf("不支持的节点类型: %s", node.GetType())
	}
	return ""
}

func checkCycles(flow *consolepb.Flow, prefix []string) []*consolepb.FlowIssue {
	nodes := flow.GetNodes()
	deps := make(map[string][]string, len(nodes))
	ids := make([]string, 0, len(nodes))
	for _, node := range nodes {
		if node == nil || strings.TrimSpace(node.GetId()) == "" {
			continue
		}
		id := node.GetId()
		ids = append(ids, id)
		deps[id] = effectiveDeps(flow, node)
	}
	state := map[string]int{} // 0 未访问 1 访问中 2 完成
	var path []string
	var issues []*consolepb.FlowIssue
	reported := false

	var visit func(id string) bool
	visit = func(id string) bool {
		switch state[id] {
		case 1:
			if !reported {
				reported = true
				start := 0
				for i, item := range path {
					if item == id {
						start = i
						break
					}
				}
				cycle := append(append([]string(nil), path[start:]...), id)
				full := strings.Join(append(append([]string(nil), prefix...), id), "/")
				issues = append(issues, &consolepb.FlowIssue{
					NodeId:  full,
					Field:   "depends_on",
					Message: "检测到循环依赖: " + strings.Join(cycle, " -> "),
				})
			}
			return true
		case 2:
			return false
		}
		state[id] = 1
		path = append(path, id)
		for _, dep := range deps[id] {
			if _, ok := deps[dep]; !ok {
				continue
			}
			if visit(dep) {
				path = path[:len(path)-1]
				return true
			}
		}
		path = path[:len(path)-1]
		state[id] = 2
		return false
	}
	sort.Strings(ids)
	for _, id := range ids {
		if state[id] == 0 {
			visit(id)
		}
	}
	return issues
}

// issuesError 把校验问题拼成一个错误
//
// [EN] Joins validation issues into a single error.
func issuesError(issues []*consolepb.FlowIssue) error {
	if len(issues) == 0 {
		return nil
	}
	parts := make([]string, 0, len(issues))
	for _, issue := range issues {
		if issue.GetNodeId() != "" {
			parts = append(parts, fmt.Sprintf("%s(%s): %s", issue.GetNodeId(), issue.GetField(), issue.GetMessage()))
			continue
		}
		parts = append(parts, issue.GetMessage())
	}
	return fmt.Errorf("%s", strings.Join(parts, "；"))
}
