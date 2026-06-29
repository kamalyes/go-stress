/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 00:00:00
 * @FilePath: \go-stress\internal\config\custom_functions.go
 * @Description: 自定义模板函数：在配置里定义函数体，模板里像内置函数一样直接调用
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"bytes"
	"context"
	"fmt"
	"regexp"
	"sort"
	"strings"
	"sync/atomic"
	"text/template"
	"time"
)

// CustomFunctionConfig 自定义函数定义
//
// 例：
//
//	functions:
//	  sign:
//	    params: [secret, data]
//	    template: '{{hmacSHA256 .secret .data}}'
//	    description: 生成 HMAC-SHA256 签名
//	  requestId:
//	    template: '{{randomUUID}}'
//
// 模板里写 {{sign "k" "v"}} / {{requestId}} 即可使用；
// 函数体里可以调用内置函数、其他自定义函数，也可以用 {{.变量名}} 引用变量。
type CustomFunctionConfig struct {
	// Params 参数名列表，函数体里用 {{.参数名}} 引用；留空表示无参函数
	Params []string `json:"params,omitempty" yaml:"params,omitempty"`
	// Lang 语言：留空或 template 表示模板表达式；支持 js / lua / go / python / exec
	Lang string `json:"lang,omitempty" yaml:"lang,omitempty"`
	// Template 模板函数体（lang=template 时使用）
	Template string `json:"template,omitempty" yaml:"template,omitempty"`
	// Code 脚本函数体（lang=js/lua/go/python/exec 时使用），返回值写入 vars.__result
	Code string `json:"code,omitempty" yaml:"code,omitempty"`
	// Timeout 脚本超时，默认 1s
	Timeout string `json:"timeout,omitempty" yaml:"timeout,omitempty"`
	// Command exec 语言的自定义启动命令，如 ["python3", "runner.py"]；python 留空自动使用内置 runner
	Command []string `json:"command,omitempty" yaml:"command,omitempty"`
	// Description 用途说明，展示在函数助手里
	Description string `json:"description,omitempty" yaml:"description,omitempty"`

	// timeout 解析后的超时时间（不序列化）
	timeout time.Duration
}

// CustomFunctionDoc 自定义函数说明（供前端函数助手展示）
type CustomFunctionDoc struct {
	Name        string   `json:"name"`
	Params      []string `json:"params,omitempty"`
	Lang        string   `json:"lang,omitempty"`
	Template    string   `json:"template,omitempty"`
	Code        string   `json:"code,omitempty"`
	Description string   `json:"description,omitempty"`
}

// 自定义函数支持的语言
const (
	CustomFuncLangTemplate = "template"
	CustomFuncLangJS       = "js"
	CustomFuncLangLua      = "lua"
	CustomFuncLangGo       = "go"
	CustomFuncLangPython   = "python"
	CustomFuncLangExec     = "exec"
)

// ScriptFunctionRequest 脚本自定义函数一次调用的参数
type ScriptFunctionRequest struct {
	Lang    string
	Code    string
	Timeout time.Duration
	Command []string
	Vars    map[string]string
}

// ScriptFunctionResult 脚本自定义函数执行结果
type ScriptFunctionResult struct {
	Vars map[string]string
	Logs []string
}

// ScriptFunctionRunner 脚本函数执行器：由脚本子系统注册，避免 config 反向依赖 scripting
type ScriptFunctionRunner func(ctx context.Context, req ScriptFunctionRequest) (ScriptFunctionResult, error)

var scriptFunctionRunner atomic.Value

// RegisterScriptFunctionRunner 注册脚本自定义函数执行器
func RegisterScriptFunctionRunner(runner ScriptFunctionRunner) {
	if runner != nil {
		scriptFunctionRunner.Store(runner)
	}
}

func runScriptFunction(ctx context.Context, req ScriptFunctionRequest) (ScriptFunctionResult, error) {
	value := scriptFunctionRunner.Load()
	if value == nil {
		return ScriptFunctionResult{}, fmt.Errorf("脚本函数运行时未注册，请确认已导入 pkg/scripting/all")
	}
	return value.(ScriptFunctionRunner)(ctx, req)
}

// normalizeCustomFunctionLang 归一化语言名
func normalizeCustomFunctionLang(lang string) string {
	switch strings.ToLower(strings.TrimSpace(lang)) {
	case "", CustomFuncLangTemplate:
		return CustomFuncLangTemplate
	case "js", "javascript":
		return CustomFuncLangJS
	case "lua":
		return CustomFuncLangLua
	case "go", "golang":
		return CustomFuncLangGo
	case "py", "python", "python3":
		return CustomFuncLangPython
	case "exec":
		return CustomFuncLangExec
	default:
		return strings.ToLower(strings.TrimSpace(lang))
	}
}

var (
	customFuncNamePattern = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)
	// 模板上下文保留字段：参数不能与之同名，否则会覆盖系统值
	reservedContextNames = map[string]bool{
		"Env": true, "Variables": true, "Seq": true, "Time": true,
	}
)

// CustomFunctionDocs 返回当前解析器已注册的自定义函数（按名称排序）
func (v *VariableResolver) CustomFunctionDocs() []CustomFunctionDoc {
	if v == nil || len(v.customFunctions) == 0 {
		return nil
	}
	names := make([]string, 0, len(v.customFunctions))
	for name := range v.customFunctions {
		names = append(names, name)
	}
	sort.Strings(names)
	docs := make([]CustomFunctionDoc, 0, len(names))
	for _, name := range names {
		def := v.customFunctions[name]
		docs = append(docs, CustomFunctionDoc{
			Name:        name,
			Params:      append([]string(nil), def.Params...),
			Lang:        def.Lang,
			Template:    def.Template,
			Code:        def.Code,
			Description: def.Description,
		})
	}
	return docs
}

// SetFunctions 注册自定义函数
//
// 必须在 SetVariables 之前调用：变量值里也可以调用自定义函数。
// 校验失败不会修改解析器已有的函数表（避免加载失败后残留半套注册）。
func (v *VariableResolver) SetFunctions(functions map[string]CustomFunctionConfig) error {
	if len(functions) == 0 {
		return nil
	}
	if v == nil {
		return fmt.Errorf("变量解析器为空，无法注册自定义函数")
	}

	names := make([]string, 0, len(functions))
	for name := range functions {
		names = append(names, name)
	}
	sort.Strings(names)

	normalized := make(map[string]CustomFunctionConfig, len(functions))
	for _, name := range names {
		if !customFuncNamePattern.MatchString(name) {
			return fmt.Errorf("自定义函数名「%s」不合法：只能包含字母、数字、下划线，且不能以数字开头", name)
		}
		if _, exists := v.funcMap[name]; exists {
			return fmt.Errorf("自定义函数「%s」与内置函数重名，请换一个名字", name)
		}
		def := functions[name]
		def.Lang = normalizeCustomFunctionLang(def.Lang)
		switch def.Lang {
		case CustomFuncLangTemplate:
			if strings.TrimSpace(def.Template) == "" {
				return fmt.Errorf("自定义函数「%s」缺少 template（函数体）", name)
			}
		case CustomFuncLangJS, CustomFuncLangLua, CustomFuncLangGo, CustomFuncLangPython, CustomFuncLangExec:
			if strings.TrimSpace(def.Code) == "" {
				return fmt.Errorf("自定义函数「%s」缺少 code（脚本函数体）", name)
			}
			if def.Lang == CustomFuncLangExec && len(def.Command) == 0 {
				return fmt.Errorf("自定义函数「%s」使用 exec 语言时必须填写 command（启动命令）", name)
			}
			if strings.TrimSpace(def.Timeout) == "" {
				def.timeout = time.Second
			} else {
				parsed, err := time.ParseDuration(strings.TrimSpace(def.Timeout))
				if err != nil || parsed <= 0 {
					return fmt.Errorf("自定义函数「%s」的 timeout「%s」不合法，示例：500ms、2s", name, def.Timeout)
				}
				def.timeout = parsed
			}
		default:
			return fmt.Errorf("自定义函数「%s」的语言「%s」不支持，可选：template / js / lua / go / python / exec", name, def.Lang)
		}
		seenParams := make(map[string]bool, len(def.Params))
		params := make([]string, 0, len(def.Params))
		for _, raw := range def.Params {
			param := strings.TrimSpace(raw)
			if !customFuncNamePattern.MatchString(param) {
				return fmt.Errorf("自定义函数「%s」的参数名「%s」不合法：只能包含字母、数字、下划线，且不能以数字开头", name, raw)
			}
			if reservedContextNames[param] || param == "__result" {
				return fmt.Errorf("自定义函数「%s」的参数名「%s」是系统保留字段，请换一个名字", name, param)
			}
			if seenParams[param] {
				return fmt.Errorf("自定义函数「%s」的参数「%s」重复", name, param)
			}
			seenParams[param] = true
			params = append(params, param)
		}
		def.Params = params
		normalized[name] = def
	}

	// 循环依赖检查：仅模板函数之间可能出现 A 调 B、B 又调 A 的无限递归
	if cycle := detectCustomFunctionCycle(normalized); cycle != "" {
		return fmt.Errorf("自定义函数存在循环调用：%s", cycle)
	}

	// 先在副本上注册并解析函数体，全部成功后再替换，保证失败时不留半套注册
	nextFuncMap := make(template.FuncMap, len(v.funcMap)+len(normalized))
	for name, fn := range v.funcMap {
		nextFuncMap[name] = fn
	}
	for _, name := range names {
		def := normalized[name]
		fnName := name
		fnDef := def
		nextFuncMap[fnName] = func(args ...any) (string, error) {
			return v.callCustomFunction(fnName, fnDef, args)
		}
	}

	parsed := make(map[string]*template.Template, len(normalized))
	for _, name := range names {
		def := normalized[name]
		if def.Lang != CustomFuncLangTemplate {
			continue
		}
		tmpl, err := template.New("custom:" + name).Funcs(nextFuncMap).Parse(def.Template)
		if err != nil {
			return fmt.Errorf("自定义函数「%s」模板解析失败: %w", name, err)
		}
		parsed[name] = tmpl
	}

	v.funcMap = nextFuncMap
	v.customFunctions = normalized
	v.customTemplates = parsed
	return nil
}

// CallFunction 按名字调用已注册的自定义函数（供调试接口等使用）
func (v *VariableResolver) CallFunction(name string, args ...any) (string, error) {
	if v == nil {
		return "", fmt.Errorf("变量解析器为空")
	}
	def, ok := v.customFunctions[name]
	if !ok {
		return "", fmt.Errorf("自定义函数 %s 不存在", name)
	}
	return v.callCustomFunction(name, def, args)
}

func (v *VariableResolver) callCustomFunction(name string, def CustomFunctionConfig, args []any) (string, error) {
	if len(args) != len(def.Params) {
		return "", fmt.Errorf("自定义函数 %s 需要 %d 个参数，实际传入 %d 个", name, len(def.Params), len(args))
	}
	if def.Lang == CustomFuncLangTemplate {
		return v.renderCustomFunction(name, def, args)
	}
	return v.renderScriptFunction(name, def, args)
}

// renderScriptFunction 用脚本引擎执行自定义函数：参数放进 vars，返回值写入 vars.__result
func (v *VariableResolver) renderScriptFunction(name string, def CustomFunctionConfig, args []any) (string, error) {
	vars := make(map[string]string, len(def.Params)+len(v.variables)+2)
	for key, val := range v.variables {
		if key == "__result" || key == "Env" || key == "Variables" || key == "Seq" || key == "Time" {
			continue
		}
		vars[key] = fmt.Sprint(val)
	}
	for i, param := range def.Params {
		vars[param] = fmt.Sprint(args[i])
	}
	timeout := def.timeout
	if timeout <= 0 {
		timeout = time.Second
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	result, err := runScriptFunction(ctx, ScriptFunctionRequest{
		Lang:    def.Lang,
		Code:    def.Code,
		Timeout: timeout,
		Command: def.Command,
		Vars:    vars,
	})
	if err != nil {
		return "", fmt.Errorf("自定义函数 %s 执行失败: %w", name, err)
	}
	out, ok := result.Vars["__result"]
	if !ok {
		return "", fmt.Errorf("自定义函数 %s 没有设置返回值：请把结果写入 vars.__result（Go 用 c.Set(\"__result\", ...)）", name)
	}
	return out, nil
}

// renderCustomFunction 执行自定义函数体模板
func (v *VariableResolver) renderCustomFunction(name string, def CustomFunctionConfig, args []any) (string, error) {
	tmpl, ok := v.customTemplates[name]
	if !ok {
		return "", fmt.Errorf("自定义函数 %s 未注册", name)
	}

	ctxPtr := resolveContextPool.Get().(*map[string]any)
	ctx := *ctxPtr
	v.fillContext(ctx)
	for k, val := range v.variables {
		if k != "Env" && k != "Variables" && k != "Seq" && k != "Time" {
			ctx[k] = val
		}
	}
	for i, param := range def.Params {
		ctx[param] = args[i]
	}

	buf := resolveBufferPool.Get().(*bytes.Buffer)
	buf.Reset()
	execErr := tmpl.Execute(buf, ctx)
	out := buf.String()

	clear(ctx)
	resolveContextPool.Put(ctxPtr)
	if buf.Cap() <= maxPooledBufferBytes {
		buf.Reset()
		resolveBufferPool.Put(buf)
	}

	if execErr != nil {
		return "", fmt.Errorf("自定义函数 %s 执行失败: %w", name, execErr)
	}
	return out, nil
}

// detectCustomFunctionCycle 返回第一个循环依赖链路（无循环返回空串）
func detectCustomFunctionCycle(functions map[string]CustomFunctionConfig) string {
	names := make([]string, 0, len(functions))
	for name := range functions {
		names = append(names, name)
	}
	sort.Strings(names)

	// 依赖：仅模板函数可能互相调用；脚本函数在独立运行时里执行，不参与模板函数依赖
	deps := make(map[string][]string, len(functions))
	for _, name := range names {
		if functions[name].Lang != CustomFuncLangTemplate {
			continue
		}
		body := functions[name].Template
		for _, other := range names {
			if other == name || functions[other].Lang != CustomFuncLangTemplate {
				continue
			}
			pattern := regexp.MustCompile(`\b` + regexp.QuoteMeta(other) + `\b`)
			if pattern.MatchString(body) {
				deps[name] = append(deps[name], other)
			}
		}
	}

	const (
		unvisited = 0
		visiting  = 1
		visited   = 2
	)
	state := make(map[string]int, len(functions))
	stack := make([]string, 0, len(functions))
	var cycle string

	var visit func(name string) bool
	visit = func(name string) bool {
		state[name] = visiting
		stack = append(stack, name)
		for _, dep := range deps[name] {
			switch state[dep] {
			case visiting:
				cycle = formatCycle(stack, dep)
				return true
			case unvisited:
				if visit(dep) {
					return true
				}
			}
		}
		stack = stack[:len(stack)-1]
		state[name] = visited
		return false
	}

	for _, name := range names {
		if state[name] == unvisited && visit(name) {
			return cycle
		}
	}
	return ""
}

func formatCycle(stack []string, target string) string {
	start := 0
	for i, name := range stack {
		if name == target {
			start = i
			break
		}
	}
	path := append(append([]string(nil), stack[start:]...), target)
	return strings.Join(path, " → ")
}
