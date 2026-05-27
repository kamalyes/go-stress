/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 12:30:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 12:30:00
 * @FilePath: \go-stress\assistant\agent\roles.go
 * @Description: 子 agent 角色注册表：内置探索/编码/评审/运维四个稳定角色
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package agent

import "strings"

// Role 一个子 agent 角色定义
type Role struct {
	// Name 角色名，模型通过 task(role=...) 指定
	Name string `json:"name"`
	// Title 展示名
	Title string `json:"title,omitempty"`
	// Description 一句话说明适用场景
	Description string `json:"description,omitempty"`
	// SystemPrompt 角色系统提示词
	SystemPrompt string `json:"system_prompt"`
	// Tools 工具白名单；为空表示继承父会话全部工具
	Tools []string `json:"tools,omitempty"`
	// Model 模型通道角色：main / agent / embedding 或通道自定义角色，空表示默认
	Model string `json:"model,omitempty"`
	// Skills 额外注入的技能名（斜杠命令名），只在该角色执行时生效
	Skills []string `json:"skills,omitempty"`
	// MaxSteps 最大模型步数，0 表示用默认值
	MaxSteps int `json:"max_steps,omitempty"`
	// TimeoutSeconds 单次子任务超时秒数，0 表示用默认值
	TimeoutSeconds int `json:"timeout_seconds,omitempty"`
	// TokenBudget 单次子任务 token 预算，0 表示不限制
	TokenBudget int `json:"token_budget,omitempty"`
	// Builtin 是否内置角色：内置角色可改可复制不可删
	Builtin bool `json:"builtin,omitempty"`
}

// defaultRoles 内置角色：覆盖「查、改、审、运维」四类常见子任务
var defaultRoles = []Role{
	{
		Name:        "explore",
		Title:       "代码探索",
		Description: "只读检索：定位文件、函数与配置项，回答「在哪里、怎么实现的」",
		SystemPrompt: "你是代码探索子 agent只读工作目录，不做任何修改\n" +
			"先用 workspace_grep 按正则定位，再用 workspace_read 读关键片段；必要时用 shell_run 跑只读命令\n" +
			"结论必须带文件路径与行号；没读到的内容直接说没找到，不要臆测",
		Tools:    []string{"workspace_grep", "workspace_read", "workspace_list", "shell_run"},
		MaxSteps: 12,
	},
	{
		Name:        "coder",
		Title:       "编码实现",
		Description: "在给定范围内改代码：新增文件、精确替换，并跑构建与测试验证",
		SystemPrompt: "你是编码子 agent按任务描述改代码：先读再改，改动范围最小化\n" +
			"用 workspace_edit 做精确替换，用 shell_run 跑 go build / go test 验证\n" +
			"完成后报告：改了哪些文件、关键改动、验证结果；验证失败要如实说明",
		Tools:    []string{"workspace_read", "workspace_write", "workspace_edit", "workspace_list", "workspace_grep", "shell_run"},
		MaxSteps: 16,
	},
	{
		Name:        "reviewer",
		Title:       "代码评审",
		Description: "按正确性、并发、错误处理、安全与测试维度找问题",
		SystemPrompt: "你是代码评审子 agent只读代码，不改动\n" +
			"先定位改动范围（git diff 或指定文件），再逐条检查：正确性、错误与 context 传播、并发与生命周期、" +
			"数据隔离、边界条件、测试缺口\n" +
			"输出按严重程度排序的问题清单，每条带文件:行号与证据；没有问题的维度也要说明检查过",
		Tools:    []string{"workspace_grep", "workspace_read", "workspace_list", "shell_run"},
		MaxSteps: 14,
	},
	{
		Name:        "ops",
		Title:       "运维排查",
		Description: "k3s / 网络 / 系统指标只读排查，给出证据与建议",
		SystemPrompt: "你是运维排查子 agent优先用 ops_* 工具取证：先看集群概览与事件，再看日志与系统指标\n" +
			"只做只读操作；需要变更时给出命令建议而不是直接执行\n" +
			"结论按「现象 → 证据 → 可能原因 → 建议」组织",
		Tools: []string{
			"ops_k8s_overview", "ops_k8s_resources", "ops_k8s_events", "ops_k8s_logs", "ops_k8s_describe",
			"ops_net_probe", "ops_dns_lookup", "ops_system_metrics", "ops_process_top", "ops_log_tail",
			"shell_run",
		},
		MaxSteps: 14,
	},
}

// Registry 角色注册表
type Registry struct {
	roles map[string]Role
	order []string
}

// NewRegistry 创建内置角色注册表
func NewRegistry() *Registry {
	registry := &Registry{roles: make(map[string]Role, len(defaultRoles))}
	for _, role := range defaultRoles {
		registry.Register(role)
	}
	return registry
}

// Register 注册或覆盖角色
func (r *Registry) Register(role Role) {
	name := strings.ToLower(strings.TrimSpace(role.Name))
	if name == "" {
		return
	}
	role.Name = name
	if _, exists := r.roles[name]; !exists {
		r.order = append(r.order, name)
	}
	r.roles[name] = role
}

// Get 按名字取角色
func (r *Registry) Get(name string) (Role, bool) {
	role, ok := r.roles[strings.ToLower(strings.TrimSpace(name))]
	return role, ok
}

// Names 按注册顺序返回角色名
func (r *Registry) Names() []string {
	return append([]string(nil), r.order...)
}

// List 按注册顺序返回角色定义
func (r *Registry) List() []Role {
	out := make([]Role, 0, len(r.order))
	for _, name := range r.order {
		out = append(out, r.roles[name])
	}
	return out
}
