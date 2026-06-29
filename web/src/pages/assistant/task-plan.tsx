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
import type { TaskPlanData, TaskPlanItem } from './types'

/**
 * 任务清单卡片：显示 AI 通过 task_plan 提交的步骤与进度
 *
 * 后一次提交整表覆盖前一次，所以页面只渲染最新一份清单；全部完成时底部给「任务已完成！」
 */
export function TaskPlanCard({
  items,
  title,
  background,
  prerequisites = [],
  planKey = '',
  settled = false,
}: {
  items: TaskPlanItem[]
  title?: string
  background?: string
  prerequisites?: string[]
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
  const signature = useMemo(
    () => [title ?? '', background ?? '', prerequisites.join('|'), ...items.map(item => item.text)].join('\n'),
    [items, title, background, prerequisites],
  )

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
        <div className="max-h-[320px] space-y-2 overflow-y-auto px-2.5 py-2">
          {background ? (
            <div className="rounded-[8px] bg-muted/60 px-2 py-1.5">
              <div className="mb-0.5 text-[10.5px] font-medium text-subtle">{t('assistant.taskPlan.background')}</div>
              <p className="whitespace-pre-wrap break-words text-[12px] leading-relaxed text-muted-fg">{background}</p>
            </div>
          ) : null}
          {prerequisites.length > 0 ? (
            <div>
              <div className="mb-1 text-[10.5px] font-medium text-subtle">{t('assistant.taskPlan.prerequisites')}</div>
              <ul className="space-y-1">
                {prerequisites.map((item, index) => (
                  <li key={`${index}-${item}`} className="flex items-start gap-1.5 text-[12px] leading-relaxed text-muted-fg">
                    <span className="mt-[7px] h-1 w-1 shrink-0 rounded-full bg-primary/70" />
                    <span className="min-w-0 flex-1">{item}</span>
                  </li>
                ))}
              </ul>
            </div>
          ) : null}
          <ul className="space-y-1.5">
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
              <span className="mt-[1px] w-4 shrink-0 text-right font-mono text-[11px] text-subtle">
                {index + 1}.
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
        </div>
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
          {title || (allDone
            ? t('assistant.taskPlan.allDone')
            : t('assistant.taskPlan.progress', { done, total: items.length }))}
        </span>
        <span className="shrink-0 font-mono text-[11px] text-subtle">
          {done}/{items.length}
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

/** 从 task_plan 的入参里取出计划（背景/前置/步骤）：参数不合法返回空计划 */
export function parseTaskPlan(args: string): TaskPlanData {
  const empty: TaskPlanData = { prerequisites: [], items: [] }
  try {
    const parsed = JSON.parse(args) as {
      title?: unknown
      background?: unknown
      prerequisites?: unknown
      items?: unknown
    }
    if (!Array.isArray(parsed.items)) return empty
    const items = parsed.items
      .map(item => {
        const record = item as { text?: unknown; status?: unknown }
        const raw = typeof record.text === 'string' ? record.text.trim() : ''
        // 界面统一自动编号：去掉模型可能自带的「第 N 步」或「1.」前缀，避免显示成「1第1步」
        const text = raw
          .replace(/^第\s*\d+\s*步[\s：:、.\-]*/, '')
          .replace(/^\d+[.、)]\s+/, '')
          .trim() || raw
        if (!text) return null
        const status =
          record.status === 'done' || record.status === 'doing' ? record.status : 'todo'
        return { text, status }
      })
      .filter((item): item is TaskPlanItem => item !== null)
    const title = typeof parsed.title === 'string' ? parsed.title.trim() : ''
    const background = typeof parsed.background === 'string' ? parsed.background.trim() : ''
    const prerequisites = Array.isArray(parsed.prerequisites)
      ? parsed.prerequisites
          .map(item => (typeof item === 'string' ? item.trim() : ''))
          .filter(Boolean)
      : []
    return {
      title: title || undefined,
      background: background || undefined,
      prerequisites,
      items,
    }
  } catch {
    return empty
  }
}
