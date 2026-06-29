# 整体架构

go-stress 是一个压测工具：单机可跑，也能组成 Master/Slave 集群；控制面自带 Web 控制台与 AI 助手，工具层同时以 MCP 形式对外开放这一篇只讲「有哪些块、怎么连」，各块细节见对应文档

## 1. 运行模式

取值定义在 `pkg/types/runtime.go`，主入口在 `cmd/go-stress/`

| 模式 | 启动 | 组成 |
|---|---|---|
| `cli`（默认） | `go-stress` / `-mode cli` | 单机：同进程跑执行器与实时报告，结果落本地 |
| `file` | `-mode file` | 单机文件模式取值，与 `cli` 同走独立执行路径 |
| `master` | `-mode master` | 控制面：HTTP API、Web 控制台、gRPC 调度、任务队列、报告聚合、AI 助手、录制代理 |
| `slave` | `-mode slave -master host:9090` | 执行器：注册到 Master、领任务、发压、上报结果 |
| `control` | `-mode control` / `cmd/go-stress-control` | HTTP/SSE 边缘：代理 master 的 RPC 与静态控制台，不持有状态 |
| `chat` | `-mode chat` / `go-stress chat` | 终端 AI 会话，复用 assistant 的编排与工具集 |

- `GO_STRESS_MODE` 支持 `master` / `slave` / `cli` / `file` / `chat`；`control` 用 `-mode control` 或独立入口 `cmd/go-stress-control`
- 其他入口：`cmd/go-stress-tui`（TUI / SSE 订阅精简二进制）、`cmd/go-stress/` 子命令 `plan` / `capacity` / `snapshot` / `eval` / `tui` / `watch` / `models` / `notify`，以及 `-mcp-port` / `-mcp-stdio` 启动 MCP 服务

## 2. 系统上下文

```mermaid
flowchart LR
    subgraph Client["使用者"]
        Browser["Web 控制台"]
        Terminal["终端 CLI / tui / watch"]
        AIClient["MCP 客户端"]
    end

    subgraph Master["Master 进程"]
        HTTP["HTTP API + 静态控制台"]
        Sched["gRPC 调度 / 任务队列"]
        Stats["结果聚合 / 报告"]
        Assistant["AI 助手"]
        Tools["internal/mcp 工具注册表"]
        Recorder["录制代理"]
    end

    subgraph Worker["Slave 进程"]
        Exec["执行器：协议客户端 / 限速 / 断言"]
    end

    Edge["control 进程（可选）"]
    McpProc["MCP 进程（-mcp-port / -mcp-stdio）"]
    Target["被测服务"]
    Store[("memory / sqlite / badger")]
    Out["Kafka（可选）"]
    LLM["OpenAI 兼容模型"]

    Browser --> HTTP
    Browser -.-> Edge
    Edge -.->|"RPC / SSE 代理"| HTTP
    Terminal --> HTTP
    AIClient --> McpProc
    McpProc -->|"复用同一套工具"| Tools
    HTTP --> Sched
    Sched -->|"gRPC 派任务"| Exec
    Exec -->|"HTTP / gRPC / WebSocket / Kafka / Redis"| Target
    Exec -->|"结果上报"| Stats
    Stats --> Store
    Stats --> Out
    Assistant --> Tools
    Assistant --> LLM
    HTTP --> Recorder
    Recorder --> Target
```

`assistant` 与 `mcp` 是并列的两个「上层消费方」：助手通过 `mcp.Server` 的 `Specs` / `CallTool` 使用工具，MCP 客户端通过协议调同一批工具，工具只写一份；终端 `chat` 在本地进程内复用 assistant 编排

## 3. 模块分层

| 层 | 目录 | 职责 |
|---|---|---|
| 入口 | `cmd/go-stress/`（`main.go` / `plan.go` / `tui.go` / `eval.go` / `remote_cli.go` / `main_snapshot.go`）、`cmd/go-stress-tui/`、`cmd/go-stress-control/` | 参数解析、子命令、运行模式启动、终端精简入口、control 边缘入口 |
| 控制面 | `internal/app/{server,control}/`、`internal/distributed/{master,control,common}/`、`internal/server/`、`internal/core/*` | 进程装配、HTTP/gRPC 服务、任务队列、节点池、Run 产物、领域规则与 RPC 适配 |
| 执行面 | `pkg/executor/`、`pkg/protocol/`、`pkg/verify/`、`pkg/scripting/`、`internal/distributed/slave/`、`internal/app/worker/` | 编排与调度、HTTP/gRPC/WebSocket/Kafka/Redis 客户端、断言、脚本钩子（Lua/JS/Go/exec）、Slave 注册与上报 |
| 结果面 | `pkg/statistics/`、`pkg/storage/`、`pkg/output/` | 指标与报告、存储适配器、Kafka 投递、达标线与交付级报告 |
| 配置面 | `internal/config/`、`pkg/snapshot/`、`pkg/types/`、`internal/testutil/testserver/{examples,fixtures}/` | 配置模型、YAML/JSON/curl/JMX/HAR 导入导出、`extends`、变量与模板函数、配置快照、测试资产 |
| 智能面 | `internal/assistant/`、`internal/mcp/`、`internal/chat/`、`internal/terminal/` | AI 编排、工具注册与执行、终端会话与 TUI/SSE 订阅 |
| 支撑 | `internal/infra/*`、`internal/model/`、`internal/repository/`、`pkg/logger/`、`pkg/pbmo/`、`pkg/persist/`、`web/`、`deploy/` | 基础设施适配、持久化模型与仓储、日志、pbmo/persist 工具、前端与部署清单 |

依赖方向自上而下，由 `internal/server/service/boundary_test.go` 与 `.golangci.yml` 守卫：`pkg/` 只依赖共享基础包；`internal/{constants,core,model,repository,infra,config,testutil}` 不反向依赖接口、调度与装配层；`internal/distributed/*` 不依赖 `internal/server` 与 `internal/app`；跨层只通过接口与共享类型（`pkg/types`、`mcp.ToolSpec`）

## 4. 一次压测的数据流

```mermaid
sequenceDiagram
    autonumber
    participant U as 用户
    participant W as Web / CLI / MCP
    participant M as Master
    participant S as Slave
    participant T as 被测服务
    participant R as 存储 / Kafka

    U->>W: 选配置或提需求
    W->>M: POST /api/v1/tasks（或助手生成配置后提交）
    M->>M: 校验配置、按节点池拆分任务
    M->>S: gRPC 派发（含限速、时长、数据分片）
    S->>T: 按协议发压（可带 traceparent）
    T-->>S: 响应 / 错误 / 耗时
    S-->>M: 批量上报指标与明细
    M->>R: 汇总报告落 runs/<run_id>/，可选投递 Kafka
    M-->>W: 实时指标 / 最终报告
    W-->>U: 曲线、状态码分布、断言与达标线
```

单机模式跳过 Master / Slave 拆分：CLI 直接 `executor.RunTask` 发压，结果落 `stress-report/<时间戳>/`；控制面或 MCP 提交的任务走上图链路

AI 助手在这条链路里的位置是「提前一段」：它把自然语言变成 YAML、先小流量试跑、再读报告归因，最后把配置交给用户去正式跑（或直接调用 `stress_run` 试跑）

## 5. 关键边界

| 边界 | 规则 |
|---|---|
| Web → Master / control | 只走 `/api/v1/*`；普通接口是 JSON，助手会话与实时流是 SSE（`/api/v1/stream`）；control 只代理，不持有状态 |
| Master → Slave | 只走 gRPC；Slave 主动注册并心跳，Master 不反向 SSH |
| 助手 → 工具 | 只通过 `mcp.Server` 的 `Specs` / `CallTool`；助手不直接读文件或起浏览器 |
| 工具 → 机器 | 路径限制在工作目录内，敏感命令与文件有拦截；外网访问可要求人工授权 |
| 结果 → 存储 | 适配器可换（memory / sqlite / badger），报告与指标口径不随适配器变化 |
| 密钥 | 模型密钥只写不读，落盘文件权限 600；`status` 只返回是否已设置（`api_key_set`） |

## 6. 往下读

- 想知道助手怎么把一句话变成压测：[助手模块架构](assistant.md)
- 想看图和时序：[助手结构图](../uml/assistant.md)
- 想接 MCP 客户端：[MCP](mcp.md)
- 想搭集群：[分布式模式](distributed.md)、[集群搭建](../operations/cluster-setup.md)
- 想跑第一个压测：[快速开始](../guides/getting-started.md)
