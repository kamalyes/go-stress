import { useMemo, useState } from 'react'
import clsx from 'clsx'
import { toast } from 'sonner'
import { Drawer } from '@/components/drawer'
import { SearchInput } from '@/components/ui'
import { insertIntoTemplateInput } from '@/components/template-input'
import { useI18n } from '@/lib/i18n'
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
  const { t } = useI18n()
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
        summary: item.description?.trim() || t('components.templateInput.customFunction'),
        group: t('components.functionPalette.myFunctionsGroup'),
        scope: 'template',
        go_name: '',
      }))
      .filter(
        item =>
          !key || item.name.toLowerCase().includes(key) || item.summary.toLowerCase().includes(key),
      )
  }, [customFunctions, keyword, t])

  const copySnippet = async (text: string) => {
    try {
      await navigator.clipboard.writeText(text)
      toast.success(t('components.functionPalette.copied', { text }))
    } catch {
      toast.error(t('lib.clipboard.copyFailed'))
    }
  }

  /** 优先插入最近聚焦的模板输入框；没有可插入的目标就退回复制 */
  const insertOrCopy = async (text: string) => {
    if (insertIntoTemplateInput(text)) {
      toast.success(t('components.functionPalette.inserted', { text }))
      onClose()
      return
    }
    await copySnippet(text)
  }

  return (
    <Drawer
      open={open}
      width={820}
      title={t('components.functionPalette.title')}
      subtitle={
        <>
          {t('components.functionPalette.subtitleFunction')}{' '}
          <code className="mono">{'{{randomInt 1 100}}'}</code>
          {t('components.functionPalette.subtitleVariable')}{' '}
          <code className="mono">{variableTemplate('token')}</code>
        </>
      }
      onClose={onClose}
      footer={
        <>
          <span className="mr-auto text-xs text-subtle">{t('components.functionPalette.footerHint')}</span>
          <button type="button" className="btn btn-sm" onClick={onClose}>
            {t('components.common.close')}
          </button>
        </>
      }
    >
      <div className="flex flex-col gap-3">
        <SearchInput
          value={keyword}
          onChange={setKeyword}
          placeholder={t('components.functionPalette.searchPlaceholder')}
        />
        {customFunctions.length === 0 ? (
          <p className="hint">{t('components.functionPalette.noCustomHint')}</p>
        ) : null}

        {catalog.status === 'error' ? (
          <div className="flex flex-col items-start gap-2">
            <p className="hint">
              {t('components.functionPalette.loadFailed', { error: catalog.error })}
            </p>
            <button type="button" className="btn btn-sm" onClick={() => void loadFunctionCatalog(true)}>
              {t('components.common.retry')}
            </button>
          </div>
        ) : functions.length === 0 ? (
          <p className="hint">{t('components.functionPalette.loading')}</p>
        ) : (
          <div className="flex flex-col gap-4">
            {customItems.length > 0 ? (
              <div className="flex flex-col gap-1.5">
                <span className="fn-group-label">{t('components.functionPalette.myFunctions')}</span>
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
                <p className="hint">{t('components.functionPalette.noMatch')}</p>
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
  const { t } = useI18n()
  const [args, setArgs] = useState<ArgField[]>(() => parseFunctionArgs(item))
  const expression = buildExpression(item, args)

  return (
    <div className={clsx('fn-item', active && 'is-active')}>
      <button type="button" className="fn-row" onClick={onToggle} title={t('components.functionPalette.row.title')}>
        <code>{functionTemplate(item)}</code>
        <span className="fn-row-summary">{item.summary}</span>
        <span className="fn-row-args">{item.args || t('components.functionPalette.noArgs')}</span>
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
                    placeholder={t('components.functionPalette.argPlaceholder', { name: arg.name })}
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
            <p className="hint">{t('components.functionPalette.noParamsNeeded')}</p>
          )}
          <div className="fn-helper-preview">
            <span className="hint">{t('components.functionPalette.generated')}</span>
            <code>{expression}</code>
          </div>
          <div className="flex flex-wrap gap-2">
            <button type="button" className="btn btn-sm btn-primary" onClick={() => onInsert(expression)}>
              {t('components.functionPalette.insertToInput')}
            </button>
            <button type="button" className="btn btn-sm" onClick={() => onCopy(expression)}>
              {t('components.common.copy')}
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
  const { t } = useI18n()
  return (
    <div className="fn-var-hint">
      <span className="fn-group-label">{t('components.functionPalette.myVariables')}</span>
      <div className="flex flex-col gap-1.5">
        {variables.map(name => (
          <div key={name} className="fn-var-row">
            <code>{variableTemplate(name)}</code>
            <span className="hint">{t('components.functionPalette.varSource')}</span>
            <button
              type="button"
              className="btn btn-xs ml-auto"
              onClick={() => onInsert(variableTemplate(name))}
            >
              {t('components.functionPalette.insert')}
            </button>
          </div>
        ))}
      </div>
    </div>
  )
}

/** 变量引用说明：花括号里带点的写法最容易写错 */
function VariablesHint() {
  const { t } = useI18n()
  const examples: Array<{ name: string; fromKey: string }> = [
    { name: 'token', fromKey: 'components.functionPalette.varFrom.extractor' },
    { name: 'user_id', fromKey: 'components.functionPalette.varFrom.preProcessor' },
    { name: 'cache_reply', fromKey: 'components.functionPalette.varFrom.anyProcessor' },
    { name: 'response_body', fromKey: 'components.functionPalette.varFrom.postProcessorBuiltin' },
  ]
  return (
    <div className="fn-var-hint">
      <span className="fn-group-label">{t('components.functionPalette.variablesHintTitle')}</span>
      <div className="flex flex-col gap-1.5">
        {examples.map(item => (
          <div key={item.name} className="fn-var-row">
            <code>{variableTemplate(item.name)}</code>
            <span className="hint">{t(item.fromKey)}</span>
          </div>
        ))}
      </div>
    </div>
  )
}

/** 脚本钩子的函数说明：模板函数同名可用，另有几个专用函数 */
function ScriptFunctionsHint({ items }: { items: TemplateFunction[] }) {
  const { t } = useI18n()
  if (items.length === 0) return null
  return (
    <div className="fn-var-hint">
      <span className="fn-group-label">{t('components.functionPalette.scriptTitle')}</span>
      <p className="hint">{t('components.functionPalette.scriptHint')}</p>
      <div className="flex flex-col gap-1.5">
        {items.map(item => (
          <div key={item.name} className="fn-var-row">
            <code>
              {item.name}({item.args})
            </code>
            <span className="hint">
              {item.summary}
              {item.go_name ? t('components.functionPalette.goName', { name: item.go_name }) : ''}
            </span>
          </div>
        ))}
      </div>
    </div>
  )
}
