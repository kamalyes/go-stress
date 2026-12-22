# AI 助手模块架构

`internal/assistant/` 是 go-stress 的 AI 助手核心，运行在 Master 进程内
Web 控制台（`web/src/pages/assistant/`）、终端（`internal/chat/`）、TUI（`internal/terminal/`）与 MCP 共用同一套工具注册表和模型配置

配套阅读：

- 图集：[助手结构图](../uml/assistant.md)
- 工具循环与子 agent：[工具循环与子 agent](assistant-agents.md)
- 使用方式与配置项：[AI 助手使用指南](../guides/assistant.md)
- MCP 接入：[MCP](mcp.md)

## 1. 职责边界

| 属于助手 | 不属于助手 |
|---|---|
| 组装上下文（系统提示词、历史摘要、技能、资源、知识、记忆、附件） | 真正发压（执行器与分布式 worker） |
| 模型调用、工具循环、子 agent 编排、SSE 事件与后台 run | 工具实现（`internal/mcp/stress`、`internal/mcp/ops`、`internal/mcp/browser` 等） |
| 会话落盘、回放、导出、分支、记忆/知识/技能治理 | 控制台全局路由与布局（`web/src/app.tsx`） |
| 审批、工具取消、目标闸门、试跑失败自愈 | 模型服务本身（任意 OpenAI 兼容端点） |
| 实时画面代理、宠物/通知/Hub 数据 | Master 鉴权、任务队列、集群调度 |

工具对助手是统一接口：`Specs()` 给出定义，`CallTool()` 执行；同一套编排同时服务 Web、终端 `chat`、TUI 与 MCP 客户端

## 2. 目录与文件职责

| 位置 | 职责 |
|---|---|
| `service.go`、`run.go` | `HandleChat`、系统提示与上下文拼装、工具循环、SSE 写入、后台 run（事件缓冲、断线重连、steer、stop） |
| `route.go`、`direct_stream.go` | 固定参数只读工具直出规则与流式补充结论 |
| `difficulty.go`、`tool_router.go` | 提问难度识别（easy/normal/hard）；按意图裁剪工具候选集与 `/tool-router` 统计 |
| `goal.go`、`heal.go` | 压测目标闸门（goal）；试跑失败诊断、补丁、apply/rollback（heal） |
| `prompt.go`、`context_api.go`、`tips.go`、`about_format.go` | 系统提示词、`@` 候选、推荐词、身份问题排版 |
| `sessions_api.go`、`sessions_replay.go`、`sessions_export.go`、`session/store.go` | 会话 CRUD、stream/fork/stop/steer、回放、Markdown/JSON 导出、`sql-memory` 清理；落盘 `~/.go-stress/assistant-sessions/` |
| `agents_api.go`、`agent/` | 角色注册表、自定义角色落盘、`task` 虚拟工具、显式角色派发、子 agent 执行器 |
| `approval.go`、`approval_policy.go` | 审批模式、策略 JSON（allow/deny/ask）、授权挂起、审计与超时 |
| `tools_api.go`、`tools_catalog_api.go` | 单条工具取消、技能沙箱拦截、工具目录 |
| `memory_api.go`、`memory/` | 自动提炼、手动增删查、向量+关键词混合召回、去重与淘汰 |
| `knowledge_api.go`、`knowledge/` | 上传/URL/JSON 收录、解析分块、混合检索、按 scope 隔离 |
| `resource/`、`resource_block.go` | 内置与落盘资源库、`stress_resource_*`、提示词资源块 |
| `skill/`、`skillguard/`、`sandbox_tools.go`、`skills_import_api.go` | 内置技能、YAML 自定义技能、包导入校验、工具沙箱 |
| `llm/`、`modelcatalog/`、`model_catalog_api.go`、`model_catalog_route.go`、`settings_api.go`、`store.go` | 单/多通道模型、按角色路由、模型目录、`llm.json` 热更新、密钥脱敏 |
| `channels_api.go`、`usage_api.go`、`usage_report.go` | 通道配置与 token 预算、用量与成本聚合 |
| `hub.go`、`notifications_api.go`、`pet.go`、`pet_persona.go`、`internal/pet` | Hub 快照、通知中心、宠物台词/人设/提醒/气泡与表情动画（无语音） |
| `browser_api.go` | 实时画面 4 个接口，代理 `internal/mcp/browser` |
| `sql_assist.go` | SQL 工作台 generate/explain/optimize、会话记忆写回与清理 |
| `eval/`、`cmd/go-stress/eval.go` | 内置 6 类评测场景、结果落盘与 A/B 对比 |
| `metrics.go` | 把 MCP、模型通道、助手工具、知识检索、审批、控制面 HTTP 指标写入 `internal/infra/metrics` |
| `cli_api.go` | 终端模型列表/切换与角色清单出口 |
| 前端 `web/src/pages/assistant/`、`agents/`、`knowledge/`、`tools/`、`hub/`、`observability/`、`runs/` | 会话页、角色页、知识库、工具目录、Hub、可观测与运行历史对比 |

## 3. HTTP 接口总览

均挂在 Master 控制台，前缀 `/api/v1/assistant`（注册见 `internal/app/server/console_routes.go`）

| 接口 | 方法 | 说明 |
|---|---|---|
| `/chat` | POST | 发起一轮会话，响应为 SSE |
| `/status` | GET | 配置来源、模型、工具/技能/会话计数、限制、宠物与通知状态 |
| `/context?q=` | GET | 输入框 `@` 候选文件（最多 80 个，扫 4 层） |
| `/hub` | GET | 全局快照：运行中的轮次、待审批、最近会话、今日 token、审批模式 |
| `/settings` | GET / PUT / POST | 读写模型配置、审批模式、多通道与预算，密钥脱敏 |
| `/sessions` | GET / POST | 列表与新建会话 |
| `/sessions/{id}` | GET / PATCH / PUT / DELETE | 详情、改名、删除 |
| `/sessions/{id}/stream` | GET | 重连正在运行的轮次（等待 25 秒，先发 `run_state`） |
| `/sessions/{id}/fork` | POST | 复制会话 |
| `/sessions/{id}/stop` | POST | 停止当前轮次 |
| `/sessions/{id}/steer` | POST | 中途插话，下一步并进上下文 |
| `/sessions/{id}/replay` | GET | 按时间线回放一轮事件 |
| `/sessions/{id}/export` | GET | 导出 Markdown / JSON |
| `/sessions/{id}/sql-memory` | DELETE | 清除 SQL 工作台写入该会话的记忆 |
| `/skills` | GET / POST | 技能列表与创建（复用 `skill_create`） |
| `/skills/import` | POST | 导入技能包（`dir` / `files` 平铺注册并套用沙箱，其余复用 MCP `skill_import`） |
| `/tools` | GET | 工具目录（按分组）与 MCP 接入提示 |
| `/tools/{id}/cancel` | POST | 取消单条进行中的工具调用 |
| `/agents` | GET / POST / DELETE | 角色列表、创建/更新/复制、删除自定义角色 |
| `/tool-router` | GET / DELETE | 工具路由统计与清空 |
| `/memory` | GET / POST / DELETE | 记忆查询、写入、删除 |
| `/knowledge` | GET / POST / DELETE | 知识库列表/检索、上传/URL/JSON、删除 |
| `/approval-mode` | GET / POST | 读取/切换审批模式 |
| `/approval-policies` | GET / POST / DELETE | 审批策略列表、保存、删除 |
| `/approvals/{id}` | POST | 裁决挂起的授权请求 |
| `/heals/{id}` | GET | 读取试跑失败自愈诊断与补丁 |
| `/heals/{id}/apply`、`/heals/{id}/rollback` | POST | 应用或回滚自愈补丁 |
| `/usage` | GET | token 用量与成本汇总（`range=7d`、`granularity`） |
| `/channels` | GET / POST / PUT | 多通道列表、保存与预算 |
| `/models` | GET | 可用模型清单 |
| `/model` | POST | 切换当前模型并落盘 |
| `/model-catalog` | GET | 模型目录、套餐/能力/价格与角色解析 |
| `/notifications` | GET / POST | 通知列表（`unread`、`limit`）、标记已读/全部已读/忽略 |
| `/browser/live`、`/browser/frame`、`/browser/stream` | GET | 浏览器状态、单帧 JPEG、SSE 推帧 |
| `/browser/window` | POST | 切换无头/真实窗口 |

相关控制面接口：

| 接口 | 说明 |
|---|---|
| `GET /api/v1/observability/runtime?window=15m` | 运行时指标快照，窗口支持 `5m/15m/30m/60m` |
| `POST|GET /api/v1/report-compare` | 多轮报告对比：`runs[]` 或 `run_ids[]`，前端最多选 6 轮，返回对比结果与 Markdown |
| `GET|POST|DELETE /api/v1/mcp/remote`、`POST /api/v1/mcp/remote/test` | 远程 MCP 管理、连通性测试 |
| `POST /api/v1/datasources/{name}/ai-sql` | SQL 工作台 AI 生成/解释/优化（`internal/server/service/datasource`） |

## 4. 一轮会话生命周期

入口是 `POST /api/v1/assistant/chat`（`service.go`），执行顺序：

1. **校验**：只接受 POST，请求体上限 1MB；模型未配置直接 503；校验预算
2. **归一化**：`normalizeTurns` 只保留最近 40 条、单轮最多 4 张图且单张不超过 8MB，图片仅接受 `data:image/*` 与 `http(s)` URL
3. **合并历史**：`prepareSession` 以服务端会话为准，按 `session_id` 合并提问；`mode=retry` 重跑最后一条回答，`mode=edit` 回退最后一组问答
4. **建后台 run**：`beginRun` 登记运行与事件缓冲，HTTP 断开不影响执行；`/stream` 重连补发历史事件，`/steer` 插话，`/stop` 取消本轮
5. **选路径**：显式 `role` → `runExplicitAgent`；命中直出规则 → `runDirect`；其余 → `runSession` 工具循环
6. **收尾**：落盘轮次与统计（正文、步数、工具数、耗时、token、工具记录、时间线），异步提炼记忆，更新 goal/heal/pet/通知与用量；首轮自动定名并补发 `session`

### 4.1 工具循环与闸门

| 闸门 | 默认值 | 说明 |
|---|---|---|
| `MaxSteps` | 26（面板可调，上限 64） | 模型决策轮数；Runner 续步压缩见 [子 agent](assistant-agents.md) |
| `MaxToolCalls` | 64，`0` 不限制 | 单轮工具调用总量 |
| `maxSessionDuration` | 15 分钟 | 整轮总时长上限 |
| 工具候选 | 18 | 超过后由 `tool_router` 按意图、技能白名单与历史权重裁剪 |
| 工具结果截断 | 模型 12000 / 前端 40000 字符 | 防止上下文与事件过大 |
| 并行策略 | 仅整轮都是 `task` 调用时并发 | 其余工具串行，避免改文件/抢端口 |

每轮流程：

- `StreamGenerateContent` 流式产出正文与 `reasoning`，增量转 `text` / `reasoning` 事件
- 无工具调用 → 发 `done`；有 → 发 `tool_start`，执行前过审批与技能沙箱，完成后发 `tool_end`，结果按 `tool_call_id` 回填
- 同一轮多个 `task` 并发执行，结果按模型给出的顺序回填；子 agent 过程用 `agent_*` 事件回传
- 历史超过 12 条时更早轮次压成 600 字以内摘要，最近 12 条原文单条超过 8000 字符截断；发生压缩时下发 `context` 事件

### 4.2 直出快路径

`route.go` 的 `directRules` 按顺序匹配，输入超过 200 字符直接交给模型，直出内容最多展示 6000 字符

| 顺序 | 工具 | 典型问法 |
|---|---|---|
| 1 | `stress_about` | 「你是谁」「谁开发的」 |
| 2 | `stress_report_analyze` | 「分析一下最近的报告」 |
| 3 | `stress_report_list` | 「跑过哪些」「历史报告」 |
| 4 | `cluster_tasks` | 「有哪些任务」「正在跑的任务」 |
| 5 | `stress_capabilities` | 「你有哪些工具」 |
| 6 | `stress_config_schema` | 「配置怎么写」 |
| 7+ | `stress_record`（start/stop/clear/status/ca/analyze） | 「开始录制」「录制状态」「分析录制」 |

带 `mutating` 的录制规则遇到「为什么/怎么/失败」等问句时不接管；`GO_STRESS_LLM_DIRECT=0` 关闭直出，`GO_STRESS_LLM_DIRECT_SUMMARY=0` 只关补充结论

### 4.3 难度识别与工具路由

- `difficulty.go` 按输入关键词、长度与工具需求打分，分为 `easy` / `normal` / `hard`，随 `meta` 下发 `difficulty`、`difficulty_score`、`difficulty_reasons`
- `tool_router.go` 在工具数超过 18 时按意图关键词、技能白名单与历史权重选子集；使用记录支持 `GET /tool-router` 查看、`DELETE /tool-router` 清空

## 5. SSE 协议

`Event` 是唯一载荷结构，字段按类型取子集；长任务每 15 秒发 `: ping` 保活

| 事件 | 发送时机 | 关键字段 |
|---|---|---|
| `session` | 建流、首轮定名、改名后 | `session_id`、`session_title` |
| `meta` | 建流后 | `model`、`tools`、`tips`、`skill`、`skill_auto`、难度字段 |
| `run_state` | 重连恢复 | `session_id`、`question`、`images`、`running` |
| `text` / `reasoning` | 正文 / 思考增量 | `delta` |
| `tool_start` / `tool_end` | 工具调用前后 | `id`、`name`、`arguments`、`ok`、`content`、`truncated`、`elapsed_ms` |
| `agent_start` / `agent_step` / `agent_end` | 子 agent 过程 | `agent_id`、`role`、`kind`、`status`、`step`、`seq`、`name`、`detail`、`elapsed_ms`、`answer`、`steps`、`tool_calls` |
| `approval` / `approval_result` | 授权挂起 / 裁决 | `approval`、`ok`、`scope`、`message` |
| `goal` | 压测工具返回目标判定 | `goal`（状态、判定、目标指标、达成情况） |
| `heal` | 试跑失败生成/应用/回滚自愈 | `heal`（分类、摘要、补丁、diff、状态） |
| `context` | 历史被压缩或读取 | `context`（总轮数、原文轮数、压缩轮数、摘要、意图索引） |
| `sandbox` | 技能启用沙箱或触发越界 | `skill`、`sandbox`、`name`、`message` |
| `steer` | 中途插话被并入 | `message` |
| `pet` | 任务进度触发情绪 | `pet`（mood、line、effect、burst、seed） |
| `stopped` | 用户停止 | — |
| `done` | 正常结束 | `answer`、`steps`、`tool_calls`、`usage`、`direct` |
| `error` | 失败或触顶 | `message` |

## 6. 会话持久化与回放

- 目录：`~/.go-stress/assistant-sessions/`，可用 `GO_STRESS_ASSISTANT_SESSIONS` 覆盖
- 单个会话一个 JSON，`Turn` 保存正文、图片、模型、耗时、token、工具记录（截断 1200 字符）与时间线事件（单轮最多 200 条、单条说明 300 字符）；`maxTurns=400` 做容量兜底
- 列表只返回元信息（标题、时间、轮数），读写在 `session.Store` 中做 ID 校验与临时文件重命名
- 回放：`GET /sessions/{id}/replay` 按 `Timeline` 还原一轮的模型、工具、审批、agent、goal、error、done 事件
- 导出：`GET /sessions/{id}/export?format=markdown|json`；`fork` 复制会话；`steer` 插话随轮次落盘

## 7. 记忆 / 知识库 / 资源库

| 能力 | 位置 | 存储与要点 |
|---|---|---|
| 长期记忆 | `memory/`、`memory_api.go` | `~/.go-stress/memory/memories.json` 与 `vectors.json`；最近两条用户输入召回，向量相似度 ≥ 0.3 或关键词覆盖率 ≥ 0.2，取前 5 条且总长 1200 字；上限 2000 条、Jaccard ≥ 0.9 去重、24 小时保护；自动提炼最多 3 条事实/偏好/结论（提问 ≥ 4 字且回答 ≥ 20 字）；命中计数 2 秒合并落盘，向量化 12 秒超时、损坏文件备份 `.corrupt-<时间戳>` |
| 知识库 | `knowledge/`、`knowledge_api.go` | `~/.go-stress/knowledge`（`GO_STRESS_KNOWLEDGE_DIR`）；支持 txt/md/html/docx/xlsx/pdf 上传（单文件 20MB、正文 200 万字符）、URL 抓取与 JSON 写入；600 字分块、80 字重叠；关键词下限 0.08、向量下限 0.25、RRF(k=60) 融合；召回 Top4 且总长 1800 字；作用域 `global` / `case:<id>` / `plan:<id>` |
| 资源库 | `resource/`、`resource_block.go` | `~/.go-stress/resources`（`GO_STRESS_RESOURCES_DIR`）；首次自动写入种子（示例、配置片段、排障项、模板等）；`stress_resource_search` / `stress_resource_read` 检索；同库可选注入提示词 |
| 记忆开关 | `GO_STRESS_MEMORY`、`GO_STRESS_MEMORY_AUTO`、`GO_STRESS_MEMORY_DIR`、`GO_STRESS_EMBED_BASE_URL/API_KEY/MODEL` | 关闭记忆 / 关闭自动提炼 / 目录与独立 embedding；`GET|POST|DELETE /api/v1/assistant/memory` 管理 |

## 8. 技能与沙箱

- 内置技能由 `skill/skill.go` 提供，共 **43 个**：24 个通用技能（压测、接口用例、归因、集群部署、排障、浏览器、界面走查、团队协作、脚本签名、gRPC、数据驱动、数据源处理器、CI 门禁、混沌、容量、WebSocket、Kafka、Redis、JMeter、文档导入、录制回放、观测、基线、配置体检）与 19 个 SQL 专项（EXPLAIN/索引/慢 SQL/分页/窗口函数/去重/时序/JSON/批量更新/安全写/质量/对账/方言/全文/递归/分位/锁/膨胀/迁移）
- 自定义技能位于 `~/.go-stress/skills/*.yaml`（`GO_STRESS_SKILLS_DIR`），按 mtime 热加载；`GET /skills` 的 `load_errors` 返回解析失败
- 入口：`/技能名` 斜杠命令、输入框技能项、自动匹配 `Registry.Match`；命中后用 `PromptBlock()` 追加规则并可按 `Tools` 收窄白名单
- 沙箱：`skill/sandbox.go` 校验路径前缀、命令正则、网络域名与输出截断；主会话与子 agent 共用 `sandbox_tools.go` 包装，违规写入审计并推 `sandbox` 事件
- 技能导入：`POST /api/v1/assistant/skills/import` 支持 `dir` / `files` 包导入与 MCP `skill_import`；`skillguard` 校验来源、包结构与体积；导入默认套用沙箱

## 9. 审批、安全与工具治理

| 审批模式 | 行为 |
|---|---|
| `manual`（默认） | 白名单外或敏感工具弹授权卡片，120 秒超时按拒绝处理 |
| `auto` / `full` | 自动放行并记录审计（当前行为一致，按风险分级留待扩展） |
| `custom` | 不弹卡片，只允许策略与永久白名单放行，未命中直接拒绝 |

- 策略优先于模式：`approval_policy.go` 支持 `allow` / `deny` / `ask`，匹配维度 `kinds`、`tools`（支持前缀通配）、`risk_levels`、`command_patterns`、`path_prefixes`、`host_patterns`；`priority` 越大越先命中；策略落盘 `~/.go-stress/approval-policies.json`（`GO_STRESS_APPROVAL_POLICIES`）
- 高风险工具（`shell_run`、`workspace_write`、`workspace_edit`、`stress_run`、`stress_import_run`、`stress_record`、`browser_eval` 与所有 `remote__*` 远程工具）走审批，`browser_host` 域名授权单列
- 独立 MCP 进程未挂审批器时敏感工具不拦截；控制台助手内会走上述审批
- 裁决接口 `POST /api/v1/assistant/approvals/{id}`，支持 `decision`（allow/deny）、`scope`（session/always）、`message`、`rule`；授权与沙箱越界都写入审计
- 单条工具可经 `POST /api/v1/assistant/tools/{id}/cancel` 独立取消，不影响整轮

## 10. 模型通道、预算与用量

- 设置优先级：面板落盘 `~/.go-stress/llm.json`（`GO_STRESS_LLM_CONFIG`）> 环境变量 `GO_STRESS_LLM_BASE_URL/API_KEY/MODEL/MAX_STEPS/MAX_TOOL_CALLS/TIMEOUT_SECONDS/DIRECT`
- 密钥只写不读，只返回 `api_key_set`；保存时做连通性验证，失败不回滚
- `channels_api.go` 与 `llm/router.go` 支持多通道与按角色（主模型/agent/embedding）选择，失败按通道策略切换；可设日/月/会话 token 预算并在超限时阻断
- `modelcatalog/` 内嵌模型目录（提供商、模型、能力、价格、角色映射、候选模型），`GET /model-catalog` 返回并解析当前角色；支持目录覆盖文件
- `usage_report.go` 聚合会话 token 与估算成本，`GET /usage?range=7d` 按天/模型/通道拆分
- 相关接口：`GET /models`、`POST /model`、`GET|POST|PUT /channels`、`GET /model-catalog`

## 11. 目标、自愈、Hub、通知与宠物

| 能力 | 实现 | 要点 |
|---|---|---|
| 目标闸门 | `goal.go` | 解析 `stress_run` / `stress_goal_check` 结果生成 Goal（状态、判定、目标指标、达成情况），存会话并推 `goal` 事件 |
| 试跑自愈 | `heal.go` | 对试跑失败诊断分类、生成补丁与 diff，`GET /heals/{id}`、`POST /heals/{id}/apply|rollback`，结果推 `heal` 事件 |
| Hub | `hub.go` | `GET /hub` 汇总运行中轮次、待审批、最近会话、今日 token、审批模式 |
| 通知中心 | `notifications_api.go` | `GET /notifications?unread&limit`、`POST` 支持 `read` / `all_read` / `dismiss`；CLI `go-stress notify` 可查看与全部已读 |
| 宠物 | `pet.go`、`pet_persona.go`、`internal/pet`、`web/src/pages/assistant/pet.tsx` | 服务端按任务进度推 `pet` 情绪指令（台词、表情、特效、burst）；人设可覆盖 `~/.go-stress/pet-personas.json`（`GO_STRESS_PET_PERSONAS`）；提醒落盘 `~/.go-stress/pet-reminders.json`（`GO_STRESS_PET_REMINDERS`），MCP 工具 `pet_remind` 创建；**仅气泡台词与 SVG/CSS 表情动画，无语音、无音频** |
| SQL 工作台 | `sql_assist.go` | `generate` / `explain` / `optimize`；可按 `session_id` 关联助手会话或落默认组「SQL 工作台 · 默认」；写回带固定前缀的轮次，`DELETE /sessions/{id}/sql-memory` 清除 |

## 12. 浏览器实时画面

`browser_api.go` 代理 `internal/mcp/browser`：

| 接口 | 方法 | 作用 |
|---|---|---|
| `/api/v1/assistant/browser/live` | GET | 状态、地址、标题、最近动作 |
| `/api/v1/assistant/browser/frame` | GET | 抓单帧 JPEG |
| `/api/v1/assistant/browser/stream` | GET | SSE 推帧（CDP screencast，约 14fps，最多 960×600） |
| `/api/v1/assistant/browser/window` | POST | 切换无头/真实窗口 |

浏览器按需启动；Master 需 `GO_STRESS_BROWSER_ENABLED=true`，终端 `go-stress chat` 默认开启（显式设 `0` 可关）；Web 与终端共用同一 Chrome profile

## 13. 评测与可观测

- 评测：`internal/assistant/eval` 内置 6 类场景（配置生成、依赖链修复、失败归因、报告解读、脚本编写、知识库问答），`go-stress eval list|run|compare` 执行并对比基线/候选，结果落盘 `~/.go-stress/evals`（`GO_STRESS_EVAL_DIR`）；`compare` 输出各场景得分、回归/改进清单
- 可观测：助手在 MCP、模型通道、助手工具、知识检索、审批、控制面 HTTP 调用处记录 `metrics.DefaultRegistry()`；`GET /api/v1/observability/runtime` 与 Prometheus 文本端点共用同一注册表，返回 `MCP`、`MCPTools`、`Models`、`Tools`、`Approvals`、`Knowledge`、`HTTP` 与趋势 `Trend`（分区 `mcp/model/tool/knowledge/http`，每 10 秒采样，默认 15 分钟、最大 60 分钟）；控制台页面 `web/src/pages/observability/index.tsx` 每 5 秒轮询
- 多轮报告对比：`/api/v1/report-compare` 读取多份 `report.json` 生成指标差异、置信区间与趋势（前端 `web/src/pages/run/compare-panel.tsx` 最多 6 轮，可下载 Markdown）；与助手 `stress_report_analyze` 互补

## 14. 失败与边界

| 场景 | 行为 |
|---|---|
| 模型未配置 | 接口 503，页面提示去配置；其他功能不受影响 |
| 单次模型超时 | 默认 120 秒，返回错误并结束本轮 |
| 达到步数/工具数/时长上限 | 保留已产生内容，发 `error` 说明触发的闸门 |
| 用户停止 | 取消 context，模型与工具一起中断，保留已收内容并发 `stopped` |
| 单条工具取消 | 取消后按普通错误回填，整轮继续 |
| 授权无人响应 | 120 秒后拒绝，模型收到拒绝原因 |
| 会话文件损坏 | 读失败按「会话不存在」处理，不影响其他会话 |
| 浏览器推送断流 | SSE 心跳保活，前端重连后拉状态 |
| 技能沙箱越界 | 返回拒绝原因并写审计，推 `sandbox` 事件 |

## 15. 扩展点

| 要做什么 | 改哪里 |
|---|---|
| 加模型可调用工具 | `internal/mcp/<子包>` 注册（见 [MCP](mcp.md)），助手自动可见 |
| 加只读快捷路由 | `route.go` 的 `directRules`，只允许固定参数、结果确定的工具 |
| 加子 agent 角色 | `agent/roles.go` 内置定义，或 `~/.go-stress/agent-roles.json` / `POST /api/v1/assistant/agents` 自定义（见 [子 agent](assistant-agents.md)） |
| 加内置技能 | `skill/skill.go` 的 `builtinSkills`，或落盘 `~/.go-stress/skills/*.yaml` |
| 加前端卡片 | `web/src/pages/assistant/types.ts` 扩 `ToolRun`，`events.ts` 合并事件，`tool-card.tsx` 渲染 |
| 加 SSE 事件 | `internal/assistant/service.go` 的 `Event` 加字段，`web/src/pages/assistant/events.ts` 加分支，本文第 5 节补表 |
| 加审批策略 | 控制台策略页或 `POST /api/v1/assistant/approval-policies` |
