/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-20 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-20 00:00:00
 * @FilePath: \go-stress\statistics\error_groups.go
 * @Description: 错误消息归一化聚合
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package statistics

import (
	"regexp"
	"sort"
	"strings"
)

// ErrorGroup 归一化之后的错误分组
//
// 原始 Errors 表按完整消息计数，于是「connect to 10.0.0.1:80: timeout」和
// 「connect to 10.0.0.2:81: timeout」被当成两条不同错误，
// 一百台机器就是一百行——把其中的数字与 ID 抹掉后才能看出「其实只有一类问题」
type ErrorGroup struct {
	// Pattern 归一化后的消息模式（数字、ID 用占位符替换）
	Pattern string `json:"pattern"`
	// Count 命中该模式的请求数
	Count uint64 `json:"count"`
	// Example 该组里出现次数最多的一条原始消息
	Example string `json:"example,omitempty"`
}

// maxErrorGroups 报告里最多展示的错误分组数
const maxErrorGroups = 20

var (
	// errorUUIDPattern UUID / 长十六进制 ID
	errorUUIDPattern = regexp.MustCompile(`\b[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}\b`)
	// errorHexPattern 连续十六进制串（请求 ID、哈希、十六进制句柄）
	errorHexPattern = regexp.MustCompile(`\b[0-9a-fA-F]{12,}\b`)
	// errorNumberPattern 整数与浮点数
	//
	// 不能加 \b：错误消息里大量出现「timeout after 3s」「12ms」这种数字紧跟单位的写法，
	// 词边界会把它们整个漏掉，于是同一类超时按秒数散成几十组
	errorNumberPattern = regexp.MustCompile(`\d+(\.\d+)?`)
	// errorSpacePattern 连续空白
	errorSpacePattern = regexp.MustCompile(`\s+`)
	// errorHTTPStatusPattern 「HTTP 503」这类状态码：503 与 429 是两种问题，不能抹成同一个 <n>
	errorHTTPStatusPattern = regexp.MustCompile(`\bHTTP ([1-5]\d\d)\b`)
)

// statusDigitShift 状态码数字暂存时挪到的私用区起点：躲过数字替换后再挪回来
const statusDigitShift = 0xE000 - '0'

// shiftDigits 把字符串里的数字挪进（shift>0）或挪出（shift<0）私用区
func shiftDigits(s string, shift rune) string {
	lo, hi := '0', '9'
	if shift < 0 {
		lo, hi = '0'-shift, '9'-shift
	}
	return strings.Map(func(r rune) rune {
		if r >= lo && r <= hi {
			return r + shift
		}
		return r
	}, s)
}

// NormalizeError 把一条错误消息归一化成可聚合的模式
//
// 只抹掉「每次都不同」的部分（ID、数字、空白），保留错误类型、措辞与 HTTP 状态码：
// 归一化过度会把不同问题合并成一条，那比不聚合更误导
func NormalizeError(msg string) string {
	if msg == "" {
		return ""
	}
	msg = errorUUIDPattern.ReplaceAllString(msg, "<id>")
	msg = errorHexPattern.ReplaceAllString(msg, "<id>")
	msg = errorHTTPStatusPattern.ReplaceAllStringFunc(msg, func(m string) string { return shiftDigits(m, statusDigitShift) })
	msg = errorNumberPattern.ReplaceAllString(msg, "<n>")
	msg = shiftDigits(msg, -statusDigitShift)
	msg = errorSpacePattern.ReplaceAllString(msg, " ")
	return strings.TrimSpace(msg)
}

// BuildErrorGroups 把原始错误计数表聚合成归一化分组
//
// 入参就是 Report.Errors 的同一份数据，不增加热路径成本：
// 归一化只在构建报告时做一次
func BuildErrorGroups(errors map[string]uint64) []ErrorGroup {
	if len(errors) == 0 {
		return nil
	}

	type accumulator struct {
		count uint64
		// exampleCount 当前示例对应的原始消息次数
		example      string
		exampleCount uint64
	}
	groups := make(map[string]*accumulator, len(errors))
	for msg, count := range errors {
		pattern := NormalizeError(msg)
		if pattern == "" {
			continue
		}
		acc, ok := groups[pattern]
		if !ok {
			acc = &accumulator{}
			groups[pattern] = acc
		}
		acc.count += count
		// 示例取组内出现最多的那条原始消息，而不是遍历到的第一条：
		// map 遍历顺序随机，不这样做同一个报告两次生成会给出不同示例
		if count > acc.exampleCount {
			acc.example = msg
			acc.exampleCount = count
		}
	}

	out := make([]ErrorGroup, 0, len(groups))
	for pattern, acc := range groups {
		out = append(out, ErrorGroup{Pattern: pattern, Count: acc.count, Example: acc.example})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Pattern < out[j].Pattern
	})
	if len(out) > maxErrorGroups {
		out = out[:maxErrorGroups]
	}
	return out
}
