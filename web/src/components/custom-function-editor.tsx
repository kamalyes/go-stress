import { useState, type Dispatch, type SetStateAction } from 'react'
import {
  IconAlertTriangle,
  IconCircleCheck,
  IconCopy,
  IconPlayerPlay,
  IconPlus,
} from '@tabler/icons-react'
import clsx from 'clsx'
import { toast } from 'sonner'
import { Select } from '@/components/select'
import { TemplateTextarea } from '@/components/template-input'
import { Field } from '@/components/ui'
import { api, errorText } from '@/lib/api'
import { translate, useI18n } from '@/lib/i18n'
import type { FunctionDebugResult } from '@/lib/api'
import type { CustomFunctionDoc } from '@/lib/template-functions'
import {
  CUSTOM_FUNCTION_LANGS,
  checkFunctions,
  splitList,
  type CustomFunctionRow,
} from '@/pages/task/hooks/create-task-config'

const CODE_PLACEHOLDERS: Record<string, string> = {
  js: "return hmacSHA256(vars.secret, vars.data)",
  lua: "return hmacSHA256(vars.secret, vars.data)",
  go: `package script

import rt "github.com/kamalyes/go-stress/pkg/scripting"

func Request(c *rt.GoContext) error {
    c.Set("__result", rt.HMACSHA256(c.Get("secret"), c.Get("data")))
    return nil
}`,
  python: 'vars["__result"] = hmacSHA256(vars["secret"], vars["data"])',
  exec: 'vars["__result"] = "..."',
}

const SCRIPT_HINT_KEY = 'components.customFunction.scriptHint'

export function emptyCustomFunction(): CustomFunctionRow {
  return { key: '', lang: 'template', params: '', template: '', code: '', command: '', description: '' }
}

/** 多语言示例：一键添加后可直接调试或改成自己的逻辑 */
export const CUSTOM_FUNCTION_EXAMPLES: CustomFunctionRow[] = [
  {
    key: 'signTemplate',
    lang: 'template',
    params: 'secret, data',
    template: '{{hmacSHA256Base64 .secret .data}}',
    code: '',
    command: '',
    description: 'components.customFunction.example.template',
  },
  {
    key: 'signJs',
    lang: 'js',
    params: 'secret, data',
    template: '',
    code: "return hmacSHA256(vars.secret, vars.data)",
    command: '',
    description: 'components.customFunction.example.js',
  },
  {
    key: 'signPy',
    lang: 'python',
    params: 'secret, data',
    template: '',
    code: 'vars["__result"] = hmacSHA256(vars["secret"], vars["data"])',
    command: '',
    description: 'components.customFunction.example.python',
  },
]

export interface CustomFunctionEditorProps {
  functions: CustomFunctionRow[]
  setFunctions: Dispatch<SetStateAction<CustomFunctionRow[]>>
  variables: string[]
  customFunctionDocs: CustomFunctionDoc[]
  /** 调试时注入的静态变量值 */
  debugVariables?: Record<string, string>
  /** 是否展示说明输入（精简版可隐藏） */
  showDescription?: boolean
}

/** 自定义函数编辑器：语言切换 + 函数体 + 在线调试 */
export function CustomFunctionEditor({
  functions,
  setFunctions,
  variables,
  customFunctionDocs,
  debugVariables,
  showDescription = true,
}: CustomFunctionEditorProps) {
  const { t } = useI18n()
  const update = (index: number, patch: Partial<CustomFunctionRow>) => {
    setFunctions(prev => prev.map((item, i) => (i === index ? { ...item, ...patch } : item)))
  }

  const addExamples = () => {
    setFunctions(prev => {
      const existing = new Set(prev.map(row => row.key.trim()))
      return [
        ...prev,
        ...CUSTOM_FUNCTION_EXAMPLES.filter(item => !existing.has(item.key)).map(item => ({
          ...item,
          description: translate(item.description),
        })),
      ]
    })
  }

  return (
    <div className="flex flex-col gap-2">
      {functions.map((row, index) => (
        <CustomFunctionCard
          key={index}
          row={row}
          variables={variables}
          customFunctionDocs={customFunctionDocs}
          debugVariables={debugVariables}
          showDescription={showDescription}
          onChange={patch => update(index, patch)}
          onRemove={() => setFunctions(prev => prev.filter((_, i) => i !== index))}
        />
      ))}
      <div className="flex flex-wrap gap-2">
        <button
          type="button"
          className="btn btn-xs"
          onClick={() => setFunctions(prev => [...prev, emptyCustomFunction()])}
        >
          <IconPlus size={12} stroke={2} />
          {t('components.customFunction.addFunction')}
        </button>
        <button type="button" className="btn btn-xs" onClick={addExamples}>
          {t('components.customFunction.addExamples')}
        </button>
        {functions.length === 0 ? (
          <span className="self-center text-[11px] text-subtle">
            {t('components.customFunction.usageHint')} <code className="mono">{t('components.customFunction.usageExample')}</code>
          </span>
        ) : null}
      </div>
    </div>
  )
}

function CustomFunctionCard({
  row,
  variables,
  customFunctionDocs,
  debugVariables,
  showDescription,
  onChange,
  onRemove,
}: {
  row: CustomFunctionRow
  variables: string[]
  customFunctionDocs: CustomFunctionDoc[]
  debugVariables?: Record<string, string>
  showDescription: boolean
  onChange: (patch: Partial<CustomFunctionRow>) => void
  onRemove: () => void
}) {
  const { t } = useI18n()
  const [debugOpen, setDebugOpen] = useState(false)
  const [debugTab, setDebugTab] = useState<'input' | 'result'>('input')
  const [debugArgs, setDebugArgs] = useState<Record<string, string>>({})
  const [debugging, setDebugging] = useState(false)
  const [result, setResult] = useState<FunctionDebugResult | null>(null)
  const [failure, setFailure] = useState('')

  const lang = row.lang || 'template'
  const params = splitList(row.params)
  const name = row.key.trim() || t('components.customFunction.functionName')
  const usage = `{{${[name, ...params].join(' ')}}}`
  const issue = row.key.trim() ? checkFunctions([row]) : null
  const debugVarNames = Object.keys(debugVariables ?? {}).filter(Boolean)

  /** 修改函数定义后清掉旧的调试结果，避免拿旧输出误判新逻辑 */
  const patch = (changes: Partial<CustomFunctionRow>) => {
    setResult(null)
    setFailure('')
    onChange(changes)
  }

  const copyText = async (text: string, label: string) => {
    try {
      await navigator.clipboard.writeText(text)
      toast.success(t('components.customFunction.copied', { label }))
    } catch {
      toast.error(t('lib.clipboard.copyFailed'))
    }
  }

  const runDebug = async () => {
    setDebugTab('result')
    setDebugging(true)
    setFailure('')
    setResult(null)
    try {
      const args: Record<string, string> = {}
      for (const param of params) args[param] = debugArgs[param] ?? ''
      const res = await api.debugFunction({
        lang,
        template: row.template,
        code: row.code,
        params,
        args,
        command: splitList(row.command),
        variables: debugVariables,
      })
      setResult(res)
    } catch (error) {
      setFailure(errorText(error))
    } finally {
      setDebugging(false)
    }
  }

  return (
    <div className="rule-item">
      <button type="button" className="btn-remove" onClick={onRemove} title={t('components.customFunction.deleteFunction')}>
        ×
      </button>
      <div className="rule-grid pr-8">
        <Field
          label={t('components.customFunction.functionName')}
          required
          hint={t('components.customFunction.callUsage', { usage })}
        >
          <input
            className="input mono"
            placeholder="sign"
            value={row.key}
            onChange={event => patch({ key: event.target.value })}
          />
        </Field>
        <Field label={t('components.customFunction.language')} hint={t('components.customFunction.languageHint')}>
          <Select className="select" value={lang} onChange={event => patch({ lang: event.target.value })}>
            {CUSTOM_FUNCTION_LANGS.map(item => (
              <option key={item.value} value={item.value}>
                {t(item.labelKey)}
              </option>
            ))}
          </Select>
        </Field>
        <Field label={t('components.customFunction.params')} hint={t('components.customFunction.paramsHint')}>
          <input
            className="input mono"
            placeholder="secret, data"
            value={row.params}
            onChange={event => patch({ params: event.target.value })}
          />
        </Field>
        {showDescription ? (
          <Field label={t('components.customFunction.description')} hint={t('components.customFunction.descriptionHint')}>
            <input
              className="input"
              placeholder={t('components.customFunction.descriptionPlaceholder')}
              value={row.description}
              onChange={event => patch({ description: event.target.value })}
            />
          </Field>
        ) : null}

        {lang === 'template' ? (
          <Field
            label={t('components.customFunction.template')}
            required
            className="md:col-span-2"
            hint={t('components.customFunction.templateHint')}
          >
            <TemplateTextarea
              rows={2}
              value={row.template}
              variables={variables}
              customFunctions={customFunctionDocs}
              quickInsert
              placeholder="{{hmacSHA256Base64 .secret .data}}"
              onChange={value => patch({ template: value })}
            />
          </Field>
        ) : (
          <>
            {lang === 'exec' ? (
              <Field
                label={t('components.customFunction.command')}
                required
                className="md:col-span-2"
                hint={t('components.customFunction.commandHint')}
              >
                <input
                  className="input mono"
                  placeholder="python3, /path/to/runner.py"
                  value={row.command}
                  onChange={event => patch({ command: event.target.value })}
                />
              </Field>
            ) : null}
            <Field
              label={t('components.customFunction.code')}
              required
              className="md:col-span-2"
              hint={t(SCRIPT_HINT_KEY)}
            >
              <div className="lc-code-shell">
                <div className="lc-code-bar">
                  <span>
                    {t(CUSTOM_FUNCTION_LANGS.find(item => item.value === lang)?.labelKey ?? lang)}
                  </span>
                  <span>{t('components.customFunction.tabHint')}</span>
                </div>
                <textarea
                  className="lc-code"
                  rows={lang === 'go' ? 9 : 5}
                  spellCheck={false}
                  value={row.code}
                  placeholder={CODE_PLACEHOLDERS[lang] ?? CODE_PLACEHOLDERS.js}
                  onChange={event => patch({ code: event.target.value })}
                  onKeyDown={event => {
                    if (event.key !== 'Tab') return
                    event.preventDefault()
                    const el = event.currentTarget
                    const start = el.selectionStart
                    const end = el.selectionEnd
                    patch({ code: row.code.slice(0, start) + '  ' + row.code.slice(end) })
                    requestAnimationFrame(() => el.setSelectionRange(start + 2, start + 2))
                  }}
                />
              </div>
            </Field>
          </>
        )}
      </div>

      {issue ? <p className="mt-1.5 text-xs text-danger">{issue}</p> : null}

      <div className="mt-2 flex flex-wrap items-center gap-2">
        <button
          type="button"
          className="btn btn-xs"
          onClick={() => setDebugOpen(open => !open)}
        >
          <IconPlayerPlay size={12} stroke={2} />
          {debugOpen
            ? t('components.customFunction.collapseDebug')
            : t('components.customFunction.debug')}
        </button>
        <button
          type="button"
          className="btn btn-xs"
          onClick={() => void copyText(usage, t('components.customFunction.usageLabel'))}
        >
          <IconCopy size={12} stroke={2} />
          {t('components.customFunction.copyUsage')}
        </button>
        <span className="text-[11px] text-subtle">
          {t('components.customFunction.debugHint')}
        </span>
      </div>

      {debugOpen ? (
        <div className="lc-console mt-3">
          <div className="lc-console-head">
            <div className="lc-tabs">
              <button
                type="button"
                className={clsx('lc-tab', debugTab === 'input' && 'is-active')}
                onClick={() => setDebugTab('input')}
              >
                {t('components.customFunction.testParams')}
              </button>
              <button
                type="button"
                className={clsx('lc-tab', debugTab === 'result' && 'is-active')}
                onClick={() => setDebugTab('result')}
              >
                {t('components.customFunction.runResult')}
                {result ? (
                  <span className={clsx('lc-tab-dot', result.ok ? 'ok' : 'fail')} />
                ) : null}
              </button>
            </div>
            <div className="flex items-center gap-2">
              {result ? (
                <span className="text-[11px] text-subtle">
                  {result.elapsed_ms.toFixed(2)} ms
                </span>
              ) : null}
              <button
                type="button"
                className="lc-run"
                disabled={debugging}
                onClick={() => void runDebug()}
              >
                <IconPlayerPlay size={12} stroke={2.4} />
                {debugging
                  ? t('components.customFunction.running')
                  : t('components.customFunction.run')}
              </button>
            </div>
          </div>
          <div className="lc-console-body">
            {debugTab === 'input' ? (
              params.length > 0 ? (
                <div className="lc-inputs">
                  {params.map(param => (
                    <label key={param} className="lc-input-row">
                      <span className="lc-arg-name">{param}</span>
                      <input
                        className="lc-input"
                        value={debugArgs[param] ?? ''}
                        placeholder={t('components.customFunction.paramPlaceholder', { name: param })}
                        spellCheck={false}
                        onChange={event =>
                          setDebugArgs(prev => ({ ...prev, [param]: event.target.value }))
                        }
                      />
                    </label>
                  ))}
                  {debugVarNames.length > 0 ? (
                    <p className="lc-note">
                      {t('components.customFunction.availableVars', {
                        vars: debugVarNames.map(item => `{{.${item}}}`).join('、'),
                      })}
                    </p>
                  ) : null}
                </div>
              ) : (
                <p className="lc-note">{t('components.customFunction.noParamsHint')}</p>
              )
            ) : debugging ? (
              <p className="lc-note">{t('components.customFunction.runningHint')}</p>
            ) : failure ? (
              <>
                <div className="lc-status fail">
                  <IconAlertTriangle size={14} stroke={2} />
                  {t('components.customFunction.debugFailed')}
                </div>
                <pre className="lc-output lc-output-error">{failure}</pre>
              </>
            ) : result ? (
              result.ok ? (
                <>
                  <div className="lc-status ok">
                    <IconCircleCheck size={14} stroke={2} />
                    {t('components.customFunction.runPassed')}
                    <button
                      type="button"
                      className="btn btn-xs ml-auto"
                      onClick={() =>
                        void copyText(result.output, t('components.customFunction.resultLabel'))
                      }
                    >
                      <IconCopy size={12} stroke={2} />
                      {t('components.customFunction.copyResult')}
                    </button>
                  </div>
                  <pre className="lc-output">
                    {result.output || t('components.customFunction.emptyString')}
                  </pre>
                </>
              ) : (
                <>
                  <div className="lc-status fail">
                    <IconAlertTriangle size={14} stroke={2} />
                    {t('components.customFunction.runFailed')}
                  </div>
                  <pre className="lc-output lc-output-error">{result.error}</pre>
                </>
              )
            ) : (
              <p className="lc-note">{t('components.customFunction.runHint')}</p>
            )}
          </div>
        </div>
      ) : null}
    </div>
  )
}
