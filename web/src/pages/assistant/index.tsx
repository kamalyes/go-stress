import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate, useSearchParams } from 'react-router'
import { toast } from 'sonner'
import {
  IconAdjustmentsHorizontal,
  IconArrowDown,
  IconArrowUp,
  IconBolt,
  IconBrain,
  IconChevronDown,
  IconCircleStop,
  IconClock,
  IconDownload,
  IconFileDiff,
  IconGitBranch,
  IconListCheck,
  IconLoader2,
  IconMinimize,
  IconNotebook,
  IconPaperclip,
  IconPlayerPlay,
  IconPlus,
  IconSettings,
  IconSparkles,
  IconTerminal2,
  IconTool,
  IconTrash,
  IconUsers,
  IconWorld,
  IconX,
} from '@tabler/icons-react'
import {
  api,
  errorText,
  resumeAssistantStream,
  streamAssistant,
  type ApprovalMode,
  type AssistantEvent,
  type AssistantSessionMeta,
  type AssistantTurn,
} from '@/lib/api'
import { useTheme } from '@/lib/theme-provider'
import { translate, useI18n } from '@/lib/i18n'
import { RichText } from './rich-text'
import { ReasoningPanel } from './reasoning'
import { SessionSidebar } from './sidebar'
import { DragHandle, useDragWidth } from '@/components/drag-handle'
import {
  filterItems,
  localCommands,
  skillItems,
  SlashPanel,
  slashQuery,
  type PaletteItem,
} from './slash'
import { AssistantSettingsDrawer } from './settings-drawer'
import { AssistantUsageDrawer } from './usage-drawer'
import { buildSessionMarkdown, downloadSessionMarkdown } from './export'
import { TimelinePanel } from './timeline-panel'
import { ChangesPanel } from './changes-panel'
import { AssistantMemoryDrawer } from './memory-drawer'
import { AssistantStressWorkspaceDrawer } from './stress-workspace-drawer'
import { AssistantAutomationsDrawer } from './automations-drawer'
import { ToolCard } from './tool-card'
import { parseTaskPlan, TaskPlanCard } from './task-plan'
import { ComposerMenu } from './composer-menu'
import { AccessPill, AgentPill, ModelPill, TeamPill, TokenPill, type TokenTurn } from './composer-pills'
import { atQuery, ContextPanel, contextItems, type ContextItem } from './context-panel'
import { ApprovalCard, type ApprovalState } from './approval'
import { loadActiveSession, saveActiveSession } from './active-session'
import { BrowserLivePanel } from './browser-live'
import { OverviewPanel } from './overview-panel'
import {
  loadWorkbench,
  saveWorkbench,
  SessionToolsPanel,
  TeamPanel,
  Workbench,
  type WorkbenchPanel,
  type WorkbenchState,
} from './workbench'
import { applyEvent } from './events'
import { MessageList } from './components/message-list'
import { COMMAND_TOOLS, TASK_PLAN_TOOL, commandOf, latestPlan } from './components/message-tools'
import { INPUT_HISTORY_LIMIT, loadInputHistory, liveViewPreferred, randomStopNote, rememberLiveView, saveInputHistory, upsertSession } from './hooks/assistant-utils'
import { EXAMPLES } from './examples'
import { PetDock, RageBurst, ReminderBurst, NoticeGlow, loadPetConfig, mergePetLines, pickPetLine, savePetConfig, type PetConfig, type PetLines, type PetMood } from './pet'
import { dueActivity, dueCustomReminder, duePetMoment } from './pet-clock'

// reminderMood 服务端给的情绪收窄成宠物支持的状态，非法值按完成状态处理
const REMINDER_MOODS: string[] = ['lunch', 'dinner', 'break', 'work_start', 'work_end', 'overtime', 'happy']

// PET_CUE_MOODS 任务进行中服务端能下发的情绪：作息提醒走另一套，不在这里
const PET_CUE_MOODS: string[] = ['thinking', 'working', 'happy', 'error', 'rage', 'idle']

/** 审批模式文案：切换成功后用 toast 回显 */
const APPROVAL_LABELS: Record<ApprovalMode, string> = {
  manual: 'assistant.pill.approval.manual.label',
  auto: 'assistant.pill.approval.auto.label',
  full: 'assistant.pill.approval.full.label',
  custom: 'assistant.pill.approval.custom.label',
}

function reminderMood(mood?: string | null): PetMood {
  return mood && REMINDER_MOODS.includes(mood) ? (mood as PetMood) : 'happy'
}
import type { AgentTrace, ChatMessage, MessageBranchGroup, TaskPlanItem, ToolRun } from './types'
import { TeamBoard } from './team-board'

/** 待发送的图片附件 */
interface Attachment {
  id: string
  name: string
  dataUrl: string
}

/** 单轮最多几张图，与服务端 maxImagesPerTurn 保持一致 */
const MAX_ATTACHMENTS = 4
/** 单张图片上限（编码后约 8MB） */
const MAX_ATTACHMENT_BYTES = 8 << 20

/**
 * 单个会话的运行态：消息、忙碌、授权与在跑的连接都各自独立
 *
 * 多会话并行就靠这份按会话拆开的状态：切走不掐连接，后台继续收事件，
 * 切回来直接看回同一份消息，不会把两轮输出搅在一起
 */
interface SessionRuntime {
  messages: ChatMessage[]
  busy: boolean
  stopping: boolean
  approvals: ApprovalState[]
  /** 本端发起的一轮流式连接 */
  stream: AbortController | null
  /** 重连恢复连接：跟随服务端那一轮的进度 */
  resume: { controller: AbortController; replyID: string; retry: number } | null
  /** 消息编号：同一条回复重连重建时不会串号 */
  seq: number
  /** 历史是否已从服务端加载过，避免切回来时覆盖掉实时消息 */
  loaded: boolean
  /** 分支组：最后一条问答历次重试/编辑重发的回答都留在这里，供左右切换 */
  branches: Record<string, MessageBranchGroup>
}

/** 还没建过运行态时的占位，避免每次渲染都新建对象 */
const EMPTY_RUNTIME: SessionRuntime = {
  messages: [],
  busy: false,
  stopping: false,
  approvals: [],
  stream: null,
  resume: null,
  seq: 0,
  loaded: false,
  branches: {},
}

/** 取最后一条提问与其后助手回复的下标：分支归档与切换都以这一组问答为单位 */
function lastExchangeIndexes(messages: ChatMessage[]): { userIndex: number; answerIndex: number } | null {
  let userIndex = -1
  for (let i = messages.length - 1; i >= 0; i -= 1) {
    if (messages[i].role === 'user' && !messages[i].steering) {
      userIndex = i
      break
    }
  }
  if (userIndex < 0) return null
  for (let i = messages.length - 1; i > userIndex; i -= 1) {
    if (messages[i].role === 'assistant') return { userIndex, answerIndex: i }
  }
  return null
}

/** 运行目标：新会话在服务端落盘后会换成正式 ID，事件要跟着改投 */
interface RunTarget {
  id: string
}

/** 读图片文件为 data URL，模型侧直接可用 */
function readImageFile(file: File): Promise<string> {
  return new Promise((resolve, reject) => {
    const reader = new FileReader()
    reader.onload = () => resolve(typeof reader.result === 'string' ? reader.result : '')
    reader.onerror = () => reject(reader.error ?? new Error(translate('assistant.page.readImageFailed')))
    reader.readAsDataURL(file)
  })
}

/** 会话页：Claude Code 风格的终端式对话，工具调用以卡片展开 */
export function AssistantPage() {
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const { t, locale } = useI18n()
  // 全屏布局下外面没有导航栏，这里留一个出口
  const { layoutMode, setLayoutMode } = useTheme()
  const statusQuery = useQuery({
    queryKey: ['assistant-status'],
    queryFn: api.assistantStatus,
    staleTime: 60_000,
    retry: false,
  })

  const [draft, setDraft] = useState('')
  // 从其他页面带问题跳进来（?ask=...）：预填到输入框由用户确认后发送，读完即从地址栏移除
  const [searchParams, setSearchParams] = useSearchParams()
  useEffect(() => {
    const ask = searchParams.get('ask')
    if (!ask) return
    setDraft(ask)
    const next = new URLSearchParams(searchParams)
    next.delete('ask')
    setSearchParams(next, { replace: true })
  }, [searchParams, setSearchParams])
  // 待发送的图片：支持点按钮选图、粘贴截图与拖拽
  const [attachments, setAttachments] = useState<Attachment[]>([])
  const [dragActive, setDragActive] = useState(false)
  const fileInputRef = useRef<HTMLInputElement | null>(null)
  // @ 上下文面板：候选索引与「按 Esc 关掉时的输入内容」
  const [atIndex, setAtIndex] = useState(0)
  const [atDismissed, setAtDismissed] = useState('')
  const [settingsOpen, setSettingsOpen] = useState(false)
  const [usageOpen, setUsageOpen] = useState(false)
  const [memoryOpen, setMemoryOpen] = useState(false)
  const [workspaceOpen, setWorkspaceOpen] = useState(false)
  const [automationsOpen, setAutomationsOpen] = useState(false)
  const [sessions, setSessions] = useState<AssistantSessionMeta[]>([])
  const [activeId, setActiveId] = useState('')
  // 首次进入时先等会话列表与历史加载完，避免先闪一下欢迎页再跳到历史
  const [booting, setBooting] = useState(true)
  // 当前技能：选中后随每次提问注入系统提示词
  const [activeSkill, setActiveSkill] = useState('')
  // 技能胶囊点开的切换弹层
  const [skillMenuOpen, setSkillMenuOpen] = useState(false)
  const skillMenuRef = useRef<HTMLDivElement | null>(null)
  // 当前子 agent 角色：选中后本轮直接由该角色执行，不走主线模型
  const [activeAgent, setActiveAgent] = useState('')
  const [paletteIndex, setPaletteIndex] = useState(0)
  // 输入框左侧「+」菜单：命令、技能与工具一览
  const [menuOpen, setMenuOpen] = useState(false)
  // 底部推荐词：由服务端下发，meta 事件到达时刷新
  const [tips, setTips] = useState<string[]>([])
  // 正在取消的单条命令 id：按钮上显示「停止中」，避免连点
  const [cancelling, setCancelling] = useState<string[]>([])
  // 每个会话一份运行态：多个会话可以同时跑，切走不中断
  const [runtimeTick, setRuntimeTick] = useState(0)
  const runtimesRef = useRef<Map<string, SessionRuntime>>(new Map())
  // 当前视图只渲染选中会话那一份；其余会话在后台继续收事件
  // runtimeTick 只是触发器：运行态存在 ref 里，每次改动 bump 一下让视图重渲染
  const runtime = useMemo(
    () => runtimesRef.current.get(activeId) ?? EMPTY_RUNTIME,
    [activeId, runtimeTick],
  )
  const messages = runtime.messages
  const busy = runtime.busy
  const stopping = runtime.stopping
  const approvals = runtime.approvals
  // 有哪些会话正在后台跑：侧边栏据此标运行中，新建/删除也不互相挡
  const runningIds: string[] = []
  runtimesRef.current.forEach((state, id) => {
    if (state.busy) runningIds.push(id)
  })
  // 当前会话 ID 的实时引用：后台会话的流要据此判断要不要提示「别处要授权」
  const activeIdRef = useRef(activeId)
  // 后台会话收到新回复但用户还没点开：侧边栏亮个小圆点，别让回答悄悄跑完没人知道
  const [unreadIds, setUnreadIds] = useState<string[]>([])
  useEffect(() => {
    activeIdRef.current = activeId
    setRuntimeTick(tick => tick + 1)
    setShowJumpBottom(false)
    // 点开会话即视为已读
    setUnreadIds(ids => (ids.includes(activeId) ? ids.filter(id => id !== activeId) : ids))
  }, [activeId])

  // 每个会话各存一份输入草稿与待发图片：切会话不串内容，切回来还能接着写
  const composerKeyRef = useRef(activeId)
  const composerStoreRef = useRef<Record<string, { draft: string; attachments: Attachment[] }>>({})
  const draftRef = useRef(draft)
  draftRef.current = draft
  const attachmentsRef = useRef(attachments)
  attachmentsRef.current = attachments
  useEffect(() => {
    const prevKey = composerKeyRef.current
    const nextKey = activeId
    if (prevKey === nextKey) return
    if (prevKey) {
      composerStoreRef.current[prevKey] = {
        draft: draftRef.current,
        attachments: attachmentsRef.current,
      }
    }
    if (!nextKey) {
      // 回到新对话：从空白开始，不把上一个会话的草稿带过来
      setDraft('')
      setAttachments([])
    } else {
      const saved = composerStoreRef.current[nextKey]
      if (saved) {
        setDraft(saved.draft)
        setAttachments(saved.attachments)
      } else if (prevKey) {
        // 切到另一个有内容的会话：不带上一个会话的输入
        setDraft('')
        setAttachments([])
      }
      // prevKey 为空且没有存档：空会话刚拿到正式 ID（首条消息/带 ask 参数进入），沿用当前输入
    }
    composerKeyRef.current = nextKey
  }, [activeId])

  // runtimeOf 取会话运行态；没有就建一份空的
  const runtimeOf = useCallback((id: string): SessionRuntime => {
    const map = runtimesRef.current
    const current = map.get(id)
    if (current) return current
    const created: SessionRuntime = { ...EMPTY_RUNTIME }
    map.set(id, created)
    return created
  }, [])

  // patchRuntime 只改目标会话那一份状态：后台会话的流不会写到当前视图里
  const patchRuntime = useCallback(
    (id: string, patch: (current: SessionRuntime) => Partial<SessionRuntime>) => {
      const map = runtimesRef.current
      const current = map.get(id) ?? { ...EMPTY_RUNTIME }
      map.set(id, { ...current, ...patch(current) })
      setRuntimeTick(tick => tick + 1)
    },
    [],
  )
  // 小宠物话术：服务端下发，Web 与 CLI 共用同一份
  const [petLines, setPetLines] = useState<PetLines | null>(null)
  // 宠物常规配置（大小/提醒/隐藏）：存本地，不动服务端
  const [petConfig, setPetConfig] = useState<PetConfig>(() => loadPetConfig())
  const updatePetConfig = useCallback((next: PetConfig) => {
    setPetConfig(next)
    savePetConfig(next)
  }, [])
  // 到点提醒：作息时间 + 用户随口记的提醒，命中后带特效弹出
  const [petNotice, setPetNotice] = useState<{ mood: PetMood; text?: string; burst?: boolean } | null>(null)
  const noticeTimerRef = useRef<number | null>(null)
  const showPetNotice = useCallback((mood: PetMood, text?: string, burst = false) => {
    setPetNotice({ mood, text, burst })
    if (noticeTimerRef.current) window.clearTimeout(noticeTimerRef.current)
    noticeTimerRef.current = window.setTimeout(() => setPetNotice(null), text ? 10_000 : 8_000)
  }, [])
  useEffect(() => {
    if (!statusQuery.data?.configured || !petConfig.remind) return
    const clock = statusQuery.data?.pet_clock
    const reminders = statusQuery.data?.pet_reminders ?? []
    const tick = () => {
      // 用户自己记的提醒优先，文案也用用户自己的
      const custom = dueCustomReminder(reminders)
      if (custom) {
        showPetNotice(reminderMood(custom.mood), custom.text, true)
        return
      }
      if (!clock) return
      const due = duePetMoment(clock)
      if (!due) {
        // 久坐提醒：上班时段每 45 分钟一次，起来动一动
        if (!dueActivity(clock)) return
        const activityLines = mergePetLines(petLines, (statusQuery.data?.pet_lines ?? null) as PetLines | null)
        const activityLine = pickPetLine(activityLines, 'activity')
        showPetNotice('activity', activityLine)
        return
      }
      // 台词优先从 status 里取：petLines 状态可能还没落下来，
      // 拿空的台词去 show 会导致到时只弹气泡，而且当天不再补
      const lines = mergePetLines(petLines, (statusQuery.data?.pet_lines ?? null) as PetLines | null)
      const line = pickPetLine(lines, due)
      showPetNotice(due, line)
    }
    tick()
    const timer = window.setInterval(tick, 30_000)
    return () => {
      window.clearInterval(timer)
      if (noticeTimerRef.current) window.clearTimeout(noticeTimerRef.current)
    }
  }, [
    statusQuery.data?.configured,
    petConfig.remind,
    petLines,
    statusQuery.data?.pet_clock,
    statusQuery.data?.pet_reminders,
    showPetNotice,
  ])
  // 服务端随任务下发的宠物情绪：表情、台词、要不要炸场都由后端决定
  const [petCue, setPetCue] = useState<{
    mood: PetMood
    line?: string
    effect?: string
    burst?: boolean
    at: number
  } | null>(null)
  const cueTimerRef = useRef<number | null>(null)
  const showPetCue = useCallback((cue: { mood: PetMood; line?: string; effect?: string; burst?: boolean }) => {
    setPetCue({ ...cue, at: Date.now() })
    if (cueTimerRef.current) window.clearTimeout(cueTimerRef.current)
    // 一次性演出：几秒后回落到「正在跑 / 待机」，不长期占着表情
    cueTimerRef.current = window.setTimeout(() => setPetCue(null), 4500)
  }, [])
  useEffect(
    () => () => {
      if (cueTimerRef.current) window.clearTimeout(cueTimerRef.current)
    },
    [],
  )
  // 工作台：右侧停靠面板（浏览器实时 / 团队 / 本会话工具），可停靠也可弹成浮窗
  const [workbench, setWorkbench] = useState<WorkbenchState>(() => loadWorkbench())
  const liveOpen = workbench.panel === 'browser'
  // 面板选择、宽度与浮窗位置都记在本地，刷新后回到上次的摆法
  useEffect(() => {
    saveWorkbench(workbench)
  }, [workbench])
  // 窄屏默认收起成图标轨，点开时以浮层覆盖对话区
  const [collapsed, setCollapsed] = useState(() =>
    typeof window !== 'undefined' ? window.innerWidth < 900 : false,
  )
  /** 会话列表宽度可拖，宽度记本地 */
  const sessionSidebar = useDragWidth({
    storageKey: 'go-stress.ai.sessions-width',
    initial: 236,
    min: 190,
    max: 420,
    edge: 'right',
  })
  const scrollRef = useRef<HTMLDivElement | null>(null)
  // 是否贴着底部：用户往上翻历史时不要被流式内容拽回底部，否则一直在跳
  const stickToBottomRef = useRef(true)
  // 上翻超过一屏时浮出「回到底部」按钮，流式输出期间也能一键跟上最新进度
  const [showJumpBottom, setShowJumpBottom] = useState(false)
  // 平滑滚动动画期间的回调保护：动画经过半途的 onScroll 不能当成用户主动上翻
  const scrollAnimUntilRef = useRef(0)
  const scrollToBottom = useCallback((smooth = true) => {
    stickToBottomRef.current = true
    setShowJumpBottom(false)
    const node = scrollRef.current
    if (!node) return
    if (!smooth) {
      node.scrollTop = node.scrollHeight
      return
    }
    scrollAnimUntilRef.current = Date.now() + 600
    node.scrollTo({ top: node.scrollHeight, behavior: 'smooth' })
  }, [])
  // 输入历史：↑/↓ 召回，最多 50 条，刷新后仍在
  const [historyItems, setHistoryItems] = useState<string[]>(() => loadInputHistory())
  const historyRef = useRef<string[]>(historyItems)
  const historyIndexRef = useRef(-1)
  const historyStashRef = useRef('')
  // 编辑重发：下一次发送带上 edit 模式，服务端据此回退落盘的旧问答
  const rewindModeRef = useRef<'' | 'retry' | 'edit'>('')
  // 下一次发送要落到哪个分支组：重试/编辑重发前写入，send 落消息时消费
  const branchIntentRef = useRef<{ groupID: string; variant: number } | null>(null)
  // 输入法状态：部分输入法（macOS 微信/搜狗）确认候选词时先触发 compositionend 再触发回车，
  // 此时 isComposing 已经是 false，只靠事件字段会把上屏当成发送
  const composingRef = useRef(false)
  const composingEndAtRef = useRef(0)

  useEffect(() => {
    historyRef.current = historyItems
  }, [historyItems])

  // 窗口从宽变窄时自动收起会话侧边栏：窄屏下它变成浮层，展开会盖住对话
  useEffect(() => {
    let wasNarrow = window.innerWidth < 900
    const onResize = () => {
      const narrow = window.innerWidth < 900
      if (narrow && !wasNarrow) setCollapsed(true)
      wasNarrow = narrow
    }
    window.addEventListener('resize', onResize)
    return () => window.removeEventListener('resize', onResize)
  }, [])

  const skillsQuery = useQuery({
    queryKey: ['assistant-skills'],
    queryFn: api.listAssistantSkills,
    staleTime: 30_000,
    retry: false,
  })

  // 技能切换弹层：点外面或 Esc 收起
  useEffect(() => {
    if (!skillMenuOpen) return
    const onPointerDown = (event: PointerEvent) => {
      if (skillMenuRef.current?.contains(event.target as Node)) return
      setSkillMenuOpen(false)
    }
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') setSkillMenuOpen(false)
    }
    document.addEventListener('pointerdown', onPointerDown, true)
    document.addEventListener('keydown', onKeyDown)
    return () => {
      document.removeEventListener('pointerdown', onPointerDown, true)
      document.removeEventListener('keydown', onKeyDown)
    }
  }, [skillMenuOpen])

  // 子 agent 角色：输入框「+」菜单里的派发入口
  const agentsQuery = useQuery({
    queryKey: ['assistant-agents'],
    queryFn: api.assistantAgents,
    staleTime: 60_000,
    retry: false,
  })
  const agentRoles = agentsQuery.data?.agents ?? []

  // 审批模式：与设置抽屉共用 query 缓存，切换后后端立即热生效
  const settingsQuery = useQuery({
    queryKey: ['assistant-settings'],
    queryFn: api.assistantSettings,
    staleTime: 30_000,
    retry: false,
  })
  const approvalMode: ApprovalMode = settingsQuery.data?.approval_mode ?? 'manual'
  const approvalModeMutation = useMutation({
    mutationFn: (mode: ApprovalMode) => api.setApprovalMode(mode),
    onSuccess: data => {
      void queryClient.invalidateQueries({ queryKey: ['assistant-settings'] })
      toast.success(t('assistant.page.toast.approvalSwitched', { mode: t(APPROVAL_LABELS[data.mode]) }))
    },
    onError: error =>
      toast.error(t('assistant.page.toast.approvalFailed', { error: errorText(error) })),
  })

  // 模型清单：切模型只改 model 字段，落盘后下一轮请求即生效
  const modelsQuery = useQuery({
    queryKey: ['assistant-models'],
    queryFn: api.assistantModels,
    staleTime: 5 * 60_000,
    retry: false,
  })
  const modelMutation = useMutation({
    mutationFn: ({ model, channelId }: { model: string; channelId?: string }) =>
      api.setAssistantModel(model, channelId),
    onSuccess: data => {
      void queryClient.invalidateQueries({ queryKey: ['assistant-settings'] })
      void queryClient.invalidateQueries({ queryKey: ['assistant-models'] })
      void queryClient.invalidateQueries({ queryKey: ['assistant-channels'] })
      toast.success(t('assistant.page.toast.modelSwitched', { model: data.model }))
    },
    onError: error => toast.error(t('assistant.page.toast.modelFailed', { error: errorText(error) })),
  })

  // Token 日志：按轮聚合，输入框左下角的胶囊与明细弹层都用这份数据
  const tokenTurns = useMemo<TokenTurn[]>(
    () =>
      messages
        .filter(message => message.role === 'assistant' && message.usage)
        .map(message => ({
          id: message.id,
          startedAt: message.startedAt,
          elapsedMs: message.elapsedMs,
          steps: message.steps,
          usage: message.usage!,
        })),
    [messages],
  )
  const tokenTotals = useMemo(
    () =>
      tokenTurns.reduce(
        (total, turn) => ({
          prompt_tokens: total.prompt_tokens + turn.usage.prompt_tokens,
          completion_tokens: total.completion_tokens + turn.usage.completion_tokens,
          total_tokens: total.total_tokens + turn.usage.total_tokens,
        }),
        { prompt_tokens: 0, completion_tokens: 0, total_tokens: 0 },
      ),
    [tokenTurns],
  )
  const pendingApprovals = approvals.filter(item => !item.message).length
  const pendingApprovalItems = useMemo(
    () =>
      approvals
        .filter(item => !item.message)
        .map(item => ({
          id: item.prompt.id,
          label: item.prompt.tool || item.prompt.host || item.prompt.kind,
          reason: item.prompt.reason || item.prompt.warnings?.[0],
        })),
    [approvals],
  )

  // 最后一条助手回复的位置：重试 / 编辑重发的入口只挂在它下面
  const lastAssistantId = useMemo(() => {
    for (let i = messages.length - 1; i >= 0; i--) {
      if (messages[i].role === 'assistant') return messages[i].id
    }
    return ''
  }, [messages])

  // 团队看板的成员：本轮所有 task 子 agent（含历史轮次还原的）
  const teamMembers = useMemo(() => {
    const members: AgentTrace[] = []
    for (const message of messages) {
      for (const tool of message.tools) {
        if (tool.agent) members.push(tool.agent)
      }
    }
    return members
  }, [messages])

  // @ 上下文候选：文件来自工作目录，技能与会话复用已有数据
  const at = useMemo(() => atQuery(draft), [draft])
  const contextQuery = useQuery({
    queryKey: ['assistant-context'],
    queryFn: () => api.assistantContext(''),
    enabled: at !== null,
    staleTime: 60_000,
    retry: false,
  })
  const atItems = useMemo(() => {
    if (!at || draft === atDismissed) return []
    return contextItems(
      contextQuery.data?.files ?? [],
      skillItems(skillsQuery.data?.skills ?? []),
      sessions,
      at.query,
    )
  }, [at, draft, atDismissed, contextQuery.data, skillsQuery.data, sessions])

  // 选中候选：把输入框末尾的 @片段 替换成引用
  const pickContext = useCallback(
    (item: ContextItem) => {
      const current = atQuery(draft)
      if (!current) return
      setDraft(`${draft.slice(0, current.start)}${item.insert} `)
      setAtIndex(0)
      setAtDismissed('')
    },
    [draft],
  )

  // 面板没开时也盯着浏览器状态：别的客户端（CLI / 另一个标签）在操作时也能被发现
  const browserLiveQuery = useQuery({
    queryKey: ['assistant-browser-live'],
    queryFn: api.assistantBrowserLive,
    enabled: Boolean(statusQuery.data?.tools?.some(name => name.startsWith('browser_'))) && !liveOpen,
    refetchInterval: 5000,
    retry: false,
  })
  const browserRunning = browserLiveQuery.data?.running ?? false

  const configured = statusQuery.data?.configured ?? false
  const model = statusQuery.data?.model ?? ''
  const tools = statusQuery.data?.tools ?? []

  // 推荐词以服务端为准：状态接口拿到一份，之后每轮 meta 事件再刷新一次
  useEffect(() => {
    const next = statusQuery.data?.tips
    if (next && next.length > 0) setTips(next)
  }, [statusQuery.data?.tips])
  // 小宠物话术同样跟状态一起下发，改文案不用重新发版
  useEffect(() => {
    const next = statusQuery.data?.pet_lines
    if (next) setPetLines(next)
  }, [statusQuery.data?.pet_lines])
  // 只有注册了浏览器工具才显示实时画面入口
  const browserAvailable = tools.some(name => name.startsWith('browser_'))

  // 正在跑的工具：输入框上方的「执行中」面板与状态行都从这里取
  const runningTools = useMemo(() => {
    const streaming = [...messages]
      .reverse()
      .find(message => message.role === 'assistant' && message.state === 'streaming')
    if (!streaming) return []
    return streaming.tools.filter(tool => tool.status === 'running')
  }, [messages])
  // 只有命令类工具才说「命令正在后台运行」，浏览器、读写文件不算
  const runningCommands = useMemo(
    () => runningTools.filter(tool => COMMAND_TOOLS.has(tool.name)),
    [runningTools],
  )
  const runningCommandItems = useMemo(
    () =>
      runningCommands.map(tool => ({
        id: tool.id,
        command: commandOf(tool),
        stopping: cancelling.includes(tool.id),
      })),
    [cancelling, runningCommands],
  )
  // 任务清单钉在输入框上方：从最后一条消息往前找最近一次 task_plan 提交
  // settled 表示这一轮已经结束：清单没标完成也收起，后续仍可手动展开回看
  const activePlan = useMemo(() => {
    for (let index = messages.length - 1; index >= 0; index -= 1) {
      const plan = latestPlan(messages[index].tools)
      if (plan && plan.items.length > 0) {
        return {
          title: plan.title,
          background: plan.background,
          prerequisites: plan.prerequisites,
          items: plan.items,
          planKey: messages[index].id,
          settled: messages[index].state === 'done',
        }
      }
    }
    return {
      title: undefined,
      background: undefined,
      prerequisites: [] as string[],
      items: [] as TaskPlanItem[],
      planKey: '',
      settled: false,
    }
  }, [messages])

  // 服务端说放什么就放什么：爆炸 / 彩纸 / 震屏 / 等授权泛光 / 派发火花
  const petEffect = petCue?.effect ?? ''
  const explosionActive = petEffect === 'explosion'
  const confettiActive = petEffect === 'confetti'
  useEffect(() => {
    if (petEffect !== 'shake') return
    document.body.classList.add('rage-shake')
    const timer = window.setTimeout(() => document.body.classList.remove('rage-shake'), 460)
    return () => {
      window.clearTimeout(timer)
      document.body.classList.remove('rage-shake')
    }
  }, [petEffect, petCue?.at])

  // 小宠物状态：作息提醒优先，其次是服务端随任务下发的情绪，最后才是本地兜底
  const petMood: PetMood = !configured
    ? 'sleep'
    : booting
      ? 'boot'
      : petNotice
        ? petNotice.mood
        : petCue
          ? petCue.mood
          : busy
            ? runningTools.length > 0
              ? 'working'
              : 'thinking'
            : 'idle'

  // 首次进入恢复会话：优先上次打开的，其次最近一次有内容的，避免落到空会话
  const bootstrappedRef = useRef(false)

  // 会话列表：新建/改名/删除后主动刷新，避免侧边栏与后端不一致
  const refreshSessions = useCallback(async () => {
    try {
      const data = await api.listAssistantSessions()
      const list = data.sessions ?? []
      setSessions(list)
      return list
    } catch {
      // 列表失败不影响对话本身，静默保留旧数据
      return null
    }
  }, [])

  useEffect(() => {
    let cancelled = false
    void refreshSessions().then(list => {
      // 首次回来没有未归档会话：直接展示欢迎页，归档会话不自动打开
      const visible = (list ?? []).filter(session => !session.archived)
      if (!cancelled && !bootstrappedRef.current && visible.length === 0) setBooting(false)
    })
    return () => {
      cancelled = true
    }
  }, [refreshSessions])

  // 浏览器已经在跑（可能由 CLI 触发）时自动亮出面板，用户手动关过就不再打扰
  useEffect(() => {
    if (liveOpen || !browserRunning || !liveViewPreferred()) return
    setWorkbench(current => ({ ...current, panel: 'browser' }))
  }, [browserRunning, liveOpen])

  // 流式事件统一入口：正常提问与刷新后重连走同一套合并逻辑
  const handleStreamEvent = useCallback(
    (event: AssistantEvent, target: RunTarget, replyID: string) => {
      // 宠物情绪：表情、台词、要不要炸场全听服务端的，前端只负责演出
      if (event.type === 'pet' && event.pet) {
        const cue = event.pet
        const mood = PET_CUE_MOODS.includes(cue.mood) ? (cue.mood as PetMood) : 'thinking'
        showPetCue({ mood, line: cue.line, effect: cue.effect, burst: cue.burst })
        return
      }
      if (event.type === 'done' || event.type === 'stopped') {
        // 本轮可能新建了提醒，刷新状态让前端立刻拿到
        void queryClient.invalidateQueries({ queryKey: ['assistant-status'] })
        // 后台会话跑完：侧边栏标未读，等用户点开再清掉
        if (target.id && target.id !== activeIdRef.current) {
          setUnreadIds(ids => (ids.includes(target.id) ? ids : [...ids, target.id]))
        }
      }
      // 浏览器工具一动就把实时画面打开；用户手动关过就不再自动弹
      if (event.type === 'tool_start' && event.name?.startsWith('browser_') && liveViewPreferred()) {
        setWorkbench(current => ({ ...current, panel: 'browser' }))
      }
      // 授权卡片：先挂上去等用户裁决，不参与消息合并
      if (event.type === 'approval' && event.approval) {
        const approval = event.approval
        patchRuntime(target.id, current => ({
          approvals: [
            ...current.approvals.filter(item => item.prompt.id !== approval.id),
            { prompt: approval, pending: false },
          ],
        }))
        // 后台会话在等授权：切过去才看得到卡片，先提醒一句
        if (target.id && target.id !== activeIdRef.current) {
          toast.info(t('assistant.page.toast.anotherSessionApproval'))
        }
        return
      }
      if (event.type === 'approval_result' && event.approval) {
        // 裁决结果一到就收掉卡片：别让「已允许」一直挂在输入框上方
        const id = event.approval.id
        patchRuntime(target.id, current => ({
          approvals: current.approvals.filter(item => item.prompt.id !== id),
        }))
        return
      }
      // 推荐词随 meta 事件下发：服务端改完，新一轮对话立刻生效
      if (event.type === 'meta') {
        if (event.tips && event.tips.length > 0) setTips(event.tips)
        // 技能是按提问自动命中的：只提示一句，不常驻胶囊，免得绑定后续对话
        if (event.skill && event.skill_auto) {
          toast.info(t('assistant.page.toast.skillAutoEnabled', { skill: event.skill }))
        }
        if (event.tips?.length || event.skill_auto) return
      }
      // 会话事件只刷侧边栏，不参与消息合并
      if (event.type === 'session') {
        const id = event.session_id
        if (!id) return
        // 空会话在服务端落盘后拿到了正式 ID：把这一轮的运行态搬过去
        if (target.id !== id) {
          const map = runtimesRef.current
          const from = map.get(target.id)
          if (from) {
            map.delete(target.id)
            map.set(id, from)
          }
          target.id = id
          setRuntimeTick(tick => tick + 1)
        }
        setActiveId(current => (current === '' || current === id ? id : current))
        // 只有这轮就是当前视图时才记住它；已经切到别的会话就别抢用户的选择
        if (activeIdRef.current === '' || activeIdRef.current === id) saveActiveSession(id)
        setSessions(previous =>
          upsertSession(previous, id, event.session_title ?? t('assistant.sidebar.newChat')),
        )
        return
      }
      patchRuntime(target.id, current => ({
        messages: current.messages.map(message =>
          message.id === replyID ? applyEvent(message, event) : message,
        ),
      }))
    },
    [patchRuntime, queryClient, showPetCue, t],
  )

  // 刷新/断线后接回后台仍在跑的那一轮：先按 run_state 重建消息，再重放已产生的事件
  const resumeRun = useCallback(
    (sessionID: string) => {
      if (!sessionID) return
      const current = runtimeOf(sessionID)
      current.resume?.controller.abort()
      const state = { controller: new AbortController(), replyID: '', retry: 0 }
      patchRuntime(sessionID, () => ({ resume: state }))
      const target: RunTarget = { id: sessionID }

      const connect = async (): Promise<void> => {
        let sawRun = false
        let finished = false
        try {
          await resumeAssistantStream(
            sessionID,
            event => {
              if (event.type === 'run_state') {
                sawRun = true
                // 每次重连都重建这一轮：之前应用过的增量由服务端缓冲重放补齐，不会重复
                let replyID = ''
                patchRuntime(target.id, runtimeState => {
                  const seq = runtimeState.seq + 1
                  replyID = `assistant-${seq}`
                  state.replyID = replyID
                  return {
                    seq,
                    busy: true,
                    stopping: false,
                    messages: [
                      ...runtimeState.messages.filter(message => message.id !== `assistant-${seq}`),
                      {
                        id: `user-${seq}`,
                        role: 'user',
                        text: event.question ?? '',
                        images: event.images ?? undefined,
                        tools: [],
                        state: 'done',
                      },
                      {
                        id: replyID,
                        role: 'assistant',
                        text: '',
                        tools: [],
                        state: 'streaming',
                        startedAt: Date.now(),
                      },
                    ],
                  }
                })
                stickToBottomRef.current = true
                return
              }
              if (!state.replyID) return
              if (event.type === 'done' || event.type === 'stopped') finished = true
              handleStreamEvent(event, target, state.replyID)
            },
            state.controller.signal,
          )
        } catch {
          // 网络抖动：下面统一退避重连
        }
        if (state.controller.signal.aborted) return
        if (finished) {
          patchRuntime(sessionID, () => ({ busy: false, stopping: false, resume: null }))
          void refreshSessions()
          return
        }
        // 没有在本端跑过：服务端可能暂时空闲，保持挂起等其它端发起新一轮
        // （服务端会 hold 住连接，最多 25s 没动静才返回，这里只做轻量重连）
        if (!sawRun) {
          patchRuntime(sessionID, () => ({ busy: false, stopping: false }))
          state.retry = 0
          window.setTimeout(() => {
            if (!state.controller.signal.aborted && runtimeOf(sessionID).resume === state) void connect()
          }, 1200)
          return
        }
        if (state.retry >= 20) {
          patchRuntime(sessionID, () => ({ busy: false }))
          return
        }
        // 服务端还在跑，只是这条连接断了：退避后接着看
        state.retry += 1
        window.setTimeout(() => {
          if (!state.controller.signal.aborted) void connect()
        }, 1200)
      }

      void connect()
    },
    [handleStreamEvent, patchRuntime, refreshSessions, runtimeOf],
  )

  const openSession = useCallback(async (id: string) => {
    if (!id) return
    // 点的是当前会话：保持现状，别把正在收的流掐了
    if (id === activeId) return
    setActiveId(id)
    // 记住当前会话：刷新后优先恢复它，而不是被新建的空会话顶掉
    saveActiveSession(id)
    stickToBottomRef.current = true
    const state = runtimeOf(id)
    if (state.loaded) {
      // 内存里已有这一轮（可能还在后台跑）：直接展示，别用历史覆盖实时消息
      if (!state.stream && !state.busy) resumeRun(id)
      return
    }
    try {
      const detail = await api.getAssistantSession(id)
      let seq = 0
      const history = (detail.turns ?? []).map(turn => {
        seq += 1
        const turnId = seq
        return {
          id: `${turn.role}-${turnId}`,
          role: turn.role,
          text: turn.content,
          images: turn.images,
          // 工具过程随轮次落盘，刷新后同样能点开看每一步
          tools: (turn.tools ?? []).map((tool, index) => ({
            id: tool.id || `hist-${turnId}-${index}`,
            name: tool.name,
            args: tool.arguments || '{}',
            status: tool.ok ? ('ok' as const) : ('error' as const),
            content: tool.content,
            truncated: tool.truncated,
            elapsed: tool.elapsed_ms,
          })),
          state: 'done' as const,
          // 历史轮次的时间戳用于 Token 日志展示，缺了会显示 --:--
          startedAt: turn.at ? Date.parse(turn.at) || undefined : undefined,
          // 历史轮次的统计也还原，刷新前后底部的耗时/步数/消耗保持一致
          steps: turn.steps,
          toolCalls: turn.tool_calls,
          elapsedMs: turn.elapsed_ms,
          usage: turn.usage,
          direct: turn.direct,
        }
      })
      patchRuntime(id, () => ({ messages: history, seq, loaded: true }))
      // 历史加载完接回后台任务：刷新时这一轮还没落盘，过程只在服务端缓冲里
      resumeRun(id)
    } catch {
      patchRuntime(id, () => ({ messages: [], loaded: true }))
    }
  }, [activeId, patchRuntime, resumeRun, runtimeOf])

  const createSession = useCallback(async () => {
    try {
      const session = await api.createAssistantSession()
      setActiveId(session.id)
      saveActiveSession(session.id)
      patchRuntime(session.id, () => ({ messages: [], seq: 0, loaded: true }))
      await refreshSessions()
    } catch {
      // 建会话失败时退化成「下一条提问自动新建」，不阻塞输入
      setActiveId('')
      saveActiveSession('')
      patchRuntime('', () => ({ messages: [], seq: 0, loaded: true }))
    }
  }, [patchRuntime, refreshSessions])

  const renameSession = useCallback(
    async (id: string, title: string) => {
      try {
        await api.renameAssistantSession(id, title)
        await refreshSessions()
      } catch {
        // 改名失败保持原样
      }
    },
    [refreshSessions],
  )

  const archiveSession = useCallback(
    async (id: string, archived: boolean) => {
      try {
        await api.archiveAssistantSession(id, archived)
        await refreshSessions()
        if (archived && id === activeId) {
          // 归档当前会话后退回欢迎页，避免停留在已归档对话上
          setActiveId('')
          saveActiveSession('')
        }
      } catch {
        // 归档失败保持原样
      }
    },
    [activeId, refreshSessions],
  )

  const deleteSession = useCallback(
    async (id: string) => {
      try {
        // 运行中的会话先喊停：否则删掉后任务还在后台跑，落盘会失败
        const state = runtimeOf(id)
        if (state.busy || state.stream) {
          void api.stopAssistantSession(id).catch(() => {})
        }
        state.stream?.abort()
        state.resume?.controller.abort()
        runtimesRef.current.delete(id)
        await api.deleteAssistantSession(id)
        if (id === activeId) {
          setActiveId('')
          saveActiveSession('')
        }
        setRuntimeTick(tick => tick + 1)
        await refreshSessions()
      } catch {
        // 删除失败保持原样
      }
    },
    [activeId, refreshSessions, runtimeOf],
  )

  // 首次进入恢复会话：优先上次打开的，其次最近一次有内容的，避免落到空会话
  useEffect(() => {
    if (bootstrappedRef.current || sessions.length === 0) return
    bootstrappedRef.current = true
    const visible = sessions.filter(session => !session.archived)
    const remembered = loadActiveSession()
    const target =
      visible.find(session => session.id === remembered) ??
      visible.find(session => session.turns > 0) ??
      visible[0]
    if (!target) {
      setBooting(false)
      return
    }
    void openSession(target.id).finally(() => setBooting(false))
  }, [sessions, openSession])

  // 斜杠面板：只在输入以 / 开头且未打空格时出现
  const paletteItems = useMemo(() => {
    const query = slashQuery(draft)
    if (query === null) return []
    const skills = skillsQuery.data?.skills ?? []
    return filterItems([...localCommands(), ...skillItems(skills)], query)
  }, [draft, skillsQuery.data, locale])

  useEffect(() => {
    setPaletteIndex(0)
  }, [draft])

  useEffect(() => {
    const node = scrollRef.current
    // 只在用户本来就贴着底部时自动跟随；翻历史时保持当前位置
    if (node && stickToBottomRef.current) node.scrollTop = node.scrollHeight
  }, [messages])

  // 离开页面收掉所有会话的长连接：聊天流与多端同步的挂起连接都不留后台请求
  // 不在这里掐恢复流：开发模式 StrictMode 会模拟一次卸载，掐掉就再也接不回来了
  useEffect(
    () => () => {
      for (const state of runtimesRef.current.values()) {
        state.stream?.abort()
        state.resume?.controller.abort()
      }
    },
    [],
  )

  const useConfig = useCallback(
    (yamlText: string) => {
      navigate('/plans/new', { state: { configText: yamlText } })
    },
    [navigate],
  )

  // 加入待发送图片：超过 4 张或体积超限的会被挡下并提示
  const addImages = useCallback(
    async (files: File[]) => {
      const picked = files.filter(file => file.type.startsWith('image/'))
      if (picked.length === 0) return
      const room = MAX_ATTACHMENTS - attachments.length
      if (room <= 0) {
        toast.error(t('assistant.page.toast.maxAttachments', { count: MAX_ATTACHMENTS }))
        return
      }
      const next: Attachment[] = []
      for (const file of picked.slice(0, room)) {
        if (file.size > MAX_ATTACHMENT_BYTES) {
          toast.error(
            t('assistant.page.toast.fileTooLarge', {
              name: file.name,
              size: MAX_ATTACHMENT_BYTES >> 20,
            }),
          )
          continue
        }
        try {
          const dataUrl = await readImageFile(file)
          if (dataUrl) {
            next.push({ id: `${file.name}-${Date.now()}-${next.length}`, name: file.name, dataUrl })
          }
        } catch (error) {
          toast.error(
            t('assistant.page.toast.readImageFailed', { name: file.name, error: errorText(error) }),
          )
        }
      }
      if (next.length > 0) setAttachments(previous => [...previous, ...next])
    },
    [attachments.length, t],
  )

  const send = useCallback(
    async (raw: string, images: string[] = [], mode: '' | 'retry' | 'edit' = '') => {
      const text = raw.trim()
      const sessionID = activeId
      // 只挡当前会话自己：别的会话在后台跑不影响这里提问
      if ((!text && images.length === 0) || !configured || booting) return

      // 这一轮还在跑：不另起一轮，改成「中途插话」，模型下一步会并进上下文
      if (busy) {
        if (!text || !sessionID) return
        try {
          await api.steerAssistantSession(sessionID, text)
          patchRuntime(sessionID, current => ({
            messages: [
              ...current.messages,
              {
                id: `steer-${Date.now()}`,
                role: 'user',
                text,
                tools: [],
                state: 'done',
                steering: true,
              },
            ],
          }))
          setDraft('')
          setAttachments([])
          toast.success(t('assistant.page.toast.steered'))
        } catch (error) {
          toast.error(t('assistant.page.toast.steerFailed', { error: errorText(error) }))
        }
        return
      }

      // /remember 直接写长期记忆，不触发模型调用
      if (text.startsWith('/remember')) {
        const content = text.slice('/remember'.length).trim()
        if (!content) {
          toast.error(t('assistant.page.toast.rememberUsage'))
          return
        }
        try {
          await api.addAssistantMemory(content)
          toast.success(t('assistant.page.toast.memorySaved'))
          setDraft('')
        } catch (error) {
          toast.error(t('assistant.memory.toast.addFailed', { error: errorText(error) }))
        }
        return
      }

      // 分支意图：重试 / 编辑重发前写入，标记这一轮问答属于哪个分支组
      const branch = branchIntentRef.current
      branchIntentRef.current = null

      // 本端要发新消息：先收掉这个会话挂起的重连，避免同一轮被自己的 watcher 再渲染一份
      const state = runtimeOf(sessionID)
      state.resume?.controller.abort()
      patchRuntime(sessionID, () => ({ resume: null }))

      // 用运行态里的最新消息（重试 / 编辑重发已在归档时切掉旧问答，不能用渲染闭包里的旧列表）
      const history: AssistantTurn[] = state.messages
        .filter(message => message.text.trim().length > 0 || (message.images?.length ?? 0) > 0)
        .map(message => ({ role: message.role, content: message.text, images: message.images }))
      history.push({ role: 'user', content: text, ...(images.length > 0 ? { images } : {}) })

      const seq = state.seq + 1
      const replyID = `assistant-${seq}`
      const userID = `user-${seq}`
      // 空会话在服务端落盘后会换成正式 ID，事件要跟着改投
      const target: RunTarget = { id: sessionID }
      const branchTag = branch ? { branchGroup: branch.groupID, branchVariant: branch.variant } : {}
      const pendingQuestion: ChatMessage = {
        id: userID,
        role: 'user',
        text,
        images: images.length > 0 ? images : undefined,
        tools: [],
        state: 'done',
        ...branchTag,
      }
      const pendingAnswer: ChatMessage = {
        id: replyID,
        role: 'assistant',
        text: '',
        tools: [],
        state: 'streaming',
        startedAt: Date.now(),
        ...branchTag,
      }

      patchRuntime(sessionID, current => ({
        seq,
        busy: true,
        stopping: false,
        approvals: [],
        messages: [...current.messages, pendingQuestion, pendingAnswer],
      }))
      if (branch) {
        // 占位进分支组：流式期间不展示切换器，结束后再把完整回答同步回快照
        patchRuntime(sessionID, current => {
          const group = current.branches[branch.groupID]
          if (!group) return {}
          const variants = [...group.variants]
          variants[branch.variant] = { question: pendingQuestion, answer: pendingAnswer }
          return {
            branches: {
              ...current.branches,
              [branch.groupID]: { ...group, variants, active: branch.variant },
            },
          }
        })
      }
      setDraft('')
      setAttachments([])
      // 新提问一定回到最新一条
      stickToBottomRef.current = true

      // 记入输入历史：去重后保留最近 50 条，方便 ↑ 直接召回
      if (text) {
        const entries = [...historyRef.current.filter(item => item !== text), text].slice(-INPUT_HISTORY_LIMIT)
        historyRef.current = entries
        setHistoryItems(entries)
        saveInputHistory(entries)
      }
      historyIndexRef.current = -1
      historyStashRef.current = ''

      const controller = new AbortController()
      patchRuntime(sessionID, () => ({ stream: controller }))

      try {
        // 重试 / 编辑重发：让服务端先回退落盘的旧问答，再按本次提问重跑
        const effectiveMode = mode || rewindModeRef.current
        rewindModeRef.current = ''
        await streamAssistant(
          history,
          event => handleStreamEvent(event, target, replyID),
          controller.signal,
          sessionID,
          activeSkill,
          activeAgent,
          effectiveMode,
        )
        const finishedID = target.id
        patchRuntime(finishedID, current => ({
          messages: current.messages.map(message =>
            message.id === replyID && message.state !== 'error' && message.elapsedMs === undefined
              ? { ...message, state: 'done', elapsedMs: Date.now() - (message.startedAt ?? Date.now()) }
              : message,
          ),
        }))
      } catch (error) {
        // 用户点「停止」导致的 AbortError 不算失败，保留已收到的内容
        const aborted = controller.signal.aborted
        const message = errorText(error)
        // 主动停的时候给一句随机收尾，比静默结束更有反馈
        if (aborted) toast.success(randomStopNote())
        const failedID = target.id
        patchRuntime(failedID, current => ({
          messages: current.messages.map(item =>
            item.id === replyID
              ? {
                  ...item,
                  elapsedMs: Date.now() - (item.startedAt ?? Date.now()),
                  ...(aborted ? { state: 'done' as const } : { state: 'error' as const, error: message }),
                }
              : item,
          ),
        }))
      } finally {
        patchRuntime(target.id, () => ({ stream: null, busy: false, stopping: false }))
        // 标题可能刚被首轮提问定下来，刷新侧边栏
        void refreshSessions()
      }
    },
    [activeAgent, activeId, activeSkill, booting, busy, configured, handleStreamEvent, messages, patchRuntime, refreshSessions, runtimeOf],
  )

  // 归档最后一条问答：旧分支留在分支组里，下一次发送作为新分支追加（LobeChat 风格）
  const archiveLastExchange = useCallback(
    (mode: 'retry' | 'edit') => {
      if (busy) return null
      if (mode === 'retry' && !configured) return null
      const state = runtimeOf(activeId)
      const indexes = lastExchangeIndexes(state.messages)
      if (!indexes) return null
      const userMsg = state.messages[indexes.userIndex]
      const answerMsg = state.messages[indexes.answerIndex]
      const groupID = answerMsg.branchGroup ?? userMsg.branchGroup ?? userMsg.id
      const existing = state.branches[groupID]
      const activeIndex = existing?.active ?? 0
      // 当前展示的分支先用最新内容刷新快照，再在其后追加新分支
      const base = existing
        ? existing.variants.map((item, index) =>
            index === activeIndex
              ? {
                  question: { ...userMsg, branchGroup: groupID, branchVariant: activeIndex },
                  answer: { ...answerMsg, branchGroup: groupID, branchVariant: activeIndex },
                }
              : item,
          )
        : [
            {
              question: { ...userMsg, branchGroup: groupID, branchVariant: 0 },
              answer: { ...answerMsg, branchGroup: groupID, branchVariant: 0 },
            },
          ]
      const variantIndex = base.length
      patchRuntime(activeId, current => ({
        messages: current.messages.slice(0, indexes.userIndex),
        branches: {
          ...current.branches,
          [groupID]: { id: groupID, variants: base, active: variantIndex },
        },
      }))
      branchIntentRef.current = { groupID, variant: variantIndex }
      return { userMsg, groupID, variantIndex }
    },
    [activeId, busy, configured, patchRuntime, runtimeOf],
  )

  // 重试上一条：旧回答归档进分支组，再按原提问重跑（服务端会回退落盘的同一条回复）
  const retryLast = useCallback(() => {
    const archived = archiveLastExchange('retry')
    if (!archived) return
    void send(archived.userMsg.text, archived.userMsg.images ?? [], 'retry')
  }, [archiveLastExchange, send])

  // 编辑上一条提问：旧问答归档进分支组，问题与图片放回输入框，发送时带上 edit 模式
  const editLast = useCallback(() => {
    if (busy) return
    const archived = archiveLastExchange('edit')
    if (!archived) return
    setDraft(archived.userMsg.text)
    setAttachments(
      (archived.userMsg.images ?? []).map((dataUrl, index) => ({
        id: `edit-${index}`,
        name: t('assistant.page.attachment.defaultName', { index: index + 1 }),
        dataUrl,
      })),
    )
    rewindModeRef.current = 'edit'
  }, [archiveLastExchange, busy, t])

  // 最后一个问答的分支状态：只有存在多个变体时展示切换器
  const lastBranch = useMemo(() => {
    const indexes = lastExchangeIndexes(messages)
    if (!indexes) return null
    const answer = messages[indexes.answerIndex]
    if (!answer.branchGroup) return null
    const group = runtime.branches[answer.branchGroup]
    if (!group || group.variants.length < 2) return null
    if (group.active < 0 || group.active >= group.variants.length) return null
    return { groupID: answer.branchGroup, total: group.variants.length, active: group.active }
  }, [messages, runtime.branches])

  // 切换分支：先同步当前分支最新内容，再用目标分支的问答替换界面上的最后一轮
  const switchBranch = useCallback(
    (groupID: string, index: number) => {
      if (busy) return
      patchRuntime(activeId, current => {
        const group = current.branches[groupID]
        if (!group || index < 0 || index >= group.variants.length || index === group.active) return {}
        const indexes = lastExchangeIndexes(current.messages)
        if (!indexes) return {}
        // 把当前展示分支的最新内容（含刚流式结束的回答）同步回快照，切走时不丢
        const synced = group.variants.map((item, i) =>
          i === group.active
            ? {
                question: current.messages[indexes.userIndex],
                answer: current.messages[indexes.answerIndex],
              }
            : item,
        )
        const target = synced[index]
        if (!target) return {}
        return {
          messages: [
            ...current.messages.slice(0, indexes.userIndex),
            target.question,
            target.answer,
          ],
          branches: {
            ...current.branches,
            [groupID]: { ...group, variants: synced, active: index },
          },
        }
      })
    },
    [activeId, busy, patchRuntime],
  )

  // 点回复里的工具名时，替用户问一句用法，省得自己组织语言
  const askTool = useCallback(
    (question: string) => {
      const text = question.trim()
      if (!text) return
      void send(text)
    },
    [send],
  )

  const stop = useCallback(() => {
    if (!activeId || stopping) return
    // 任务在服务端后台跑，只掐本地连接停不下来：先显式喊停
    void api.stopAssistantSession(activeId).catch(() => {})
    const state = runtimeOf(activeId)
    const streaming = state.stream
    patchRuntime(activeId, () => ({ stopping: true }))
    state.stream?.abort()
    // 重连恢复中的连接也一起收掉，本地立刻收尾
    state.resume?.controller.abort()
    patchRuntime(activeId, () => ({ stream: null, resume: null }))
    if (!streaming) {
      patchRuntime(activeId, () => ({ busy: false, stopping: false }))
      toast.success(randomStopNote())
    }
  }, [activeId, patchRuntime, runtimeOf, stopping])

  // 停掉单条工具调用：卡住的命令单独停，整轮对话继续往下走
  const cancelTool = useCallback(async (id: string) => {
    setCancelling(previous => (previous.includes(id) ? previous : [...previous, id]))
    try {
      await api.cancelAssistantTool(id)
    } catch (error) {
      toast.error(t('assistant.page.toast.toolStopFailed', { error: errorText(error) }))
    } finally {
      setCancelling(previous => previous.filter(item => item !== id))
    }
  }, [t])

  const patchWorkbench = useCallback((patch: Partial<WorkbenchState>) => {
    setWorkbench(current => ({ ...current, ...patch }))
  }, [])

  const closePanel = useCallback(() => {
    setWorkbench(current => ({ ...current, panel: null }))
  }, [])

  // 同一面板再点一次就收起，和工具栏图标的交互保持一致
  const togglePanel = useCallback((panel: WorkbenchState['panel']) => {
    setWorkbench(current => ({ ...current, panel: current.panel === panel ? null : panel }))
  }, [])

  const closeLive = useCallback(() => {
    closePanel()
    rememberLiveView(false)
  }, [closePanel])

  const toggleLive = useCallback(() => {
    setWorkbench(current => {
      const next = current.panel === 'browser' ? null : 'browser'
      rememberLiveView(next === 'browser')
      return { ...current, panel: next }
    })
  }, [])

  // 工作台面板：只在被选中时才会挂载，浏览器面板不会在后台偷偷轮询
  const workbenchPanels = useMemo<WorkbenchPanel[]>(
    () => [
      {
        key: 'overview',
        title: t('assistant.overview.title'),
        icon: <IconListCheck size={13} stroke={1.9} />,
        body: (
          <OverviewPanel
            title={activePlan.title}
            background={activePlan.background}
            prerequisites={activePlan.prerequisites}
            items={activePlan.items}
            messages={messages}
            model={settingsQuery.data?.model || modelsQuery.data?.current || ''}
            approvals={pendingApprovals}
            pendingApprovals={pendingApprovalItems}
            runningCommands={runningCommandItems}
            onCancelCommand={cancelTool}
            busy={busy}
          />
        ),
      },
      {
        key: 'timeline',
        title: t('assistant.page.panel.timeline'),
        icon: <IconGitBranch size={13} stroke={1.9} />,
        body: <TimelinePanel messages={messages} />,
      },
      {
        key: 'changes',
        title: t('assistant.page.panel.changes'),
        icon: <IconFileDiff size={13} stroke={1.9} />,
        body: <ChangesPanel messages={messages} />,
      },
      {
        key: 'browser',
        title: t('assistant.page.panel.browser'),
        icon: <IconWorld size={13} stroke={1.9} />,
        body: <BrowserLivePanel onClose={closeLive} />,
      },
      {
        key: 'team',
        title: t('assistant.pill.team.label'),
        icon: <IconUsers size={13} stroke={1.9} />,
        body: <TeamPanel members={teamMembers} />,
      },
      {
        key: 'tools',
        title: t('assistant.page.panel.tools'),
        icon: <IconTool size={13} stroke={1.9} />,
        body: <SessionToolsPanel messages={messages} />,
      },
    ],
    [activePlan.background, activePlan.items, activePlan.prerequisites, activePlan.title, busy, cancelTool, closeLive, messages, modelsQuery.data?.current, pendingApprovalItems, pendingApprovals, runningCommandItems, settingsQuery.data?.model, teamMembers, t, tokenTotals.total_tokens, tools.length],
  )

  // 裁决授权：服务端确认后立刻撤掉卡片，失败才留在原地显示原因
  const resolveApproval = useCallback(
    async (
      id: string,
      decision: 'allow' | 'deny',
      scope: 'session' | 'always',
      extra: { message?: string; rule?: string } = {},
    ) => {
      const sessionID = activeId
      patchRuntime(sessionID, current => ({
        approvals: current.approvals.map(item =>
          item.prompt.id === id ? { ...item, pending: true } : item,
        ),
      }))
      try {
        await api.resolveAssistantApproval(id, decision, scope, extra)
        patchRuntime(sessionID, current => ({
          approvals: current.approvals.filter(item => item.prompt.id !== id),
        }))
      } catch (error) {
        patchRuntime(sessionID, current => ({
          approvals: current.approvals.map(item =>
            item.prompt.id === id
              ? { ...item, pending: false, message: errorText(error) }
              : item,
          ),
        }))
      }
    },
    [activeId, patchRuntime],
  )

  // 面板选中：技能挂到输入框上方，本地命令直接执行
  const pickPaletteItem = useCallback(
    (item: PaletteItem) => {
      setDraft('')
      if (item.kind === 'skill') {
        setActiveSkill(item.name)
        return
      }
      if (item.name === 'remember') {
        setDraft('/remember ')
        return
      }
      if (item.name === 'new') void createSession()
      else if (item.name === 'clear') patchRuntime(activeId, () => ({ messages: [] }))
      else if (item.name === 'memory') setMemoryOpen(true)
      else if (item.name === 'settings') setSettingsOpen(true)
      else if (item.name === 'stop') stop()
    },
    [activeId, createSession, patchRuntime, stop],
  )

  return (
    <div className="flex h-full min-h-0 flex-col gap-4">
      {statusQuery.isSuccess && !configured ? (
        <div className="rounded-[12px] border border-warning/40 bg-warning-soft px-4 py-3 text-[13px] text-warning">
          <p className="font-medium">{t('assistant.page.notConfigured.title')}</p>
          <p className="mt-1 leading-relaxed">
            {statusQuery.data?.hint ?? t('assistant.page.notConfigured.hint')}
          </p>
          <button
            type="button"
            className="btn btn-sm mt-2"
            onClick={() => setSettingsOpen(true)}
          >
            {t('assistant.page.notConfigured.action')}
          </button>
        </div>
      ) : null}

      <div className="assistant-shell is-fill flex min-h-0 flex-1 overflow-hidden rounded-[14px] border border-border bg-surface shadow-md">
        <SessionSidebar
          sessions={sessions}
          activeId={activeId}
          runningIds={runningIds}
          unreadIds={unreadIds}
          collapsed={collapsed}
          onToggleCollapse={() => setCollapsed(value => !value)}
          onSelect={id => void openSession(id)}
          onCreate={() => void createSession()}
          onRename={(id, title) => void renameSession(id, title)}
          onDelete={id => void deleteSession(id)}
          onArchive={(id, archived) => void archiveSession(id, archived)}
          width={collapsed ? undefined : sessionSidebar.width}
        />

        {collapsed ? null : (
          <DragHandle
            onPointerDown={sessionSidebar.start}
            title={t('assistant.page.dragSessionsWidth')}
          />
        )}

        <div className="flex min-h-0 min-w-0 flex-1 flex-col bg-background">
        <div className="flex items-center justify-between gap-3 border-b border-border px-4 py-2.5">
          <div className="flex min-w-0 flex-1 items-center gap-2 text-[13px]">
            <span
              className="max-w-[360px] truncate font-medium text-foreground"
              title={sessions.find(item => item.id === activeId)?.title || t('assistant.sidebar.newChat')}
            >
              {sessions.find(item => item.id === activeId)?.title || t('assistant.sidebar.newChat')}
            </span>
          </div>
          <div className="flex shrink-0 items-center gap-1">
            <button
              type="button"
              className={
                workbench.panel === 'overview'
                  ? 'rounded p-1.5 text-primary transition'
                  : 'rounded p-1.5 text-subtle transition hover:bg-muted hover:text-foreground'
              }
              title={t('assistant.overview.title')}
              onClick={() => togglePanel('overview')}
            >
              <IconListCheck size={14} stroke={1.8} />
            </button>
            <button
              type="button"
              className={
                workbench.panel === 'changes'
                  ? 'rounded p-1.5 text-primary transition'
                  : 'rounded p-1.5 text-subtle transition hover:bg-muted hover:text-foreground'
              }
              title={t('assistant.page.panel.changes')}
              onClick={() => togglePanel('changes')}
            >
              <IconFileDiff size={14} stroke={1.8} />
            </button>
            <button
              type="button"
              className="rounded p-1.5 text-subtle transition hover:bg-muted hover:text-foreground"
              title={t('assistant.page.title.exitWorkspace')}
              onClick={() => {
                // 沉浸模式默认开启：离开时把布局偏好恢复成带导航的默认值
                if (layoutMode === 'full') setLayoutMode('default')
                navigate('/')
              }}
            >
              <IconMinimize size={14} stroke={1.8} />
            </button>
            <button
              type="button"
              className="rounded p-1.5 text-subtle transition hover:bg-muted hover:text-foreground"
              title={t('assistant.page.title.hub')}
              onClick={() => {
                // 进阶页带控制台导航：和退出工作区一样先恢复带侧栏的布局
                if (layoutMode === 'full') setLayoutMode('default')
                navigate('/hub')
              }}
            >
              <IconAdjustmentsHorizontal size={14} stroke={1.8} />
            </button>
            <button
              type="button"
              className="rounded p-1.5 text-subtle transition hover:bg-muted hover:text-foreground disabled:cursor-default disabled:opacity-40"
              title={t('assistant.page.action.export')}
              disabled={messages.length === 0}
              onClick={() => {
                const title = sessions.find(item => item.id === activeId)?.title ?? ''
                const markdown = buildSessionMarkdown(messages, title)
                downloadSessionMarkdown(title || t('assistant.sidebar.newChat'), markdown)
                toast.success(t('assistant.page.toast.exported'))
              }}
            >
              <IconDownload size={14} stroke={1.8} />
            </button>
            <button
              type="button"
              className="rounded p-1.5 text-subtle transition hover:bg-muted hover:text-foreground"
              title={t('assistant.page.title.memory')}
              onClick={() => setMemoryOpen(true)}
            >
              <IconBrain size={14} stroke={1.8} />
            </button>
            <button
              type="button"
              className="rounded p-1.5 text-subtle transition hover:bg-muted hover:text-foreground"
              title={t('assistant.workspace.title')}
              onClick={() => setWorkspaceOpen(true)}
            >
              <IconNotebook size={14} stroke={1.8} />
            </button>
            <button
              type="button"
              className="rounded p-1.5 text-subtle transition hover:bg-muted hover:text-foreground"
              title={t('assistant.page.title.automations')}
              onClick={() => setAutomationsOpen(true)}
            >
              <IconClock size={14} stroke={1.8} />
            </button>
            <button
              type="button"
              className="rounded p-1.5 text-subtle transition hover:bg-muted hover:text-foreground"
              title={t('assistant.settings.title')}
              onClick={() => setSettingsOpen(true)}
            >
              <IconSettings size={14} stroke={1.8} />
            </button>
          </div>
        </div>

        {browserRunning && !liveOpen ? (
          <button
            type="button"
            onClick={toggleLive}
            className="flex w-full items-center gap-2 border-b border-warning/40 bg-warning-soft px-4 py-2 text-left font-mono text-[12px] text-warning transition hover:opacity-90"
          >
            <span className="h-1.5 w-1.5 shrink-0 animate-pulse rounded-full bg-[#28c840]" />
            {t('assistant.page.browserRunningBanner')}
          </button>
        ) : null}

        <TeamBoard members={teamMembers} />

        <div className="relative flex min-h-0 flex-1 flex-col">
          <div
            ref={scrollRef}
            className="assistant-messages min-h-0 flex-1 overflow-y-auto px-4 py-5 text-[14px] leading-relaxed"
            onScroll={event => {
              const node = event.currentTarget
              const distance = node.scrollHeight - node.scrollTop - node.clientHeight
              // 距底 48px 内算「贴着底部」，流式输出继续跟随
              stickToBottomRef.current = distance < 48
              // 平滑回滚动画中的中间位置不算用户上翻，避免按钮闪一下又消失
              if (Date.now() < scrollAnimUntilRef.current) return
              setShowJumpBottom(distance > 160)
            }}
          >
            <div className="assistant-stream mx-auto w-full max-w-[820px]">
              <MessageList
                booting={booting}
                configured={configured}
                messages={messages}
                tools={tools}
                onSend={send}
                onUseConfig={useConfig}
                onCancelTool={cancelTool}
                onAskTool={askTool}
                lastAssistantId={lastAssistantId}
                busy={busy}
                onRetry={retryLast}
                onEdit={editLast}
                branch={
                  lastBranch && !busy
                    ? {
                        total: lastBranch.total,
                        active: lastBranch.active,
                        onSwitch: index => switchBranch(lastBranch.groupID, index),
                      }
                    : null
                }
              />
            </div>
          </div>
          {showJumpBottom ? (
            <button
              type="button"
              className="assistant-jump-bottom"
              title={t('assistant.chat.action.jumpBottom')}
              onClick={() => scrollToBottom(true)}
            >
              <IconArrowDown size={13} stroke={2} />
              {t('assistant.chat.action.jumpBottom')}
            </button>
          ) : null}
        </div>

        {approvals.length > 0 ? (
          <div className="border-t border-border px-3 pt-3">
            <div className="mx-auto flex w-full max-w-[820px] flex-col gap-2">
              {approvals.map(item => (
                <ApprovalCard key={item.prompt.id} state={item} onResolve={resolveApproval} />
              ))}
            </div>
          </div>
        ) : null}

        <form
          className="relative shrink-0 border-t border-border p-3"
          onSubmit={event => {
            event.preventDefault()
            void send(draft, attachments.map(item => item.dataUrl))
          }}
        >
          {paletteItems.length > 0 ? (
            <SlashPanel items={paletteItems} activeIndex={paletteIndex} onPick={pickPaletteItem} />
          ) : null}
          {atItems.length > 0 ? (
            <ContextPanel items={atItems} activeIndex={atIndex} onPick={pickContext} />
          ) : null}

          {activeSkill ? (
            <div className="slash-chip-row mx-auto w-full max-w-[820px]">
              <div className="slash-chip-wrap" ref={skillMenuRef}>
                <span className="slash-chip">
                  <button
                    type="button"
                    className="slash-chip-main"
                    title={t('assistant.page.skill.switchTip')}
                    aria-haspopup="menu"
                    aria-expanded={skillMenuOpen}
                    onClick={() => setSkillMenuOpen(value => !value)}
                  >
                    /{activeSkill}
                    <IconChevronDown size={11} stroke={2} />
                  </button>
                  <button
                    type="button"
                    className="slash-chip-clear"
                    title={t('assistant.page.skill.remove')}
                    onClick={() => setActiveSkill('')}
                  >
                    ×
                  </button>
                </span>
                {skillMenuOpen ? (
                  <div className="slash-skill-menu" role="menu">
                    <div className="slash-skill-menu-head">{t('assistant.page.skill.switchTitle')}</div>
                    <div className="slash-skill-menu-list">
                      <button
                        type="button"
                        role="menuitemradio"
                        aria-checked={false}
                        className="slash-skill-opt"
                        onClick={() => {
                          setActiveSkill('')
                          setSkillMenuOpen(false)
                        }}
                      >
                        <span className="slash-skill-opt-main">
                          <span className="slash-skill-opt-title">
                            {t('assistant.page.skill.noneTitle')}
                          </span>
                          <span className="slash-skill-opt-desc">
                            {t('assistant.page.skill.noneDesc')}
                          </span>
                        </span>
                      </button>
                      {(skillsQuery.data?.skills ?? []).map(item => (
                        <button
                          key={item.name}
                          type="button"
                          role="menuitemradio"
                          aria-checked={activeSkill === item.name}
                          className={
                            activeSkill === item.name ? 'slash-skill-opt is-active' : 'slash-skill-opt'
                          }
                          title={item.description}
                          onClick={() => {
                            setActiveSkill(item.name)
                            setSkillMenuOpen(false)
                          }}
                        >
                          <span className="slash-skill-opt-main">
                            <span className="slash-skill-opt-title">{item.title || item.name}</span>
                            <span className="slash-skill-opt-desc">{item.description}</span>
                          </span>
                          <span className="slash-skill-opt-name">/{item.name}</span>
                        </button>
                      ))}
                    </div>
                  </div>
                ) : null}
              </div>
            </div>
          ) : null}

          {busy ? (
            <div className="mx-auto mb-2 flex w-full max-w-[820px] items-center gap-2 px-0.5 font-mono text-[12px] text-muted-fg">
              <span
                className={
                  stopping
                    ? 'h-1.5 w-1.5 shrink-0 animate-pulse rounded-full bg-danger'
                    : 'h-1.5 w-1.5 shrink-0 animate-pulse rounded-full bg-primary'
                }
              />
              <span className="truncate">
                {stopping
                  ? t('assistant.page.status.stopping')
                  : runningTools.length > 0
                    ? t('assistant.page.status.runningTool', { name: runningTools[0]?.name ?? '' })
                    : t('assistant.page.status.planning')}
              </span>
            </div>
          ) : null}

          {runningCommands.length > 0 && workbench.panel !== 'overview' ? (
            <div className="mx-auto mb-2 w-full max-w-[820px] overflow-hidden rounded-[10px] border border-border bg-surface">
              <ul className="divide-y divide-border">
                {runningCommands.map(tool => (
                  <li
                    key={tool.id}
                    className="flex items-center gap-2 px-2.5 py-1.5 font-mono text-[12px]"
                  >
                    <IconTerminal2 size={13} className="shrink-0 text-subtle" stroke={1.8} />
                    <span className="min-w-0 flex-1 truncate text-foreground">{commandOf(tool)}</span>
                    <IconLoader2 size={12} className="shrink-0 animate-spin text-subtle" />
                    <button
                      type="button"
                      disabled={cancelling.includes(tool.id)}
                      title={t('assistant.page.commands.cancelTip')}
                      onClick={() => void cancelTool(tool.id)}
                      className="shrink-0 rounded px-1.5 py-0.5 font-mono text-[11px] text-subtle transition hover:bg-muted hover:text-danger disabled:cursor-progress disabled:opacity-60"
                    >
                      {cancelling.includes(tool.id)
                        ? t('assistant.page.commands.stopping')
                        : t('assistant.tool.action.stop')}
                    </button>
                  </li>
                ))}
              </ul>
              <div className="flex items-center gap-2 border-t border-border px-2.5 py-1.5 font-mono text-[12px] text-muted-fg">
                <IconListCheck size={13} className="shrink-0 text-subtle" stroke={1.8} />
                {t('assistant.page.commands.runningCount', { count: runningCommands.length })}
              </div>
            </div>
          ) : null}

          {activePlan.items.length > 0 && workbench.panel !== 'overview' ? (
            <div className="mx-auto mb-1.5 max-h-[38vh] w-full max-w-[820px] overflow-y-auto">
              <TaskPlanCard
                items={activePlan.items}
                title={activePlan.title}
                background={activePlan.background}
                prerequisites={activePlan.prerequisites}
                planKey={activePlan.planKey}
                settled={activePlan.settled}
              />
            </div>
          ) : null}

          <div
            className={
              (dragActive
                ? 'relative mx-auto w-full max-w-[820px] rounded-[18px] border border-primary bg-primary/5 ring-4 ring-primary/10'
                : 'relative mx-auto w-full max-w-[820px] rounded-[18px] border border-border bg-surface shadow-sm transition focus-within:border-primary/45 focus-within:ring-4 focus-within:ring-primary/10') +
              ' assistant-composer min-w-0'
            }
            onPaste={event => {
              const files = Array.from(event.clipboardData.files).filter(file => file.type.startsWith('image/'))
              if (files.length > 0) {
                event.preventDefault()
                void addImages(files)
              }
            }}
            onDragOver={event => {
              if (event.dataTransfer.types.includes('Files')) {
                event.preventDefault()
                setDragActive(true)
              }
            }}
            onDragLeave={() => setDragActive(false)}
            onDrop={event => {
              const files = Array.from(event.dataTransfer.files)
              if (files.length === 0) return
              event.preventDefault()
              setDragActive(false)
              void addImages(files)
            }}
          >
            {menuOpen ? (
              <ComposerMenu
                commands={localCommands()}
                skills={skillItems(skillsQuery.data?.skills ?? [])}
                agents={agentRoles}
                tools={tools}
                onPick={item => {
                  pickPaletteItem(item)
                  setMenuOpen(false)
                }}
                onPickAgent={name => {
                  setActiveAgent(name)
                  setMenuOpen(false)
                  toast.info(t('assistant.page.toast.agentSwitched', { name }))
                }}
                onOpenSlash={() => {
                  setMenuOpen(false)
                  setDraft('/')
                }}
                onClose={() => setMenuOpen(false)}
              />
            ) : null}
            {activeAgent ? (
              <div className="flex flex-wrap items-center gap-2 border-b border-border/60 px-3 py-2">
                <span className="flex items-center gap-1.5 rounded-[6px] border border-primary/40 bg-primary/10 px-2 py-0.5 font-mono text-[11.5px] text-primary">
                  <IconSparkles size={11} stroke={1.8} />
                  {activeAgent}
                  <button
                    type="button"
                    title={t('assistant.page.agent.exit')}
                    aria-label={t('assistant.page.agent.exit')}
                    onClick={() => setActiveAgent('')}
                    className="text-primary/70 transition hover:text-primary"
                  >
                    <IconX size={10} stroke={2.5} />
                  </button>
                </span>
                <span className="font-mono text-[11px] text-subtle">
                  {t('assistant.page.agent.hint')}
                </span>
              </div>
            ) : null}
            {attachments.length > 0 ? (
              <div className="flex flex-wrap items-center gap-2 border-b border-border/60 px-3 py-2">
                {attachments.map(item => (
                  <div key={item.id} className="group relative">
                    <img
                      src={item.dataUrl}
                      alt={item.name}
                      title={item.name}
                      className="h-14 w-14 rounded-[6px] border border-border object-cover"
                    />
                    <button
                      type="button"
                      title={t('assistant.page.attachment.remove', { name: item.name })}
                      onClick={() => setAttachments(previous => previous.filter(entry => entry.id !== item.id))}
                      className="absolute -right-1 -top-1 hidden h-4 w-4 items-center justify-center rounded-full bg-foreground text-background group-hover:flex max-sm:flex"
                    >
                      <IconX size={10} stroke={2.5} />
                    </button>
                  </div>
                ))}
                <span className="self-end pb-1 font-mono text-[11px] text-subtle">
                  {t('assistant.page.attachment.limit', { count: MAX_ATTACHMENTS })}
                </span>
              </div>
            ) : null}
            <div className="flex flex-col gap-1.5 px-3 pt-3 pb-2">
            <input
              ref={fileInputRef}
              type="file"
              accept="image/*"
              multiple
              className="hidden"
              onChange={event => {
                const files = Array.from(event.target.files ?? [])
                event.target.value = ''
                void addImages(files)
              }}
            />
            <textarea
              value={draft}
              rows={1}
              disabled={!configured}
              onChange={event => {
                historyIndexRef.current = -1
                historyStashRef.current = ''
                setAtIndex(0)
                setAtDismissed('')
                setDraft(event.target.value)
              }}
              onCompositionStart={() => {
                composingRef.current = true
              }}
              onCompositionEnd={() => {
                composingRef.current = false
                composingEndAtRef.current = Date.now()
              }}
              onKeyDown={event => {
                // 中文输入法回车只是确认候选词/上屏，不能当成发送：
                // 事件字段之外再看组合状态与刚结束的时间窗，覆盖 compositionend 先于 keydown 的输入法
                if (
                  event.nativeEvent.isComposing ||
                  event.keyCode === 229 ||
                  composingRef.current ||
                  Date.now() - composingEndAtRef.current < 80
                ) {
                  return
                }
                if (menuOpen && event.key === 'Escape') {
                  event.preventDefault()
                  setMenuOpen(false)
                  return
                }
                if (atItems.length > 0) {
                  if (event.key === 'ArrowDown') {
                    event.preventDefault()
                    setAtIndex(index => (index + 1) % atItems.length)
                    return
                  }
                  if (event.key === 'ArrowUp') {
                    event.preventDefault()
                    setAtIndex(index => (index - 1 + atItems.length) % atItems.length)
                    return
                  }
                  if (event.key === 'Enter' || event.key === 'Tab') {
                    event.preventDefault()
                    const item = atItems[atIndex] ?? atItems[0]
                    if (item) pickContext(item)
                    return
                  }
                  if (event.key === 'Escape') {
                    event.preventDefault()
                    setAtDismissed(draft)
                    return
                  }
                }
                if (paletteItems.length > 0) {
                  if (event.key === 'ArrowDown') {
                    event.preventDefault()
                    setPaletteIndex(index => (index + 1) % paletteItems.length)
                    return
                  }
                  if (event.key === 'ArrowUp') {
                    event.preventDefault()
                    setPaletteIndex(index => (index - 1 + paletteItems.length) % paletteItems.length)
                    return
                  }
                  if (event.key === 'Enter' || event.key === 'Tab') {
                    event.preventDefault()
                    const item = paletteItems[paletteIndex] ?? paletteItems[0]
                    if (item) pickPaletteItem(item)
                    return
                  }
                  if (event.key === 'Escape') {
                    event.preventDefault()
                    setDraft('')
                    return
                  }
                }
                // 生成中按 Esc 停止本轮（与 ChatGPT / LobeChat 习惯一致）；有弹层时先关弹层，这里不会误触
                if (event.key === 'Escape' && busy) {
                  event.preventDefault()
                  stop()
                  return
                }
                if (event.key === 'Enter' && !event.shiftKey) {
                  event.preventDefault()
                  void send(draft, attachments.map(item => item.dataUrl))
                  return
                }

                // ↑/↓ 召回历史：只在光标位于首行/末行时接管，多行编辑不受影响
                const history = historyRef.current
                if (history.length === 0 || event.shiftKey || event.altKey || event.metaKey || event.ctrlKey) {
                  return
                }
                const caret = event.currentTarget.selectionStart
                if (event.key === 'ArrowUp' && !draft.slice(0, caret).includes('\n')) {
                  event.preventDefault()
                  if (historyIndexRef.current < 0) {
                    historyStashRef.current = draft
                    historyIndexRef.current = history.length - 1
                  } else if (historyIndexRef.current > 0) {
                    historyIndexRef.current -= 1
                  }
                  setDraft(history[historyIndexRef.current] ?? '')
                  return
                }
                if (event.key === 'ArrowDown' && !draft.slice(caret).includes('\n')) {
                  if (historyIndexRef.current < 0) return
                  event.preventDefault()
                  historyIndexRef.current += 1
                  if (historyIndexRef.current >= history.length) {
                    historyIndexRef.current = -1
                    setDraft(historyStashRef.current)
                    historyStashRef.current = ''
                    return
                  }
                  setDraft(history[historyIndexRef.current] ?? '')
                }
              }}
              placeholder={
                configured
                  ? t('assistant.page.placeholder.ready')
                  : t('assistant.page.placeholder.unconfigured')
              }
              className="max-h-40 w-full resize-none bg-transparent font-mono text-[13px] leading-relaxed text-foreground outline-none [field-sizing:content] placeholder:text-subtle disabled:cursor-not-allowed"
            />
            <div className="flex items-center gap-1.5 max-md:gap-1">
              {/* 手机上这组胶囊可横向滑动：不换行，也不会把发送按钮挤走 */}
              <div className="composer-tools flex min-w-0 items-center gap-1.5 max-md:gap-1">
              <button
                type="button"
                title={t('assistant.page.composer.menuTip')}
                data-composer-trigger="menu"
                onClick={() => setMenuOpen(value => !value)}
                className="flex h-7 w-7 shrink-0 items-center justify-center rounded-full text-subtle transition hover:bg-surface hover:text-foreground"
              >
                <IconPlus size={15} stroke={2} />
              </button>
              <button
                type="button"
                title={t('assistant.page.composer.attachTip')}
                onClick={() => fileInputRef.current?.click()}
                className="flex h-7 w-7 shrink-0 items-center justify-center rounded-full text-subtle transition hover:bg-surface hover:text-foreground"
              >
                <IconPaperclip size={15} stroke={2} />
              </button>
              {attachments.length > 0 ? (
                <span className="ml-0.5 font-mono text-[11px] text-subtle">
                  {attachments.length}/{MAX_ATTACHMENTS}
                </span>
              ) : null}
              <AccessPill
                mode={approvalMode}
                pending={pendingApprovals}
                onSelect={mode => approvalModeMutation.mutate(mode)}
                onOpenSettings={() => setSettingsOpen(true)}
              />
              <AgentPill
                agents={agentRoles}
                activeAgent={activeAgent}
                onPick={name => {
                  setActiveAgent(name)
                  if (name) {
                    // 点名角色与团队模式互斥：角色会直接接管本轮，队长就不工作了
                    setActiveSkill(current => (current === 'team' ? '' : current))
                    toast.info(t('assistant.page.toast.agentSwitched', { name }))
                  }
                }}
              />
              <TeamPill
                active={activeSkill === 'team'}
                onClick={() => {
                  setActiveSkill(current => (current === 'team' ? '' : 'team'))
                  setActiveAgent('')
                }}
              />
              <ModelPill
                current={settingsQuery.data?.model || modelsQuery.data?.current || ''}
                models={modelsQuery.data?.models ?? []}
                loading={modelsQuery.isFetching}
                error={modelsQuery.data?.error}
                onPick={(model, channelId) => modelMutation.mutate({ model, channelId })}
                onOpenSettings={() => setSettingsOpen(true)}
              />
              </div>
              <span className="flex-1 max-md:hidden" />
              <TokenPill
                turns={tokenTurns}
                totals={tokenTotals}
                onOpenUsage={() => setUsageOpen(true)}
              />
              {busy ? (
                <>
                  <button
                    type="button"
                    onClick={stop}
                    disabled={stopping}
                    className={
                      stopping
                        ? 'flex h-9 w-9 shrink-0 items-center justify-center rounded-full border border-danger/40 bg-danger/10 text-danger'
                        : 'flex h-9 w-9 shrink-0 items-center justify-center rounded-full border border-border bg-surface text-foreground transition hover:border-danger/40 hover:bg-danger/10 hover:text-danger'
                    }
                    title={t('assistant.page.action.stopTurn')}
                  >
                    {stopping ? (
                      <IconLoader2 size={15} className="animate-spin" stroke={1.8} />
                    ) : (
                      <IconCircleStop size={15} stroke={1.8} />
                    )}
                  </button>
                  {draft.trim() ? (
                    <button
                      type="submit"
                      title={t('assistant.page.action.steer')}
                      aria-label={t('assistant.page.action.steer')}
                      className="flex h-9 w-9 shrink-0 items-center justify-center rounded-full bg-primary text-primary-fg transition hover:opacity-90"
                    >
                      <IconArrowUp size={16} stroke={2.4} />
                    </button>
                  ) : null}
                </>
              ) : (
                <button
                  type="submit"
                  disabled={!configured || booting || !draft.trim()}
                  title={t('assistant.page.action.sendTip')}
                  aria-label={t('assistant.page.action.send')}
                  className="flex h-9 w-9 shrink-0 items-center justify-center rounded-full bg-primary text-primary-fg transition hover:opacity-90 disabled:cursor-not-allowed disabled:bg-muted disabled:text-subtle"
                >
                  <IconArrowUp size={16} stroke={2.4} />
                </button>
              )}
            </div>
            </div>
          </div>
          <p className="mx-auto mt-2 flex w-full max-w-[820px] flex-wrap items-center justify-between gap-2 font-mono text-[11px] text-subtle">
            <span className="max-sm:hidden">{t('assistant.page.footer.shortcuts')}</span>
            <span className="max-sm:hidden">
              {t('assistant.page.footer.guard', { dir: statusQuery.data?.runs_dir || 'runs' })}
            </span>
          </p>
        </form>
        </div>

        {/* 工作台：右侧停靠面板，可停靠也可弹出为浮窗；没有选中面板时不占位 */}
        <Workbench
          state={workbench}
          panels={workbenchPanels}
          onPatch={patchWorkbench}
          onClose={closePanel}
        />
      </div>

      {/* 悬浮小宠物：任意位置可拖拽，按会话状态换表情与台词 */}
      <PetDock
        mood={petMood}
        workingTool={runningTools[0]?.name}
        lines={petLines}
        config={petConfig}
        onConfigChange={updatePetConfig}
        clock={statusQuery.data?.pet_clock}
        noticeText={petNotice?.text ?? petCue?.line}
        suppressed={Boolean(workbench.panel && workbench.mode === 'docked')}
        reserveRight={workbench.panel && workbench.mode === 'docked' ? workbench.width + 20 : 0}
      />
      <RageBurst active={explosionActive} />
      <ReminderBurst active={Boolean(petNotice?.burst) || confettiActive} />
      {petCue?.effect === 'alert' ? (
        <NoticeGlow key={`alert-${petCue.at}`} tone="alert" />
      ) : petCue?.effect === 'sparkle' ? (
        <NoticeGlow key={`sparkle-${petCue.at}`} tone="sparkle" />
      ) : petCue?.effect === 'shake' ? (
        <NoticeGlow key={`danger-${petCue.at}`} tone="danger" />
      ) : null}

      <AssistantSettingsDrawer
        open={settingsOpen}
        onClose={() => setSettingsOpen(false)}
        onSaved={status => {
          queryClient.setQueryData(['assistant-status'], status)
          void queryClient.invalidateQueries({ queryKey: ['assistant-settings'] })
        }}
      />

      <AssistantMemoryDrawer open={memoryOpen} onClose={() => setMemoryOpen(false)} />

      <AssistantStressWorkspaceDrawer
        open={workspaceOpen}
        onClose={() => setWorkspaceOpen(false)}
      />

      <AssistantAutomationsDrawer
        open={automationsOpen}
        onClose={() => setAutomationsOpen(false)}
        onOpenSession={id => {
          setAutomationsOpen(false)
          void openSession(id)
        }}
      />

      <AssistantUsageDrawer
        open={usageOpen}
        onClose={() => setUsageOpen(false)}
        onOpenSession={id => {
          void openSession(id)
        }}
      />
    </div>
  )
}

