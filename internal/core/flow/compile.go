/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\core\flow\compile.go
 * @Description: 流程 IR → config.Config 单向编译：把控制块语义冻结为执行器可读的配置
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package flow

import (
	"fmt"
	"strings"
	"time"

	consolepb "github.com/kamalyes/go-stress/apis/console"
	"github.com/kamalyes/go-stress/internal/config"
	"google.golang.org/protobuf/proto"
)

// execCtx 控制块沿图向下传播的执行修饰
//
// [EN] Execution modifiers propagated downwards along the graph by control blocks.
type execCtx struct {
	once   bool
	repeat int
	conds  []string
}

// Compile 把流程 IR 编译为可执行的 config.Config
//
// 编译语义：
//   - 请求节点 → APIConfig，依赖取「最近上游请求节点」，消除控制块带来的中间节点；
//   - LOOP → 下游请求 repeat *= times；ONCE → 下游请求 once = true；
//   - BRANCH / 控制块条件 / 边条件 → 下游请求 condition（第一版不支持条件组合，冲突报错）；
//   - WAIT → 上游请求的思考时间延迟（无上游时落到全局 think_time）；
//   - EXTRACT / ASSERT / SCRIPT → 挂到上游请求的提取器 / 断言 / 脚本钩子；
//   - SET_VARIABLE → 流程变量；CHAOS_INJECT → 全局混沌配置；
//   - PARALLEL 保留拓扑（分支互不依赖），并行调度由 S2 运行时承接；
//   - SUBFLOW 内联展开：子流程节点加 `<子流程节点ID>/` 前缀，再进入同一套编译。
//
// [EN] Compiles flow IR into executable config.Config. See the Chinese comment above for the exact
// [EN] control-block semantics frozen by stage S1.
func Compile(flow *consolepb.Flow) (*config.Config, error) {
	if issues := Validate(flow); len(issues) > 0 {
		return nil, issuesError(issues)
	}
	expanded, err := expandSubflows(flow)
	if err != nil {
		return nil, err
	}
	ctx, err := newCompileContext(expanded)
	if err != nil {
		return nil, err
	}
	cfg, err := ctx.compile()
	if err != nil {
		return nil, err
	}
	return cfg, nil
}

// CompileNode 编译单个请求节点，供单步试跑复用（沿用所属流程的设置与变量）
//
// [EN] Compiles a single request node for step debugging, reusing the owning flow's settings and variables.
func CompileNode(flow *consolepb.Flow, node *consolepb.FlowNode) (*config.Config, *config.APIConfig, error) {
	if node == nil {
		return nil, nil, fmt.Errorf("节点为空")
	}
	if !isRequestType(node.GetType()) {
		return nil, nil, fmt.Errorf("只有请求类节点支持单步试跑")
	}
	clone := proto.Clone(node).(*consolepb.FlowNode)
	if strings.TrimSpace(clone.GetId()) == "" {
		if name := strings.TrimSpace(clone.GetName()); name != "" {
			clone.Id = name
		} else {
			clone.Id = "debug"
		}
	}
	var base *consolepb.Flow
	if flow != nil {
		base = flow
	} else {
		base = &consolepb.Flow{}
	}
	mini := &consolepb.Flow{
		Settings:  base.GetSettings(),
		Variables: base.GetVariables(),
		Layout:    "apis",
		Nodes:     []*consolepb.FlowNode{clone},
	}
	cfg, err := Compile(mini)
	if err != nil {
		return nil, nil, err
	}
	if len(cfg.APIs) == 0 {
		return nil, nil, fmt.Errorf("节点 %s 编译后没有请求配置", node.GetId())
	}
	return cfg, &cfg.APIs[0], nil
}

type compileContext struct {
	flow       *consolepb.Flow
	nodes      []*consolepb.FlowNode
	byID       map[string]*consolepb.FlowNode
	deps       map[string][]string
	nodeCtx    map[string]execCtx
	apiIndex   map[string]int
	apiNames   map[string]string
	cfg        *config.Config
	chaosBound bool
}

func newCompileContext(flow *consolepb.Flow) (*compileContext, error) {
	ctx := &compileContext{
		flow:     flow,
		byID:     map[string]*consolepb.FlowNode{},
		deps:     map[string][]string{},
		apiIndex: map[string]int{},
		apiNames: map[string]string{},
	}
	for _, node := range flow.GetNodes() {
		if node == nil || strings.TrimSpace(node.GetId()) == "" {
			continue
		}
		ctx.nodes = append(ctx.nodes, node)
		ctx.byID[node.GetId()] = node
	}
	for _, node := range ctx.nodes {
		ctx.deps[node.GetId()] = effectiveDeps(flow, node)
	}
	nodeCtx, err := computeNodeContexts(flow, ctx.nodes, ctx.deps)
	if err != nil {
		return nil, err
	}
	ctx.nodeCtx = nodeCtx
	return ctx, nil
}

func (c *compileContext) compile() (*config.Config, error) {
	cfg := settingsToConfig(c.flow.GetSettings())
	if c.flow.GetSettings().GetChaos() != nil {
		c.chaosBound = true
	}
	vars, err := mapFromVariables(c.flow.GetVariables())
	if err != nil {
		return nil, err
	}
	cfg.Variables = vars
	c.cfg = cfg

	// 第一遍：请求节点 → APIConfig
	for _, node := range c.nodes {
		if !isRequestType(node.GetType()) {
			continue
		}
		req, err := requestConfigOfTypedNode(node)
		if err != nil {
			return nil, err
		}
		applyNodeProtocolDefaults(cfg, node)
		depNames := c.upstreamRequestNames(node.GetId())
		exec := c.nodeCtx[node.GetId()]
		condition := strings.TrimSpace(node.GetCondition())
		if condition == "" && len(exec.conds) > 0 {
			condition = exec.conds[0]
		}
		if condition != "" && len(exec.conds) > 0 && condition != exec.conds[0] {
			return nil, fmt.Errorf("节点 %s 同时配置了自身条件与上游条件，第一版不支持条件组合", node.GetId())
		}
		api := requestToAPI(compileName(node), req, condition, node.GetThinkTime(), depNames)
		if exec.once {
			api.Once = true
		}
		if exec.repeat > 1 {
			base := api.Repeat
			if base < 1 {
				base = 1
			}
			api.Repeat = base * exec.repeat
		}
		c.apiIndex[node.GetId()] = len(cfg.APIs)
		c.apiNames[node.GetId()] = api.Name
		cfg.APIs = append(cfg.APIs, api)
	}
	if len(cfg.APIs) == 0 {
		return nil, fmt.Errorf("编译后没有可执行的请求节点")
	}

	// 第二遍：动作块与故障注入
	for _, node := range c.nodes {
		if err := c.applyActionNode(node); err != nil {
			return nil, err
		}
	}
	return cfg, nil
}

func (c *compileContext) upstreamRequestIDs(nodeID string) []string {
	return nearestUpstreamRequests(nodeID, c.deps, c.byID)
}

func (c *compileContext) upstreamRequestNames(nodeID string) []string {
	ids := c.upstreamRequestIDs(nodeID)
	out := make([]string, 0, len(ids))
	for _, id := range ids {
		out = append(out, compileName(c.byID[id]))
	}
	return out
}

func (c *compileContext) upstreamAPIIndices(nodeID string) []int {
	ids := c.upstreamRequestIDs(nodeID)
	out := make([]int, 0, len(ids))
	for _, id := range ids {
		if idx, ok := c.apiIndex[id]; ok {
			out = append(out, idx)
		}
	}
	return out
}

// ensureNoCondition 动作块无条件语义，位于条件分支内时明确报错而不是静默忽略
//
// [EN] Action blocks have no conditional semantics; being inside a branch is an explicit error.
func (c *compileContext) ensureNoCondition(node *consolepb.FlowNode) error {
	if strings.TrimSpace(node.GetCondition()) != "" || len(c.nodeCtx[node.GetId()].conds) > 0 {
		return fmt.Errorf("节点 %s（%s）位于条件控制内，第一版暂不支持条件化执行", node.GetId(), nodeTypeShort(node.GetType()))
	}
	return nil
}

func (c *compileContext) applyActionNode(node *consolepb.FlowNode) error {
	if node == nil || isRequestType(node.GetType()) {
		return nil
	}
	switch node.GetType() {
	case consolepb.FlowNodeType_FLOW_NODE_TYPE_LOOP,
		consolepb.FlowNodeType_FLOW_NODE_TYPE_BRANCH,
		consolepb.FlowNodeType_FLOW_NODE_TYPE_PARALLEL,
		consolepb.FlowNodeType_FLOW_NODE_TYPE_ONCE,
		consolepb.FlowNodeType_FLOW_NODE_TYPE_SUBFLOW:
		return nil
	case consolepb.FlowNodeType_FLOW_NODE_TYPE_WAIT:
		if err := c.ensureNoCondition(node); err != nil {
			return err
		}
		duration := durOf(node.GetWait().GetDuration())
		if duration <= 0 {
			return fmt.Errorf("WAIT 节点 %s 的等待时长必须大于 0", node.GetId())
		}
		indices := c.upstreamAPIIndices(node.GetId())
		if len(indices) == 0 {
			addThinkDelay(&c.cfg.ThinkTime, duration)
			return nil
		}
		for _, idx := range indices {
			addThinkDelay(&c.cfg.APIs[idx].ThinkTime, duration)
		}
		return nil
	case consolepb.FlowNodeType_FLOW_NODE_TYPE_SCRIPT:
		if err := c.ensureNoCondition(node); err != nil {
			return err
		}
		script := scriptToConfig(node.GetScript())
		if script == nil {
			return fmt.Errorf("SCRIPT 节点 %s 缺少配置", node.GetId())
		}
		indices := c.upstreamAPIIndices(node.GetId())
		if len(indices) == 0 {
			if c.cfg.Script != nil {
				return fmt.Errorf("SCRIPT 节点 %s 与全局脚本钩子冲突", node.GetId())
			}
			c.cfg.Script = script
			return nil
		}
		for _, idx := range indices {
			if c.cfg.APIs[idx].Script != nil {
				return fmt.Errorf("SCRIPT 节点 %s 的上游请求 %s 已有脚本钩子", node.GetId(), c.cfg.APIs[idx].Name)
			}
			c.cfg.APIs[idx].Script = script
		}
		return nil
	case consolepb.FlowNodeType_FLOW_NODE_TYPE_EXTRACT:
		if err := c.ensureNoCondition(node); err != nil {
			return err
		}
		extractor := extractorToConfig(node.GetExtract())
		if strings.TrimSpace(extractor.Name) == "" {
			return fmt.Errorf("EXTRACT 节点 %s 缺少提取变量名", node.GetId())
		}
		indices := c.upstreamAPIIndices(node.GetId())
		if len(indices) == 0 {
			return fmt.Errorf("EXTRACT 节点 %s 没有上游请求节点，无法确定提取目标", node.GetId())
		}
		for _, idx := range indices {
			c.cfg.APIs[idx].Extractors = append(c.cfg.APIs[idx].Extractors, extractor)
		}
		return nil
	case consolepb.FlowNodeType_FLOW_NODE_TYPE_ASSERT:
		if err := c.ensureNoCondition(node); err != nil {
			return err
		}
		rules := verifiesToConfig(node.GetAssert().GetRules())
		if len(rules) == 0 {
			return fmt.Errorf("ASSERT 节点 %s 至少需要一条断言规则", node.GetId())
		}
		indices := c.upstreamAPIIndices(node.GetId())
		if len(indices) == 0 {
			return fmt.Errorf("ASSERT 节点 %s 没有上游请求节点，无法确定断言目标", node.GetId())
		}
		for _, idx := range indices {
			c.cfg.APIs[idx].Verify = append(c.cfg.APIs[idx].Verify, rules...)
		}
		return nil
	case consolepb.FlowNodeType_FLOW_NODE_TYPE_SET_VARIABLE:
		if err := c.ensureNoCondition(node); err != nil {
			return err
		}
		vars, err := mapFromVariables(node.GetSetVariable().GetVariables())
		if err != nil {
			return err
		}
		if len(vars) == 0 {
			return fmt.Errorf("SET_VARIABLE 节点 %s 至少需要一个变量", node.GetId())
		}
		if c.cfg.Variables == nil {
			c.cfg.Variables = map[string]any{}
		}
		for key, value := range vars {
			c.cfg.Variables[key] = value
		}
		return nil
	case consolepb.FlowNodeType_FLOW_NODE_TYPE_CHAOS_INJECT:
		if err := c.ensureNoCondition(node); err != nil {
			return err
		}
		chaos := chaosToConfig(node.GetChaos())
		if chaos == nil {
			return fmt.Errorf("CHAOS_INJECT 节点 %s 缺少配置", node.GetId())
		}
		if c.chaosBound {
			return fmt.Errorf("流程已配置全局混沌或已有 CHAOS_INJECT 节点，仅支持一个混沌来源")
		}
		c.cfg.Chaos = chaos
		c.chaosBound = true
		return nil
	default:
		return nil
	}
}

func applyNodeProtocolDefaults(cfg *config.Config, node *consolepb.FlowNode) {
	switch node.GetType() {
	case consolepb.FlowNodeType_FLOW_NODE_TYPE_GRPC_REQUEST:
		if cfg.GRPC == nil && node.GetGrpc() != nil {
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
		if cfg.Protocol == "" {
			cfg.Protocol = config.ProtocolGRPC
		}
	case consolepb.FlowNodeType_FLOW_NODE_TYPE_WS_SESSION:
		if cfg.WebSocket == nil && node.GetWs() != nil {
			ws := node.GetWs()
			cfg.WebSocket = &config.WebSocketConfig{
				PingInterval: durOf(ws.GetPingInterval()),
				PingTimeout:  durOf(ws.GetPingTimeout()),
			}
		}
		if cfg.Protocol == "" {
			cfg.Protocol = config.ProtocolWebSocket
		}
	case consolepb.FlowNodeType_FLOW_NODE_TYPE_KAFKA_REQUEST:
		if cfg.Protocol == "" {
			cfg.Protocol = config.ProtocolKafka
		}
	case consolepb.FlowNodeType_FLOW_NODE_TYPE_REDIS_COMMAND:
		if cfg.Protocol == "" {
			cfg.Protocol = config.ProtocolRedis
		}
	}
}

func addThinkDelay(target **config.ThinkTimeConfig, delay time.Duration) {
	if target == nil || delay <= 0 {
		return
	}
	if *target == nil {
		*target = &config.ThinkTimeConfig{Type: config.ThinkTimeConstant, Delay: delay}
		return
	}
	clone := **target
	clone.Delay += delay
	if clone.Type == "" {
		clone.Type = config.ThinkTimeConstant
	}
	*target = &clone
}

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
			break
		}
		child := sf.GetSubflow().GetFlow()
		expandedChild, err := expandSubflows(child)
		if err != nil {
			return nil, err
		}
		if err := mergeSubflowVars(out, expandedChild); err != nil {
			return nil, err
		}
		if len(expandedChild.GetNodes()) > 0 {
			if err := inlineChildFlow(out, sf, expandedChild); err != nil {
				return nil, err
			}
		}
		inlined[sf.GetId()] = true
		sf.GetSubflow().Flow = nil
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
