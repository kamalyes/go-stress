import { translate } from '@/lib/i18n'
import { ApiError, authHeaders, errorMessage, parseBody, request } from './transport'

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

  /** 切换模型（轻量接口，不触发连通性验证）；传 channelId 时同时切到对应厂商通道 */
  setAssistantModel: (model: string, channelId?: string): Promise<{ model: string; channel_id?: string }> =>
    request('/api/v1/assistant/model', {
      method: 'POST',
      body: JSON.stringify({ model, channel_id: channelId ?? '' }),
    }),

  listAssistantMemories: (): Promise<AssistantMemoryList> =>
    request('/api/v1/assistant/memory'),

  addAssistantMemory: (text: string, kind = 'fact'): Promise<AssistantMemory> =>
    request('/api/v1/assistant/memory', { method: 'POST', body: JSON.stringify({ text, kind }) }),

  deleteAssistantMemory: (id: string): Promise<{ ok: boolean }> =>
    request(`/api/v1/assistant/memory?id=${id}`, { method: 'DELETE' }),

  /** 记忆体检清理：标记过期、合并重复，返回清理结果与最新体检 */
  cleanupAssistantMemories: (): Promise<{
    result: { expired_marked: number; duplicates_removed: number; remaining: number; details?: string[] | null }
    health: AssistantMemoryHealth
  }> => request('/api/v1/assistant/memory/cleanup', { method: 'POST' }),

  /** 内置压测门禁清单：默认生效的通用压测纪律 */
  listAssistantGates: (): Promise<{ gates: AssistantGate[] }> => request('/api/v1/assistant/gates'),

  /** 压测 Runbook/SOP：内置闭环 + 经验自动草稿 */
  listAssistantRunbooks: (): Promise<{
    runbooks: AssistantRunbook[] | null
    drafts: AssistantRunbook[] | null
    path: string
  }> => request('/api/v1/assistant/runbooks'),

  generateAssistantRunbookDrafts: (): Promise<{
    ok: boolean
    count: number
    drafts: AssistantRunbook[] | null
    message?: string
  }> => request('/api/v1/assistant/runbooks', { method: 'POST', body: JSON.stringify({ action: 'generate' }) }),

  approveAssistantRunbook: (id: string): Promise<{ ok: boolean; runbook: AssistantRunbook }> =>
    request('/api/v1/assistant/runbooks', { method: 'POST', body: JSON.stringify({ action: 'approve', id }) }),

  deleteAssistantRunbook: (id: string): Promise<{ ok: boolean }> =>
    request('/api/v1/assistant/runbooks', { method: 'POST', body: JSON.stringify({ action: 'delete', id }) }),

  /** 压测任务检查点：跨会话续接 */
  listAssistantCheckpoints: (): Promise<{ cards: AssistantCheckpoint[] | null; path: string }> =>
    request('/api/v1/assistant/checkpoints'),

  saveAssistantCheckpoint: (card: Partial<AssistantCheckpoint>): Promise<AssistantCheckpoint> =>
    request('/api/v1/assistant/checkpoints', { method: 'POST', body: JSON.stringify(card) }),

  closeAssistantCheckpoint: (id: string): Promise<AssistantCheckpoint> =>
    request('/api/v1/assistant/checkpoints', {
      method: 'POST',
      body: JSON.stringify({ action: 'close', id }),
    }),

  deleteAssistantCheckpoint: (id: string): Promise<{ ok: boolean }> =>
    request(`/api/v1/assistant/checkpoints?id=${id}`, { method: 'DELETE' }),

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

  /** 新增或更新子 agent 角色：内置角色可改可复制不可删 */
  saveAssistantAgent: (input: AssistantAgentRole): Promise<{ agent: AssistantAgentRole }> =>
    request('/api/v1/assistant/agents', { method: 'POST', body: JSON.stringify(input) }),

  /** 从已有角色复制出新的自定义角色 */
  copyAssistantAgent: (source: string, name: string): Promise<{ agent: AssistantAgentRole }> =>
    request('/api/v1/assistant/agents', {
      method: 'POST',
      body: JSON.stringify({ copy_from: source, name }),
    }),

  /** 删除自定义角色：内置角色不可删除 */
  deleteAssistantAgent: (name: string): Promise<{ ok: boolean }> =>
    request(`/api/v1/assistant/agents?name=${encodeURIComponent(name)}`, { method: 'DELETE' }),

  /** Agent Hub 总览：运行中的轮次、待审批、最近会话 */
  assistantHub: (): Promise<AssistantHubSnapshot> => request('/api/v1/assistant/hub'),

  /** 模型目录：供应商、模型能力、计费与角色解析 */
  assistantModelCatalog: (): Promise<AssistantModelCatalogResponse> =>
    request('/api/v1/assistant/model-catalog'),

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

  archiveAssistantSession: (id: string, archived: boolean): Promise<AssistantSessionDetail> =>
    request(`/api/v1/assistant/sessions/${id}`, {
      method: 'PATCH',
      body: JSON.stringify({ archived }),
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

  /** 多模型通道、运行统计与 token 预算 */
  assistantChannels: (): Promise<AssistantChannelsResponse> =>
    request('/api/v1/assistant/channels'),

  saveAssistantChannels: (input: {
    channels: AssistantChannel[]
    daily_token_limit?: number
    monthly_token_limit?: number
    session_token_limit?: number
  }): Promise<AssistantChannelsResponse> =>
    request('/api/v1/assistant/channels', { method: 'PUT', body: JSON.stringify(input) }),

  /** token 用量与成本分析：按时间区间、模型与供应商拆分 */
  assistantUsage: (range = 'all', granularity = 'daily'): Promise<{ usage: AssistantUsageTotals }> =>
    request(`/api/v1/assistant/usage?range=${encodeURIComponent(range)}&granularity=${encodeURIComponent(granularity)}`),

  /** 定时任务列表：到点派发提示词给助手，并可推送钉钉/企业微信 */
  assistantAutomations: (): Promise<{ automations: AssistantAutomation[] | null }> =>
    request('/api/v1/assistant/automations'),

  /** 新建或更新定时任务 */
  saveAssistantAutomation: (
    input: AssistantAutomationInput & { id?: string },
  ): Promise<{ automation: AssistantAutomation }> =>
    request('/api/v1/assistant/automations', {
      method: 'POST',
      body: JSON.stringify({ ...input, action: input.id ? 'update' : 'create' }),
    }),

  /** 开关 / 立即执行 / 删除定时任务 */
  assistantAutomationAction: (
    action: 'toggle' | 'run' | 'delete',
    id: string,
  ): Promise<{ ok?: boolean; started?: boolean; automation?: AssistantAutomation }> =>
    request('/api/v1/assistant/automations', {
      method: 'POST',
      body: JSON.stringify({ action, id }),
    }),

  /** 审批策略列表 */
  assistantApprovalPolicies: (): Promise<AssistantApprovalPoliciesResponse> =>
    request('/api/v1/assistant/approval-policies'),

  saveAssistantApprovalPolicy: (policy: AssistantApprovalPolicy): Promise<{ policy: AssistantApprovalPolicy }> =>
    request('/api/v1/assistant/approval-policies', {
      method: 'POST',
      body: JSON.stringify(policy),
    }),

  deleteAssistantApprovalPolicy: (id: string): Promise<{ ok: boolean }> =>
    request(`/api/v1/assistant/approval-policies?id=${encodeURIComponent(id)}`, { method: 'DELETE' }),

  /** 自愈详情 */
  assistantHeal: (id: string): Promise<AssistantHeal> =>
    request(`/api/v1/assistant/heals/${encodeURIComponent(id)}`),

  /** 应用自愈补丁并复跑 */
  applyAssistantHeal: (id: string): Promise<AssistantHealActionResult> =>
    request(`/api/v1/assistant/heals/${encodeURIComponent(id)}/apply`, { method: 'POST' }),

  /** 回滚自愈补丁：恢复原配置快照 */
  rollbackAssistantHeal: (id: string): Promise<AssistantHealActionResult> =>
    request(`/api/v1/assistant/heals/${encodeURIComponent(id)}/rollback`, { method: 'POST' }),

  /** 知识库文档列表与统计 */
  assistantKnowledge: (): Promise<AssistantKnowledgeListResponse> =>
    request('/api/v1/assistant/knowledge'),

  /** 知识库检索测试：返回混合检索命中的分块 */
  searchAssistantKnowledge: (query: string): Promise<{ hits: AssistantKnowledgeHit[] | null; query: string }> =>
    request(`/api/v1/assistant/knowledge?q=${encodeURIComponent(query)}`),

  /** 导入知识库文档：支持文本、URL 或 multipart 文件上传 */
  addAssistantKnowledge: (
    input: AssistantKnowledgeInput | FormData,
  ): Promise<{ document: AssistantKnowledgeDocument }> => {
    if (input instanceof FormData) {
      return fetch('/api/v1/assistant/knowledge', {
        method: 'POST',
        credentials: 'same-origin',
        headers: authHeaders(),
        body: input,
      }).then(async res => {
        const body = parseBody(await res.text())
        if (!res.ok) throw new ApiError(errorMessage(body, res.status), res.status)
        return body as { document: AssistantKnowledgeDocument }
      })
    }
    return request('/api/v1/assistant/knowledge', { method: 'POST', body: JSON.stringify(input) })
  },

  deleteAssistantKnowledge: (id: string): Promise<{ ok: boolean }> =>
    request(`/api/v1/assistant/knowledge?id=${encodeURIComponent(id)}`, { method: 'DELETE' }),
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
  /** 多模型通道（脱敏视图） */
  channels?: AssistantChannel[] | null
  /** 当前选中的厂商通道 ID */
  active_channel_id?: string
  /** token 预算上限：0 表示不限制 */
  daily_token_limit?: number
  monthly_token_limit?: number
  session_token_limit?: number
  /** 助手回复语言：zh-CN / zh-TW / en */
  language?: string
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
  daily_token_limit?: number
  monthly_token_limit?: number
  session_token_limit?: number
  /** 助手回复语言：zh-CN / zh-TW / en */
  language?: string
}

/** 目标闸门单条验收项 */
export interface AssistantGoalCriterion {
  metric: string
  condition: string
  actual: number
  passed: boolean
}

/** 目标闸门判定：met / unmet / skipped */
export interface AssistantGoal {
  status: string
  summary?: string
  criteria?: AssistantGoalCriterion[] | null
  run_id?: string
  updated_at?: string
}

/** 上下文分层状态：索引、摘要与原文的划分 */
export interface AssistantContextInfo {
  total_turns: number
  raw_turns: number
  compacted_turns: number
  summarized: boolean
  index?: string[] | null
  summary?: string
}

/** 多模型通道（接口返回脱敏字段 api_key_set，不回传密钥原文） */
export interface AssistantChannel {
  id: string
  name?: string
  base_url: string
  api_key?: string
  api_key_set?: boolean
  model: string
  roles?: string[] | null
  priority?: number
  weight?: number
  enabled: boolean
  failure_threshold?: number
  cooldown_seconds?: number
}

/** 通道运行统计 */
export interface AssistantChannelStats {
  id: string
  name?: string
  base_url: string
  model: string
  roles?: string[] | null
  priority?: number
  weight?: number
  enabled: boolean
  requests: number
  failures: number
  consecutive_failures: number
  circuit_opens: number
  circuit_open: boolean
}

/** token 预算上限：0 表示不限制 */
export interface AssistantBudget {
  daily_token_limit: number
  monthly_token_limit: number
  session_token_limit: number
}

export interface AssistantChannelsResponse {
  channels: AssistantChannel[] | null
  /** 当前选中的厂商通道 ID */
  active_channel_id?: string
  stats: AssistantChannelStats[] | null
  budget: AssistantBudget
}

/** 模型目录里的供应商信息 */
export interface AssistantModelCatalogProvider {
  id: string
  name: string
  base_url: string
  protocol?: string
  env_keys?: string[] | null
}

/** 模型目录里的模型能力与计费信息 */
export interface AssistantModelCatalogModel {
  id: string
  provider: string
  display_name?: string
  context_window?: number
  max_output?: number
  input_price_per_m?: number
  output_price_per_m?: number
  capabilities?: string[] | null
  tags?: string[] | null
}

/** 模型目录响应：内置目录与用户覆盖合并后的结果 */
export interface AssistantModelCatalogResponse {
  catalog: {
    version?: string
    providers?: AssistantModelCatalogProvider[] | null
    models?: AssistantModelCatalogModel[] | null
    aliases?: Record<string, string> | null
    roles?: Record<string, unknown> | null
  }
  resolved_roles?: Record<string, unknown> | null
}

/** token 用量与成本汇总：按模型、供应商与时间序列拆分 */
export interface AssistantUsageTotals {
  range?: string
  granularity?: string
  sessions: number
  turns: number
  prompt_tokens: number
  completion_tokens: number
  total_tokens: number
  today_tokens: number
  month_tokens: number
  total_cost_usd?: number
  today_cost_usd?: number
  month_cost_usd?: number
  active_days?: number
  tokens_per_active_day?: number
  priced_tokens?: number
  unpriced_tokens?: number
  cost_quality?: { model_priced: number; unpriced: number }
  by_model?: Record<string, AssistantUsageModel> | null
  by_provider?: AssistantUsageProvider[] | null
  time_series?: AssistantUsagePoint[] | null
  top_sessions?: Array<{ id: string; title: string; total_tokens: number; turns: number; cost_usd?: number }> | null
}

/** 单个模型的用量与估算费用 */
export interface AssistantUsageModel {
  provider?: string
  prompt_tokens: number
  completion_tokens: number
  total_tokens: number
  cost_usd?: number
  priced?: boolean
  turns?: number
}

/** 单个供应商的用量、费用与占比 */
export interface AssistantUsageProvider {
  provider: string
  name: string
  tokens: number
  cost_usd: number
  share: number
  turns?: number
}

/** 一个时间桶（天或月）的用量与费用 */
export interface AssistantUsagePoint {
  date: string
  prompt_tokens: number
  completion_tokens: number
  total_tokens: number
  cost_usd: number
  /** 按日聚合时各模型 token 拆分，用于堆叠趋势柱；按月聚合不返回 */
  models?: Record<string, number> | null
}

/** 规则化审批策略 */
export interface AssistantApprovalPolicy {
  id?: string
  name?: string
  enabled: boolean
  priority?: number
  action: 'allow' | 'deny' | 'ask'
  kinds?: string[]
  tools?: string[]
  risk_levels?: string[]
  command_patterns?: string[]
  path_prefixes?: string[]
  host_patterns?: string[]
  reason?: string
  created_at?: string
  updated_at?: string
}

export interface AssistantApprovalPoliciesResponse {
  policies: AssistantApprovalPolicy[] | null
  mode: ApprovalMode
}

/** 知识库文档摘要 */
export interface AssistantKnowledgeDocument {
  id: string
  title: string
  source?: string
  content_type?: string
  scope?: string
  tags?: string[] | null
  size: number
  chunks: number
  embedded: number
  created_at?: string
  updated_at?: string
}

export interface AssistantKnowledgeStats {
  documents: number
  chunks: number
  embeddings: number
}

export interface AssistantKnowledgeListResponse {
  documents: AssistantKnowledgeDocument[] | null
  stats: AssistantKnowledgeStats
  dir: string
}

export interface AssistantKnowledgeHit {
  document_id: string
  title: string
  source?: string
  scope?: string
  chunk_index: number
  text: string
  score: number
  keyword_score: number
  vector_score: number
}

export interface AssistantKnowledgeInput {
  title?: string
  source?: string
  content?: string
  content_type?: string
  url?: string
  scope?: string
  tags?: string[]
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
    /** 目标闸门判定：压测工具返回后下发 */
    | 'goal'
    /** 上下文分层状态：历史被压缩时下发 */
    | 'context'
    /** 试跑失败自愈：诊断与补丁待确认 / 已应用 / 已回滚 */
    | 'heal'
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
  /** 目标闸门状态（type=goal） */
  goal?: AssistantGoal
  /** 上下文分层信息（type=context） */
  context?: AssistantContextInfo
  /** 自愈诊断与补丁（type=heal） */
  heal?: AssistantHeal
}

/** 试跑失败自愈视图：与后端 HealView 对齐 */
export interface AssistantHeal {
  id: string
  session_id?: string
  category: string
  summary: string
  evidence?: string[] | null
  patches?: Array<{ field?: string; path?: string; description?: string; [key: string]: unknown }> | null
  diff?: string
  patched_config?: string
  format?: string
  auto_fixable: boolean
  /** pending 待确认 / applied 已应用 / rolled_back 已回滚 */
  status: string
  result?: string
  created_at?: string
  updated_at?: string
}

/** 自愈操作结果：应用/回滚后返回最新视图与还原的配置 */
export interface AssistantHealActionResult {
  ok: boolean
  config?: string
  heal: AssistantHeal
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
/** 定时任务一次执行的结论 */
export interface AssistantAutomationRun {
  at: string
  status: string
  session_id?: string
  summary?: string
  error?: string
  elapsed_ms?: number
}

/** 一条定时任务：到点派发提示词给助手 */
export interface AssistantAutomation {
  id: string
  name: string
  prompt: string
  freq: 'daily' | 'interval' | string
  time?: string
  interval_minutes?: number
  enabled: boolean
  notify_kind?: string
  notify_url?: string
  created_at: string
  updated_at: string
  next_run_at: string
  last_run?: AssistantAutomationRun | null
}

/** 定时任务保存入参 */
export interface AssistantAutomationInput {
  name: string
  prompt: string
  freq: 'daily' | 'interval'
  time?: string
  interval_minutes?: number
  enabled?: boolean
  notify_kind?: string
  notify_url?: string
}

export interface AssistantMemory {
  id: string
  kind: string
  text: string
  /** 作用域由系统自我学习归类：global / project / env / session */
  scope?: string
  source?: string
  hits: number
  /** 可选结构化字段：触发条件、可执行规则、验证证据 */
  trigger?: string
  rule?: string
  evidence?: string
  verified?: boolean
  expires_at?: string | null
  status?: string
  created_at: string
  updated_at: string
}

export interface AssistantMemoryHealthIssue {
  type: string
  memory_ids?: string[] | null
  detail: string
}

/** 记忆质量体检：过期 / 重复 / 冲突 / 未验证 */
export interface AssistantMemoryHealth {
  checked_at: string
  total: number
  active: number
  pending: number
  expired: number
  superseded: number
  unverified: number
  duplicates: number
  conflicts: number
  stale: number
  by_scope: Record<string, number>
  by_kind: Record<string, number>
  by_status: Record<string, number>
  issues?: AssistantMemoryHealthIssue[] | null
  healthy: boolean
}

/** 内置通用作用域（不需要手选，系统自动归类） */
export interface AssistantScopeInfo {
  name: string
  title: string
  description: string
  builtin: boolean
}

export interface AssistantMemoryList {
  memories: AssistantMemory[] | null
  dir: string
  embed: string
  stats?: AssistantMemoryStats
  health?: AssistantMemoryHealth
  scopes?: AssistantScopeInfo[] | null
  learned?: { projects?: string[] | null; envs?: string[] | null }
}

export interface AssistantGate {
  id: string
  title: string
  trigger: string
  rule: string
  evidence: string
  builtin: boolean
}

export interface AssistantRunbookParam {
  name: string
  label: string
  description?: string
  required?: boolean
  default?: string
}

export interface AssistantRunbookStep {
  index: number
  title: string
  goal: string
  tools?: string[] | null
  params?: string
  verify?: string
  evidence?: string
  approval?: boolean
  optional?: boolean
}

/** 压测 Runbook/SOP：内置闭环或由经验自动草拟 */
export interface AssistantRunbook {
  id: string
  title: string
  category?: string
  scenario?: string
  goal?: string
  keywords?: string[] | null
  aliases?: string[] | null
  params?: AssistantRunbookParam[] | null
  preconditions?: string[] | null
  steps: AssistantRunbookStep[]
  guardrails?: string[] | null
  done_criteria?: string[] | null
  status: string
  source?: string
  created_at?: string
  updated_at?: string
}

export interface AssistantCheckpointStep {
  title: string
  status: string
  evidence?: string
}

/** 压测任务检查点：跨会话续接 */
export interface AssistantCheckpoint {
  id: string
  title: string
  goal?: string
  project?: string
  session_id?: string
  status: string
  source?: string
  target?: string
  run_id?: string
  task_id?: string
  criteria?: string[] | null
  steps?: AssistantCheckpointStep[] | null
  evidence?: string[] | null
  decisions?: string[] | null
  blockers?: string[] | null
  next?: string[] | null
  danger?: string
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
  title?: string
  description: string
  group: string
  group_label: string
  annotations?: {
    title?: string
    readOnlyHint?: boolean
    destructiveHint?: boolean
    idempotentHint?: boolean
    openWorldHint?: boolean
  } | null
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
  system_prompt?: string
  tools?: string[] | null
  /** 模型通道角色：main / agent / embedding 或通道自定义角色 */
  model?: string
  /** 额外注入的技能名，只在该角色执行时生效 */
  skills?: string[] | null
  max_steps: number
  timeout_seconds?: number
  token_budget?: number
  builtin?: boolean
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
  archived?: boolean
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
      credentials: 'same-origin',
      headers: { 'Content-Type': 'application/json', ...authHeaders() },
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
    throw new ApiError(error instanceof Error ? error.message : translate('api.error.network'), 0)
  }

  if (!res.ok) {
    throw new ApiError(errorMessage(parseBody(await res.text()), res.status), res.status)
  }
  if (!res.body) {
    throw new ApiError(translate('api.error.noStream'), 0)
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
    res = await fetch(`/api/v1/assistant/sessions/${sessionId}/stream`, {
      credentials: 'same-origin',
      headers: authHeaders(),
      signal,
    })
  } catch (error) {
    if (signal?.aborted) return 'idle'
    throw new ApiError(error instanceof Error ? error.message : translate('api.error.network'), 0)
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
export async function readEventStream(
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

