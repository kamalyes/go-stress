/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\scripting\js\js.go
 * @Description: JS 脚本引擎（goja 沙箱 + 超时 + 请求/响应上下文）
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package js

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"time"

	"github.com/dop251/goja"
	"github.com/kamalyes/go-stress/pkg/scripting"
)

// Engine JS 引擎
type Engine struct{}

// Name 引擎名
func (Engine) Name() string { return "js" }

// Compile 编译 JS 源码
func (Engine) Compile(scope, source string) (scripting.Program, error) {
	return Compile(scope, source)
}

// NewSession 创建 Worker 运行态
func (Engine) NewSession(opts scripting.SessionOptions) scripting.Session {
	return NewSession(opts)
}

func init() {
	scripting.Register(Engine{})
}

// Hook 编译好的 JS 钩子
//
// goja.Program 是不可变的字节码，可以在多个 Runtime 间共享执行，
// 因此「编译一次、每个 Worker 各跑各的」无需额外缓存
type Hook struct {
	name    string
	source  string
	program *goja.Program
}

// Source 源码
func (h *Hook) Source() string { return h.source }

// Name 编译时的作用域名，用于错误信息
func (h *Hook) Name() string { return h.name }

// Compile 编译一段 JS 源码
//
// 在启动阶段调用：语法错误当场报出，而不是等压测跑起来后每条请求失败一次
//
// 源码会包一层立即执行函数：goja 的顶层 let/const 落在 Runtime 的全局词法环境，
// 同一份脚本在同一个 Worker 上第二次执行会报「already declared」；
// 包一层后每次调用都有新的函数作用域，脚本里写 let/const 也能重复执行
func Compile(name, source string) (*Hook, error) {
	wrapped := "(function(){" + source + "\n})()"
	program, err := goja.Compile(name, wrapped, false)
	if err != nil {
		return nil, fmt.Errorf("JS 语法错误: %w", err)
	}
	return &Hook{name: name, source: source, program: program}, nil
}

// Session 单个 Worker 的 JS 运行态
//
// goja.Runtime 不是并发安全的，因此每个 Worker 各持一份；
// 编译产物（Hook）则在全部 Worker 间共享
//
// 后台保活（Tick）与请求钩子共用这份 Runtime，由 callMu 串行化
type Session struct {
	callMu sync.Mutex

	vm *goja.Runtime

	// statics 配置里的静态变量，作为 vars 的初始值（只读语义由写回规则保证）
	statics map[string]string

	// ctx 本次执行的上下文，供脚本里的 http() 沿用同一份超时/取消
	ctx context.Context
}

// NewSession 创建运行态
func NewSession(opts scripting.SessionOptions) *Session {
	vm := goja.New()
	registerHelpers(vm, opts.Logger)
	s := &Session{vm: vm, statics: opts.Statics}
	// http 与 Session 绑定而不是与 Runtime 绑定：它要拿到本次钩子的 ctx
	_ = vm.Set("http", s.http)
	return s
}

// Close 释放运行态（nil 安全，重复调用无副作用）
func (s *Session) Close() {
	if s == nil {
		return
	}
	s.callMu.Lock()
	defer s.callMu.Unlock()
	s.vm = nil
}

// Run 执行一次钩子：resp 为 nil 表示请求阶段
func (s *Session) Run(ctx context.Context, program scripting.Program,
	timeout time.Duration, vars map[string]string, req *scripting.Request, resp *scripting.Response) error {
	phase := scripting.PhaseRequest
	if resp != nil {
		phase = scripting.PhaseResponse
	}
	return s.call(ctx, program, timeout, vars, req, resp, phase)
}

// Tick 执行一次后台保活脚本：不挂任何请求，req / resp 均为 null
func (s *Session) Tick(ctx context.Context, program scripting.Program,
	timeout time.Duration, vars map[string]string) error {
	return s.call(ctx, program, timeout, vars, nil, nil, scripting.PhaseTick)
}

// call 把上下文挂到全局后执行脚本，并把结果回读
func (s *Session) call(ctx context.Context, program scripting.Program, timeout time.Duration,
	vars map[string]string, req *scripting.Request, resp *scripting.Response, phase scripting.Phase) error {
	hook, ok := program.(*Hook)
	if !ok || hook == nil {
		return fmt.Errorf("JS 引擎收到无效的编译产物")
	}
	if s == nil || s.vm == nil {
		return fmt.Errorf("JS 运行态不可用")
	}
	if ctx == nil {
		ctx = context.Background()
	}

	s.callMu.Lock()
	defer s.callMu.Unlock()
	if s.vm == nil {
		return fmt.Errorf("JS 运行态不可用")
	}
	rt := s.vm
	// 超时同时约束脚本与它发起的 HTTP 调用：
	// goja 的中断只在指令边界生效，脚本卡在一个阻塞的 Go 函数里时
	// 只有 ctx 能把它拉回来
	callCtx := ctx
	if timeout > 0 {
		var cancel context.CancelFunc
		callCtx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	s.ctx = callCtx
	defer func() { s.ctx = nil }()

	// 上一轮的中断标记若残留，这一轮会在第一条指令就被打断，执行前先清干净
	rt.ClearInterrupt()

	// 每次调用都把上下文重新挂到全局：上一轮脚本留下的 req/vars 不能泄漏到这一轮
	_ = rt.Set("vars", s.varsObject(vars))
	_ = rt.Set("phase", string(phase))
	if req != nil {
		_ = rt.Set("req", requestObject(rt, req))
	} else {
		_ = rt.Set("req", goja.Null())
	}
	if resp != nil {
		_ = rt.Set("resp", responseObject(rt, resp))
	} else {
		_ = rt.Set("resp", goja.Null())
	}

	stop := s.watchInterrupt(ctx, timeout)
	defer stop()

	// 执行脚本本身：源码在编译期已包成 IIFE，每次调用都有独立作用域
	if _, err := rt.RunProgram(hook.program); err != nil {
		return fmt.Errorf("JS 脚本 [%s] 执行失败: %w", hook.name, unwrapJSError(err))
	}

	// 脚本可能「正常」结束，但它依赖的阻塞调用（如 http()）已经被超时掐断：
	// goja 的中断只在指令边界生效，脚本阻塞在 Go 函数里时来不及打断，
	// 等它返回后必须按调用上下文的终态补一个错误，否则一次被掐断的钩子
	// 会被上层当成成功
	if err := callCtx.Err(); err != nil {
		if errors.Is(err, context.DeadlineExceeded) {
			return fmt.Errorf("JS 脚本 [%s] 执行失败: 脚本执行超时", hook.name)
		}
		return fmt.Errorf("JS 脚本 [%s] 执行失败: 脚本执行被取消", hook.name)
	}

	// 回读：脚本改过的 vars 与 req 才是这次请求实际要用的值
	if obj, ok := rt.Get("vars").(*goja.Object); ok {
		applyVarsObject(obj, vars, s.statics)
	}
	if req != nil {
		if obj, ok := rt.Get("req").(*goja.Object); ok {
			readRequestObject(obj, req)
		}
	}
	return nil
}

// http 脚本发起的 HTTP 调用：http(method, url, headers, body)
//
// 返回对象 {status, body, error}：error 为空串表示请求成功，
// 4xx/5xx 不算 error —— 脚本要根据状态码自己判断
func (s *Session) http(call goja.FunctionCall) goja.Value {
	vm := s.vm
	if vm == nil {
		return goja.Null()
	}
	method := call.Argument(0).String()
	url := call.Argument(1).String()
	headers := map[string]string{}
	if obj, ok := call.Argument(2).(*goja.Object); ok {
		for _, name := range obj.Keys() {
			if value, ok := valueString(obj.Get(name)); ok {
				headers[name] = value
			}
		}
	}
	body := ""
	if arg := call.Argument(3); !goja.IsUndefined(arg) && !goja.IsNull(arg) {
		body = arg.String()
	}

	status, respBody, err := scripting.ScriptHTTP(s.ctx, method, url, headers, body)
	result := vm.NewObject()
	_ = result.Set("status", status)
	_ = result.Set("body", respBody)
	message := ""
	if err != nil {
		message = err.Error()
	}
	_ = result.Set("error", message)
	return result
}

// watchInterrupt 装上超时与取消中断，返回的函数负责收尾
//
// 脚本死循环时由定时器/ctx 打断 VM，而不是把这个 Worker 永远卡在一条请求上
//
// 这里监听的是调用方传入的 ctx，而不是 call() 内部那个带 deadline 的 callCtx：
// 两者盯同一个 deadline 时，ctx.Done 与定时器谁先被调度是不确定的，
// 同一个超时有时报「被取消」、有时报「超时」，日志与测试都不稳定；
// 本次超时只由定时器负责，外部 ctx 只表达「上游取消」
func (s *Session) watchInterrupt(ctx context.Context, timeout time.Duration) func() {
	rt := s.vm

	var timer *time.Timer
	if timeout > 0 {
		timer = time.AfterFunc(timeout, func() {
			rt.Interrupt("脚本执行超时")
		})
	}

	done := make(chan struct{})
	exited := make(chan struct{})
	go func() {
		defer close(exited)
		select {
		case <-ctx.Done():
			rt.Interrupt("脚本执行被取消")
		case <-done:
		}
	}()

	return func() {
		if timer != nil {
			timer.Stop()
		}
		// 先等监听协程退出，再清标记：否则它可能在 ClearInterrupt 之后才落下中断
		close(done)
		<-exited
		rt.ClearInterrupt()
	}
}

// unwrapJSError 把 goja 的中断错误还原成一句可读原因
func unwrapJSError(err error) error {
	var interrupted *goja.InterruptedError
	if errors.As(err, &interrupted) {
		if reason := interrupted.Value(); reason != nil {
			return fmt.Errorf("%v", reason)
		}
	}
	return err
}

// varsObject 构造脚本里的 vars 对象（静态变量在前，提取/CSV 变量覆盖同名项）
func (s *Session) varsObject(vars map[string]string) *goja.Object {
	obj := s.vm.NewObject()
	for k, v := range s.statics {
		_ = obj.Set(k, v)
	}
	for k, v := range vars {
		_ = obj.Set(k, v)
	}
	return obj
}

// applyVarsObject 把脚本里的 vars 对象同步回变量表
//
// 三类改动各有处理：
//   - 脚本删掉的键（delete 或置 undefined/null）从变量表移除
//   - 静态变量没改就跳过，避免每请求把一份配置拷进变量表
//   - 其余键按脚本里的值写回
func applyVarsObject(obj *goja.Object, vars, statics map[string]string) {
	if obj == nil || vars == nil {
		return
	}
	for k := range vars {
		if _, ok := valueString(obj.Get(k)); !ok {
			delete(vars, k)
		}
	}
	for _, k := range obj.Keys() {
		value, ok := valueString(obj.Get(k))
		if !ok {
			continue
		}
		if seed, exists := statics[k]; exists && seed == value {
			continue
		}
		vars[k] = value
	}
}

func requestObject(rt *goja.Runtime, req *scripting.Request) *goja.Object {
	obj := rt.NewObject()
	_ = obj.Set("method", req.Method)
	_ = obj.Set("url", req.URL)
	_ = obj.Set("body", req.Body)
	_ = obj.Set("headers", headersObject(rt, req.Headers))
	return obj
}

func responseObject(rt *goja.Runtime, resp *scripting.Response) *goja.Object {
	obj := rt.NewObject()
	_ = obj.Set("status", resp.StatusCode)
	_ = obj.Set("body", resp.Body)
	_ = obj.Set("headers", headersObject(rt, resp.Headers))
	_ = obj.Set("duration_ms", float64(resp.Duration)/float64(time.Millisecond))
	return obj
}

func headersObject(rt *goja.Runtime, headers map[string]string) *goja.Object {
	obj := rt.NewObject()
	for k, v := range headers {
		_ = obj.Set(k, v)
	}
	return obj
}

// readRequestObject 把脚本改写后的 req 读回 Go 结构
func readRequestObject(obj *goja.Object, req *scripting.Request) {
	if obj == nil {
		return
	}
	if value, ok := valueString(obj.Get("method")); ok {
		req.Method = value
	}
	if value, ok := valueString(obj.Get("url")); ok {
		req.URL = value
	}
	if value, ok := valueString(obj.Get("body")); ok {
		req.Body = value
	}
	// 脚本可能整体替换了 headers 对象，按脚本里的内容重建一份
	if headers, ok := obj.Get("headers").(*goja.Object); ok {
		patched := make(map[string]string, len(headers.Keys()))
		for _, k := range headers.Keys() {
			if value, ok := valueString(headers.Get(k)); ok {
				patched[k] = value
			}
		}
		req.Headers = patched
	}
}

// valueString 把 JS 值转成变量表/请求头里的字符串
//
// undefined 与 null 视为「没有值」：脚本里 delete vars.x 与 vars.x = undefined 等价
func valueString(v goja.Value) (string, bool) {
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return "", false
	}
	switch val := v.Export().(type) {
	case string:
		return val, true
	case bool:
		return strconv.FormatBool(val), true
	case int64:
		return strconv.FormatInt(val, 10), true
	case float64:
		return strconv.FormatFloat(val, 'f', -1, 64), true
	default:
		return v.String(), true
	}
}
