/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\scripting\template.go
 * @Description: 模板函数桥：脚本与 {{函数}} 共用同一套内置函数
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package scripting

import (
	"fmt"
	"reflect"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/kamalyes/go-stress/internal/config"
)

// 反射里反复用到的类型
var (
	timeType        = reflect.TypeOf(time.Time{})
	stringSliceType = reflect.TypeOf([]string(nil))
	anyType         = reflect.TypeOf((*any)(nil)).Elem()
)

// TemplateFunc 一个可被脚本调用的模板函数
//
// 参数与返回值走反射转换：各引擎只负责把本语言的值变成通用 Go 值，
// 再由这里按目标类型转换，因此「模板能用什么，脚本就能用什么」
type TemplateFunc struct {
	Name string
	fn   reflect.Value
}

// Value 返回底层函数值（Go 引擎导出符号时使用）
func (f TemplateFunc) Value() any { return f.fn.Interface() }

// Arity 参数个数
func (f TemplateFunc) Arity() int { return f.fn.Type().NumIn() }

// ParamType 第 i 个参数的类型
func (f TemplateFunc) ParamType(i int) reflect.Type { return f.fn.Type().In(i) }

// Invoke 用通用 Go 值调用，返回去掉 error 之后的返回值
func (f TemplateFunc) Invoke(args []any) ([]any, error) {
	t := f.fn.Type()
	if len(args) != t.NumIn() {
		return nil, fmt.Errorf("%s 需要 %d 个参数，实际 %d 个", f.Name, t.NumIn(), len(args))
	}

	in := make([]reflect.Value, len(args))
	for i, arg := range args {
		value, err := convertArg(arg, t.In(i))
		if err != nil {
			return nil, fmt.Errorf("%s 第 %d 个参数: %w", f.Name, i+1, err)
		}
		in[i] = value
	}

	out := f.fn.Call(in)
	results := make([]any, 0, len(out))
	for _, value := range out {
		if value.Type().Implements(reflect.TypeOf((*error)(nil)).Elem()) {
			if !value.IsNil() {
				return nil, value.Interface().(error)
			}
			continue
		}
		results = append(results, value.Interface())
	}
	return results, nil
}

var (
	templateFuncsOnce sync.Once
	templateFuncs     []TemplateFunc
)

// TemplateFuncList 返回脚本可用的模板函数（按名排序）
//
// 直接复用 config 里 {{函数}} 的注册表，不维护第二份实现：
// 以后模板新增函数，四个脚本引擎自动获得同名能力
// `var` 除外——脚本直接读写 vars 表，模板的变量引用在脚本里没有意义
func TemplateFuncList() []TemplateFunc {
	templateFuncsOnce.Do(func() {
		resolver := config.NewVariableResolver()
		funcMap := resolver.FuncMap()
		names := make([]string, 0, len(funcMap))
		for name := range funcMap {
			if name == "var" {
				continue
			}
			names = append(names, name)
		}
		sort.Strings(names)

		templateFuncs = make([]TemplateFunc, 0, len(names))
		for _, name := range names {
			fn := reflect.ValueOf(funcMap[name])
			if fn.Kind() != reflect.Func {
				continue
			}
			templateFuncs = append(templateFuncs, TemplateFunc{Name: name, fn: fn})
		}
	})
	out := make([]TemplateFunc, len(templateFuncs))
	copy(out, templateFuncs)
	return out
}

// TemplateFuncNames 返回模板函数名（排序后），供文档与报错提示使用
func TemplateFuncNames() []string {
	list := TemplateFuncList()
	names := make([]string, 0, len(list))
	for _, fn := range list {
		names = append(names, fn.Name)
	}
	return names
}

// NormalizeValue 把返回值整理成脚本语言友好的形态
//
// time.Time 给 RFC3339 字符串：Lua/JS 里没有时间类型，
// 而 dateFormat 接受字符串并自行解析，`dateFormat(now(), "2006-01-02")` 能直接用
func NormalizeValue(value any) any {
	switch v := value.(type) {
	case time.Time:
		return v.Format(time.RFC3339Nano)
	case uint64:
		return int64(v)
	case []string:
		out := make([]any, len(v))
		for i := range v {
			out[i] = v[i]
		}
		return out
	default:
		return v
	}
}

// convertArg 把通用 Go 值转换成目标参数类型
func convertArg(arg any, target reflect.Type) (reflect.Value, error) {
	if target == anyType {
		if arg == nil {
			return reflect.Zero(target), nil
		}
		return reflect.ValueOf(arg), nil
	}

	switch target.Kind() {
	case reflect.String:
		value, ok := arg.(string)
		if !ok {
			return reflect.Value{}, fmt.Errorf("需要字符串，实际 %T", arg)
		}
		return reflect.ValueOf(value).Convert(target), nil

	case reflect.Bool:
		value, ok := arg.(bool)
		if !ok {
			return reflect.Value{}, fmt.Errorf("需要布尔值，实际 %T", arg)
		}
		return reflect.ValueOf(value).Convert(target), nil

	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return convertIntArg(arg, target)

	case reflect.Uint, reflect.Uint8, reflect.Uint16, reflect.Uint32, reflect.Uint64:
		value, err := convertIntArg(arg, reflect.TypeOf(int64(0)))
		if err != nil {
			return reflect.Value{}, err
		}
		if value.Int() < 0 {
			return reflect.Value{}, fmt.Errorf("需要非负整数，实际 %d", value.Int())
		}
		return reflect.ValueOf(uint64(value.Int())).Convert(target), nil

	case reflect.Float32, reflect.Float64:
		switch value := arg.(type) {
		case float64:
			return reflect.ValueOf(value).Convert(target), nil
		case float32:
			return reflect.ValueOf(float64(value)).Convert(target), nil
		case int:
			return reflect.ValueOf(float64(value)).Convert(target), nil
		case int64:
			return reflect.ValueOf(float64(value)).Convert(target), nil
		case uint64:
			return reflect.ValueOf(float64(value)).Convert(target), nil
		}
		return reflect.Value{}, fmt.Errorf("需要数字，实际 %T", arg)

	case reflect.Slice:
		if target == stringSliceType {
			items, err := toStringSlice(arg)
			if err != nil {
				return reflect.Value{}, err
			}
			return reflect.ValueOf(items), nil
		}

	case reflect.Struct:
		if target == timeType {
			return convertTimeArg(arg)
		}
	}

	value := reflect.ValueOf(arg)
	if value.IsValid() && value.Type().AssignableTo(target) {
		return value, nil
	}
	return reflect.Value{}, fmt.Errorf("不支持的类型 %T", arg)
}

// convertIntArg 整数参数：接受 int/int64/uint64/整数值的 float64
func convertIntArg(arg any, target reflect.Type) (reflect.Value, error) {
	switch value := arg.(type) {
	case int:
		return reflect.ValueOf(int64(value)).Convert(target), nil
	case int64:
		return reflect.ValueOf(value).Convert(target), nil
	case uint64:
		if value > uint64(^uint(0)>>1) {
			return reflect.Value{}, fmt.Errorf("整数溢出: %d", value)
		}
		return reflect.ValueOf(int64(value)).Convert(target), nil
	case float64:
		if value != float64(int64(value)) {
			return reflect.Value{}, fmt.Errorf("需要整数，实际 %v", value)
		}
		return reflect.ValueOf(int64(value)).Convert(target), nil
	}
	return reflect.Value{}, fmt.Errorf("需要整数，实际 %T", arg)
}

// toStringSlice 把脚本数组转成 []string
func toStringSlice(arg any) ([]string, error) {
	switch items := arg.(type) {
	case []string:
		return items, nil
	case []any:
		out := make([]string, len(items))
		for i := range items {
			value, ok := items[i].(string)
			if !ok {
				return nil, fmt.Errorf("数组第 %d 项需要字符串，实际 %T", i+1, items[i])
			}
			out[i] = value
		}
		return out, nil
	}
	return nil, fmt.Errorf("需要字符串数组，实际 %T", arg)
}

// convertTimeArg 时间参数：接受 time.Time，或 now() 返回的 RFC3339 字符串
func convertTimeArg(arg any) (reflect.Value, error) {
	switch value := arg.(type) {
	case time.Time:
		return reflect.ValueOf(value), nil
	case string:
		for _, layout := range []string{time.RFC3339Nano, time.RFC3339, "2006-01-02 15:04:05"} {
			parsed, err := time.Parse(layout, value)
			if err == nil {
				return reflect.ValueOf(parsed), nil
			}
		}
		return reflect.Value{}, fmt.Errorf("时间格式不正确（需要 RFC3339）: %q", value)
	}
	return reflect.Value{}, fmt.Errorf("需要时间或 RFC3339 字符串，实际 %T", arg)
}

// FormatTemplateValue 把任意返回值转成可读文本
//
// 用于错误信息与日志，不参与语义计算
func FormatTemplateValue(value any) string {
	switch v := value.(type) {
	case nil:
		return ""
	case string:
		return v
	case bool:
		return strconv.FormatBool(v)
	case float64:
		return strconv.FormatFloat(v, 'f', -1, 64)
	case int64:
		return strconv.FormatInt(v, 10)
	default:
		return fmt.Sprint(v)
	}
}
