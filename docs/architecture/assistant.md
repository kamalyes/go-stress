# AI 助手模块架构

`assistant/` 是 go-stress 的 AI 助手：用户在控制台（或终端）说清要压什么，它自己写配置、校验、小流量试跑、读报告归因它不是独立服务，运行在 Master 进程内，与 MCP 共用同一套工具和模型配置

配套阅读：

- 图集：[助手结构图](../uml/assistant.md)（分层、时序、状态机、前端组件）
- 多 agent 细节：[工具循环与子 agent](assistant-agents.md)
- 使用方式与配置项：[AI 助手使用手册](../guides/assistant.md)

## 1. 职责边界

| 属于助手 | 不属于助手 |
|---|---|
| 组装上下文（系统提示词、历史、技能、记忆、附件） | 真正发压（`executor/`） |
| 模型调用与工具循环编排 | 工具的具体实现（`mcp/stress`、`mcp/ops`、`mcp/browser` …） |
| SSE 事件协议与会话落盘 | 控制台的路由与全局布局（`web/src/app.tsx`） |
| 子 agent 派生、并发与过程回传 | 模型服务本身（任意 OpenAI 兼容端点） |
| 人工授权、单条工具取消 | Master 的鉴权、任务队列（`distributed/master`） |

工具对助手是一个接口：`Specs()` 给出定义，`CallTool()` 执行助手不知道工具内部是 HTTP、CDP 还是 shell，所以同一套编排同时服务 Web、终端 `chat` 和 MCP 客户端

## 2. 目录与文件职责

| 文件 | 职责 | 关键导出 |
|---|---|---|
| `service.go` | 入口与工具循环：`HandleChat`、`runSession`、SSE 写入、常量上限 | `Service`、`HandleChat`、`RunSession` |
| `service.go` 内 `Event` | SSE 事件统一结构（所有接口共用） | `Event`、`Usage` |
| `prompt.go` | 系统提示词：身份、工作顺序、文件与命令纪律、工具选择 | `buildSystemPrompt` |
| `route.go` | 只读意图规则路由，命中就直调工具，省一次模型决策 | `matchDirectRoute`、`Route` |
| `direct_stream.go` | 直出结果的分块输出与补充结论 | `streamDirectText` |
| `agents_api.go` | `task` 虚拟工具、角色清单、显式派发、Trace→SSE | `runSubAgent`、`runExplicitAgent`、`HandleAgents` |
| `tools_api.go` | 单条工具调用的取消登记与 `task` 分流 | `callTool`、`HandleCancelTool` |
| `approval.go` | 人工授权：挂起、裁决、超时 | `EnableApprovals`、`HandleApproval` |
| `sessions_api.go` | 会话 HTTP 接口与 `prepareSession` / `mergeHistory` | `HandleSessions`、`HandleSession` |
| `session/store.go` | 会话落盘（**实际使用的实现**） | `Store`、`Session`、`Turn` |
| `sessions.go` | 旧版会话存储，仅自身测试引用，新增代码不要使用 | `SessionStore` |
| `memory_api.go` | 记忆召回、自动提炼、HTTP 增删查与指标、开关 | `recallBlock`、`autoRemember`、`HandleMemory` |
| `memory/store.go` | 记忆文件存储、向量 + 关键词混合检索、近似去重、淘汰 | `Store`、`Memory`、`Search`、`Stats` |
| `memory/embed.go` | Embedding 客户端（可独立配置端点与密钥） | `Embedder`、`Embed` |
| `skills.go` | 旧版内置技能，仅自身测试引用，新增代码不要使用 | `BuiltinSkills` |
| `skill/skill.go` | 内置技能表（**实际使用的实现**）：压测、脚本、排查、部署、数据等 | `Builtin`、`MatchBuiltin`、`PromptBlock` |
| `skill/store.go` | 自定义技能 YAML 注册表，按 mtime 热加载 | `Registry`、`Match` |
| `settings_api.go` + `store.go` | 模型配置读写（文件优先于环境变量，密钥只写不读） | `HandleSettings`、`loadStored` |
| `tips.go` | 底部推荐词（服务端配置，前端轮播） | `normalizeTips` |
| `browser_api.go` | 实时画面：状态、单帧、推流、无头/真窗口切换 | `HandleBrowserLive` 等 4 个 |
| `context_api.go` | 输入框 `@` 的候选文件（只列名，不塞内容） | `HandleContext` |
| `about_format.go` | 身份类问题的固定答案格式 | — |
| `agent/roles.go` | 子 agent 角色注册表（explore / coder / reviewer / ops） | `Role`、`Registry` |
| `agent/runner.go` | 子 agent 执行器：并发槽、步数、超时、过程回调 | `Runner`、`Request`、`TraceEvent` |
| `llm/client.go` | OpenAI 兼容协议：流式、工具调用、多模态 content parts | `Client`、`StreamGenerateContent` |

## 3. 一轮会话的生命周期

入口是 `HandleChat`（`assistant/service.go`），顺序固定：

1. **校验**：只接受 POST；模型未配置直接 503，请求体上限 1MB
2. **归一化**：`normalizeTurns` 丢掉末尾多余的 assistant 消息、限制在 40 条以内
3. **合并历史**：`prepareSession` 用 `session_id` 从服务端读历史，再把前端送来的最后一条提问接上；前端拼的旧上下文不可信
4. **建流**：`newSSEWriter` 写 SSE 头（`X-Accel-Buffering: no`），心跳协程每 15 秒发一次 `: ping`
5. **先发状态**：`session`（会话 ID 与标题）、`meta`（模型、工具清单、推荐词、当前技能）
6. **选路径**：
   - 请求里带 `role` → `runExplicitAgent`，直接派该角色，主线模型不参与；
   - 命中只读规则 → `runDirect`，直接调工具，再让模型补一句结论；
   - 其余 → `runSession`，进入工具循环
7. **落盘**：结束后只存提问与最终答案（正文、步数、工具数、耗时、token），工具参数与结果属于展示态，不落盘
8. **补发标题**：首轮提问会据此自动定名，改名后补发一次 `session` 事件刷新侧边栏

### 3.1 工具循环

`runSession` 的核心是一个「模型 → 工具 → 模型」的循环，退出条件有三个，任一命中就收尾：

| 闸门 | 默认值 | 说明 |
|---|---|---|
| `MaxSteps` | 26（面板可改，上限 64） | 模型决策轮数 |
| `MaxToolCalls` | 64，`0` 表示不限制 | 一轮可含多个工具调用，这是总量闸门 |
| `maxSessionDuration` | 15 分钟 | 防止模型反复试探把请求挂太久 |

每轮流程：

1. `StreamGenerateContent` 流式拿正文与 `reasoning`，增量转成 `text` / `reasoning` 事件
2. 没有工具调用 → 发 `done`，循环结束
3. 有工具调用 → 先发 `tool_start`，执行后发 `tool_end`（含 `ok`、`elapsed_ms`、截断标记），把结果按 `tool_call_id` 追加进 `messages`
4. 同一轮里如果有多个 `task` 调用，并发执行，结果按模型给出的顺序回填（见 [工具循环与子 agent](assistant-agents.md)）；其他工具保持串行，避免改文件、跑命令互相踩

模型侧与前端侧的截断是两档：回填模型 12000 字符，推给前端 40000 字符，前端会提示「结果过长已截断」

### 3.2 直出快路径

`route.go` 里只有**无参数、结果确定**的只读工具能进规则表，按顺序匹配，命中第一条就停：

| 顺序 | 工具 | 典型问法 |
|---|---|---|
| 1 | `stress_about` | 「你是谁」「谁开发的」 |
| 2 | `stress_report_analyze` | 「分析一下最近的报告」 |
| 3 | `stress_report_list` | 「跑过哪些」「历史报告」 |
| 4 | `stress_capabilities` | 「你有哪些工具」 |
| 5 | `stress_config_schema` | 「配置怎么写」 |

一条规则由关键词集合决定；输入超过 200 字符直接交给模型（长需求容易误判，宁可多花一次调用）直出内容最多展示 6000 字符，`GO_STRESS_LLM_DIRECT=0` 可整体关闭，`GO_STRESS_LLM_DIRECT_SUMMARY=0` 只关补充结论

### 3.3 上下文组装

发给模型的消息由六段拼成，顺序即优先级：

1. **系统提示词**（`prompt.go`）：身份、六步工作顺序（问清目标 → 查 schema → 校验 → 小流量试跑 → 归因 → 落仓库）、文件与命令纪律、工具选择纪律，末尾附当前工具清单、`runs/` 目录与当前时间
2. **引用会话块**：提问里出现 `@session:<id>` 时，把那个会话的摘要注入
3. **历史摘要**：超过 12 条原文时，更早的轮次压成 600 字以内的摘要，按内容指纹缓存，避免每轮重复调用模型
4. **最近 12 条原文**：单条超过 8000 字符会截断
5. **技能块**：选中的技能把规则追加到系统提示词末尾；没手动选时按提问自动匹配一个，并下发 `meta.skill_auto` 让前端只提示、不常驻
6. **记忆块**：按当前提问召回最多 5 条，3 秒超时，检索失败就当没有记忆

用户附件走多模态：单轮最多 4 张，单张编码后不超过 8MB，只接受 `data:image/*` 与 `http(s)`；`llm/client.go` 把它们转成 `image_url` content part前端可点选、粘贴、拖拽，终端用 `@图片路径`

## 4. SSE 协议

`Event` 是唯一载荷结构，所有接口共用；字段按事件类型取子集，`omitempty` 保证空字段不占体积

| 事件 | 发送时机 | 关键字段 |
|---|---|---|
| `session` | 建流后、首轮改名后 | `session_id`、`session_title` |
| `meta` | 建流后、技能自动命中时 | `model`、`tools`、`tips`、`skill`、`skill_auto` |
| `text` | 正文增量 | `delta` |
| `reasoning` | 思考过程增量 | `delta` |
| `tool_start` | 每次工具调用前 | `id`、`name`、`arguments` |
| `tool_end` | 每次工具调用后 | `id`、`ok`、`content`、`truncated`、`elapsed_ms` |
| `agent_start` | 子 agent 开跑 | `agent_id`、`role`、`detail`（任务） |
| `agent_step` | 子 agent 每步 | `agent_id`、`kind`（model/tool）、`status`、`step`、`seq`、`name`、`detail`、`ok`、`elapsed_ms` |
| `agent_end` | 子 agent 收尾 | `agent_id`、`ok`、`answer`、`message`、`steps`、`tool_calls`、`elapsed_ms` |
| `approval` | 工具需要授权 | `approval`（域名、原因、超时秒数） |
| `approval_result` | 用户裁决后 | `approval`、`ok`、`scope`、`message` |
| `done` | 正常结束 | `answer`、`steps`、`tool_calls`、`usage`、`direct` |
| `error` | 失败或触发上限 | `message` |

`seq` 是子 agent 事件的全局序号，前端拿它做列表 key；`agent_id` 等于父会话里这次 `task` 调用的 `tool_call.id`，所以过程能准确落到对应卡片

## 5. 会话持久化

目录：`~/.go-stress/sessions/`（`GO_STRESS_LLM_CONFIG` 只改配置文件路径，不改会话目录）

单个会话就是一个 JSON 文件：

```json
{
  "id": "s-20261119-abc123",
  "title": "给下单接口做 50 并发压测",
  "created_at": "2026-05-16T10:00:00Z",
  "updated_at": "2026-05-16T10:05:00Z",
  "turns": [
    { "role": "user", "content": "…", "at": "…", "images": ["data:image/png;base64,…"] },
    {
      "role": "assistant",
      "content": "…",
      "at": "…",
      "steps": 4,
      "tool_calls": 5,
      "elapsed_ms": 8120,
      "usage": { "prompt_tokens": 6200, "completion_tokens": 800, "total_tokens": 7000 },
      "direct": false
    }
  ]
}
```

读写都经过 `session.Store`，文件名做 ID 合法性校验，写入走临时文件 + 重命名，避免半截文件列表只返回元信息（标题、时间、轮数），不带正文，避免一次拉全量历史

## 6. 记忆

存储分两份文件，都在 `~/.go-stress/memory/` 下：`memories.json` 存元数据与正文，可直接编辑；`vectors.json` 单独存召回向量，命中计数刷新时只重写小文件，不必重写整份向量

- **召回**：查询词取最近两条用户输入（「那这个并发呢」这类省略主语的追问也能召回上文），先尝试 embedding（端点/密钥可独立配置为 `GO_STRESS_EMBED_*`），拿到向量后与关键词得分比大小，取前 5 条拼成「已知事实」注入系统提示词，总长 1200 字封顶；没有向量时退化为关键词匹配。向量低于 0.3、关键词加权覆盖率低于 0.2 的条目直接丢弃，避免把噪音拼进提示词
- **分词**：中文按二元组、英文数字按整词，过滤停用词并去重；全角与 ASCII 标点一律当分隔符，不会切出「，上」这种匹配不上的词；英文按整词匹配，不会让 `hi` 命中 `this`；关键词得分用 IDF 加权，越少见的词权重越高，长提问也不会被稀释
- **近似去重**：完全相同或分词集合 Jaccard ≥ 0.9 的文本只保留一条，保留更完整的表述，避免自动提炼的同义变体把上限槽位占满
- **淘汰**：总量上限 2000 条；24 小时内写入的记忆受保护，不会被命中次数为 0 立刻淘汰，其余按命中次数与更新时间排序
- **写入**：命中计数在内存里累加，2 秒窗口内合并落盘，不阻塞对话主链路；向量化用 12 秒超时（召回只给 3 秒），失败就按关键词入库
- **容错**：记忆文件损坏时先改名成 `memories.json.corrupt-<时间戳>` 备份，再以空集启动，下次写入不会覆盖原数据
- **自动提炼**：每轮结束后异步跑一次（不阻塞已返回的答案），只挑事实、偏好、结论三类，最多 3 条；解析时按括号配平截取第一个 JSON 数组，模型在数组前后加说明也能解析；一批只调一次 embedding；提问短于 4 字或答案短于 20 字直接跳过，寒暄、一次性命令、密钥、临时数据不入库
- **手动兜底**：`/remember` 与 `POST|DELETE /api/v1/assistant/memory` 的增删写同一份存储，条目用 `source` 区分 `auto` / `manual`
- **开关**：`GO_STRESS_MEMORY=false` 关闭整个记忆，`GO_STRESS_MEMORY_AUTO=false` 只关自动提炼
- **指标**：`GET /api/v1/assistant/memory` 的 `stats` 返回总数、上限、召回次数、命中/未命中次数、关键词降级次数、落盘次数与失败数、加载错误，以及向量化调用/失败数、召回注入次数、自动提炼产出与入库数

## 7. 技能

两类来源，同一个注册表：

- **内置**（`skill/skill.go`）：服务压测、接口转用例、结果归因、集群部署、压不上去排查、浏览器、界面走查、团队协作、动态签名脚本、gRPC、数据驱动、数据源处理器、CI 门禁、混沌注入、容量规划、WebSocket、JMeter 互转、文档导入、录制回放、压测观测、基线对比、配置体检，外加 SQL 专项；每个技能各带一段 `instructions`
- **自定义**（`skill/store.go`）：`~/.go-stress/skills/*.yaml`，按目录 mtime 签名热加载，写错一个文件只影响它自己，错误在 `GET /assistant/skills` 的 `load_errors` 里返回

三条入口共享同一套匹配：斜杠命令 `/api-case …`、`@` 面板里的技能项、以及没手动选时的自动命中（`Registry.Match`）命中后 `PromptBlock()` 追加到系统提示词，工具白名单可随技能收窄

## 8. 浏览器实时画面

`browser_api.go` 的四个接口全部代理到 `mcp.Server` 的浏览器能力：

| 接口 | 方法 | 作用 |
|---|---|---|
| `/assistant/browser/live` | GET | 当前地址、标题、最近动作、是否有客户端在推流 |
| `/assistant/browser/frame` | GET | 抓一帧 JPEG，前端当 `<img>` 轮询 |
| `/assistant/browser/stream` | GET | SSE 推帧（CDP screencast），有变化才推，15 秒心跳 |
| `/assistant/browser/window` | POST | 切无头 / 真实窗口，返回最后一个页面地址 |

浏览器按需启动：第一次调用 `browser_*` 工具才拉起，需要 `GO_STRESS_BROWSER_ENABLED=true`Web 与终端共用一个 Chrome profile

## 9. 失败与边界

| 场景 | 行为 |
|---|---|
| 模型未配置 | 接口 503，页面提示去配置；其他功能不受影响 |
| 单次模型超时 | 默认 120 秒，返回错误事件并结束本轮 |
| 模型报错 / 没返回内容 | `error` 事件，已产生的正文保留 |
| 达到步数或工具数上限 | 先给当前结论，再发 `error` 说明触发了哪道闸门 |
| 会话超过 15 分钟 | 强制停止，提示缩小范围 |
| 用户点「停止」 | 取消 context，工具与模型一起中断，已收到的内容保留 |
| 只停某条工具 | `POST /assistant/tools/{id}/cancel`，取消后按普通错误回填模型，整轮继续 |
| 工具需要授权但无人响应 | 120 秒后按拒绝处理，模型拿到拒绝原因 |
| 浏览器推送断流 | 心跳保活；前端重连后重新拉状态 |
| 会话文件损坏 | 读失败按「会话不存在」处理，不影响其他会话 |

## 10. 扩展点

| 要做什么 | 改哪里 |
|---|---|
| 加一个模型可调用的工具 | `mcp/<子包>` 注册（见 [MCP](mcp.md)），助手自动可见，无需改 assistant |
| 加一个只读快捷路由 | `route.go` 的 `directRules`，只能放无参数、结果确定的工具 |
| 加一个子 agent 角色 | `agent/roles.go` 的 `defaultRoles`：名字、提示词、工具白名单、步数 |
| 加一个内置技能 | `skills.go` 的 `builtinSkills`，或直接在 `~/.go-stress/skills/` 放 YAML |
| 加一个前端卡片 | `web/src/pages/assistant/types.ts` 扩 `ToolRun`，`events.ts` 合并事件，`tool-card.tsx` 渲染 |
| 加一个 SSE 事件 | `assistant/service.go` 的 `Event` 加字段，`events.ts` 加分支，本文第 4 节补表 |
