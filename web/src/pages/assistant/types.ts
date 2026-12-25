import type { AssistantContextInfo, AssistantGoal, AssistantHeal, AssistantUsage } from '@/lib/api'

/** 工具调用状态：运行中 / 成功 / 工具自身报错 */
export type ToolStatus = 'running' | 'ok' | 'error'

/** 子 agent 时间线里的一步：一次模型决策或一次工具调用 */
export interface AgentStep {
  /** 服务端事件序号，列表 key */
  seq: number
  kind: 'model' | 'tool'
  /** 工具名；模型决策步为「第 N 步决策」 */
  label: string
  /** 参数摘要，服务端压缩过 */
  detail?: string
  status: ToolStatus
  elapsed?: number
  error?: string
}

/** 一次子 agent 派发：角色、过程时间线与结论 */
export interface AgentTrace {
  id: string
  role: string
  /** 派给它的任务描述 */
  task?: string
  state: 'running' | 'done' | 'error'
  steps: AgentStep[]
  answer?: string
  error?: string
  /** 模型步数与工具调用数（结束事件才有） */
  stepCount?: number
  toolCalls?: number
  elapsed?: number
}

/** 一次工具调用的完整记录 */
export interface ToolRun {
  id: string
  name: string
  args: string
  status: ToolStatus
  content?: string
  truncated?: boolean
  elapsed?: number
  /** name=task 时携带子 agent 过程；普通工具没有这个字段 */
  agent?: AgentTrace
}

/** 任务清单里的一步：todo 未开始 / doing 进行中 / done 已完成 */
export type TaskPlanStatus = 'todo' | 'doing' | 'done'

/** task_plan 工具提交的步骤清单（整表替换，后一次覆盖前一次） */
export interface TaskPlanItem {
  text: string
  status: TaskPlanStatus
}

/** Agent 任务计划：背景 → 前置条件 → 编号步骤 */
export interface TaskPlanData {
  title?: string
  background?: string
  prerequisites: string[]
  items: TaskPlanItem[]
}

/** 会话里的一条消息；assistant 消息会带上它这轮的工具卡片 */
export interface ChatMessage {
  id: string
  role: 'user' | 'assistant'
  text: string
  /** 用户上传的图片（data URL），刷新后从会话记录里还原 */
  images?: string[]
  /** 思考过程（reasoning_content 增量）；推理类模型会先吐这一段再给正文 */
  reasoning?: string
  tools: ToolRun[]
  state: 'streaming' | 'done' | 'error'
  error?: string
  /** 本轮开始时间（毫秒），流结束后据此算「任务耗时」 */
  startedAt?: number
  /** 本轮总耗时（毫秒），done / error 时写入 */
  elapsedMs?: number
  steps?: number
  toolCalls?: number
  usage?: AssistantUsage
  /** 内置直出回答：没有调用模型，token 消耗应显示为 0 而不是空白 */
  direct?: boolean
  /** 中途插话：本轮跑到一半补的要求，标记出来便于回看 */
  steering?: boolean
  /** 目标闸门判定：本轮压测是否达成验收标准 */
  goal?: AssistantGoal
  /** 上下文分层状态：历史被压缩时的索引与摘要 */
  context?: AssistantContextInfo
  /** 试跑失败自愈：诊断、补丁与确认状态 */
  heal?: AssistantHeal
  /** 分支组 ID：同一轮提问多次重试或编辑重发时共用，用于保留并切换历史变体 */
  branchGroup?: string
  /** 该消息所属变体在分支组里的下标（从 0 开始） */
  branchVariant?: number
}

/** 一轮问答的一个分支变体：编辑重发会换提问，重试沿用原提问 */
export interface MessageBranchVariant {
  question: ChatMessage
  answer: ChatMessage
}

/** 同一轮提问的多个回答分支：LobeChat 风格保留旧分支，可左右切换 */
export interface MessageBranchGroup {
  id: string
  variants: MessageBranchVariant[]
  active: number
}
