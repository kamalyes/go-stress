/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\core\flow\render_nodes.go
 * @Description: 画布节点与连线的渲染辅助
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package flow

import (
	"fmt"
	"strings"

	consolepb "github.com/kamalyes/go-stress/apis/console"
	"github.com/kamalyes/go-stress/internal/config"
)

func splitNodes(nodes []*consolepb.FlowNode) (request, other []*consolepb.FlowNode) {
	for _, node := range nodes {
		if node == nil {
			continue
		}
		if isRequestType(node.GetType()) {
			request = append(request, node)
		} else {
			other = append(other, node)
		}
	}
	return request, other
}

func findNode(nodes []*consolepb.FlowNode, ref string) (*consolepb.FlowNode, bool) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return nil, false
	}
	for _, node := range nodes {
		if node.GetId() == ref {
			return node, true
		}
	}
	for _, node := range nodes {
		if node.GetName() == ref && node.GetName() != "" {
			return node, true
		}
	}
	return nil, false
}

// resolveRef 把引用解析成节点 ID：优先按 ID，其次按节点名
//
// [EN] Resolves a reference into a node ID: by ID first, then by node name.
func resolveRef(nodes []*consolepb.FlowNode, ref string) string {
	if node, ok := findNode(nodes, ref); ok {
		return node.GetId()
	}
	return strings.TrimSpace(ref)
}

// effectiveDeps 节点的有效依赖：depends_on 与入边并集，保序去重
//
// [EN] Effective dependencies of a node: union of depends_on and incoming edges, ordered and deduped.
func effectiveDeps(flow *consolepb.Flow, node *consolepb.FlowNode) []string {
	seen := map[string]bool{}
	var out []string
	add := func(ref string) {
		id := resolveRef(flow.GetNodes(), ref)
		if id == "" || seen[id] {
			return
		}
		seen[id] = true
		out = append(out, id)
	}
	for _, dep := range node.GetDependsOn() {
		add(dep)
	}
	for _, edge := range flow.GetEdges() {
		to := resolveRef(flow.GetNodes(), edge.GetTo())
		if to == node.GetId() {
			add(edge.GetFrom())
		}
	}
	return out
}

func incomingEdgeCondition(flow *consolepb.Flow, from, to string) []string {
	var out []string
	for _, edge := range flow.GetEdges() {
		if resolveRef(flow.GetNodes(), edge.GetFrom()) == from &&
			resolveRef(flow.GetNodes(), edge.GetTo()) == to && strings.TrimSpace(edge.GetCondition()) != "" {
			out = append(out, edge.GetCondition())
		}
	}
	return out
}

func compileName(node *consolepb.FlowNode) string {
	if node == nil {
		return ""
	}
	if name := strings.TrimSpace(node.GetName()); name != "" {
		return name
	}
	return node.GetId()
}

func flowNodeMetaWithID(node *consolepb.FlowNode, defaultID string) config.FlowNodeMeta {
	meta := config.FlowNodeMeta{}
	if node.GetId() != defaultID {
		meta.ID = node.GetId()
	}
	if node.GetRetry() != 0 {
		meta.Retry = int(node.GetRetry())
	}
	if node.GetTimeout() != nil {
		meta.Timeout = durOf(node.GetTimeout())
	}
	if node.Enabled != nil {
		meta.Enabled = copyBoolPtr(node.Enabled)
	}
	return meta
}

func metaIsEmpty(meta config.FlowNodeMeta) bool {
	return meta.ID == "" && meta.Retry == 0 && meta.Timeout == 0 && meta.Enabled == nil
}

func validateSingleNode(node *consolepb.FlowNode, req *consolepb.FlowRequestConfig) error {
	if node.GetName() != "" {
		return fmt.Errorf("single 布局的请求节点不支持 name")
	}
	if req.GetPath() != "" || req.GetWeight() != 0 || req.GetRepeat() != 0 ||
		len(req.GetVerify()) > 0 || len(req.GetExtractors()) > 0 ||
		len(req.GetPreProcessors()) > 0 || len(req.GetPostProcessors()) > 0 ||
		req.GetScript() != nil || req.GetRef() != "" || req.GetRefVersion() != 0 || req.GetOnce() ||
		node.GetCondition() != "" || node.GetThinkTime() != nil {
		return fmt.Errorf("single 布局的请求节点只支持 host/url/method/headers/body 与协议目标字段")
	}
	return nil
}

func requestConfigOfTypedNode(node *consolepb.FlowNode) (*consolepb.FlowRequestConfig, error) {
	switch node.GetType() {
	case consolepb.FlowNodeType_FLOW_NODE_TYPE_HTTP_REQUEST:
		cfg, ok := node.GetConfig().(*consolepb.FlowNode_Http)
		if !ok || cfg.Http == nil {
			return nil, fmt.Errorf("HTTP 请求节点 %s 缺少 http 配置", node.GetId())
		}
		return cfg.Http, nil
	case consolepb.FlowNodeType_FLOW_NODE_TYPE_GRPC_REQUEST:
		cfg, ok := node.GetConfig().(*consolepb.FlowNode_Grpc)
		if !ok || cfg.Grpc == nil || cfg.Grpc.Request == nil {
			return nil, fmt.Errorf("gRPC 请求节点 %s 缺少 grpc 配置", node.GetId())
		}
		return cfg.Grpc.Request, nil
	case consolepb.FlowNodeType_FLOW_NODE_TYPE_WS_SESSION:
		cfg, ok := node.GetConfig().(*consolepb.FlowNode_Ws)
		if !ok || cfg.Ws == nil || cfg.Ws.Request == nil {
			return nil, fmt.Errorf("WebSocket 节点 %s 缺少 ws 配置", node.GetId())
		}
		return cfg.Ws.Request, nil
	case consolepb.FlowNodeType_FLOW_NODE_TYPE_KAFKA_REQUEST:
		cfg, ok := node.GetConfig().(*consolepb.FlowNode_Kafka)
		if !ok || cfg.Kafka == nil {
			return nil, fmt.Errorf("Kafka 节点 %s 缺少 kafka 配置", node.GetId())
		}
		return cfg.Kafka, nil
	case consolepb.FlowNodeType_FLOW_NODE_TYPE_REDIS_COMMAND:
		cfg, ok := node.GetConfig().(*consolepb.FlowNode_Redis)
		if !ok || cfg.Redis == nil {
			return nil, fmt.Errorf("Redis 节点 %s 缺少 redis 配置", node.GetId())
		}
		return cfg.Redis, nil
	case consolepb.FlowNodeType_FLOW_NODE_TYPE_MQTT_PUBLISH:
		cfg, ok := node.GetConfig().(*consolepb.FlowNode_Mqtt)
		if !ok || cfg.Mqtt == nil {
			return nil, fmt.Errorf("MQTT 节点 %s 缺少 mqtt 配置", node.GetId())
		}
		return cfg.Mqtt, nil
	case consolepb.FlowNodeType_FLOW_NODE_TYPE_SOCKET_REQUEST:
		cfg, ok := node.GetConfig().(*consolepb.FlowNode_Socket)
		if !ok || cfg.Socket == nil {
			return nil, fmt.Errorf("Socket 节点 %s 缺少 socket 配置", node.GetId())
		}
		return cfg.Socket, nil
	default:
		return nil, fmt.Errorf("节点 %s 不是请求节点", node.GetId())
	}
}

func fillProtocolConfigFromNodes(cfg *config.Config, requestNodes []*consolepb.FlowNode) {
	hasGrpc, hasWS, hasKafka, hasRedis, hasMQTT, hasSocket := false, false, false, false, false, false
	for _, node := range requestNodes {
		switch node.GetType() {
		case consolepb.FlowNodeType_FLOW_NODE_TYPE_GRPC_REQUEST:
			hasGrpc = true
			if cfg.GRPC == nil {
				g := node.GetGrpc()
				cfg.GRPC = &config.GRPCConfig{
					UseReflection: g.GetUseReflection(),
					Service:       g.GetService(),
					Method:        g.GetMethod(),
					ProtoFile:     g.GetProtoFile(),
					Metadata:      copyStringMap(g.GetMetadata()),
					TLS:           tlsToConfig(g.GetTls()),
					Codec:         g.GetCodec(),
					Stream:        grpcStreamToConfig(g.GetStream()),
				}
			}
		case consolepb.FlowNodeType_FLOW_NODE_TYPE_WS_SESSION:
			hasWS = true
			if cfg.WebSocket == nil {
				ws := node.GetWs()
				cfg.WebSocket = &config.WebSocketConfig{
					PingInterval: durOf(ws.GetPingInterval()),
					PingTimeout:  durOf(ws.GetPingTimeout()),
				}
			}
		case consolepb.FlowNodeType_FLOW_NODE_TYPE_KAFKA_REQUEST:
			hasKafka = true
		case consolepb.FlowNodeType_FLOW_NODE_TYPE_REDIS_COMMAND:
			hasRedis = true
		case consolepb.FlowNodeType_FLOW_NODE_TYPE_MQTT_PUBLISH:
			hasMQTT = true
		case consolepb.FlowNodeType_FLOW_NODE_TYPE_SOCKET_REQUEST:
			hasSocket = true
		}
	}
	if cfg.Protocol == "" {
		switch {
		case hasGrpc:
			cfg.Protocol = config.ProtocolGRPC
		case hasWS:
			cfg.Protocol = config.ProtocolWebSocket
		case hasKafka:
			cfg.Protocol = config.ProtocolKafka
		case hasRedis:
			cfg.Protocol = config.ProtocolRedis
		case hasMQTT:
			cfg.Protocol = config.ProtocolMQTT
		case hasSocket:
			cfg.Protocol = config.ProtocolSocket
		}
	}
}

func documentFromFlowNode(node *consolepb.FlowNode) (config.FlowDocumentNode, error) {
	dn := config.FlowDocumentNode{
		ID:        node.GetId(),
		Type:      nodeTypeShort(node.GetType()),
		Name:      node.GetName(),
		DependsOn: append([]string(nil), node.GetDependsOn()...),
		Condition: node.GetCondition(),
		Retry:     int(node.GetRetry()),
		Timeout:   durOf(node.GetTimeout()),
		Enabled:   copyBoolPtr(node.Enabled),
		ThinkTime: thinkTimeToConfig(node.GetThinkTime()),
	}
	switch node.GetType() {
	case consolepb.FlowNodeType_FLOW_NODE_TYPE_WAIT:
		if node.GetWait() == nil {
			return dn, fmt.Errorf("WAIT 节点 %s 缺少配置", node.GetId())
		}
		dn.Wait = &config.FlowWaitDocument{Duration: durOf(node.GetWait().GetDuration())}
	case consolepb.FlowNodeType_FLOW_NODE_TYPE_SCRIPT:
		if node.GetScript() == nil {
			return dn, fmt.Errorf("SCRIPT 节点 %s 缺少配置", node.GetId())
		}
		dn.Script = scriptToConfig(node.GetScript())
	case consolepb.FlowNodeType_FLOW_NODE_TYPE_EXTRACT:
		if node.GetExtract() == nil {
			return dn, fmt.Errorf("EXTRACT 节点 %s 缺少配置", node.GetId())
		}
		ex := extractorToConfig(node.GetExtract())
		dn.Extract = &ex
	case consolepb.FlowNodeType_FLOW_NODE_TYPE_ASSERT:
		if node.GetAssert() == nil {
			return dn, fmt.Errorf("ASSERT 节点 %s 缺少配置", node.GetId())
		}
		dn.Assert = &config.FlowAssertDocument{Rules: verifiesToConfig(node.GetAssert().GetRules())}
	case consolepb.FlowNodeType_FLOW_NODE_TYPE_SET_VARIABLE:
		if node.GetSetVariable() == nil {
			return dn, fmt.Errorf("SET_VARIABLE 节点 %s 缺少配置", node.GetId())
		}
		vars, err := mapFromVariables(node.GetSetVariable().GetVariables())
		if err != nil {
			return dn, err
		}
		dn.SetVar = vars
	case consolepb.FlowNodeType_FLOW_NODE_TYPE_LOOP:
		if node.GetLoop() == nil {
			return dn, fmt.Errorf("LOOP 节点 %s 缺少配置", node.GetId())
		}
		dn.Loop = &config.FlowLoopDocument{Times: int(node.GetLoop().GetTimes())}
	case consolepb.FlowNodeType_FLOW_NODE_TYPE_BRANCH:
		if node.GetBranch() == nil {
			return dn, fmt.Errorf("BRANCH 节点 %s 缺少配置", node.GetId())
		}
		dn.Branch = &config.FlowBranchDocument{Condition: node.GetBranch().GetCondition()}
	case consolepb.FlowNodeType_FLOW_NODE_TYPE_PARALLEL:
		if node.GetParallel() == nil {
			return dn, fmt.Errorf("PARALLEL 节点 %s 缺少配置", node.GetId())
		}
		dn.Parallel = &config.FlowParallelDocument{Concurrency: int(node.GetParallel().GetConcurrency())}
	case consolepb.FlowNodeType_FLOW_NODE_TYPE_ONCE:
		dn.Once = &config.FlowOnceDocument{}
	case consolepb.FlowNodeType_FLOW_NODE_TYPE_SUBFLOW:
		if node.GetSubflow() == nil {
			return dn, fmt.Errorf("SUBFLOW 节点 %s 缺少配置", node.GetId())
		}
		if node.GetSubflow().GetFlow() != nil {
			return dn, fmt.Errorf("YAML 视图不支持内嵌子流程，请使用 flow_id")
		}
		if strings.TrimSpace(node.GetSubflow().GetFlowId()) == "" {
			return dn, fmt.Errorf("SUBFLOW 节点 %s 缺少 flow_id", node.GetId())
		}
		dn.Subflow = &config.FlowSubflowDocument{FlowID: node.GetSubflow().GetFlowId()}
	case consolepb.FlowNodeType_FLOW_NODE_TYPE_CHAOS_INJECT:
		if node.GetChaos() == nil {
			return dn, fmt.Errorf("CHAOS_INJECT 节点 %s 缺少配置", node.GetId())
		}
		dn.Chaos = chaosToConfig(node.GetChaos())
	default:
		return dn, fmt.Errorf("节点 %s 的类型 %s 不支持写入 YAML", node.GetId(), node.GetType())
	}
	return dn, nil
}

// renderEdges 决定 YAML 是否需要显式边：能由 depends_on 推导且无条件时省略
//
// [EN] Decides whether explicit edges are needed; edges derivable from depends_on without
// [EN] conditions are omitted.
func renderEdges(flow *consolepb.Flow, requestNodes, otherNodes []*consolepb.FlowNode) []config.FlowDocumentEdge {
	edges := flow.GetEdges()
	if len(otherNodes) > 0 {
		if len(edges) == 0 {
			edges = deriveEdges(flow, requestNodes, otherNodes)
		}
		out := make([]config.FlowDocumentEdge, 0, len(edges))
		for _, edge := range edges {
			out = append(out, config.FlowDocumentEdge{
				From:      resolveRef(flow.GetNodes(), edge.GetFrom()),
				To:        resolveRef(flow.GetNodes(), edge.GetTo()),
				Condition: edge.GetCondition(),
			})
		}
		return out
	}
	// 无控制块：只有带条件或无法由 depends_on 表达的边才需要落盘
	needs := false
	for _, edge := range edges {
		if strings.TrimSpace(edge.GetCondition()) != "" {
			needs = true
			break
		}
	}
	if !needs {
		return nil
	}
	out := make([]config.FlowDocumentEdge, 0, len(edges))
	for _, edge := range edges {
		out = append(out, config.FlowDocumentEdge{
			From:      resolveRef(flow.GetNodes(), edge.GetFrom()),
			To:        resolveRef(flow.GetNodes(), edge.GetTo()),
			Condition: edge.GetCondition(),
		})
	}
	return out
}

// renderDerivedEdges 把节点依赖与显式边统一渲染成落盘边
//
// [EN] Renders derived node dependencies and explicit edges into persisted edges.
func renderDerivedEdges(flow *consolepb.Flow, requestNodes, otherNodes []*consolepb.FlowNode) []config.FlowDocumentEdge {
	edges := flow.GetEdges()
	if len(edges) == 0 {
		edges = deriveEdges(flow, requestNodes, otherNodes)
	}
	out := make([]config.FlowDocumentEdge, 0, len(edges))
	seen := map[string]bool{}
	for _, edge := range edges {
		from := resolveRef(flow.GetNodes(), edge.GetFrom())
		to := resolveRef(flow.GetNodes(), edge.GetTo())
		key := from + "->" + to
		if from == "" || to == "" || seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, config.FlowDocumentEdge{From: from, To: to, Condition: edge.GetCondition()})
	}
	return out
}

func deriveEdges(flow *consolepb.Flow, requestNodes, otherNodes []*consolepb.FlowNode) []*consolepb.FlowEdge {
	var out []*consolepb.FlowEdge
	seen := map[string]bool{}
	nodes := append(append([]*consolepb.FlowNode(nil), requestNodes...), otherNodes...)
	for _, node := range nodes {
		for _, dep := range effectiveDeps(flow, node) {
			key := dep + "->" + node.GetId()
			if seen[key] {
				continue
			}
			seen[key] = true
			out = append(out, &consolepb.FlowEdge{From: dep, To: node.GetId()})
		}
	}
	return out
}
