# 工具循环与子 agent

主线模型只有一套上下文，适合推进任务，不适合在一个子问题上读二十个文件
`task` 工具把这类工作派给子 agent：子 agent 有自己的工具白名单、步数、超时、token 预算与模型角色，结论回填后主线继续
整体定位见 [助手模块架构](assistant.md)，图见 [助手结构图](../uml/assistant.md)

## 1. 为什么要有子 agent

| 问题 | 不用子 agent | 用子 agent |
|---|---|---|
| 主线上下文 | 搜索、读文件、跑命令都堆在主线，很快被细节占满 | 过程留在子 agent 内部，只回填结论 |
| 工具权限 | 所有工具对所有步骤开放 | 按角色收窄：探索只读、运维只碰 `ops_*` |
| 失败隔离 | 一条命令卡住拖死整轮 | 单任务 3 分钟超时，失败只影响该卡片 |
| 并行 | 串行做多件独立的事 | 同一轮派多个角色，并发执行 |
| 长任务 | 步数耗尽后只能草率收尾 | 压缩进展后续步，保留已完成工作 |

## 2. `task` 工具协议

`task` 是**虚拟工具**：不注册在 `mcp.Server`，由助手每轮动态追加定义，`callTool` 按名字拦截后交给 `runSubAgent`
因此 MCP 客户端看不到它，子 agent 的工具定义也强制排除 `task`，天然防递归

| 参数 | 必填 | 说明 |
|---|---|---|
| `role` | 是 | 角色名，大小写不敏感；未知角色返回可用清单 |
| `task` | 是 | 具体任务与验收标准 |
| `context` | 否 | 已知上下文：文件路径、报错、期望行为 |

参数校验失败不抛异常，而是把错误文本当工具结果回填，让模型自行纠正

## 3. 角色模型与配置

`agent.Role` 字段（`agent/roles.go`）：

| 字段 | 说明 |
|---|---|
| `name` | 小写字母/数字/连字符，`^[a-z0-9][a-z0-9-]{0,31}$` |
| `title`、`description` | 展示名与适用场景 |
| `system_prompt` | 角色系统提示词，必填 |
| `tools` | 工具白名单，空表示继承父会话全部工具 |
| `model` | 模型通道角色 `main` / `agent` / `embedding` 或通道自定义角色，空为默认 |
| `skills` | 执行时追加进系统提示词的技能名列表（`effectiveRole` 处理） |
| `max_steps` | 0-64，0 用 Runner 默认值 |
| `timeout_seconds` | 0-600 秒，0 用默认值 |
| `token_budget` | 单次子任务 token 预算，0 不限制 |
| `builtin` | 只读标记，内置角色可改可复制不可删 |

### 3.1 内置角色

| 角色 | 展示名 | 工具白名单 | 步数 | 适用 |
|---|---|---|---|---|
| `explore` | 代码探索 | `workspace_grep` `workspace_read` `workspace_list` `shell_run` | 12 | 定位文件、函数、配置项 |
| `coder` | 编码实现 | `workspace_read` `workspace_write` `workspace_edit` `workspace_list` `workspace_grep` `shell_run` | 16 | 小范围改代码并跑构建测试 |
| `reviewer` | 代码评审 | `workspace_grep` `workspace_read` `workspace_list` `shell_run` | 14 | 正确性、并发、错误处理、安全、测试缺口 |
| `ops` | 运维排查 | 10 个 `ops_*` + `shell_run` | 14 | k3s、网络、DNS、系统指标只读排查 |

### 3.2 角色存储与 API

- 存储：`~/.go-stress/agent-roles.json`，可用 `GO_STRESS_AGENT_ROLES` 覆盖
- 首次启动写入内置角色；升级时缺少的新内置角色自动补齐，已存在的以用户修改为准；内置角色字段可被覆盖但 `Builtin` 标记始终保留且不可删除
- 接口：`GET /api/v1/assistant/agents` 列表；`POST` 新增/更新（带 `copy_from` 时按复制处理，`name` 为目标名）；`DELETE ?name=` 或 body `{"name":...}` 删除自定义角色
- 校验：步数 0-64、超时 0-600 秒、token 预算非负、工具/技能名去重去空白、角色名规范化小写

## 4. Runner 执行模型

`agent.Runner` 负责限并发、控步数、控时长、控预算、续步压缩与过程回传（`agent/runner.go`）：

| 维度 | 规则 | 常量/位置 |
|---|---|---|
| 并发 | 信号量通道，默认 3；`NewRunner(0)` 用默认值 | `defaultConcurrency` |
| 步数 | `Request.MaxSteps` > 角色 `MaxSteps` > 默认 14 | `defaultMaxSteps` |
| 超时 | 请求 `Timeout` > 角色 `TimeoutSeconds` > 默认 3 分钟，硬上限 10 分钟 | `defaultTimeout`、`maxTimeout` |
| 续步 | 预算用完后压缩进展、续 8 步，最多续 2 次，总步数硬上限 32；剩余不足 25 秒不再续 | `extendSteps`、`maxExtensions`、`maxTotalSteps` |
| 收尾 | 达到硬上限时再给一次不带工具的收尾机会（45 秒超时），失败才返回「达到 N 步上限」 | `summaryTimeout` |
| 上下文压缩 | 压缩对话为不超过 1200 字进展说明，单次模型调用 30 秒超时 | `compressTimeout`、`compressProgress` |
| token 预算 | 角色 `TokenBudget` > 0 时每步累计用量，超限立即结束并返回错误 | `runner.go` |
| 工具定义 | 按角色白名单过滤，并强制排除 `task` | `toolDefs` |
| 工具结果 | 回填子 agent 模型前截断到 8000 字符 | `maxToolOutput` |
| 温度 | 固定 0.2 | `runner.go` |
| 沙箱 | 工具集通过 `Service.toolsForContext` 获取，继承当前技能沙箱 | `sandbox_tools.go` |
| 模型角色 | 角色 `Model` 非空时用 `llm.WithRole` 指定通道角色 | `agents_api.go` |

结果结构 `Result` 作为 `task` 工具返回值进入父会话：

```json
{
  "role": "explore",
  "answer": "结论正文",
  "steps": 3,
  "tool_calls": 2,
  "elapsed_ms": 4120,
  "tokens": 3280,
  "error": "达到 12 步上限，结论可能不完整"
}
```

`error` 非空时 `task` 以工具失败（`isErr=true`）回填，父模型可决定重试、换角色或缩小任务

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
    Runner --> Result["Result JSON"]
    Result --> Parent["回填父会话"]
```

| | 模型派发 | 显式派发 |
|---|---|---|
| 触发 | 模型决定调用 `task` | 输入框角色选择器 / 终端 `/agent <名>` / 请求带 `role` |
| 主线 | 主线模型继续参与并组织最终回答 | 主线不参与，角色结论直接作为本轮答案 |
| 事件 | `tool_start` → `agent_*` → `tool_end` | 只有 `agent_*` 与 `text`，最后 `done` |
| 卡片 | 挂在 `task` 工具卡上 | 新建角色卡片 |
| 退出 | 输入框角色胶囊点 ×，或 `/agent` 切回默认 | 同左 |

角色执行时 `effectiveRole` 把 `skills` 对应文本追加到系统提示词，仅在该角色执行时生效

## 6. 过程回传

`Runner` 不依赖 `assistant` 包，用 `TraceEvent` 往外抛，`agentTracer` 翻成 SSE：

| TraceEvent.Kind | Status | 转成 | 前端表现 |
|---|---|---|---|
| `start` | — | `agent_start` | 建卡片，显示任务与角色徽章 |
| `model` | `end` | `agent_step` | 时间线一行「第 N 步决策 + 耗时」 |
| `tool` | `start` | `agent_step` | 出现「工具名 + 参数摘要」，状态运行中 |
| `tool` | `end` | `agent_step` | 同一条补上耗时与成败，失败带错误 |
| `end` | — | `agent_end` | 收起卡片，显示步数、工具数、耗时、token 与结论 |

约定：

- `seq` 在子 agent 内自增，前端用它合并 start/end 为同一行
- `AgentID` 为父会话里 `task` 的 `tool_call.id`；显式派发生成 `agent_<n>`
- `end` 在 defer 中统一发送，正常结束、报错、超时都能收到收尾
- 过程事件只用于展示，不落盘；刷新后文档展示态丢失，最终答案与统计仍在会话中

## 7. 并发与保序

- 只对「整轮调用全是 `task`」的批次并发执行；其他工具可能改文件、抢端口，保持串行
- 每个 goroutine 持有独立 `emit` 锁，保证 SSE 帧完整；`tool_end` 谁先完成谁先推
- 回填 `messages` 时按模型给出的调用顺序排列，避免 `tool_call_id` 与结果错位
- 并发上限由 Runner 信号量控制，排队中的子任务等待超时或取消后退出

## 8. 已知边界

| 边界 | 现状 | 影响 |
|---|---|---|
| 不能嵌套 | 子 agent 工具定义排除 `task` | 复杂任务只能拆一层 |
| 共享授权 | 子 agent 触发的授权走父会话 SSE，等用户裁决，120 秒超时拒绝 | 审批阻塞会占用子任务超时预算 |
| 上下文不继承 | 只传 `task` 与 `context`，不传父会话历史 | 任务描述要写清验收标准 |
| 显式派发无主线 | 角色结论直接作为答案，不再二次总结 | 需要统筹时用模型派发 |
| 工具过程不落盘 | 会话只保存最终答案、统计与时间线摘要 | 刷新后子 agent 卡片过程不恢复 |

## 9. 排错

| 现象 | 先查 |
|---|---|
| 卡片不出现 | 模型是否真的调了 `task`（看 `tool_start.name`）；显式派发看请求体 `role` 是否拼错 |
| 卡片一直转 | `agent_end` 是否到达；Runner 是否卡在并发槽或超时；模型是否卡住 |
| 时间线为空 | `Trace` 是否接上（`emitFromContext` 只在 SSE 会话里存在，单测里为 nil） |
| 步数虚高 | `Request.MaxSteps` 是否覆盖角色值；是否触发了续步压缩 |
| 结论不完整 | 结果 `error` 是否写着「达到 N 步上限」或 token 预算超限 |
| 模型没按角色通道走 | 角色 `model` 是否对应通道角色，或沿用默认通道 |
