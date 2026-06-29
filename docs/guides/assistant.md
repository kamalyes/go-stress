# AI 助手（Web 会话）

控制台里的「AI 助手」页是一个终端式会话：描述你要压什么，它自己写配置、校验、小流量试跑，
再把结果读回来做归因工具调用的参数与结果会展开成卡片，YAML 可以一键带到「新建压测」

> 这一篇讲**怎么用**想知道它内部怎么跑、SSE 有哪些事件、子 agent 怎么并发，看
> [助手模块架构](../architecture/assistant.md) 与 [助手结构图](../uml/assistant.md)

## 配置

助手在 Master 进程内运行，有两种配置方式，**Web 设置面板优先**：

1. 页面右上角齿轮（或未配置时的「去配置模型」）→ 填端点 / 模型 / 密钥 → 保存
   写盘后立即生效，不需要重启；保存时会顺手请求一次模型验证连通性，密钥失效能当场看到原因
2. 环境变量（适合容器与编排）：

```bash
export GO_STRESS_LLM_BASE_URL=https://api.deepseek.com/v1
export GO_STRESS_LLM_API_KEY=sk-xxx
export GO_STRESS_LLM_MODEL=deepseek-v4.1-flash

go-stress -mode master -http-port 8080
```

| 环境变量 | 必填 | 默认值 | 说明 |
|:---------|:-----|:-------|:-----|
| `GO_STRESS_LLM_BASE_URL` | 是 | 空 | OpenAI 兼容端点（以 `/v1` 结尾） |
| `GO_STRESS_LLM_API_KEY` | 否 | 空 | 认证密钥；本地 Ollama / vLLM 可留空或随便填 |
| `GO_STRESS_LLM_MODEL` | 是 | `deepseek-v4.1-flash` | 模型名 |
| `GO_STRESS_LLM_MAX_STEPS` | 否 | `26` | 工具循环轮数上限（面板可改，最大 64）；单次会话另有 15 分钟总时长上限 |
| `GO_STRESS_LLM_MAX_TOOL_CALLS` | 否 | `64` | 一次会话里工具调用总数上限（一轮可含多个调用）；`0` 表示不限制 |
| `GO_STRESS_LLM_TIMEOUT_SECONDS` | 否 | `120` | 单次模型调用超时（面板可改，10-600） |
| `GO_STRESS_LLM_CONFIG` | 否 | `~/.go-stress/llm.json` | Web 设置的落盘路径 |
| `GO_STRESS_LLM_DIRECT` | 否 | 开启 | 置 `0` 关闭「明确的只读意图直接调工具」的快捷路径 |
| `GO_STRESS_LLM_DIRECT_SUMMARY` | 否 | 开启 | 置 `0` 关闭直出结果后的模型补充结论 |

优先级：**面板保存的文件 > 环境变量**文件里没写的字段（比如没填密钥）回退到环境变量；
面板里勾选「清除已保存的密钥」才算显式清空密钥只写不读，`status` / `settings` 接口只返回
`api_key_set: true/false`，文件权限固定 `600`

常见组合：

```bash
# OpenAI
export GO_STRESS_LLM_BASE_URL=https://api.openai.com/v1
export GO_STRESS_LLM_MODEL=gpt-4o-mini

# 本地 Ollama（先 ollama pull qwen2.5:14b）
export GO_STRESS_LLM_BASE_URL=http://127.0.0.1:11434/v1
export GO_STRESS_LLM_API_KEY=ollama
export GO_STRESS_LLM_MODEL=qwen2.5:14b
```

未配置时页面会显示提示，接口返回 503，不影响其他功能

## 命令行会话

不想开浏览器时，直接在终端里进入会话：

```bash
go-stress chat
# 等价于
go-stress -mode chat
```

进入后就是「你说话、它动手」：

```text
❯ 用 https://httpbin.org/get 写个用例，50 并发跑 10 秒，先小流量验证
  ⚙ stress_config_schema
  ✓ stress_config_schema 3ms
    输出 120 行（/last 查看全文）
  ⚙ stress_run {"concurrency":1,"requests":1}
  ✓ stress_run 820ms
    输出 26 行（/last 查看全文）
  ...
  — 4 步 · 5 次工具 · 8120 tokens
```

| 命令 | 作用 |
|:-----|:-----|
| `/help` | 命令列表 |
| `/tools` | 当前可用工具 |
| `/model [名]` / `/models` | 列出并切换模型 |
| `/agent [名]` / `/agents` | 切换子 agent 角色；`/agent off` 回到主线 |
| `/plan` / `/task` / `/node` / `/notify` | 查看 Master 上的计划、任务、节点与通知（读取 `GO_STRESS_MASTER_URL`） |
| `/config` | 模型配置与来源 |
| `/last` | 上一条工具结果全文（YAML、指标 JSON） |
| `/memory` / `/remember <内容>` | 查看自动记住的内容 / 手动写入长期记忆（与 Web 同一份存储） |
| `/skills` / `/skill <名>` | 列出技能 / 启用技能（`/skill off` 关闭，也可直接 `/技能名 [提问]`） |
| `/sessions` / `/open <n>` / `/rm <n>` | 会话标签栏切换、续聊与删除（与 Web 会话落盘同一个目录） |
| `/ecosystem <词>` / `/eco` | 检索 MCP Registry 与各 AI 客户端的技能 |
| `/window` / `/headless` | 切真实浏览器窗口 / 切回无头模式 |
| `/new` | 清空上下文 |
| `/exit` / `/quit` | 退出 |

- 配置与 Web 面板 / MCP 完全共用：环境变量或 `~/.go-stress/llm.json`，CLI 不用单独配
- 能力与 Web 助手一致：工具集、系统提示词、技能注册表、长期记忆、会话存储全部共用同一份
  （浏览器需 `GO_STRESS_BROWSER_ENABLED=true`，可用 `/tools` 确认是否注册成功）；
  终端聊过的会话保留图片、耗时、token 与工具过程，在 Web 控制台打开同一条会话信息不缺失
- 遇到白名单外域名会就地询问：`y` 允许本会话 / `a` 永久允许 / 其它一律拒绝；
  管道输入没有交互机会，按拒绝处理
- 浏览器是**按需自动启动**的：第一次调用 `browser_*` 时才拉起，不需要手动开
- 终端看不了推流，想看它到底在点什么就用 `/window`：Chrome 会弹出真实窗口，
  鼠标落点、点击、输入全程可见；`/headless` 切回无头
  想每次默认都是真窗口，可在 `.env` 里设 `GO_STRESS_BROWSER_HEADLESS=false`
- 每次浏览器操作后会跟一行当前页面标题与地址，方便确认它停在哪
- Web 控制台与 CLI 共用同一个浏览器 profile（同一个 Chrome 实例），在 CLI 切窗口等于重启它
- 每轮结束后同样会自动提炼长期记忆，`/memory` 可以回看记住了什么，`/remember` 可手动补录
- 会话与 Web 共用落盘目录：`/sessions` 切换、`/open` 续聊、`/rm` 删除；`/new` 只清空当前上下文
- 工具调用会压成一行（`✓ 名称 耗时`），全文留在 `/last`，终端不会被 JSON 刷屏
- YAML 输出会带 `┌─ yaml` 边框，方便直接圈选复制
- 生成中按 `Ctrl-C` 取消本轮；空闲时按 `Ctrl-C` 退出
- 也可以管道喂输入，适合脚本与巡检：

```bash
printf '分析最近一次压测，失败原因是什么\n' | go-stress chat
```

## 长期记忆

会话结束时助手会把有价值的问答结论留在本地，下一轮按当前问题召回，避免每次都从头解释环境
存储是两份纯文件：`~/.go-stress/memory/memories.json`（元数据与正文，可直接编辑）与 `~/.go-stress/memory/vectors.json`（召回向量，命中计数刷新时不重写）

**不需要打 `/xxx` 标记**：每轮结束后会异步让模型自己判断这轮有没有值得跨会话记住的内容，
只挑事实 / 偏好 / 结论三类（最多 3 条），寒暄、一次性命令、密钥、临时数据都不会入库
`/remember` 只是手动补录的兜底入口

| 环境变量 | 必填 | 默认值 | 说明 |
|:---------|:-----|:-------|:-----|
| `GO_STRESS_MEMORY` | 否 | 开启 | 置 `false` / `off` / `0` 关闭记忆 |
| `GO_STRESS_MEMORY_AUTO` | 否 | 开启 | 自动提取开关；置 `false` 后只剩 `/remember` 手动写入 |
| `GO_STRESS_MEMORY_DIR` | 否 | `~/.go-stress/memory` | 记忆落盘目录 |
| `GO_STRESS_EMBED_BASE_URL` | 否 | 复用对话端点 | OpenAI 兼容 embedding 端点（以 `/v1` 结尾） |
| `GO_STRESS_EMBED_API_KEY` | 否 | 复用对话密钥 | embedding 密钥 |
| `GO_STRESS_EMBED_MODEL` | 否 | 空 | embedding 模型名；留空表示只用关键词召回 |

- 配了 `GO_STRESS_EMBED_MODEL` 就走向量召回（余弦相似度 ≥ 0.3 才收），没配或调用失败自动降级为关键词召回（IDF 加权覆盖率 ≥ 0.2 才收），低分记忆不会拼进提示词
- 召回查询词用最近两条用户输入，追问省略主语时也能查到上文；拼进提示词的记忆总长 1200 字封顶
- 中文按二元组、英文按整词匹配，`hi` 不会命中 `this`；停用词、重复词与全角/ASCII 标点都不参与打分
- 上限 2000 条；24 小时内写入的受保护，不会被立刻淘汰；完全相同或分词几乎一致（Jaccard ≥ 0.9）的文本只留一条
- 命中计数 2 秒内合并落盘，不阻塞对话；向量化给 12 秒超时，失败就按关键词入库
- 记忆文件损坏会先备份成 `memories.json.corrupt-<时间戳>` 再以空集启动，原始数据不会被下一次写入覆盖
- 自动提取是异步的：失败只打一条日志，不会影响这轮回答；模型在数组前后加说明也能解析
- 输入框里直接发 `/remember 核心接口 p95 达标线 300ms` 可以手动写一条，条目用 `source` 区分 `auto` 与 `manual`
- `GET|POST|DELETE /api/v1/assistant/memory` 可以查看、新增、删除；`GET` 里的 `stats` 给出召回次数、命中/未命中、关键词降级、落盘失败、向量化失败与自动提炼产出

## 浏览器操作

内置 CDP 直连本机 Chrome/Chromium，可以打开任意网页、点按钮、填表单、截图取数
**默认关闭**，且默认只允许本机地址；要访问线上环境必须显式加白名单

| 环境变量 | 必填 | 默认值 | 说明 |
|:---------|:-----|:-------|:-----|
| `GO_STRESS_BROWSER_ENABLED` | 是 | `false` | 置 `true` 才注册浏览器工具 |
| `GO_STRESS_BROWSER_ALLOW` | 否 | 空（仅回环地址） | 域名白名单，逗号分隔；支持 `*.example.com` 与 `*` |
| `GO_STRESS_BROWSER_HEADLESS` | 否 | `true` | 置 `false` 会弹出真实窗口，方便肉眼看操作 |
| `GO_STRESS_BROWSER_CHROME` | 否 | 自动探测 | Chrome/Chromium 可执行文件路径 |
| `GO_STRESS_BROWSER_TIMEOUT_SECONDS` | 否 | `25` | 单次操作超时 |
| `GO_STRESS_BROWSER_AUDIT` | 否 | `~/.go-stress/browser-audit.log` | 审计日志；置 `off` 关闭 |
| `GO_STRESS_BROWSER_PROFILE` | 否 | `~/.go-stress/browser-profile` | 浏览器用户目录（可保留登录态） |
| `GO_STRESS_BROWSER_ALLOW_FILE` | 否 | `~/.go-stress/browser-allow.json` | 「永久允许」写入的白名单文件；置 `off` 只做进程内授权 |

工具：`browser_open` / `browser_snapshot` / `browser_click` / `browser_type` /
`browser_eval` / `browser_screenshot` / `browser_close`

- 先 `browser_open` 或 `browser_snapshot` 拿 `ref`，再用 `ref` 点击或输入；`ref` 只在下次快照前有效
- 截图存到工作目录（默认 `browser-shots/`），是给人看的，模型看不到图像内容
- 浏览器按需启动，Master 退出时会一起回收；也可以让助手调用 `browser_close`

### 实时画面

浏览器工具一被调用，对话区右侧会自动出现「实时画面」栏（也可以点顶部的 🌐 手动开合）：

- 画面走 **CDP screencast 推流**（Chrome DevTools 面板同款）：页面一有变化就推帧，
  不是定时截图，观感接近实时视频（服务端按 ~14fps 限速，最多 960×600）
- 页面里会注入一层操作光标：点击时在场点画出光标 + 红色涟漪，输入时框出目标框并显示
  `输入：xxx`；这层只是给人看的，不参与页面快照
- 下方是**操作时间线**：时间 + 动作（open / snapshot / click / 授权）+ 目标地址，被拒绝的标红
- 保留最近 6 帧缩略图（每 2 秒采样一帧），点任意一张回看；回看期间暂停推流，点「回到实时」恢复
- 右上角三个按钮：**在真实窗口中打开** / 放大查看 / 关闭
- 「在真实窗口中打开」会以非 headless 重启 Chrome 并回到原页面，你可以直接看真窗口、
  真鼠标；再点一次切回无头切换是运行期行为，重启 Master 后回到 `GO_STRESS_BROWSER_HEADLESS`
  （登录态由 profile 目录保留，不会丢 cookie）
- 手动关掉后不再自动弹出（记住上次选择），需要时点 🌐 再打开
- 只要浏览器在运行（哪怕操作是 CLI / 另一个标签发起的），打开控制台就会自动亮出面板，
  地球图标上还有绿点提示；面板关着时每 5 秒检查一次运行状态
- 窄屏（≤900px）自动退化成右侧抽屉，不挤压对话区

接口：`GET /api/v1/assistant/browser/live`（状态 + 最近 12 条动作）、
`GET /api/v1/assistant/browser/stream`（SSE 推流，`data:` 为 base64 JPEG）、
`POST /api/v1/assistant/browser/window`（`{"headless":false}` 切真实窗口）、
`GET /api/v1/assistant/browser/frame`（单帧 JPEG，留给外部集成用）

### 缺权限时怎么给授权

白名单外的域名不会直接失败：工具会挂起并推一张授权卡片到输入框上方，
等你在 120 秒内裁决（超时按拒绝处理，模型会收到「用户未授权」继续往下走）

| 按钮 | 效果 |
|:-----|:-----|
| 允许本会话 | 只在本进程内放行，重启 Master 后失效 |
| 永久允许 | 追加到 `GO_STRESS_BROWSER_ALLOW_FILE`，重启后仍生效 |
| 拒绝 | 本次动作取消，工具返回拒绝原因，页面回到空白页 |

- 每次授权都会写一条审计：`browser_open:approval  allow/deny  example.com  scope=session`
- 接口裁决：`POST /api/v1/assistant/approvals/{id}`，body 为
  `{"decision":"allow|deny","scope":"session|always"}`
- 终端 `go-stress chat` 里同样会问：`y` 本会话 / `a` 永久 / 其它拒绝；
  管道输入没有交互机会，直接按拒绝处理

```bash
export GO_STRESS_BROWSER_ENABLED=true
export GO_STRESS_BROWSER_ALLOW="127.0.0.1,*.internal.example.com"
```

## 它怎么工作

1. 读字段：`stress_config_schema` / `stress_examples`
2. 写用例：优先用 `stress_quick_config` 把接口步骤拼成配置（自动补状态码断言并走真实 Loader 校验），复杂特性再直接写完整 YAML
3. 校验：`stress_validate_config`，有错自己改到通过
4. 试跑：`stress_run` 先 `concurrency=1, requests=1` 验证链路与断言，再按目标放大
5. 归因：用试跑返回的指标，或 `stress_report_list` + `stress_report_analyze` 读 `runs/<run_id>/` 的产物
6. 结论：给成功率、状态码分布、错误 TopN、p95/p99 长尾、达标线是否通过，并给一个可验证的下一步
7. 留档：需要把用例留在仓库里时，用 `stress_save_config` 写到 `cases/*.yaml`（仅限工作目录内）

### 复杂任务

不是只会写「单接口小用例」，下面这些都能一次对话做完：

- 多接口依赖链（登录 → 下单 → 支付），提取器串联、变量跨步骤传递
- HAR / curl / JMeter 转用例，CSV 参数化、定速与阶梯负载
- 达标线设计与 worker / 节点数估算（`stress_plan`）
- 历史运行对比、回归基线、失败归因（状态码分布、错误 TopN、长尾）
- 校验通过后直接落盘成 `cases/*.yaml`，再试跑验证

复杂需求它会先给 2~4 步计划，然后直接开始做：先跑通最小版本，再逐项补断言、提取器与达标线

工具集与 MCP 完全一致（含报告分析工具，见 [MCP.md](../architecture/mcp.md)），读的是 Master 的 artifact 目录

## 接口

### `GET /api/v1/assistant/status`

```json
{
  "configured": true,
  "model": "deepseek-v4.1-flash",
  "base_url": "https://api.deepseek.com/v1",
  "runs_dir": "runs",
  "tools": ["stress_config_schema", "stress_validate_config", "stress_run", "..."]
}
```

### `GET /api/v1/assistant/settings`

返回脱敏配置（不含密钥原文）：

```json
{
  "base_url": "https://api.deepseek.com/v1",
  "model": "deepseek-v4.1-flash",
  "max_steps": 8,
  "timeout_seconds": 120,
  "api_key_set": true,
  "source": "file",
  "config_path": "/root/.go-stress/llm.json"
}
```

### `PUT /api/v1/assistant/settings`

```json
{
  "base_url": "https://api.deepseek.com/v1",
  "model": "deepseek-v4.1-flash",
  "api_key": "sk-xxx",
  "max_steps": 8,
  "timeout_seconds": 120
}
```

`api_key` 留空表示保持原值，`clear_api_key: true` 表示清空保存后立即热生效，
并返回一次连通性验证结果：

```json
{
  "saved": true,
  "verified": false,
  "verify_error": "LLM 返回 401: {\"error\":{\"message\":\"Invalid API key\"}}",
  "status": { "configured": true, "source": "file", "model": "deepseek-v4.1-flash" }
}
```

验证失败不会回滚配置：密钥过期时先保存新值再修，避免「连不上又改不了」

### `POST /api/v1/assistant/chat`

请求体带 `messages`，续聊时传 `session_id`；服务端以会话落盘为准合并历史，支持 `mode=retry|edit`：

```json
{
  "session_id": "可选，续聊时传入",
  "messages": [
    { "role": "user", "content": "帮我压一下 https://httpbin.org/get" }
  ]
}
```

完整字段与历史合并规则见 [助手模块架构](../architecture/assistant.md)

响应是 SSE（`text/event-stream`），`event:` 与 `data:` JSON 各带一份类型：

| 事件 | 关键字段 | 说明 |
|:-----|:---------|:-----|
| `session` | `session_id` `session_title` | 会话建立或首轮自动定名 |
| `meta` | `model` `tools` `tips` `skill` | 会话开始，前端据此展示模型与工具数 |
| `text` | `delta` | 回答文本增量 |
| `reasoning` | `delta` | 思考轨迹增量（推理模型才有，前端可忽略） |
| `tool_start` | `id` `name` `arguments` | 工具开始调用 |
| `tool_end` | `id` `ok` `content` `elapsed_ms` `truncated` | 工具结果；`ok=false` 表示工具自身报错 |
| `agent_start` | `agent_id` `role` `detail` | 子 agent 开跑，`agent_id` 等于 task 调用的 `id` |
| `agent_step` | `agent_id` `kind` `status` `step` `seq` `name` `elapsed_ms` | 子 agent 每步决策或工具调用 |
| `agent_end` | `agent_id` `ok` `answer` `steps` `tool_calls` | 子 agent 收尾与结论 |
| `approval` | `approval` | 需要访问白名单外域名，等用户裁决 |
| `approval_result` | `approval` `ok` `scope` | 裁决结果：本会话 / 永久 / 拒绝 |
| `done` | `answer` `steps` `tool_calls` `usage` | 最终回答与用量 |
| `error` | `message` | 会话失败（含模型鉴权、超时、中断、触顶） |

长任务期间每 15 秒发一次 `: ping` 注释帧保活完整字段与触发时机见
[助手模块架构 · SSE 协议](../architecture/assistant.md#5-sse-协议)

## 护栏

- 试跑沿用 MCP 护栏：并发 ≤ 1000、时长 ≤ 5m、请求数 ≤ 2,000,000；不会发通知、不投递 outputs
- 单轮会话默认 26 轮模型交互（面板可调，上限 64）；工具调用总数默认 64 次（`GO_STRESS_LLM_MAX_TOOL_CALLS=0` 不限制）；整轮总时长 15 分钟
- 报告分析只读 `runs/<run_id>/`，`run_id` 不允许包含路径分隔符
- 工具结果回传给模型前截断到 1.2 万字符（前端展示上限 4 万字符），避免上下文被打爆
- 密钥不落盘、不回显给前端（`status` 只返回端点与模型名）

## 手工验证

```bash
# 1. 看配置是否生效
curl -s http://127.0.0.1:8080/api/v1/assistant/status

# 2. 发起一轮会话（-N 关闭缓冲，才能看到流式输出）
curl -N http://127.0.0.1:8080/api/v1/assistant/chat \
  -H 'Content-Type: application/json' \
  -d '{"messages":[{"role":"user","content":"用 https://httpbin.org/get 写个最小用例，1 并发试跑一次并告诉我结果"}]}'
```
