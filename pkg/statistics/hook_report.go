/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-19 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-19 00:00:00
 * @FilePath: \go-stress\statistics\hook_report.go
 * @Description: 收尾清理结果：让「数据有没有清干净」也进入报告
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package statistics

import "time"

// 清理结果状态
const (
	// HookStatusPassed 清理链全部通过
	HookStatusPassed = "passed"
	// HookStatusFailed 清理链有请求失败或断言未通过
	HookStatusFailed = "failed"
	// HookStatusError 清理链没跑起来（配置错误等）
	HookStatusError = "error"
)

// HookReport 收尾清理执行结果
//
// 清理是压测的一部分：数据没清干净，下一轮的结果就不干净因此它必须
// 与主报告放在一起，而不是只留一行日志主报告的达标线仍然只针对压测本身，
// 清理失败不会把性能结论判错，但会在报告里显式标红
type HookReport struct {
	Status   string        `json:"status"`          // passed / failed / error
	Requests uint64        `json:"requests"`        // 清理请求数
	Failed   uint64        `json:"failed"`          // 失败请求数
	Duration time.Duration `json:"duration"`        // 清理耗时
	Error    string        `json:"error,omitempty"` // 失败原因（有则填）
	APIs     []string      `json:"apis,omitempty"`  // 清理链上的 API 名称
}
