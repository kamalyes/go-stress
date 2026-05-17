/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\scripting\golang\goexport.go
 * @Description: 模板函数名到 Go 导出名的映射
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package golang

import "strings"

// goAcronyms 驼峰里出现的缩写，映射成 Go 习惯的全大写
var goAcronyms = map[string]string{
	"id":     "ID",
	"ip":     "IP",
	"mac":    "MAC",
	"url":    "URL",
	"uuid":   "UUID",
	"md5":    "MD5",
	"sha1":   "SHA1",
	"sha256": "SHA256",
	"rsa":    "RSA",
	"oaep":   "OAEP",
	"hmac":   "HMAC",
}

// goExportName 把模板函数名转成 Go 导出名
//
// randomInt -> RandomInt，md5 -> MD5，localIP -> LocalIP，base64Decode -> Base64Decode，
// hmacSHA256Base64 -> HMACSHA256Base64
// 非法名（空串或含非字母数字）返回空串，调用方跳过
func goExportName(name string) string {
	if name == "" {
		return ""
	}
	parts := splitCamel(name)
	if len(parts) == 0 {
		return ""
	}

	var b strings.Builder
	for _, part := range parts {
		lower := strings.ToLower(part)
		if acronym, ok := goAcronyms[lower]; ok {
			b.WriteString(acronym)
			continue
		}
		for i, r := range lower {
			if i == 0 {
				b.WriteString(strings.ToUpper(string(r)))
			} else {
				b.WriteRune(r)
			}
		}
	}
	return b.String()
}

// splitCamel 按驼峰与下划线切词
//
// randomIDCard -> random, ID, Card
// random_int   -> random, int
func splitCamel(name string) []string {
	var parts []string
	var current []rune
	runes := []rune(name)

	flush := func() {
		if len(current) > 0 {
			parts = append(parts, string(current))
			current = nil
		}
	}

	for i, r := range runes {
		switch {
		case r == '_' || r == '-' || r == ' ':
			flush()
		case i > 0 && isUpper(r):
			prev := runes[i-1]
			// 后面紧跟数字时不断词：SHA256、Base64 都要作为整体，
			// 否则 hmacSHA256Base64 会被拆成 hmac/SHA/A256/Base64
			nextLower := i+1 < len(runes) && !isUpper(runes[i+1]) && !isDigit(runes[i+1])
			if !isUpper(prev) || (isUpper(prev) && nextLower) {
				flush()
			}
			current = append(current, r)
		default:
			current = append(current, r)
		}
	}
	flush()
	return parts
}

func isUpper(r rune) bool { return r >= 'A' && r <= 'Z' }

func isDigit(r rune) bool { return r >= '0' && r <= '9' }
