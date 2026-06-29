/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\scripting\golang\symbols.go
 * @Description: Go 脚本可用的符号（宿主包 + 全部模板函数 + 标准库白名单）
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package golang

import (
	"path"
	"reflect"

	"github.com/kamalyes/go-stress/pkg/scripting"
	"github.com/traefik/yaegi/interp"
	"github.com/traefik/yaegi/stdlib"
)

// scriptingPkgPath 宿主注入给脚本的包路径，脚本里一般别名成 rt
const scriptingPkgPath = "github.com/kamalyes/go-stress/pkg/scripting"

// scriptingPkgName 该包的包名
const scriptingPkgName = "scripting"

// stdlibWhitelist 脚本可用的标准库子集
//
// 只放「算值」需要的包：字符串/数值处理、编码、哈希与时间
// os、net、io、reflect 这类能碰到宿主环境的能力一概不给
var stdlibWhitelist = []string{
	"fmt",
	"strings",
	"strconv",
	"bytes",
	"sort",
	"errors",
	"time",
	"math",
	"encoding/hex",
	"encoding/base64",
	"encoding/json",
	"crypto/hmac",
	"crypto/md5",
	"crypto/sha256",
	"net/url",
}

// projectExports 本项目暴露给脚本的符号
//
// 模板里的 {{randomInt}}、{{sha256}} 等函数全部导出为 Go 导出名
// （RandomInt、SHA256），与 Lua/JS/exec 用同一套函数，只是命名遵循 Go 规范
func projectExports() interp.Exports {
	symbols := map[string]reflect.Value{
		// 类型符号用「该类型的空指针」表达，脚本据此声明 *rt.GoContext
		"GoContext": reflect.ValueOf((*scripting.GoContext)(nil)),
		"Request":   reflect.ValueOf((*scripting.Request)(nil)),
		"Response":  reflect.ValueOf((*scripting.Response)(nil)),
		"Phase":     reflect.ValueOf((*scripting.Phase)(nil)),

		// 阶段常量：脚本里可用来区分本次调用所处阶段
		"PhaseRequest":  reflect.ValueOf(scripting.PhaseRequest),
		"PhaseResponse": reflect.ValueOf(scripting.PhaseResponse),

		// 中断检查点：引擎会把 rt.CheckAbort("<实例 key>") 插进函数入口与循环体
		"CheckAbort": reflect.ValueOf(scripting.CheckAbort),

		// 脚本专用补充（模板没有）：HMAC 签名与 JSON 取值
		"HMACSHA256": reflect.ValueOf(scripting.HMACSHA256),
		"JSONPath":   reflect.ValueOf(scripting.JSONPath),
	}

	// 模板函数逐个导出：远端脚本里写 rt.RandomInt(1, 100)、rt.SHA256(s)
	for _, fn := range scripting.TemplateFuncList() {
		name := goExportName(fn.Name)
		if name == "" {
			continue
		}
		if _, exists := symbols[name]; exists {
			continue
		}
		symbols[name] = reflect.ValueOf(fn.Value())
	}

	return interp.Exports{
		// yaegi 的符号表 key 为 importPath/packageName，值才是包内符号
		scriptingPkgPath + "/" + scriptingPkgName: symbols,
	}
}

// stdlibExports 从 stdlib.Symbols 里按白名单挑包
//
// 整包 Use(stdlib.Symbols) 会把几百个标准库塞进解释器，初始化慢、内存占用大；
// 脚本真正用得上的只有上面那几个包
func stdlibExports() interp.Exports {
	exports := make(interp.Exports, len(stdlibWhitelist))
	for _, importPath := range stdlibWhitelist {
		// stdlib.Symbols 的 key 形如 net/url/url，即 importPath/packageName
		key := importPath + "/" + path.Base(importPath)
		symbols, ok := stdlib.Symbols[key]
		if !ok {
			continue
		}
		exports[key] = symbols
	}
	return exports
}
