/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\executor\script.go
 * @Description: 脚本钩子执行器（引擎无关，编译结果全部 Worker 共享）
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package executor

import (
	"encoding/json"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/pkg/scripting"
)

// scriptHooks 一组生效脚本编译后的钩子
type scriptHooks struct {
	Engine   scripting.Engine
	Request  scripting.Program
	Response scripting.Program
	// Tick 后台保活脚本编译产物，只有顶层配置会用到
	Tick scripting.Program
	// TickInterval 保活任务的执行间隔（<=0 表示不跑）
	TickInterval time.Duration
	// TickTimeout 保活脚本单次执行的超时
	TickTimeout time.Duration
	Timeout     time.Duration
	Command     []string
	Env         map[string]string
}

// scriptKey 按「引擎 + 源码 + 超时 + 启动命令」缓存编译结果
//
// 不按 API 名或配置指针做键：单 URL 模式下 API 是运行时合成的，
// 指针与名字都不稳定；源码相同就意味着执行逻辑完全相同，合并成一份即可
type scriptKey struct {
	engine   string
	request  string
	response string
	tick     string
	timeout  time.Duration
	command  string
}

// ScriptRunner 脚本钩子执行器
//
// 职责只有两件：启动时把脚本编译成可复用的编译产物，
// 运行时按 API 取出该生效的那一组编译一次、全部 Worker 共享；
// 每个 Worker 自己的运行态（VM / 解释器 / 插件进程）由 Worker 持有
type ScriptRunner struct {
	global  *config.ScriptConfig
	logger  logger.ILogger
	enabled bool

	// globalHooks 顶层配置编译出的钩子：后台保活任务只从这里取
	globalHooks *scriptHooks

	// statics 顶层 variables 的字符串形式，作为脚本里 vars 的初始值
	statics map[string]string

	mu       sync.Mutex
	compiled map[scriptKey]*scriptHooks
	failures map[scriptKey]error

	// apiCache 按 API 配置指针缓存合并后的钩子
	//
	// 压测运行时 API 配置对象只读且复用同一指针，按指针缓存后每个请求只剩一次
	// sync.Map 读取，不再每请求做一遍 MergeScript 与加锁查表
	apiCache sync.Map // *APIConfig -> *hooksEntry
}

// hooksEntry 缓存的钩子查询结果（错误同样缓存，避免错误配置每请求重复报错）
type hooksEntry struct {
	hooks *scriptHooks
	err   error
}

// NewScriptRunner 创建脚本执行器并预编译全部配置
//
// 预编译的意义在失败时机：语法错误若留到第一个请求才暴露，
// 报告里只会是「所有请求失败」，根因还埋在几千行日志里
func NewScriptRunner(cfg *config.Config, log logger.ILogger) (*ScriptRunner, error) {
	r := &ScriptRunner{
		logger:   log,
		compiled: make(map[scriptKey]*scriptHooks),
		failures: make(map[scriptKey]error),
	}
	if cfg == nil {
		return r, nil
	}

	r.global = cfg.Script
	r.enabled = cfg.Script.Enabled()
	// 脚本读到的是展开后的静态变量：{{env "SECRET"}} 不能原样塞进 vars 表
	statics := cfg.Variables
	if cfg.VarResolver != nil {
		statics = cfg.VarResolver.StaticVariables()
	}
	r.statics = stringifyStaticVars(statics)

	// 顶层脚本
	globalHooks, err := r.compile(config.MergeScript(cfg.Script, nil), "script")
	if err != nil {
		return nil, err
	}
	r.globalHooks = globalHooks

	// API 级脚本：与顶层合并后再编译，单个字段覆盖不影响另一个钩子
	for i := range cfg.APIs {
		if cfg.APIs[i].Script == nil {
			continue
		}
		if cfg.APIs[i].Script.Enabled() {
			r.enabled = true
		}
		scope := fmt.Sprintf("apis[%d]", i+1)
		if name := cfg.APIs[i].Name; name != "" {
			scope = fmt.Sprintf("apis[%d](%s)", i+1, name)
		}
		if _, err := r.compile(config.MergeScript(cfg.Script, cfg.APIs[i].Script), scope+".script"); err != nil {
			return nil, err
		}
	}

	return r, nil
}

// Enabled 是否配置了任何脚本钩子（nil 安全）
func (r *ScriptRunner) Enabled() bool {
	return r != nil && r.enabled
}

// Statics 返回配置级静态变量（供 Worker 的运行态作为 vars 初始值）
func (r *ScriptRunner) Statics() map[string]string {
	if r == nil {
		return nil
	}
	return r.statics
}

// GlobalTickHooks 返回顶层配置里那组带后台保活脚本的钩子
//
// 只认顶层：保活任务全局只跑一份，API 级配置写在这里不会被采纳
// （Loader 会在启动阶段直接报错，不会静默忽略）
func (r *ScriptRunner) GlobalTickHooks() *scriptHooks {
	if r == nil || r.globalHooks == nil || r.globalHooks.Tick == nil {
		return nil
	}
	return r.globalHooks
}

// HooksFor 返回该 API 实际生效的钩子，未配置脚本时返回 nil
func (r *ScriptRunner) HooksFor(api *APIConfig) (*scriptHooks, error) {
	if r == nil || !r.enabled {
		return nil, nil
	}
	// 没有 API 级脚本时直接复用启动阶段编译好的顶层钩子；
	// 顶层也没配置脚本时 globalHooks 为 nil，与合并结果一致
	if api == nil || api.Script == nil {
		return r.globalHooks, nil
	}
	if cached, ok := r.apiCache.Load(api); ok {
		entry := cached.(*hooksEntry)
		return entry.hooks, entry.err
	}
	hooks, err := r.compile(config.MergeScript(r.global, api.Script), "script")
	r.apiCache.Store(api, &hooksEntry{hooks: hooks, err: err})
	return hooks, err
}

// compile 按源码缓存编译结果
func (r *ScriptRunner) compile(effective *config.EffectiveScript, scope string) (*scriptHooks, error) {
	if effective == nil {
		return nil, nil
	}
	engine, err := scripting.MustLookup(effective.Engine)
	if err != nil {
		return nil, fmt.Errorf("%s 配置错误: %w", scope, err)
	}

	key := scriptKey{
		engine:   engine.Name(),
		request:  effective.Request,
		response: effective.Response,
		tick:     effective.Tick,
		timeout:  effective.TimeoutOrDefault(),
		command:  strings.Join(effective.Command, "\x00"),
	}

	r.mu.Lock()
	defer r.mu.Unlock()

	if hooks, ok := r.compiled[key]; ok {
		return hooks, nil
	}
	// 失败也缓存：配置错误在每个请求上重新编译一遍毫无意义，
	// 只会把一次启动错误放大成一场压测的日志洪水
	if err, ok := r.failures[key]; ok {
		return nil, err
	}

	hooks := &scriptHooks{
		Engine:       engine,
		Timeout:      key.timeout,
		TickInterval: effective.TickInterval,
		TickTimeout:  effective.TickTimeout(),
		Command:      effective.Command,
		Env:          effective.Env,
	}
	if effective.Request != "" {
		program, err := engine.Compile(scope+".request", effective.Request)
		if err != nil {
			err = fmt.Errorf("%s.request 编译失败: %w", scope, err)
			r.failures[key] = err
			return nil, err
		}
		hooks.Request = program
	}
	if effective.Response != "" {
		program, err := engine.Compile(scope+".response", effective.Response)
		if err != nil {
			err = fmt.Errorf("%s.response 编译失败: %w", scope, err)
			r.failures[key] = err
			return nil, err
		}
		hooks.Response = program
	}
	if effective.Tick != "" {
		program, err := engine.Compile(scope+".tick", effective.Tick)
		if err != nil {
			err = fmt.Errorf("%s.on_tick 编译失败: %w", scope, err)
			r.failures[key] = err
			return nil, err
		}
		hooks.Tick = program
	}

	r.compiled[key] = hooks
	return hooks, nil
}

// stringifyStaticVars 把配置里的静态变量统一转成字符串
//
// 变量表在运行期只有字符串一种形态，脚本里拼进请求体时也不用再做类型判断
func stringifyStaticVars(vars map[string]any) map[string]string {
	if len(vars) == 0 {
		return nil
	}
	out := make(map[string]string, len(vars))
	for k, v := range vars {
		if s, ok := v.(string); ok {
			out[k] = s
			continue
		}
		if payload, err := json.Marshal(v); err == nil {
			out[k] = string(payload)
			continue
		}
		out[k] = fmt.Sprint(v)
	}
	return out
}

// sessionKeyOf 运行态按「引擎 + 启动命令 + 环境变量」区分
//
// 同一个 Worker 可能按 API 使用不同引擎；exec 插件还要按命令区分进程
func sessionKeyOf(hooks *scriptHooks) string {
	key := hooks.Engine.Name() + "|" + strings.Join(hooks.Command, "\x00")
	if len(hooks.Env) == 0 {
		return key
	}
	names := make([]string, 0, len(hooks.Env))
	for name := range hooks.Env {
		names = append(names, name)
	}
	sort.Strings(names)
	var b strings.Builder
	b.WriteString(key)
	for _, name := range names {
		b.WriteString("|")
		b.WriteString(name)
		b.WriteString("=")
		b.WriteString(hooks.Env[name])
	}
	return b.String()
}
