import { useMemo, useState } from 'react'
import clsx from 'clsx'
import { toast } from 'sonner'
import { Drawer } from '@/components/drawer'
import { SearchInput } from '@/components/ui'
import { insertIntoTemplateInput } from '@/components/template-input'
import {
  customFunctionSnippet,
  filterFunctions,
  functionTemplate,
  loadFunctionCatalog,
  scriptFunctions,
  templateFunctions,
  useFunctionCatalog,
  variableTemplate,
  type CustomFunctionDoc,
  type TemplateFunction,
} from '@/lib/template-functions'

interface PaletteFunction {
  name: string
  args: string
  snippet: string
  summary: string
  group: string
  scope: string
  go_name: string
}

function paletteKey(item: PaletteFunction): string {
  return `${item.group}:${item.name}`
}

/**
 * 函数助手：可搜索的模板函数表 + 参数填写面板
 *
 * 补全负责「写着写着就能选」，助手负责「不知道有什么、想先看看」：
 * 点开函数即可按参数名填写，实时生成 {{...}} 表达式，一键插入最近聚焦的输入框，
 * 避免用户手写参数和花括号。目录由后端 /api/v1/functions 下发，与执行端保持一致。
 */
export function FunctionPalette({
  open,
  onClose,
  variables = [],
  customFunctions = [],
}: {
  open: boolean
  onClose: () => void
  /** 当前任务可用的变量名（静态变量 / 提取器 / 处理器输出），用于一键插入 */
  variables?: string[]
  /** 配置里自定义的函数：与内置函数一样可填参数、一键插入 */
  customFunctions?: CustomFunctionDoc[]
}) {
  const [keyword, setKeyword] = useState('')
  const [selectedName, setSelectedName] = useState('')
  const catalog = useFunctionCatalog()
  const functions = useMemo(() => templateFunctions(catalog), [catalog])
  const scripts = useMemo(() => scriptFunctions(catalog), [catalog])

  const grouped = useMemo(() => {
    const matched = filterFunctions(keyword, functions)
    return catalog.groups
      .map(group => ({
        group,
        items: matched.filter(item => item.group === group),
      }))
      .filter(section => section.items.length > 0)
  }, [keyword, functions, catalog.groups])

  const customItems = useMemo<PaletteFunction[]>(() => {
    const key = keyword.trim().toLowerCase()
    return customFunctions
      .filter(item => item.name.trim())
      .map(item => ({
        name: item.name.trim(),
        args: (item.params ?? []).join(' '),
        snippet: customFunctionSnippet(item),
        summary: item.description?.trim() || '自定义函数',
        group: '我的函数',
        scope: 'template',
        go_name: '',
      }))
      .filter(
        item =>
          !key || item.name.toLowerCase().includes(key) || item.summary.toLowerCase().includes(key),
      )
  }, [customFunctions, keyword])

  const copySnippet = async (text: string) => {
    try {
      await navigator.clipboard.writeText(text)
      toast.success(`已复制 ${text}`)
    } catch {
      toast.error('复制失败，请手动选中复制')
    }
  }

  /** 优先插入最近聚焦的模板输入框；没有可插入的目标就退回复制 */
  const insertOrCopy = async (text: string) => {
    if (insertIntoTemplateInput(text)) {
      toast.success(`已插入 ${text}`)
      onClose()
      return
    }
    await copySnippet(text)
  }

  return (
    <Drawer
      open={open}
      width={820}
      title="函数助手"
      subtitle={
        <>
          函数写 <code className="mono">{'{{randomInt 1 100}}'}</code>
          ，变量写 <code className="mono">{variableTemplate('token')}</code>
        </>
      }
      onClose={onClose}
      footer={
        <>
          <span className="mr-auto text-xs text-subtle">
            点开函数填参数即可生成表达式；先聚焦输入框，再点「插入」可直接插入光标处
          </span>
          <button type="button" className="btn btn-sm" onClick={onClose}>
            关闭
          </button>
        </>
      }
    >
      <div className="flex flex-col gap-3">
        <SearchInput
          value={keyword}
          onChange={setKeyword}
          placeholder="搜索函数名或用途，如 随机 / 时间戳 / uuid"
        />
        {customFunctions.length === 0 ? (
          <p className="hint">
            还没定义自定义函数：在「自定义函数」区块写好后，这里会自动出现，支持模板、JS、Lua、Go、Python 并可在编辑器里直接调试
          </p>
        ) : null}

        {catalog.status === 'error' ? (
          <div className="flex flex-col items-start gap-2">
            <p className="hint">函数助手加载失败：{catalog.error}</p>
            <button type="button" className="btn btn-sm" onClick={() => void loadFunctionCatalog(true)}>
              重试
            </button>
          </div>
        ) : functions.length === 0 ? (
          <p className="hint">正在加载函数手册…</p>
        ) : (
          <div className="flex flex-col gap-4">
            {customItems.length > 0 ? (
              <div className="flex flex-col gap-1.5">
                <span className="fn-group-label">我的函数（自定义）</span>
                {customItems.map(item => (
                  <FunctionRow
                    key={paletteKey(item)}
                    item={item}
                    active={selectedName === paletteKey(item)}
                    onToggle={() =>
                      setSelectedName(prev => (prev === paletteKey(item) ? '' : paletteKey(item)))
                    }
                    onInsert={text => void insertOrCopy(text)}
                    onCopy={text => void copySnippet(text)}
                  />
                ))}
              </div>
            ) : null}
            {grouped.length === 0 ? (
              customItems.length === 0 ? (
                <p className="hint">没有匹配的函数，换个关键字试试</p>
              ) : null
            ) : (
              grouped.map(section => (
                <div key={section.group} className="flex flex-col gap-1.5">
                  <span className="fn-group-label">{section.group}</span>
                  {section.items.map(item => (
                    <FunctionRow
                      key={paletteKey(item)}
                      item={item}
                      active={selectedName === paletteKey(item)}
                      onToggle={() =>
                        setSelectedName(prev => (prev === paletteKey(item) ? '' : paletteKey(item)))
                      }
                      onInsert={text => void insertOrCopy(text)}
                      onCopy={text => void copySnippet(text)}
                    />
                  ))}
                </div>
              ))
            )}
          </div>
        )}

        {variables.length > 0 ? (
          <VariablesPanel variables={variables} onInsert={text => void insertOrCopy(text)} />
        ) : (
          <VariablesHint />
        )}
        <ScriptFunctionsHint items={scripts} />
      </div>
    </Drawer>
  )
}

interface ArgField {
  name: string
  value: string
}

/** 按顶层空白切分片段，保留括号与引号里的空格 */
function splitTopLevel(input: string): string[] {
  const tokens: string[] = []
  let current = ''
  let depth = 0
  let quote = ''
  for (const ch of input) {
    if (quote) {
      current += ch
      if (ch === quote) quote = ''
      continue
    }
    if (ch === '"' || ch === "'") {
      quote = ch
      current += ch
      continue
    }
    if (ch === '(' || ch === '[' || ch === '{') {
      depth += 1
      current += ch
      continue
    }
    if (ch === ')' || ch === ']' || ch === '}') {
      depth = Math.max(0, depth - 1)
      current += ch
      continue
    }
    if (/\s/.test(ch) && depth === 0) {
      if (current) {
        tokens.push(current)
        current = ''
      }
      continue
    }
    current += ch
  }
  if (current) tokens.push(current)
  return tokens
}

/** 从函数签名里拆出参数名与默认示例：randomInt + "min max" + "randomInt 1 100" */
function parseFunctionArgs(item: TemplateFunction): ArgField[] {
  const names = item.args.trim() ? item.args.trim().split(/\s+/) : []
  if (names.length === 0) return []
  const samples = splitTopLevel(item.snippet).slice(1)
  return names.map((name, index) => ({ name, value: samples[index] ?? '' }))
}

function buildExpression(item: PaletteFunction, args: ArgField[]): string {
  const values = args.map(arg => arg.value.trim()).filter(Boolean)
  return values.length > 0 ? `{{${item.name} ${values.join(' ')}}}` : `{{${item.name}}}`
}

/** 一行函数：点击展开参数填写面板，实时预览生成的表达式 */
function FunctionRow({
  item,
  active,
  onToggle,
  onInsert,
  onCopy,
}: {
  item: PaletteFunction
  active: boolean
  onToggle: () => void
  onInsert: (text: string) => void
  onCopy: (text: string) => void
}) {
  const [args, setArgs] = useState<ArgField[]>(() => parseFunctionArgs(item))
  const expression = buildExpression(item, args)

  return (
    <div className={clsx('fn-item', active && 'is-active')}>
      <button type="button" className="fn-row" onClick={onToggle} title="点击填写参数并插入">
        <code>{functionTemplate(item)}</code>
        <span className="fn-row-summary">{item.summary}</span>
        <span className="fn-row-args">{item.args || '无参'}</span>
      </button>
      {active ? (
        <div className="fn-helper">
          {args.length > 0 ? (
            <div className="fn-helper-args">
              {args.map((arg, index) => (
                <label key={arg.name} className="fn-helper-arg">
                  <span>{arg.name}</span>
                  <input
                    className="input mono"
                    value={arg.value}
                    placeholder={`参数 ${arg.name}`}
                    spellCheck={false}
                    onChange={event =>
                      setArgs(prev =>
                        prev.map((current, itemIndex) =>
                          itemIndex === index ? { ...current, value: event.target.value } : current,
                        ),
                      )
                    }
                    onKeyDown={event => {
                      if (event.key === 'Enter') {
                        event.preventDefault()
                        onInsert(expression)
                      }
                    }}
                  />
                </label>
              ))}
            </div>
          ) : (
            <p className="hint">这个函数不需要参数，直接插入即可</p>
          )}
          <div className="fn-helper-preview">
            <span className="hint">生成结果</span>
            <code>{expression}</code>
          </div>
          <div className="flex flex-wrap gap-2">
            <button type="button" className="btn btn-sm btn-primary" onClick={() => onInsert(expression)}>
              插入到输入框
            </button>
            <button type="button" className="btn btn-sm" onClick={() => onCopy(expression)}>
              复制
            </button>
          </div>
        </div>
      ) : null}
    </div>
  )
}

/** 当前任务可用变量：点一下直接插入 {{.变量名}} */
function VariablesPanel({
  variables,
  onInsert,
}: {
  variables: string[]
  onInsert: (text: string) => void
}) {
  return (
    <div className="fn-var-hint">
      <span className="fn-group-label">我的变量（点击插入）</span>
      <div className="flex flex-col gap-1.5">
        {variables.map(name => (
          <div key={name} className="fn-var-row">
            <code>{variableTemplate(name)}</code>
            <span className="hint">静态变量 / 提取器 / 处理器输出</span>
            <button
              type="button"
              className="btn btn-xs ml-auto"
              onClick={() => onInsert(variableTemplate(name))}
            >
              插入
            </button>
          </div>
        ))}
      </div>
    </div>
  )
}

/** 变量引用说明：花括号里带点的写法最容易写错 */
function VariablesHint() {
  const examples: Array<{ name: string; from: string }> = [
    { name: 'token', from: '提取器（JSON 路径 / 正则 / 响应头）' },
    { name: 'user_id', from: '前置处理器的 output_variables' },
    { name: 'cache_reply', from: '任意处理器的 output' },
    { name: 'response_body', from: '后置处理器内置：本次响应体' },
  ]
  return (
    <div className="fn-var-hint">
      <span className="fn-group-label">变量怎么引用</span>
      <div className="flex flex-col gap-1.5">
        {examples.map(item => (
          <div key={item.name} className="fn-var-row">
            <code>{variableTemplate(item.name)}</code>
            <span className="hint">{item.from}</span>
          </div>
        ))}
      </div>
    </div>
  )
}

/** 脚本钩子的函数说明：模板函数同名可用，另有几个专用函数 */
function ScriptFunctionsHint({ items }: { items: TemplateFunction[] }) {
  if (items.length === 0) return null
  return (
    <div className="fn-var-hint">
      <span className="fn-group-label">脚本钩子里也能用</span>
      <p className="hint">
        上面全部模板函数在脚本里同名可用（`var` 除外，脚本直接读写 vars 表）；Go 引擎用导出名，如
        randomInt → rt.RandomInt
      </p>
      <div className="flex flex-col gap-1.5">
        {items.map(item => (
          <div key={item.name} className="fn-var-row">
            <code>
              {item.name}({item.args})
            </code>
            <span className="hint">
              {item.summary}
              {item.go_name ? `（Go: ${item.go_name}）` : ''}
            </span>
          </div>
        ))}
      </div>
    </div>
  )
}
