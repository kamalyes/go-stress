/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\core\flow\edit.go
 * @Description: 流程 IR 编辑辅助与旧用例结构迁移：供旧编排接口与存量用例统一收敛到 Flow IR
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package flow

import (
	"bytes"
	"fmt"
	"strings"

	consolepb "github.com/kamalyes/go-stress/apis/console"
	"github.com/kamalyes/go-stress/internal/config"
	"gopkg.in/yaml.v3"
)

// RequestConfigOfNode 取请求节点的请求配置指针，供旧编排接口就地修改
//
// [EN] Returns the request-config pointer of a request node for in-place edits.
func RequestConfigOfNode(node *consolepb.FlowNode) (*consolepb.FlowRequestConfig, error) {
	if node == nil {
		return nil, fmt.Errorf("节点为空")
	}
	return requestConfigOfTypedNode(node)
}

// NodeFromAPIConfig 把接口配置转成 HTTP 请求节点（孤立节点，不含依赖）
//
// [EN] Converts an API config into a standalone HTTP request node.
func NodeFromAPIConfig(api config.APIConfig, id string) *consolepb.FlowNode {
	if strings.TrimSpace(id) == "" {
		id = strings.TrimSpace(api.Name)
	}
	node := &consolepb.FlowNode{
		Id:        id,
		Type:      consolepb.FlowNodeType_FLOW_NODE_TYPE_HTTP_REQUEST,
		Name:      strings.TrimSpace(api.Name),
		Condition: api.Condition,
		ThinkTime: thinkTimeFromConfig(api.ThinkTime),
		Config:    &consolepb.FlowNode_Http{Http: requestFromAPI(api)},
	}
	return node
}

// HasFlowSection 判断用例正文里是否已经写了 flow 扩展段
//
// [EN] Reports whether the case YAML already contains a `flow` section.
func HasFlowSection(data []byte) bool {
	var root yaml.Node
	if err := yaml.Unmarshal(data, &root); err != nil {
		return false
	}
	if len(root.Content) == 0 {
		return false
	}
	doc := root.Content[0]
	if doc.Kind != yaml.MappingNode {
		return false
	}
	for i := 0; i+1 < len(doc.Content); i += 2 {
		if strings.EqualFold(doc.Content[i].Value, "flow") {
			return true
		}
	}
	return false
}

// MigrateLegacy 把旧用例正文迁移为含 flow 扩展段的新结构
//
// 已经带 flow 段的正文原样返回（changed=false）；旧正文按统一 IR 重新渲染，
// 显式写出 layout 与由 depends_on 推导出的边，打开场景即可看到完整积木。
//
// [EN] Migrates a legacy case body to the new structure with an explicit `flow` section.
// [EN] Bodies that already have a `flow` section are returned unchanged.
func MigrateLegacy(content []byte) ([]byte, bool, error) {
	if len(bytes.TrimSpace(content)) == 0 {
		return content, false, nil
	}
	if HasFlowSection(content) {
		return content, false, nil
	}
	parsed, err := Parse(content)
	if err != nil {
		return content, false, err
	}
	// Kafka / Redis 用例的协议配置（kafka/redis 段、apis[].topic/key 等）不在积木流程 IR 中，
	// 迁移会被重新渲染成普通请求节点并丢掉这些字段，因此保持原 YAML 不动
	// [EN] Kafka/Redis protocol sections (kafka/redis, apis[].topic/key) are not represented in
	// the flow IR; migrating would drop them, so keep those cases as plain YAML.
	if !flowSupportsProtocol(parsed.GetSettings().GetProtocol()) {
		return content, false, nil
	}
	if len(parsed.GetNodes()) == 0 {
		return content, false, nil
	}
	rendered, err := renderFlow(parsed, true)
	if err != nil {
		return content, false, err
	}
	return rendered, true, nil
}

// flowSupportsProtocol 判断协议是否可无损迁移为积木流程结构
//
// [EN] Reports whether a protocol can be migrated to the flow IR without losing config fields.
func flowSupportsProtocol(protocol string) bool {
	switch config.ProtocolType(strings.ToLower(strings.TrimSpace(protocol))) {
	case config.ProtocolKafka, config.ProtocolRedis:
		return false
	default:
		return true
	}
}
