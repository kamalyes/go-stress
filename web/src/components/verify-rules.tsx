/**
 * 断言规则编辑器（通用组件）
 *
 * 对齐 MeterSphere v3 的断言：状态码、响应头、响应体（JSONPath / 包含 / 正则）、
 * 响应时间、响应大小。规则结构直接对应后端 config.VerifyConfig，保存后任务与调试
 * 都按同一套规则校验，不会出现「调试通过、任务失败」。
 *
 * 数值类断言（状态码 / 响应时间 / 响应大小 / 长度）的期望值必须是数字：
 * 后端按 float64 读取，写成字符串会被判成「类型错误」。
 */
import { Select } from '@/components/select'
import { useState } from 'react'
import { IconPlus, IconTrash } from '@tabler/icons-react'
import clsx from 'clsx'
import { JsonTree } from '@/components/json-tree'
import type { VerifyRule } from '@/lib/api'

/** 操作符：值直接对应后端 validator 的规则名 */
type OperatorOption = { value: string; label: string }

const NUMERIC_OPS: OperatorOption[] = [
  { value: 'eq', label: '等于' },
  { value: 'ne', label: '不等于' },
  { value: 'gt', label: '大于' },
  { value: 'gte', label: '大于等于' },
  { value: 'lt', label: '小于' },
  { value: 'lte', label: '小于等于' },
]

const STRING_OPS: OperatorOption[] = [
  { value: 'eq', label: '等于' },
  { value: 'ne', label: '不等于' },
  { value: 'contains', label: '包含' },
  { value: 'has_prefix', label: '以…开头' },
  { value: 'has_suffix', label: '以…结尾' },
  { value: 'regex', label: '正则匹配' },
]

/** 期望值控件的形态 */
type ExpectKind = 'none' | 'number' | 'text' | 'json'

interface RuleTypeDef {
  value: string
  label: string
  /** 表达式字段：JSONPath 或响应头名；不填表示该类型没有表达式 */
  expr?: { label: string; placeholder: string }
  operators: OperatorOption[]
  defaultOperator?: string
  expectKind: ExpectKind
  expectPlaceholder?: string
}

/** 断言类型清单：顺序按使用频率排，状态码永远排第一 */
const RULE_TYPES: RuleTypeDef[] = [
  {
    value: 'STATUS_CODE',
    label: '状态码',
    operators: NUMERIC_OPS,
    defaultOperator: 'eq',
    expectKind: 'number',
    expectPlaceholder: '200',
  },
  {
    value: 'JSONPATH',
    label: '响应体 JSONPath',
    expr: { label: 'JSONPath', placeholder: '$.data.token' },
    operators: STRING_OPS,
    defaultOperator: 'eq',
    expectKind: 'text',
    expectPlaceholder: '期望值',
  },
  {
    value: 'HEADER',
    label: '响应头',
    expr: { label: '响应头名', placeholder: 'Content-Type' },
    operators: STRING_OPS,
    defaultOperator: 'contains',
    expectKind: 'text',
    expectPlaceholder: 'application/json',
  },
  {
    value: 'RESPONSE_TIME',
    label: '响应时间 (ms)',
    operators: NUMERIC_OPS,
    defaultOperator: 'lte',
    expectKind: 'number',
    expectPlaceholder: '500',
  },
  {
    value: 'RESPONSE_SIZE',
    label: '响应大小 (byte)',
    operators: NUMERIC_OPS,
    defaultOperator: 'lte',
    expectKind: 'number',
    expectPlaceholder: '1048576',
  },
  {
    value: 'CONTAINS',
    label: '响应体包含',
    operators: [],
    expectKind: 'text',
    expectPlaceholder: '要出现的文本',
  },
  {
    value: 'REGEX',
    label: '响应体正则',
    operators: [],
    expectKind: 'text',
    expectPlaceholder: '"code":\\s*0',
  },
  {
    value: 'JSON_VALID',
    label: '响应是合法 JSON',
    operators: [],
    expectKind: 'none',
  },
  {
    value: 'JSON_SUBSET',
    label: '响应 JSON 子集',
    operators: [],
    expectKind: 'json',
    expectPlaceholder: '{"code": 0}',
  },
  {
    value: 'LENGTH',
    label: '响应体长度',
    operators: NUMERIC_OPS,
    defaultOperator: 'gte',
    expectKind: 'number',
    expectPlaceholder: '10',
  },
  { value: 'PREFIX', label: '响应体前缀', operators: [], expectKind: 'text', expectPlaceholder: '{' },
  { value: 'SUFFIX', label: '响应体后缀', operators: [], expectKind: 'text', expectPlaceholder: '}' },
  { value: 'NOT_EMPTY', label: '响应体非空', operators: [], expectKind: 'none' },
]

function typeDef(type: string): RuleTypeDef {
  return RULE_TYPES.find(item => item.value === type) ?? RULE_TYPES[0]
}

/** 期望值按类型转换：数值类存数字，JSON 类存对象，其余存字符串 */
function coerceExpect(kind: ExpectKind, text: string): VerifyRule['expect'] {
  const raw = text.trim()
  if (raw === '') return undefined
  if (kind === 'number') {
    const num = Number(raw)
    // 填了非法数字时原样保留，保存后由后端给出明确报错，比静默清空更好排查
    return Number.isFinite(num) ? num : raw
  }
  if (kind === 'json') {
    try {
      return JSON.parse(raw) as VerifyRule['expect']
    } catch {
      return raw
    }
  }
  return raw
}

/** 期望值回显成输入框文本 */
function expectText(value: VerifyRule['expect']): string {
  if (value === undefined || value === null) return ''
  if (typeof value === 'string') return value
  if (typeof value === 'object') return JSON.stringify(value)
  return String(value)
}

/** 新增规则的默认值：状态码 200 是最常用的一条断言 */
function newRule(): VerifyRule {
  return { type: 'STATUS_CODE', operator: 'eq', expect: 200 }
}

export function VerifyRulesEditor({
  rules,
  onChange,
  jsonSample,
  emptyHint = '还没有断言：点「添加断言」加一条状态码校验，失败时任务会标红对应接口',
}: {
  rules: VerifyRule[]
  onChange: (rules: VerifyRule[]) => void
  /** 响应样例：填了就能从 JSON 树点选路径，省去手写 JSONPath */
  jsonSample?: string
  emptyHint?: string
}) {
  // 正在为哪一行挑选 JSONPath：null 表示选择器关闭
  const [pickingIndex, setPickingIndex] = useState<number | null>(null)

  const patch = (index: number, part: Partial<VerifyRule>) => {
    onChange(rules.map((rule, i) => (i === index ? { ...rule, ...part } : rule)))
  }

  /** 切换类型时把操作符与期望值换成该类型合理的默认值 */
  const changeType = (index: number, type: string) => {
    const def = typeDef(type)
    onChange(
      rules.map((rule, i) => {
        if (i !== index) return rule
        const keepExpect = def.expectKind === typeDef(rule.type).expectKind
        return {
          type,
          operator: def.defaultOperator,
          jsonpath: def.expr ? rule.jsonpath : undefined,
          expect: keepExpect ? rule.expect : undefined,
          description: rule.description,
          continue_on_failure: rule.continue_on_failure,
        }
      }),
    )
  }

  return (
    <div className="flex min-w-0 flex-col gap-2">
      <div className="flex flex-wrap items-center gap-2">
        <button type="button" className="btn btn-xs" onClick={() => onChange([...rules, newRule()])}>
          <IconPlus size={12} stroke={1.8} /> 添加断言
        </button>
        {rules.length > 0 ? <span className="text-[11px] text-subtle">共 {rules.length} 条</span> : null}
        {jsonSample ? (
          <span className="text-[11px] text-subtle">
            JSONPath 可点「选择路径」直接在响应体里点节点
          </span>
        ) : null}
      </div>

      {rules.length === 0 ? (
        <p className="rounded-[8px] border border-dashed border-border p-3 text-xs text-subtle">
          {emptyHint}
        </p>
      ) : (
        <div className="flex flex-col gap-2">
          {rules.map((rule, index) => {
            const def = typeDef(rule.type)
            const picking = pickingIndex === index
            const hasFields = Boolean(def.expr) || def.operators.length > 0 || def.expectKind !== 'none'
            return (
              <div
                key={index}
                className={clsx(
                  'flex min-w-0 flex-col gap-2 rounded-lg border bg-card p-2.5 transition',
                  picking ? 'border-primary/50' : 'border-border',
                )}
              >
                <div className="flex flex-wrap items-center gap-1.5">
                  <span className="grid h-5 w-5 shrink-0 place-items-center rounded-full bg-muted text-[10px] font-medium text-muted-fg">
                    {index + 1}
                  </span>
                  <Select
                    className="input h-8 w-[164px] max-w-full shrink-0 text-xs"
                    value={def.value}
                    onChange={event => changeType(index, event.target.value)}
                  >
                    {RULE_TYPES.map(item => (
                      <option key={item.value} value={item.value}>
                        {item.label}
                      </option>
                    ))}
                  </Select>
                  <input
                    className="input h-8 min-w-[120px] flex-1 text-xs"
                    value={rule.description ?? ''}
                    onChange={event => patch(index, { description: event.target.value })}
                    placeholder="说明（可选）：这一条在验证什么"
                  />
                  <button
                    type="button"
                    className="btn btn-xs btn-ghost shrink-0"
                    title="删除这条断言"
                    onClick={() => {
                      onChange(rules.filter((_, i) => i !== index))
                      if (pickingIndex === index) setPickingIndex(null)
                    }}
                  >
                    <IconTrash size={12} stroke={1.8} />
                  </button>
                </div>

                {hasFields ? (
                  <div
                    className="grid gap-2"
                    style={{ gridTemplateColumns: 'repeat(auto-fit, minmax(150px, 1fr))' }}
                  >
                    {def.expr ? (
                      <label className="flex min-w-0 flex-col gap-1">
                        <span className="text-[11px] text-subtle">{def.expr.label}</span>
                        <div className="flex items-center gap-1">
                          <input
                            className="input h-8 min-w-0 flex-1 font-mono text-[11px]"
                            value={rule.jsonpath ?? ''}
                            onChange={event => patch(index, { jsonpath: event.target.value })}
                            placeholder={def.expr.placeholder}
                          />
                          {jsonSample ? (
                            <button
                              type="button"
                              className="btn btn-xs shrink-0"
                              title="在响应体里点选路径"
                              onClick={() => setPickingIndex(picking ? null : index)}
                            >
                              选择路径
                            </button>
                          ) : null}
                        </div>
                      </label>
                    ) : null}
                    {def.operators.length > 0 ? (
                      <label className="flex min-w-0 flex-col gap-1">
                        <span className="text-[11px] text-subtle">比较</span>
                        <Select
                          className="input h-8 w-full text-xs"
                          value={rule.operator ?? def.defaultOperator ?? ''}
                          onChange={event => patch(index, { operator: event.target.value })}
                        >
                          {def.operators.map(item => (
                            <option key={item.value} value={item.value}>
                              {item.label}
                            </option>
                          ))}
                        </Select>
                      </label>
                    ) : null}
                    {def.expectKind !== 'none' ? (
                      <label className="flex min-w-0 flex-col gap-1">
                        <span className="text-[11px] text-subtle">期望值</span>
                        <input
                          className="input h-8 w-full font-mono text-[11px]"
                          type={def.expectKind === 'number' ? 'number' : 'text'}
                          value={expectText(rule.expect)}
                          onChange={event =>
                            patch(index, { expect: coerceExpect(def.expectKind, event.target.value) })
                          }
                          placeholder={def.expectPlaceholder}
                        />
                      </label>
                    ) : null}
                  </div>
                ) : (
                  <p className="text-[11px] text-subtle">无需额外参数，执行时自动校验</p>
                )}

                <label className="flex w-fit cursor-pointer items-center gap-1.5 text-[11px] text-muted-fg">
                  <input
                    type="checkbox"
                    className="size-3.5 accent-[var(--primary)]"
                    checked={rule.continue_on_failure ?? false}
                    onChange={event => patch(index, { continue_on_failure: event.target.checked })}
                  />
                  失败后继续执行后续接口
                </label>
              </div>
            )
          })}
        </div>
      )}

      {pickingIndex !== null && rules[pickingIndex] && jsonSample ? (
        <div className="flex flex-col gap-1">
          <div className="flex items-center justify-between text-[11px] text-muted-fg">
            <span>在下面的响应结构里点一个节点，路径会填到第 {pickingIndex + 1} 行</span>
            <button
              type="button"
              className="btn btn-xs btn-ghost"
              onClick={() => setPickingIndex(null)}
            >
              收起
            </button>
          </div>
          <JsonTree
            text={jsonSample}
            picked={rules[pickingIndex].jsonpath}
            onPick={path => patch(pickingIndex, { jsonpath: path })}
          />
        </div>
      ) : null}
    </div>
  )
}
