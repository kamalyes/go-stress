/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-22 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-22 00:00:00
 * @FilePath: \go-stress\config\hook.go
 * @Description: 收尾钩子配置：压测结束后执行一次清理链
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import "time"

// HookConfig 收尾钩子：主压测结束后执行一次，用于清理本轮造出来的测试数据
//
// 写路径的压测一定会留下东西：待支付订单、pending 的资源位、临时联系人
// 没有清理就只能人工收拾，于是「造数据 + 真消费」的混合场景无法反复跑
// 这里复用完整的 API 能力（host/headers/script/依赖/提取器），清理请求
// 与业务请求走同一套签名与登录链，不必另写一份脚本
//
// 执行语义：
//   - 单并发、单轮，按依赖顺序把 apis 各跑一遍（有提取器时按依赖拓扑排序）
//   - 失败只告警，不影响本轮压测结论：数据没清干净是运维问题，不是性能问题
//   - 用户中断（Ctrl+C）时同样会执行，中断后更需要收拾现场
type HookConfig struct {
	// Timeout 清理阶段总超时，留空取 30s
	Timeout time.Duration `json:"timeout,omitempty" yaml:"timeout,omitempty"`

	// APIs 清理请求链，写法与顶层 apis 完全一致
	APIs []APIConfig `json:"apis,omitempty" yaml:"apis,omitempty"`
}

// Enabled 是否配置了清理链
func (h *HookConfig) Enabled() bool {
	return h != nil && len(h.APIs) > 0
}
