/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\core\flow\compile_nodes.go
 * @Description: 动作节点编译与协议默认值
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
)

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
	case consolepb.FlowNodeType_FLOW_NODE_TYPE_MQTT_PUBLISH:
		if cfg.Protocol == "" {
			cfg.Protocol = config.ProtocolMQTT
		}
	case consolepb.FlowNodeType_FLOW_NODE_TYPE_SOCKET_REQUEST:
		if cfg.Protocol == "" {
			cfg.Protocol = config.ProtocolSocket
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
