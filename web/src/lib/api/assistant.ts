import { ApiError, errorMessage, parseBody, request } from './transport'

export const assistantApi = {
  assistantStatus: (): Promise<AssistantStatus> => request('/api/v1/assistant/status'),

  /** 输入框 @ 的候选文件：按关键词过滤工作目录内路径 */
  assistantContext: (query = ''): Promise<AssistantContextResult> =>
    request(`/api/v1/assistant/context?q=${encodeURIComponent(query)}`),

  assistantSettings: (): Promise<AssistantSettings> => request('/api/v1/assistant/settings'),

  saveAssistantSettings: (input: AssistantSettingsInput): Promise<AssistantSettingsResult> =>
    request('/api/v1/assistant/settings', { method: 'PUT', body: JSON.stringify(input) }),

  /** 切换工具审批模式（轻量接口，不触发模型连通性验证） */
  setApprovalMode: (mode: ApprovalMode): Promise<{ mode: ApprovalMode }> =>
    request('/api/v1/assistant/approval-mode', {
      method: 'POST',
      body: JSON.stringify({ mode }),
    }),

  /** 可用模型清单；端点不支持 /models 时只返回当前模型并带 error */
  assistantModels: (): Promise<AssistantModels> => request('/api/v1/assistant/models'),

  /** 切换模型（轻量接口，不触发连通性验证） */
  setAssistantModel: (model: string): Promise<{ model: string }> =>
    request('/api/v1/assistant/model', {
      method: 'POST',
      body: JSON.stringify({ model }),
    }),

  listAssistantMemories: (): Promise<{
    memories: AssistantMemory[] | null
    dir: string
    embed: string
    stats?: AssistantMemoryStats
  }> => request('/api/v1/assistant/memory'),

  addAssistantMemory: (text: string, kind = 'fact'): Promise<AssistantMemory> =>
    request('/api/v1/assistant/memory', { method: 'POST', body: JSON.stringify({ text, kind }) }),

  deleteAssistantMemory: (id: string): Promise<{ ok: boolean }> =>
    request(`/api/v1/assistant/memory?id=${id}`, { method: 'DELETE' }),

  /** 裁决一次挂起的授权：scope=always 时写入本地永久白名单 */
  resolveAssistantApproval: (
    id: string,
    decision: 'allow' | 'deny',
    scope: 'session' | 'always' = 'session',
    extra: { message?: string; rule?: string } = {},
  ): Promise<{ ok: boolean; allowed: boolean; scope: string }> =>
    request(`/api/v1/assistant/approvals/${id}`, {
      method: 'POST',
      body: JSON.stringify({ decision, scope, ...extra }),
    }),

  listAssistantSkills: (): Promise<AssistantSkillsResponse> =>
    request('/api/v1/assistant/skills'),

  /** 工具清单与 MCP 接入信息：控制台「工具与技能」页用 */
  assistantTools: (): Promise<AssistantToolsResponse> => request('/api/v1/assistant/tools'),

  /** 新建技能：落到 ~/.go-stress/skills/<name>.yaml，下一轮按触发词生效 */
  createAssistantSkill: (input: AssistantSkillInput): Promise<{ ok: boolean; result?: string }> =>
    request('/api/v1/assistant/skills', { method: 'POST', body: JSON.stringify(input) }),

  /** 导入外部技能：支持路由 / URL / SKILL.md / 单文件规则 */
  importAssistantSkill: (input: AssistantSkillInput): Promise<{ ok: boolean; result?: string }> =>
    request('/api/v1/assistant/skills/import', { method: 'POST', body: JSON.stringify(input) }),

  /** 子 agent 角色清单：输入框角色选择器用 */
  assistantAgents: (): Promise<AssistantAgentsResponse> =>
    request('/api/v1/assistant/agents'),

  /** Agent Hub 总览：运行中的轮次、待审批、最近会话 */
  assistantHub: (): Promise<AssistantHubSnapshot> => request('/api/v1/assistant/hub'),

  /** 停止单条正在执行的工具调用：卡住的命令单独停，不影响整轮对话 */
  cancelAssistantTool: (id: string): Promise<{ ok: boolean; id: string }> =>
    request(`/api/v1/assistant/tools/${encodeURIComponent(id)}/cancel`, { method: 'POST' }),

  /** 浏览器实时状态；画面走 /browser/stream（SSE），由面板自己订阅 */
  assistantBrowserLive: (): Promise<AssistantBrowserLive> =>
    request('/api/v1/assistant/browser/live'),

  /** 切换无头 / 真实窗口：会重启浏览器并回到原页面 */
  setAssistantBrowserWindow: (
    headless: boolean,
  ): Promise<{ ok: boolean; headless: boolean; url: string }> =>
    request('/api/v1/assistant/browser/window', {
      method: 'POST',
      body: JSON.stringify({ headless }),
    }),

  listAssistantSessions: (): Promise<{ sessions: AssistantSessionMeta[] | null }> =>
    request('/api/v1/assistant/sessions'),

  createAssistantSession: (title = ''): Promise<AssistantSessionDetail> =>
    request('/api/v1/assistant/sessions', { method: 'POST', body: JSON.stringify({ title }) }),

  getAssistantSession: (id: string): Promise<AssistantSessionDetail> =>
    request(`/api/v1/assistant/sessions/${id}`),

  renameAssistantSession: (id: string, title: string): Promise<AssistantSessionDetail> =>
    request(`/api/v1/assistant/sessions/${id}`, {
      method: 'PATCH',
      body: JSON.stringify({ title }),
    }),

  deleteAssistantSession: (id: string): Promise<{ ok: boolean }> =>
    request(`/api/v1/assistant/sessions/${id}`, { method: 'DELETE' }),

  /** 一键清除会话里由 SQL 工作台写入的记忆，返回删除的轮次数 */
  clearSQLSessionMemory: (id: string): Promise<{ ok: boolean; removed: number }> =>
    request(`/api/v1/assistant/sessions/${id}/sql-memory`, { method: 'DELETE' }),

  /** 停止会话正在执行的轮次：任务在后台跑，必须显式喊停 */
  stopAssistantSession: (id: string): Promise<{ ok: boolean; stopped?: boolean }> =>
    request(`/api/v1/assistant/sessions/${id}/stop`, { method: 'POST' }),

  /** 中途插话：不打断当前轮，模型在下一步之前把这句话并进上下文 */
  steerAssistantSession: (id: string, text: string): Promise<{ ok: boolean }> =>
    request(`/api/v1/assistant/sessions/${id}/steer`, {
      method: 'POST',
      body: JSON.stringify({ text }),
    }),
}

/** AI 助手配置状态（未配置模型时 configured=false，页面提示怎么开启） */
export interface AssistantStatus {
  configured: boolean
  model: string
  base_url: string
  runs_dir: string
  tools: string[] | null
  hint?: string
  /** 配置来源：file（Web 面板保存）/ env / none */
  source?: string
  api_key_set?: boolean
  max_steps?: number
  timeout_seconds?: number
  /** 底部推荐词：服务端配置，前端只负责轮播 */
  tips?: string[] | null
  /** 小宠物台词：服务端下发，Web 与 CLI 共用 */
  pet_lines?:
    | {
        error?: string[] | null
        happy?: string[] | null
        thinking?: string[] | null
        working?: string[] | null
        sleep?: string[] | null
        rage?: string[] | null
        work_start?: string[] | null
        lunch?: string[] | null
        break?: string[] | null
        dinner?: string[] | null
        work_end?: string[] | null
        overtime?: string[] | null
      }
    | null
  /** 宠物作息：上班/午饭/摸鱼/晚饭/下班/加班时间，服务端可配 */
  pet_clock?:
    | {
        work_start?: string
        lunch?: string
        break?: string
        dinner?: string
        work_end?: string
        overtime?: string
      }
    | null
  /** 用户随口记的提醒：到点由小宠物带特效弹出 */
  pet_reminders?: PetReminder[] | null
  /** 页面人设：后台 JSON 下发，前端按 path 前缀匹配 */
  pet_personas?: PetPersona[] | null
}

/** 宠物页面人设 */
export interface PetPersona {
  /** 路由前缀，如 /datasource */
  path: string
  key: string
  name: string
  /** 默认情绪 */
  mood: string
  greet?: string[] | null
  idle?: string[] | null
  /** 特效种类：tokens / chart / gear / spark / pen */
  fx?: string | null
  glyphs?: string[] | null
  /** 该页面对情绪的台词覆盖 */
  lines?: AssistantStatus['pet_lines']
}

/** 一条宠物提醒 */
export interface PetReminder {
  id: string
  /** HH:MM */
  time: string
  text: string
  /** 可选情绪，前端据此选表情 */
  mood?: string | null
  /** true 只提醒一次，false 每天提醒 */
  once: boolean
  /** 一次性提醒的日期 YYYY-MM-DD */
  date?: string | null
  created?: string | null
}

/** 工具审批模式 */
export type ApprovalMode = 'manual' | 'auto' | 'full' | 'custom'

/** 可用模型清单；error 非空表示端点不支持枚举，此时 models 只有当前模型 */
export interface AssistantModels {
  current: string
  models: string[]
  error?: string
}

/** 模型设置（GET 返回，永远不含密钥原文） */
export interface AssistantSettings {
  base_url: string
  model: string
  max_steps: number
  timeout_seconds: number
  api_key_set: boolean
  /** 工具审批模式：manual / auto / full / custom */
  approval_mode?: ApprovalMode
  /** 可选模型列表；为空时从端点 /models 拉取 */
  models?: string[]
  source: string
  config_path?: string
}

/** 模型设置提交；api_key 留空表示保持原值 */
export interface AssistantSettingsInput {
  base_url: string
  model: string
  api_key?: string
  clear_api_key?: boolean
  max_steps: number
  timeout_seconds: number
  /** 可选模型列表；不传表示不修改，空数组表示清空 */
  models?: string[]
}

/** 保存结果：saved 一定为 true；verified=false 时带 verify_error（密钥失效等） */
export interface AssistantSettingsResult {
  saved: boolean
  verified: boolean
  verify_error?: string
  status: AssistantStatus
}

/** 会话消息：前端每次把完整历史带上去，服务端无状态 */
export interface AssistantTurn {
  role: 'user' | 'assistant'
  content: string
  /** 图片附件：data URL 或公网地址，最多 4 张 */
  images?: string[]
}

/** 输入框 @ 候选文件 */
export interface AssistantContextFile {
  path: string
  bytes: number
}

export interface AssistantContextResult {
  root: string
  files: AssistantContextFile[] | null
}

export interface AssistantUsage {
  prompt_tokens: number
  completion_tokens: number
  total_tokens: number
}

/** SSE 事件：text/reasoning 增量、工具开始/结束、子 agent 过程、授权卡片、done、error */
export interface AssistantEvent {
  type:
    | 'meta'
    | 'text'
    | 'reasoning'
    | 'tool_start'
    | 'tool_end'
    | 'agent_start'
    | 'agent_step'
    | 'agent_end'
    | 'approval'
    | 'approval_result'
    | 'session'
    | 'done'
    | 'error'
    /** 重连恢复：服务端告知有一轮仍在后台跑，并带上本轮提问 */
    | 'run_state'
    /** 本轮被用户停止：按正常结束收尾，不显示报错 */
    | 'stopped'
    /** 重连时没有运行中的轮次 */
    | 'idle'
    /** 宠物情绪：服务端按任务进度下发，前端照演 */
    | 'pet'
  delta?: string
  id?: string
  name?: string
  arguments?: string
  ok?: boolean
  content?: string
  truncated?: boolean
  elapsed_ms?: number
  answer?: string
  message?: string
  model?: string
  steps?: number
  tool_calls?: number
  usage?: AssistantUsage
  tools?: string[] | null
  /** 直出回答：工具结果直接作为答案，没有调用模型，因此也没有 token 消耗 */
  direct?: boolean
  /** 随 meta 事件下发的推荐词；服务端改词后新一轮会话即可更新 */
  tips?: string[] | null
  /** meta 事件里的任务难度：hard 时前端让宠物炸一次 */
  difficulty?: 'easy' | 'normal' | 'hard' | string
  difficulty_score?: number
  difficulty_reasons?: string[] | null
  /** meta 事件里的技能名与「是否自动命中」标记 */
  skill?: string
  skill_auto?: boolean
  session_id?: string
  session_title?: string
  approval?: AssistantApproval
  scope?: string
  /** 子 agent 事件：归属的 task 卡片、角色与步骤明细 */
  agent_id?: string
  role?: string
  kind?: 'model' | 'tool'
  status?: 'start' | 'end'
  step?: number
  seq?: number
  detail?: string
  /** run_state：本轮提问与图片，刷新后据此重建用户消息 */
  question?: string
  images?: string[] | null
  running?: boolean
  /** 宠物情绪指令（type=pet） */
  pet?: AssistantPetCue
}

/** 宠物情绪指令：表情与台词都由服务端按任务进度算好 */
export interface AssistantPetCue {
  /** thinking / working / happy / error / rage / idle */
  mood: string
  line?: string
  /** explosion / confetti / shake / alert / sparkle */
  effect?: string
  /** 是否放全屏特效 */
  burst?: boolean
}

/** 授权卡片：模型要访问白名单外域名或执行高风险工具时先问用户 */
export interface AssistantApproval {
  id: string
  kind: string
  host?: string
  tool?: string
  reason?: string
  /** 将要执行的命令：卡片上原样展示，别让用户盲批 */
  command?: string
  /** 将要写入 / 修改的文件 */
  path?: string
  /** 危险操作提示（rm -rf、curl | sh 等） */
  warnings?: string[]
  /** 「同类都允许」的授信键与文案，例如命令前缀 */
  rule_key?: string
  rule_label?: string
  timeout_seconds: number
}

/** 浏览器一次动作 */
export interface AssistantBrowserAction {
  tool: string
  target?: string
  detail?: string
  allowed: boolean
  at: string
}

/** 浏览器实时状态：控制台「实时画面」面板轮询用 */
export interface AssistantBrowserLive {
  enabled: boolean
  running: boolean
  /** false 表示浏览器以真实窗口运行 */
  headless: boolean
  url?: string
  title?: string
  tool?: string
  target?: string
  detail?: string
  allowed?: boolean
  at?: string
  actions?: AssistantBrowserAction[] | null
  /** 是否有控制台正在订阅推流 */
  streaming?: boolean
  subscribers?: number
  frame_at?: string
}

/** 一条长期记忆 */
export interface AssistantMemory {
  id: string
  kind: string
  text: string
  source?: string
  hits: number
  created_at: string
  updated_at: string
}

/** 记忆运行指标：召回是否降级、自动提炼是否在产出，排查召回问题先看这里 */
export interface AssistantMemoryStats {
  total: number
  max: number
  searches: number
  hit_searches: number
  miss_searches: number
  keyword_only: number
  flushes: number
  flush_errors: number
  load_error?: string
  embed_calls: number
  embed_failures: number
  recall_blocks: number
  auto_extracted: number
  auto_saved: number
}

/** 内置/自定义技能（斜杠命令） */
export interface AssistantSkill {
  name: string
  title: string
  description: string
  tools?: string[] | null
  /** 自动命中关键词：用户提问里出现这些词就自动启用 */
  triggers?: string[] | null
  /** general 通用 / sql 查询台专用 */
  kind?: string
  /** SQL 技能的默认模式：generate / explain / optimize */
  mode?: string
  /** builtin 内置 / custom 自建 */
  source?: string
}

/** 技能加载失败记录：单个 YAML 写错不影响整表 */
export interface AssistantSkillLoadError {
  file: string
  error: string
}

export interface AssistantSkillsResponse {
  skills: AssistantSkill[] | null
  dir: string
  load_errors: AssistantSkillLoadError[] | null
}

/** 助手可用的一个工具：按前缀分组展示 */
export interface AssistantToolSpec {
  name: string
  description: string
  group: string
  group_label: string
  schema?: unknown
}

export interface AssistantToolsResponse {
  tools: AssistantToolSpec[]
  groups: string[]
  mcp: { endpoint: string; protocol: string; count: number; hint: string } | null
}

/** 新建 / 导入技能的入参 */
export interface AssistantSkillInput {
  name?: string
  title?: string
  description?: string
  triggers?: string[]
  tools?: string[]
  instructions?: string
  overwrite?: boolean
  path?: string
  url?: string
}

/** 子 agent 角色：输入框里可以点名派发 */
export interface AssistantAgentRole {
  name: string
  title: string
  description: string
  tools?: string[] | null
  max_steps: number
}

export interface AssistantAgentsResponse {
  agents: AssistantAgentRole[] | null
}

/** 侧边栏会话列表项（不带正文，避免一次拉全部历史） */
/** Agent Hub 的一行运行态：谁在跑、跑了多久、卡在哪一步 */
export interface AssistantHubRun {
  session_id: string
  title: string
  question: string
  activity: string
  started_at: string
  elapsed_seconds: number
  /** 还没被模型取走的中途插话条数 */
  pending_steers: number
}

/** Agent Hub 上的一条待审批：可以直接在 Hub 里判掉 */
export interface AssistantHubApproval {
  id: string
  session_id: string
  kind: string
  tool?: string
  host?: string
  command?: string
  path?: string
  warnings?: string[] | null
  created_at: string
  waiting_seconds: number
  timeout_seconds: number
}

export interface AssistantHubSession {
  id: string
  title: string
  updated_at: string
  turns: number
}

/** Agent Hub 一次快照 */
export interface AssistantHubSnapshot {
  runs: AssistantHubRun[] | null
  approvals: AssistantHubApproval[] | null
  sessions: AssistantHubSession[] | null
  running: number
  pending_approvals: number
  today_tokens: number
  approval_mode: string
  generated_at: string
}

export interface AssistantSessionMeta {
  id: string
  title: string
  created_at: string
  updated_at: string
  turns: number
}

export interface AssistantSessionTurn {
  role: 'user' | 'assistant'
  content: string
  at: string
  /** 用户上传的图片（data URL 或 http 地址） */
  images?: string[]
  /** 下面几项是这一轮的运行统计，老会话文件里可能没有 */
  steps?: number
  tool_calls?: number
  elapsed_ms?: number
  usage?: AssistantUsage
  /** 内置直出回答：没调用模型，刷新后也要能还原这一点 */
  direct?: boolean
  /** 本轮工具调用：刷新后仍能展开回看每一步的过程 */
  tools?: AssistantToolRecord[]
}

/** 落盘的一次工具调用（入参与结果都已截断） */
export interface AssistantToolRecord {
  id?: string
  name: string
  arguments?: string
  ok: boolean
  content?: string
  truncated?: boolean
  elapsed_ms?: number
}

/** 单个会话详情：含完整历史轮次 */
export interface AssistantSessionDetail {
  id: string
  title: string
  created_at: string
  updated_at: string
  turns: AssistantSessionTurn[]
}

/**
 * 发起一轮会话并逐事件回调
 *
 * EventSource 只能 GET，这里用 fetch + ReadableStream 手工解析 SSE；
 * 中止由外部 AbortSignal 控制（点「停止」或离开页面）
 */
export async function streamAssistant(
  turns: AssistantTurn[],
  onEvent: (event: AssistantEvent) => void,
  signal?: AbortSignal,
  sessionId?: string,
  skill?: string,
  role?: string,
  mode?: string,
): Promise<void> {
  let res: Response
  try {
    res = await fetch('/api/v1/assistant/chat', {
      method: 'POST',
      headers: { 'Content-Type': 'application/json' },
      // 历史以服务端为准：带上 session_id 后只需送最后一条提问，服务端会拼上文
      body: JSON.stringify({
        messages: turns,
        session_id: sessionId ?? '',
        skill: skill ?? '',
        role: role ?? '',
        mode: mode ?? '',
      }),
      signal,
    })
  } catch (error) {
    if (signal?.aborted) return
    throw new ApiError(error instanceof Error ? error.message : '网络异常', 0)
  }

  if (!res.ok) {
    throw new ApiError(errorMessage(parseBody(await res.text()), res.status), res.status)
  }
  if (!res.body) {
    throw new ApiError('当前浏览器不支持流式读取', 0)
  }

  await readEventStream(res.body, onEvent)
}

/**
 * 重连恢复正在执行的一轮
 *
 * 刷新页面后调用：服务端把已产生的事件重放一遍，再接着实时推；
 * 没有运行中的轮次返回 idle，页面按历史展示即可
 */
export async function resumeAssistantStream(
  sessionId: string,
  onEvent: (event: AssistantEvent) => void,
  signal?: AbortSignal,
): Promise<'stream' | 'idle'> {
  let res: Response
  try {
    res = await fetch(`/api/v1/assistant/sessions/${sessionId}/stream`, { signal })
  } catch (error) {
    if (signal?.aborted) return 'idle'
    throw new ApiError(error instanceof Error ? error.message : '网络异常', 0)
  }
  if (res.status === 204) return 'idle'
  if (!res.ok) {
    throw new ApiError(errorMessage(parseBody(await res.text()), res.status), res.status)
  }
  if (!res.body) return 'idle'
  await readEventStream(res.body, onEvent)
  return 'stream'
}

/** 逐块解析 SSE：以空行分隔事件，末尾不完整的片段留到下一块 */
async function readEventStream(
  body: ReadableStream<Uint8Array>,
  onEvent: (event: AssistantEvent) => void,
): Promise<void> {
  const reader = body.getReader()
  const decoder = new TextDecoder()
  let buffer = ''

  try {
    for (;;) {
      const { done, value } = await reader.read()
      if (done) break
      buffer += decoder.decode(value, { stream: true })

      // SSE 以空行分隔事件；末尾不完整的片段留在 buffer 里等下一块
      let boundary = buffer.indexOf('\n\n')
      while (boundary >= 0) {
        const block = buffer.slice(0, boundary)
        buffer = buffer.slice(boundary + 2)
        const event = parseEventBlock(block)
        if (event) onEvent(event)
        boundary = buffer.indexOf('\n\n')
      }
    }
    const tail = parseEventBlock(buffer)
    if (tail) onEvent(tail)
  } finally {
    reader.releaseLock()
  }
}

function parseEventBlock(block: string): AssistantEvent | null {
  for (const line of block.split('\n')) {
    if (!line.startsWith('data:')) continue
    const raw = line.slice(5).trim()
    if (!raw) continue
    try {
      return JSON.parse(raw) as AssistantEvent
    } catch {
      return null
    }
  }
  return null
}

