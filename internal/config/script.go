/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\config\script.go
 * @Description: 脚本钩子配置（多引擎）
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package config

import (
	"fmt"
	"strings"
	"time"
)

// DefaultScriptTimeout 脚本钩子的默认执行上限
//
// 钩子跑在每个请求的热路径上：一段死循环的脚本会把这个 Worker 永远卡住，
// 而报告里只会表现为「请求数不再增长」默认给一个足够宽松但有限的上限，
// 正常签名/加密都在微秒级，100ms 已经比实际需要大两个数量级
const DefaultScriptTimeout = 100 * time.Millisecond

// DefaultTickTimeout 后台保活脚本（on_tick）的默认执行上限
//
// 与请求钩子不同，保活脚本常要真的发一次网络请求（重新换取会话凭证），
// 100ms 那种量级只够算签名，因此单独给一个更宽松的默认值；
// 显式配置 script.timeout 时仍以配置为准
const DefaultTickTimeout = 5 * time.Second

// ScriptConfig 脚本钩子配置
//
// 与 pre_processors/post_processors 互补：处理器面向「取数/写数」（查库、写缓存），
// 脚本面向「按请求内容算值」——最典型的是动态签名：时间戳、随机串、HMAC 都必须
// 基于本次请求的实际内容计算，静态变量替换做不到
type ScriptConfig struct {
	// Engine 脚本引擎：lua（默认）/ js / go / exec
	//
	// exec 为插件引擎：由外部命令（如 python3 脚本）执行，协议见 docs/guides/scripting.md
	Engine string `json:"engine,omitempty" yaml:"engine,omitempty"`

	// Timeout 单个钩子的执行上限，留空取 DefaultScriptTimeout
	Timeout time.Duration `json:"timeout,omitempty" yaml:"timeout,omitempty"`

	// Request 请求钩子：变量替换完成后、请求发出前执行，可改写 req 与 vars
	Request string `json:"request,omitempty" yaml:"request,omitempty"`

	// Response 响应钩子：提取器执行后、断言校验前执行，可读写 vars
	Response string `json:"response,omitempty" yaml:"response,omitempty"`

	// File 请求钩子源码文件，相对配置文件所在目录
	//
	// 多份配置共用同一段签名脚本时，最怕「改了一份忘了另一份」：
	// 脚本复制到每个 YAML 里，验证口径的差异只能靠人眼比对写成文件后
	// 一处维护、所有配置引用，加载时直接读成 Request，后续流程与内联脚本完全一致
	// 与引擎无关：lua / js / go 都只是读文本，同一份文件可被不同引擎的配置引用
	// （文件内容必须是该引擎认识的语法）；exec 的入口仍由 exec.command 指定
	// 与 Request 同时出现时以 Request 为准（便于临时覆盖公共脚本）
	File string `json:"file,omitempty" yaml:"file,omitempty"`

	// ResponseFile 响应钩子源码文件，规则同 File
	ResponseFile string `json:"response_file,omitempty" yaml:"response_file,omitempty"`

	// Tick 后台保活任务的执行间隔
	//
	// 与 request / response 不同，on_tick 不挂在任何一条请求上：它由独立的后台
	// 协程按 tick 间隔执行，用来维护「有寿命的会话状态」——令牌快到期时主动换新，
	// 把请求侧的 401 续期留作兜底而不是常态
	//
	// 整个压测只跑一个保活任务（顶层配置生效），不是每个 Worker 各刷一次：
	// -c 1000 时让每个 Worker 自己续一次，等于把续期接口压垮
	Tick time.Duration `json:"tick,omitempty" yaml:"tick,omitempty"`

	// OnTick 后台保活脚本：每次 tick 执行一遍，可读写 vars
	//
	// 写回的值进入跨 Worker 的共享变量表，请求侧用它渲染 URL/请求头/请求体
	// 与 request / response 一致，源码本身就是要执行的内容（Go 引擎则实现 Tick 函数）
	OnTick string `json:"on_tick,omitempty" yaml:"on_tick,omitempty"`

	// OnTickFile 后台保活脚本文件，规则同 File
	OnTickFile string `json:"on_tick_file,omitempty" yaml:"on_tick_file,omitempty"`

	// Exec exec 插件引擎的运行时配置
	Exec *ExecScriptConfig `json:"exec,omitempty" yaml:"exec,omitempty"`
}

// ExecScriptConfig 外部命令插件配置
type ExecScriptConfig struct {
	// Command 启动命令，如 ["python3", "scripts/sign_runner.py"]
	Command []string `json:"command,omitempty" yaml:"command,omitempty"`
	// Env 附加环境变量，值支持 ${ENV} 由 Loader 展开
	Env map[string]string `json:"env,omitempty" yaml:"env,omitempty"`
}

// EffectiveScript 两级合并后实际生效的脚本配置
type EffectiveScript struct {
	Engine       string
	Timeout      time.Duration
	Request      string
	Response     string
	TickInterval time.Duration
	Tick         string
	Command      []string
	Env          map[string]string
}

// HasHooks 是否配置了任何钩子
func (e *EffectiveScript) HasHooks() bool {
	return e != nil && (e.Request != "" || e.Response != "" || e.Tick != "")
}

// TimeoutOrDefault 返回实际生效的超时
func (e *EffectiveScript) TimeoutOrDefault() time.Duration {
	if e == nil || e.Timeout <= 0 {
		return DefaultScriptTimeout
	}
	return e.Timeout
}

// TickTimeout 后台保活脚本的实际超时
//
// 未显式配置超时时取 DefaultTickTimeout：保活脚本要发真实请求，
// 按请求钩子的 100ms 会把它卡在「次次超时」上
func (e *EffectiveScript) TickTimeout() time.Duration {
	if e == nil || e.Timeout <= 0 {
		return DefaultTickTimeout
	}
	return e.Timeout
}

// normalized 统一引擎名，未声明时取 lua
func (s *ScriptConfig) normalized() ScriptConfig {
	if s == nil {
		return ScriptConfig{Engine: "lua"}
	}
	out := *s
	out.Engine = strings.ToLower(strings.TrimSpace(out.Engine))
	if out.Engine == "" {
		out.Engine = "lua"
	}
	return out
}

// Enabled 是否配置了任何脚本钩子（nil 安全）
//
// File / ResponseFile 也算已配置：未经 Loader 解析（例如直接构造 Config）时
// 源码还没读进来，这里若只看 Request 就会把钩子整段跳过
func (s *ScriptConfig) Enabled() bool {
	if s == nil {
		return false
	}
	return s.Request != "" || s.Response != "" || s.File != "" || s.ResponseFile != "" ||
		s.OnTick != "" || s.OnTickFile != ""
}

// HasTick 是否声明了后台保活任务
//
// 保活任务全局只跑一份，因此只允许写在顶层 script 上；
// Loader 用它拦住「写在 API 上却被静默忽略」的配置
func (s *ScriptConfig) HasTick() bool {
	return s != nil && (s.Tick != 0 || s.OnTick != "" || s.OnTickFile != "")
}

// EngineName 本层配置声明的引擎（未声明时为 lua）
func (s *ScriptConfig) EngineName() string {
	return s.normalized().Engine
}

// MergeScript 合并顶层与 API 级脚本配置，返回实际生效的一份
//
// 合并粒度是字段而不是整份配置：API 只想换掉 request 钩子时，
// 顶层的 response 钩子仍应生效，否则每个 API 都要把公共脚本再抄一遍
//
// 例外是「API 显式切换了引擎」：此时两层的源码属于不同语言，不能互相回退，
// 只采用 API 自己写的那部分（没写钩子就表示该阶段不执行）
func MergeScript(global, api *ScriptConfig) *EffectiveScript {
	// 快速路径：两层都没有配置时直接返回，不产生任何分配
	//
	// 原先先分配 &EffectiveScript{} 再在末尾发现为空返回 nil，而 Worker 每个请求
	// 都要调用一次（按 API 取生效钩子），空配置场景下每请求白扔一次分配
	if global == nil && api == nil {
		return nil
	}
	g := global.normalized()
	a := api.normalized()

	engine := g.Engine
	apiSwitchesEngine := api != nil && api.Engine != "" && !strings.EqualFold(api.Engine, g.Engine)
	if api != nil && api.Engine != "" {
		engine = a.Engine
	}

	request, response := firstNonEmpty(a.Request, g.Request), firstNonEmpty(a.Response, g.Response)
	if apiSwitchesEngine {
		request, response = a.Request, a.Response
	}

	// 后台保活任务只取顶层：它是整个压测共用的一份后台任务，
	// 按 API 各起一个既无意义（同一份源码跑多遍），也会把续期接口打穿
	tickInterval, tick := g.Tick, g.OnTick
	if request == "" && response == "" && tick == "" {
		return nil
	}

	out := &EffectiveScript{
		Engine:       engine,
		Request:      request,
		Response:     response,
		TickInterval: tickInterval,
		Tick:         tick,
	}

	// 超时：API 级优先，没写就沿用顶层
	if a.Timeout > 0 {
		out.Timeout = a.Timeout
	} else {
		out.Timeout = g.Timeout
	}

	// 插件命令：API 级写了就整体替换，环境变量按键合并
	if g.Exec != nil {
		out.Command = g.Exec.Command
		out.Env = copyStringMap(g.Exec.Env)
	}
	if a.Exec != nil {
		if len(a.Exec.Command) > 0 {
			out.Command = a.Exec.Command
		}
		for k, v := range a.Exec.Env {
			if out.Env == nil {
				out.Env = make(map[string]string, len(a.Exec.Env))
			}
			out.Env[k] = v
		}
	}

	return out
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if v != "" {
			return v
		}
	}
	return ""
}

func copyStringMap(src map[string]string) map[string]string {
	if len(src) == 0 {
		return nil
	}
	out := make(map[string]string, len(src))
	for k, v := range src {
		out[k] = v
	}
	return out
}

// Validate 校验脚本配置
//
// 只校验能静态判定的部分：超时为负会让每次钩子都立刻超时，
// 语法错误则在启动时由编译阶段报出（需要脚本引擎参与，不在这里做）
func (s *ScriptConfig) Validate(field string) error {
	if s == nil {
		return nil
	}
	if s.Timeout < 0 {
		return fmt.Errorf("%s.timeout 不能为负数: %v", field, s.Timeout)
	}
	if s.Tick < 0 {
		return fmt.Errorf("%s.tick 不能为负数: %v", field, s.Tick)
	}
	// 间隔与脚本必须成对出现：只写其中一个，跑起来要么没有任务、要么不知道多久跑
	if s.Tick > 0 && s.OnTick == "" && s.OnTickFile == "" {
		return fmt.Errorf("%s.tick 已配置但缺少 %s.on_tick（后台任务没有可执行的脚本）", field, field)
	}
	if (s.OnTick != "" || s.OnTickFile != "") && s.Tick <= 0 {
		return fmt.Errorf("%s.on_tick 已配置但缺少 %s.tick（请给出执行间隔，如 30s）", field, field)
	}
	if strings.EqualFold(strings.TrimSpace(s.Engine), "exec") &&
		(s.Exec == nil || len(s.Exec.Command) == 0) {
		return fmt.Errorf("%s.engine 为 exec 时必须提供 %s.exec.command", field, field)
	}
	return nil
}
