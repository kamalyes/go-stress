# 整体架构

go-stress 是一个压测工具：单机可跑，也能组成 Master/Slave 集群；控制面自带 Web 控制台与 AI 助手，工具层同时以 MCP 形式对外开放这一篇只讲「有哪些块、怎么连」，各块细节见对应文档

## 1. 运行模式

| 模式 | 启动 | 组成 |
|---|---|---|
| `standalone` | `go-stress` / `-mode standalone` | 一个进程里跑控制面 + 执行器，结果直接落本地 |
| `master` | `-mode master` | 控制面：HTTP API、Web 控制台、gRPC 调度、任务队列、报告聚合、AI 助手、录制代理 |
| `slave` | `-mode slave -master host:9090` | 执行器：注册到 Master、领任务、发压、上报结果 |
| `chat` | `-mode chat` | 终端 AI 会话，复用 assistant 的编排与工具集 |

## 2. 系统上下文

```mermaid
flowchart LR
    subgraph Client["使用者"]
        Browser["Web 控制台"]
        Terminal["终端 CLI / chat"]
        AIClient["MCP 客户端"]
    end

    subgraph Master["Master 进程"]
        HTTP["HTTP API + 静态控制台"]
        Sched["gRPC 调度 / 任务队列"]
        Stats["结果聚合 / 报告"]
        Assistant["AI 助手"]
        Mcp["MCP Server"]
        Recorder["录制代理"]
    end

    subgraph Worker["Slave 进程"]
        Exec["执行器：协议客户端 / 限速 / 断言"]
    end

    Target["被测服务"]
    Store[("memory / sqlite / badger")]
    Out["Kafka（可选）"]
    LLM["OpenAI 兼容模型"]

    Browser --> HTTP
    Terminal --> Master
    AIClient --> Mcp
    HTTP --> Sched
    Sched -->|"gRPC 派任务"| Exec
    Exec -->|"HTTP / gRPC / WebSocket"| Target
    Exec -->|"结果上报"| Stats
    Stats --> Store
    Stats --> Out
    Assistant --> Mcp
    Assistant --> LLM
    HTTP --> Recorder
    Recorder --> Target
    Terminal --> Assistant
```

`assistant` 与 `mcp` 是并列的两个「上层消费方」：助手通过 `mcp.Server` 的 `Specs` / `CallTool` 使用工具，MCP 客户端通过协议直接调同一批工具所以工具只写一份，两边都受益

## 3. 模块分层

| 层 | 目录 | 职责 |
|---|---|---|
| 入口 | `main.go`、`bootstrap/`、`plan.go` | 参数解析、四种模式启动、预检与容量自测 |
| 控制面 | `distributed/master/` | HTTP/gRPC 服务、任务队列、节点池、Run 产物、Web 资源 |
| 执行面 | `executor/`、`protocol/`、`verify/`、`scripting/` | 编排与调度、HTTP/gRPC/WebSocket 客户端、响应验证、脚本钩子（Lua/JS/Go/插件，沙箱 + 超时） |
| 结果面 | `statistics/`、`storage/`、`output/` | 指标采集与报告、存储适配器、Kafka 投递 |
| 配置面 | `config/`、`snapshot/`、`types/`、`testserver/examples/` | 配置模型、YAML/JSON/curl/JMX 导入、`extends` 继承、配置快照与回滚、变量解析 |
| 智能面 | `assistant/`、`mcp/`、`chat/` | AI 编排、工具注册与执行、终端会话 |
| 支撑 | `logger/`、`notify/`、`recorder/`、`web/`、`deploy/` | 日志、通知、录制、前端、部署清单 |

依赖方向自上而下：执行面不认识控制面，工具实现不认识助手跨层只通过接口与共享类型（`types/`、`mcp.ToolSpec`）

## 4. 一次压测的数据流

```mermaid
sequenceDiagram
    autonumber
    participant U as 用户
    participant W as Web / CLI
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
    M->>R: 汇总报告、可选投递 Kafka
    M-->>W: 实时指标 / 最终报告
    W-->>U: 曲线、状态码分布、断言与达标线
```

AI 助手在这条链路里的位置是「提前一段」：它把自然语言变成 YAML、先小流量试跑、再读报告归因，最后把配置交给用户去正式跑（或直接调用 `stress_run` 试跑）

## 5. 关键边界

| 边界 | 规则 |
|---|---|
| Web → Master | 只走 `/api/v1/*`；助手会话是 SSE，其他是 JSON |
| Master → Slave | 只走 gRPC；Slave 主动注册并心跳，Master 不反向 SSH |
| 助手 → 工具 | 只通过 `mcp.Server` 的 `Specs` / `CallTool`；助手不直接读文件或起浏览器 |
| 工具 → 机器 | 路径限制在工作目录内，敏感命令与文件有拦截；外网访问可要求人工授权 |
| 结果 → 存储 | 适配器可换（memory / sqlite / badger），报告与指标口径不随适配器变化 |
| 密钥 | 模型密钥只写不读，落盘文件权限 600；`status` 只返回是否已设置 |

## 6. 往下读

- 想知道助手怎么把一句话变成压测：[助手模块架构](assistant.md)
- 想看图和时序：[助手结构图](../uml/assistant.md)
- 想接 MCP 客户端：[MCP](mcp.md)
- 想搭集群：[分布式模式](distributed.md)、[集群搭建](../operations/cluster-setup.md)
- 想跑第一个压测：[快速开始](../guides/getting-started.md)
