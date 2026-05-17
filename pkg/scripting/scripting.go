/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\scripting\scripting.go
 * @Description: 脚本引擎核心抽象与注册表
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
// Package scripting 定义脚本引擎接口、注册表与运行上下文
//
// 内置引擎 Lua / JS / Go 与外部进程插件 exec 的实现说明见 ./README.md，
// 配置与使用方式见 docs/guides/scripting.md
package scripting

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/kamalyes/go-logger"
)

// Phase 脚本钩子阶段
type Phase string

const (
	// PhaseRequest 请求钩子：变量替换后、请求发出前，可改写 req 与 vars
	PhaseRequest Phase = "request"
	// PhaseResponse 响应钩子：提取器后、断言前，可读写 vars，resp 只读
	PhaseResponse Phase = "response"
	// PhaseTick 后台保活钩子：不挂任何请求，按配置间隔由后台协程执行
	PhaseTick Phase = "tick"
)

// Request 脚本可见的请求
type Request struct {
	Method  string
	URL     string
	Headers map[string]string
	Body    string
}

// Response 脚本可见的响应（只读）
type Response struct {
	StatusCode int
	Headers    map[string]string
	Body       string
	Duration   time.Duration
}

// Program 编译产物
//
// 只暴露源码：执行器用它做去重与错误信息，具体形态由各引擎自己定义
type Program interface {
	Source() string
}

// SessionOptions 创建 Worker 运行态所需的参数
type SessionOptions struct {
	Logger logger.ILogger
	// Statics 配置级静态变量，作为脚本里 vars 的初始值
	Statics map[string]string
	// Command exec 插件引擎的启动命令（如 ["python3", "runner.py"]）
	Command []string
	// Env exec 插件引擎的附加环境变量
	Env map[string]string
}

// Session 单个 Worker 的脚本运行态
//
// 一个 Worker 在同一时刻只跑一条请求，因此实现无需考虑并发；
// 不同 Worker 各持一份，天然隔离
//
// 例外是后台保活（Ticker）：它与请求钩子共用同一份运行态，
// 实现必须自己串行化，见 Ticker
type Session interface {
	// Run 执行一次钩子：resp 为 nil 表示请求阶段，非 nil 表示响应阶段
	Run(ctx context.Context, program Program, timeout time.Duration,
		vars map[string]string, req *Request, resp *Response) error
	// Close 释放运行态（进程、虚拟机、解释器）
	Close()
}

// Ticker 可选能力：支持后台定时执行（script.on_tick）
//
// 四个内置引擎都实现了它，脚本里写不写保活逻辑由配置决定：
//   - 支持时返回的 error 就是脚本失败原因
//   - 脚本没有声明保活入口时返回 ErrTickNotDeclared，调用方据此停掉任务，
//     而不是按固定间隔反复失败刷日志
//
// 实现约束：Tick 与 Run 由不同协程调用（后台保活协程 / Worker 请求协程），
// 必须互相串行，且 Close 要等正在执行的调用结束
type Ticker interface {
	Tick(ctx context.Context, program Program, timeout time.Duration, vars map[string]string) error
}

// ErrTickNotDeclared 脚本没有声明后台保活入口
var ErrTickNotDeclared = errors.New("脚本未声明后台保活入口")

// Engine 脚本引擎
type Engine interface {
	// Name 引擎名，对应配置里的 script.engine
	Name() string
	// Compile 编译源码，启动阶段调用，语法错误应在此处报出
	Compile(scope, source string) (Program, error)
	// NewSession 创建 Worker 运行态（编译产物在多个 Session 间共享）
	NewSession(opts SessionOptions) Session
}

var (
	registryMu sync.RWMutex
	registry   = make(map[string]Engine)
)

// Register 注册脚本引擎（各引擎包在 init 中调用）
func Register(engine Engine) {
	if engine == nil || engine.Name() == "" {
		return
	}
	registryMu.Lock()
	defer registryMu.Unlock()
	registry[strings.ToLower(engine.Name())] = engine
}

// Lookup 按名查找引擎
func Lookup(name string) (Engine, bool) {
	registryMu.RLock()
	defer registryMu.RUnlock()
	engine, ok := registry[strings.ToLower(strings.TrimSpace(name))]
	return engine, ok
}

// Names 返回已注册的引擎名（列表有序，用于报错与文档）
func Names() []string {
	registryMu.RLock()
	defer registryMu.RUnlock()
	names := make([]string, 0, len(registry))
	for name := range registry {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// MustLookup 按名查找引擎，未注册时返回带可用列表的错误
func MustLookup(name string) (Engine, error) {
	engine, ok := Lookup(name)
	if ok {
		return engine, nil
	}
	return nil, fmt.Errorf("不支持的脚本引擎 %q（已注册: %s）", name, strings.Join(Names(), ", "))
}

// GoContext 供 Go 脚本使用的调用上下文
//
// 通过 yaegi 的符号导出注入，脚本里写 `func Request(c *rt.GoContext) error`；
// 字段可直接访问，写变量/请求头请用方法，nil 保护在这里统一处理
type GoContext struct {
	// Phase 当前阶段：request / response / tick
	Phase Phase
	// Req 本次请求，请求阶段可改写；保活阶段为 nil
	Req *Request
	// Resp 本次响应，仅响应阶段非 nil，只读
	Resp *Response
	// Vars 变量表：静态变量、CSV、提取变量与脚本写入的值共用一张表
	Vars map[string]string

	log logger.ILogger
	// ctx 本次执行的上下文：超时/取消由引擎设置，脚本发起的 HTTP 调用沿用它
	ctx context.Context
}

// NewGoContext 构造 Go 脚本上下文
func NewGoContext(phase Phase, log logger.ILogger, vars map[string]string,
	req *Request, resp *Response) *GoContext {
	return &GoContext{Phase: phase, Req: req, Resp: resp, Vars: vars, log: log}
}

// WithContext 绑定本次执行的上下文（引擎在调用钩子前设置，脚本无需关心）
func (c *GoContext) WithContext(ctx context.Context) *GoContext {
	if c != nil {
		c.ctx = ctx
	}
	return c
}

// Get 读取变量
func (c *GoContext) Get(key string) string {
	if c == nil || c.Vars == nil {
		return ""
	}
	return c.Vars[key]
}

// Set 写入变量
func (c *GoContext) Set(key, value string) {
	if c == nil || c.Vars == nil {
		return
	}
	c.Vars[key] = value
}

// Del 删除变量
func (c *GoContext) Del(key string) {
	if c == nil || c.Vars == nil {
		return
	}
	delete(c.Vars, key)
}

// SetHeader 设置请求头（Headers 为 nil 时自动建表，脚本不必自己判空）
func (c *GoContext) SetHeader(name, value string) {
	if c == nil || c.Req == nil {
		return
	}
	if c.Req.Headers == nil {
		c.Req.Headers = make(map[string]string, 2)
	}
	c.Req.Headers[name] = value
}

// Log 输出一条脚本日志
func (c *GoContext) Log(msg string) {
	if c == nil || c.log == nil {
		return
	}
	c.log.Infof("🪄 Go 脚本: %s", msg)
}

// HTTP 由脚本发起一次 HTTP 调用，返回状态码、响应体与错误
//
// 这是脚本唯一能触达网络的能力，专为「会话快到期时主动换新」这类后台任务准备：
// 请求走本次执行的 ctx，超时/取消与钩子本身同一口径，不会在压测结束时挂在半路
func (c *GoContext) HTTP(method, url string, headers map[string]string, body string) (int, string, error) {
	if c == nil {
		return 0, "", errors.New("脚本上下文不可用")
	}
	return ScriptHTTP(c.ctx, method, url, headers, body)
}

// CloneRequest 复制一份请求视图
//
// 请求头是 map，脚本直接改会污染调用方持有的 map；
// 需要隔离的引擎（如外部进程）在边界处用它复制
func CloneRequest(req *Request) *Request {
	if req == nil {
		return nil
	}
	out := &Request{Method: req.Method, URL: req.URL, Body: req.Body}
	if req.Headers != nil {
		out.Headers = make(map[string]string, len(req.Headers))
		for k, v := range req.Headers {
			out.Headers[k] = v
		}
	}
	return out
}
