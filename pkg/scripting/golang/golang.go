/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\scripting\golang\golang.go
 * @Description: Go 脚本引擎（yaegi 解释执行 + 请求/响应钩子）
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */

// Package golang 提供基于 yaegi 的解释型 Go 脚本引擎
//
// # 脚本形态
//
// 用户脚本是一个完整的 Go 文件，package 名任意（示例用 script），
// 按需实现下面两个导出函数：
//
//	func Request(c *rt.GoContext) error
//	func Response(c *rt.GoContext) error
//	func Tick(c *rt.GoContext) error
//
// 其中 rt 是 "github.com/kamalyes/go-stress/pkg/scripting" 的别名，例如：
//
//	package script
//
//	import (
//		"fmt"
//		"strings"
//
//		rt "github.com/kamalyes/go-stress/pkg/scripting"
//	)
//
//	func Request(c *rt.GoContext) error {
//		c.SetHeader("X-Sign", rt.MD5(c.Req.Body))
//		c.Set("path", strings.ToUpper(c.Req.URL))
//		return nil
//	}
//
//	func Response(c *rt.GoContext) error {
//		c.Set("code", fmt.Sprint(c.Resp.StatusCode))
//		return nil
//	}
//
// 请求阶段调用 Request，响应阶段调用 Response；没有实现的函数表示该阶段不执行
//
// Tick 是后台保活入口：由独立的后台协程按 script.tick 间隔调用，
// 不属于任何一条请求，典型用途是令牌快到期时主动换新
//
// # 能力边界
//
// 脚本只能 import 白名单内的标准库（见 symbols.go）与宿主注入的 scripting 包，
// os/exec、net、io 这类能碰到宿主环境的能力一概不给：压测脚本要的是算签名，
// 不该有读写文件或起进程的可能
//
// # 中断
//
// yaegi 无法从外部打断解释执行，因此求值前会做两件事：
//
//  1. 拒绝阻塞原语：time.Sleep、time.After/Tick、通道收发、select、go 语句
//     一律在启动阶段报错，脚本不可能卡在等待上
//  2. 向每个函数入口与循环体注入 rt.CheckAbort("<实例 key>")
//
// 超时或取消时引擎只置位中断信号，脚本在下一次检查点调用 runtime.Goexit 退出，
// recover() 拦不住这个退出，失控协程一定会被回收
package golang

import (
	"context"
	"errors"
	"fmt"
	"go/parser"
	"go/token"
	"reflect"
	"sync"
	"sync/atomic"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/pkg/scripting"
	"github.com/traefik/yaegi/interp"
)

// engineName 对外引擎名，对应配置里的 script.engine
const engineName = "go"

// sessionSeq Session 自增编号，用来给中断信号生成互不相同的 key
var sessionSeq atomic.Uint64

// errScriptAborted 脚本被中断检查点终止
var errScriptAborted = errors.New("脚本执行已被中断")

// Engine Go 引擎
type Engine struct{}

// Name 引擎名
func (Engine) Name() string { return engineName }

// Compile 编译 Go 源码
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

// Script 编译产物
//
// 这里只做语法与包级校验，不建解释器：解释器与 Session 绑定，
// 而 -c 较大时每个 Worker 一份解释器的初始化成本不低，
// 留到该 Worker 首次执行脚本时再付这笔钱
type Script struct {
	name   string
	source string
	// pkg 源文件里的 package 名，yaegi 求值后按它取导出符号
	pkg string
}

// Source 源码
func (s *Script) Source() string { return s.source }

// Name 编译时的作用域名，用于错误信息
func (s *Script) Name() string { return s.name }

// Compile 语法与包级校验
//
// 启动阶段调用：语法错误当场报出，而不是等压测跑起来后每条请求失败一次；
// 这里顺带跑一遍检查点注入，注入不了（例如用 _ 导入了 scripting 包）
// 同样在启动时报错，而不是等第一个请求
func Compile(name, source string) (*Script, error) {
	fset := token.NewFileSet()
	file, err := parser.ParseFile(fset, name, source, parser.AllErrors)
	if err != nil {
		return nil, fmt.Errorf("Go 脚本 [%s] 语法错误: %w", name, err)
	}
	if file.Name == nil || file.Name.Name == "" {
		return nil, fmt.Errorf("Go 脚本 [%s] 缺少 package 子句", name)
	}
	// 用占位 key 预演一次注入：Session 执行时会换成自己的实例 key
	if _, err := instrument(name, source, "compile-check"); err != nil {
		return nil, fmt.Errorf("Go 脚本 [%s] 不满足可中断约束: %w", name, err)
	}
	return &Script{name: name, source: source, pkg: file.Name.Name}, nil
}

// hooks 一份编译产物在本 Session 内的可调用钩子
//
// 字段为 nil 表示脚本没有实现该阶段的函数，执行时直接跳过
type hooks struct {
	request  func(*scripting.GoContext) error
	response func(*scripting.GoContext) error
	// tick 后台保活入口：func Tick(c *rt.GoContext) error
	tick func(*scripting.GoContext) error
}

// scriptRuntime 一个脚本在本 Session 内的解释器与钩子
//
// 解释器按脚本各持一份：不同脚本的 package 声明与 import 名会在同一个
// 解释器里互相冲突（yaegi 报 "redeclared in this block"），一个 Worker
// 又可能同时挂多个 Go 脚本（全局 + API 级），因此不能共用
type scriptRuntime struct {
	interp *interp.Interpreter
	hooks  *hooks
	// abortKey 中断信号名：超时后引擎置位信号，脚本在下一个检查点退出
	abortKey string
}

// Session 单个 Worker 的 Go 脚本运行态
//
// 一个 Worker 在同一时刻只跑一条请求，解释器也不是并发安全的，
// 因此每个 Worker 各持一份；编译产物（Script）在全部 Worker 间共享
//
// 例外是后台保活：Tick 由后台协程调用，与请求钩子共用这台解释器，
// 因此 callMu 把两者串起来
type Session struct {
	logger logger.ILogger

	// callMu 串行化 Run / Tick / Close
	callMu sync.Mutex

	// id 本 Session 的编号，用于给中断信号生成唯一 key
	id uint64
	// runtimeSeq 本 Session 内解释器重建次数
	//
	// 超时后同名脚本会重建解释器并重新注册信号，key 必须带上序号：
	// 否则旧协程退出时会把新解释器的信号一并注销
	runtimeSeq uint64

	// statics 配置级静态变量，与其它引擎共用同一份构造参数；
	// Go 脚本直接读写 vars 表，本轮不需要额外注入，字段保留以对齐 SessionOptions 契约
	statics map[string]string

	// runtimes 求值成功的脚本运行态：懒创建，避免每请求重新解释源码
	runtimes map[*Script]*scriptRuntime
	// failures 求值失败的错误缓存，同一份源码不必每个请求重试一遍
	failures map[*Script]error
}

// NewSession 创建运行态
func NewSession(opts scripting.SessionOptions) *Session {
	return &Session{
		logger:   opts.Logger,
		id:       sessionSeq.Add(1),
		statics:  opts.Statics,
		runtimes: make(map[*Script]*scriptRuntime, 1),
		failures: make(map[*Script]error, 1),
	}
}

// Close 释放运行态（nil 安全，重复调用无副作用）
func (s *Session) Close() {
	if s == nil {
		return
	}
	s.callMu.Lock()
	defer s.callMu.Unlock()
	for _, rt := range s.runtimes {
		scripting.UnregisterAbortSignal(rt.abortKey)
	}
	s.runtimes = nil
	s.failures = nil
}

// abortKey 生成该脚本在本 Session 内的中断信号名
func (s *Session) abortKey(prog *Script) string {
	s.runtimeSeq++
	return fmt.Sprintf("%s#%d#%d", prog.name, s.id, s.runtimeSeq)
}

// Run 执行一次钩子：resp 为 nil 表示请求阶段
func (s *Session) Run(ctx context.Context, program scripting.Program, timeout time.Duration,
	vars map[string]string, req *scripting.Request, resp *scripting.Response) error {
	prog, ok := program.(*Script)
	if !ok || prog == nil {
		return fmt.Errorf("Go 引擎收到无效的编译产物")
	}
	if s == nil {
		return fmt.Errorf("Go 运行态不可用")
	}

	s.callMu.Lock()
	defer s.callMu.Unlock()

	rt, err := s.scriptRuntimeOf(prog)
	if err != nil {
		return err
	}

	phase := scripting.PhaseRequest
	fn := rt.hooks.request
	if resp != nil {
		phase = scripting.PhaseResponse
		fn = rt.hooks.response
	}
	if fn == nil {
		// 脚本没实现该阶段：等同于空钩子，不是错误
		return nil
	}

	// 超时同时约束脚本与它发起的 HTTP 调用：中断信号只在检查点生效，
	// 脚本卡在一个阻塞的网络调用里时，只有 ctx 能把它拉回来
	callCtx, cancel := callContext(ctx, timeout)
	defer cancel()
	c := scripting.NewGoContext(phase, s.logger, vars, req, resp).WithContext(callCtx)
	return s.invoke(ctx, prog, rt, phase, fn, c, timeout)
}

// Tick 执行一次后台保活脚本
//
// 脚本没有实现 func Tick 时返回 scripting.ErrTickNotDeclared：
// 调用方据此停掉后台任务，而不是按间隔反复失败
func (s *Session) Tick(ctx context.Context, program scripting.Program, timeout time.Duration,
	vars map[string]string) error {
	prog, ok := program.(*Script)
	if !ok || prog == nil {
		return fmt.Errorf("Go 引擎收到无效的编译产物")
	}
	if s == nil {
		return fmt.Errorf("Go 运行态不可用")
	}

	s.callMu.Lock()
	defer s.callMu.Unlock()

	rt, err := s.scriptRuntimeOf(prog)
	if err != nil {
		return err
	}
	if rt.hooks.tick == nil {
		return fmt.Errorf("Go 脚本 [%s]: %w（需要 func Tick(c *rt.GoContext) error）",
			prog.name, scripting.ErrTickNotDeclared)
	}
	callCtx, cancel := callContext(ctx, timeout)
	defer cancel()
	c := scripting.NewGoContext(scripting.PhaseTick, s.logger, vars, nil, nil).WithContext(callCtx)
	return s.invoke(ctx, prog, rt, scripting.PhaseTick, rt.hooks.tick, c, timeout)
}

// callContext 给脚本上下文挂上本次钩子的超时
//
// 只用于 GoContext.HTTP 这类「会阻塞在外部世界」的能力：
// invoke 自己有定时器与中断信号，ctx 这里只是让网络调用与钩子同寿
func callContext(ctx context.Context, timeout time.Duration) (context.Context, func()) {
	if timeout <= 0 {
		return ctx, func() {}
	}
	return context.WithTimeout(ctx, timeout)
}

// scriptRuntimeOf 取（或首次求值出）该编译产物的解释器与钩子
func (s *Session) scriptRuntimeOf(prog *Script) (*scriptRuntime, error) {
	if s.runtimes == nil {
		s.runtimes = make(map[*Script]*scriptRuntime, 1)
	}
	if s.failures == nil {
		s.failures = make(map[*Script]error, 1)
	}
	if rt, ok := s.runtimes[prog]; ok {
		return rt, nil
	}
	if err, ok := s.failures[prog]; ok {
		return nil, err
	}

	rt, err := s.evaluate(prog)
	if err != nil {
		s.failures[prog] = err
		return nil, err
	}
	s.runtimes[prog] = rt
	return rt, nil
}

// evaluate 首次执行时建解释器、注入检查点、求值整个文件并取出两个钩子
func (s *Session) evaluate(prog *Script) (*scriptRuntime, error) {
	key := s.abortKey(prog)
	source, err := instrument(prog.name, prog.source, key)
	if err != nil {
		return nil, fmt.Errorf("Go 脚本 [%s] 注入中断检查点失败: %w", prog.name, err)
	}

	i, err := newInterpreter()
	if err != nil {
		return nil, err
	}

	scripting.RegisterAbortSignal(key)
	if _, err := i.Eval(source); err != nil {
		scripting.UnregisterAbortSignal(key)
		return nil, fmt.Errorf("Go 脚本 [%s] 求值失败: %w", prog.name, err)
	}

	// 求值结果里不带符号表，导出符号要从解释器里按包名取
	symbols, ok := i.Symbols(prog.pkg)[prog.pkg]
	if !ok {
		scripting.UnregisterAbortSignal(key)
		return nil, fmt.Errorf("Go 脚本 [%s] 没有取到 package %s 的导出符号", prog.name, prog.pkg)
	}

	request, err := hookOf(symbols, prog.name, "Request")
	if err != nil {
		scripting.UnregisterAbortSignal(key)
		return nil, err
	}
	response, err := hookOf(symbols, prog.name, "Response")
	if err != nil {
		scripting.UnregisterAbortSignal(key)
		return nil, err
	}
	tick, err := hookOf(symbols, prog.name, "Tick")
	if err != nil {
		scripting.UnregisterAbortSignal(key)
		return nil, err
	}
	return &scriptRuntime{
		interp:   i,
		hooks:    &hooks{request: request, response: response, tick: tick},
		abortKey: key,
	}, nil
}

// hookOf 从导出符号里取出一个钩子函数，未实现时返回 (nil, nil)
func hookOf(symbols map[string]reflect.Value, name, hook string) (func(*scripting.GoContext) error, error) {
	value, ok := symbols[hook]
	if !ok {
		return nil, nil
	}
	if fn, ok := value.Interface().(func(*scripting.GoContext) error); ok {
		return fn, nil
	}
	return nil, fmt.Errorf("Go 脚本 [%s] 的 %s 函数签名不正确（%s），应为 func(c *rt.GoContext) error",
		name, hook, value.Type())
}

// interruptGrace 等待失控协程退出的兜底时间
//
// 正常脚本在检查点调用 runtime.Goexit 后立即退出并关闭 done；阻塞原语已在
// 编译期禁止，理论上不会走不到检查点，兜底只是防止注册表随超时次数无限增长
const interruptGrace = 10 * time.Second

// invoke 调用钩子：goroutine + select 做超时
//
// 超时/取消时置位中断信号：脚本会在下一个检查点 runtime.Goexit 退出，
// recover() 拦不住，协程一定会被回收
func (s *Session) invoke(ctx context.Context, prog *Script, rt *scriptRuntime, phase scripting.Phase,
	fn func(*scripting.GoContext) error, c *scripting.GoContext, timeout time.Duration) error {
	// 缓冲 1：中断后的协程写结果时不会阻塞
	errCh := make(chan error, 1)
	done := make(chan struct{})
	go func() {
		// done 先注册、最后执行：正常返回、panic、Goexit 三种收尾都会关闭它
		defer close(done)
		defer func() {
			if r := recover(); r != nil {
				errCh <- fmt.Errorf("Go 脚本 [%s] %s 阶段 panic: %v", prog.name, phase, r)
			}
		}()
		errCh <- fn(c)
	}()

	if timeout <= 0 {
		return wrapHookError(prog, phase, <-errCh)
	}

	timer := time.NewTimer(timeout)
	defer timer.Stop()
	select {
	case err := <-errCh:
		return wrapHookError(prog, phase, err)
	case <-timer.C:
		s.interrupt(prog, rt, done)
		return fmt.Errorf("Go 脚本 [%s] %s 阶段执行超时（>%s）: %w", prog.name, phase, timeout, errScriptAborted)
	case <-ctx.Done():
		s.interrupt(prog, rt, done)
		return fmt.Errorf("Go 脚本 [%s] %s 阶段被取消: %w", prog.name, phase, ctx.Err())
	}
}

// interrupt 置位中断信号并回收该脚本运行态
func (s *Session) interrupt(prog *Script, rt *scriptRuntime, done <-chan struct{}) {
	scripting.AbortScript(rt.abortKey)
	s.drop(prog)

	// 信号必须等失控协程真正退出后再注销：提前注销会让它到检查点时找不到信号，
	// 于是继续跑下去正常脚本在检查点 Goexit 后立即关闭 done，兜底只防注册表增长
	go func() {
		select {
		case <-done:
		case <-time.After(interruptGrace):
		}
		scripting.UnregisterAbortSignal(rt.abortKey)
	}()
}

// drop 丢弃某个脚本的解释器与缓存，下次执行重新建解释器并重新求值
//
// 只丢这一个：同 Session 里其它脚本的解释器与它们无关
// 中断信号的注销由 interrupt 在失控协程退出后完成，这里不动
func (s *Session) drop(prog *Script) {
	delete(s.runtimes, prog)
	delete(s.failures, prog)
}

func wrapHookError(prog *Script, phase scripting.Phase, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("Go 脚本 [%s] %s 阶段执行失败: %w", prog.name, phase, err)
}

// newInterpreter 建一个只认识白名单能力的新解释器
func newInterpreter() (*interp.Interpreter, error) {
	i := interp.New(interp.Options{})
	if err := i.Use(projectExports()); err != nil {
		return nil, fmt.Errorf("注入 %s 符号失败: %w", scriptingPkgName, err)
	}
	if err := i.Use(stdlibExports()); err != nil {
		return nil, fmt.Errorf("注入标准库白名单失败: %w", err)
	}
	return i, nil
}
