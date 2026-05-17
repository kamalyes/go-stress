/**
 * 积木检查器的可复用字段编辑器
 *
 * 请求头、变量、提取器、处理器、脚本钩子、断言与混沌配置在这里统一维护，
 * 让 HTTP 节点与独立动作节点复用同一套表单，避免两处字段口径漂移。
 *
 * [EN] Reusable inspector field editors shared by request nodes and standalone action nodes.
 */
import { Select } from '@/components/select'
import { useEffect, useState, type ReactNode } from 'react'
import { IconPlus, IconTrash } from '@tabler/icons-react'
import { Field } from '@/components/ui'
import { KVTable, type KVRow } from '@/components/kv-table'
import { VerifyRulesEditor } from '@/components/verify-rules'
import { TemplateInput, TemplateTextarea } from '@/components/template-input'
import type { VerifyRule } from '@/lib/api'
import type {
  V1FlowChaosConfig,
  V1FlowExtractorConfig,
  V1FlowProcessorConfig,
  V1FlowScriptConfig,
  V1FlowThinkTimeConfig,
  V1FlowTransformConfig,
  V1FlowVariable,
  V1FlowVerifyConfig,
} from '@/lib/api/business'
import { textToValue, valueToText } from './flow-utils'

export function EditorSection({
  title,
  hint,
  extra,
  children,
}: {
  title: string
  hint?: string
  extra?: ReactNode
  children: ReactNode
}) {
  return (
    <section className="flex flex-col gap-2.5 border-b border-border px-3 py-3 last:border-b-0">
      <div className="flex items-center justify-between gap-2">
        <h4 className="text-[12px] font-semibold text-foreground">{title}</h4>
        {extra}
      </div>
      {hint ? <p className="text-[11px] leading-relaxed text-subtle">{hint}</p> : null}
      {children}
    </section>
  )
}

/* ---------- 键值（请求头 / metadata / 环境变量） ---------- */

function recordToRows(record: Record<string, string> | undefined): KVRow[] {
  return Object.entries(record ?? {}).map(([key, value]) => ({ key, value, description: '' }))
}

function rowsToRecord(rows: KVRow[]): Record<string, string> {
  const record: Record<string, string> = {}
  for (const row of rows) {
    const key = row.key.trim()
    if (key) record[key] = row.value
  }
  return record
}

export function RecordEditor({
  value,
  onChange,
  keyPlaceholder = '名称',
  valuePlaceholder = '值',
  emptyHint = '暂无内容，点下面「添加一行」',
  templateValues = false,
  variables,
}: {
  value: Record<string, string> | undefined
  onChange: (next: Record<string, string>) => void
  keyPlaceholder?: string
  valuePlaceholder?: string
  emptyHint?: string
  /** 值列启用模板函数补全 */
  templateValues?: boolean
  variables?: string[]
}) {
  return (
    <KVTable
      rows={recordToRows(value)}
      onChange={rows => onChange(rowsToRecord(rows))}
      withDescription={false}
      keyPlaceholder={keyPlaceholder}
      valuePlaceholder={valuePlaceholder}
      emptyHint={emptyHint}
      templateValues={templateValues}
      variables={variables}
    />
  )
}

/* ---------- 字符串列表 ---------- */

export function StringListEditor({
  items,
  onChange,
  placeholder = '输入一项',
  addLabel = '添加一项',
}: {
  items: string[] | undefined
  onChange: (next: string[]) => void
  placeholder?: string
  addLabel?: string
}) {
  const list = items ?? []
  const patch = (index: number, value: string) => {
    onChange(list.map((item, i) => (i === index ? value : item)))
  }
  return (
    <div className="flex flex-col gap-1.5">
      {list.map((item, index) => (
        <div key={index} className="flex items-center gap-1.5">
          <input
            className="input h-7 min-w-0 flex-1 font-mono text-[11px]"
            value={item}
            placeholder={placeholder}
            onChange={event => patch(index, event.target.value)}
          />
          <button
            type="button"
            className="btn btn-xs btn-ghost"
            title="移除"
            onClick={() => onChange(list.filter((_, i) => i !== index))}
          >
            <IconTrash size={12} stroke={1.8} />
          </button>
        </div>
      ))}
      <button
        type="button"
        className="btn btn-xs w-fit"
        onClick={() => onChange([...list, ''])}
      >
        <IconPlus size={12} stroke={1.8} /> {addLabel}
      </button>
    </div>
  )
}

/* ---------- 任意 JSON 值（变量值 / 转换函数参数） ---------- */

function JsonValueInput({
  value,
  onChange,
  placeholder = '值（按 JSON 解析，非法则按字符串）',
}: {
  value: unknown
  onChange: (next: unknown) => void
  placeholder?: string
}) {
  const [text, setText] = useState(valueToText(value))
  useEffect(() => {
    const parsed = textToValue(text)
    if (JSON.stringify(parsed) !== JSON.stringify(value)) {
      setText(valueToText(value))
    }
    // 只跟随外部值变化，输入过程中不重置光标
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [value])
  return (
    <input
      className="input h-7 min-w-0 flex-1 font-mono text-[11px]"
      value={text}
      placeholder={placeholder}
      onChange={event => {
        setText(event.target.value)
        onChange(textToValue(event.target.value))
      }}
    />
  )
}

/* ---------- 流程变量 / SET_VARIABLE ---------- */

export function VariablesEditor({
  variables,
  onChange,
  addLabel = '添加变量',
  template = false,
  templateVariables,
}: {
  variables: V1FlowVariable[] | undefined
  onChange: (next: V1FlowVariable[]) => void
  addLabel?: string
  /** 值输入启用模板函数补全（环境变量等字符串变量使用） */
  template?: boolean
  templateVariables?: string[]
}) {
  const list = variables ?? []
  const patch = (index: number, part: Partial<V1FlowVariable>) => {
    onChange(list.map((item, i) => (i === index ? { ...item, ...part } : item)))
  }
  return (
    <div className="flex flex-col gap-1.5">
      {list.length === 0 ? (
        <p className="rounded-[8px] border border-dashed border-border px-2.5 py-2 text-[11px] text-subtle">
          还没有变量：在 URL、请求头、请求体或条件里用 {'{{.name}}'} 引用
        </p>
      ) : null}
      {list.map((item, index) => (
        <div key={index} className="flex items-center gap-1.5">
          <input
            className="input h-7 w-[38%] shrink-0 font-mono text-[11px]"
            value={item.name ?? ''}
            placeholder="变量名"
            onChange={event => patch(index, { name: event.target.value })}
          />
          {template ? (
            <TemplateInput
              className="input h-7 min-w-0 flex-1 font-mono text-[11px]"
              value={valueToText(item.value)}
              onChange={value => patch(index, { value })}
              variables={templateVariables}
              placeholder="值，支持 {{randomInt 1 100}}"
              mono
            />
          ) : (
            <JsonValueInput value={item.value} onChange={value => patch(index, { value })} />
          )}
          <button
            type="button"
            className="btn btn-xs btn-ghost"
            title="移除变量"
            onClick={() => onChange(list.filter((_, i) => i !== index))}
          >
            <IconTrash size={12} stroke={1.8} />
          </button>
        </div>
      ))}
      <button
        type="button"
        className="btn btn-xs w-fit"
        onClick={() => onChange([...list, { name: '', value: '' }])}
      >
        <IconPlus size={12} stroke={1.8} /> {addLabel}
      </button>
    </div>
  )
}

/* ---------- 思考时间 ---------- */

export function ThinkTimeEditor({
  value,
  onChange,
  variables,
}: {
  value: V1FlowThinkTimeConfig | undefined
  onChange: (next: V1FlowThinkTimeConfig | undefined) => void
  variables: string[]
}) {
  const current = value ?? {}
  const patch = (part: Partial<V1FlowThinkTimeConfig>) => {
    onChange({ ...current, ...part })
  }
  return (
    <div className="flex flex-col gap-2">
      <div className="grid grid-cols-2 gap-2">
        <Field label="分布">
          <Select
            className="input h-8"
            value={current.type || 'constant'}
            onChange={event => patch({ type: event.target.value })}
          >
            <option value="constant">constant 固定</option>
            <option value="uniform">uniform 均匀随机</option>
            <option value="gaussian">gaussian 正态分布</option>
          </Select>
        </Field>
        <Field label="基础延迟">
          <TemplateInput
            value={current.delay ?? ''}
            onChange={next => patch({ delay: next })}
            placeholder="例如 500ms / 1s"
            variables={variables}
            mono
          />
        </Field>
      </div>
      {current.type === 'uniform' ? (
        <Field label="随机区间上界">
          <TemplateInput
            value={current.range ?? ''}
            onChange={next => patch({ range: next })}
            placeholder="例如 2s"
            variables={variables}
            mono
          />
        </Field>
      ) : null}
      {current.type === 'gaussian' ? (
        <Field label="标准差">
          <TemplateInput
            value={current.deviation ?? ''}
            onChange={next => patch({ deviation: next })}
            placeholder="例如 200ms"
            variables={variables}
            mono
          />
        </Field>
      ) : null}
      {value ? (
        <button type="button" className="btn btn-xs w-fit btn-ghost" onClick={() => onChange(undefined)}>
          清除思考时间
        </button>
      ) : null}
    </div>
  )
}

/* ---------- 断言规则 ---------- */

export function VerifyEditor({
  rules,
  onChange,
}: {
  rules: V1FlowVerifyConfig[] | undefined
  onChange: (next: V1FlowVerifyConfig[]) => void
}) {
  return (
    <VerifyRulesEditor
      rules={(rules ?? []) as unknown as VerifyRule[]}
      onChange={next => onChange(next as unknown as V1FlowVerifyConfig[])}
    />
  )
}

/* ---------- 提取器 ---------- */

const EXTRACTOR_TYPES = ['jsonpath', 'regex', 'boundary', 'header', 'expression']

function TransformsEditor({
  transforms,
  onChange,
}: {
  transforms: V1FlowTransformConfig[] | undefined
  onChange: (next: V1FlowTransformConfig[]) => void
}) {
  const list = transforms ?? []
  const patch = (index: number, part: Partial<V1FlowTransformConfig>) => {
    onChange(list.map((item, i) => (i === index ? { ...item, ...part } : item)))
  }
  return (
    <div className="flex flex-col gap-1.5 rounded-[8px] border border-dashed border-border p-2">
      <span className="text-[11px] text-subtle">数据转换管道（按顺序执行）</span>
      {list.map((item, index) => (
        <div key={index} className="flex items-center gap-1.5">
          <input
            className="input h-7 w-24 shrink-0 font-mono text-[11px]"
            value={item.function ?? ''}
            placeholder="函数名"
            onChange={event => patch(index, { function: event.target.value })}
          />
          <input
            className="input h-7 min-w-0 flex-1 font-mono text-[11px]"
            value={item.template ?? ''}
            placeholder="模板，如 {{.token|trim}}"
            onChange={event => patch(index, { template: event.target.value })}
          />
          <button
            type="button"
            className="btn btn-xs btn-ghost"
            title="移除转换"
            onClick={() => onChange(list.filter((_, i) => i !== index))}
          >
            <IconTrash size={12} stroke={1.8} />
          </button>
        </div>
      ))}
      <button
        type="button"
        className="btn btn-xs w-fit"
        onClick={() => onChange([...list, { function: '', template: '' }])}
      >
        <IconPlus size={12} stroke={1.8} /> 添加转换
      </button>
    </div>
  )
}

export function ExtractorFields({
  value,
  onChange,
  variables,
}: {
  value: V1FlowExtractorConfig
  onChange: (next: V1FlowExtractorConfig) => void
  variables: string[]
}) {
  const patch = (part: Partial<V1FlowExtractorConfig>) => onChange({ ...value, ...part })
  const type = (value.type || 'jsonpath').toLowerCase()
  return (
    <div className="flex flex-col gap-2">
      <div className="grid grid-cols-2 gap-2">
        <Field label="变量名" required>
          <TemplateInput
            value={value.name ?? ''}
            onChange={next => patch({ name: next })}
            placeholder="提取到哪个变量"
            variables={variables}
            mono
          />
        </Field>
        <Field label="提取来源">
          <Select
            className="input h-8"
            value={value.source || 'response'}
            onChange={event => patch({ source: event.target.value })}
          >
            <option value="response">response 响应</option>
            <option value="request">request 请求</option>
          </Select>
        </Field>
        <Field label="提取方式">
          <Select className="input h-8" value={type} onChange={event => patch({ type: event.target.value })}>
            {EXTRACTOR_TYPES.map(item => (
              <option key={item} value={item}>
                {item.toUpperCase()}
              </option>
            ))}
          </Select>
        </Field>
        {type === 'jsonpath' ? (
          <Field label="JSONPath">
            <input
              className="input h-8 font-mono text-[11px]"
              value={value.jsonpath ?? ''}
              placeholder="$.data.token"
              onChange={event => patch({ jsonpath: event.target.value })}
            />
          </Field>
        ) : null}
      </div>
      {type === 'regex' ? (
        <Field label="正则表达式">
          <input
            className="input h-8 font-mono text-[11px]"
            value={value.regex ?? ''}
            placeholder={'"token":"(.*?)"'}
            onChange={event => patch({ regex: event.target.value })}
          />
        </Field>
      ) : null}
      {type === 'boundary' ? (
        <div className="grid grid-cols-2 gap-2">
          <Field label="左边界">
            <input
              className="input h-8 font-mono text-[11px]"
              value={value.left_boundary ?? ''}
              placeholder='例如 "token":"'
              onChange={event => patch({ left_boundary: event.target.value })}
            />
          </Field>
          <Field label="右边界">
            <input
              className="input h-8 font-mono text-[11px]"
              value={value.right_boundary ?? ''}
              placeholder='例如 "'
              onChange={event => patch({ right_boundary: event.target.value })}
            />
          </Field>
        </div>
      ) : null}
      {type === 'header' ? (
        <Field label="响应头名称">
          <input
            className="input h-8 font-mono text-[11px]"
            value={value.header ?? ''}
            placeholder="X-Token"
            onChange={event => patch({ header: event.target.value })}
          />
        </Field>
      ) : null}
      {type === 'expression' ? (
        <Field label="表达式模板">
          <input
            className="input h-8 font-mono text-[11px]"
            value={value.expression ?? ''}
            placeholder="{{.response.body.id}}"
            onChange={event => patch({ expression: event.target.value })}
          />
        </Field>
      ) : null}
      <div className="grid grid-cols-2 gap-2">
        {type === 'regex' || type === 'boundary' ? (
          <Field label="第几次匹配">
            <input
              className="input h-8"
              type="number"
              min={0}
              value={value.match_number ?? 0}
              onChange={event => patch({ match_number: Number(event.target.value) || 0 })}
            />
          </Field>
        ) : null}
        <Field label="失败默认值">
          <TemplateInput
            value={value.default ?? ''}
            onChange={next => patch({ default: next })}
            placeholder="提取失败时使用"
            variables={variables}
            mono
          />
        </Field>
      </div>
      <TransformsEditor
        transforms={value.transforms}
        onChange={transforms => patch({ transforms })}
      />
    </div>
  )
}

export function ExtractorsEditor({
  extractors,
  onChange,
  variables,
}: {
  extractors: V1FlowExtractorConfig[] | undefined
  onChange: (next: V1FlowExtractorConfig[]) => void
  variables: string[]
}) {
  const list = extractors ?? []
  const patch = (index: number, next: V1FlowExtractorConfig) => {
    onChange(list.map((item, i) => (i === index ? next : item)))
  }
  return (
    <div className="flex flex-col gap-2">
      {list.length === 0 ? (
        <p className="rounded-[8px] border border-dashed border-border px-2.5 py-2 text-[11px] text-subtle">
          还没有提取器：从响应里提取 token 等变量，供后续节点用 {'{{.变量名}}'} 引用
        </p>
      ) : null}
      {list.map((item, index) => (
        <div key={index} className="rounded-[8px] border border-border bg-background p-2.5">
          <div className="mb-2 flex items-center justify-between">
            <span className="text-[11px] font-medium text-muted-fg">提取器 {index + 1}</span>
            <button
              type="button"
              className="btn btn-xs btn-ghost"
              title="移除提取器"
              onClick={() => onChange(list.filter((_, i) => i !== index))}
            >
              <IconTrash size={12} stroke={1.8} />
            </button>
          </div>
          <ExtractorFields value={item} onChange={next => patch(index, next)} variables={variables} />
        </div>
      ))}
      <button
        type="button"
        className="btn btn-xs w-fit"
        onClick={() =>
          onChange([
            ...list,
            { name: '', source: 'response', type: 'jsonpath', jsonpath: '$.data' },
          ])
        }
      >
        <IconPlus size={12} stroke={1.8} /> 添加提取器
      </button>
    </div>
  )
}

/* ---------- 前后置处理器（SQL / Redis / Kafka） ---------- */

export function ProcessorsEditor({
  processors,
  onChange,
  variables,
}: {
  processors: V1FlowProcessorConfig[] | undefined
  onChange: (next: V1FlowProcessorConfig[]) => void
  variables: string[]
}) {
  const list = processors ?? []
  const patch = (index: number, part: Partial<V1FlowProcessorConfig>) => {
    onChange(list.map((item, i) => (i === index ? { ...item, ...part } : item)))
  }
  return (
    <div className="flex flex-col gap-2">
      {list.length === 0 ? (
        <p className="rounded-[8px] border border-dashed border-border px-2.5 py-2 text-[11px] text-subtle">
          还没有处理器：可连接 SQL / Redis / Kafka 读写数据并把结果写入变量
        </p>
      ) : null}
      {list.map((item, index) => {
        const type = (item.type || 'sql').toLowerCase()
        return (
          <div key={index} className="flex flex-col gap-2 rounded-[8px] border border-border bg-background p-2.5">
            <div className="flex items-center justify-between">
              <span className="text-[11px] font-medium text-muted-fg">处理器 {index + 1}</span>
              <button
                type="button"
                className="btn btn-xs btn-ghost"
                title="移除处理器"
                onClick={() => onChange(list.filter((_, i) => i !== index))}
              >
                <IconTrash size={12} stroke={1.8} />
              </button>
            </div>
            <div className="grid grid-cols-2 gap-2">
              <Field label="名称">
                <TemplateInput
                  value={item.name ?? ''}
                  onChange={next => patch(index, { name: next })}
                  placeholder="处理器名称"
                  variables={variables}
                />
              </Field>
              <Field label="类型">
                <Select
                  className="input h-8"
                  value={type}
                  onChange={event => patch(index, { type: event.target.value })}
                >
                  <option value="sql">sql</option>
                  <option value="redis">redis</option>
                  <option value="kafka">kafka</option>
                </Select>
              </Field>
              <Field label="数据源连接名">
                <TemplateInput
                  value={item.connection ?? ''}
                  onChange={next => patch(index, { connection: next })}
                  placeholder="connections 里的键"
                  variables={variables}
                  mono
                />
              </Field>
              <Field label="输出变量">
                <TemplateInput
                  value={item.output ?? ''}
                  onChange={next => patch(index, { output: next })}
                  placeholder="结果写入哪个变量"
                  variables={variables}
                  mono
                />
              </Field>
            </div>
            {type === 'sql' ? (
              <>
                <Field label="SQL 语句">
                  <TemplateTextarea
                    value={item.query ?? ''}
                    onChange={next => patch(index, { query: next })}
                    placeholder="SELECT id FROM orders LIMIT 1"
                    variables={variables}
                    rows={3}
                    mono
                  />
                </Field>
                <Field label="最大行数">
                  <input
                    className="input h-8"
                    type="number"
                    min={0}
                    value={item.max_rows ?? 0}
                    onChange={event => patch(index, { max_rows: Number(event.target.value) || 0 })}
                  />
                </Field>
              </>
            ) : null}
            {type === 'redis' ? (
              <>
                <Field label="Redis 命令">
                  <TemplateInput
                    value={item.command ?? ''}
                    onChange={next => patch(index, { command: next })}
                    placeholder="GET / SET / HGET"
                    variables={variables}
                    mono
                  />
                </Field>
                <Field label="命令参数">
                  <StringListEditor
                    items={item.args}
                    onChange={args => patch(index, { args })}
                    placeholder="参数，支持 {{.变量}}"
                    addLabel="添加参数"
                  />
                </Field>
              </>
            ) : null}
            {type === 'kafka' ? (
              <div className="grid grid-cols-2 gap-2">
                <Field label="模式">
                  <Select
                    className="input h-8"
                    value={item.mode || 'produce'}
                    onChange={event => patch(index, { mode: event.target.value })}
                  >
                    <option value="produce">produce 生产</option>
                    <option value="consume">consume 消费</option>
                  </Select>
                </Field>
                <Field label="Topic">
                  <TemplateInput
                    value={item.topic ?? ''}
                    onChange={next => patch(index, { topic: next })}
                    placeholder="topic 名称"
                    variables={variables}
                    mono
                  />
                </Field>
                <Field label="消息键">
                  <TemplateInput
                    value={item.key ?? ''}
                    onChange={next => patch(index, { key: next })}
                    placeholder="key"
                    variables={variables}
                    mono
                  />
                </Field>
                <Field label="消息体">
                  <TemplateInput
                    value={item.value ?? ''}
                    onChange={next => patch(index, { value: next })}
                    placeholder="消息体"
                    variables={variables}
                    mono
                  />
                </Field>
                <Field label="消费条数">
                  <input
                    className="input h-8"
                    type="number"
                    min={0}
                    value={item.read_count ?? 0}
                    onChange={event => patch(index, { read_count: Number(event.target.value) || 0 })}
                  />
                </Field>
              </div>
            ) : null}
            <div className="grid grid-cols-2 gap-2">
              <Field label="超时">
                <input
                  className="input h-8 font-mono text-[11px]"
                  value={item.timeout ?? ''}
                  placeholder="例如 3s"
                  onChange={event => patch(index, { timeout: event.target.value })}
                />
              </Field>
              <Field label="失败策略">
                <Select
                  className="input h-8"
                  value={item.on_error || ''}
                  onChange={event => patch(index, { on_error: event.target.value })}
                >
                  <option value="">默认（记录错误并继续）</option>
                  <option value="fail">fail 中断步骤</option>
                  <option value="ignore">ignore 忽略</option>
                </Select>
              </Field>
            </div>
            <label className="flex items-center gap-2 text-[11px] text-muted-fg">
              <input
                type="checkbox"
                className="size-3.5 accent-[var(--primary)]"
                checked={item.enabled !== false}
                onChange={event => patch(index, { enabled: event.target.checked })}
              />
              启用该处理器
            </label>
          </div>
        )
      })}
      <button
        type="button"
        className="btn btn-xs w-fit"
        onClick={() => onChange([...list, { type: 'sql', enabled: true }])}
      >
        <IconPlus size={12} stroke={1.8} /> 添加处理器
      </button>
    </div>
  )
}

/* ---------- 脚本钩子 ---------- */

export function ScriptFields({
  value,
  onChange,
  variables,
}: {
  value: V1FlowScriptConfig
  onChange: (next: V1FlowScriptConfig) => void
  variables: string[]
}) {
  const patch = (part: Partial<V1FlowScriptConfig>) => onChange({ ...value, ...part })
  const exec = value.exec ?? { command: [], env: {} }
  return (
    <div className="flex flex-col gap-2">
      <div className="grid grid-cols-2 gap-2">
        <Field label="脚本引擎">
          <input
            className="input h-8 font-mono text-[11px]"
            value={value.engine ?? ''}
            placeholder="go / lua / js"
            onChange={event => patch({ engine: event.target.value })}
          />
        </Field>
        <Field label="超时">
          <input
            className="input h-8 font-mono text-[11px]"
            value={value.timeout ?? ''}
            placeholder="例如 2s"
            onChange={event => patch({ timeout: event.target.value })}
          />
        </Field>
      </div>
      <Field label="请求钩子脚本" hint="发请求前执行，可改写请求变量">
        <TemplateTextarea
          value={value.request ?? ''}
          onChange={next => patch({ request: next })}
          placeholder="脚本内容"
          variables={variables}
          rows={3}
          mono
        />
      </Field>
      <Field label="响应钩子脚本" hint="收到响应后执行，可断言或写入变量">
        <TemplateTextarea
          value={value.response ?? ''}
          onChange={next => patch({ response: next })}
          placeholder="脚本内容"
          variables={variables}
          rows={3}
          mono
        />
      </Field>
      <div className="grid grid-cols-2 gap-2">
        <Field label="请求脚本文件">
          <input
            className="input h-8 font-mono text-[11px]"
            value={value.file ?? ''}
            placeholder="相对路径"
            onChange={event => patch({ file: event.target.value })}
          />
        </Field>
        <Field label="响应脚本文件">
          <input
            className="input h-8 font-mono text-[11px]"
            value={value.response_file ?? ''}
            placeholder="相对路径"
            onChange={event => patch({ response_file: event.target.value })}
          />
        </Field>
        <Field label="定时脚本间隔">
          <input
            className="input h-8 font-mono text-[11px]"
            value={value.tick ?? ''}
            placeholder="例如 1s"
            onChange={event => patch({ tick: event.target.value })}
          />
        </Field>
        <Field label="定时脚本文件">
          <input
            className="input h-8 font-mono text-[11px]"
            value={value.on_tick_file ?? ''}
            placeholder="相对路径"
            onChange={event => patch({ on_tick_file: event.target.value })}
          />
        </Field>
      </div>
      <Field label="定时脚本内容">
        <TemplateTextarea
          value={value.on_tick ?? ''}
          onChange={next => patch({ on_tick: next })}
          placeholder="按 tick 间隔执行"
          variables={variables}
          rows={2}
          mono
        />
      </Field>
      <Field label="外部命令（每行一个参数）" hint="配置后作为外部命令脚本执行">
        <div className="flex flex-col gap-1.5">
          {exec.command?.map((line, index) => (
            <div key={index} className="flex items-center gap-1.5">
              <input
                className="input h-7 min-w-0 flex-1 font-mono text-[11px]"
                value={line}
                onChange={event =>
                  patch({
                    exec: {
                      ...exec,
                      command: (exec.command ?? []).map((item, i) => (i === index ? event.target.value : item)),
                    },
                  })
                }
              />
              <button
                type="button"
                className="btn btn-xs btn-ghost"
                onClick={() =>
                  patch({
                    exec: { ...exec, command: (exec.command ?? []).filter((_, i) => i !== index) },
                  })
                }
              >
                <IconTrash size={12} stroke={1.8} />
              </button>
            </div>
          ))}
          <button
            type="button"
            className="btn btn-xs w-fit"
            onClick={() =>
              patch({ exec: { ...exec, command: [...(exec.command ?? []), ''] } })
            }
          >
            <IconPlus size={12} stroke={1.8} /> 添加命令参数
          </button>
        </div>
      </Field>
      <Field label="外部命令环境变量">
        <RecordEditor
          value={exec.env}
          onChange={env => patch({ exec: { ...exec, env } })}
          keyPlaceholder="变量名"
          valuePlaceholder="值"
          emptyHint="无环境变量"
        />
      </Field>
    </div>
  )
}

/* ---------- 混沌注入 ---------- */

export function ChaosFields({
  value,
  onChange,
}: {
  value: V1FlowChaosConfig
  onChange: (next: V1FlowChaosConfig) => void
}) {
  const patch = (part: Partial<V1FlowChaosConfig>) => onChange({ ...value, ...part })
  return (
    <div className="flex flex-col gap-2">
      <label className="flex items-center gap-2 text-xs text-muted-fg">
        <input
          type="checkbox"
          className="size-3.5 accent-[var(--primary)]"
          checked={value.enabled ?? false}
          onChange={event => patch({ enabled: event.target.checked })}
        />
        启用混沌注入
      </label>
      <div className="grid grid-cols-2 gap-2">
        <Field label="延迟基准" hint="如 100ms">
          <input
            className="input h-8 font-mono text-[11px]"
            value={value.latency ?? ''}
            placeholder="0s"
            onChange={event => patch({ latency: event.target.value })}
          />
        </Field>
        <Field label="延迟抖动">
          <input
            className="input h-8 font-mono text-[11px]"
            value={value.jitter ?? ''}
            placeholder="0s"
            onChange={event => patch({ jitter: event.target.value })}
          />
        </Field>
        <Field label="错误注入概率 (0-1)">
          <input
            className="input h-8"
            type="number"
            min={0}
            max={1}
            step={0.05}
            value={value.error_rate ?? 0}
            onChange={event => patch({ error_rate: Number(event.target.value) || 0 })}
          />
        </Field>
        <Field label="连接中断概率 (0-1)">
          <input
            className="input h-8"
            type="number"
            min={0}
            max={1}
            step={0.05}
            value={value.drop_rate ?? 0}
            onChange={event => patch({ drop_rate: Number(event.target.value) || 0 })}
          />
        </Field>
      </div>
      <Field label="注入错误文案">
        <input
          className="input h-8"
          value={value.error_message ?? ''}
          placeholder="例如 injected chaos error"
          onChange={event => patch({ error_message: event.target.value })}
        />
      </Field>
    </div>
  )
}
