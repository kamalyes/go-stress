# 助手结构图

助手（`internal/assistant/`）的所有过程图都放在这一篇，正文说明见 [助手模块架构](../architecture/assistant.md) 与 [工具循环与子 agent](../architecture/assistant-agents.md)，图源只用 Mermaid，改代码时同步改图，不另存图片

## 1. 模块分层

助手不是独立服务：它长在 Master 进程里，Web 控制台、终端 `chat` 与 MCP 客户端共用同一套工具与模型配置

```mermaid
flowchart TB
    subgraph Clients["调用方"]
        Web["Web 控制台<br/>web/src/pages/assistant"]
        CLI["终端 chat / TUI<br/>internal/chat · internal/terminal"]
        MCPClient["MCP 客户端<br/>Claude Desktop / IDE"]
    end

    subgraph API["接口层 · internal/assistant/*_api.go"]
        ChatAPI["HandleChat<br/>POST /api/v1/assistant/chat（SSE）"]
        SessionAPI["sessions_api<br/>列表 / 详情 / 改名 / 删除 / 回放 / 导出"]
        MemoryAPI["memory_api / knowledge_api<br/>记忆与知识库"]
        SettingsAPI["settings_api / model_catalog_api<br/>模型配置与目录"]
        ApprovalAPI["approval / approval_policy<br/>授权与策略"]
        ToolAPI["tools_api / tools_catalog_api<br/>工具取消与目录"]
        BrowserAPI["browser_api<br/>实时画面 4 个接口"]
        AgentsAPI["agents_api<br/>角色清单 + task 派发"]
        ContextAPI["context_api<br/>输入框 @ 候选"]
    end

    subgraph Orchestration["编排层"]
        RunSession["runSession<br/>工具循环 / 后台 run"]
        Direct["route / direct_stream<br/>只读意图直出"]
        Runner["agent.Runner<br/>子 agent 执行器"]
        Prompt["prompt.go<br/>系统提示词"]
        Goal["goal / heal / difficulty / tool_router<br/>目标闸门 / 自愈 / 路由"]
    end

    subgraph Infra["能力层"]
        LLM["internal/assistant/llm<br/>OpenAI 兼容 + 多模态"]
        Tools["internal/mcp<br/>工具注册与执行"]
        Sessions["internal/assistant/session<br/>会话落盘"]
        Memory["internal/assistant/memory<br/>向量 + 关键词召回"]
        Skills["internal/assistant/skill<br/>内置 + YAML 技能"]
        Settings["store.go<br/>llm.json"]
    end

    Web --> ChatAPI
    Web --> SessionAPI
    Web --> MemoryAPI
    Web --> SettingsAPI
    Web --> ApprovalAPI
    Web --> ToolAPI
    Web --> BrowserAPI
    Web --> AgentsAPI
    Web --> ContextAPI
    CLI --> RunSession
    MCPClient --> Tools

    ChatAPI --> RunSession
    ChatAPI --> Direct
    ChatAPI --> Runner
    RunSession --> Prompt
    RunSession --> LLM
    RunSession --> Tools
    RunSession --> Sessions
    RunSession --> Memory
    RunSession --> Skills
    Direct --> Tools
    Runner --> LLM
    Runner --> Tools
    MemoryAPI --> Memory
    SettingsAPI --> Settings
    Settings --> LLM
```

## 2. 包依赖

依赖是单向的：接口层 → 编排层 → 能力层，能力层不反向依赖接口层`agent` 子包刻意不引用 `assistant` 包，过程事件用自己定义的 `TraceEvent` 往外抛

```mermaid
flowchart LR
    assistant["internal/assistant<br/>接口 + 编排"]
    agent["internal/assistant/agent<br/>角色 + Runner"]
    llm["internal/assistant/llm"]
    session["internal/assistant/session"]
    memory["internal/assistant/memory"]
    skill["internal/assistant/skill"]
    mcp["internal/mcp<br/>Server"]
    core["internal/mcp/core<br/>Registry / 工具协议"]
    chat["internal/chat"]

    assistant --> agent
    assistant --> llm
    assistant --> session
    assistant --> memory
    assistant --> skill
    assistant --> mcp
    agent --> llm
    agent --> mcp
    mcp --> core
    chat --> assistant
```

## 3. Web 一轮会话时序

关键点：**历史以服务端为准**（前端只送最后一条提问，服务端按 `session_id` 合并）、**先发 `session`/`meta` 再跑模型**、**工具过程实时推、正文流式推**

```mermaid
sequenceDiagram
    autonumber
    participant B as 浏览器
    participant H as HandleChat
    participant S as Service
    participant L as llm.Client
    participant T as mcp.Server
    participant P as session.Store

    B->>H: POST /api/v1/assistant/chat {messages, session_id, skill, role}
    H->>H: 解析请求体 / normalizeTurns / 校验模型已配置
    H->>P: prepareSession：按 session_id 取历史并合并提问
    H-->>B: event: session（侧边栏立刻出现会话）
    H-->>B: event: meta（模型、工具清单、推荐词）
    loop 工具循环（最多 MaxSteps，总时长 15 分钟）
        H->>L: StreamGenerateContent(messages + tools)
        L-->>B: event: text / reasoning（增量）
        alt 模型给出工具调用
            H-->>B: event: tool_start
            H->>T: CallTool(name, arguments)
            T-->>H: 文本结果
            H-->>B: event: tool_end（ok / 耗时 / 截断）
            H->>S: 结果追加进 messages
        else 模型给出最终答案
            H-->>B: event: done（答案、步数、工具数、token）
        end
    end
    H->>P: Append(user 提问, assistant 答案 + 统计)
    H-->>B: event: session（首轮自动定名时补发）
```

## 4. 工具循环状态机

```mermaid
stateDiagram-v2
    [*] --> Parse: POST /api/v1/assistant/chat
    Parse --> Rejected: 未配置模型 / 消息为空
    Rejected --> [*]: 503 / 400

    Parse --> DirectRoute: 命中只读意图白名单
    DirectRoute --> DirectRun: 直接调工具
    DirectRun --> Summarize: 结果直出
    Summarize --> Done: done

    Parse --> BuildContext: 未命中直出
    BuildContext --> StreamModel: 系统提示词 + 历史 + 技能 + 记忆
    StreamModel --> ModelError: 模型报错 / 超时
    StreamModel --> Answer: 无工具调用
    StreamModel --> RunTools: 有工具调用
    RunTools --> StreamModel: 结果回填，继续下一轮

    Answer --> Done
    ModelError --> ErrorEvent: error
    Answer --> CapReached: 达到步数 / 工具数 / 15 分钟上限
    CapReached --> ErrorEvent
    Done --> [*]
    ErrorEvent --> [*]
```

## 5. 子 agent 并行时序

模型一轮里派两个 `task` 时，两个子 agent 并发跑；各自的过程事件按 `agent_id` 挂到自己的卡片上，父会话只在最后收一次 `tool_end`

```mermaid
sequenceDiagram
    autonumber
    participant M as 主线模型
    participant S as runSession
    participant R as agent.Runner
    participant A1 as explore 子 agent
    participant A2 as reviewer 子 agent
    participant B as 浏览器

    M->>S: 两个 tool_call：task(role=explore) / task(role=reviewer)
    S-->>B: tool_start × 2
    par 并发（Runner 并发槽默认 3）
        S->>R: Run(explore, 任务 A)
        R-->>B: agent_start（agent_id=task_1）
        R->>A1: 模型步 + 工具调用
        A1-->>B: agent_step（读文件 / 跑命令 / 耗时）
        R-->>B: agent_end（结论、步数、工具数）
    and
        S->>R: Run(reviewer, 任务 B)
        R-->>B: agent_start（agent_id=task_2）
        R->>A2: 模型步 + 工具调用
        A2-->>B: agent_step
        R-->>B: agent_end
    end
    S-->>B: tool_end × 2（按模型给出的调用顺序回填）
    S->>M: 两个结构化结果进入 messages
```

## 6. 授权挂起时序

只有 Web 端启用了授权（`EnableApprovals`）：工具要访问白名单外域名时挂起，等用户点允许；超时 120 秒按拒绝处理，终端会话没有入口，直接拒绝

```mermaid
sequenceDiagram
    autonumber
    participant M as 模型
    participant T as 工具
    participant S as Service
    participant U as 用户

    M->>T: 调用需要外网的工具
    T->>S: approveTool(请求)
    S-->>U: event: approval（域名 / 原因 / 超时）
    U->>S: POST /api/v1/assistant/approvals/{id}
    S-->>U: event: approval_result（允许本会话 / 永久放行 / 拒绝）
    S-->>T: 裁决结果
    T-->>M: 工具结果或拒绝原因
```

## 7. 前端组件与事件流

```mermaid
flowchart LR
    subgraph Transport["传输"]
        Stream["streamAssistant<br/>fetch + SSE 解析"]
        Apply["applyEvent<br/>纯函数合并"]
    end

    subgraph State["消息状态"]
        Msg["ChatMessage<br/>text / reasoning / tools"]
        Tool["ToolRun<br/>普通工具或 agent 过程"]
    end

    subgraph View["渲染"]
        Index["index.tsx<br/>输入框 / 会话编排"]
        Tools1["MessageTools"]
        Plain["PlainToolCard"]
        AgentCard["AgentCard<br/>角色徽章 + 时间线"]
        Plan["TaskPlanCard"]
        Side["SessionSidebar"]
        Ctx["ContextPanel（@）"]
        Slash["SlashPanel（/）"]
        Comp["ComposerMenu（+）"]
        Appr["ApprovalCard"]
        Live["BrowserLivePanel"]
    end

    Stream --> Apply
    Apply --> Msg
    Apply --> Tool
    Msg --> Index
    Tool --> Tools1
    Tools1 --> Plan
    Tools1 --> Plain
    Tools1 --> AgentCard
    Index --> Side
    Index --> Ctx
    Index --> Slash
    Index --> Comp
    Index --> Appr
    Index --> Live
```

## 相关图

集群搭建的运行时序图、选主流程图不在这里，见 [集群搭建](../operations/cluster-setup.md)
