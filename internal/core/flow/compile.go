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
