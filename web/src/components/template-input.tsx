import { useCallback, useEffect, useMemo, useRef, useState, type ChangeEvent, type KeyboardEvent } from 'react'
import clsx from 'clsx'
import {
  templateFunctions,
  useFunctionCatalog,
  type TemplateFunction,
} from '@/lib/template-functions'

/**
 * 模板输入框：输入 {{ 时按关键字补全
 *
 * 压测配置里到处都是模板（URL、请求头、请求体、处理器语句），而用法只有两类：
 * 函数 {{randomInt 1 100}} 与变量 {{.token}}把它们做进输入框的补全列表，
 * 使用者不需要背函数名，也不用翻文档确认花括号里该不该带点
 */

interface Suggestion {
  id: string
  kind: 'variable' | 'function'
  /** 花括号内的插入内容，如 `randomInt 1 100` 或 `.token` */
  insert: string
  /** 列表里显示的主文本 */
  label: string
  /** 右侧说明 */
  detail: string
  group: string
}

interface TriggerState {
  anchor: number
  query: string
}

interface PopupPosition {
  left: number
  top: number
  width: number
}

const TRIGGER_PATTERN = /\{\{([.a-zA-Z0-9_]*)$/
const MAX_SUGGESTIONS = 40

/** 识别光标前是否处于 {{ 之后 */
function detectTrigger(text: string, caret: number): TriggerState | null {
  const before = text.slice(0, caret)
  const matched = TRIGGER_PATTERN.exec(before)
  if (!matched) return null
  return { anchor: caret - matched[0].length, query: matched[1] }
}

/** 组装候选：变量优先，其次函数 */
function buildSuggestions(
  query: string,
  variables: string[],
  functions: TemplateFunction[],
): Suggestion[] {
  const key = query.toLowerCase()
  const onlyVariables = key.startsWith('.')
  const variablePart: Suggestion[] = []
  const functionPart: Suggestion[] = []

  for (const name of variables) {
    const label = `.${name}`
    if (key && !label.toLowerCase().includes(key) && !name.toLowerCase().includes(key)) continue
    variablePart.push({
      id: `var:${name}`,
      kind: 'variable',
      insert: label,
      label,
      detail: '变量：静态变量 / 提取器 / 处理器输出',
      group: '变量',
    })
  }

  if (!onlyVariables) {
    for (const item of functions) {
      if (key && !item.name.toLowerCase().includes(key) && !item.summary.includes(query)) continue
      functionPart.push({
        id: `fn:${item.name}`,
        kind: 'function',
        insert: item.snippet,
        label: item.name,
        detail: item.summary,
        group: item.group,
      })
    }
  }

  return [...variablePart, ...functionPart].slice(0, MAX_SUGGESTIONS)
}

interface TemplateFieldProps {
  value: string
  onChange: (value: string) => void
  placeholder?: string
  variables?: string[]
  multiline?: boolean
  rows?: number
  mono?: boolean
  label?: string
  /** 输入框样式覆盖：嵌进键值表格等紧凑容器时使用 */
  className?: string
}

function TemplateField({
  value,
  onChange,
  placeholder,
  variables = [],
  multiline = false,
  rows = 4,
  mono = false,
  label,
  className,
}: TemplateFieldProps) {
  const inputRef = useRef<HTMLInputElement | null>(null)
  const textareaRef = useRef<HTMLTextAreaElement | null>(null)
  const listRef = useRef<HTMLDivElement | null>(null)

  const [trigger, setTrigger] = useState<TriggerState | null>(null)
  const [active, setActive] = useState(0)
  const [position, setPosition] = useState<PopupPosition | null>(null)
  const caretRef = useRef(0)

  // 函数目录由后端下发：首次挂载时拉一次，之后的补全走模块级缓存
  const catalog = useFunctionCatalog()
  const functions = useMemo(() => templateFunctions(catalog), [catalog])

  const suggestions = useMemo(
    () => (trigger ? buildSuggestions(trigger.query, variables, functions) : []),
    [trigger, variables, functions],
  )
  const open = trigger !== null && suggestions.length > 0

  const element = () => textareaRef.current ?? inputRef.current

  /** 按当前输入框位置摆放浮层：固定定位可以逃出面板的 overflow 裁剪 */
  const updatePosition = useCallback(() => {
    const el = element()
    if (!el) return
    const rect = el.getBoundingClientRect()
    const width = Math.max(rect.width, 320)
    const estimated = 268
    const below = rect.bottom + 6
    const top = below + estimated > window.innerHeight ? Math.max(8, rect.top - estimated - 6) : below
    setPosition({ left: Math.min(rect.left, Math.max(8, window.innerWidth - width - 8)), top, width })
  }, [])

  const close = useCallback(() => {
    setTrigger(null)
    setPosition(null)
  }, [])

  useEffect(() => {
    setActive(0)
  }, [trigger?.query])

  /** 高亮项跟随滚动 */
  useEffect(() => {
    if (!open || !listRef.current) return
    const node = listRef.current.querySelector<HTMLElement>(`[data-index="${active}"]`)
    node?.scrollIntoView({ block: 'nearest' })
  }, [active, open])

  /** 点击浮层外部关闭 */
  useEffect(() => {
    if (!open) return
    const onPointerDown = (event: MouseEvent) => {
      const el = element()
      if (el && event.target instanceof Node && el.contains(event.target)) return
      if (listRef.current && event.target instanceof Node && listRef.current.contains(event.target)) return
      close()
    }
    document.addEventListener('mousedown', onPointerDown)
    return () => document.removeEventListener('mousedown', onPointerDown)
  }, [open, close])

  const handleChange = (next: string, caret: number) => {
    onChange(next)
    caretRef.current = caret
    const found = detectTrigger(next, caret)
    setTrigger(found)
    if (found) {
      updatePosition()
    } else {
      setPosition(null)
    }
  }

  const insertSuggestion = (suggestion: Suggestion) => {
    if (!trigger) return
    const text = `{{${suggestion.insert}}}`
    const caret = caretRef.current
    const next = value.slice(0, trigger.anchor) + text + value.slice(caret)
    onChange(next)
    close()

    const el = element()
    const cursor = trigger.anchor + text.length
    requestAnimationFrame(() => {
      el?.focus()
      el?.setSelectionRange(cursor, cursor)
    })
  }

  const handleKeyDown = (event: KeyboardEvent<HTMLInputElement | HTMLTextAreaElement>) => {
    if (!open) return
    if (event.key === 'ArrowDown') {
      event.preventDefault()
      setActive(index => (index + 1) % suggestions.length)
      return
    }
    if (event.key === 'ArrowUp') {
      event.preventDefault()
      setActive(index => (index - 1 + suggestions.length) % suggestions.length)
      return
    }
    if (event.key === 'Enter' || event.key === 'Tab') {
      event.preventDefault()
      insertSuggestion(suggestions[active])
      return
    }
    if (event.key === 'Escape') {
      event.preventDefault()
      close()
    }
  }

  const commonProps = {
    className: className ?? clsx(multiline ? 'textarea' : 'input', mono && 'mono'),
    placeholder,
    value,
    spellCheck: false,
    onChange: (event: ChangeEvent<HTMLInputElement | HTMLTextAreaElement>) =>
      handleChange(event.target.value, event.target.selectionStart ?? event.target.value.length),
    onKeyDown: handleKeyDown,
    'aria-label': label,
    'aria-autocomplete': 'list' as const,
    'aria-expanded': open,
  }

  return (
    <div className="template-field">
      {multiline ? (
        <textarea {...commonProps} ref={textareaRef} rows={rows} />
      ) : (
        <input {...commonProps} ref={inputRef} type="text" />
      )}

      {open && position ? (
        <div
          className="template-pop"
          ref={listRef}
          style={{ left: position.left, top: position.top, width: position.width }}
          role="listbox"
        >
          <div className="template-pop-head">
            <span>函数与变量</span>
            <span className="template-pop-keys">↑↓ 选择 · Enter 插入 · Esc 关闭</span>
          </div>
          {suggestions.map((suggestion, index) => (
            <button
              type="button"
              key={suggestion.id}
              data-index={index}
              className={clsx('template-option', index === active && 'is-active')}
              onMouseDown={event => event.preventDefault()}
              onMouseEnter={() => setActive(index)}
              onClick={() => insertSuggestion(suggestion)}
            >
              <code>{`{{${suggestion.insert}}}`}</code>
              <span className="template-option-detail">{suggestion.detail}</span>
              <span className="template-option-group">{suggestion.group}</span>
            </button>
          ))}
        </div>
      ) : null}
    </div>
  )
}

export function TemplateInput(props: Omit<TemplateFieldProps, 'multiline' | 'rows'>) {
  return <TemplateField {...props} />
}

export function TemplateTextarea({
  rows = 4,
  ...props
}: Omit<TemplateFieldProps, 'multiline'>) {
  return <TemplateField {...props} multiline rows={rows} />
}
