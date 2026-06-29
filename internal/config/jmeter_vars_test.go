/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-02-10 17:10:28
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-02-10 17:20:16
 * @FilePath: \go-stress\internal\config\jmeter_vars_test.go
 * @Description: 测试 jmeter_vars.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestConvertVars(t *testing.T) {
	cases := map[string]string{
		"":                          "",
		"无变量":                       "无变量",
		"${token}":                  "{{.token}}",
		"a=${x}&b=${y}":             "a={{.x}}&b={{.y}}",
		"${user_name}":              "{{.user_name}}",
		"${a.b}":                    "{{.a.b}}",
		"https://${host}:8080/${p}": "https://{{.host}}:8080/{{.p}}",
		"${__time(yyyy,)}":          "${__time(yyyy,)}", // 内置函数不是变量，不改写
	}
	for in, want := range cases {
		assert.Equal(t, want, convertVars(in), "输入 %q", in)
	}
}

func TestHasJMeterFunc(t *testing.T) {
	assert.True(t, hasJMeterFunc("${__time(yyyy,)}"))
	assert.True(t, hasJMeterFunc(`{"t":"${__UUID()}"}`))
	assert.False(t, hasJMeterFunc("${token}"))
	assert.False(t, hasJMeterFunc("普通文本"))
}

func TestTranslateJMeterFuncs(t *testing.T) {
	cases := map[string]string{
		"":                                  "",
		"普通文本":                              "普通文本",
		"${__Random(1,100)}":                "{{randomInt 1 100}}",
		"${__Random( 1 , 100 )}":            "{{randomInt 1 100}}",
		"${__Random(-5,5,rand)}":            "{{randomInt -5 5}}",
		"${__RandomString(8)}":              "{{randomString 8}}",
		"${__RandomString(8,abcdef)}":       "{{randomString 8}}",
		"${__UUID()}":                       "{{uuid}}",
		"${__counter(FALSE)}":               "{{seq}}",
		"${__counter(TRUE,)}":               "{{seq}}",
		"${__counter()}":                    "{{seq}}",
		"${__time()}":                       "{{timestamp}}",
		"${__time(/1)}":                     "{{timestamp}}",
		"${__time(/1000)}":                  "{{unix}}",
		"${__time(/1000,now)}":              "{{unix}}",
		"n=${__Random(1,9)}&id=${__UUID()}": "n={{randomInt 1 9}}&id={{uuid}}",
		// 没有对应物的格式串不翻译，留给使用者处理
		"${__time(yyyy/MM/dd)}": "${__time(yyyy/MM/dd)}",
		"${__machineName()}":    "${__machineName()}",
		// 普通变量不归它管
		"${token}": "${token}",
	}
	for in, want := range cases {
		assert.Equal(t, want, translateJMeterFuncs(in), "输入 %q", in)
	}
}
