/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 10:20:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 10:20:00
 * @FilePath: \go-stress\distributed\common\status_codes.go
 * @Description: 状态码计数的线格式转换：Slave 端按码值索引，Proto 上用十进制字符串做键
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */

package common

import "strconv"

// StatusCodesToProto 把按码值索引的计数转成 proto 的字符串键
//
// Proto 的 map 只能是字符串键，Slave 端用整数索引便于统计；转换集中在这里，
// 两端才不会一边写零填充、一边按原样解析
//
// [EN] Turns counts keyed by status code into the proto's string keys. Proto maps only allow string keys while the slave
// keeps integers for counting; the conversion lives here so both sides never disagree on the spelling.
func StatusCodesToProto(codes map[int]int64) map[string]int64 {
	out := make(map[string]int64, len(codes))
	for code, count := range codes {
		out[strconv.Itoa(code)] = count
	}
	return out
}

// StatusCodesFromProto 把 proto 的字符串键还原成按码值索引的计数；无法解析的键按 0 处理
//
// [EN] Restores counts keyed by status code from the proto's string keys; an unparsable key counts as 0
func StatusCodesFromProto(codes map[string]int64) map[int]int64 {
	out := make(map[int]int64, len(codes))
	for key, count := range codes {
		code, err := strconv.Atoi(key)
		if err != nil {
			code = 0
		}
		out[code] = count
	}
	return out
}
