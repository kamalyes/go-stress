/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\scripting\lua\lua.go
 * @Description: Lua 脚本引擎（沙箱 + 超时 + 请求/响应上下文）
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package lua

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/pkg/scripting"
	glua "github.com/yuin/gopher-lua"
)

// Engine Lua 引擎
type Engine struct{}

// Name 引擎名
func (Engine) Name() string { return "lua" }

// Compile 编译 Lua 源码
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

// Hook 编译好的钩子
//
// 只保留 FunctionProto：编译时用的临时 LState 随即关闭，
// 各 Worker 用自己的 LState 通过 NewFunctionFromProto 实例化，
// 于是「编译一次、每个 Worker 各跑各的」两不误
type Hook struct {
	name   string
	source string
	proto  *glua.FunctionProto
}

// Source 源码
func (h *Hook) Source() string { return h.source }

// Name 编译时的作用域名，用于错误信息
func (h *Hook) Name() string { return h.name }

// Compile 编译一段 Lua 源码
//
// 在启动阶段调用：语法错误当场报出，而不是等压测跑起来后每条请求失败一次
func Compile(name, source string) (*Hook, error) {
	L := newSandboxState(nil)
	defer L.Close()

	fn, err := L.Load(strings.NewReader(source), name)
	if err != nil {
		return nil, fmt.Errorf("Lua 语法错误: %w", err)
	}
	return &Hook{name: name, source: source, proto: fn.Proto}, nil
}

// Session 单个 Worker 的 Lua 运行态
//
// gopher-lua 的 LState 不是并发安全的，因此每个 Worker 各持一份；
// 编译结果（Hook）则在全部 Worker 间共享
//
// 后台保活（Tick）与请求钩子共用这份 LState，由 callMu 串行化
type Session struct {
	callMu sync.Mutex

	state *glua.LState
	funcs map[*Hook]*glua.LFunction

	// statics 配置里的静态变量，作为 vars 的初始值（只读语义由写回规则保证）
	statics map[string]string
}

// NewSession 创建运行态
//
// statics 为配置级静态变量：脚本里直接 vars.xxx 就能读到，
// 不必让使用者在「哪些变量来自配置、哪些来自提取」之间做区分
func NewSession(opts scripting.SessionOptions) *Session {
	return &Session{
		state:   newSandboxState(opts.Logger),
		funcs:   make(map[*Hook]*glua.LFunction),
		statics: opts.Statics,
	}
}

// Close 释放运行态（nil 安全，重复调用无副作用）
func (s *Session) Close() {
	if s == nil || s.state == nil {
		return
	}
	s.callMu.Lock()
	defer s.callMu.Unlock()
	if s.state == nil {
		return
	}
	s.state.Close()
	s.state = nil
	s.funcs = nil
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

// Tick 执行一次后台保活脚本：不挂任何请求，req / resp 均为 nil
func (s *Session) Tick(ctx context.Context, program scripting.Program,
	timeout time.Duration, vars map[string]string) error {
	return s.call(ctx, program, timeout, vars, nil, nil, scripting.PhaseTick)
}

// call 把上下文挂到全局后执行脚本，并把结果回读
func (s *Session) call(ctx context.Context, program scripting.Program, timeout time.Duration,
	vars map[string]string, req *scripting.Request, resp *scripting.Response, phase scripting.Phase) error {
	hook, ok := program.(*Hook)
	if !ok || hook == nil {
		return fmt.Errorf("Lua 引擎收到无效的编译产物")
	}
	if s == nil || s.state == nil {
		return fmt.Errorf("Lua 运行态不可用")
	}

	s.callMu.Lock()
	defer s.callMu.Unlock()
	if s.state == nil {
		return fmt.Errorf("Lua 运行态不可用")
	}
	L := s.state

	// 每次调用都把上下文重新挂到全局：上一轮脚本留下的 req/vars 不能泄漏到这一轮
	L.SetGlobal("vars", tableFromVars(L, s.statics, vars))
	L.SetGlobal("phase", glua.LString(string(phase)))
	if req != nil {
		L.SetGlobal("req", requestTable(L, req))
	} else {
		L.SetGlobal("req", glua.LNil)
	}
	if resp != nil {
		L.SetGlobal("resp", responseTable(L, resp))
	} else {
		L.SetGlobal("resp", glua.LNil)
	}

	// 超时中断：脚本死循环时由 ctx 打断 VM，而不是把这个 Worker 永远卡在一条请求上
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	L.SetContext(ctx)
	defer L.RemoveContext()

	if err := L.CallByParam(glua.P{Fn: s.function(hook), NRet: 0, Protect: true}); err != nil {
		return fmt.Errorf("Lua 脚本 [%s] 执行失败: %w", hook.name, unwrapLuaError(err))
	}

	// 回读：脚本改过的 vars 与 req 才是这次请求实际要用的值
	varsTable, _ := L.GetGlobal("vars").(*glua.LTable)
	applyVarsTable(L, varsTable, vars, s.statics)
	if req != nil {
		reqTable, _ := L.GetGlobal("req").(*glua.LTable)
		readRequestTable(L, reqTable, req)
	}
	return nil
}

// function 取（或首次实例化）hook 对应的可调用函数
//
// Session 只在自己的 Worker 协程上使用，无需加锁
func (s *Session) function(hook *Hook) *glua.LFunction {
	if fn, ok := s.funcs[hook]; ok {
		return fn
	}
	fn := s.state.NewFunctionFromProto(hook.proto)
	s.funcs[hook] = fn
	return fn
}

// newSandboxState 创建受限的 Lua 状态
//
// 只开 base/table/string/math：能读文件、加载代码、访问系统时间的库一律不放，
// 压测脚本要的是算签名，不需要也不该碰宿主环境
func newSandboxState(log logger.ILogger) *glua.LState {
	L := glua.NewState(glua.Options{SkipOpenLibs: true})
	glua.OpenBase(L)
	glua.OpenTable(L)
	glua.OpenString(L)
	glua.OpenMath(L)

	// base 库自带若干「加载/执行外部代码」的入口，全部移除
	for _, name := range []string{
		"dofile", "loadfile", "load", "loadstring", "require",
		"module", "collectgarbage", "newproxy", "package",
	} {
		L.SetGlobal(name, glua.LNil)
	}
	registerHelpers(L, log)
	return L
}

func unwrapLuaError(err error) error {
	var apiErr *glua.ApiError
	if errors.As(err, &apiErr) {
		return errors.New(apiErr.Error())
	}
	return err
}

// tableFromVars 把变量表转成 Lua 表（静态变量在前，提取/CSV 变量覆盖同名项）
func tableFromVars(L *glua.LState, statics, vars map[string]string) *glua.LTable {
	tbl := L.NewTable()
	for k, v := range statics {
		tbl.RawSetString(k, glua.LString(v))
	}
	for k, v := range vars {
		tbl.RawSetString(k, glua.LString(v))
	}
	return tbl
}

// applyVarsTable 把脚本里的 vars 表同步回变量表
//
// 三类改动各有处理：
//   - 脚本删掉的键（值为 nil）从变量表移除
//   - 静态变量没改就跳过，避免每请求把一份配置拷进变量表
//   - 其余键按脚本里的值写回
func applyVarsTable(L *glua.LState, tbl *glua.LTable, vars, statics map[string]string) {
	if tbl == nil || vars == nil {
		return
	}
	for k := range vars {
		if tbl.RawGetString(k) == glua.LNil {
			delete(vars, k)
		}
	}
	L.ForEach(tbl, func(k, v glua.LValue) {
		key, ok := k.(glua.LString)
		if !ok {
			return
		}
		value := valueString(v)
		if seed, ok := statics[string(key)]; ok && seed == value {
			return
		}
		vars[string(key)] = value
	})
}

func requestTable(L *glua.LState, req *scripting.Request) *glua.LTable {
	tbl := L.NewTable()
	tbl.RawSetString("method", glua.LString(req.Method))
	tbl.RawSetString("url", glua.LString(req.URL))
	tbl.RawSetString("body", glua.LString(req.Body))
	tbl.RawSetString("headers", headersTable(L, req.Headers))
	return tbl
}

func responseTable(L *glua.LState, resp *scripting.Response) *glua.LTable {
	tbl := L.NewTable()
	tbl.RawSetString("status", glua.LNumber(resp.StatusCode))
	tbl.RawSetString("body", glua.LString(resp.Body))
	tbl.RawSetString("headers", headersTable(L, resp.Headers))
	tbl.RawSetString("duration_ms", glua.LNumber(float64(resp.Duration)/float64(time.Millisecond)))
	return tbl
}

func headersTable(L *glua.LState, headers map[string]string) *glua.LTable {
	tbl := L.NewTable()
	for k, v := range headers {
		tbl.RawSetString(k, glua.LString(v))
	}
	return tbl
}

// readRequestTable 把脚本改写后的 req 读回 Go 结构
func readRequestTable(L *glua.LState, tbl *glua.LTable, req *scripting.Request) {
	if tbl == nil {
		return
	}
	if v, ok := tbl.RawGetString("method").(glua.LString); ok {
		req.Method = string(v)
	}
	if v, ok := tbl.RawGetString("url").(glua.LString); ok {
		req.URL = string(v)
	}
	if v, ok := tbl.RawGetString("body").(glua.LString); ok {
		req.Body = string(v)
	}
	if headers, ok := tbl.RawGetString("headers").(*glua.LTable); ok {
		if req.Headers == nil {
			req.Headers = make(map[string]string, headers.Len())
		}
		clear(req.Headers)
		L.ForEach(headers, func(k, v glua.LValue) {
			key, ok := k.(glua.LString)
			if !ok {
				return
			}
			req.Headers[string(key)] = valueString(v)
		})
	}
}

// valueString 把 Lua 值转成变量表里的字符串
func valueString(v glua.LValue) string {
	switch val := v.(type) {
	case glua.LString:
		return string(val)
	case glua.LNumber:
		return strconv.FormatFloat(float64(val), 'f', -1, 64)
	case glua.LBool:
		return strconv.FormatBool(bool(val))
	default:
		return v.String()
	}
}
