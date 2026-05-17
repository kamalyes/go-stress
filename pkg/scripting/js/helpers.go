/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\scripting\js\helpers.go
 * @Description: JS 内置函数：与模板函数同名同集合 + 签名/JSON 补充
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package js

import (
	"strings"

	"github.com/dop251/goja"
	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/pkg/scripting"
)

// registerHelpers 注册脚本可用的全部内置函数
//
// 模板里的 {{randomInt}}、{{sha256}} 等函数在这里同名可用，
// 不做 snake_case 别名：脚本与模板保持一套命名
func registerHelpers(vm *goja.Runtime, log logger.ILogger) {
	registerTemplateFuncs(vm)

	logFn := func(call goja.FunctionCall) goja.Value {
		parts := make([]string, 0, len(call.Arguments))
		for _, arg := range call.Arguments {
			parts = append(parts, arg.String())
		}
		msg := strings.Join(parts, " ")
		if log != nil {
			log.Infof("🪄 JS 脚本: %s", msg)
		}
		return vm.ToValue(msg)
	}
	_ = vm.Set("log", logFn)
	_ = vm.Set("print", logFn)

	// HMAC 签名：模板没有，脚本签名场景必需
	_ = vm.Set("hmacSHA256", func(key, data string) string {
		return scripting.HMACSHA256(key, data)
	})

	// JSON 取值：直接返回 JS 原生对象，脚本里可以继续取字段
	_ = vm.Set("jsonPath", func(call goja.FunctionCall) goja.Value {
		value, err := scripting.JSONPath(call.Argument(0).String(), call.Argument(1).String())
		if err != nil {
			panic(vm.NewGoError(err))
		}
		if value == nil {
			return goja.Null()
		}
		return vm.ToValue(value)
	})
}

// registerTemplateFuncs 把模板函数逐个挂成 JS 全局函数
//
// 参数与返回值统一走 scripting.TemplateFunc，语义与模板调用完全一致
func registerTemplateFuncs(vm *goja.Runtime) {
	for _, fn := range scripting.TemplateFuncList() {
		fn := fn
		_ = vm.Set(fn.Name, func(call goja.FunctionCall) goja.Value {
			args := make([]any, len(call.Arguments))
			for i, arg := range call.Arguments {
				args[i] = arg.Export()
			}
			results, err := fn.Invoke(args)
			if err != nil {
				panic(vm.NewGoError(err))
			}
			if len(results) == 0 {
				return goja.Undefined()
			}
			return vm.ToValue(scripting.NormalizeValue(results[0]))
		})
	}
}
