/**
 * 可点选的 JSON 树（通用组件）
 *
 * 调试响应体、请求体、提取结果都能用它展示结构化内容；点任意节点就把它对应的
 * JSONPath 交给调用方 —— 断言里选路径、后置提取里选参数都走这一套，不用手写路径
 */
import { useState } from 'react'
import clsx from 'clsx'
import { useI18n } from '@/lib/i18n'

/** 简单标识符用点号访问，其余键用 ['key'] 形式，保证生成的路径能被 JSONPath 解析 */
function isPlainKey(key: string): boolean {
  return /^[A-Za-z_$][A-Za-z0-9_$]*$/.test(key)
}

/** 拼接子节点路径：数组用下标，对象按标识符规则选择点号或方括号 */
function joinPath(parent: string, key: string, isIndex: boolean): string {
  if (isIndex) return `${parent}[${key}]`
  return isPlainKey(key) ? `${parent}.${key}` : `${parent}['${key}']`
}

/** 标量值的着色：不同类型给不同颜色，一眼能分清字符串和数字 */
function scalarClass(value: unknown): string {
  if (value === null || value === undefined) return 'text-subtle'
  switch (typeof value) {
    case 'string':
      return 'text-success'
    case 'number':
      return 'text-warning'
    case 'boolean':
      return 'text-danger'
    default:
      return ''
  }
}

/** 标量值的展示文本：字符串带引号，避免和数字混淆 */
function scalarText(value: unknown): string {
  if (value === null) return 'null'
  if (value === undefined) return 'undefined'
  if (typeof value === 'string') return `"${value}"`
  return String(value)
}

export function JsonTree({
  text,
  value,
  onPick,
  picked,
  maxHeight = '320px',
  initialOpenDepth = 2,
}: {
  /** JSON 文本：与 value 二选一，传入时内部解析 */
  text?: string
  /** 已解析的数据：调用方手上就是对象时直接传，省一次解析 */
  value?: unknown
  /** 点击节点回调：拿到节点 JSONPath 与值 */
  onPick?: (path: string, value: unknown) => void
  /** 当前选中的路径，会高亮显示 */
  picked?: string
  maxHeight?: string
  /** 初始展开深度：响应体很大时只展开前几层 */
  initialOpenDepth?: number
}) {
  const { t } = useI18n()
  let data: unknown = value
  if (text !== undefined) {
    try {
      data = JSON.parse(text)
    } catch (error) {
      return (
        <p className="rounded-[8px] border border-border px-3 py-2 text-xs text-warning">
          {t('components.jsonTree.invalidJson', {
            error: error instanceof Error ? error.message : String(error),
          })}
        </p>
      )
    }
  }

  return (
    <div
      className="overflow-auto rounded-[8px] border border-border bg-background px-2 py-1.5 font-mono text-[11px] leading-5"
      style={{ maxHeight }}
    >
      <TreeNode
        label=""
        value={data}
        path="$"
        depth={0}
        openDepth={initialOpenDepth}
        onPick={onPick}
        picked={picked}
      />
    </div>
  )
}

/** 递归渲染单个节点：容器可折叠，标量直接展示 */
function TreeNode({
  label,
  value,
  path,
  depth,
  openDepth,
  onPick,
  picked,
}: {
  label: string
  value: unknown
  path: string
  depth: number
  openDepth: number
  onPick?: (path: string, value: unknown) => void
  picked?: string
}) {
  const { t } = useI18n()
  const isContainer = value !== null && typeof value === 'object'
  const [open, setOpen] = useState(depth < openDepth)
  const entries: Array<[string, unknown]> = !isContainer
    ? []
    : Array.isArray(value)
      ? value.map((item, index) => [String(index), item])
      : Object.entries(value as Record<string, unknown>)
  const selected = picked === path

  const handlePick = () => {
    if (onPick) onPick(path, value)
  }

  return (
    <div>
      <div
        role={onPick ? 'button' : undefined}
        tabIndex={onPick ? 0 : undefined}
        onClick={handlePick}
        onKeyDown={event => {
          if (event.key === 'Enter' || event.key === ' ') handlePick()
        }}
        className={clsx(
          'flex items-start gap-1 rounded-[4px] px-1',
          onPick && 'cursor-pointer hover:bg-muted',
          selected && 'bg-primary-soft',
        )}
        style={{ paddingLeft: `${depth * 12}px` }}
        title={onPick ? t('components.jsonTree.pickPath', { path }) : undefined}
      >
        {isContainer ? (
          <button
            type="button"
            className="mt-[1px] shrink-0 text-subtle"
            title={open ? t('components.common.collapse') : t('components.common.expand')}
            onClick={event => {
              // 折叠只是看结构，不应该顺手把节点选中
              event.stopPropagation()
              setOpen(current => !current)
            }}
          >
            {open ? '▾' : '▸'}
          </button>
        ) : (
          <span className="w-[11px] shrink-0" />
        )}
        {label ? <span className="shrink-0 text-muted-fg">{label}:</span> : null}
        {isContainer ? (
          <span className="text-subtle">
            {Array.isArray(value) ? `[${entries.length}]` : `{${entries.length}}`}
          </span>
        ) : (
          <span className={clsx('break-all', scalarClass(value))}>{scalarText(value)}</span>
        )}
      </div>
      {isContainer && open
        ? entries.map(([key, item]) => (
            <TreeNode
              key={key}
              label={key}
              value={item}
              path={joinPath(path, key, Array.isArray(value))}
              depth={depth + 1}
              openDepth={openDepth}
              onPick={onPick}
              picked={picked}
            />
          ))
        : null}
    </div>
  )
}
