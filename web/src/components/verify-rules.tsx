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
import { translate, useI18n } from '@/lib/i18n'
import type { VerifyRule } from '@/lib/api'

/** 操作符：值直接对应后端 validator 的规则名 */
type OperatorOption = { value: string; label: string }

const NUMERIC_OPS: OperatorOption[] = [
  { value: 'eq', label: 'components.verifyRules.op.eq' },
  { value: 'ne', label: 'components.verifyRules.op.ne' },
  { value: 'gt', label: 'components.verifyRules.op.gt' },
  { value: 'gte', label: 'components.verifyRules.op.gte' },
  { value: 'lt', label: 'components.verifyRules.op.lt' },
  { value: 'lte', label: 'components.verifyRules.op.lte' },
]

const STRING_OPS: OperatorOption[] = [
  { value: 'eq', label: 'components.verifyRules.op.eq' },
  { value: 'ne', label: 'components.verifyRules.op.ne' },
  { value: 'contains', label: 'components.verifyRules.op.contains' },
  { value: 'has_prefix', label: 'components.verifyRules.op.hasPrefix' },
  { value: 'has_suffix', label: 'components.verifyRules.op.hasSuffix' },
  { value: 'regex', label: 'components.verifyRules.op.regex' },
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
  expectPlaceholderKey?: string
}

/** 断言类型清单：顺序按使用频率排，状态码永远排第一 */
const RULE_TYPES: RuleTypeDef[] = [
  {
    value: 'STATUS_CODE',
    label: 'components.verifyRules.type.statusCode',
    operators: NUMERIC_OPS,
    defaultOperator: 'eq',
    expectKind: 'number',
    expectPlaceholder: '200',
  },
  {
    value: 'JSONPATH',
    label: 'components.verifyRules.type.jsonpath',
    expr: { label: 'components.verifyRules.expr.jsonpath', placeholder: '$.data.token' },
    operators: STRING_OPS,
    defaultOperator: 'eq',
    expectKind: 'text',
    expectPlaceholderKey: 'components.verifyRules.expectPlaceholder',
  },
  {
    value: 'HEADER',
    label: 'components.verifyRules.type.header',
    expr: { label: 'components.verifyRules.expr.headerName', placeholder: 'Content-Type' },
    operators: STRING_OPS,
    defaultOperator: 'contains',
    expectKind: 'text',
    expectPlaceholder: 'application/json',
  },
  {
    value: 'RESPONSE_TIME',
    label: 'components.verifyRules.type.responseTime',
    operators: NUMERIC_OPS,
    defaultOperator: 'lte',
    expectKind: 'number',
    expectPlaceholder: '500',
  },
  {
    value: 'RESPONSE_SIZE',
    label: 'components.verifyRules.type.responseSize',
    operators: NUMERIC_OPS,
    defaultOperator: 'lte',
    expectKind: 'number',
    expectPlaceholder: '1048576',
  },
  {
    value: 'CONTAINS',
    label: 'components.verifyRules.type.contains',
    operators: [],
    expectKind: 'text',
    expectPlaceholderKey: 'components.verifyRules.containsPlaceholder',
  },
  {
    value: 'REGEX',
    label: 'components.verifyRules.type.regex',
    operators: [],
    expectKind: 'text',
    expectPlaceholder: '"code":\\s*0',
  },
  {
    value: 'JSON_VALID',
    label: 'components.verifyRules.type.jsonValid',
    operators: [],
    expectKind: 'none',
  },
  {
    value: 'JSON_SUBSET',
    label: 'components.verifyRules.type.jsonSubset',
    operators: [],
    expectKind: 'json',
    expectPlaceholder: '{"code": 0}',
  },
  {
    value: 'LENGTH',
    label: 'components.verifyRules.type.length',
    operators: NUMERIC_OPS,
    defaultOperator: 'gte',
    expectKind: 'number',
    expectPlaceholder: '10',
  },
  {
    value: 'PREFIX',
    label: 'components.verifyRules.type.prefix',
    operators: [],
    expectKind: 'text',
    expectPlaceholder: '{',
  },
  {
    value: 'SUFFIX',
    label: 'components.verifyRules.type.suffix',
    operators: [],
    expectKind: 'text',
    expectPlaceholder: '}',
  },
  {
    value: 'NOT_EMPTY',
    label: 'components.verifyRules.type.notEmpty',
    operators: [],
    expectKind: 'none',
  },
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

/** 常用断言快捷模板，参考 Hoppscotch 的测试片段按场景一键追加 */
const RULE_PRESETS: Array<{
  label?: string
  labelKey?: string
  titleKey: string
  rules: () => VerifyRule[]
}> = [
  {
    label: '200',
    titleKey: 'components.verifyRules.preset.title.status200',
    rules: () => [
      {
        type: 'STATUS_CODE',
        operator: 'eq',
        expect: 200,
        description: translate('components.verifyRules.preset.desc.status200'),
      },
    ],
  },
  {
    label: '2xx',
    titleKey: 'components.verifyRules.preset.title.status2xx',
    rules: () => [
      {
        type: 'STATUS_CODE',
        operator: 'gte',
        expect: 200,
        description: translate('components.verifyRules.preset.desc.statusGte200'),
      },
      {
        type: 'STATUS_CODE',
        operator: 'lte',
        expect: 299,
        description: translate('components.verifyRules.preset.desc.statusLte299'),
      },
    ],
  },
  {
    label: '≤500ms',
    titleKey: 'components.verifyRules.preset.title.responseTime',
    rules: () => [
      {
        type: 'RESPONSE_TIME',
        operator: 'lte',
        expect: 500,
        description: translate('components.verifyRules.preset.desc.responseTime'),
      },
    ],
  },
  {
    labelKey: 'components.verifyRules.preset.label.validJson',
    titleKey: 'components.verifyRules.preset.title.validJson',
    rules: () => [
      { type: 'JSON_VALID', description: translate('components.verifyRules.preset.title.validJson') },
    ],
  },
  {
    labelKey: 'components.verifyRules.preset.label.notEmpty',
    titleKey: 'components.verifyRules.preset.title.notEmpty',
    rules: () => [
      { type: 'NOT_EMPTY', description: translate('components.verifyRules.preset.title.notEmpty') },
    ],
  },
]

export function VerifyRulesEditor({
  rules,
  onChange,
  jsonSample,
  emptyHint,
}: {
  rules: VerifyRule[]
  onChange: (rules: VerifyRule[]) => void
  /** 响应样例：填了就能从 JSON 树点选路径，省去手写 JSONPath */
  jsonSample?: string
  emptyHint?: string
}) {
  const { t } = useI18n()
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
          <IconPlus size={12} stroke={1.8} /> {t('components.verifyRules.addRule')}
        </button>
        {rules.length > 0 ? (
          <span className="text-[11px] text-subtle">
            {t('components.verifyRules.ruleCount', { count: rules.length })}
          </span>
        ) : null}
        <span className="text-[11px] text-subtle">{t('components.verifyRules.quickLabel')}</span>
        {RULE_PRESETS.map(preset => (
          <button
            key={preset.label ?? preset.labelKey}
            type="button"
            className="btn btn-xs px-1.5"
            title={t(preset.titleKey)}
            onClick={() => onChange([...rules, ...preset.rules()])}
          >
            {preset.labelKey ? t(preset.labelKey) : preset.label}
          </button>
        ))}
        {jsonSample ? (
          <span className="text-[11px] text-subtle">
            {t('components.verifyRules.jsonPathHint')}
          </span>
        ) : null}
      </div>

      {rules.length === 0 ? (
        <p className="rounded-[8px] border border-dashed border-border p-3 text-xs text-subtle">
          {emptyHint ?? t('components.verifyRules.emptyHint')}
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
                        {t(item.label)}
                      </option>
                    ))}
                  </Select>
                  <input
                    className="input h-8 min-w-[120px] flex-1 text-xs"
                    value={rule.description ?? ''}
                    onChange={event => patch(index, { description: event.target.value })}
                    placeholder={t('components.verifyRules.descriptionPlaceholder')}
                  />
                  <button
                    type="button"
                    className="btn btn-xs btn-ghost shrink-0"
                    title={t('components.verifyRules.deleteRule')}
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
                        <span className="text-[11px] text-subtle">{t(def.expr.label)}</span>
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
                              title={t('components.verifyRules.pickInBody')}
                              onClick={() => setPickingIndex(picking ? null : index)}
                            >
                              {t('components.verifyRules.selectPath')}
                            </button>
                          ) : null}
                        </div>
                      </label>
                    ) : null}
                    {def.operators.length > 0 ? (
                      <label className="flex min-w-0 flex-col gap-1">
                        <span className="text-[11px] text-subtle">{t('components.verifyRules.compare')}</span>
                        <Select
                          className="input h-8 w-full text-xs"
                          value={rule.operator ?? def.defaultOperator ?? ''}
                          onChange={event => patch(index, { operator: event.target.value })}
                        >
                          {def.operators.map(item => (
                            <option key={item.value} value={item.value}>
                              {t(item.label)}
                            </option>
                          ))}
                        </Select>
                      </label>
                    ) : null}
                    {def.expectKind !== 'none' ? (
                      <label className="flex min-w-0 flex-col gap-1">
                        <span className="text-[11px] text-subtle">{t('components.verifyRules.expect')}</span>
                        <input
                          className="input h-8 w-full font-mono text-[11px]"
                          type={def.expectKind === 'number' ? 'number' : 'text'}
                          value={expectText(rule.expect)}
                          onChange={event =>
                            patch(index, { expect: coerceExpect(def.expectKind, event.target.value) })
                          }
                          placeholder={
                            def.expectPlaceholderKey
                              ? t(def.expectPlaceholderKey)
                              : def.expectPlaceholder
                          }
                        />
                      </label>
                    ) : null}
                  </div>
                ) : (
                  <p className="text-[11px] text-subtle">{t('components.verifyRules.noParams')}</p>
                )}

                <label className="flex w-fit cursor-pointer items-center gap-1.5 text-[11px] text-muted-fg">
                  <input
                    type="checkbox"
                    className="size-3.5 accent-[var(--primary)]"
                    checked={rule.continue_on_failure ?? false}
                    onChange={event => patch(index, { continue_on_failure: event.target.checked })}
                  />
                  {t('components.verifyRules.continueOnFailure')}
                </label>
              </div>
            )
          })}
        </div>
      )}

      {pickingIndex !== null && rules[pickingIndex] && jsonSample ? (
        <div className="flex flex-col gap-1">
          <div className="flex items-center justify-between text-[11px] text-muted-fg">
            <span>{t('components.verifyRules.pickHint', { index: pickingIndex + 1 })}</span>
            <button
              type="button"
              className="btn btn-xs btn-ghost"
              onClick={() => setPickingIndex(null)}
            >
              {t('components.common.collapse')}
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
