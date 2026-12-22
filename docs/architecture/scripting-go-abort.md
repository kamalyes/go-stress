# Go 脚本引擎中断机制修复方案

> 状态：已实现并验证
> 代码：`pkg/scripting/golang/{golang.go,instrument.go,symbols.go,goexport.go}`、`pkg/scripting/abort.go`
> 关联：[脚本引擎实现](../../pkg/scripting/README.md#8-中断与超时)、[脚本钩子使用手册](../guides/scripting.md)

## 1. 问题

Go 脚本由 yaegi 在 Go 协程里解释执行；yaegi 没有从外部终止解释执行的入口，下面三种写法会把压测进程拖进不可控状态：

| 脚本写法 | 现象 |
|:--|:--|
| `for {}` | 该 Worker 永久卡死，请求数不再增长，CPU 单核跑满 |
| 无限递归 | 栈持续增长，最终 OOM 或进程崩溃 |
| `time.Sleep` / 通道 / `select` | 协程停在等待上，超时返回后协程仍在，`-c` 越大泄漏越多 |

表现到报告里只有一句「压测跑不完」，根因埋在日志深处

## 2. 根因

- Go 语言没有「从另一个协程杀死目标协程」的能力，`runtime.Goexit` 只能由协程**自己**调用
- yaegi 的 `EvalWithContext` / `ExecuteWithContext` 超时后调用内部 `stop()`，但只在**通道操作**等少数节点检查 `done`，纯计算循环不会命中
- 因此外部超时最多让调用方返回，无法让解释器停止占用 CPU

结论：**必须在脚本代码里制造退出点**，并且退出动作不能被脚本捕获

## 3. 设计目标与约束

| 目标 | 约束 |
|:--|:--|
| 死循环 / 无限递归在超时后立刻停止 | 不能引入 cgo |
| 停止后协程回收，不能残留 | 不能为 Go 引擎默认起子进程 |
| 脚本 `recover()` 不能吞掉中断 | 保持热路径微秒级开销 |
| 阻塞等待不允许出现 | 兼容现有 `Engine` / `Session` 接口 |
| 错误能在启动阶段暴露 | 与 Lua / JS / exec 的失败语义一致 |

## 4. 备选方案对比

| 方案 | 能否打断循环 | 能否回收协程 | 代价 | 结论 |
|:--|:--:|:--:|:--|:--|
| `EvalWithContext` + `stop()` | ❌ 纯计算不检查 | ❌ | 零 | 不满足 |
| 超时后丢弃解释器 | ❌ | ❌ | 零 | 只解决状态污染，不解决 CPU |
| panic 哨兵 + 检查点 | ✅ | ✅ | 低 | `recover()` 可吞，不够硬 |
| **检查点 + `runtime.Goexit`** | ✅ | ✅ | 低 | **采用** |
| AST 拒绝阻塞原语 | — | — | 低 | **采用**，补齐阻塞缺口 |
| 每个脚本起子进程 | ✅（杀进程） | ✅ | 高（进程数 = 并发） | 作为 exec 引擎的路线，不给 Go 默认用 |

## 5. 方案总览

两件事同时成立，才叫「可中断」：

1. **脚本不可能阻塞**：编译期拒绝 `time.Sleep`、`time.After` / `Tick`、通道、`select`、`go` 语句
2. **循环与递归有退出点**：每个函数入口与循环体注入 `rt.CheckAbort(key)`，超时后信号置位，下一次经过检查点执行 `runtime.Goexit`

```mermaid
flowchart LR
    A[配置 script.engine=go] --> B[Compile: 语法校验]
    B --> C{拒绝阻塞原语?}
    C -->|有| D[启动失败<br/>不满足可中断约束]
    C -->|无| E[注入 CheckAbort]
    E --> F[每个 Worker 懒建解释器]
    F --> G[Run: 请求/响应/Tick 钩子]
    G --> H{超时或取消?}
    H -->|否| I[正常返回]
    H -->|是| J[AbortScript 置位信号]
    J --> K[脚本下一检查点 Goexit]
    K --> L[协程回收 + 注销信号 + 重建解释器]
```

## 6. 详细设计

### 6.1 编译期：拒绝阻塞原语

`pkg/scripting/golang/instrument.go` 在注入检查点之前先做 AST 扫描，命中即返回错误，由 `Engine.Compile` 在启动阶段报出：

| AST 节点 / 调用 | 拒绝原因 |
|:--|:--|
| `*ast.GoStmt` | 子协程不受检查点控制，等于绕过中断 |
| `*ast.SelectStmt` | 可以永久阻塞 |
| `*ast.ChanType`、`*ast.SendStmt`、`token.ARROW` | 通道收发可以永久阻塞 |
| `time.Sleep` / `After` / `AfterFunc` / `Tick` / `NewTimer` / `NewTicker` | 阻塞或返回通道 |

`time` 包的引用名通过 import 表解析，别名导入（`tm "time"`）同样能识别

错误示例：

```text
Go 脚本 [script.request] 不满足可中断约束: 不允许 time.Sleep：脚本必须同步且可中断，阻塞等待请改用后置处理器或外部系统
```

### 6.2 编译期：注入检查点

注入点共四类，覆盖「循环」与「递归」两种失控形态：

- `*ast.FuncDecl`：普通函数入口
- `*ast.FuncLit`：匿名函数入口
- `*ast.ForStmt`：`for` 循环体开头
- `*ast.RangeStmt`：`range` 循环体开头

注入前后对比：

```go
// 原脚本
func Request(c *rt.GoContext) error {
	for i := 0; i < n; i++ {
		sum += i
	}
	return nil
}

// 注入后（示意）
func Request(c *rt.GoContext) error {
	rt.CheckAbort("script.request#3#1")
	for i := 0; i < n; i++ {
		rt.CheckAbort("script.request#3#1")
		sum += i
	}
	return nil
}
```

约束与注意：

- 脚本必须**具名导入** `github.com/kamalyes/go-stress/pkg/scripting`（钩子签名本来就需要 `*rt.GoContext`），`_` / `.` 导入会在启动时报错
- 注入后的源码用于求值，运行期报错行号可能相对原脚本偏移，排错以函数名与错误文本为准
- 每次循环多一次 `sync.Map` 读 + 原子读，签名类脚本在微秒级

### 6.3 运行期：中断信号与 key

`scripting.AbortSignal` 是布尔信号，存放在全局 `sync.Map`：

```go
// pkg/scripting/abort.go
type AbortSignal struct{ aborted atomic.Bool }

func RegisterAbortSignal(key string) *AbortSignal
func AbortScript(key string) bool
func UnregisterAbortSignal(key string)

func CheckAbort(key string) {
	if signal 已置位 {
		runtime.Goexit()
	}
}
```

key 由三段组成：`脚本作用域#Session编号#解释器重建序号`

- 带 Session 编号：不同 Worker 互不干扰
- 带重建序号：超时后同名脚本会重建解释器并重新注册信号，旧协程退出时不会误删新信号

### 6.4 运行期：`runtime.Goexit` 而不是 panic

| 方式 | `recover()` 能否拦住 | 协程是否回收 |
|:--|:--:|:--:|
| `panic(abortPanic{})` | 能（脚本可显式 recover） | 不一定 |
| `runtime.Goexit()` | **不能**（recover 返回 nil） | **一定** |

Goexit 会正常执行已注册的 defer，因此脚本里清理逻辑、日志照样执行，只是无法阻止退出

### 6.5 调用与收尾时序

`Session.invoke` 用「独立协程 + done channel」区分三种收尾：

```mermaid
sequenceDiagram
    participant W as Worker
    participant S as Session.invoke
    participant G as 脚本协程
    participant T as Timer/ctx

    W->>S: Run(ctx, hook, timeout)
    S->>G: go fn(c)
    S->>T: 启动 timeout 计时
    alt 正常返回
        G-->>S: errCh <- err
        S-->>W: 返回结果
    else 超时 / 取消
        T-->>S: 触发
        S->>S: AbortScript(key) + drop 解释器
        S-->>W: 返回超时错误
        G->>G: 循环下一次迭代命中 CheckAbort
        G->>G: runtime.Goexit
        G-->>S: defer close(done)
        S->>S: 注销 AbortSignal
    end
```

要点：

- `done` 先注册、最后执行：正常返回、panic、Goexit 三种路径都会关闭
- `errCh` 缓冲 1：中断后协程写结果不会阻塞
- 信号必须等 `done` 关闭后再注销：提前注销会让失控协程在检查点找不到信号继续跑
- 万一 `done` 一直未关闭，`interruptGrace`（10s）兜底注销，避免注册表随超时次数增长

### 6.6 解释器重建

超时后该脚本的解释器状态不可信（可能停在任意帧），因此整份丢弃：

- `drop` 删除该脚本的 `runtimes` / `failures` 缓存
- 下一次执行重新建解释器、重新求值
- 脚本持续超时意味着反复付解释成本，应优先修脚本而不是调大 `timeout`

## 7. 失败模式与边界

| 场景 | 行为 |
|:--|:--|
| 脚本 `recover()` 包住死循环 | 无效，Goexit 不受 recover 影响，协程照样退出（有单测覆盖） |
| 脚本尝试 `time.Sleep` / 通道 / `select` / `go` | 启动阶段失败，不会进入压测 |
| 脚本普通 panic | 被 `recover` 捕获，转成该请求失败原因，解释器保留 |
| 轮次结束导致 ctx 取消 | 同超时路径，置位信号后回收，不记为脚本故障 |
| 脚本自己调用 `runtime.Goexit` | `runtime` 不在白名单，无法导入 |
| 注入导致行号偏移 | 已知限制，文档与错误文本中给出函数名 |

## 8. 兼容性与配置

- 无新增开关：`engine: go` 默认具备该机制
- 阻塞原语从「运行期不可控」变为「启动期报错」，属于有意的行为收紧
- `timeout` 语义不变：单个钩子执行上限，默认 100ms
- 错误文本统一带 `Go 脚本 [作用域] 阶段` 前缀，便于从报告错误聚合里定位

## 9. 测试与验收

### 单测（`pkg/scripting/golang/golang_test.go`）

| 用例 | 断言 |
|:--|:--|
| 死循环 | 50ms 超时返回，耗时 < 1s，协程数回落到基线 |
| 无限递归 | 同上，在函数入口检查点终止 |
| `defer recover()` + 死循环 | 仍被中断，证明 recover 吞不掉 |
| 中断后继续执行 | 同一 Session 下一个正常脚本成功 |
| 有界循环 | 结果不变（`sum = 25`），检查点不影响语义 |
| `time.Sleep` / 通道 / `select` / `go` / `time.Tick` | `Compile` 返回「不满足可中断约束」 |
| `_` 导入 `pkg/scripting` | 启动阶段报错 |

### 端到端

- `internal/testutil/testserver/examples/go-sign.yaml`：Go 签名脚本示例；脚本需具名导入 `github.com/kamalyes/go-stress/pkg/scripting`
- 带 `time.Sleep(1s)` 的脚本：启动阶段失败，进程不进入压测
- 带 `for {}` 的脚本：每条请求按超时失败，进程正常结束

## 10. 性能影响

| 项 | 影响 |
|:--|:--|
| 检查点 | 每次循环一次 `sync.Map` 读 + 原子读，签名脚本可忽略 |
| 注入成本 | 启动阶段一次 AST 改写，与请求数无关 |
| 超时重建 | 每次超时重建解释器，持续超时会明显变慢（属错误配置） |
| 阻塞拒绝 | 零运行时开销 |

## 11. 关联代码

| 文件 | 内容 |
|:--|:--|
| `pkg/scripting/abort.go` | `AbortSignal` 注册表、`CheckAbort`（Goexit） |
| `pkg/scripting/golang/instrument.go` | 阻塞原语拒绝、检查点注入、import 别名解析 |
| `pkg/scripting/golang/golang.go` | `Compile` 预检、Session 生命周期、`invoke` / `interrupt` |
| `pkg/scripting/golang/symbols.go` | 导出 `CheckAbort` 与全部模板函数 |
| `pkg/scripting/golang/goexport.go` | 模板函数名到 Go 导出名映射 |
| `pkg/scripting/README.md` | 引擎实现总览 |
| `docs/guides/scripting.md` | 使用方式与限制 |
