/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2025-12-30 09:59:13
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2025-12-30 11:15:15
 * @FilePath: \go-stress\config\variable.go
 * @Description: 变量解析器
 *
 * Copyright (c) 2025 by kamalyes, All Rights Reserved.
 */
package config

import (
	"bytes"
	"fmt"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"text/template"
	"time"

	"github.com/kamalyes/go-toolbox/pkg/syncx"
)

// VariableResolver 变量解析器
type VariableResolver struct {
	variables map[string]any
	sequence  *syncx.Uint64 // 使用 syncx.Uint64
	funcMap   template.FuncMap
	// customFunctions 配置里定义的自定义函数（函数名 → 定义）
	customFunctions map[string]CustomFunctionConfig
	// customTemplates 自定义函数体已解析模板，按函数名缓存
	customTemplates map[string]*template.Template

	// tmplCache 已解析模板缓存
	//
	// 同一段模板（URL、请求头、请求体）在压测里会被解析上万次，而每次
	// template.Parse 都要重建语法树并注册近百个函数 —— 基准显示单次解析
	// 耗时 14µs、分配 35KB，是热路径上最大的开销来源模板与变量无关
	// （变量在执行期通过上下文注入），因此可以按模板串缓存复用
	tmplCache sync.Map
	tmplCount atomic.Int64
}

// maxTemplateCacheEntries 模板缓存条数上限
//
// 正常配置里的模板是有限集合；给个上限是为了防「请求体里带随机串」这种
// 每请求都不同模板的写法把缓存撑爆超出后照常解析，只是不再缓存
const maxTemplateCacheEntries = 2048

// maxTemplateCacheBytes 允许进缓存的单条模板长度上限
//
// 条数上限挡不住「每条模板都是 1MB 请求体」：2048 × 1MB 就是 2GB
// 超长模板只解析不缓存，命中率低而内存代价高，本就不值得缓存
const maxTemplateCacheBytes = 8 << 10

// 随机函数的候选集提到包级：写在闭包里等于每次调用都重新构造一遍切片，
// 而 {{randomCity}} 这类函数在压测里是每请求调用一次
var (
	randomUserAgents = []string{
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/91.0.4472.124 Safari/537.36",
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/91.0.4472.124 Safari/537.36",
		"Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/91.0.4472.124 Safari/537.36",
		"Mozilla/5.0 (iPhone; CPU iPhone OS 14_6 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/14.0 Mobile/15E148 Safari/604.1",
	}
	randomFirstNames = []string{"Zhang", "Wang", "Li", "Liu", "Chen", "Yang", "Huang", "Zhao", "Wu", "Zhou"}
	randomLastNames  = []string{"Wei", "Fang", "Lei", "Na", "Ming", "Qiang", "Jing", "Hua", "Ping", "Tao"}
	randomCities     = []string{"Beijing", "Shanghai", "Guangzhou", "Shenzhen", "Hangzhou", "Chengdu", "Wuhan", "Nanjing", "Xi'an", "Chongqing"}
	randomCountries  = []string{"China", "USA", "Japan", "UK", "Germany", "France", "Canada", "Australia", "India", "Brazil"}
	randomColors     = []string{"red", "blue", "green", "yellow", "purple", "orange", "pink", "black", "white", "gray"}
)

// FunctionNames 返回变量模板可用的函数名（已排序）
//
// 文档与 MCP 工具需要一份「当前实际注册了什么」的清单；写死在文档里迟早与
// 注册表脱节，这里直接从 funcMap 取
func FunctionNames() []string {
	v := NewVariableResolver()
	names := make([]string, 0, len(v.funcMap))
	for name := range v.funcMap {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

// FuncMap 返回模板函数表（快照）
//
// 脚本引擎与模板共用同一套内置函数：暴露内部注册表而不是让脚本各写一份，
// 以后新增模板函数时，Lua / JS / Go / exec 四端自动对齐
func (v *VariableResolver) FuncMap() template.FuncMap {
	if v == nil {
		return nil
	}
	out := make(template.FuncMap, len(v.funcMap))
	for name, fn := range v.funcMap {
		out[name] = fn
	}
	return out
}

// NewVariableResolver 创建变量解析器
func NewVariableResolver() *VariableResolver {
	v := &VariableResolver{
		variables: make(map[string]any),
		sequence:  syncx.NewUint64(0), // 使用 syncx
	}

	// 函数表在 functions.go：这里只把模板作用域的实现装进 funcMap，
	// 说明、分组与示例跟着同一条记录走，新增函数不需要改两处
	specs := builtinFunctions()
	v.funcMap = make(template.FuncMap, len(specs))
	for _, spec := range specs {
		// 脚本专用函数由脚本运行时提供，注册进模板会在解析期报「函数不存在」
		if spec.scope == FunctionScopeScript {
			continue
		}
		if spec.bind != nil {
			v.funcMap[spec.name] = spec.bind(v)
			continue
		}
		v.funcMap[spec.name] = spec.fn
	}
	return v
}

// SetVariables 设置变量，并把值里的模板展开
//
// 变量值里可以写 {{env "TOKEN"}}：在设置时展开一次，之后的请求只做字符串替换
// 只在 resolver 内部展开，不修改调用方传入的 map —— 配置对象还要原样序列化
// 下发到各 Slave，展开出来的密钥不能进 ConfigData
func (v *VariableResolver) SetVariables(vars map[string]any) {
	for k, val := range vars {
		v.variables[k] = val
	}
	v.expandVariables()
}

// SetVariable 设置单个变量
func (v *VariableResolver) SetVariable(key string, value any) {
	v.variables[key] = value
}

// expandVariables 展开内部变量表里的模板
//
// 每轮都从原始文本重新解析，而不是拿上一轮结果继续套：变量之间可以互相引用，
// A 先解析还是 B 先解析并不确定，用中间值继续算会把 B 算成一段别的模板文本，
// 之后再也回不来轮数上限兜住 a: "{{.a}}" 这类自引用
func (v *VariableResolver) expandVariables() {
	const maxPasses = 5

	raw := make(map[string]string, len(v.variables))
	for key, value := range v.variables {
		if text, ok := value.(string); ok && strings.Contains(text, templateOpen) {
			raw[key] = text
		}
	}
	if len(raw) == 0 {
		return
	}

	for pass := 0; pass < maxPasses; pass++ {
		changed := false
		for key, text := range raw {
			// 解析失败保留原文：正文里本来就有的 {{ 不该让配置加载失败
			resolved, err := v.Resolve(text)
			if err != nil || resolved == text || v.variables[key] == resolved {
				continue
			}
			v.variables[key] = resolved
			changed = true
		}
		if !changed {
			return
		}
	}
}

// StaticVariables 返回展开后的静态变量快照
//
// 脚本 runner 需要拿到解析后的值：把原始的 cfg.Variables 直接塞给脚本，
// 脚本里读到的就是 "{{env \"SECRET\"}}" 这段文本本身
func (v *VariableResolver) StaticVariables() map[string]any {
	if v == nil {
		return nil
	}
	out := make(map[string]any, len(v.variables))
	for key, value := range v.variables {
		out[key] = value
	}
	return out
}

// ResolveTemplateMap 返回 map 里模板解析后的副本
//
// 用在「整个压测周期只构造一次」的字段上（gRPC metadata）：这类字段不在每请求
// 替换路径上，不在这里解析就没有第二次机会；返回副本是为了让配置本身保持原样
func (v *VariableResolver) ResolveTemplateMap(src map[string]string) map[string]string {
	if len(src) == 0 {
		return src
	}
	out := make(map[string]string, len(src))
	for key, value := range src {
		if v != nil && strings.Contains(value, templateOpen) {
			if resolved, err := v.Resolve(value); err == nil {
				out[key] = resolved
				continue
			}
		}
		out[key] = value
	}
	return out
}

// TemplateFuncMap 返回一份可独立使用的模板函数表
//
// 表达式提取器这类「非请求主链路」的模板也要能调用内置函数，但它们拿不到
// Worker 上的 resolver，这里给一份独立快照（seq / var 的状态只属于这份表）
func TemplateFuncMap() template.FuncMap {
	return NewVariableResolver().FuncMap()
}

// VariableCount 返回当前变量数量
func (v *VariableResolver) VariableCount() int {
	return len(v.variables)
}

const (
	templateOpen  = "{{"
	templateClose = "}}"
)

// Resolve 变量解析方法
// 支持特性：
// 1. {{.varname}} 直接访问用户定义的变量
// 2. {{randomString 8}} 调用模板函数
// 3. {{.Env.PATH}}, {{.Time.Unix}} 访问特殊命名空间
func (v *VariableResolver) Resolve(input string) (string, error) {
	// 快速路径：不含完整模板标记时直接返回，省掉解析与执行（性能优化）
	if len(input) == 0 || !strings.Contains(input, templateOpen) || !strings.Contains(input, templateClose) {
		return input, nil
	}

	tmpl, err := v.parseTemplate(input)
	if err != nil {
		return "", fmt.Errorf("解析模板失败: %w", err)
	}

	// 复用 buffer 与上下文 map：每请求都要解析多段模板，而 profile 显示
	// buildContext 单是 map 分配就占了全部分配量的 13%
	ctxPtr := resolveContextPool.Get().(*map[string]any)
	ctx := *ctxPtr
	v.fillContext(ctx)
	// 将所有用户变量展开到根级别，这样 {{.receiver_id}} 可以直接访问
	for k, val := range v.variables {
		// 避免覆盖系统保留字段
		if k != "Env" && k != "Variables" && k != "Seq" && k != "Time" {
			ctx[k] = val
		}
	}

	buf := resolveBufferPool.Get().(*bytes.Buffer)
	buf.Reset()

	execErr := tmpl.Execute(buf, ctx)
	out := ""
	if execErr == nil {
		out = buf.String()
	}

	// 归还前清空引用，避免上一请求的变量值滞留；超大结果不归还缓冲区，
	// 否则池里会长期挂着一块大内存
	clear(ctx)
	resolveContextPool.Put(ctxPtr)
	if buf.Cap() <= maxPooledBufferBytes {
		buf.Reset()
		resolveBufferPool.Put(buf)
	}

	if execErr != nil {
		return "", fmt.Errorf("执行模板失败: %w", execErr)
	}
	return out, nil
}

// parseTemplate 解析模板，命中缓存时直接复用
func (v *VariableResolver) parseTemplate(input string) (*template.Template, error) {
	if cached, ok := v.tmplCache.Load(input); ok {
		return cached.(*template.Template), nil
	}

	tmpl, err := template.New("resolver").Funcs(v.funcMap).Parse(input)
	if err != nil {
		return nil, err
	}

	if len(input) <= maxTemplateCacheBytes && v.tmplCount.Load() < maxTemplateCacheEntries {
		if _, loaded := v.tmplCache.LoadOrStore(input, tmpl); !loaded {
			v.tmplCount.Add(1)
		}
	}
	return tmpl, nil
}

// buildContext 构建模板上下文
// templateTime 模板上下文里的时间命名空间
//
// 用结构体而非 map：`{{.Time.Unix}}` 对结构体字段同样有效，
// 但每个请求能省下一次小 map 分配
type templateTime struct {
	Unix      int64
	Timestamp int64
	Now       time.Time
}

// maxPooledBufferBytes 归还池里的渲染结果上限
//
// 超过这个体积的缓冲留在池里等于变相泄漏：压测里偶发的大响应体会
// 把池中的 buffer 永久撑大
const maxPooledBufferBytes = 64 << 10

var (
	// resolveBufferPool 渲染结果缓冲
	resolveBufferPool = sync.Pool{New: func() any { return new(bytes.Buffer) }}
	// resolveContextPool 模板上下文 map
	resolveContextPool = sync.Pool{New: func() any {
		m := make(map[string]any, 16)
		return &m
	}}
)

// fillContext 就地填充模板上下文（复用 map，避免每请求一次分配）
//
// 时间只取一次 now：原先 Unix / Timestamp / Now 各调用一次 time.Now，
// 同一份上下文里三个时间可能横跨毫秒边界，既多一次系统调用也不自洽
func (v *VariableResolver) fillContext(ctx map[string]any) {
	now := time.Now()
	ctx["Env"] = envMap()
	ctx["Variables"] = v.variables
	ctx["Seq"] = v.sequence.Add(1)
	ctx["Time"] = templateTime{Unix: now.Unix(), Timestamp: now.UnixMilli(), Now: now}
}

// envCache 环境变量快照
//
// 原先每次解析模板都遍历 os.Environ 并重建 map：环境变量几十项时单次就是
// 数十次分配，而压测期间环境基本不变，完全可以只读一次
var envCache atomic.Pointer[map[string]string]

// envMap 获取环境变量映射（进程内缓存）
func envMap() map[string]string {
	if cached := envCache.Load(); cached != nil {
		return *cached
	}
	snapshot := loadEnvMap()
	// 并发首次调用可能重复构建一次，CompareAndSwap 保证只有一个生效，代价可忽略
	envCache.CompareAndSwap(nil, &snapshot)
	return *envCache.Load()
}

// ResetEnvCache 清空环境变量缓存
//
// 运行期调用 os.Setenv 之后需要重新读取 {{.Env.X}} 时使用；压测场景一般不需要
func ResetEnvCache() {
	envCache.Store(nil)
}

// loadEnvMap 遍历进程环境变量构建映射
func loadEnvMap() map[string]string {
	entries := os.Environ()
	env := make(map[string]string, len(entries))
	for _, e := range entries {
		key, val := splitEnv(e)
		env[key] = val
	}
	return env
}

// splitEnv 分割环境变量字符串
func splitEnv(e string) (string, string) {
	for i := 0; i < len(e); i++ {
		if e[i] == '=' {
			return e[:i], e[i+1:]
		}
	}
	return e, ""
}

// ResolveToInt 解析为整数
func (v *VariableResolver) ResolveToInt(input string) (int, error) {
	resolved, err := v.Resolve(input)
	if err != nil {
		return 0, err
	}
	return strconv.Atoi(resolved)
}

// ResolveToBool 解析为布尔值
func (v *VariableResolver) ResolveToBool(input string) (bool, error) {
	resolved, err := v.Resolve(input)
	if err != nil {
		return false, err
	}
	return strconv.ParseBool(resolved)
}
