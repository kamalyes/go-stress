import type { AssistantEvent } from '@/lib/api'
import { translate } from '@/lib/i18n'
import type { AgentStep, AgentTrace, ChatMessage, ToolRun, ToolStatus } from './types'

/**
 * 把单个 SSE 事件合并进当前 assistant 消息
 *
 * 纯函数：流式文本、工具开始/结束、子 agent 过程、最终答案都走这里，页面只负责按 id 替换
 */
export function applyEvent(message: ChatMessage, event: AssistantEvent): ChatMessage {
  switch (event.type) {
    case 'text':
      return { ...message, text: message.text + (event.delta ?? '') }

    // 推理类模型先流式吐思考过程，再流式吐正文；两段都实时渲染才不会有「长时间空白后整段出现」的观感
    case 'reasoning':
      return { ...message, reasoning: (message.reasoning ?? '') + (event.delta ?? '') }

    case 'tool_start': {
      const id = event.id || event.name || `tool-${message.tools.length}`
      return {
        ...message,
        tools: [
          ...message.tools,
          { id, name: event.name || 'tool', args: event.arguments || '{}', status: 'running' },
        ],
      }
    }

    case 'tool_end':
      return { ...message, tools: mergeToolResult(message.tools, event) }

    // 子 agent：先挂一张卡片，后续步骤按 agent_id 往里追加
    case 'agent_start':
      return { ...message, tools: startAgent(message.tools, event) }

    case 'agent_step':
      return { ...message, tools: upsertAgentStep(message.tools, event) }

    case 'agent_end':
      return { ...message, tools: finishAgent(message.tools, event) }

    // 目标闸门：压测工具返回后下发判定，直接挂到本轮消息上
    case 'goal':
      return event.goal ? { ...message, goal: event.goal } : message

    // 上下文分层：历史被压缩时下发，展示压缩状态与摘要
    case 'context':
      return event.context ? { ...message, context: event.context } : message

    // 试跑失败自愈：诊断与补丁挂到本轮消息，展示自愈卡片与阶段状态
    case 'heal':
      return event.heal ? { ...message, heal: event.heal } : message

    case 'done':
      return {
        ...message,
        state: 'done',
        // 结束事件到达时就把耗时定下来：此时页面已经拿到 done，后续兜底逻辑不会再触发
        elapsedMs:
          message.elapsedMs ??
          (message.startedAt ? Date.now() - message.startedAt : undefined),
        text: message.text || event.answer || '',
        steps: event.steps,
        toolCalls: event.tool_calls,
        usage: event.usage,
        direct: event.direct || message.direct,
      }

    case 'error':
      return { ...message, state: 'error', error: event.message || translate('assistant.event.sessionFailed') }

    // 用户主动停止：按正常结束收尾，保留已经看到的内容
    case 'stopped':
      return {
        ...message,
        state: 'done',
        error: undefined,
        elapsedMs:
          message.elapsedMs ??
          (message.startedAt ? Date.now() - message.startedAt : undefined),
      }

    default:
      return message
  }
}

/** 子 agent 开跑：模型派的 task 已有 tool_start 卡片，这里补上过程；显式派发则新建卡片 */
function startAgent(tools: ToolRun[], event: AssistantEvent): ToolRun[] {
  const id = event.agent_id || `agent-${tools.length}`
  const role = event.role || 'agent'
  const matched = tools.some(tool => tool.id === id)
  if (matched) {
    return tools.map(tool => {
      if (tool.id !== id) return tool
      const agent: AgentTrace = tool.agent
        ? { ...tool.agent, role, task: tool.agent.task ?? event.detail, state: 'running' }
        : { id, role, task: event.detail, state: 'running', steps: [] }
      return { ...tool, status: 'running', agent }
    })
  }
  return [
    ...tools,
    {
      id,
      name: 'task',
      args: JSON.stringify({ role, task: event.detail ?? '' }),
      status: 'running',
      agent: { id, role, task: event.detail, state: 'running', steps: [] },
    },
  ]
}

/** 子 agent 的一步：start 事件带参数摘要，end 事件带耗时与状态，按 seq 合并成同一条 */
function upsertAgentStep(tools: ToolRun[], event: AssistantEvent): ToolRun[] {
  const id = event.agent_id || ''
  const seq = event.seq ?? -1
  // 模型决策步只发一次「结束」事件、不带 ok，不能当成还在跑
  const finished = event.status === 'end'
  const status: ToolStatus =
    event.ok === undefined ? (finished ? 'ok' : 'running') : event.ok ? 'ok' : 'error'
  const step: AgentStep = {
    seq,
    kind: event.kind === 'model' ? 'model' : 'tool',
    label:
      event.name ||
      (event.kind === 'model'
        ? translate('assistant.event.modelStep', { step: event.step ?? 0 })
        : translate('assistant.event.toolCall')),
    detail: event.detail,
    status,
    elapsed: event.elapsed_ms,
    error: event.ok === false ? event.message : undefined,
  }

  return tools.map(tool => {
    if (tool.id !== id || !tool.agent) return tool
    const steps = tool.agent.steps
    const index = steps.findIndex(item => item.seq === seq)
    const nextSteps =
      index >= 0
        ? steps.map((item, position) =>
            position === index
              ? {
                  ...item,
                  ...step,
                  detail: step.detail ?? item.detail,
                  label: step.label || item.label,
                }
              : item,
          )
        : [...steps, step]
    return { ...tool, agent: { ...tool.agent, steps: nextSteps } }
  })
}

/** 子 agent 收尾：结论回填到卡片，失败时保留原因 */
function finishAgent(tools: ToolRun[], event: AssistantEvent): ToolRun[] {
  const id = event.agent_id || ''
  return tools.map(tool => {
    if (tool.id !== id || !tool.agent) return tool
    const failed = event.ok === false
    return {
      ...tool,
      status: failed ? ('error' as const) : ('ok' as const),
      elapsed: event.elapsed_ms,
      content: event.answer || event.message,
      agent: {
        ...tool.agent,
        state: failed ? ('error' as const) : ('done' as const),
        answer: event.answer,
        error: failed ? event.message || translate('assistant.event.agentFailed') : undefined,
        stepCount: event.steps,
        toolCalls: event.tool_calls,
        elapsed: event.elapsed_ms,
      },
    }
  })
}

function mergeToolResult(tools: ToolRun[], event: AssistantEvent): ToolRun[] {
  const id = event.id || ''
  const status: ToolStatus = event.ok === false ? 'error' : 'ok'
  let matched = false

  const next = tools.map(tool => {
    if (tool.id !== id) return tool
    matched = true
    return {
      ...tool,
      status,
      content: event.content,
      truncated: event.truncated,
      elapsed: event.elapsed_ms,
    }
  })

  // 少数服务不下发调用 ID，tool_end 可能对不上 tool_start，这里补一条避免结果丢失
  if (!matched) {
    next.push({
      id,
      name: event.name || 'tool',
      args: '{}',
      status,
      content: event.content,
      truncated: event.truncated,
      elapsed: event.elapsed_ms,
    })
  }
  return next
}
