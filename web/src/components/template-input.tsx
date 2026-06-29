import { useCallback, useEffect, useMemo, useRef, useState, type ChangeEvent, type KeyboardEvent } from 'react'
import clsx from 'clsx'
import {
  customFunctionSnippet,
  functionTemplate,
  templateFunctions,
  useFunctionCatalog,
  type CustomFunctionDoc,
  type TemplateFunction,
} from '@/lib/template-functions'
import { useI18n } from '@/lib/i18n'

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
  /** brace：刚输入 {{；bare：直接输入函数名/变量名的联想词 */
  kind: 'brace' | 'bare'
}

interface PopupPosition {
  left: number
  top: number
  width: number
}

const BRACE_PATTERN = /\{\{([.a-zA-Z0-9_]*)$/
/** 联想词：光标前是一个完整标识符（前面是行首、空白或常见分隔符） */
const BARE_PATTERN = /(^|[\s"'`:=,/{\[(])([.a-zA-Z_][a-zA-Z0-9_.]*)$/
const MAX_SUGGESTIONS = 40

type TemplateInserter = (text: string) => boolean

/** 最近聚焦的模板输入框：函数助手通过它把片段直接插入光标处 */
let activeInserter: TemplateInserter | null = null

export function insertIntoTemplateInput(text: string): boolean {
  return activeInserter ? activeInserter(text) : false
}

/** 快捷函数条：常用函数一键插入，不用记写法 */
const QUICK_FUNCTION_LABELS: Record<string, string> = {
  randomInt: 'components.templateInput.quick.randomInt',
  randomUUID: 'components.templateInput.quick.randomUUID',
  timestamp: 'components.templateInput.quick.timestamp',
  randomPhone: 'components.templateInput.quick.randomPhone',
  env: 'components.templateInput.quick.env',
}
const QUICK_FUNCTION_NAMES = Object.keys(QUICK_FUNCTION_LABELS)

/** 识别光标前是否处于 {{ 之后，或正在输入函数名 / 变量名（联想词） */
function detectTrigger(text: string, caret: number): TriggerState | null {
  const before = text.slice(0, caret)
  const brace = BRACE_PATTERN.exec(before)
  if (brace) {
    return { anchor: caret - brace[0].length, query: brace[1], kind: 'brace' }
  }
  const bare = BARE_PATTERN.exec(before)
  if (bare && bare[2].length >= 2) {
    return { anchor: caret - bare[2].length, query: bare[2], kind: 'bare' }
  }
  return null
}

/** 组装候选：变量优先，其次函数；联想词只按前缀匹配，避免普通英文单词误弹 */
function buildSuggestions(
  query: string,
  variables: string[],
  functions: TemplateFunction[],
  kind: TriggerState['kind'],
  customFunctions: CustomFunctionDoc[] = [],
  t: (key: string, vars?: Record<string, string | number>) => string = key => key,
): Suggestion[] {
  const key = query.toLowerCase()
  const onlyVariables = key.startsWith('.')
  const variablePrefix = key.replace(/^\./, '')
  const variablePart: Suggestion[] = []
  const functionPart: Suggestion[] = []

  for (const name of variables) {
    const label = `.${name}`
    const matched =
      kind === 'bare'
        ? name.toLowerCase().startsWith(variablePrefix)
        : !key || label.toLowerCase().includes(key) || name.toLowerCase().includes(key)
    if (!matched) continue
    variablePart.push({
      id: `var:${name}`,
      kind: 'variable',
      insert: label,
      label,
      detail: t('components.templateInput.varDetail'),
      group: t('components.templateInput.group.variables'),
    })
  }

  const customPart: Suggestion[] = []
  if (!onlyVariables) {
    for (const item of customFunctions) {
      const summary = item.description || t('components.templateInput.customFunction')
      const matched =
        kind === 'bare'
          ? item.name.toLowerCase().startsWith(key)
          : !key || item.name.toLowerCase().includes(key) || summary.includes(query)
      if (!matched) continue
      customPart.push({
        id: `custom:${item.name}`,
        kind: 'function',
        insert: customFunctionSnippet(item),
        label: item.name,
        detail: summary,
        group: t('components.templateInput.group.customFunctions'),
      })
    }
    for (const item of functions) {
      const matched =
        kind === 'bare'
          ? item.name.toLowerCase().startsWith(key)
          : !key || item.name.toLowerCase().includes(key) || item.summary.includes(query)
      if (!matched) continue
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

  return [...variablePart, ...customPart, ...functionPart].slice(0, MAX_SUGGESTIONS)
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
  /** 在输入框下方显示常用函数快捷条（点击即插入） */
  quickInsert?: boolean
  autoFocus?: boolean
  /** 配置里自定义的函数：参与联想词与快捷条 */
  customFunctions?: CustomFunctionDoc[]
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
  quickInsert = false,
  autoFocus = false,
  customFunctions = [],
}: TemplateFieldProps) {
  const { t } = useI18n()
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
    () =>
      trigger
        ? buildSuggestions(trigger.query, variables, functions, trigger.kind, customFunctions, t)
        : [],
    [trigger, variables, functions, customFunctions, t],
  )
  const open = trigger !== null && suggestions.length > 0

  const quickFunctions = useMemo(() => {
    if (!quickInsert) return []
    const byName = new Map(functions.map(item => [item.name, item]))
    return QUICK_FUNCTION_NAMES.map(name => byName.get(name)).filter(
      (item): item is TemplateFunction => Boolean(item),
    )
  }, [quickInsert, functions])

  const element = () => textareaRef.current ?? inputRef.current

  /** 供函数助手等外部面板调用：插入到光标处，未聚焦时追加到末尾 */
  const insertRef = useRef<(text: string) => void>(() => {})
  insertRef.current = (text: string) => {
    const el = element()
    const focused = el !== null && document.activeElement === el
    const start = focused && el.selectionStart != null ? el.selectionStart : value.length
    const end = focused && el.selectionEnd != null ? el.selectionEnd : value.length
    const next = value.slice(0, start) + text + value.slice(end)
    onChange(next)
    close()
    const cursor = start + text.length
    requestAnimationFrame(() => {
      el?.focus()
      el?.setSelectionRange(cursor, cursor)
    })
  }
  const registrationRef = useRef<TemplateInserter | null>(null)
  const registerInserter = useCallback(() => {
    const handler: TemplateInserter = text => {
      insertRef.current(text)
      return true
    }
    registrationRef.current = handler
    activeInserter = handler
  }, [])
  useEffect(
    () => () => {
      if (activeInserter === registrationRef.current) activeInserter = null
    },
    [],
  )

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

  /** 快捷函数条：在光标处插入函数片段 */
  const insertQuick = (snippet: string) => {
    insertRef.current(`{{${snippet}}}`)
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
    if (event.key === 'Tab' || event.key === 'Enter') {
      // 多行文本里直接输入函数名联想时，Enter 保留换行语义，Tab 才补全
      if (event.key === 'Enter' && trigger?.kind === 'bare' && multiline) return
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
    autoFocus,
    onFocus: registerInserter,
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
            <span>
              {trigger?.kind === 'bare'
                ? t('components.templateInput.popup.suggestions')
                : t('components.templateInput.popup.functionsAndVariables')}
            </span>
            <span className="template-pop-keys">
              {trigger?.kind === 'bare'
                ? t('components.templateInput.popup.keysTab')
                : t('components.templateInput.popup.keysInsert')}
            </span>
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

      {quickFunctions.length > 0 || (quickInsert && customFunctions.length > 0) ? (
        <div className="mt-1.5 flex flex-wrap items-center gap-1.5">
          {quickFunctions.length > 0 ? (
            <>
              <span className="text-[11px] text-subtle">{t('components.templateInput.commonFunctions')}</span>
              {quickFunctions.map(item => (
                <button
                  key={item.name}
                  type="button"
                  title={`${functionTemplate(item)} · ${item.summary}`}
                  className="rounded bg-muted px-1.5 py-0.5 text-[11px] text-muted-fg transition hover:bg-primary/10 hover:text-primary"
                  onMouseDown={event => event.preventDefault()}
                  onClick={() => insertQuick(item.snippet)}
                >
                  {QUICK_FUNCTION_LABELS[item.name]
                    ? t(QUICK_FUNCTION_LABELS[item.name])
                    : item.name}
                </button>
              ))}
            </>
          ) : null}
          {quickInsert && customFunctions.length > 0 ? (
            <>
              <span className="text-[11px] text-subtle">{t('components.templateInput.custom')}</span>
              {customFunctions.map(item => (
                <button
                  key={item.name}
                  type="button"
                  title={`{{${customFunctionSnippet(item)}}} · ${item.description || t('components.templateInput.customFunction')}`}
                  className="rounded bg-primary/10 px-1.5 py-0.5 text-[11px] text-primary transition hover:bg-primary/15"
                  onMouseDown={event => event.preventDefault()}
                  onClick={() => insertQuick(customFunctionSnippet(item))}
                >
                  {item.name}
                </button>
              ))}
            </>
          ) : null}
          <span className="text-[11px] text-subtle">{t('components.templateInput.typingHint')}</span>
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
