# scripting：脚本引擎子系统

面向「要改脚本引擎、要加新语言、要排查脚本问题」的读者使用方式与配置示例见 [脚本钩子使用手册](../docs/guides/scripting.md)，这里讲**实现**：接口契约、四个引擎各自怎么跑、中断机制、模板函数桥，以及怎么接第五种语言

## 目录

- [1. 设计目标](#1-设计目标)
- [2. 目录与文件职责](#2-目录与文件职责)
- [3. 核心接口](#3-核心接口)
- [4. 注册与装配](#4-注册与装配)
- [5. 运行上下文与变量](#5-运行上下文与变量)
- [6. 模板函数桥](#6-模板函数桥)
- [7. 各引擎实现](#7-各引擎实现)
- [8. 中断与超时](#8-中断与超时)
- [9. 错误语义](#9-错误语义)
- [10. 并发、资源与性能](#10-并发资源与性能)
- [11. 扩展一个新引擎](#11-扩展一个新引擎)
- [12. 测试](#12-测试)
- [13. 已知限制](#13-已知限制)
- [14. 相关文档](#14-相关文档)

## 1. 设计目标

| 目标 | 落地方式 |
|:--|:--|
| 多语言，但核心不引入 cgo | Lua / JS / Go 用纯 Go 解释器内置，Python 等经外部进程插件接入 |
| 脚本能力与模板函数一致 | 直接复用 `config.VariableResolver` 的 FuncMap，不维护第二份实现 |
| 编译一次、并发复用 | `Engine.Compile` 在启动阶段完成，编译产物跨 Worker 共享 |
| 每请求开销可控 | 每个 Worker 只持一份运行态，请求之间不重建 VM / 解释器 |
| 失控脚本不能拖死压测 | 四引擎都有超时与中断手段，错误并入本次请求失败原因 |
| 安全边界清晰 | 不给文件、网络、进程能力，只给「算值」需要的函数 |

## 2. 目录与文件职责

| 路径 | 职责 |
|:--|:--|
| `scripting.go` | 核心类型与接口、引擎注册表、`GoContext`、`CloneRequest` |
| `abort.go` | 协作式中断信号注册表（Go 引擎检查点依赖它） |
| `helpers.go` | 脚本专用补充函数：`HMACSHA256`、`JSONPath` |
| `template.go` | 模板函数桥：`TemplateFuncList` / `Invoke` / 参数转换 / `NormalizeValue` |
| `template_test.go` | 函数清单、参数转换、时间字符串解析的测试 |
| `all/all.go` | 以副作用导入注册全部内置引擎 |
| `lua/` | gopher-lua 引擎：`lua.go` 运行态、`helpers.go` 函数绑定 |
| `js/` | goja 引擎：`js.go` 运行态、`helpers.go` 函数绑定 |
| `golang/` | yaegi 引擎：`golang.go` 运行态、`instrument.go` 检查点注入、`symbols.go` 符号导出、`goexport.go` 命名映射 |
| `execscript/` | 外部进程插件引擎：JSON 行协议 + `python/runner.py` |

## 3. 核心接口

```go
type Program interface {
	Source() string
}

type SessionOptions struct {
	Logger  logger.ILogger
	Statics map[string]string // 配置级静态变量，作为脚本里 vars 的初始值
	Command []string          // exec 引擎的启动命令
	Env     map[string]string // exec 引擎的附加环境变量
}

type Session interface {
	Run(ctx context.Context, program Program, timeout time.Duration,
		vars map[string]string, req *Request, resp *Response) error
	Close()
}

type Engine interface {
	Name() string
	Compile(scope, source string) (Program, error)
	NewSession(opts SessionOptions) Session
}
```

调用关系：

```mermaid
sequenceDiagram
    participant W as Worker
    participant R as ScriptRunner（executor）
    participant E as Engine
    participant S as Session

    Note over R: 启动阶段（每个 script 一次）
    R->>E: Compile(scope, source)
    E-->>R: Program（跨 Worker 共享）

    Note over W: 每个请求
    W->>R: HooksFor(apiCfg)
    R-->>W: scriptHooks{engine, program, timeout}
    W->>S: Run(ctx, program, timeout, vars, req, resp=nil)
    S-->>W: 改写后的 req 与 vars
    W->>S: Run(ctx, program, timeout, vars, req, resp)
    S-->>W: 改写后的 vars
```

约定：

- `resp == nil` 表示请求阶段，非 nil 表示响应阶段
- `Program` 只暴露源码用于去重与错误信息，具体形态由引擎定义（Lua 的 `*Hook`、JS 的 `*Hook`、Go 的 `*Script`、exec 的 `*Program`）
- `Session` 只在单个 Worker 的协程上使用，实现**不需要考虑并发**；不同 Worker 各持一份，天然隔离
- `Engine.Compile` 必须把语法错误在启动阶段报出（exec 例外：外部语言语法只有运行时知道）

## 4. 注册与装配

引擎通过 `init()` 注册：

```go
func init() { scripting.Register(Engine{}) }
```

`scripting/all/all.go` 以副作用导入把四个内置引擎装进注册表，`executor` 只需导入这一个包：

```go
import _ "github.com/kamalyes/go-stress/pkg/scripting/all"
```

配置到执行的链路：

1. `config.ScriptConfig` 声明 `engine` / `timeout` / `request` / `response`
2. `executor.NewScriptRunner` 在启动阶段按「顶层 + 各 API」合并配置，调用 `Engine.Compile`
3. 引擎名未知时直接启动失败，错误里带可用引擎列表（`scripting.MustLookup`）
4. `Worker` 按「引擎 + 启动命令 + 环境变量」懒创建 `Session`，Worker 结束时统一 `Close`

配置合并规则（`config.MergeScript`）：

- 字段级覆盖：API 没写的 `request` / `response` 沿用顶层
- API 显式切换 `engine` 时不回退顶层源码，避免把 Lua 当 JS 跑
- `exec.command` 整体覆盖，`exec.env` 按键合并
- 超时 API 级优先，最后回落到请求钩子的 `DefaultScriptTimeout`（100ms）；后台保活 `on_tick` 未显式配置时用 `DefaultTickTimeout`（5s）

编译结果缓存键是 `engine + request + response + timeout + command`，同一份源码在多个 API 间只编译一次；编译失败同样缓存，避免每个请求重复报错

## 5. 运行上下文与变量

脚本看到的三张表：

| 名称 | 请求阶段 | 响应阶段 | 说明 |
|:--|:--:|:--:|:--|
| `vars` | 读写 | 读写 | 变量表（静态变量、CSV、提取变量） |
| `req` | 读写 | 只读 | method / url / headers / body |
| `resp` | — | 只读 | status / headers / body / duration_ms |

变量写回规则（四个引擎一致）：

1. 脚本删掉的键（`nil` / `undefined` / `del`）从变量表移除
2. 静态变量没改就跳过，避免每请求把一份配置拷进变量表
3. 其余键按脚本里的值写回

> Go 脚本通过 `GoContext` 操作：`c.Get` / `c.Set` / `c.Del` / `c.SetHeader` / `c.Log`，字段 `c.Req`、`c.Resp` 直接可读，请求阶段可写

静态变量在 `SessionOptions.Statics` 里传入（由 `ScriptRunner` 把 `config.Variables` 统一转成字符串），脚本里直接 `vars.app_secret` 读取

## 6. 模板函数桥

脚本函数与 `{{函数}}` 模板**同名同集合**，来源是 `config.VariableResolver.FuncMap()`，脚本侧不复制实现

核心 API：

```go
// 79 个模板函数（排除 var），按名排序
list := scripting.TemplateFuncList()

// 反射调用：参数按目标类型转换，返回值去掉末尾 error
results, err := fn.Invoke([]any{"2026-05-06T10:30:00Z", "2006-01-02"})

// 返回值整理：time.Time -> RFC3339 字符串、uint64 -> int64、[]string -> []any
value := scripting.NormalizeValue(results[0])
```

参数转换规则（`convertArg`）：

| 目标类型 | 接受的脚本值 |
|:--|:--|
| `string` | 字符串 |
| `int` / `int64` / 各宽度整数 | 整数、整数值的浮点数（非整数会报错） |
| `float64` | 数字 |
| `bool` | 布尔值 |
| `[]string` | 字符串数组 |
| `time.Time` | RFC3339 字符串（`now()` 的返回值就是这种形态） |
| `interface{}` | 原样透传 |

对齐范围：

- 模板函数 78 个：时间、随机、字符串、哈希编码、数学、环境与条件
- 脚本专用 3 个：`log` / `hmacSHA256` / `jsonPath`（模板没有 HMAC 与 JSON 取值，签名场景必需）
- `var` 不暴露：脚本直接读 `vars` 表

命名规则：

- Lua / JS / exec：与模板完全一致，如 `randomInt(1, 100)`
- Go：导出名符合 Go 规范，`randomInt` → `rt.RandomInt`、`md5` → `rt.MD5`、`localIP` → `rt.LocalIP`，映射在 `golang/goexport.go`

新增模板函数时不需要改脚本引擎：`FuncMap` 加一项，四个引擎自动获得同名能力（Go 侧导出名由 `goExportName` 推导）

## 7. 各引擎实现

### Lua（`lua/`）

| 项 | 实现 |
|:--|:--|
| 编译器 | `gopher-lua`，`Compile` 用临时 LState 解析出 `FunctionProto` 后立即关闭 |
| 运行态 | 每个 Worker 一个 `*LState`，编译产物用 `NewFunctionFromProto` 实例化一次并缓存 |
| 沙箱 | 只开 `base` / `table` / `string` / `math`；移除 `dofile` / `loadfile` / `load` / `loadstring` / `require` / `module` / `collectgarbage` / `newproxy` / `package` |
| 超时 | `L.SetContext(ctx)`，gopher-lua 逐指令检查 ctx，纯 `while true do end` 也能中断 |
| 日志 | `log` / `print` 都写到工具日志 |

### JavaScript（`js/`）

| 项 | 实现 |
|:--|:--|
| 编译器 | `goja.Compile`，`goja.Program` 不可变，可跨 Runtime 共享 |
| 运行态 | 每个 Worker 一个 `goja.Runtime` |
| 作用域 | 源码在编译期包一层 IIFE：goja 的顶层 `let` / `const` 落在全局词法环境，不包的话同一份脚本第二次执行会报 already declared |
| 沙箱 | goja 默认没有 `require` / `fs` / `os`，不额外注入宿主能力 |
| 超时 | 定时器到点统一 `vm.Interrupt`（报「脚本执行超时」），`ctx` 只表达上游取消，两者不抢同一个 deadline；执行结束后再校验上下文终态，脚本阻塞在 `http()` 时超时也不会丢失；执行前后 `ClearInterrupt` 防残留 |

### Go（`golang/`）

| 项 | 实现 |
|:--|:--|
| 编译期 | `go/parser` 语法校验 + 阻塞原语拒绝 + 检查点注入预演，错误带 `script.request` 作用域 |
| 运行态 | yaegi 解释器按**脚本**各持一份（不同脚本的 package / import 名会互相冲突），懒创建 |
| 符号导出 | 注入 `GoContext` / `Request` / `Response` / `Phase` 常量 + 79 个模板函数 + `HMACSHA256` / `JSONPath` / `CheckAbort` |
| 标准库 | 从 `stdlib.Symbols` 中筛出 15 个包（fmt / strings / strconv / bytes / sort / errors / time / math / encoding/* / crypto/* / net/url），不整包 Use |
| 脚本形态 | 完整 Go 文件，按需实现 `func Request(c *rt.GoContext) error` 与 `func Response(c *rt.GoContext) error` |
| 约束 | 不允许 `time.Sleep` / 通道 / `select` / `go` 语句，启动阶段直接报错 |
| 中断 | 编译期注入协作式检查点，见下一节 |

脚本里可用的写法：

```go
package script

import (
	"strconv"

	rt "github.com/kamalyes/go-stress/pkg/scripting"
)

func Request(c *rt.GoContext) error {
	ts := strconv.FormatInt(rt.Timestamp(), 10)
	c.SetHeader("X-Timestamp", ts)
	c.SetHeader("X-Sign", rt.HMACSHA256(c.Get("app_secret"), c.Req.Body+ts))
	c.Set("last_ts", ts)
	return nil
}
```

### exec 插件（`execscript/`）

| 项 | 实现 |
|:--|:--|
| 编译器 | 只校验非空；外部语言语法由 runner 首次执行时回传 |
| 运行态 | 每个 Session 懒启动一个子进程，stdin / stdout 走 JSON 行协议 |
| 超时 | 到时杀掉进程并清空状态，下一次调用自动重启 |
| 缓冲 | 单行上限 8MB（`maxLineBytes`），关闭时等待 500ms 再 Kill |
| 日志 | runner 的 `logs` 逐条打 `🪄 exec 脚本:`，stderr 走 Debug |

协议（stdin / stdout 每行一个 JSON）：

```json
// go-stress -> runner
{"phase":"request","source":"...","vars":{},"req":{"method":"GET","url":"http://x","headers":{},"body":""},"resp":null}
// runner -> go-stress
{"vars":{},"req":{"method":"GET","url":"http://x","headers":{},"body":""},"logs":[],"error":""}
```

字段语义：

- `vars` 缺失表示「脚本没改变量」，`{}` 表示清空
- `req` 省略 / null 表示不改请求；给了就整份写回；`headers` 为 null 时保留原请求头
- `error` 非空时不同步 `vars` / `req`，本条钩子按失败处理
- 动态语言里 `vars["n"] = 1` 这类非字符串值按 JSON 标量宽松转成字符串

`python/runner.py` 仅用标准库实现同一套 79 个模板函数 + `log` / `hmacSHA256` / `jsonPath`，换 Ruby / Node 只需按协议实现一个 runner

## 8. 中断与超时

| 引擎 | 手段 | 纯 `for{}` | 阻塞调用（Sleep / 通道） |
|:--|:--|:--:|:--:|
| Lua | gopher-lua ctx 逐指令检查 | ✅ | ❌ |
| JS | goja `Interrupt` | ✅ | ❌（Go 内建函数不可打断） |
| Go | 协作式检查点 + 编译期禁用阻塞原语 | ✅ | ✅（根本不允许出现） |
| exec | 杀进程 | ✅ | ✅ |

JS 的 `Interrupt` 只在 JS 指令边界生效：脚本阻塞在 `http()`、`sleep()` 这类 Go 函数里时，中断不会立刻落下。引擎会在调用返回后再校验上下文终态，超时仍体现为「脚本执行超时」，不会把被掐断的钩子当成成功。

Go 引擎的检查点机制：

1. `instrument` 先拒绝阻塞原语：`time.Sleep` / `time.After` / `time.Tick` / 通道类型与收发 / `select` / `go` 语句，启动阶段直接报错
2. 再给每个 `FuncDecl` / `FuncLit` / `ForStmt` / `RangeStmt` 的入口插入 `rt.CheckAbort("<key>")`
3. `Session.evaluate` 为每个解释器生成唯一 key（`脚本名#SessionID#重建序号`）并注册 `AbortSignal`
4. 超时 / 取消时 `AbortScript(key)` 置位信号，脚本在下一次检查点执行 `runtime.Goexit`
5. `Goexit` 拦不住也吞不掉（`recover()` 拿到 nil），协程一定退出；`done` 关闭后引擎注销信号并丢弃解释器
6. 信号要等失控协程真正退出后再注销（`interruptGrace` 兜底 10s），否则协程会在检查点找不到信号继续跑

代价与约束：

- 检查点让每次循环多读一次原子信号，签名类脚本可忽略
- 脚本必须**具名导入** `scripting` 包（钩子签名本来就需要），`_` / `.` 导入会在启动时报错
- 注入后的源码行号可能与原脚本有偏移，运行期报错请以函数名与错误信息为准
- 脚本不能使用阻塞等待：需要「等一会儿再发」请用 `think_time`，需要外部依赖请用前后置处理器

## 9. 错误语义

| 场景 | 表现 |
|:--|:--|
| `Compile` 失败（Lua / JS / Go） | 启动失败，错误带 `script.request` / `apis[i].script.request` 作用域 |
| `request` 钩子失败 | 请求不发出，记一条失败（`recordProcessorFailure`），并标记该 API 失败 |
| `response` 钩子失败 | 该请求记为失败，错误与验证失败并列（`errors.Join`），已提取变量仍入库 |
| 轮次结束导致取消 | 响应钩子不执行，避免把取消误判为脚本故障 |
| exec 进程崩溃 / 超时 | 本条失败，下一次调用自动重启 |
| 引擎名未知 | 启动失败并列出已注册引擎 |

## 10. 并发、资源与性能

- **编译产物共享**：Lua `FunctionProto`、JS `goja.Program`、Go `*Script`、exec `*Program` 都是只读的，跨 Worker 共享
- **运行态隔离**：每个 Worker 一份 LState / Runtime / 解释器 / 子进程，Worker 结束统一 `Close`
- **懒创建**：没配置脚本时 `ScriptRunner` 不产生任何运行态；配置了也只在首次执行时创建
- **每请求开销**：构造 `vars` / `req` / `resp` 表 + 反射调用若干次，签名脚本在微秒级
- **exec 成本**：每个并发一个子进程，`-c` 很大时注意进程数与内存，必要时降低并发或改用内置引擎
- **Go 重建成本**：超时后解释器被丢弃，下一次请求重新求值，脚本持续超时应优先修脚本而不是调大 timeout

## 11. 扩展一个新引擎

1. 新建目录 `scripting/<lang>/`，实现 `Engine` 与 `Session`：

```go
package mylang

type Engine struct{}

func (Engine) Name() string { return "mylang" }

func (Engine) Compile(scope, source string) (scripting.Program, error) {
	// 编译 / 语法校验，失败时带上 scope
}

func (Engine) NewSession(opts scripting.SessionOptions) scripting.Session {
	// 每个 Worker 一份运行态
}

func init() { scripting.Register(Engine{}) }
```

2. 在 `scripting/all/all.go` 增加一行副作用导入
3. 绑定内置函数：遍历 `scripting.TemplateFuncList()`，按本语言的值类型调用 `Invoke`
4. 实现超时：有原生中断就用原生（参考 JS），没有就做协作式检查点（参考 Go）
5. 补测试：`Compile` 报错、请求改写、响应读取、变量删除、超时、沙箱、模板函数对齐
6. 更新 [使用手册](../docs/guides/scripting.md) 的引擎表与函数说明

## 12. 测试

```bash
GOWORK=off go test ./scripting/... -count=1
```

| 包 | 覆盖点 |
|:--|:--|
| `scripting` | 函数清单 78 个、参数转换、时间字符串解析 |
| `scripting/lua` | 请求改写、HMAC、变量删除、响应读取、静态变量、错误、超时、沙箱、函数对齐 |
| `scripting/js` | 同上 + `let` / `const` 重复执行、`require` 不可用 |
| `scripting/golang` | 语法错误、请求/响应、标准库白名单、检查点中断（死循环 / 无限递归 / 协程回收）、导出名映射、函数对齐 |
| `scripting/execscript` | 协议编解码、真实 python3 端到端、异常后复用、超时杀进程重启、函数对齐 |

四个引擎的真实压测验证见 `testserver/examples/{lua,js,go,python}-sign.yaml`

## 13. 已知限制

| 限制 | 说明 |
|:--|:--|
| Go 脚本不能阻塞 | `time.Sleep`、通道、`select`、`go` 语句在启动阶段直接被拒绝 |
| Go 检查点改变行号 | 注入后的源码用于求值，运行期报错行号可能与原脚本偏移 |
| exec 语法错误延迟暴露 | 外部运行时无法在启动阶段预检，首次执行才报 |
| exec 每 Worker 一进程 | 高并发下进程数等于并发数 |
| JS 顶层 `var` 被 IIFE 收拢 | 脚本间不共享全局变量，本来也不该依赖 |
| `env` 对脚本可见 | 与模板一致，若担心密钥外泄请用 `variables` 传值 |

## 14. 相关文档

- [脚本钩子使用手册](../docs/guides/scripting.md)：配置、四个引擎写法、示例
- [Go 中断机制修复方案](../docs/architecture/scripting-go-abort.md)：问题根因、方案取舍、设计细节与验收
- [变量函数](../docs/guides/variables.md)：79 个模板函数清单
- [配置文件](../docs/guides/config.md)：`script` 段与前后置处理器
- [整体架构](../docs/architecture/overview.md)：脚本钩子在执行面中的位置
