import { Select } from '@/components/select'
import { useEffect, useMemo, useState, type ReactNode } from 'react'
import { IconAlertTriangle, IconBraces, IconChevronDown, IconChevronRight, IconClipboard, IconPlus, IconSend, IconTrash } from '@tabler/icons-react'
import clsx from 'clsx'
import { toast } from 'sonner'
import type { CaseDebugResult, CaseExtractorResult, CasePreviewExtractor, CasePreviewProcessor, Folder } from '@/lib/api'
import { JsonTree } from '@/components/json-tree'
import { Drawer } from '@/components/drawer'
import { EMPTY_FORM_ROW, EMPTY_ROW, basicHeader, prettyBody, statusClass, type FormRow, type KVRow } from '../hooks/debug-request'

export function KVEditor({
  rows,
  onChange,
  keyPlaceholder,
  valuePlaceholder,
  showEncode = false,
}: {
  rows: KVRow[]
  onChange: (rows: KVRow[]) => void
  keyPlaceholder: string
  valuePlaceholder: string
  showEncode?: boolean
}) {
  const [batchOpen, setBatchOpen] = useState(false)
  const [batchText, setBatchText] = useState('')

  /** 批量添加：按「参数名:参数值」逐行解析，同名以最后一条为准 */
  const applyBatch = () => {
    const next = rows.filter(row => row.key.trim() || row.value)
    const index = new Map(next.map((row, i) => [row.key.trim(), i]))
    let added = 0
    for (const line of batchText.split('\n')) {
      const text = line.trim()
      if (!text) continue
      const at = text.indexOf(':')
      if (at <= 0) continue
      const key = text.slice(0, at).trim()
      const value = text.slice(at + 1).trim()
      const existing = index.get(key)
      if (existing === undefined) {
        index.set(key, next.length)
        next.push({ key, value, encode: true })
        added++
      } else {
        next[existing] = { ...next[existing], value }
      }
    }
    onChange(next.length > 0 ? next : [{ ...EMPTY_ROW }])
    setBatchText('')
    setBatchOpen(false)
    toast.success(added > 0 ? `已添加 ${added} 行` : '已按批量内容更新参数')
  }

  return (
    <div className="flex max-w-3xl flex-col gap-1.5">
      {rows.map((row, index) => (
        <div key={index} className="flex items-center gap-2">
          <input
            className="input h-8 flex-1 font-mono text-xs"
            value={row.key}
            placeholder={keyPlaceholder}
            onChange={event =>
              onChange(rows.map((item, i) => (i === index ? { ...item, key: event.target.value } : item)))
            }
          />
          <input
            className="input h-8 flex-1 font-mono text-xs"
            value={row.value}
            placeholder={valuePlaceholder}
            onChange={event =>
              onChange(rows.map((item, i) => (i === index ? { ...item, value: event.target.value } : item)))
            }
          />
          {showEncode ? (
            <label className="flex shrink-0 items-center gap-1 text-[11px] text-subtle">
              <input
                type="checkbox"
                checked={row.encode !== false}
                onChange={event =>
                  onChange(rows.map((item, i) => (i === index ? { ...item, encode: event.target.checked } : item)))
                }
              />
              编码
            </label>
          ) : null}
          <button
            type="button"
            className="btn btn-xs btn-ghost"
            title="删除这一行"
            onClick={() => onChange(rows.filter((_, i) => i !== index))}
          >
            <IconTrash size={13} stroke={1.8} />
          </button>
        </div>
      ))}
      <div className="flex items-center gap-2">
        <button type="button" className="btn btn-xs" onClick={() => onChange([...rows, { ...EMPTY_ROW }])}>
          <IconPlus size={13} stroke={1.8} /> 添加一行
        </button>
        <button type="button" className="btn btn-xs btn-ghost" onClick={() => setBatchOpen(open => !open)}>
          批量添加
        </button>
      </div>
      {batchOpen ? (
        <div className="flex flex-col gap-1.5 rounded-[8px] border border-border p-2">
          <textarea
            className="input min-h-[90px] w-full font-mono text-[11px]"
            value={batchText}
            onChange={event => setBatchText(event.target.value)}
            placeholder={'参数名:参数值\nContent-Type:application/json\nauthorization:Bearer xxx'}
          />
          <div className="flex items-center gap-2">
            <button type="button" className="btn btn-xs btn-primary" onClick={applyBatch}>
              应用
            </button>
            <button type="button" className="btn btn-xs btn-ghost" onClick={() => setBatchOpen(false)}>
              取消
            </button>
            <span className="text-[11px] text-subtle">每行一条，重名以最后一条为准</span>
          </div>
        </div>
      ) : null}
    </div>
  )
}

/** 表单编辑器：form-data / urlencoded 的参数表，列与 v3 对齐 */
export function FormTable({ rows, onChange }: { rows: FormRow[]; onChange: (rows: FormRow[]) => void }) {
  const patch = (index: number, field: keyof FormRow, value: string) => {
    onChange(rows.map((row, i) => (i === index ? { ...row, [field]: value } : row)))
  }
  return (
    <div className="flex flex-col gap-1.5">
      <div className="overflow-hidden rounded-[8px] border border-border">
        <table className="gs-table">
          <thead>
            <tr>
              <th>参数名</th>
              <th>类型</th>
              <th>参数值</th>
              <th>说明</th>
              <th style={{ width: 40 }} />
            </tr>
          </thead>
          <tbody>
            {rows.map((row, index) => (
              <tr key={index}>
                <td>
                  <input
                    className="input h-7 w-full font-mono text-[11px]"
                    value={row.key}
                    onChange={event => patch(index, 'key', event.target.value)}
                  />
                </td>
                <td>
                  <Select
                    className="input h-7 text-[11px]"
                    value={row.type}
                    onChange={event => patch(index, 'type', event.target.value)}
                  >
                    {['string', 'integer', 'number', 'array', 'json'].map(item => (
                      <option key={item} value={item}>
                        {item}
                      </option>
                    ))}
                  </Select>
                </td>
                <td>
                  <input
                    className="input h-7 w-full font-mono text-[11px]"
                    value={row.value}
                    onChange={event => patch(index, 'value', event.target.value)}
                  />
                </td>
                <td>
                  <input
                    className="input h-7 w-full text-[11px]"
                    value={row.description}
                    onChange={event => patch(index, 'description', event.target.value)}
                  />
                </td>
                <td>
                  <button
                    type="button"
                    className="btn btn-xs btn-ghost"
                    title="删除这一行"
                    onClick={() => onChange(rows.filter((_, i) => i !== index))}
                  >
                    <IconTrash size={12} stroke={1.8} />
                  </button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <button type="button" className="btn btn-xs w-fit" onClick={() => onChange([...rows, { ...EMPTY_FORM_ROW }])}>
        <IconPlus size={13} stroke={1.8} /> 添加一行
      </button>
    </div>
  )
}

/** JSON 请求体的树形展开：对齐 v3 请求体里的「展开 json 子节点」 */
export function JsonTreeBody({ value }: { value: string }) {
  const [open, setOpen] = useState(false)
  if (!value.trim()) return null
  let parsed: unknown
  try {
    parsed = JSON.parse(value)
  } catch {
    return <p className="text-[11px] text-warning">当前内容不是合法 JSON，展开前请先格式化</p>
  }
  return (
    <div className="rounded-[8px] border border-border">
      <button
        type="button"
        className="flex w-full items-center gap-1 px-2 py-1 text-[11px] text-muted-fg"
        onClick={() => setOpen(current => !current)}
      >
        {open ? <IconChevronDown size={12} stroke={1.8} /> : <IconChevronRight size={12} stroke={1.8} />}
        <IconBraces size={12} stroke={1.8} /> JSON 子节点
      </button>
      {open ? (
        <div className="max-h-56 overflow-auto border-t border-border px-2 py-1.5 font-mono text-[11px]">
          <JsonNode value={parsed} name="" depth={0} />
        </div>
      ) : null}
    </div>
  )
}

/** 递归渲染 JSON 节点：只读展示，避免和左侧编辑器抢焦点 */
export function JsonNode({ value, name, depth }: { value: unknown; name: string; depth: number }) {
  const pad = { paddingLeft: `${depth * 12}px` }
  if (value === null || typeof value !== 'object') {
    return (
      <div style={pad} className="whitespace-pre-wrap break-all">
        <span className="text-muted-fg">{name ? `${name}: ` : ''}</span>
        <span>{JSON.stringify(value)}</span>
      </div>
    )
  }
  const entries = Array.isArray(value)
    ? value.map((item, index) => [String(index), item] as const)
    : Object.entries(value as Record<string, unknown>)
  return (
    <div>
      <div style={pad} className="text-muted-fg">
        {name ? `${name}: ` : ''}
        {Array.isArray(value) ? `[${entries.length}]` : `{${entries.length}}`}
      </div>
      {entries.map(([key, item]) => (
        <JsonNode key={key} value={item} name={key} depth={depth + 1} />
      ))}
    </div>
  )
}

/** 响应体展示：原文与 JSON 树两种视角，树里点节点即可复制 JSONPath */
export function ResponseBodyView({ body }: { body?: string }) {
  const [mode, setMode] = useState<'raw' | 'tree'>('raw')
  const [picked, setPicked] = useState('')
  const text = body ?? ''

  // 只有合法 JSON 才提供树视图：非 JSON 响应切过去只会看到解析失败的提示
  const isJSON = useMemo(() => {
    if (!text.trim()) return false
    try {
      JSON.parse(text)
      return true
    } catch {
      return false
    }
  }, [text])

  const copyPath = async (path: string) => {
    setPicked(path)
    try {
      await navigator.clipboard.writeText(path)
      toast.success(`已复制 ${path}`, { description: '可直接粘到断言或后置提取的 JSONPath' })
    } catch {
      toast.error('复制失败', { description: `路径是 ${path}，请手动选中复制` })
    }
  }

  return (
    <div className="flex flex-col gap-2">
      {isJSON ? (
        <div className="flex flex-wrap items-center gap-2">
          <div className="segmented w-fit">
            <button
              type="button"
              className={clsx(mode === 'raw' && 'is-active')}
              onClick={() => setMode('raw')}
            >
              原文
            </button>
            <button
              type="button"
              className={clsx(mode === 'tree' && 'is-active')}
              onClick={() => setMode('tree')}
            >
              JSON 树
            </button>
          </div>
          {mode === 'tree' ? (
            <span className="text-[11px] text-subtle">点任意节点复制它的 JSONPath</span>
          ) : null}
        </div>
      ) : null}
      {isJSON && mode === 'tree' ? (
        <JsonTree text={text} picked={picked} onPick={path => void copyPath(path)} maxHeight="46vh" />
      ) : (
        <pre className="whitespace-pre-wrap break-all rounded-[8px] border border-border bg-background p-2.5 font-mono text-[11px]">
          {prettyBody(text)}
        </pre>
      )}
    </div>
  )
}

/** 后置提取回显：配置了什么、本次调试算出来的值是多少 */
export function ExtractorList({
  extractors,
  results,
}: {
  extractors: CasePreviewExtractor[]
  results: CaseExtractorResult[]
}) {
  // 调试结果按变量名索引：配置项与结果一一对齐展示
  const byName = useMemo(() => {
    const map = new Map<string, CaseExtractorResult>()
    for (const item of results) {
      if (item.name) map.set(item.name, item)
    }
    return map
  }, [results])

  if (extractors.length === 0) {
    return (
      <Hint text="该接口没有配置后置提取器：在用例 YAML 的 apis[].extractors 里加一条后，这里会列出会提取哪些变量" />
    )
  }
  return (
    <div className="flex flex-col gap-2">
      <p className="text-[11px] text-subtle">
        调试会按同一套提取器算一遍变量值，但不写入变量表：下一次请求不会自动带上这些值
      </p>
      <div className="overflow-x-auto">
        <table className="gs-table">
          <thead>
            <tr>
              <th style={{ width: '20%' }}>变量名</th>
              <th style={{ width: '13%' }}>类型</th>
              <th style={{ width: '11%' }}>来源</th>
              <th>表达式</th>
              <th style={{ width: '24%' }}>本次取值</th>
            </tr>
          </thead>
          <tbody>
            {extractors.map(item => {
              const hit = byName.get(item.name)
              return (
                <tr key={item.name}>
                  <td className="font-mono text-[11px]">{item.name}</td>
                  <td>
                    <span className="badge badge-muted">{item.type || 'JSONPATH'}</span>
                  </td>
                  <td className="cell-muted">{item.source || 'response'}</td>
                  <td className="cell-muted">
                    <span className="block max-w-[320px] truncate font-mono text-[11px]">
                      {item.jsonpath || item.regex || item.header || '—'}
                    </span>
                  </td>
                  <td>
                    {hit?.error ? (
                      <span className="text-[11px] text-danger">{hit.error}</span>
                    ) : hit?.value !== undefined && hit.value !== '' ? (
                      <span className="block max-w-[280px] truncate font-mono text-[11px] text-success">
                        {hit.value}
                      </span>
                    ) : (
                      <span className="text-[11px] text-subtle">先执行一次查看取值</span>
                    )}
                  </td>
                </tr>
              )
            })}
          </tbody>
        </table>
      </div>
    </div>
  )
}

/** 前置 / 后置处理器面板：开关 + 会执行什么 + 本次执行结果 */
export function ProcessorPanel({
  phase,
  processors,
  runProcessors,
  onToggle,
  result,
  runScripts,
  onToggleScripts,
  scriptEngine,
  scriptSource,
}: {
  phase: 'pre' | 'post'
  processors: CasePreviewProcessor[]
  runProcessors: boolean
  onToggle: (value: boolean) => void
  result: CaseDebugResult | null
  /** 脚本钩子：同一个开关管前后置，阶段不同展示的源码不同 */
  runScripts: boolean
  onToggleScripts: (value: boolean) => void
  scriptEngine?: string
  scriptSource?: string
}) {
  const label = phase === 'pre' ? '前置' : '后置'
  const description =
    phase === 'pre'
      ? '前置处理器在请求发送前执行：查库取 token、查缓存补参数，产出的变量会渲染进本次请求的 URL / 头 / 体'
      : '后置处理器在响应返回后执行：把结果写回库、写缓存或投递消息队列'

  // 变量表只列真正有值的项：大用例的静态变量全列出来反而淹没有效信息
  const variables = useMemo(() => Object.entries(result?.variables ?? {}), [result])

  return (
    <div className="flex max-w-3xl flex-col gap-3">
      <p className="text-xs text-muted-fg">{description}</p>

      <label className="flex items-start gap-2 rounded-[8px] border border-border px-3 py-2">
        <input
          type="checkbox"
          className="mt-0.5 size-3.5 accent-[var(--primary)]"
          checked={runProcessors}
          onChange={event => onToggle(event.target.checked)}
        />
        <span className="flex flex-col gap-0.5">
          <span className="text-xs font-medium">调试时真实执行{label}处理器</span>
          <span className="text-[11px] text-subtle">
            打开后按压测同口径执行，会真实读写数据库 / 缓存 / 消息队列
          </span>
        </span>
      </label>

      {processors.length === 0 ? (
        <Hint
          text={`用例未配置${label}处理器；需要查库取 token 或落库留痕时，在用例 YAML 的 ${
            phase === 'pre' ? 'pre_processors' : 'post_processors'
          } 里配置`}
        />
      ) : (
        <div className="overflow-x-auto">
          <table className="gs-table">
            <thead>
              <tr>
                <th style={{ width: '22%' }}>名称</th>
                <th style={{ width: '10%' }}>类型</th>
                <th>语句</th>
                <th style={{ width: '16%' }}>输出变量</th>
                <th style={{ width: '10%' }}>失败策略</th>
              </tr>
            </thead>
            <tbody>
              {processors.map((item, index) => (
                <tr key={`${item.name ?? item.type}-${index}`}>
                  <td>{item.name || `${label}处理器 ${index + 1}`}</td>
                  <td>
                    <span className="badge badge-muted">{item.type || '—'}</span>
                  </td>
                  <td className="cell-muted">
                    <span className="block max-w-[360px] truncate font-mono text-[11px]" title={item.statement}>
                      {item.statement || '—'}
                    </span>
                  </td>
                  <td className="cell-muted">{item.output || '—'}</td>
                  <td className="cell-muted">{item.on_error === 'stop' ? 'stop' : 'continue'}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      {result?.processor_error ? (
        <p className="rounded-[8px] border border-border px-3 py-2 text-xs text-danger">
          处理器执行失败：{result.processor_error}
        </p>
      ) : null}

      {result?.processors_run ? (
        <div className="flex flex-col gap-1.5">
          <span className="text-[11px] text-muted-fg">
            上一次调试执行后的可用变量（{variables.length} 个）：
          </span>
          {variables.length === 0 ? (
            <span className="text-[11px] text-subtle">没有产出变量</span>
          ) : (
            <div className="overflow-hidden rounded-[8px] border border-border">
              <table className="gs-table">
                <thead>
                  <tr>
                    <th style={{ width: '32%' }}>变量名</th>
                    <th>值</th>
                  </tr>
                </thead>
                <tbody>
                  {variables.map(([key, value]) => (
                    <tr key={key}>
                      <td className="font-mono text-[11px]">{key}</td>
                      <td>
                        <span className="block max-w-[420px] truncate font-mono text-[11px] text-success">
                          {value}
                        </span>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </div>
      ) : null}

      {/* 脚本钩子：go-stress 支持 lua / js / go / exec 四类引擎，调试时按需真实执行 */}
      <div className="flex flex-col gap-2 rounded-[8px] border border-border p-3">
        <div className="flex items-center gap-2">
          <span className="text-xs font-medium">{label}脚本</span>
          <span className="badge badge-muted">
            {scriptEngine ? `引擎 ${scriptEngine}` : '未配置'}
          </span>
          {result?.scripts_run ? (
            <span className="text-[11px] text-success">
              本次已执行{result.script_engine ? `（${result.script_engine}）` : ''}
            </span>
          ) : null}
        </div>

        {scriptSource ? (
          <pre className="max-h-[220px] overflow-auto rounded-[6px] bg-muted p-2 font-mono text-[11px] leading-relaxed">
            {scriptSource}
          </pre>
        ) : (
          <p className="text-[11px] text-subtle">
            用例没有{label}脚本。脚本写在「编辑」页签的 YAML 里：script.request / script.response，
            引擎可选 lua / js / go / exec（exec 由外部命令执行，例如 python3）
          </p>
        )}

        <label className="flex items-start gap-2">
          <input
            type="checkbox"
            className="mt-0.5 size-3.5 accent-[var(--primary)]"
            checked={runScripts}
            onChange={event => onToggleScripts(event.target.checked)}
          />
          <span className="flex flex-col gap-0.5">
            <span className="text-xs font-medium">调试时执行脚本钩子</span>
            <span className="text-[11px] text-subtle">
              脚本会真实运行：能改写本次请求、读写变量，也可能有库表 / 外部调用等副作用
            </span>
          </span>
        </label>

        {result?.script_error ? (
          <p className="rounded-[8px] border border-border px-3 py-2 text-xs text-danger">
            脚本执行失败：{result.script_error}
          </p>
        ) : null}
      </div>
    </div>
  )
}

export function HeaderTable({
  headers,
  empty = '没有响应头',
}: {
  headers?: Record<string, string> | null
  empty?: string
}) {
  const entries = Object.entries(headers ?? {})
  if (entries.length === 0) return <p className="text-xs text-subtle">{empty}</p>
  return (
    <div className="overflow-hidden rounded-[8px] border border-border">
      <table className="gs-table">
        <tbody>
          {entries.map(([key, value]) => (
            <tr key={key}>
              <td className="w-48 font-mono text-[11px] text-subtle">{key}</td>
              <td className="break-all font-mono text-[11px]">{value}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  )
}

export function FieldLabel({ label, children }: { label: string; children: ReactNode }) {
  return (
    <label className="flex flex-col gap-1 text-xs text-muted-fg">
      <span>{label}</span>
      {children}
    </label>
  )
}

export function Hint({ text }: { text: string }) {
  return <p className="rounded-[8px] border border-dashed border-border p-3 text-xs text-subtle">{text}</p>
}

/** 状态码配色：2xx 通过、3xx 提示、其余按失败看待 */
export function SaveCaseDialog({
  open,
  defaultName,
  folders,
  pending,
  onClose,
  onSubmit,
}: {
  open: boolean
  defaultName: string
  folders: Folder[]
  pending: boolean
  onClose: () => void
  onSubmit: (options: { name: string; folderId: string; concurrency: number; requests: number }) => void
}) {
  const [name, setName] = useState(defaultName)
  const [folderId, setFolderId] = useState('')
  const [concurrency, setConcurrency] = useState('10')
  const [requests, setRequests] = useState('100')

  // 每次打开都用当前接口名回填：上一次改过的名字不该带到另一个接口
  useEffect(() => {
    if (!open) return
    setName(defaultName)
    setFolderId('')
    setConcurrency('10')
    setRequests('100')
  }, [open, defaultName])

  const concurrencyValue = Number(concurrency)
  const requestsValue = Number(requests)

  return (
    <Drawer
      open={open}
      width={560}
      title="保存为新用例"
      subtitle="把这次调试好的接口直接存成用例，后续可继续编排与压测"
      onClose={onClose}
      footer={
        <div className="ml-auto flex gap-2">
          <button type="button" className="btn btn-sm" onClick={onClose}>
            取消
          </button>
          <button
            type="button"
            className="btn btn-sm btn-primary"
            disabled={pending || !name.trim()}
            onClick={() =>
              onSubmit({
                name: name.trim(),
                folderId,
                concurrency: Number.isFinite(concurrencyValue) && concurrencyValue > 0 ? concurrencyValue : 10,
                requests: Number.isFinite(requestsValue) && requestsValue > 0 ? requestsValue : 100,
              })
            }
          >
            {pending ? '保存中…' : '保存'}
          </button>
        </div>
      }
    >
      <div className="flex flex-col gap-3">
        <p className="text-xs text-muted-fg">
          按当前调试参数生成一份只含该接口的用例，之后可在用例库里继续编辑或压测
        </p>
        <FieldLabel label="用例名称">
          <input className="input" value={name} onChange={event => setName(event.target.value)} />
        </FieldLabel>
        <FieldLabel label="所属目录">
          <Select className="input" value={folderId} onChange={event => setFolderId(event.target.value)}>
            <option value="">未分组</option>
            {folders.map(folder => (
              <option key={folder.id} value={folder.id}>
                {folder.path}
              </option>
            ))}
          </Select>
        </FieldLabel>
        <div className="grid gap-2 sm:grid-cols-2">
          <FieldLabel label="并发">
            <input
              className="input"
              value={concurrency}
              inputMode="numeric"
              onChange={event => setConcurrency(event.target.value)}
            />
          </FieldLabel>
          <FieldLabel label="每并发请求数">
            <input
              className="input"
              value={requests}
              inputMode="numeric"
              onChange={event => setRequests(event.target.value)}
            />
          </FieldLabel>
        </div>
      </div>
    </Drawer>
  )
}
