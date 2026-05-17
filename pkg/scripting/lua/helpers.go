/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\scripting\lua\helpers.go
 * @Description: Lua 内置函数：与模板函数同名同集合 + 签名/JSON 补充
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package lua

import (
	"fmt"
	"reflect"
	"strings"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/pkg/scripting"
	glua "github.com/yuin/gopher-lua"
)

// registerHelpers 注册脚本可用的全部内置函数
//
// 模板里的 {{randomInt}}、{{sha256}} 等函数在这里同名可用，
// 不做 snake_case 别名：脚本与模板保持一套命名，文档只需维护一份清单
func registerHelpers(L *glua.LState, log logger.ILogger) {
	registerTemplateFuncs(L)

	// 日志：脚本专用，模板没有
	logFn := L.NewFunction(func(L *glua.LState) int {
		parts := make([]string, 0, L.GetTop())
		for i := 1; i <= L.GetTop(); i++ {
			parts = append(parts, stringify(L.Get(i)))
		}
		msg := strings.Join(parts, " ")
		if log != nil {
			log.Infof("🪄 Lua 脚本: %s", msg)
		}
		L.Push(glua.LString(msg))
		return 1
	})
	L.SetGlobal("log", logFn)
	L.SetGlobal("print", logFn)

	// HMAC 签名：模板没有，脚本签名场景必需
	L.SetGlobal("hmacSHA256", L.NewFunction(func(L *glua.LState) int {
		L.Push(glua.LString(scripting.HMACSHA256(L.CheckString(1), L.CheckString(2))))
		return 1
	}))

	// JSON 取值：脚本读响应体用
	L.SetGlobal("jsonPath", L.NewFunction(func(L *glua.LState) int {
		value, err := scripting.JSONPath(L.CheckString(1), L.CheckString(2))
		if err != nil {
			L.RaiseError("jsonPath: 响应不是合法 JSON: %v", err)
			return 0
		}
		pushAny(L, value, 0)
		return 1
	}))

	// HTTP 调用：后台保活脚本用它主动换新（例如到期前重新登录拿令牌）
	//
	// 返回三个值：状态码、响应体、错误文本（成功时第三个为 nil）
	// 走 L.Context()，与本次钩子的超时/取消同一口径
	L.SetGlobal("http", L.NewFunction(func(L *glua.LState) int {
		method := L.OptString(1, "GET")
		url := L.CheckString(2)
		headers := headersArg(L, 3)
		body := L.OptString(4, "")

		status, respBody, err := scripting.ScriptHTTP(L.Context(), method, url, headers, body)
		L.Push(glua.LNumber(status))
		L.Push(glua.LString(respBody))
		if err != nil {
			L.Push(glua.LString(err.Error()))
		} else {
			L.Push(glua.LNil)
		}
		return 3
	}))
}

// headersArg 把 Lua 表参数转成请求头映射（缺失或非表视为没有头）
func headersArg(L *glua.LState, index int) map[string]string {
	tbl, ok := L.Get(index).(*glua.LTable)
	if !ok || tbl == nil {
		return nil
	}
	headers := make(map[string]string, tbl.Len())
	L.ForEach(tbl, func(k, v glua.LValue) {
		key, ok := k.(glua.LString)
		if !ok || string(key) == "" {
			return
		}
		headers[string(key)] = valueString(v)
	})
	if len(headers) == 0 {
		return nil
	}
	return headers
}

// registerTemplateFuncs 把模板函数逐个挂成 Lua 全局函数
func registerTemplateFuncs(L *glua.LState) {
	for _, fn := range scripting.TemplateFuncList() {
		fn := fn
		L.SetGlobal(fn.Name, L.NewFunction(func(L *glua.LState) int {
			args := make([]any, 0, fn.Arity())
			for i := 0; i < fn.Arity(); i++ {
				value, err := luaArg(L, i+1, fn.ParamType(i))
				if err != nil {
					L.ArgError(i+1, err.Error())
					return 0
				}
				args = append(args, value)
			}

			results, err := fn.Invoke(args)
			if err != nil {
				L.RaiseError("%s", err.Error())
				return 0
			}
			for _, result := range results {
				pushAny(L, result, 0)
			}
			return len(results)
		}))
	}
}

// luaArg 按目标参数类型把 Lua 值转成通用 Go 值
//
// 时间参数允许传字符串（now() 在 Lua 侧就是 RFC3339 字符串），
// 交给 TemplateFunc.Invoke 统一解析
func luaArg(L *glua.LState, index int, target reflect.Type) (any, error) {
	switch target.Kind() {
	case reflect.String:
		return L.CheckString(index), nil
	case reflect.Bool:
		return L.CheckBool(index), nil
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64,
		reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		return L.CheckInt(index), nil
	case reflect.Float32, reflect.Float64:
		return L.CheckNumber(index), nil
	case reflect.Struct:
		// 目前只有 time.Time：Lua 没有时间类型，统一用 RFC3339 字符串表达
		return L.CheckString(index), nil
	case reflect.Slice:
		table, ok := L.Get(index).(*glua.LTable)
		if !ok {
			return nil, fmt.Errorf("需要数组，实际 %s", L.Get(index).Type().String())
		}
		length := table.Len()
		items := make([]any, 0, length)
		for i := 1; i <= length; i++ {
			items = append(items, luaValueToGo(table.RawGetInt(i)))
		}
		return items, nil
	case reflect.Interface:
		return luaValueToGo(L.Get(index)), nil
	}
	return nil, fmt.Errorf("不支持的参数类型 %s", target)
}

// luaValueToGo 把 Lua 标量/数组转成通用 Go 值
func luaValueToGo(value glua.LValue) any {
	switch v := value.(type) {
	case glua.LString:
		return string(v)
	case glua.LNumber:
		return float64(v)
	case glua.LBool:
		return bool(v)
	case *glua.LTable:
		items := make([]any, 0, v.Len())
		v.ForEach(func(_, item glua.LValue) {
			items = append(items, luaValueToGo(item))
		})
		return items
	default:
		return value.String()
	}
}

// pushAny 把任意 Go 值压进 Lua 栈
func pushAny(L *glua.LState, value any, depth int) {
	// 防御脚本里嵌套过深的 map/slice：正常数据不会超过几层
	if depth > 8 {
		L.Push(glua.LString(fmt.Sprint(value)))
		return
	}
	switch v := value.(type) {
	case nil:
		L.Push(glua.LNil)
	case string:
		L.Push(glua.LString(v))
	case bool:
		L.Push(glua.LBool(v))
	case int:
		L.Push(glua.LNumber(v))
	case int64:
		L.Push(glua.LNumber(v))
	case uint64:
		L.Push(glua.LNumber(v))
	case float64:
		L.Push(glua.LNumber(v))
	case time.Time:
		L.Push(glua.LString(v.Format(time.RFC3339Nano)))
	case []string:
		table := L.NewTable()
		for i := range v {
			table.RawSetInt(i+1, glua.LString(v[i]))
		}
		L.Push(table)
	case []any:
		table := L.NewTable()
		for i := range v {
			pushAny(L, v[i], depth+1)
			table.RawSetInt(i+1, L.Get(-1))
			L.Pop(1)
		}
		L.Push(table)
	case map[string]any:
		table := L.NewTable()
		for key, item := range v {
			pushAny(L, item, depth+1)
			table.RawSetString(key, L.Get(-1))
			L.Pop(1)
		}
		L.Push(table)
	default:
		L.Push(glua.LString(stringifyValue(v)))
	}
}

// stringify 用于日志拼接
func stringify(value glua.LValue) string {
	if value == nil {
		return "nil"
	}
	return value.String()
}

// stringifyValue 兜底转字符串
func stringifyValue(value any) string {
	return fmt.Sprint(value)
}
