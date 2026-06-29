/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\scripting\golang\goexport_test.go
 * @Description: 模板函数名到 Go 导出名映射测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package golang

import (
	"testing"

	"github.com/kamalyes/go-stress/pkg/scripting"
	"github.com/stretchr/testify/assert"
)

// TestGoExportName 驼峰与缩写映射必须稳定，脚本里写错名字会在求值时报 undefined
func TestGoExportName(t *testing.T) {
	cases := map[string]string{
		"randomInt":        "RandomInt",
		"randomUUID":       "RandomUUID",
		"randomIDCard":     "RandomIDCard",
		"localIP":          "LocalIP",
		"randomMAC":        "RandomMAC",
		"md5":              "MD5",
		"sha256":           "SHA256",
		"base64":           "Base64",
		"base64Decode":     "Base64Decode",
		"urlEncode":        "URLEncode",
		"unixNano":         "UnixNano",
		"toInt":            "ToInt",
		"dateFormat":       "DateFormat",
		"randomHexColor":   "RandomHexColor",
		"randomUserAgent":  "RandomUserAgent",
		"hmacSHA256Base64": "HMACSHA256Base64",
	}
	for input, want := range cases {
		assert.Equal(t, want, goExportName(input), input)
	}
}

// TestExportsCoverTemplateFuncs 全部模板函数都应有对应的 Go 导出符号
func TestExportsCoverTemplateFuncs(t *testing.T) {
	symbols := projectExports()[scriptingPkgPath+"/"+scriptingPkgName]
	for _, fn := range scripting.TemplateFuncList() {
		name := goExportName(fn.Name)
		_, ok := symbols[name]
		assert.True(t, ok, "模板函数 %s 缺少导出符号 %s", fn.Name, name)
	}
	// 脚本专用补充
	for _, name := range []string{"HMACSHA256", "JSONPath", "CheckAbort", "GoContext"} {
		_, ok := symbols[name]
		assert.True(t, ok, "缺少脚本专用符号 %s", name)
	}
}
