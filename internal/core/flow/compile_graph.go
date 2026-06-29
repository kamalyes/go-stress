/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\core\flow\compile_graph.go
 * @Description: 节点上下文、拓扑排序与子流程展开
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package flow

import (
	"fmt"
	"strings"

	consolepb "github.com/kamalyes/go-stress/apis/console"
	"google.golang.org/protobuf/proto"
)

func computeNodeContexts(flow *consolepb.Flow, nodes []*consolepb.FlowNode, deps map[string][]string) (map[string]execCtx, error) {
	order, err := topoOrder(nodes, deps)
	if err != nil {
		return nil, err
	}
	nodeCtx := map[string]execCtx{}
	outCtx := map[string]execCtx{}
	for _, node := range order {
		id := node.GetId()
		inherited := execCtx{repeat: 1}
		repeatSet := false
		var conds []string
		for _, dep := range deps[id] {
			predOut, ok := outCtx[dep]
			if !ok {
				continue
			}
			if predOut.once {
				inherited.once = true
			}
			if predOut.repeat > 0 {
				if !repeatSet {
					inherited.repeat = predOut.repeat
					repeatSet = true
				} else if inherited.repeat != predOut.repeat {
					return nil, fmt.Errorf("节点 %s 的上游循环次数不一致，第一版不支持该组合", id)
				}
			}
			for _, cond := range predOut.conds {
				if err := mergeCond(&conds, cond); err != nil {
					return nil, fmt.Errorf("节点 %s 收到多个条件，第一版不支持条件组合", id)
				}
			}
			for _, cond := range incomingEdgeCondition(flow, dep, id) {
				if err := mergeCond(&conds, cond); err != nil {
					return nil, fmt.Errorf("节点 %s 收到多个条件，第一版不支持条件组合", id)
				}
			}
		}
		inherited.conds = conds
		nodeCtx[id] = inherited

		out := inherited
		outCond := append([]string(nil), inherited.conds...)
		if own := strings.TrimSpace(node.GetCondition()); own != "" && !isRequestType(node.GetType()) {
			if err := mergeCond(&outCond, own); err != nil {
				return nil, fmt.Errorf("节点 %s 同时配置了自身条件与上游条件，第一版不支持条件组合", id)
			}
		}
		switch node.GetType() {
		case consolepb.FlowNodeType_FLOW_NODE_TYPE_LOOP:
			times := int(node.GetLoop().GetTimes())
			if times > 0 {
				if out.repeat <= 0 {
					out.repeat = 1
				}
				out.repeat *= times
			}
		case consolepb.FlowNodeType_FLOW_NODE_TYPE_ONCE:
			out.once = true
		case consolepb.FlowNodeType_FLOW_NODE_TYPE_BRANCH:
			if err := mergeCond(&outCond, node.GetBranch().GetCondition()); err != nil {
				return nil, fmt.Errorf("节点 %s 同时配置了上游条件与分支条件，第一版不支持条件组合", id)
			}
		}
		out.conds = outCond
		outCtx[id] = out
	}
	return nodeCtx, nil
}

func mergeCond(conds *[]string, cond string) error {
	cond = strings.TrimSpace(cond)
	if cond == "" {
		return nil
	}
	for _, existing := range *conds {
		if existing == cond {
			return nil
		}
	}
	if len(*conds) > 0 {
		return fmt.Errorf("条件冲突")
	}
	*conds = append(*conds, cond)
	return nil
}

func topoOrder(nodes []*consolepb.FlowNode, deps map[string][]string) ([]*consolepb.FlowNode, error) {
	done := map[string]bool{}
	order := make([]*consolepb.FlowNode, 0, len(nodes))
	for len(order) < len(nodes) {
		progressed := false
		for _, node := range nodes {
			id := node.GetId()
			if done[id] {
				continue
			}
			ready := true
			for _, dep := range deps[id] {
				if _, known := deps[dep]; known && !done[dep] {
					ready = false
					break
				}
			}
			if ready {
				done[id] = true
				order = append(order, node)
				progressed = true
			}
		}
		if !progressed {
			return nil, fmt.Errorf("流程存在循环依赖，无法编译")
		}
	}
	return order, nil
}

// nearestUpstreamRequests 找到最近的请求类上游节点（穿透控制块与动作块）
//
// [EN] Finds the nearest upstream request nodes, traversing through control and action blocks.
func nearestUpstreamRequests(startID string, deps map[string][]string, byID map[string]*consolepb.FlowNode) []string {
	seen := map[string]bool{}
	var out []string
	var walk func(depID string)
	walk = func(depID string) {
		if depID == "" || seen[depID] {
			return
		}
		seen[depID] = true
		node := byID[depID]
		if node == nil {
			return
		}
		if isRequestType(node.GetType()) {
			out = append(out, depID)
			return
		}
		for _, upstream := range deps[depID] {
			walk(upstream)
		}
	}
	for _, dep := range deps[startID] {
		walk(dep)
	}
	return out
}

// expandSubflows 内联展开子流程节点：子节点加 `<子流程节点ID>/` 前缀并重连上下游
//
// [EN] Inlines subflow nodes: child nodes are prefixed with `<subflowNodeID>/` and rewired.
func expandSubflows(flow *consolepb.Flow) (*consolepb.Flow, error) {
	out, inlined, err := inlineSubflows(flow)
	if err != nil {
		return nil, err
	}
	for _, node := range out.GetNodes() {
		if node == nil || node.GetType() != consolepb.FlowNodeType_FLOW_NODE_TYPE_SUBFLOW || inlined[node.GetId()] {
			continue
		}
		sub := node.GetSubflow()
		if sub == nil {
			return nil, fmt.Errorf("SUBFLOW 节点 %s 缺少配置", node.GetId())
		}
		if sub.GetFlowId() != "" {
			return nil, fmt.Errorf("子流程 %s 未解析：编译时请在 SUBFLOW 节点内嵌 flow 定义", sub.GetFlowId())
		}
		return nil, fmt.Errorf("SUBFLOW 节点 %s 缺少内嵌 flow 定义", node.GetId())
	}
	return out, nil
}

// inlineSubflows 递归展开任意深度的子流程，返回展开结果与已展开 SUBFLOW 节点 ID（含内层加前缀后的 ID）
func inlineSubflows(flow *consolepb.Flow) (*consolepb.Flow, map[string]bool, error) {
	out := proto.Clone(flow).(*consolepb.Flow)
	inlined := map[string]bool{}
	for {
		var sf *consolepb.FlowNode
		for _, node := range out.GetNodes() {
			if node != nil && node.GetType() == consolepb.FlowNodeType_FLOW_NODE_TYPE_SUBFLOW && node.GetSubflow().GetFlow() != nil {
				sf = node
				break
			}
		}
		if sf == nil {
			return out, inlined, nil
		}
		expandedChild, childInlined, err := inlineSubflows(sf.GetSubflow().GetFlow())
		if err != nil {
			return nil, nil, err
		}
		if err := mergeSubflowVars(out, expandedChild); err != nil {
			return nil, nil, err
		}
		if len(expandedChild.GetNodes()) > 0 {
			if err := inlineChildFlow(out, sf, expandedChild); err != nil {
				return nil, nil, err
			}
		}
		prefix := sf.GetId() + "/"
		for id := range childInlined {
			inlined[prefix+id] = true
		}
		inlined[sf.GetId()] = true
		sf.GetSubflow().Flow = nil
	}
}

func mergeSubflowVars(parent, child *consolepb.Flow) error {
	if len(child.GetVariables()) == 0 {
		return nil
	}
	existing := map[string]bool{}
	for _, item := range parent.GetVariables() {
		existing[item.GetName()] = true
	}
	for _, item := range child.GetVariables() {
		name := strings.TrimSpace(item.GetName())
		if name == "" || existing[name] {
			continue
		}
		existing[name] = true
		parent.Variables = append(parent.Variables, proto.Clone(item).(*consolepb.FlowVariable))
	}
	return nil
}

func inlineChildFlow(parent *consolepb.Flow, sf *consolepb.FlowNode, child *consolepb.Flow) error {
	prefix := sf.GetId() + "/"
	existingIDs := map[string]bool{}
	existingNames := map[string]string{}
	for _, node := range parent.GetNodes() {
		if node == nil {
			continue
		}
		existingIDs[node.GetId()] = true
		if isRequestType(node.GetType()) {
			existingNames[compileName(node)] = node.GetId()
		}
	}
	idMap := map[string]string{}
	for _, node := range child.GetNodes() {
		if node == nil || strings.TrimSpace(node.GetId()) == "" {
			continue
		}
		newID := prefix + node.GetId()
		if existingIDs[newID] {
			return fmt.Errorf("子流程展开后节点 ID 冲突: %s", newID)
		}
		if isRequestType(node.GetType()) {
			name := compileName(node)
			if other, dup := existingNames[name]; dup {
				return fmt.Errorf("子流程内接口名 %s 与节点 %s 冲突", name, other)
			}
			existingNames[name] = newID
		}
		existingIDs[newID] = true
		idMap[node.GetId()] = newID
	}

	// 计算子流程的入口与出口
	childDeps := map[string][]string{}
	for _, node := range child.GetNodes() {
		if node == nil {
			continue
		}
		childDeps[node.GetId()] = effectiveDeps(child, node)
	}
	hasDependent := map[string]bool{}
	for _, list := range childDeps {
		for _, dep := range list {
			hasDependent[dep] = true
		}
	}
	var roots, terminals []string
	for _, node := range child.GetNodes() {
		if node == nil || strings.TrimSpace(node.GetId()) == "" {
			continue
		}
		if len(childDeps[node.GetId()]) == 0 {
			roots = append(roots, node.GetId())
		}
		if !hasDependent[node.GetId()] {
			terminals = append(terminals, node.GetId())
		}
	}
	mapDep := func(dep string) string {
		if mapped, ok := idMap[dep]; ok {
			return mapped
		}
		return dep
	}

	// 上游重连：原来依赖 SUBFLOW 节点的节点改为依赖子流程出口
	for _, node := range parent.GetNodes() {
		if node == nil || node.GetId() == sf.GetId() {
			continue
		}
		rewritten := false
		deps := make([]string, 0, len(node.GetDependsOn())+len(terminals))
		seen := map[string]bool{}
		add := func(dep string) {
			if dep == "" || seen[dep] {
				return
			}
			seen[dep] = true
			deps = append(deps, dep)
		}
		for _, dep := range node.GetDependsOn() {
			if dep == sf.GetId() {
				rewritten = true
				for _, terminal := range terminals {
					add(mapDep(terminal))
				}
				continue
			}
			add(dep)
		}
		if rewritten {
			node.DependsOn = deps
		}
	}
	keptEdges := make([]*consolepb.FlowEdge, 0, len(parent.GetEdges())+len(terminals))
	for _, edge := range parent.GetEdges() {
		if edge == nil {
			continue
		}
		if edge.GetFrom() == sf.GetId() {
			for _, terminal := range terminals {
				keptEdges = append(keptEdges, &consolepb.FlowEdge{
					From:      mapDep(terminal),
					To:        edge.GetTo(),
					Condition: edge.GetCondition(),
				})
			}
			continue
		}
		keptEdges = append(keptEdges, edge)
	}
	parent.Edges = keptEdges

	// 挂入子流程节点、边与入口连接
	for _, node := range child.GetNodes() {
		if node == nil || strings.TrimSpace(node.GetId()) == "" {
			continue
		}
		clone := proto.Clone(node).(*consolepb.FlowNode)
		clone.Id = mapDep(node.GetId())
		deps := make([]string, 0, len(node.GetDependsOn()))
		for _, dep := range node.GetDependsOn() {
			deps = append(deps, mapDep(resolveRef(child.GetNodes(), dep)))
		}
		clone.DependsOn = deps
		parent.Nodes = append(parent.Nodes, clone)
	}
	for _, edge := range child.GetEdges() {
		if edge == nil {
			continue
		}
		parent.Edges = append(parent.Edges, &consolepb.FlowEdge{
			From:      mapDep(resolveRef(child.GetNodes(), edge.GetFrom())),
			To:        mapDep(resolveRef(child.GetNodes(), edge.GetTo())),
			Condition: edge.GetCondition(),
		})
	}
	for _, root := range roots {
		parent.Edges = append(parent.Edges, &consolepb.FlowEdge{
			From: sf.GetId(),
			To:   mapDep(root),
		})
	}
	return nil
}
