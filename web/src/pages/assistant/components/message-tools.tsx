import { ToolCard } from '../tool-card'
import { parseTaskPlan } from '../task-plan'
import type { TaskPlanData, ToolRun } from '../types'
export function MessageTools({
  tools,
  onUseConfig,
  onCancel,
}: {
  tools: ToolRun[]
  onUseConfig: (yaml: string) => void
  onCancel: (id: string) => void
}) {
  const others = tools.filter(tool => tool.name !== TASK_PLAN_TOOL)

  return (
    <div className="flex flex-col gap-1.5">
      {others.map(tool => (
        <ToolCard key={tool.id} tool={tool} onUseConfig={onUseConfig} onCancel={onCancel} />
      ))}
    </div>
  )
}

/** 取最近一次 task_plan 提交的计划：后一次整表覆盖前一次 */
export function latestPlan(tools: ToolRun[]): TaskPlanData | null {
  for (let index = tools.length - 1; index >= 0; index -= 1) {
    const tool = tools[index]
    if (tool.name !== TASK_PLAN_TOOL) continue
    const plan = parseTaskPlan(tool.args)
    if (plan.items.length > 0) return plan
  }
  return null
}

/** 命令面板里显示命令原文，取不到就退回工具名 + 参数摘要 */
export function commandOf(tool: ToolRun): string {
  try {
    const parsed = JSON.parse(tool.args) as { command?: unknown }
    if (typeof parsed.command === 'string' && parsed.command.trim()) {
      return parsed.command.trim()
    }
  } catch {
    // 参数不是合法 JSON 时按原文展示
  }
  return `${tool.name} ${tool.args.replace(/\s+/g, ' ').trim()}`.trim()
}

/** 任务清单工具名：前端据此把它从普通工具卡片里摘出来单独渲染 */
export const TASK_PLAN_TOOL = 'task_plan'
/** 会跑命令的工具：只有它们参与「N 个命令正在后台运行」面板 */
export const COMMAND_TOOLS = new Set(['shell_run', 'stress_run'])

