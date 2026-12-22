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

const SCRIPT_HINT =
  '参数与静态变量在 vars 里按名字读取；JS / Lua 可直接 return，其他语言写 vars.__result（Go 用 c.Set("__result", ...)）'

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
    description: '模板表达式：生成 HMAC-SHA256 签名',
  },
  {
    key: 'signJs',
    lang: 'js',
    params: 'secret, data',
    template: '',
    code: "return hmacSHA256(vars.secret, vars.data)",
    command: '',
    description: 'JavaScript：生成 HMAC-SHA256 签名',
  },
  {
    key: 'signPy',
    lang: 'python',
    params: 'secret, data',
    template: '',
    code: 'vars["__result"] = hmacSHA256(vars["secret"], vars["data"])',
    command: '',
    description: 'Python：生成 HMAC-SHA256 签名',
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
  const update = (index: number, patch: Partial<CustomFunctionRow>) => {
    setFunctions(prev => prev.map((item, i) => (i === index ? { ...item, ...patch } : item)))
  }

  const addExamples = () => {
    setFunctions(prev => {
      const existing = new Set(prev.map(row => row.key.trim()))
      return [...prev, ...CUSTOM_FUNCTION_EXAMPLES.filter(item => !existing.has(item.key))]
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
          添加函数
        </button>
        <button type="button" className="btn btn-xs" onClick={addExamples}>
          一键添加示例（模板 / JS / Python）
        </button>
        {functions.length === 0 ? (
          <span className="self-center text-[11px] text-subtle">
            写好后在任意输入框直接调用 <code className="mono">{'{{函数名 参数}}'}</code>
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
  const [debugOpen, setDebugOpen] = useState(false)
  const [debugTab, setDebugTab] = useState<'input' | 'result'>('input')
  const [debugArgs, setDebugArgs] = useState<Record<string, string>>({})
  const [debugging, setDebugging] = useState(false)
  const [result, setResult] = useState<FunctionDebugResult | null>(null)
  const [failure, setFailure] = useState('')

  const lang = row.lang || 'template'
  const params = splitList(row.params)
  const name = row.key.trim() || '函数名'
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
      toast.success(`已复制 ${label}`)
    } catch {
      toast.error('复制失败，请手动选中复制')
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
      <button type="button" className="btn-remove" onClick={onRemove} title="删除函数">
        ×
      </button>
      <div className="rule-grid pr-8">
        <Field label="函数名" required hint={`调用：${usage}`}>
          <input
            className="input mono"
            placeholder="sign"
            value={row.key}
            onChange={event => patch({ key: event.target.value })}
          />
        </Field>
        <Field label="语言" hint="模板写内置函数组合；脚本用参数名读取入参">
          <Select className="select" value={lang} onChange={event => patch({ lang: event.target.value })}>
            {CUSTOM_FUNCTION_LANGS.map(item => (
              <option key={item.value} value={item.value}>
                {item.label}
              </option>
            ))}
          </Select>
        </Field>
        <Field label="参数（逗号分隔）" hint="函数体里按名字读取，无参留空">
          <input
            className="input mono"
            placeholder="secret, data"
            value={row.params}
            onChange={event => patch({ params: event.target.value })}
          />
        </Field>
        {showDescription ? (
          <Field label="说明" hint="显示在函数助手里">
            <input
              className="input"
              placeholder="生成请求签名"
              value={row.description}
              onChange={event => patch({ description: event.target.value })}
            />
          </Field>
        ) : null}

        {lang === 'template' ? (
          <Field
            label="函数体模板"
            required
            className="md:col-span-2"
            hint="支持内置函数、自定义函数、{{.参数名}} 与 {{.变量名}}"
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
                label="启动命令（逗号分隔）"
                required
                className="md:col-span-2"
                hint="示例：python3, /path/to/runner.py"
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
              label="脚本代码"
              required
              className="md:col-span-2"
              hint={SCRIPT_HINT}
            >
              <div className="lc-code-shell">
                <div className="lc-code-bar">
                  <span>
                    {CUSTOM_FUNCTION_LANGS.find(item => item.value === lang)?.label ?? lang}
                  </span>
                  <span>Tab 缩进 2 空格</span>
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
          {debugOpen ? '收起调试' : '调试'}
        </button>
        <button
          type="button"
          className="btn btn-xs"
          onClick={() => void copyText(usage, '调用写法')}
        >
          <IconCopy size={12} stroke={2} />
          复制调用
        </button>
        <span className="text-[11px] text-subtle">
          填参数直接试跑，确认返回值后再用于任务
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
                测试参数
              </button>
              <button
                type="button"
                className={clsx('lc-tab', debugTab === 'result' && 'is-active')}
                onClick={() => setDebugTab('result')}
              >
                运行结果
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
                {debugging ? '运行中…' : '运行'}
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
                        placeholder={`输入 ${param}`}
                        spellCheck={false}
                        onChange={event =>
                          setDebugArgs(prev => ({ ...prev, [param]: event.target.value }))
                        }
                      />
                    </label>
                  ))}
                  {debugVarNames.length > 0 ? (
                    <p className="lc-note">
                      可用静态变量：{debugVarNames.map(item => `{{.${item}}}`).join('、')}
                    </p>
                  ) : null}
                </div>
              ) : (
                <p className="lc-note">这个函数没有参数，直接点右上角「运行」即可</p>
              )
            ) : debugging ? (
              <p className="lc-note">正在运行…</p>
            ) : failure ? (
              <>
                <div className="lc-status fail">
                  <IconAlertTriangle size={14} stroke={2} />
                  调试请求失败
                </div>
                <pre className="lc-output lc-output-error">{failure}</pre>
              </>
            ) : result ? (
              result.ok ? (
                <>
                  <div className="lc-status ok">
                    <IconCircleCheck size={14} stroke={2} />
                    运行通过
                    <button
                      type="button"
                      className="btn btn-xs ml-auto"
                      onClick={() => void copyText(result.output, '返回结果')}
                    >
                      <IconCopy size={12} stroke={2} />
                      复制结果
                    </button>
                  </div>
                  <pre className="lc-output">{result.output || '（空字符串）'}</pre>
                </>
              ) : (
                <>
                  <div className="lc-status fail">
                    <IconAlertTriangle size={14} stroke={2} />
                    运行失败
                  </div>
                  <pre className="lc-output lc-output-error">{result.error}</pre>
                </>
              )
            ) : (
              <p className="lc-note">点右上角「运行」查看结果</p>
            )}
          </div>
        </div>
      ) : null}
    </div>
  )
}
