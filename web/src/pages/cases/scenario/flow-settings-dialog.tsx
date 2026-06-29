/**
 * 流程设置弹窗：变量、压测参数、高级与熔断、故障注入、数据与环境、更多 JSON
 *
 * 覆盖 V1FlowSettings 的常用字段；低频字段通过「更多 JSON」直接编辑，
 * 保证 UI 与 YAML 视图都能触达 config.Config 的全部能力。
 *
 * [EN] Flow settings dialog covering variables, load params, advanced, chaos, data/env and raw JSON.
 */
import { Select } from '@/components/select'
import { useRef, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router'
import clsx from 'clsx'
import { IconDownload, IconGlobe, IconPlus, IconTrash, IconUpload } from '@tabler/icons-react'
import { Field } from '@/components/ui'
import { SocketFields } from '@/components/socket-fields'
import { api, type DataSource, type EnvironmentSetting } from '@/lib/api'
import { downloadTextFile } from '@/lib/download'
import { useI18n } from '@/lib/i18n'
import { TemplateInput, TemplateTextarea } from '@/components/template-input'
import { Drawer } from '@/components/drawer'
import { DataSourcePicker, connectionFromDataSource } from '@/components/datasource-picker'
import type {
  V1Flow,
  V1FlowAdvancedConfig,
  V1FlowEnvironmentConfig,
  V1FlowScenarioConfig,
  V1FlowSettings,
  V1FlowStage,
  V1FlowVariable,
  V1FlowVerifyConfig,
} from '@/lib/api/business'
import {
  ChaosFields,
  EditorSection,
  RecordEditor,
  StringListEditor,
  ThinkTimeEditor,
  VariablesEditor,
  VerifyEditor,
} from './flow-fields'
import { cloneFlow } from './flow-utils'
import { EnvImportDrawer } from './env-import-drawer'
import { AbortEditor, BreakpointEditor, MonitorEditor } from './monitor-editor'
import { NetworkEditor } from './network-editor'
import { TlsFields } from './tls-fields'
import { HttpCacheEditor } from './http-cache-editor'

export type SettingsTab = 'variables' | 'load' | 'advanced' | 'chaos' | 'data' | 'extra'

const TABS: Array<{ value: SettingsTab; labelKey: string }> = [
  { value: 'variables', labelKey: 'cases.settings.tab.variables' },
  { value: 'load', labelKey: 'cases.settings.tab.load' },
  { value: 'advanced', labelKey: 'cases.settings.tab.advanced' },
  { value: 'chaos', labelKey: 'cases.settings.tab.chaos' },
  { value: 'data', labelKey: 'cases.settings.tab.data' },
  { value: 'extra', labelKey: 'cases.settings.tab.extra' },
]

const EXTRA_KEYS = [
  'connections',
  'outputs',
  'notify',
  'token',
  'hook',
  'setup',
  'pre_processors',
  'post_processors',
  'script',
  'http',
  'grpc',
  'websocket',
] as const

type ExtraKey = (typeof EXTRA_KEYS)[number]

function pickExtra(settings: V1FlowSettings): Record<string, unknown> {
  const extra: Record<string, unknown> = {}
  for (const key of EXTRA_KEYS) {
    const value = settings[key as ExtraKey]
    if (value !== undefined && value !== null) {
      if (Array.isArray(value) && value.length === 0) continue
      if (!Array.isArray(value) && typeof value === 'object' && Object.keys(value).length === 0) continue
      extra[key] = value
    }
  }
  return extra
}

function ThresholdsEditor({
  value,
  onChange,
}: {
  value: Record<string, { values?: string[] }> | undefined
  onChange: (next: Record<string, { values: string[] }>) => void
}) {
  const { t } = useI18n()
  const entries = Object.entries(value ?? {}).map(([key, item]) => ({
    key,
    values: (item?.values ?? []).join(', '),
  }))
  const commit = (rows: Array<{ key: string; values: string }>) => {
    const next: Record<string, { values: string[] }> = {}
    for (const row of rows) {
      const key = row.key.trim()
      if (!key) continue
      next[key] = {
        values: row.values
          .split(/[,，]/)
          .map(item => item.trim())
          .filter(Boolean),
      }
    }
    onChange(next)
  }
  return (
    <div className="flex flex-col gap-1.5">
      {entries.map((row, index) => (
        <div key={index} className="flex items-center gap-1.5">
          <input
            className="input h-7 w-[38%] shrink-0 font-mono text-[11px]"
            value={row.key}
            placeholder={t('cases.settings.thresholds.metricPlaceholder')}
            onChange={event =>
              commit(entries.map((item, i) => (i === index ? { ...item, key: event.target.value } : item)))
            }
          />
          <input
            className="input h-7 min-w-0 flex-1 font-mono text-[11px]"
            value={row.values}
            placeholder={t('cases.settings.thresholds.valuesPlaceholder')}
            onChange={event =>
              commit(entries.map((item, i) => (i === index ? { ...item, values: event.target.value } : item)))
            }
          />
          <button
            type="button"
            className="btn btn-xs btn-ghost"
            title={t('cases.settings.thresholds.remove')}
            onClick={() => commit(entries.filter((_, i) => i !== index))}
          >
            <IconTrash size={12} stroke={1.8} />
          </button>
        </div>
      ))}
      <button
        type="button"
        className="btn btn-xs w-fit"
        onClick={() => commit([...entries, { key: '', values: '' }])}
      >
        <IconPlus size={12} stroke={1.8} /> {t('cases.settings.thresholds.add')}
      </button>
    </div>
  )
}

function StagesEditor({
  stages,
  onChange,
}: {
  stages: V1FlowStage[] | undefined
  onChange: (next: V1FlowStage[]) => void
}) {
  const { t } = useI18n()
  const list = stages ?? []
  const patch = (index: number, part: Partial<V1FlowStage>) => {
    onChange(list.map((item, i) => (i === index ? { ...item, ...part } : item)))
  }
  return (
    <div className="flex flex-col gap-1.5">
      {list.length === 0 ? (
        <p className="rounded-[8px] border border-dashed border-border px-2.5 py-2 text-[11px] text-subtle">
          {t('cases.settings.stages.empty')}
        </p>
      ) : null}
      {list.map((stage, index) => (
        <div key={index} className="flex items-center gap-1.5">
          <input
            className="input h-7 min-w-0 flex-1 font-mono text-[11px]"
            value={stage.duration ?? ''}
            placeholder={t('cases.settings.stages.durationPlaceholder')}
            onChange={event => patch(index, { duration: event.target.value })}
          />
          <input
            className="input h-7 w-28 shrink-0"
            type="number"
            min={0}
            value={stage.target_qps ?? 0}
            placeholder={t('cases.settings.stages.qpsPlaceholder')}
            onChange={event => patch(index, { target_qps: Number(event.target.value) || 0 })}
          />
          <Select
            className="input h-7 w-24 shrink-0"
            value={stage.mode ?? ''}
            title={t('cases.settings.stages.modeTitle')}
            onChange={event => patch(index, { mode: event.target.value || undefined })}
          >
            <option value="">linear</option>
            <option value="linear">linear</option>
            <option value="step">step</option>
          </Select>
          <button
            type="button"
            className="btn btn-xs btn-ghost"
            title={t('cases.settings.stages.remove')}
            onClick={() => onChange(list.filter((_, i) => i !== index))}
          >
            <IconTrash size={12} stroke={1.8} />
          </button>
        </div>
      ))}
      <button
        type="button"
        className="btn btn-xs w-fit"
        onClick={() => onChange([...list, { duration: '30s', target_qps: 10 }])}
      >
        <IconPlus size={12} stroke={1.8} /> {t('cases.settings.stages.add')}
      </button>
    </div>
  )
}

/** 流程里的请求节点名：场景按它挑接口 */
function requestNodeNames(flow: V1Flow): string[] {
  return (flow.nodes ?? [])
    .filter(node => node.http || node.grpc || node.kafka || node.redis || node.mqtt || node.socket || node.ws)
    .map(node => node.name ?? '')
    .filter(Boolean)
}

/** 多场景：每个场景挑一组接口，独立控制并发、速率与起止时间 */
function ScenariosEditor({
  scenarios,
  apiNames,
  onChange,
}: {
  scenarios: V1FlowScenarioConfig[] | undefined
  apiNames: string[]
  onChange: (next: V1FlowScenarioConfig[] | undefined) => void
}) {
  const { t } = useI18n()
  const list = scenarios ?? []
  const commit = (next: V1FlowScenarioConfig[]) => onChange(next.length ? next : undefined)
  const patch = (index: number, part: Partial<V1FlowScenarioConfig>) =>
    commit(list.map((item, i) => (i === index ? { ...item, ...part } : item)))
  // 同一接口只能属于一个场景：别的场景已选的不再出现在可选里
  const takenBy = (index: number) => new Set(list.flatMap((item, i) => (i === index ? [] : (item.apis ?? []))))
  const durationInput = (index: number, key: 'start_time' | 'duration' | 'ramp_up', placeholder: string) => (
    <Field label={t(`cases.settings.scenarios.${key}`)}>
      <input
        className="input h-7 font-mono text-[11px]"
        value={list[index]?.[key] ?? ''}
        placeholder={placeholder}
        onChange={event => patch(index, { [key]: event.target.value.trim() || undefined })}
      />
    </Field>
  )
  return (
    <div className="flex flex-col gap-2">
      {list.length === 0 ? (
        <p className="rounded-[8px] border border-dashed border-border px-2.5 py-2 text-[11px] text-subtle">
          {t('cases.settings.scenarios.empty')}
        </p>
      ) : null}
      {list.map((scenario, index) => {
        const taken = takenBy(index)
        const chosen = new Set(scenario.apis ?? [])
        return (
          <div key={index} className="flex flex-col gap-2 rounded-[8px] border border-border p-2.5">
            <div className="flex items-center gap-1.5">
              <input
                className="input h-7 min-w-0 flex-1 text-xs"
                value={scenario.name ?? ''}
                placeholder={t('cases.settings.scenarios.namePlaceholder')}
                onChange={event => patch(index, { name: event.target.value })}
              />
              <button
                type="button"
                className="btn btn-xs btn-ghost"
                title={t('cases.settings.scenarios.remove')}
                onClick={() => commit(list.filter((_, i) => i !== index))}
              >
                <IconTrash size={12} stroke={1.8} />
              </button>
            </div>
            <div className="flex flex-wrap gap-1">
              {apiNames.map(name => (
                <button
                  key={name}
                  type="button"
                  disabled={taken.has(name)}
                  className={clsx('btn btn-xs', chosen.has(name) ? 'btn-primary' : 'btn-ghost', taken.has(name) && 'opacity-40')}
                  onClick={() =>
                    patch(index, {
                      apis: chosen.has(name) ? [...chosen].filter(n => n !== name) : [...chosen, name],
                    })
                  }
                >
                  {name}
                </button>
              ))}
            </div>
            <div className="grid gap-2 sm:grid-cols-5">
              <Field label={t('cases.settings.scenarios.concurrency')}>
                <input
                  className="input h-7"
                  type="number"
                  min={1}
                  value={Number(scenario.concurrency ?? 0) || ''}
                  placeholder="10"
                  onChange={event => {
                    const n = Math.max(0, Math.floor(Number(event.target.value) || 0))
                    patch(index, { concurrency: n ? String(n) : undefined })
                  }}
                />
              </Field>
              <Field label={t('cases.settings.scenarios.targetQps')}>
                <input
                  className="input h-7"
                  type="number"
                  min={0}
                  value={scenario.target_qps || ''}
                  placeholder={t('cases.settings.scenarios.unlimited')}
                  onChange={event => patch(index, { target_qps: Math.max(0, Number(event.target.value) || 0) || undefined })}
                />
              </Field>
              {durationInput(index, 'start_time', '0s')}
              {durationInput(index, 'duration', t('cases.settings.scenarios.durationPlaceholder'))}
              {durationInput(index, 'ramp_up', '0s')}
            </div>
            <Field label={t('cases.settings.stages')} hint={t('cases.settings.scenarios.stagesHint')}>
              <StagesEditor stages={scenario.stages} onChange={stages => patch(index, { stages })} />
            </Field>
          </div>
        )
      })}
      <button
        type="button"
        className="btn btn-xs w-fit"
        onClick={() => commit([...list, { name: `scenario-${list.length + 1}`, concurrency: '10', apis: [] }])}
      >
        <IconPlus size={12} stroke={1.8} /> {t('cases.settings.scenarios.add')}
      </button>
    </div>
  )
}

function EnvironmentsEditor({
  environments,
  defaultEnvironment,
  globalEnvironments = [],
  onChange,
  onDefaultChange,
}: {
  environments: Record<string, V1FlowEnvironmentConfig> | undefined
  defaultEnvironment: string | undefined
  globalEnvironments?: EnvironmentSetting[]
  onChange: (next: Record<string, V1FlowEnvironmentConfig>) => void
  onDefaultChange: (name: string) => void
}) {
  const { t } = useI18n()
  const names = Object.keys(environments ?? {})
  const [active, setActive] = useState(names[0] ?? '')
  const [newName, setNewName] = useState('')
  const current = environments?.[active] ?? {}
  const patch = (part: Partial<V1FlowEnvironmentConfig>) => {
    if (!active) return
    onChange({ ...(environments ?? {}), [active]: { ...current, ...part } })
  }
  const variableRows = Object.entries(current.variables ?? {}).map(([name, value]) => ({
    name,
    value,
  }))

  return (
    <div className="flex flex-col gap-2">
      <div className="flex flex-wrap items-center gap-2">
        <Select
          className="input h-8 flex-1"
          value={active}
          onChange={event => setActive(event.target.value)}
        >
          <option value="">
            {names.length === 0 ? t('cases.settings.env.noEnv') : t('cases.settings.env.selectPlaceholder')}
          </option>
          {names.map(name => (
            <option key={name} value={name}>
              {name}
              {name === defaultEnvironment ? t('cases.settings.env.defaultSuffix') : ''}
            </option>
          ))}
        </Select>
        <button
          type="button"
          className="btn btn-xs"
          disabled={!active}
          onClick={() => onDefaultChange(active === defaultEnvironment ? '' : active)}
        >
          {active === defaultEnvironment
            ? t('cases.settings.env.unsetDefault')
            : t('cases.settings.env.setDefault')}
        </button>
        <button
          type="button"
          className="btn btn-xs btn-danger"
          disabled={!active}
          onClick={() => {
            const next = { ...(environments ?? {}) }
            delete next[active]
            onChange(next)
            if (active === defaultEnvironment) onDefaultChange('')
            setActive(Object.keys(next)[0] ?? '')
          }}
        >
          {t('cases.settings.env.delete')}
        </button>
      </div>
      <div className="flex items-center gap-1.5">
        <input
          className="input h-8 flex-1"
          value={newName}
          placeholder={t('cases.settings.env.newNamePlaceholder')}
          onChange={event => setNewName(event.target.value)}
        />
        <button
          type="button"
          className="btn btn-xs"
          disabled={!newName.trim() || Boolean(environments?.[newName.trim()])}
          onClick={() => {
            const name = newName.trim()
            if (!name) return
            onChange({ ...(environments ?? {}), [name]: { host: '', headers: {}, variables: {}, secrets: {} } })
            setActive(name)
            setNewName('')
          }}
        >
          <IconPlus size={12} stroke={1.8} /> {t('cases.settings.env.create')}
        </button>
      </div>
      {active ? (
        <div className="flex flex-col gap-2 rounded-[8px] border border-border p-2.5">
          <Field label={t('cases.settings.env.host')}>
            <TemplateInput
              value={current.host ?? ''}
              onChange={next => patch({ host: next })}
              placeholder="https://staging.example.com"
              mono
            />
          </Field>
          <Field label={t('cases.settings.env.headers')} hint={t('cases.settings.env.headersHint')}>
            <RecordEditor
              value={current.headers}
              onChange={headers => patch({ headers })}
              keyPlaceholder={t('cases.settings.env.headerKeyPlaceholder')}
              valuePlaceholder={t('cases.settings.env.headerValuePlaceholder')}
              emptyHint={t('cases.settings.env.headersEmpty')}
              templateValues
              variables={variableRows
                .map(item => item.name?.trim())
                .filter((name): name is string => Boolean(name))}
            />
          </Field>
          <Field label={t('cases.settings.env.vars')} hint={t('cases.settings.env.varsHint')}>
            <VariablesEditor
              variables={variableRows}
              onChange={vars => {
                const record: Record<string, unknown> = {}
                for (const item of vars) {
                  if (item.name?.trim()) record[item.name.trim()] = item.value
                }
                patch({ variables: record })
              }}
              template
              templateVariables={variableRows
                .map(item => item.name?.trim())
                .filter((name): name is string => Boolean(name))}
            />
          </Field>
          <Field label={t('cases.settings.env.secrets')} hint={t('cases.settings.env.secretsHint')}>
            <RecordEditor
              value={current.secrets}
              onChange={secrets => patch({ secrets })}
              keyPlaceholder={t('cases.settings.env.secretKeyPlaceholder')}
              valuePlaceholder={t('cases.settings.env.secretValuePlaceholder')}
              emptyHint={t('cases.settings.env.secretsEmpty')}
            />
          </Field>
        </div>
      ) : null}

      {globalEnvironments.length > 0 ? (
        <div className="flex flex-col gap-1.5 rounded-[8px] border border-border p-2.5">
          <div className="flex items-center justify-between gap-2">
            <span className="flex items-center gap-1.5 text-xs font-medium">
              <IconGlobe size={13} stroke={1.8} className="text-subtle" />
              {t('cases.settings.env.globalHead')}
            </span>
            <Link
              to="/environments"
              target="_blank"
              rel="noreferrer"
              className="text-[11px] text-primary hover:underline"
            >
              {t('cases.settings.env.goManage')}
            </Link>
          </div>
          <span className="text-[11px] text-subtle">
            {t('cases.settings.env.globalHint')}
          </span>
          <div className="flex flex-col gap-1">
            {globalEnvironments.map(item => {
              const isDefault = item.name === defaultEnvironment
              return (
                <div
                  key={item.name}
                  className="flex items-center justify-between gap-2 rounded-[6px] bg-accent/40 px-2 py-1.5 text-xs"
                >
                  <div className="min-w-0">
                    <span className="font-medium">{item.name}</span>
                    {item.host ? (
                      <span className="ml-2 font-mono text-[11px] text-muted-fg">{item.host}</span>
                    ) : null}
                  </div>
                  <button
                    type="button"
                    className={clsx('btn btn-xs', isDefault && 'btn-primary')}
                    onClick={() => onDefaultChange(isDefault ? '' : item.name)}
                  >
                    {isDefault
                      ? t('cases.settings.env.unsetDefault')
                      : t('cases.settings.env.setDefault')}
                  </button>
                </div>
              )
            })}
          </div>
        </div>
      ) : null}
    </div>
  )
}

/** 简单 CSV 解析：支持双引号转义与 CRLF，用于本地文件列名识别与预览 */
function parseCsvRows(text: string, delimiter: string): string[][] {
  const rows: string[][] = []
  const source = text.replace(/^\uFEFF/, '')
  const delim = delimiter || ','
  let row: string[] = []
  let field = ''
  let inQuotes = false
  const pushRow = () => {
    row.push(field)
    field = ''
    if (row.some(cell => cell.trim() !== '')) rows.push(row)
    row = []
  }
  for (let i = 0; i < source.length; i += 1) {
    const ch = source[i]
    if (inQuotes) {
      if (ch === '"') {
        if (source[i + 1] === '"') {
          field += '"'
          i += 1
        } else {
          inQuotes = false
        }
      } else {
        field += ch
      }
      continue
    }
    if (ch === '"') {
      inQuotes = true
      continue
    }
    if (ch === delim) {
      row.push(field)
      field = ''
      continue
    }
    if (ch === '\n' || ch === '\r') {
      if (ch === '\r' && source[i + 1] === '\n') i += 1
      pushRow()
      continue
    }
    field += ch
  }
  if (field !== '' || row.length > 0) pushRow()
  return rows
}

function detectCsvDelimiter(text: string): string {
  const firstLine = text.replace(/^\uFEFF/, '').split(/\r?\n/)[0] ?? ''
  const candidates = [',', ';', '\t', '|']
  let best = ','
  let bestCount = 0
  for (const candidate of candidates) {
    const count = firstLine.split(candidate).length - 1
    if (count > bestCount) {
      best = candidate
      bestCount = count
    }
  }
  return best
}

export function FlowSettingsDialog({
  flow,
  initialTab = 'load',
  onClose,
  onApply,
}: {
  flow: V1Flow
  initialTab?: SettingsTab
  onClose: () => void
  onApply: (next: { variables: V1FlowVariable[]; settings: V1FlowSettings }) => void
}) {
  const { t } = useI18n()
  const [tab, setTab] = useState<SettingsTab>(initialTab)
  const [variables, setVariables] = useState<V1FlowVariable[]>(() => cloneFlow(flow.variables ?? []))
  const [settings, setSettings] = useState<V1FlowSettings>(() => cloneFlow(flow.settings ?? {}))
  const [extraText, setExtraText] = useState(() => JSON.stringify(pickExtra(flow.settings ?? {}), null, 2))
  const [extraError, setExtraError] = useState('')
  const [envImportOpen, setEnvImportOpen] = useState(false)
  const variableNames = variables.map(item => item.name).filter((name): name is string => Boolean(name))

  const environmentQuery = useQuery({
    queryKey: ['environments'],
    queryFn: api.listEnvironments,
    staleTime: 30_000,
  })
  const globalEnvironments = environmentQuery.data?.environments ?? []
  const localEnvironmentNames = Object.keys(settings.environments ?? {})
  const defaultEnvOptions = Array.from(
    new Set([
      ...localEnvironmentNames,
      ...globalEnvironments.map(item => item.name),
      ...(settings.environment ? [settings.environment] : []),
    ]),
  )

  const patchSettings = (part: Partial<V1FlowSettings>) => setSettings(current => ({ ...current, ...part }))
  const patchAdvanced = (part: Partial<V1FlowAdvancedConfig>) =>
    setSettings(current => ({ ...current, advanced: { ...current.advanced, ...part } }))
  const advanced = settings.advanced ?? {}
  const csv = settings.csv_data ?? {}
  const kafka = settings.kafka ?? {}
  const redis = settings.redis ?? {}
  const mqtt = settings.mqtt ?? {}
  const protocol = (settings.protocol || 'http').toLowerCase()
  const patchKafka = (part: NonNullable<V1FlowSettings['kafka']>) =>
    patchSettings({ kafka: { ...kafka, ...part } })
  const patchRedis = (part: NonNullable<V1FlowSettings['redis']>) =>
    patchSettings({ redis: { ...redis, ...part } })
  const patchMqtt = (part: NonNullable<V1FlowSettings['mqtt']>) =>
    patchSettings({ mqtt: { ...mqtt, ...part } })
  const patchCsv = (part: NonNullable<V1FlowSettings['csv_data']>) =>
    patchSettings({ csv_data: { ...csv, ...part } })
  const globalVerify = settings.verify

  // 本地 CSV 列名识别与预览：文件仍需放到服务器可读路径，浏览器端只帮忙看清列与示例数据
  const csvFileRef = useRef<HTMLInputElement>(null)
  const [csvPreview, setCsvPreview] = useState<{
    name: string
    rows: string[][]
    delimiter: string
  } | null>(null)

  const handleCsvFile = async (file: File) => {
    const content = await file.text()
    const delimiter = detectCsvDelimiter(content)
    const rows = parseCsvRows(content, delimiter)
    if (rows.length === 0) {
      setCsvPreview(null)
      return
    }
    const firstRow = rows[0]
    const headerLike =
      firstRow.length > 0 &&
      firstRow.every(cell => cell.trim() !== '') &&
      firstRow.some(cell => /[A-Za-z_\u4e00-\u9fa5]/.test(cell)) &&
      !firstRow.every(cell => /^-?\d+(?:\.\d+)?$/.test(cell.trim()))
    const columns = headerLike
      ? firstRow.map(cell => cell.trim())
      : firstRow.map((_, index) => `column_${index + 1}`)
    setCsvPreview({ name: file.name, rows, delimiter })
    patchCsv({
      delimiter: delimiter === ',' ? '' : delimiter,
      variables: columns,
      ignore_first_line: headerLike,
    })
  }

  const downloadCsvTemplate = () => {
    const columns = (csv.variables ?? []).map(name => name.trim()).filter(Boolean)
    const header = columns.length > 0 ? columns : ['username', 'password']
    const delimiter = csv.delimiter && csv.delimiter.length > 0 ? csv.delimiter[0] : ','
    const escape = (value: string) =>
      value.includes('"') || value.includes('\n') || value.includes('\r') || value.includes(delimiter)
        ? `"${value.replace(/"/g, '""')}"`
        : value
    const rows = [
      header.map(escape).join(delimiter),
      header.map((_, index) => `value${index + 1}`).join(delimiter),
      header.map((_, index) => `value${index + 1}_b`).join(delimiter),
    ]
    const base = String(flow.name || 'case').replace(/[\\/:*?"<>|]+/g, '-')
    downloadTextFile(`${base}-data.csv`, `${rows.join('\n')}\n`, 'text/csv;charset=utf-8')
  }

  const [dsPickerOpen, setDsPickerOpen] = useState(false)
  // 连接只存一份在「更多 JSON」里，这里解析出名字展示、导入时写回同一份文本
  const extraObject = (() => {
    try {
      const parsed = extraText.trim() ? (JSON.parse(extraText) as unknown) : {}
      return parsed && typeof parsed === 'object' && !Array.isArray(parsed) ? (parsed as Record<string, unknown>) : null
    } catch {
      return null
    }
  })()
  const connectionNames = Object.keys((extraObject?.connections as Record<string, unknown> | undefined) ?? {})
  const importDataSources = (items: DataSource[]) => {
    if (!extraObject) return
    const connections = { ...((extraObject.connections as Record<string, unknown> | undefined) ?? {}) }
    for (const item of items) connections[item.name] = connectionFromDataSource(item)
    setExtraText(JSON.stringify({ ...extraObject, connections }, null, 2))
    setExtraError('')
  }

  const apply = () => {
    let extra: Record<string, unknown> = {}
    if (extraText.trim()) {
      try {
        const parsed = JSON.parse(extraText) as unknown
        if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
          setExtraError(t('cases.settings.extraJsonObject'))
          setTab('extra')
          return
        }
        extra = parsed as Record<string, unknown>
      } catch (error) {
        setExtraError(error instanceof Error ? error.message : t('cases.settings.jsonParseFailed'))
        setTab('extra')
        return
      }
    }
    const nextSettings: V1FlowSettings = { ...settings }
    for (const key of EXTRA_KEYS) {
      delete nextSettings[key]
    }
    Object.assign(nextSettings, extra)
    if (Object.keys(nextSettings.verify ?? {}).length === 0) delete nextSettings.verify
    if (Object.keys(nextSettings.advanced ?? {}).length === 0) delete nextSettings.advanced
    if (Object.keys(nextSettings.chaos ?? {}).length === 0) delete nextSettings.chaos
    onApply({ variables, settings: nextSettings })
    onClose()
  }

  const mergeImportedVariables = (imported: V1FlowVariable[]) => {
    setVariables(prev => {
      const next = [...prev]
      for (const item of imported) {
        const index = next.findIndex(existing => existing.name === item.name)
        if (index >= 0) next[index] = { ...next[index], value: item.value }
        else next.push(item)
      }
      return next
    })
  }

  return (
    <>
    <Drawer
      open
      width={920}
      title={t('cases.settings.title')}
      subtitle={t('cases.settings.subtitle')}
      onClose={onClose}
      footer={
        <div className="ml-auto flex gap-2">
          <button type="button" className="btn btn-sm" onClick={onClose}>
            {t('cases.settings.cancel')}
          </button>
          <button type="button" className="btn btn-sm btn-primary" onClick={apply}>
            {t('cases.settings.apply')}
          </button>
        </div>
      }
    >
      <div className="flex flex-col gap-3">
        <div className="segmented w-fit flex-wrap">
          {TABS.map(item => (
            <button
              key={item.value}
              type="button"
              className={clsx(tab === item.value && 'is-active')}
              onClick={() => setTab(item.value)}
            >
              {t(item.labelKey)}
            </button>
          ))}
        </div>

        {tab === 'variables' ? (
          <div className="flex flex-col gap-2">
            <div className="flex flex-wrap items-start justify-between gap-2">
              <p className="text-[11px] text-subtle">
                {t('cases.settings.variablesHint')}
              </p>
              <button
                type="button"
                className="btn btn-xs shrink-0"
                title={t('cases.settings.importEnvTitle')}
                onClick={() => setEnvImportOpen(true)}
              >
                {t('cases.settings.importEnv')}
              </button>
            </div>
            <VariablesEditor variables={variables} onChange={setVariables} addLabel={t('cases.settings.addVariable')} />
          </div>
        ) : null}

        {tab === 'load' ? (
          <div className="grid gap-3 md:grid-cols-2">
            <div className="flex flex-col gap-2">
              <div className="grid grid-cols-2 gap-2">
                <Field label={t('cases.settings.protocol')}>
                  <Select
                    className="input h-8"
                    value={protocol}
                    onChange={event => patchSettings({ protocol: event.target.value })}
                  >
                    <option value="http">http</option>
                    <option value="grpc">grpc</option>
                    <option value="websocket">websocket</option>
                    <option value="kafka">kafka</option>
                    <option value="redis">redis</option>
                    <option value="mqtt">mqtt</option>
                    <option value="socket">socket (tcp / udp)</option>
                  </Select>
                </Field>
                <Field label={t('cases.settings.defaultEnv')}>
                  <Select
                    className="input h-8"
                    value={settings.environment ?? ''}
                    onChange={event => patchSettings({ environment: event.target.value })}
                  >
                    <option value="">{t('cases.settings.noEnvSelected')}</option>
                    {defaultEnvOptions.map(name => (
                      <option key={name} value={name}>
                        {name}
                        {localEnvironmentNames.includes(name) ? '' : t('cases.settings.globalSuffix')}
                      </option>
                    ))}
                  </Select>
                </Field>
                <Field
                  label={t('cases.settings.concurrency')}
                  hint={settings.scenarios?.length ? t('cases.settings.scenarios.concurrencyHint') : undefined}
                >
                  {settings.scenarios?.length ? (
                    <input
                      className="input h-8 font-mono text-[11px]"
                      disabled
                      value={settings.scenarios.reduce((sum, item) => sum + (Number(item.concurrency) || 0), 0)}
                    />
                  ) : (
                    <TemplateInput
                      value={settings.concurrency ?? ''}
                      onChange={next => patchSettings({ concurrency: next })}
                      placeholder={t('cases.settings.concurrencyPlaceholder')}
                      variables={variableNames}
                      mono
                    />
                  )}
                </Field>
                <Field label={t('cases.settings.requests')}>
                  <TemplateInput
                    value={settings.requests ?? ''}
                    onChange={next => patchSettings({ requests: next })}
                    placeholder={t('cases.settings.requestsPlaceholder')}
                    variables={variableNames}
                    mono
                  />
                </Field>
                <Field label={t('cases.settings.duration')}>
                  <TemplateInput
                    value={settings.duration ?? ''}
                    onChange={next => patchSettings({ duration: next })}
                    placeholder={t('cases.settings.durationPlaceholder')}
                    variables={variableNames}
                    mono
                  />
                </Field>
                <Field label={t('cases.settings.timeout')}>
                  <TemplateInput
                    value={settings.timeout ?? ''}
                    onChange={next => patchSettings({ timeout: next })}
                    placeholder={t('cases.settings.timeoutPlaceholder')}
                    variables={variableNames}
                    mono
                  />
                </Field>
              </div>
              {protocol === 'kafka' ? (
                <>
                  <div className="grid grid-cols-2 gap-2">
                    <Field label={t('cases.settings.kafkaTopic')} hint={t('cases.settings.kafkaTopicHint')}>
                      <TemplateInput
                        value={settings.topic ?? ''}
                        onChange={next => patchSettings({ topic: next || undefined })}
                        placeholder="stream.facts.direct"
                        variables={variableNames}
                        mono
                      />
                    </Field>
                    <Field label={t('cases.settings.kafkaKey')}>
                      <TemplateInput
                        value={settings.key ?? ''}
                        onChange={next => patchSettings({ key: next || undefined })}
                        placeholder="acct-{{randomInt 1 100}}"
                        variables={variableNames}
                        mono
                      />
                    </Field>
                  </div>
                  <Field label={t('cases.settings.kafkaBrokers')} hint={t('cases.settings.kafkaBrokersHint')}>
                    <StringListEditor
                      items={kafka.brokers}
                      onChange={brokers => patchKafka({ brokers })}
                      placeholder="127.0.0.1:9092"
                      addLabel={t('cases.settings.addBroker')}
                    />
                  </Field>
                  <div className="grid grid-cols-2 gap-2">
                    <Field label={t('cases.settings.kafkaCodec')}>
                      <Select
                        className="input h-8"
                        value={kafka.codec || 'raw'}
                        onChange={event => patchKafka({ codec: event.target.value })}
                      >
                        <option value="raw">raw</option>
                        <option value="json">json</option>
                        <option value="protobuf">protobuf</option>
                      </Select>
                    </Field>
                    <Field label={t('cases.settings.kafkaAcks')}>
                      <Select
                        className="input h-8"
                        value={kafka.acks || 'all'}
                        onChange={event => patchKafka({ acks: event.target.value })}
                      >
                        <option value="all">all</option>
                        <option value="leader">leader</option>
                        <option value="none">none</option>
                      </Select>
                    </Field>
                    <Field label={t('cases.settings.kafkaCompression')}>
                      <Select
                        className="input h-8"
                        value={kafka.compression || 'none'}
                        onChange={event => patchKafka({ compression: event.target.value })}
                      >
                        <option value="none">none</option>
                        <option value="gzip">gzip</option>
                        <option value="snappy">snappy</option>
                        <option value="lz4">lz4</option>
                        <option value="zstd">zstd</option>
                      </Select>
                    </Field>
                    <Field label={t('cases.settings.kafkaPartitioner')}>
                      <Select
                        className="input h-8"
                        value={kafka.partitioner || 'hash'}
                        onChange={event => patchKafka({ partitioner: event.target.value })}
                      >
                        <option value="hash">hash</option>
                        <option value="round_robin">round_robin</option>
                        <option value="least_bytes">least_bytes</option>
                      </Select>
                    </Field>
                  </div>
                </>
              ) : protocol === 'redis' ? (
                <>
                  <Field label={t('cases.settings.redisCommand')} hint={t('cases.settings.redisCommandHint')}>
                    <TemplateInput
                      value={settings.command ?? ''}
                      onChange={next => patchSettings({ command: next || undefined })}
                      placeholder="SET session:{{randomInt 1 1000}} value EX 60"
                      variables={variableNames}
                      mono
                    />
                  </Field>
                  <Field label={t('cases.settings.redisArgs')}>
                    <StringListEditor
                      items={settings.args}
                      onChange={args => patchSettings({ args })}
                      placeholder={t('cases.settings.redisArgsPlaceholder')}
                      addLabel={t('cases.settings.addArg')}
                    />
                  </Field>
                  <div className="grid grid-cols-2 gap-2">
                    <Field label={t('cases.settings.redisAddr')}>
                      <TemplateInput
                        value={redis.addr ?? ''}
                        onChange={next => patchRedis({ addr: next })}
                        placeholder="127.0.0.1:6379"
                        variables={variableNames}
                        mono
                      />
                    </Field>
                    <Field label={t('cases.settings.redisPassword')}>
                      <TemplateInput
                        value={redis.password ?? ''}
                        onChange={next => patchRedis({ password: next })}
                        placeholder={t('cases.settings.redisPasswordPlaceholder')}
                        variables={variableNames}
                        mono
                      />
                    </Field>
                    <Field label={t('cases.settings.redisDb')}>
                      <input
                        className="input h-8"
                        type="number"
                        min={0}
                        value={redis.db ?? 0}
                        onChange={event => patchRedis({ db: Number(event.target.value) || 0 })}
                      />
                    </Field>
                    <Field label={t('cases.settings.redisPoolSize')}>
                      <input
                        className="input h-8"
                        type="number"
                        min={0}
                        value={redis.pool_size ?? 0}
                        placeholder={t('cases.settings.redisPoolPlaceholder')}
                        onChange={event => patchRedis({ pool_size: Number(event.target.value) || 0 })}
                      />
                    </Field>
                  </div>
                </>
              ) : protocol === 'mqtt' ? (
                <>
                  <div className="grid grid-cols-2 gap-2">
                    <Field label={t('cases.settings.mqttBroker')} hint={t('cases.settings.mqttBrokerHint')}>
                      <TemplateInput
                        value={mqtt.broker ?? ''}
                        onChange={next => patchMqtt({ broker: next })}
                        placeholder="tcp://127.0.0.1:1883"
                        variables={variableNames}
                        mono
                      />
                    </Field>
                    <Field label={t('cases.settings.mqttTopic')} hint={t('cases.settings.mqttTopicHint')}>
                      <TemplateInput
                        value={settings.topic ?? ''}
                        onChange={next => patchSettings({ topic: next || undefined })}
                        placeholder="devices/{{randomInt 1 10000}}/telemetry"
                        variables={variableNames}
                        mono
                      />
                    </Field>
                    <Field label={t('cases.settings.mqttUsername')}>
                      <TemplateInput
                        value={mqtt.username ?? ''}
                        onChange={next => patchMqtt({ username: next })}
                        variables={variableNames}
                        mono
                      />
                    </Field>
                    <Field label={t('cases.settings.mqttPassword')}>
                      <TemplateInput
                        value={mqtt.password ?? ''}
                        onChange={next => patchMqtt({ password: next })}
                        placeholder={'{{env "MQTT_PASSWORD"}}'}
                        variables={variableNames}
                        mono
                      />
                    </Field>
                    <Field label="QoS" hint={t('cases.settings.mqttQosHint')}>
                      <Select
                        className="input h-8"
                        value={String(mqtt.qos ?? 0)}
                        onChange={event => patchMqtt({ qos: Number(event.target.value) })}
                      >
                        <option value="0">{t('cases.settings.mqttQos0')}</option>
                        <option value="1">{t('cases.settings.mqttQos1')}</option>
                        <option value="2">{t('cases.settings.mqttQos2')}</option>
                      </Select>
                    </Field>
                    <Field label={t('cases.settings.mqttClientIdPrefix')} hint={t('cases.settings.mqttClientIdPrefixHint')}>
                      <input
                        className="input h-8 font-mono"
                        value={mqtt.client_id_prefix ?? ''}
                        placeholder="go-stress"
                        onChange={event => patchMqtt({ client_id_prefix: event.target.value })}
                      />
                    </Field>
                  </div>
                  <div className="flex flex-wrap gap-4 text-xs text-muted-fg">
                    <label className="flex items-center gap-2" title={t('cases.settings.mqttRetainHint')}>
                      <input
                        type="checkbox"
                        className="size-3.5 accent-[var(--primary)]"
                        checked={mqtt.retain ?? false}
                        onChange={event => patchMqtt({ retain: event.target.checked })}
                      />
                      {t('cases.settings.mqttRetain')}
                    </label>
                    <label className="flex items-center gap-2" title={t('cases.settings.mqttPersistentHint')}>
                      <input
                        type="checkbox"
                        className="size-3.5 accent-[var(--primary)]"
                        checked={mqtt.persistent_session ?? false}
                        onChange={event => patchMqtt({ persistent_session: event.target.checked })}
                      />
                      {t('cases.settings.mqttPersistent')}
                    </label>
                    <label className="flex items-center gap-2" title={t('cases.settings.mqttDryRunHint')}>
                      <input
                        type="checkbox"
                        className="size-3.5 accent-[var(--primary)]"
                        checked={mqtt.dry_run ?? false}
                        onChange={event => patchMqtt({ dry_run: event.target.checked })}
                      />
                      {t('cases.settings.mqttDryRun')}
                    </label>
                  </div>
                </>
              ) : protocol === 'socket' ? (
                <>
                  <Field label={t('cases.settings.socketUrl')} hint={t('cases.inspector.socketUrlHint')}>
                    <TemplateInput
                      value={settings.url ?? ''}
                      onChange={next => patchSettings({ url: next })}
                      placeholder="tcp://127.0.0.1:9000"
                      variables={variableNames}
                      mono
                    />
                  </Field>
                  <SocketFields value={settings.socket} onChange={socket => patchSettings({ socket })} />
                </>
              ) : (
                <>
                  <Field label={t('cases.settings.commonHost')}>
                    <TemplateInput
                      value={settings.host ?? ''}
                      onChange={next => patchSettings({ host: next })}
                      placeholder="https://api.example.com"
                      variables={variableNames}
                      mono
                    />
                  </Field>
                  <Field label={t('cases.settings.topUrl')} hint={t('cases.settings.topUrlHint')}>
                    <TemplateInput
                      value={settings.url ?? ''}
                      onChange={next => patchSettings({ url: next })}
                      placeholder={t('cases.settings.topUrlPlaceholder')}
                      variables={variableNames}
                      mono
                    />
                  </Field>
                </>
              )}
              <div className="grid grid-cols-2 gap-2">
                <Field label={t('cases.settings.runMode')}>
                  <input
                    className="input h-8"
                    value={settings.run_mode ?? ''}
                    placeholder={t('cases.settings.runModePlaceholder')}
                    onChange={event => patchSettings({ run_mode: event.target.value || undefined })}
                  />
                </Field>
                <Field label={t('cases.settings.storage')}>
                  <input
                    className="input h-8"
                    value={settings.storage ?? ''}
                    placeholder={t('cases.settings.storagePlaceholder')}
                    onChange={event => patchSettings({ storage: event.target.value || undefined })}
                  />
                </Field>
              </div>
            </div>
            <div className="flex flex-col gap-2">
              <Field label={t('cases.settings.commonHeaders')}>
                <RecordEditor
                  value={settings.headers}
                  onChange={headers => patchSettings({ headers })}
                  keyPlaceholder={t('cases.settings.headerKeyPlaceholder')}
                  valuePlaceholder={t('cases.settings.headerValuePlaceholder')}
                  emptyHint={t('cases.settings.commonHeadersEmpty')}
                />
              </Field>
              <Field label={t('cases.settings.commonBody')}>
                <TemplateTextarea
                  value={settings.body ?? ''}
                  onChange={next => patchSettings({ body: next })}
                  placeholder={t('cases.settings.commonBodyPlaceholder')}
                  variables={variableNames}
                  rows={4}
                  mono
                />
              </Field>
              <Field label={t('cases.settings.globalThinkTime')}>
                <ThinkTimeEditor
                  value={settings.think_time}
                  onChange={next => patchSettings({ think_time: next })}
                  variables={variableNames}
                />
              </Field>
            </div>
            <div className="md:col-span-2">
              <Field label={t('cases.settings.commonVerify')}>
                <label className="mb-2 flex items-center gap-2 text-xs text-muted-fg">
                  <input
                    type="checkbox"
                    className="size-3.5 accent-[var(--primary)]"
                    checked={Boolean(globalVerify)}
                    onChange={event =>
                      patchSettings({
                        verify: event.target.checked
                          ? { type: 'STATUS_CODE', operator: 'eq', expect: 200 }
                          : undefined,
                      })
                    }
                  />
                  {t('cases.settings.commonVerifyLabel')}
                </label>
                {globalVerify ? (
                  <VerifyEditor
                    rules={[globalVerify]}
                    onChange={(rules: V1FlowVerifyConfig[]) =>
                      patchSettings({ verify: rules[0] ?? { type: 'STATUS_CODE' } })
                    }
                  />
                ) : null}
              </Field>
            </div>
            <div className="md:col-span-2">
              <Field label={t('cases.settings.thresholds')} hint={t('cases.settings.thresholdsHint')}>
                <ThresholdsEditor
                  value={settings.thresholds}
                  onChange={thresholds => patchSettings({ thresholds })}
                />
              </Field>
            </div>
            <div className="md:col-span-2">
              <AbortEditor abort={settings.abort_on_fail} apdexT={settings.apdex_t} onChange={patchSettings} />
            </div>
            <div className="md:col-span-2">
              <BreakpointEditor value={settings.breakpoint} onChange={breakpoint => patchSettings({ breakpoint })} />
            </div>
            <div className="md:col-span-2">
              <Field label={t('cases.settings.monitor.title')} hint={t('cases.settings.monitor.hint')}>
                <MonitorEditor value={settings.monitor} onChange={monitor => patchSettings({ monitor })} />
              </Field>
            </div>
          </div>
        ) : null}

        {tab === 'advanced' ? (
          <div className="grid gap-3 md:grid-cols-2">
            <div className="flex flex-col gap-2">
              <Field label={t('cases.settings.breakerSection')}>
                <label className="mb-1.5 flex items-center gap-2 text-xs text-muted-fg">
                  <input
                    type="checkbox"
                    className="size-3.5 accent-[var(--primary)]"
                    checked={advanced.enable_breaker ?? false}
                    onChange={event => patchAdvanced({ enable_breaker: event.target.checked })}
                  />
                  {t('cases.settings.enableBreaker')}
                </label>
                <div className="grid grid-cols-2 gap-2">
                  <Field label={t('cases.settings.maxFailures')}>
                    <input
                      className="input h-8"
                      type="number"
                      min={0}
                      value={advanced.max_failures ?? 0}
                      onChange={event => patchAdvanced({ max_failures: Number(event.target.value) || 0 })}
                    />
                  </Field>
                  <Field label={t('cases.settings.resetTimeout')}>
                    <input
                      className="input h-8 font-mono text-[11px]"
                      value={advanced.reset_timeout ?? ''}
                      placeholder={t('cases.settings.resetTimeoutPlaceholder')}
                      onChange={event => patchAdvanced({ reset_timeout: event.target.value })}
                    />
                  </Field>
                </div>
                <label className="mt-2 flex items-center gap-2 text-xs text-muted-fg">
                  <input
                    type="checkbox"
                    className="size-3.5 accent-[var(--primary)]"
                    checked={advanced.enable_retry ?? false}
                    onChange={event => patchAdvanced({ enable_retry: event.target.checked })}
                  />
                  {t('cases.settings.enableRetry')}
                </label>
                <div className="mt-2 grid grid-cols-2 gap-2">
                  <Field label={t('cases.settings.maxRetries')}>
                    <input
                      className="input h-8"
                      type="number"
                      min={0}
                      value={advanced.max_retries ?? 0}
                      onChange={event => patchAdvanced({ max_retries: Number(event.target.value) || 0 })}
                    />
                  </Field>
                  <Field label={t('cases.settings.retryInterval')}>
                    <input
                      className="input h-8 font-mono text-[11px]"
                      value={advanced.retry_interval ?? ''}
                      placeholder={t('cases.settings.retryIntervalPlaceholder')}
                      onChange={event => patchAdvanced({ retry_interval: event.target.value })}
                    />
                  </Field>
                </div>
              </Field>
              <Field label={t('cases.settings.rampUp')}>
                <input
                  className="input h-8 font-mono text-[11px]"
                  value={advanced.ramp_up ?? ''}
                  placeholder={t('cases.settings.rampUpPlaceholder')}
                  onChange={event => patchAdvanced({ ramp_up: event.target.value })}
                />
              </Field>
              <Field label={t('cases.settings.targetQps')} hint={t('cases.settings.targetQpsHint')}>
                <input
                  className="input h-8"
                  type="number"
                  min={0}
                  value={advanced.target_qps ?? 0}
                  onChange={event => patchAdvanced({ target_qps: Number(event.target.value) || 0 })}
                />
              </Field>
              <Field label={t('cases.settings.maxConcurrency')} hint={t('cases.settings.maxConcurrencyHint')}>
                <input
                  className="input h-8"
                  type="number"
                  min={0}
                  value={Number(advanced.max_concurrency ?? 0)}
                  onChange={event => patchAdvanced({ max_concurrency: String(Math.max(0, Math.floor(Number(event.target.value) || 0))) })}
                />
              </Field>
            </div>
            <div className="flex flex-col gap-2">
              <Field label={t('cases.settings.realtimeReport')}>
                <label className="mb-1.5 flex items-center gap-2 text-xs text-muted-fg">
                  <input
                    type="checkbox"
                    className="size-3.5 accent-[var(--primary)]"
                    checked={advanced.disable_realtime ?? false}
                    onChange={event => patchAdvanced({ disable_realtime: event.target.checked })}
                  />
                  {t('cases.settings.disableRealtime')}
                </label>
                <Field label={t('cases.settings.realtimePort')}>
                  <input
                    className="input h-8"
                    type="number"
                    min={0}
                    value={advanced.realtime_port ?? 0}
                    placeholder={t('cases.settings.realtimePortPlaceholder')}
                    onChange={event => patchAdvanced({ realtime_port: Number(event.target.value) || 0 })}
                  />
                </Field>
              </Field>
              <Field label={t('cases.settings.traceHeader')}>
                <label className="mb-1.5 flex items-center gap-2 text-xs text-muted-fg">
                  <input
                    type="checkbox"
                    className="size-3.5 accent-[var(--primary)]"
                    checked={advanced.disable_trace_header ?? false}
                    onChange={event => patchAdvanced({ disable_trace_header: event.target.checked })}
                  />
                  {t('cases.settings.disableTrace')}
                </label>
                <Field label={t('cases.settings.requestIdHeader')}>
                  <input
                    className="input h-8 font-mono text-[11px]"
                    value={advanced.request_id_header ?? ''}
                    placeholder={t('cases.settings.requestIdHeaderPlaceholder')}
                    onChange={event => patchAdvanced({ request_id_header: event.target.value })}
                  />
                </Field>
                <Field label={t('cases.settings.traceCapture')}>
                  <StringListEditor
                    items={advanced.trace_capture_headers}
                    onChange={trace_capture_headers => patchAdvanced({ trace_capture_headers })}
                    placeholder={t('cases.settings.traceCapturePlaceholder')}
                    addLabel={t('cases.settings.addTraceHeader')}
                  />
                </Field>
              </Field>
            </div>
            {protocol === 'http' ? (
              <>
              <div className="md:col-span-2">
                <Field label={t('cases.settings.network.title')} hint={t('cases.settings.network.hint')}>
                  <NetworkEditor
                    value={settings.http?.network}
                    onChange={network => patchSettings({ http: { ...settings.http, network } })}
                  />
                </Field>
              </div>
              <div className="md:col-span-2">
                <Field label={t('cases.settings.httpsTitle')} hint={t('cases.settings.httpsHint')}>
                  <TlsFields value={settings.http?.tls} onChange={tls => patchSettings({ http: { ...settings.http, tls } })} />
                </Field>
              </div>
              <div className="md:col-span-2">
                <Field label={t('cases.settings.cache.title')} hint={t('cases.settings.cache.hint')}>
                  <HttpCacheEditor
                    value={settings.http?.cache}
                    onChange={cache => patchSettings({ http: { ...settings.http, cache } })}
                  />
                </Field>
              </div>
              </>
            ) : null}
            <div className="md:col-span-2">
              <Field label={t('cases.settings.stages')} hint={t('cases.settings.stagesHint')}>
                <StagesEditor stages={advanced.stages} onChange={stages => patchAdvanced({ stages })} />
              </Field>
            </div>
            <div className="md:col-span-2">
              <Field label={t('cases.settings.scenarios')} hint={t('cases.settings.scenarios.hint')}>
                <ScenariosEditor
                  scenarios={settings.scenarios}
                  apiNames={requestNodeNames(flow)}
                  onChange={scenarios => patchSettings({ scenarios })}
                />
              </Field>
            </div>
          </div>
        ) : null}

        {tab === 'chaos' ? (
          <div className="flex flex-col gap-2">
            <p className="text-[11px] text-subtle">
              {t('cases.settings.chaosHint')}
            </p>
            <ChaosFields
              value={settings.chaos ?? { enabled: false }}
              onChange={chaos => patchSettings({ chaos })}
            />
            {settings.chaos ? (
              <button
                type="button"
                className="btn btn-xs w-fit btn-ghost"
                onClick={() => patchSettings({ chaos: undefined })}
              >
                {t('cases.settings.clearChaos')}
              </button>
            ) : null}
          </div>
        ) : null}

        {tab === 'data' ? (
          <div className="flex flex-col gap-3">
            <EditorSection title={t('cases.settings.connTitle')} hint={t('cases.settings.connHint')}>
              <div className="flex flex-wrap items-center gap-2">
                {connectionNames.map(name => (
                  <span key={name} className="rounded-[6px] border border-border bg-muted/40 px-2 py-0.5 font-mono text-[11px]">
                    {name}
                  </span>
                ))}
                {connectionNames.length === 0 ? (
                  <span className="text-[11px] text-subtle">{t('cases.settings.connEmpty')}</span>
                ) : null}
                <button
                  type="button"
                  className="btn btn-xs"
                  disabled={!extraObject}
                  title={extraObject ? undefined : t('cases.settings.connJsonBroken')}
                  onClick={() => setDsPickerOpen(true)}
                >
                  <IconPlus size={12} stroke={1.8} /> {t('cases.settings.connImport')}
                </button>
                <Link to="/datasource" className="text-[11px] text-primary hover:underline">
                  {t('cases.settings.connManage')}
                </Link>
              </div>
            </EditorSection>
            <DataSourcePicker
              open={dsPickerOpen}
              usedNames={connectionNames}
              onClose={() => setDsPickerOpen(false)}
              onConfirm={importDataSources}
            />
            <EditorSection title={t('cases.settings.csvTitle')} hint={t('cases.settings.csvHint')}>
              <div className="flex flex-col gap-2">
                <div className="flex flex-wrap items-center gap-2 rounded-[8px] border border-dashed border-border bg-muted/30 px-2.5 py-2">
                  <input
                    ref={csvFileRef}
                    type="file"
                    accept=".csv,text/csv"
                    className="hidden"
                    onChange={event => {
                      const file = event.target.files?.[0]
                      if (file) void handleCsvFile(file)
                      event.target.value = ''
                    }}
                  />
                  <button
                    type="button"
                    className="btn btn-xs"
                    onClick={() => csvFileRef.current?.click()}
                  >
                    <IconUpload size={12} stroke={1.8} /> {t('cases.settings.chooseCsv')}
                  </button>
                  <button type="button" className="btn btn-xs" onClick={downloadCsvTemplate}>
                    <IconDownload size={12} stroke={1.8} /> {t('cases.settings.downloadCsv')}
                  </button>
                  <span className="text-[11px] text-subtle">
                    {t('cases.settings.csvTip')}
                  </span>
                </div>
                {csvPreview ? (
                  <div className="flex flex-col gap-1.5 rounded-[8px] border border-border bg-background p-2">
                    <div className="flex flex-wrap items-center gap-2 text-[11px] text-subtle">
                      <span className="font-medium text-foreground">{csvPreview.name}</span>
                      <span>{t('cases.settings.csvRows', { count: csvPreview.rows.length })}</span>
                      <span>{t('cases.settings.csvCols', { count: csvPreview.rows[0]?.length ?? 0 })}</span>
                      <span>
                        {t('cases.settings.csvDelimiter')}
                        {csvPreview.delimiter === '\t' ? 'Tab' : csvPreview.delimiter}
                      </span>
                      <button
                        type="button"
                        className="btn btn-xs btn-ghost ml-auto"
                        onClick={() => setCsvPreview(null)}
                      >
                        {t('cases.settings.csvClosePreview')}
                      </button>
                    </div>
                    <div className="max-h-[160px] overflow-auto rounded border border-border">
                      <table className="w-full border-collapse text-left font-mono text-[10px]">
                        <thead className="bg-muted/50 text-muted-fg">
                          <tr>
                            {(csvPreview.rows[0] ?? []).map((cell, index) => (
                              <th
                                key={index}
                                className="border-b border-border px-2 py-1 font-medium"
                              >
                                {cell || `column_${index + 1}`}
                              </th>
                            ))}
                          </tr>
                        </thead>
                        <tbody>
                          {csvPreview.rows.slice(1, 6).map((row, rowIndex) => (
                            <tr
                              key={rowIndex}
                              className="border-b border-border/60 last:border-b-0"
                            >
                              {row.map((cell, cellIndex) => (
                                <td key={cellIndex} className="px-2 py-1 text-muted-fg">
                                  {cell}
                                </td>
                              ))}
                            </tr>
                          ))}
                        </tbody>
                      </table>
                    </div>
                    {csvPreview.rows.length > 6 ? (
                      <p className="text-[10px] text-subtle">{t('cases.settings.csvPreviewHint')}</p>
                    ) : null}
                  </div>
                ) : null}
              </div>
              <div className="grid grid-cols-2 gap-2">
                <Field label={t('cases.settings.csvPath')}>
                  <TemplateInput
                    value={csv.path ?? ''}
                    onChange={next => patchCsv({ path: next })}
                    placeholder="data/users.csv"
                    variables={variableNames}
                    mono
                  />
                </Field>
                <Field label={t('cases.settings.csvDelimiterLabel')}>
                  <input
                    className="input h-8 font-mono text-[11px]"
                    value={csv.delimiter ?? ''}
                    placeholder=","
                    onChange={event => patchCsv({ delimiter: event.target.value })}
                  />
                </Field>
                <Field label={t('cases.settings.csvSharing')}>
                  <Select
                    className="input h-8"
                    value={csv.sharing || ''}
                    onChange={event => patchCsv({ sharing: event.target.value })}
                  >
                    <option value="">{t('cases.settings.csvSharingDefault')}</option>
                    <option value="all">{t('cases.settings.csvSharingAll')}</option>
                    <option value="vu">{t('cases.settings.csvSharingVu')}</option>
                  </Select>
                </Field>
                <Field label={t('cases.settings.csvShard')}>
                  <div className="flex gap-2">
                    <input
                      className="input h-8"
                      type="number"
                      min={0}
                      value={csv.shard_index ?? 0}
                      placeholder="shard_index"
                      onChange={event => patchCsv({ shard_index: Number(event.target.value) || 0 })}
                    />
                    <input
                      className="input h-8"
                      type="number"
                      min={0}
                      value={csv.shard_count ?? 0}
                      placeholder="shard_count"
                      onChange={event => patchCsv({ shard_count: Number(event.target.value) || 0 })}
                    />
                  </div>
                </Field>
              </div>
              <Field label={t('cases.settings.csvColumns')}>
                <StringListEditor
                  items={csv.variables}
                  onChange={variablesList => patchCsv({ variables: variablesList })}
                  placeholder={t('cases.settings.csvColumnsPlaceholder')}
                  addLabel={t('cases.settings.addColumn')}
                />
              </Field>
              <div className="grid grid-cols-2 gap-2">
                <label className="flex items-center gap-2 text-xs text-muted-fg">
                  <input
                    type="checkbox"
                    className="size-3.5 accent-[var(--primary)]"
                    checked={csv.ignore_first_line ?? false}
                    onChange={event => patchCsv({ ignore_first_line: event.target.checked })}
                  />
                  {t('cases.settings.csvIgnoreHeader')}
                </label>
                <label className="flex items-center gap-2 text-xs text-muted-fg">
                  <input
                    type="checkbox"
                    className="size-3.5 accent-[var(--primary)]"
                    checked={csv.recycle ?? false}
                    onChange={event => patchCsv({ recycle: event.target.checked })}
                  />
                  {t('cases.settings.csvRecycle')}
                </label>
                <label className="flex items-center gap-2 text-xs text-muted-fg">
                  <input
                    type="checkbox"
                    className="size-3.5 accent-[var(--primary)]"
                    checked={csv.bind_row ?? false}
                    onChange={event => patchCsv({ bind_row: event.target.checked })}
                  />
                  {t('cases.settings.csvBindRow')}
                </label>
                <Field label={t('cases.settings.csvRotateRows')}>
                  <input
                    className="input h-8"
                    type="number"
                    min={0}
                    value={csv.rotate_rows ?? 0}
                    onChange={event => patchCsv({ rotate_rows: Number(event.target.value) || 0 })}
                  />
                </Field>
              </div>
            </EditorSection>
            <EditorSection title={t('cases.settings.envSection')} hint={t('cases.settings.envSectionHint')}>
              <EnvironmentsEditor
                environments={settings.environments}
                defaultEnvironment={settings.environment}
                globalEnvironments={globalEnvironments}
                onChange={environments => patchSettings({ environments })}
                onDefaultChange={name => patchSettings({ environment: name })}
              />
            </EditorSection>
          </div>
        ) : null}

        {tab === 'extra' ? (
          <div className="flex flex-col gap-2">
            <p className="text-[11px] text-subtle">
              {t('cases.settings.extraHint')}
            </p>
            <TemplateTextarea
              value={extraText}
              onChange={next => {
                setExtraText(next)
                setExtraError('')
              }}
              rows={16}
              mono
              placeholder='{"connections":{"mysql":{"type":"mysql","dsn":"..."}}}'
            />
            {extraError ? (
              <p className="text-[11px] text-danger">
                {t('cases.settings.jsonParseFailedWith', { error: extraError })}
              </p>
            ) : null}
            <p className="text-[11px] text-subtle">
              {t('cases.settings.extraKeysExample', { keys: EXTRA_KEYS.join(' / ') })}
            </p>
          </div>
        ) : null}
      </div>
    </Drawer>
    {envImportOpen ? (
      <EnvImportDrawer
        onClose={() => setEnvImportOpen(false)}
        onImport={mergeImportedVariables}
      />
    ) : null}
    </>
  )
}
