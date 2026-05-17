/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\config\flow_document.go
 * @Description: 积木流程在 YAML 用例里的扩展段：承载 apis 无法表达的控制块、动作块与显式边
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import "time"

// FlowDocument 积木编排扩展段
//
// 请求节点仍然落在 apis 里，保证现有的 Loader / 执行器 / 导入导出链路完全不受影响；
// FlowDocument 只补充画布需要的额外信息：控制块与动作块节点、显式依赖边、请求节点无法用
// APIConfig 表达的元信息（重试、超时、禁用标记与自定义节点 ID）。
//
// [EN] Flow extension section. Request nodes stay in `apis` so the existing loader, executor
// [EN] and import/export paths keep working unchanged; FlowDocument only carries extra canvas data:
// [EN] control/action nodes, explicit edges, and request-node metadata APIConfig cannot express.
type FlowDocument struct {
	// Layout 布局形态：apis（默认，多接口列表）或 single（顶层单接口写法）
	Layout string `json:"layout,omitempty" yaml:"layout,omitempty"`
	// Nodes 非请求节点（控制块、动作块）
	Nodes []FlowDocumentNode `json:"nodes,omitempty" yaml:"nodes,omitempty"`
	// Edges 显式依赖边；仅在边带条件或无法由 depends_on 推导时出现
	Edges []FlowDocumentEdge `json:"edges,omitempty" yaml:"edges,omitempty"`
	// RequestMeta 请求节点的额外元信息，键为接口名（无名接口用 api_N）
	RequestMeta map[string]FlowNodeMeta `json:"request_meta,omitempty" yaml:"request_meta,omitempty"`
}

// FlowDocumentEdge 显式依赖边：to 依赖 from
//
// [EN] Explicit dependency edge: `to` depends on `from`.
type FlowDocumentEdge struct {
	From      string `json:"from" yaml:"from"`
	To        string `json:"to" yaml:"to"`
	Condition string `json:"condition,omitempty" yaml:"condition,omitempty"`
}

// FlowNodeMeta 节点元信息：无法写进 APIConfig 的重试、超时、禁用与自定义 ID
//
// [EN] Node metadata that cannot be written into APIConfig: retry, timeout, disabled flag and custom ID.
type FlowNodeMeta struct {
	ID      string        `json:"id,omitempty" yaml:"id,omitempty"`
	Retry   int           `json:"retry,omitempty" yaml:"retry,omitempty"`
	Timeout time.Duration `json:"timeout,omitempty" yaml:"timeout,omitempty"`
	Enabled *bool         `json:"enabled,omitempty" yaml:"enabled,omitempty"`
}

// FlowDocumentNode 非请求节点：控制块、动作块与故障注入块
//
// [EN] Non-request node: control block, action block or chaos injection block.
type FlowDocumentNode struct {
	ID        string                `json:"id" yaml:"id"`
	Type      string                `json:"type" yaml:"type"` // WAIT / SCRIPT / EXTRACT / ASSERT / SET_VARIABLE / LOOP / BRANCH / PARALLEL / ONCE / SUBFLOW / CHAOS_INJECT
	Name      string                `json:"name,omitempty" yaml:"name,omitempty"`
	DependsOn []string              `json:"depends_on,omitempty" yaml:"depends_on,omitempty"`
	Condition string                `json:"condition,omitempty" yaml:"condition,omitempty"`
	Retry     int                   `json:"retry,omitempty" yaml:"retry,omitempty"`
	Timeout   time.Duration         `json:"timeout,omitempty" yaml:"timeout,omitempty"`
	Enabled   *bool                 `json:"enabled,omitempty" yaml:"enabled,omitempty"`
	ThinkTime *ThinkTimeConfig      `json:"think_time,omitempty" yaml:"think_time,omitempty"`
	Wait      *FlowWaitDocument     `json:"wait,omitempty" yaml:"wait,omitempty"`
	Script    *ScriptConfig         `json:"script,omitempty" yaml:"script,omitempty"`
	Extract   *ExtractorConfig      `json:"extract,omitempty" yaml:"extract,omitempty"`
	Assert    *FlowAssertDocument   `json:"assert,omitempty" yaml:"assert,omitempty"`
	SetVar    map[string]any        `json:"set_variable,omitempty" yaml:"set_variable,omitempty"`
	Loop      *FlowLoopDocument     `json:"loop,omitempty" yaml:"loop,omitempty"`
	Branch    *FlowBranchDocument   `json:"branch,omitempty" yaml:"branch,omitempty"`
	Parallel  *FlowParallelDocument `json:"parallel,omitempty" yaml:"parallel,omitempty"`
	Once      *FlowOnceDocument     `json:"once,omitempty" yaml:"once,omitempty"`
	Subflow   *FlowSubflowDocument  `json:"subflow,omitempty" yaml:"subflow,omitempty"`
	Chaos     *ChaosConfig          `json:"chaos,omitempty" yaml:"chaos,omitempty"`
}

// FlowWaitDocument 等待块配置
//
// [EN] Wait block configuration.
type FlowWaitDocument struct {
	Duration time.Duration `json:"duration,omitempty" yaml:"duration,omitempty"`
}

// FlowAssertDocument 断言块配置
//
// [EN] Assertion block configuration.
type FlowAssertDocument struct {
	Rules []VerifyConfig `json:"rules,omitempty" yaml:"rules,omitempty"`
}

// FlowLoopDocument 循环块配置
//
// [EN] Loop block configuration.
type FlowLoopDocument struct {
	Times int `json:"times,omitempty" yaml:"times,omitempty"`
}

// FlowBranchDocument 分支块配置
//
// [EN] Branch block configuration.
type FlowBranchDocument struct {
	Condition string `json:"condition,omitempty" yaml:"condition,omitempty"`
}

// FlowParallelDocument 并行块配置
//
// [EN] Parallel block configuration.
type FlowParallelDocument struct {
	Concurrency int `json:"concurrency,omitempty" yaml:"concurrency,omitempty"`
}

// FlowOnceDocument 仅一次块配置
//
// [EN] Once block configuration.
type FlowOnceDocument struct{}

// FlowSubflowDocument 子流程引用：YAML 视图只保存 flow_id，内嵌定义仅用于即时编译
//
// [EN] Subflow reference: the YAML view only stores flow_id; embedded definitions are compile-only.
type FlowSubflowDocument struct {
	FlowID string `json:"flow_id,omitempty" yaml:"flow_id,omitempty"`
}
