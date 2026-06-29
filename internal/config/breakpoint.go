/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 00:00:00
 * @FilePath: \go-stress\config\breakpoint.go
 * @Description: 破坏点配置到判定参数的转换
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import "github.com/kamalyes/go-stress/pkg/statistics"

// Spec 转成判定参数；未开启时返回零值
func (b *BreakpointConfig) Spec() statistics.BreakpointSpec {
	if b == nil {
		return statistics.BreakpointSpec{}
	}
	return statistics.BreakpointSpec{
		P95Ms:     float64(b.P95.Microseconds()) / 1000,
		ErrorRate: b.ErrorRate,
		Sustain:   b.Sustain,
		Delay:     b.Delay,
	}
}
