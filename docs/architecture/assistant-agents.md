# 工具循环与子 agent

主线模型只有一套上下文：它适合推进任务，不适合在一个子问题上读二十个文件`task` 工具把这类工作派给子 agent，子 agent 有自己的工具白名单、步数上限和超时，结论回填后主线继续这一篇讲清工具循环、`task` 协议、并发与过程可视化；整体定位见 [助手模块架构](assistant.md)，图见 [助手结构图](../uml/assistant.md)

## 1. 为什么要有子 agent

| 问题 | 不用子 agent | 用子 agent |
|---|---|---|
| 主线上下文 | 每次搜索、读文件、跑命令都堆在主线，很快被细节占满 | 过程留在子 agent 内部，只有结论回填 |
| 工具权限 | 所有工具对所有步骤开放 | 按角色收窄：探索只读、运维只碰 `ops_*` |
| 失败隔离 | 一个命令卡住拖死整轮 | 单角色 3 分钟超时，失败只影响这一张卡片 |
| 并行 | 串行做多件独立的事 | 同一轮派多个角色，并发跑 |

## 2. `task` 工具协议

`task` 是**虚拟工具**：不注册在 `mcp.Server`，定义由助手在每轮动态追加（`taskToolDef`），`callTool` 里按名字拦截，转给 `runSubAgent`这样 MCP 客户端看不到它，子 agent 也无法再派生，天然防递归

| 参数 | 必填 | 说明 |
|---|---|---|
| `role` | 是 | 角色名，大小写不敏感；未知角色会返回可用清单 |
| `task` | 是 | 要完成的具体任务与验收标准 |
| `context` | 否 | 已知上下文：文件路径、报错、期望行为 |

工具描述里会直接列出可用角色，模型不用猜参数校验失败不抛异常，而是把错误文本当作工具结果回填，让模型自己纠正

## 3. 角色注册表

内置四个稳定角色（`agent/roles.go`），顺序即注册顺序：

| 角色 | 展示名 | 工具白名单 | 步数 | 适用 |
|---|---|---|---|---|
| `explore` | 代码探索 | `workspace_grep` `workspace_read` `workspace_list` `shell_run` | 6 | 定位文件、函数、配置项 |
| `coder` | 编码实现 | `workspace_read` `workspace_write` `workspace_edit` `workspace_list` `workspace_grep` `shell_run` | 10 | 小范围改代码并跑构建测试 |
| `reviewer` | 代码评审 | `workspace_grep` `workspace_read` `workspace_list` `shell_run` | 8 | 正确性、并发、错误处理、安全、测试缺口 |
| `ops` | 运维排查 | 10 个 `ops_*` + `shell_run` | 8 | k3s、网络、DNS、系统指标只读排查 |

白名单为空表示继承父会话全部工具（内置角色都显式给了白名单）注册表支持 `Register` 覆盖同名角色，方便以后从配置加载

## 4. Runner 执行模型

`agent.Runner` 只做四件事：限并发、控步数、控时长、把过程抛出去

| 维度 | 规则 | 位置 |
|---|---|---|
| 并发 | 信号量通道，默认 3；`NewRunner(0)` 用默认值 | `defaultConcurrency` |
| 超时 | 单次子任务 3 分钟，超过请求上限也回落到 3 分钟 | `defaultTimeout` |
| 步数 | `Request.MaxSteps` > 角色 `MaxSteps` > 默认 8 | `defaultMaxSteps` |
| 工具定义 | 按角色白名单过滤，并强制排除 `task` 自身 | `toolDefs` |
| 工具结果 | 回填子 agent 模型前截断到 8000 字符 | `maxToolOutput` |
| 温度 | 固定 0.2，子任务要稳定不要发散 | `runner.go` |

结果结构 `Result` 会作为 `task` 工具的返回值进入父会话：

```json
{
  "role": "explore",
  "answer": "结论正文",
  "steps": 3,
  "tool_calls": 2,
  "elapsed_ms": 4120,
  "error": "达到 6 步上限，结论可能不完整"
}
```

`error` 非空时 `task` 以「工具失败」的形式回填（`isErr=true`），父模型能看见原因并决定重试或换角色

## 5. 两种派发方式

```mermaid
flowchart LR
    subgraph ModelDispatch["模型派发"]
        M["主线模型"] -->|"tool_call: task"| C["callTool 拦截"]
        C --> R1["runSubAgent"]
    end
    subgraph Explicit["显式派发"]
        U["用户选角色"] -->|"请求体 role"| E["runExplicitAgent"]
        E --> R2["Runner"]
    end
    R1 --> Runner["agent.Runner"]
    R2 --> Runner
    Runner --> Result["结构化结果"]
    Result --> Parent["回填父会话"]
```

| | 模型派发 | 显式派发 |
|---|---|---|
| 触发 | 模型决定调用 `task` | 用户在输入框「+」菜单选角色，请求带 `role` |
| 主线 | 主线模型继续参与，收到结论后组织回答 | 主线不参与，角色结论直接作为本轮答案 |
| 事件 | `tool_start` → `agent_*` → `tool_end` | 只有 `agent_*`，最后 `done` |
| 卡片 | 挂在 `task` 工具卡上 | 新建一张角色卡片 |
| 退出 | 输入框角色胶囊点 × | 同左 |

显式派发适合「我明确要 reviewer 审一遍」；模型派发适合「顺手把探索拆出去」

## 6. 过程回传

`Runner` 不依赖 `assistant` 包，用自己定义的 `TraceEvent` 往外抛，由 `agentTracer` 翻成 SSE：

| TraceEvent.Kind | Status | 转成 | 前端表现 |
|---|---|---|---|
| `start` | — | `agent_start` | 建卡片，显示任务与角色徽章 |
| `model` | `end` | `agent_step` | 时间线一行「第 N 步决策 + 耗时」 |
| `tool` | `start` | `agent_step` | 时间线出现「工具名 + 参数摘要」，状态转圈 |
| `tool` | `end` | `agent_step` | 同一条补上耗时与成败，失败带错误 |
| `end` | — | `agent_end` | 卡片收起，头部显示总步数、工具次数、耗时与结论 |

约定：

- `seq` 在每个子 agent 内自增，前端拿它当列表 key，start/end 两条事件合并成同一行
- `AgentID` 就是父会话里 `task` 的 `tool_call.id`；显式派发时生成 `agent_<n>`
- `end` 用 defer 发：正常结束、报错、超时都会到，前端不会永远转圈

## 7. 并发与保序

`runSession` 在派发前就把每条调用的 ID 与参数准备好，然后判断是否并发：

- **只对「整轮都是 `task`」并发**其他工具可能改文件、抢端口，并发语义不明确，保持串行
- 每个 goroutine 一个 `emit` 锁，保证 SSE 帧完整；`tool_end` 谁先完成谁先推，前端卡片各自独立
- 回填 `messages` 时按模型给出的调用顺序排，避免 `tool_call_id` 与结果错位
- 并发上限在 Runner 里：同一轮派 5 个角色，第 4、5 个会在信号量上排队，而不是把机器打满

## 8. 已知边界

| 边界 | 现状 | 影响 |
|---|---|---|
| 不能嵌套 | 子 agent 的工具定义里排除了 `task` | 复杂任务只能拆一层 |
| 无授权入口 | 子 agent 触发的授权会走父会话同一条 SSE，等待用户裁决 | 超过 120 秒按拒绝处理 |
| 上下文不继承 | 只传 `task` + `context`，不传父会话历史 | 任务描述要写清验收标准 |
| 显式派发无主线 | 角色结论直接作为答案，不再二次总结 | 需要统筹时用模型派发 |
| 结果不落盘 | 会话只存最终答案与统计 | 刷新后卡片不恢复，属展示态 |

## 9. 排错

| 现象 | 先查 |
|---|---|
| 卡片不出现 | 模型是否真的调了 `task`（看 `tool_start.name`）；显式派发看请求体 `role` 是否拼错 |
| 卡片一直转 | `agent_end` 是否到达；Runner 是否卡在信号量（并发槽）或 3 分钟超时 |
| 时间线为空 | `Trace` 是否接上（`emitFromContext` 只在 SSE 会话里存在，单元测试里为 nil） |
| 步数虚高 | 角色 `MaxSteps` 是否被 `Request.MaxSteps` 覆盖 |
| 结论不完整 | 结果里的 `error` 是否写着「达到 N 步上限」 |
