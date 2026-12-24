import { useEffect, useMemo, useState } from 'react'
import {
  IconChevronDown,
  IconChevronUp,
  IconCircle,
  IconCircleCheckFilled,
  IconListCheck,
  IconLoader2,
} from '@tabler/icons-react'
import clsx from 'clsx'
import { useI18n } from '@/lib/i18n'
import type { TaskPlanItem } from './types'

/**
 * 任务清单卡片：显示 AI 通过 task_plan 提交的步骤与进度
 *
 * 后一次提交整表覆盖前一次，所以页面只渲染最新一份清单；全部完成时底部给「任务已完成！」
 */
export function TaskPlanCard({
  items,
  planKey = '',
  settled = false,
}: {
  items: TaskPlanItem[]
  /** 清单所属消息：换到新的一轮就重新弹开 */
  planKey?: string
  /** 本轮是否已结束：结束后即使没标完成也收起 */
  settled?: boolean
}) {
  const { t } = useI18n()
  const done = items.filter(item => item.status === 'done').length
  const allDone = items.length > 0 && done === items.length
  // 历史里已结束的清单直接收起，避免刷新后先展开再收起闪一下
  const [open, setOpen] = useState(!(settled || allDone))
  // 清单身份只看步骤文本：同一份清单里状态刷新不反复弹开
  const signature = useMemo(() => items.map(item => item.text).join('\n'), [items])

  // 每出现一份新清单（新的一轮，或步骤有变化）先弹出来一下
  useEffect(() => {
    setOpen(true)
  }, [planKey, signature])

  // 全部完成或本轮结束时收起；卡片仍留着，点一下就能展开回看
  useEffect(() => {
    if (allDone || settled) setOpen(false)
  }, [allDone, settled])

  return (
    <div className="overflow-hidden rounded-[10px] border border-border bg-surface">
      {open ? (
        <ul className="max-h-[280px] space-y-1.5 overflow-y-auto px-2.5 py-2">
          {items.map((item, index) => (
            <li key={`${index}-${item.text}`} className="flex items-start gap-2">
              <span className="mt-[1px] flex h-4 w-4 shrink-0 items-center justify-center">
                {item.status === 'done' ? (
                  <IconCircleCheckFilled size={15} className="text-success" />
                ) : item.status === 'doing' ? (
                  <IconLoader2 size={14} className="animate-spin text-primary" stroke={2.2} />
                ) : (
                  <IconCircle size={15} className="text-subtle/60" stroke={1.6} />
                )}
              </span>
              <span
                className={clsx(
                  'min-w-0 flex-1 text-[12.5px] leading-relaxed',
                  item.status === 'done'
                    ? 'text-subtle'
                    : item.status === 'doing'
                      ? 'text-foreground'
                      : 'text-muted-fg',
                )}
              >
                {item.text}
              </span>
            </li>
          ))}
        </ul>
      ) : null}

      <div
        role="button"
        tabIndex={0}
        onClick={() => setOpen(value => !value)}
        onKeyDown={event => {
          if (event.key === 'Enter' || event.key === ' ') {
            event.preventDefault()
            setOpen(value => !value)
          }
        }}
        title={open ? t('assistant.taskPlan.collapseTitle') : t('assistant.taskPlan.expandTitle')}
        className={clsx(
          'flex cursor-pointer items-center gap-2 px-2.5 py-1.5 text-[12px] transition hover:bg-muted/60',
          open && 'border-t border-border',
        )}
      >
        <IconListCheck size={13} className="shrink-0 text-subtle" stroke={1.8} />
        <span
          className={clsx(
            'min-w-0 flex-1 truncate',
            allDone ? 'text-success' : 'text-muted-fg',
          )}
        >
          {allDone
            ? t('assistant.taskPlan.allDone')
            : t('assistant.taskPlan.progress', { done, total: items.length })}
        </span>
        <span className="shrink-0 text-subtle">
          {open ? t('assistant.taskPlan.collapse') : t('assistant.taskPlan.expand')}
        </span>
        {open ? (
          <IconChevronDown size={13} className="shrink-0 text-subtle" />
        ) : (
          <IconChevronUp size={13} className="shrink-0 text-subtle" />
        )}
      </div>
    </div>
  )
}

/** 从 task_plan 的入参里取出步骤清单：参数不合法就返回空，交给调用方忽略 */
export function parseTaskPlan(args: string): TaskPlanItem[] {
  try {
    const parsed = JSON.parse(args) as { items?: unknown }
    if (!Array.isArray(parsed.items)) return []
    return parsed.items
      .map(item => {
        const record = item as { text?: unknown; status?: unknown }
        const text = typeof record.text === 'string' ? record.text.trim() : ''
        if (!text) return null
        const status =
          record.status === 'done' || record.status === 'doing' ? record.status : 'todo'
        return { text, status }
      })
      .filter((item): item is TaskPlanItem => item !== null)
  } catch {
    return []
  }
}
