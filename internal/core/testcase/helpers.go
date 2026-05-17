/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 00:00:00
 * @FilePath: \go-stress\internal\core\testcase\helpers.go
 * @Description: 用例领域数值辅助：int64 安全收窄到 int32
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package testcase

import "math"

// clampInt32 把 int64 收窄到 int32 范围，避免观测值转换溢出
//
// [EN] Narrows an int64 into the int32 range so observation values never overflow.
func clampInt32(v int64) int32 {
	if v > math.MaxInt32 {
		return math.MaxInt32
	}
	if v < math.MinInt32 {
		return math.MinInt32
	}
	return int32(v)
}
