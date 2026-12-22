/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\core\flow\parse_render.go
 * @Description: 用例 YAML/JSON 与流程 IR 的双向解析：同一张图的源码视图与画布视图
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package flow

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"reflect"
	"sort"
	"strings"

	consolepb "github.com/kamalyes/go-stress/apis/console"
	"github.com/kamalyes/go-stress/internal/config"
	"gopkg.in/yaml.v3"
)

// Parse 把用例 YAML / JSON 解析为流程 IR
//
// 现有用例不带 flow 段：apis 线性布局为请求节点，depends_on 转为依赖边；
// 带 flow 段的用例额外还原控制块、动作块与显式边。
//
// [EN] Parses case YAML/JSON into flow IR. Existing cases without a `flow` section are laid out
// [EN] linearly from `apis`, turning depends_on into edges; a `flow` section restores control/action
// [EN] nodes and explicit edges.
func Parse(data []byte) (*consolepb.Flow, error) {
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, fmt.Errorf("流程内容为空")
	}
	var root yaml.Node
	if err := yaml.Unmarshal(data, &root); err != nil {
		return nil, fmt.Errorf("解析流程配置失败: %w", err)
	}
	presence := detectPresence(&root)

	cfg := &config.Config{}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	if err := dec.Decode(cfg); err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("解析流程配置失败: %w", err)
	}
	return flowFromConfig(cfg, presence)
}

// detectPresence 检测 YAML 里显式写出的默认敏感字段
//
// [EN] Detects default-sensitive fields explicitly written in the YAML document.
func detectPresence(root *yaml.Node) parsePresence {
	doc := root
	if doc != nil && doc.Kind == yaml.DocumentNode && len(doc.Content) > 0 {
		doc = doc.Content[0]
	}
	var presence parsePresence
	if doc == nil || doc.Kind != yaml.MappingNode {
		return presence
	}
	httpNode := mappingValueNode(doc, "http")
	if httpNode != nil && httpNode.Kind == yaml.MappingNode {
		presence.httpKeepAlive = mappingHasKey(httpNode, "keepalive")
		presence.httpFollowRedirects = mappingHasKey(httpNode, "follow_redirects")
	}
	return presence
}

func mappingValueNode(node *yaml.Node, key string) *yaml.Node {
	if node == nil || node.Kind != yaml.MappingNode {
		return nil
	}
	for i := 0; i+1 < len(node.Content); i += 2 {
		if strings.EqualFold(node.Content[i].Value, key) {
			return node.Content[i+1]
		}
	}
	return nil
}

func mappingHasKey(node *yaml.Node, key string) bool {
	return mappingValueNode(node, key) != nil
}

// flowFromConfig 把解析后的 typed 配置转成流程 IR
//
// [EN] Converts the parsed typed config into flow IR.
func flowFromConfig(cfg *config.Config, presence parsePresence) (*consolepb.Flow, error) {
	flow := &consolepb.Flow{
		Settings:  settingsFromConfig(cfg, presence),
		Variables: variablesFromMap(cfg.Variables),
	}

	layout := "apis"
	if cfg.Flow != nil && cfg.Flow.Layout != "" {
		layout = cfg.Flow.Layout
	} else if len(cfg.APIs) == 0 && (cfg.URL != "" || cfg.Host != "" || cfg.Method != "" || cfg.Body != "" ||
		cfg.Topic != "" || cfg.Key != "" || cfg.Command != "" || len(cfg.Args) > 0) {
		layout = "single"
	}
	flow.Layout = layout

	type rawNode struct {
		node *consolepb.FlowNode
		deps []string
	}
	var (
		built    []rawNode
		nodeByID = map[string]*consolepb.FlowNode{}
		nameToID = map[string]string{}
	)

	if layout == "single" {
		meta := requestMetaFor(cfg, "default")
		id := "default"
		if meta != nil && meta.ID != "" {
			id = meta.ID
		}
		req := &consolepb.FlowRequestConfig{
			Host:    cfg.Host,
			Url:     cfg.URL,
			Method:  cfg.Method,
			Headers: copyStringMap(cfg.Headers),
			Body:    cfg.Body,
			Topic:   cfg.Topic,
			Key:     cfg.Key,
			Command: cfg.Command,
			Args:    append([]string(nil), cfg.Args...),
		}
		node := requestNodeFromReq(id, "", cfg, req, meta)
		flow.Nodes = append(flow.Nodes, node)
		nodeByID[node.Id] = node
		built = append(built, rawNode{node: node})
	} else {
		for i := range cfg.APIs {
			api := cfg.APIs[i]
			defaultID := api.Name
			if defaultID == "" {
				defaultID = fmt.Sprintf("api_%d", i+1)
			}
			meta := requestMetaFor(cfg, defaultID)
			id := defaultID
			if meta != nil && meta.ID != "" {
				id = meta.ID
			}
			if _, dup := nodeByID[id]; dup {
				return nil, fmt.Errorf("节点 ID 重复: %s", id)
			}
			node := requestNodeFromAPI(id, api, cfg, meta)
			flow.Nodes = append(flow.Nodes, node)
			nodeByID[id] = node
			built = append(built, rawNode{node: node, deps: append([]string(nil), api.DependsOn...)})
			if api.Name != "" {
				if _, dup := nameToID[api.Name]; dup {
					return nil, fmt.Errorf("接口名重复: %s", api.Name)
				}
				nameToID[api.Name] = id
			}
			nameToID[id] = id
		}
	}

	// 控制块与动作块
	if cfg.Flow != nil {
		for _, dn := range cfg.Flow.Nodes {
			if strings.TrimSpace(dn.ID) == "" {
				return nil, fmt.Errorf("扩展节点缺少 ID")
			}
			if _, dup := nodeByID[dn.ID]; dup {
				return nil, fmt.Errorf("节点 ID 重复: %s", dn.ID)
			}
			node := flowNodeFromDocument(dn)
			flow.Nodes = append(flow.Nodes, node)
			nodeByID[node.Id] = node
			built = append(built, rawNode{node: node, deps: append([]string(nil), dn.DependsOn...)})
			if node.Name != "" {
				if _, exists := nameToID[node.Name]; !exists {
					nameToID[node.Name] = node.Id
				}
			}
		}
	}

	// 统一把依赖解析成节点 ID
	resolve := func(ref string) string {
		ref = strings.TrimSpace(ref)
		if ref == "" {
			return ""
		}
		if _, ok := nodeByID[ref]; ok {
			return ref
		}
		if id, ok := nameToID[ref]; ok {
			return id
		}
		return ref
	}
	for _, item := range built {
		if len(item.deps) == 0 {
			continue
		}
		seen := map[string]bool{}
		deps := make([]string, 0, len(item.deps))
		for _, raw := range item.deps {
			id := resolve(raw)
			if id == "" || seen[id] {
				continue
			}
			seen[id] = true
			deps = append(deps, id)
		}
		item.node.DependsOn = deps
	}

	// 边：显式边优先，否则由节点依赖推导
	if cfg.Flow != nil && len(cfg.Flow.Edges) > 0 {
		seen := map[string]bool{}
		for _, edge := range cfg.Flow.Edges {
			from := resolve(edge.From)
			to := resolve(edge.To)
			key := from + "->" + to
			if from == "" || to == "" || seen[key] {
				continue
			}
			seen[key] = true
			flow.Edges = append(flow.Edges, &consolepb.FlowEdge{From: from, To: to, Condition: edge.Condition})
		}
	} else {
		seen := map[string]bool{}
		for _, item := range built {
			for _, dep := range item.node.DependsOn {
				key := dep + "->" + item.node.Id
				if seen[key] {
					continue
				}
				seen[key] = true
				flow.Edges = append(flow.Edges, &consolepb.FlowEdge{From: dep, To: item.node.Id})
			}
		}
	}
	return flow, nil
}

func requestMetaFor(cfg *config.Config, key string) *config.FlowNodeMeta {
	if cfg == nil || cfg.Flow == nil || len(cfg.Flow.RequestMeta) == 0 {
		return nil
	}
	meta, ok := cfg.Flow.RequestMeta[key]
	if !ok {
		return nil
	}
	return &meta
}

func requestNodeFromAPI(id string, api config.APIConfig, cfg *config.Config, meta *config.FlowNodeMeta) *consolepb.FlowNode {
	req := requestFromAPI(api)
	node := &consolepb.FlowNode{
		Id:        id,
		Type:      nodeTypeForProtocol(string(cfg.Protocol)),
		Name:      api.Name,
		Condition: api.Condition,
		ThinkTime: thinkTimeFromConfig(api.ThinkTime),
	}
	applyRequestNodeConfig(node, req, cfg)
	if meta != nil {
		node.Retry = int32(meta.Retry)
		node.Timeout = durOrNil(meta.Timeout)
		node.Enabled = copyBoolPtr(meta.Enabled)
	}
	return node
}

func requestNodeFromReq(id, name string, cfg *config.Config, req *consolepb.FlowRequestConfig, meta *config.FlowNodeMeta) *consolepb.FlowNode {
	node := &consolepb.FlowNode{
		Id:   id,
		Type: nodeTypeForProtocol(string(cfg.Protocol)),
		Name: name,
	}
	applyRequestNodeConfig(node, req, cfg)
	if meta != nil {
		node.Retry = int32(meta.Retry)
		node.Timeout = durOrNil(meta.Timeout)
		node.Enabled = copyBoolPtr(meta.Enabled)
	}
	return node
}

func applyRequestNodeConfig(node *consolepb.FlowNode, req *consolepb.FlowRequestConfig, cfg *config.Config) {
	switch node.Type {
	case consolepb.FlowNodeType_FLOW_NODE_TYPE_GRPC_REQUEST:
		g := &consolepb.FlowGRPCRequestConfig{Request: req}
		if cfg.GRPC != nil {
			g.Service = cfg.GRPC.Service
			g.Method = cfg.GRPC.Method
			g.ProtoFile = cfg.GRPC.ProtoFile
			g.UseReflection = cfg.GRPC.UseReflection
			g.Metadata = copyStringMap(cfg.GRPC.Metadata)
			g.Codec = cfg.GRPC.Codec
			g.Tls = tlsFromConfig(cfg.GRPC.TLS)
			g.Stream = grpcStreamFromConfig(cfg.GRPC.Stream)
		}
		node.Config = &consolepb.FlowNode_Grpc{Grpc: g}
	case consolepb.FlowNodeType_FLOW_NODE_TYPE_WS_SESSION:
		ws := &consolepb.FlowWSSessionConfig{Request: req}
		if cfg.WebSocket != nil {
			ws.PingInterval = durOrNil(cfg.WebSocket.PingInterval)
			ws.PingTimeout = durOrNil(cfg.WebSocket.PingTimeout)
		}
		node.Config = &consolepb.FlowNode_Ws{Ws: ws}
	case consolepb.FlowNodeType_FLOW_NODE_TYPE_KAFKA_REQUEST:
		node.Config = &consolepb.FlowNode_Kafka{Kafka: req}
	case consolepb.FlowNodeType_FLOW_NODE_TYPE_REDIS_COMMAND:
		node.Config = &consolepb.FlowNode_Redis{Redis: req}
	default:
		node.Config = &consolepb.FlowNode_Http{Http: req}
	}
}

// flowNodeFromDocument 把 YAML 扩展节点转成协议节点
//
// [EN] Converts a YAML extension node into a protocol node.
func flowNodeFromDocument(dn config.FlowDocumentNode) *consolepb.FlowNode {
	node := &consolepb.FlowNode{
		Id:        dn.ID,
		Type:      nodeTypeFromShort(dn.Type),
		Name:      dn.Name,
		DependsOn: append([]string(nil), dn.DependsOn...),
		Condition: dn.Condition,
		Retry:     int32(dn.Retry),
		Timeout:   durOrNil(dn.Timeout),
		Enabled:   copyBoolPtr(dn.Enabled),
		ThinkTime: thinkTimeFromConfig(dn.ThinkTime),
	}
	switch node.Type {
	case consolepb.FlowNodeType_FLOW_NODE_TYPE_WAIT:
		if dn.Wait != nil {
			node.Config = &consolepb.FlowNode_Wait{Wait: &consolepb.FlowDelayConfig{Duration: durOrNil(dn.Wait.Duration)}}
		}
	case consolepb.FlowNodeType_FLOW_NODE_TYPE_SCRIPT:
		if dn.Script != nil {
			node.Config = &consolepb.FlowNode_Script{Script: scriptFromConfig(dn.Script)}
		}
	case consolepb.FlowNodeType_FLOW_NODE_TYPE_EXTRACT:
		if dn.Extract != nil {
			node.Config = &consolepb.FlowNode_Extract{Extract: extractorFromConfig(*dn.Extract)}
		}
	case consolepb.FlowNodeType_FLOW_NODE_TYPE_ASSERT:
		if dn.Assert != nil {
			node.Config = &consolepb.FlowNode_Assert{Assert: &consolepb.FlowAssertConfig{Rules: verifiesFromConfig(dn.Assert.Rules)}}
		}
	case consolepb.FlowNodeType_FLOW_NODE_TYPE_SET_VARIABLE:
		if dn.SetVar != nil {
			node.Config = &consolepb.FlowNode_SetVariable{SetVariable: &consolepb.FlowSetVariableConfig{Variables: variablesFromMap(dn.SetVar)}}
		}
	case consolepb.FlowNodeType_FLOW_NODE_TYPE_LOOP:
		if dn.Loop != nil {
			node.Config = &consolepb.FlowNode_Loop{Loop: &consolepb.FlowLoopConfig{Times: int32(dn.Loop.Times)}}
		}
	case consolepb.FlowNodeType_FLOW_NODE_TYPE_BRANCH:
		if dn.Branch != nil {
			node.Config = &consolepb.FlowNode_Branch{Branch: &consolepb.FlowBranchConfig{Condition: dn.Branch.Condition}}
		}
	case consolepb.FlowNodeType_FLOW_NODE_TYPE_PARALLEL:
		if dn.Parallel != nil {
			node.Config = &consolepb.FlowNode_Parallel{Parallel: &consolepb.FlowParallelConfig{Concurrency: int32(dn.Parallel.Concurrency)}}
		}
	case consolepb.FlowNodeType_FLOW_NODE_TYPE_ONCE:
		node.Config = &consolepb.FlowNode_Once{Once: &consolepb.FlowOnceConfig{}}
	case consolepb.FlowNodeType_FLOW_NODE_TYPE_SUBFLOW:
		if dn.Subflow != nil {
			node.Config = &consolepb.FlowNode_Subflow{Subflow: &consolepb.FlowSubflowConfig{FlowId: dn.Subflow.FlowID}}
		}
	case consolepb.FlowNodeType_FLOW_NODE_TYPE_CHAOS_INJECT:
		if dn.Chaos != nil {
			node.Config = &consolepb.FlowNode_Chaos{Chaos: chaosFromConfig(dn.Chaos)}
		}
	}
	return node
}

// Render 把流程 IR 渲染回用例 YAML
//
// 请求节点仍写入 apis，控制块写入 flow 扩展段；现有用例解析后再渲染不会产生多余字段。
//
// [EN] Renders flow IR back to case YAML. Request nodes still go to `apis` and control blocks to
// [EN] the `flow` extension, so existing cases round-trip without extra fields.
func Render(flow *consolepb.Flow) ([]byte, error) {
	return renderFlow(flow, false)
}

// renderFlow 渲染流程；forceFlow 为 true 时强制写出 flow 扩展段（旧用例结构迁移用）
//
// [EN] Renders a flow; forceFlow forces an explicit `flow` section (used by legacy migration).
func renderFlow(flow *consolepb.Flow, forceFlow bool) ([]byte, error) {
	if flow == nil {
		return nil, fmt.Errorf("流程为空")
	}
	cfg := settingsToConfig(flow.GetSettings())
	force := map[string]bool{}
	if http := flow.GetSettings().GetHttp(); http != nil {
		if http.Keepalive != nil {
			force["http.keepalive"] = true
		}
		if http.FollowRedirects != nil {
			force["http.follow_redirects"] = true
		}
	}
	vars, err := mapFromVariables(flow.GetVariables())
	if err != nil {
		return nil, err
	}
	cfg.Variables = vars

	layout := flow.GetLayout()
	if layout == "" {
		layout = "apis"
	}
	requestNodes, otherNodes := splitNodes(flow.GetNodes())
	doc := &config.FlowDocument{}

	if layout == "single" {
		if len(requestNodes) > 1 {
			return nil, fmt.Errorf("single 布局只能包含一个请求节点，当前 %d 个", len(requestNodes))
		}
		if len(requestNodes) == 1 {
			node := requestNodes[0]
			req, err := requestConfigOfTypedNode(node)
			if err != nil {
				return nil, err
			}
			if err := validateSingleNode(node, req); err != nil {
				return nil, err
			}
			cfg.Host = req.GetHost()
			cfg.URL = req.GetUrl()
			cfg.Method = req.GetMethod()
			cfg.Headers = copyStringMap(req.GetHeaders())
			cfg.Body = req.GetBody()
			cfg.Topic = req.GetTopic()
			cfg.Key = req.GetKey()
			cfg.Command = req.GetCommand()
			cfg.Args = append([]string(nil), req.GetArgs()...)
			if meta := flowNodeMetaWithID(node, "default"); !metaIsEmpty(meta) {
				if doc.RequestMeta == nil {
					doc.RequestMeta = map[string]config.FlowNodeMeta{}
				}
				doc.RequestMeta["default"] = meta
			}
		}
		// single 布局由「无 apis + 顶层 host/url」自动推导，不额外写 flow 段，保持现有用例原样
	} else {
		apis := make([]config.APIConfig, 0, len(requestNodes))
		usedNames := map[string]bool{}
		for i, node := range requestNodes {
			req, err := requestConfigOfTypedNode(node)
			if err != nil {
				return nil, err
			}
			deps := effectiveDeps(flow, node)
			depNames := make([]string, 0, len(deps))
			for _, depID := range deps {
				target, ok := findNode(flow.GetNodes(), depID)
				if !ok {
					depNames = append(depNames, depID)
					continue
				}
				if isRequestType(target.GetType()) {
					depNames = append(depNames, compileName(target))
				}
			}
			api := requestToAPI(node.GetName(), req, node.GetCondition(), node.GetThinkTime(), depNames)
			if api.Name != "" {
				if usedNames[api.Name] {
					return nil, fmt.Errorf("接口名重复: %s", api.Name)
				}
				usedNames[api.Name] = true
			}
			apis = append(apis, api)

			defaultKey := node.GetName()
			if defaultKey == "" {
				defaultKey = fmt.Sprintf("api_%d", i+1)
			}
			if meta := flowNodeMetaWithID(node, defaultKey); !metaIsEmpty(meta) {
				if doc.RequestMeta == nil {
					doc.RequestMeta = map[string]config.FlowNodeMeta{}
				}
				doc.RequestMeta[defaultKey] = meta
			}
		}
		cfg.APIs = apis
		fillProtocolConfigFromNodes(cfg, requestNodes)

		for _, node := range otherNodes {
			dn, err := documentFromFlowNode(node)
			if err != nil {
				return nil, err
			}
			doc.Nodes = append(doc.Nodes, dn)
		}
		doc.Edges = renderEdges(flow, requestNodes, otherNodes)
	}

	if forceFlow {
		doc.Layout = layout
		if len(doc.Edges) == 0 {
			doc.Edges = renderDerivedEdges(flow, requestNodes, otherNodes)
		}
	}
	if doc.Layout != "" || len(doc.Nodes) > 0 || len(doc.Edges) > 0 || len(doc.RequestMeta) > 0 {
		cfg.Flow = doc
	}
	return marshalConfigYAML(cfg, force)
}

// MarshalConfig 把编译后的配置输出为 YAML / JSON（零值字段省略，避免覆盖加载器默认值）
//
// [EN] Marshals a compiled config to YAML/JSON, omitting zero fields so loader defaults are preserved.
func MarshalConfig(cfg *config.Config) ([]byte, []byte, error) {
	if cfg == nil {
		return nil, nil, fmt.Errorf("配置为空")
	}
	yamlBytes, err := marshalConfigYAML(cfg, nil)
	if err != nil {
		return nil, nil, err
	}
	jsonBytes, err := marshalConfigJSON(cfg)
	if err != nil {
		return nil, nil, err
	}
	return yamlBytes, jsonBytes, nil
}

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
	default:
		return nil, fmt.Errorf("节点 %s 不是请求节点", node.GetId())
	}
}

func fillProtocolConfigFromNodes(cfg *config.Config, requestNodes []*consolepb.FlowNode) {
	hasGrpc, hasWS, hasKafka, hasRedis := false, false, false, false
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

// ---- 通用 YAML 渲染：省略零值并保留显式指针字段（如 enabled / recycle） ----

func marshalConfigYAML(cfg *config.Config, force map[string]bool) ([]byte, error) {
	node := buildYAMLNode(reflect.ValueOf(cfg), "", force)
	if node == nil {
		node = &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	}
	doc := &yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{node}}
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(doc); err != nil {
		return nil, fmt.Errorf("生成 YAML 失败: %w", err)
	}
	if err := enc.Close(); err != nil {
		return nil, fmt.Errorf("生成 YAML 失败: %w", err)
	}
	return buf.Bytes(), nil
}

func buildYAMLNode(v reflect.Value, path string, force map[string]bool) *yaml.Node {
	if !v.IsValid() {
		return nil
	}
	for v.Kind() == reflect.Interface {
		if v.IsNil() {
			return nil
		}
		v = v.Elem()
	}
	switch v.Kind() {
	case reflect.Pointer:
		if v.IsNil() {
			return nil
		}
		elem := v.Elem()
		if elem.Kind() == reflect.Struct {
			return buildStructYAML(elem, path, force)
		}
		// 指针非空即表达「显式写出」，即使指向零值也不能省略
		return encodeLeafYAML(elem)
	case reflect.Struct:
		return buildStructYAML(v, path, force)
	case reflect.Slice, reflect.Array:
		if v.Len() == 0 {
			return nil
		}
		seq := &yaml.Node{Kind: yaml.SequenceNode, Tag: "!!seq"}
		for i := 0; i < v.Len(); i++ {
			child := buildYAMLNode(v.Index(i), path, force)
			if child == nil {
				child = nullYAML()
			}
			seq.Content = append(seq.Content, child)
		}
		return seq
	case reflect.Map:
		if v.Len() == 0 {
			return nil
		}
		keys := v.MapKeys()
		sort.Slice(keys, func(i, j int) bool {
			return fmt.Sprint(keys[i].Interface()) < fmt.Sprint(keys[j].Interface())
		})
		mapping := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
		for _, key := range keys {
			keyStr := fmt.Sprint(key.Interface())
			val := v.MapIndex(key)
			child := buildYAMLNode(val, path+"."+keyStr, force)
			if child == nil {
				child = nullYAML()
			}
			mapping.Content = append(mapping.Content, scalarYAML(keyStr), child)
		}
		return mapping
	default:
		return encodeLeafYAML(v)
	}
}

func buildStructYAML(v reflect.Value, path string, force map[string]bool) *yaml.Node {
	t := v.Type()
	mapping := &yaml.Node{Kind: yaml.MappingNode, Tag: "!!map"}
	for i := 0; i < v.NumField(); i++ {
		field := t.Field(i)
		if field.PkgPath != "" {
			continue
		}
		tag := field.Tag.Get("yaml")
		if tag == "-" {
			continue
		}
		name := strings.Split(tag, ",")[0]
		if name == "" {
			name = strings.ToLower(field.Name)
		}
		fv := v.Field(i)
		fieldPath := name
		if path != "" {
			fieldPath = path + "." + name
		}
		if isZeroYAML(fv) && !force[fieldPath] {
			continue
		}
		child := buildYAMLNode(fv, fieldPath, force)
		if child == nil {
			if !force[fieldPath] {
				continue
			}
			child = nullYAML()
		}
		mapping.Content = append(mapping.Content, scalarYAML(name), child)
	}
	return mapping
}

func isZeroYAML(v reflect.Value) bool {
	if !v.IsValid() {
		return true
	}
	switch v.Kind() {
	case reflect.Interface, reflect.Pointer:
		return v.IsNil()
	case reflect.Slice, reflect.Map:
		return v.IsNil() || v.Len() == 0
	case reflect.String:
		return v.Len() == 0
	case reflect.Bool:
		return !v.Bool()
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return v.Int() == 0
	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return v.Uint() == 0
	case reflect.Float32, reflect.Float64:
		return v.Float() == 0
	default:
		return v.IsZero()
	}
}

func encodeLeafYAML(v reflect.Value) *yaml.Node {
	if !v.IsValid() {
		return nullYAML()
	}
	if v.Kind() == reflect.Interface {
		if v.IsNil() {
			return nullYAML()
		}
		v = v.Elem()
	}
	if v.Kind() == reflect.Pointer {
		if v.IsNil() {
			return nullYAML()
		}
		v = v.Elem()
	}
	var node yaml.Node
	if err := node.Encode(v.Interface()); err != nil {
		return scalarYAML(fmt.Sprint(v.Interface()))
	}
	return &node
}

func scalarYAML(value string) *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: value}
}

func nullYAML() *yaml.Node {
	return &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!null", Value: "null"}
}

func marshalConfigJSON(cfg *config.Config) ([]byte, error) {
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return nil, fmt.Errorf("生成 JSON 失败: %w", err)
	}
	return data, nil
}
