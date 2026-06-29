/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-06 00:00:00
 * @FilePath: \go-stress\config\setup.go
 * @Description: 准备阶段配置：主压测前按序跑一遍造数/预热链
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import "time"

// SetupConfig 准备阶段：主压测开始前先跑一遍的 API 链
//
// 与 Hook 对称：Setup 在前造、Hook 在后清。写路径压测的前置条件往往是
// 「先有 1000 个对象」，把它们写成配置而不是让人手动点一遍，
// 才能让「造数据 + 真消费」的链路可反复执行
//
// 执行语义：
//   - 单并发按依赖顺序跑，有 depends_on 时按拓扑序，否则按声明顺序
//   - 每轮序列取一行 CSV 数据（未配置 CSV 时无数据可注入）
//   - 提取到的变量在阶段结束后写进共享变量表，主压测各并发直接可用
//   - 请求与断言单独统计，不计入主压测报告：准备耗时混进性能结论就再也解释不清
type SetupConfig struct {
	// Timeout 准备阶段总超时，留空取 60s
	Timeout time.Duration `json:"timeout,omitempty" yaml:"timeout,omitempty"`

	// APIs 准备请求链，写法与顶层 apis 完全一致
	APIs []APIConfig `json:"apis,omitempty" yaml:"apis,omitempty"`

	// Rounds 跑几轮序列，留空取「配置了 CSV 时为数据行数，否则 1」
	//
	// 造 N 个对象就配 N 行参数并让每轮取一行，比把 N 写死在这里更灵活
	Rounds uint64 `json:"rounds,omitempty" yaml:"rounds,omitempty"`

	// ContinueOnError 准备阶段出现失败时是否继续主压测，默认 false
	//
	// 默认中断：前置数据没造出来，后面的压测结果解释不了（大量 404 与性能无关）
	ContinueOnError bool `json:"continue_on_error,omitempty" yaml:"continue_on_error,omitempty"`
}

// Enabled 是否配置了准备链
func (s *SetupConfig) Enabled() bool {
	return s != nil && len(s.APIs) > 0
}

// DefaultSetupTimeout 准备阶段的默认总超时
const DefaultSetupTimeout = 60 * time.Second

// TimeoutOrDefault 返回生效的超时
func (s *SetupConfig) TimeoutOrDefault() time.Duration {
	if s == nil || s.Timeout <= 0 {
		return DefaultSetupTimeout
	}
	return s.Timeout
}
