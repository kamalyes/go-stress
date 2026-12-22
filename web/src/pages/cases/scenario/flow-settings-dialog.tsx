/**
 * 流程设置弹窗：变量、压测参数、高级与熔断、故障注入、数据与环境、更多 JSON
 *
 * 覆盖 V1FlowSettings 的常用字段；低频字段通过「更多 JSON」直接编辑，
 * 保证 UI 与 YAML 视图都能触达 config.Config 的全部能力。
 *
 * [EN] Flow settings dialog covering variables, load params, advanced, chaos, data/env and raw JSON.
 */
import { Select } from '@/components/select'
import { useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { Link } from 'react-router'
import clsx from 'clsx'
import { IconGlobe, IconPlus, IconTrash } from '@tabler/icons-react'
import { Field } from '@/components/ui'
import { api, type EnvironmentSetting } from '@/lib/api'
import { TemplateInput, TemplateTextarea } from '@/components/template-input'
import { Drawer } from '@/components/drawer'
import type {
  V1Flow,
  V1FlowAdvancedConfig,
  V1FlowEnvironmentConfig,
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

export type SettingsTab = 'variables' | 'load' | 'advanced' | 'chaos' | 'data' | 'extra'

const TABS: Array<{ value: SettingsTab; label: string }> = [
  { value: 'variables', label: '流程变量' },
  { value: 'load', label: '压测参数' },
  { value: 'advanced', label: '高级与熔断' },
  { value: 'chaos', label: '故障注入' },
  { value: 'data', label: '数据与环境' },
  { value: 'extra', label: '更多 JSON' },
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
            placeholder="指标名，如 http_req_duration"
            onChange={event =>
              commit(entries.map((item, i) => (i === index ? { ...item, key: event.target.value } : item)))
            }
          />
          <input
            className="input h-7 min-w-0 flex-1 font-mono text-[11px]"
            value={row.values}
            placeholder="达标线，逗号分隔，如 p(95)<500, avg<300"
            onChange={event =>
              commit(entries.map((item, i) => (i === index ? { ...item, values: event.target.value } : item)))
            }
          />
          <button
            type="button"
            className="btn btn-xs btn-ghost"
            title="移除"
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
        <IconPlus size={12} stroke={1.8} /> 添加达标线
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
  const list = stages ?? []
  const patch = (index: number, part: Partial<V1FlowStage>) => {
    onChange(list.map((item, i) => (i === index ? { ...item, ...part } : item)))
  }
  return (
    <div className="flex flex-col gap-1.5">
      {list.length === 0 ? (
        <p className="rounded-[8px] border border-dashed border-border px-2.5 py-2 text-[11px] text-subtle">
          未配置分阶段负载：可添加「时长 + 目标 QPS」阶段做阶梯压测
        </p>
      ) : null}
      {list.map((stage, index) => (
        <div key={index} className="flex items-center gap-1.5">
          <input
            className="input h-7 min-w-0 flex-1 font-mono text-[11px]"
            value={stage.duration ?? ''}
            placeholder="阶段时长，如 30s"
            onChange={event => patch(index, { duration: event.target.value })}
          />
          <input
            className="input h-7 w-28 shrink-0"
            type="number"
            min={0}
            value={stage.target_qps ?? 0}
            placeholder="目标 QPS"
            onChange={event => patch(index, { target_qps: Number(event.target.value) || 0 })}
          />
          <Select
            className="input h-7 w-24 shrink-0"
            value={stage.mode ?? ''}
            title="控速模式：linear 线性 / step 阶梯"
            onChange={event => patch(index, { mode: event.target.value || undefined })}
          >
            <option value="">linear</option>
            <option value="linear">linear</option>
            <option value="step">step</option>
          </Select>
          <button
            type="button"
            className="btn btn-xs btn-ghost"
            title="移除阶段"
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
        <IconPlus size={12} stroke={1.8} /> 添加阶段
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
          <option value="">{names.length === 0 ? '还没有环境' : '选择环境…'}</option>
          {names.map(name => (
            <option key={name} value={name}>
              {name}
              {name === defaultEnvironment ? '（默认）' : ''}
            </option>
          ))}
        </Select>
        <button
          type="button"
          className="btn btn-xs"
          disabled={!active}
          onClick={() => onDefaultChange(active === defaultEnvironment ? '' : active)}
        >
          {active === defaultEnvironment ? '取消默认' : '设为默认'}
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
          删除环境
        </button>
      </div>
      <div className="flex items-center gap-1.5">
        <input
          className="input h-8 flex-1"
          value={newName}
          placeholder="新环境名称，如 staging"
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
          <IconPlus size={12} stroke={1.8} /> 新建环境
        </button>
      </div>
      {active ? (
        <div className="flex flex-col gap-2 rounded-[8px] border border-border p-2.5">
          <Field label="环境 Host">
            <TemplateInput
              value={current.host ?? ''}
              onChange={next => patch({ host: next })}
              placeholder="https://staging.example.com"
              mono
            />
          </Field>
          <Field label="环境公共请求头" hint="值支持模板函数，如 {{randomString 8}}">
            <RecordEditor
              value={current.headers}
              onChange={headers => patch({ headers })}
              keyPlaceholder="Header 名"
              valuePlaceholder="值，支持 {{randomString 8}}"
              emptyHint="无环境请求头"
              templateValues
              variables={variableRows
                .map(item => item.name?.trim())
                .filter((name): name is string => Boolean(name))}
            />
          </Field>
          <Field label="环境变量" hint="变量值支持模板函数，加载时按当前环境求值">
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
          <Field label="凭证映射" hint="变量名 → 凭证库里的键">
            <RecordEditor
              value={current.secrets}
              onChange={secrets => patch({ secrets })}
              keyPlaceholder="变量名"
              valuePlaceholder="凭证键"
              emptyHint="无凭证映射"
            />
          </Field>
        </div>
      ) : null}

      {globalEnvironments.length > 0 ? (
        <div className="flex flex-col gap-1.5 rounded-[8px] border border-border p-2.5">
          <div className="flex items-center justify-between gap-2">
            <span className="flex items-center gap-1.5 text-xs font-medium">
              <IconGlobe size={13} stroke={1.8} className="text-subtle" />
              全局环境
            </span>
            <Link
              to="/environments"
              target="_blank"
              rel="noreferrer"
              className="text-[11px] text-primary hover:underline"
            >
              去环境配置维护
            </Link>
          </div>
          <span className="text-[11px] text-subtle">
            全局环境可被所有用例复用；配置里的本地环境同名时会覆盖全局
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
                    {isDefault ? '取消默认' : '设为默认'}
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
  const [tab, setTab] = useState<SettingsTab>(initialTab)
  const [variables, setVariables] = useState<V1FlowVariable[]>(() => cloneFlow(flow.variables ?? []))
  const [settings, setSettings] = useState<V1FlowSettings>(() => cloneFlow(flow.settings ?? {}))
  const [extraText, setExtraText] = useState(() => JSON.stringify(pickExtra(flow.settings ?? {}), null, 2))
  const [extraError, setExtraError] = useState('')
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
  const protocol = (settings.protocol || 'http').toLowerCase()
  const patchKafka = (part: NonNullable<V1FlowSettings['kafka']>) =>
    patchSettings({ kafka: { ...kafka, ...part } })
  const patchRedis = (part: NonNullable<V1FlowSettings['redis']>) =>
    patchSettings({ redis: { ...redis, ...part } })
  const patchCsv = (part: NonNullable<V1FlowSettings['csv_data']>) =>
    patchSettings({ csv_data: { ...csv, ...part } })
  const globalVerify = settings.verify

  const apply = () => {
    let extra: Record<string, unknown> = {}
    if (extraText.trim()) {
      try {
        const parsed = JSON.parse(extraText) as unknown
        if (!parsed || typeof parsed !== 'object' || Array.isArray(parsed)) {
          setExtraError('更多 JSON 必须是一个对象')
          setTab('extra')
          return
        }
        extra = parsed as Record<string, unknown>
      } catch (error) {
        setExtraError(error instanceof Error ? error.message : 'JSON 解析失败')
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

  return (
    <Drawer
      open
      width={920}
      title="流程设置"
      subtitle="全局变量、负载参数、环境与高级选项"
      onClose={onClose}
      footer={
        <div className="ml-auto flex gap-2">
          <button type="button" className="btn btn-sm" onClick={onClose}>
            取消
          </button>
          <button type="button" className="btn btn-sm btn-primary" onClick={apply}>
            应用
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
              {item.label}
            </button>
          ))}
        </div>

        {tab === 'variables' ? (
          <div className="flex flex-col gap-2">
            <p className="text-[11px] text-subtle">
              流程变量在请求 URL、请求头、请求体、条件表达式里用 {'{{.变量名}}'} 引用；
              单步试跑的提取结果可以一键回填到这里
            </p>
            <VariablesEditor variables={variables} onChange={setVariables} addLabel="添加变量" />
          </div>
        ) : null}

        {tab === 'load' ? (
          <div className="grid gap-3 md:grid-cols-2">
            <div className="flex flex-col gap-2">
              <div className="grid grid-cols-2 gap-2">
                <Field label="协议">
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
                  </Select>
                </Field>
                <Field label="默认环境">
                  <Select
                    className="input h-8"
                    value={settings.environment ?? ''}
                    onChange={event => patchSettings({ environment: event.target.value })}
                  >
                    <option value="">不使用环境</option>
                    {defaultEnvOptions.map(name => (
                      <option key={name} value={name}>
                        {name}
                        {localEnvironmentNames.includes(name) ? '' : '（全局）'}
                      </option>
                    ))}
                  </Select>
                </Field>
                <Field label="并发数">
                  <TemplateInput
                    value={settings.concurrency ?? ''}
                    onChange={next => patchSettings({ concurrency: next })}
                    placeholder="例如 10"
                    variables={variableNames}
                    mono
                  />
                </Field>
                <Field label="每并发请求数">
                  <TemplateInput
                    value={settings.requests ?? ''}
                    onChange={next => patchSettings({ requests: next })}
                    placeholder="例如 100"
                    variables={variableNames}
                    mono
                  />
                </Field>
                <Field label="持续时长">
                  <TemplateInput
                    value={settings.duration ?? ''}
                    onChange={next => patchSettings({ duration: next })}
                    placeholder="例如 30s，留空按请求数"
                    variables={variableNames}
                    mono
                  />
                </Field>
                <Field label="单请求超时">
                  <TemplateInput
                    value={settings.timeout ?? ''}
                    onChange={next => patchSettings({ timeout: next })}
                    placeholder="例如 10s"
                    variables={variableNames}
                    mono
                  />
                </Field>
              </div>
              {protocol === 'kafka' ? (
                <>
                  <div className="grid grid-cols-2 gap-2">
                    <Field label="公共 Topic" hint="单接口用例使用；节点未填 topic 时继承">
                      <TemplateInput
                        value={settings.topic ?? ''}
                        onChange={next => patchSettings({ topic: next || undefined })}
                        placeholder="stream.facts.direct"
                        variables={variableNames}
                        mono
                      />
                    </Field>
                    <Field label="公共分区键">
                      <TemplateInput
                        value={settings.key ?? ''}
                        onChange={next => patchSettings({ key: next || undefined })}
                        placeholder="acct-{{randomInt 1 100}}"
                        variables={variableNames}
                        mono
                      />
                    </Field>
                  </div>
                  <Field label="Kafka Broker 列表" hint="broker 地址，如 127.0.0.1:9092">
                    <StringListEditor
                      items={kafka.brokers}
                      onChange={brokers => patchKafka({ brokers })}
                      placeholder="127.0.0.1:9092"
                      addLabel="添加 Broker"
                    />
                  </Field>
                  <div className="grid grid-cols-2 gap-2">
                    <Field label="消息编码">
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
                    <Field label="写入确认">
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
                    <Field label="压缩算法">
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
                    <Field label="分区器">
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
                  <Field label="公共命令" hint="单接口用例使用；节点未填 command 时继承">
                    <TemplateInput
                      value={settings.command ?? ''}
                      onChange={next => patchSettings({ command: next || undefined })}
                      placeholder="SET session:{{randomInt 1 1000}} value EX 60"
                      variables={variableNames}
                      mono
                    />
                  </Field>
                  <Field label="公共追加参数">
                    <StringListEditor
                      items={settings.args}
                      onChange={args => patchSettings({ args })}
                      placeholder="参数值"
                      addLabel="添加参数"
                    />
                  </Field>
                  <div className="grid grid-cols-2 gap-2">
                    <Field label="Redis 地址">
                      <TemplateInput
                        value={redis.addr ?? ''}
                        onChange={next => patchRedis({ addr: next })}
                        placeholder="127.0.0.1:6379"
                        variables={variableNames}
                        mono
                      />
                    </Field>
                    <Field label="密码">
                      <TemplateInput
                        value={redis.password ?? ''}
                        onChange={next => patchRedis({ password: next })}
                        placeholder="留空无密码"
                        variables={variableNames}
                        mono
                      />
                    </Field>
                    <Field label="库序号">
                      <input
                        className="input h-8"
                        type="number"
                        min={0}
                        value={redis.db ?? 0}
                        onChange={event => patchRedis({ db: Number(event.target.value) || 0 })}
                      />
                    </Field>
                    <Field label="连接池上限">
                      <input
                        className="input h-8"
                        type="number"
                        min={0}
                        value={redis.pool_size ?? 0}
                        placeholder="0 使用默认值"
                        onChange={event => patchRedis({ pool_size: Number(event.target.value) || 0 })}
                      />
                    </Field>
                  </div>
                </>
              ) : (
                <>
                  <Field label="公共 Host">
                    <TemplateInput
                      value={settings.host ?? ''}
                      onChange={next => patchSettings({ host: next })}
                      placeholder="https://api.example.com"
                      variables={variableNames}
                      mono
                    />
                  </Field>
                  <Field label="顶层 URL" hint="单接口用例使用；apis 用例请留空">
                    <TemplateInput
                      value={settings.url ?? ''}
                      onChange={next => patchSettings({ url: next })}
                      placeholder="顶层请求地址"
                      variables={variableNames}
                      mono
                    />
                  </Field>
                </>
              )}
              <div className="grid grid-cols-2 gap-2">
                <Field label="运行模式">
                  <input
                    className="input h-8"
                    value={settings.run_mode ?? ''}
                    placeholder="默认 / 按需"
                    onChange={event => patchSettings({ run_mode: event.target.value || undefined })}
                  />
                </Field>
                <Field label="存储模式">
                  <input
                    className="input h-8"
                    value={settings.storage ?? ''}
                    placeholder="留空使用默认"
                    onChange={event => patchSettings({ storage: event.target.value || undefined })}
                  />
                </Field>
              </div>
            </div>
            <div className="flex flex-col gap-2">
              <Field label="公共请求头">
                <RecordEditor
                  value={settings.headers}
                  onChange={headers => patchSettings({ headers })}
                  keyPlaceholder="Header 名"
                  valuePlaceholder="值，支持 {{.变量}}"
                  emptyHint="无公共请求头"
                />
              </Field>
              <Field label="公共请求体">
                <TemplateTextarea
                  value={settings.body ?? ''}
                  onChange={next => patchSettings({ body: next })}
                  placeholder="apis 未单独设置 body 时使用"
                  variables={variableNames}
                  rows={4}
                  mono
                />
              </Field>
              <Field label="全局思考时间">
                <ThinkTimeEditor
                  value={settings.think_time}
                  onChange={next => patchSettings({ think_time: next })}
                  variables={variableNames}
                />
              </Field>
            </div>
            <div className="md:col-span-2">
              <Field label="公共断言">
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
                  对所有请求追加一条公共断言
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
              <Field label="达标线（Thresholds）" hint="指标名 → 达标条件列表，如 p(95)<500；失败时任务标记为不达标">
                <ThresholdsEditor
                  value={settings.thresholds}
                  onChange={thresholds => patchSettings({ thresholds })}
                />
              </Field>
            </div>
          </div>
        ) : null}

        {tab === 'advanced' ? (
          <div className="grid gap-3 md:grid-cols-2">
            <div className="flex flex-col gap-2">
              <Field label="熔断与重试">
                <label className="mb-1.5 flex items-center gap-2 text-xs text-muted-fg">
                  <input
                    type="checkbox"
                    className="size-3.5 accent-[var(--primary)]"
                    checked={advanced.enable_breaker ?? false}
                    onChange={event => patchAdvanced({ enable_breaker: event.target.checked })}
                  />
                  启用熔断器
                </label>
                <div className="grid grid-cols-2 gap-2">
                  <Field label="熔断最大失败次数">
                    <input
                      className="input h-8"
                      type="number"
                      min={0}
                      value={advanced.max_failures ?? 0}
                      onChange={event => patchAdvanced({ max_failures: Number(event.target.value) || 0 })}
                    />
                  </Field>
                  <Field label="熔断重置超时">
                    <input
                      className="input h-8 font-mono text-[11px]"
                      value={advanced.reset_timeout ?? ''}
                      placeholder="例如 30s"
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
                  启用全局重试
                </label>
                <div className="mt-2 grid grid-cols-2 gap-2">
                  <Field label="最大重试次数">
                    <input
                      className="input h-8"
                      type="number"
                      min={0}
                      value={advanced.max_retries ?? 0}
                      onChange={event => patchAdvanced({ max_retries: Number(event.target.value) || 0 })}
                    />
                  </Field>
                  <Field label="重试间隔">
                    <input
                      className="input h-8 font-mono text-[11px]"
                      value={advanced.retry_interval ?? ''}
                      placeholder="例如 500ms"
                      onChange={event => patchAdvanced({ retry_interval: event.target.value })}
                    />
                  </Field>
                </div>
              </Field>
              <Field label="渐进式启动（Ramp-up）">
                <input
                  className="input h-8 font-mono text-[11px]"
                  value={advanced.ramp_up ?? ''}
                  placeholder="例如 15s"
                  onChange={event => patchAdvanced({ ramp_up: event.target.value })}
                />
              </Field>
              <Field label="目标速率（QPS）" hint="0 表示不限速">
                <input
                  className="input h-8"
                  type="number"
                  min={0}
                  value={advanced.target_qps ?? 0}
                  onChange={event => patchAdvanced({ target_qps: Number(event.target.value) || 0 })}
                />
              </Field>
            </div>
            <div className="flex flex-col gap-2">
              <Field label="实时报告">
                <label className="mb-1.5 flex items-center gap-2 text-xs text-muted-fg">
                  <input
                    type="checkbox"
                    className="size-3.5 accent-[var(--primary)]"
                    checked={advanced.disable_realtime ?? false}
                    onChange={event => patchAdvanced({ disable_realtime: event.target.checked })}
                  />
                  关闭实时报告服务
                </label>
                <Field label="实时报告端口">
                  <input
                    className="input h-8"
                    type="number"
                    min={0}
                    value={advanced.realtime_port ?? 0}
                    placeholder="0 使用默认端口"
                    onChange={event => patchAdvanced({ realtime_port: Number(event.target.value) || 0 })}
                  />
                </Field>
              </Field>
              <Field label="追踪头（Trace）">
                <label className="mb-1.5 flex items-center gap-2 text-xs text-muted-fg">
                  <input
                    type="checkbox"
                    className="size-3.5 accent-[var(--primary)]"
                    checked={advanced.disable_trace_header ?? false}
                    onChange={event => patchAdvanced({ disable_trace_header: event.target.checked })}
                  />
                  关闭 traceparent 注入
                </label>
                <Field label="请求 ID 头名">
                  <input
                    className="input h-8 font-mono text-[11px]"
                    value={advanced.request_id_header ?? ''}
                    placeholder="例如 X-Request-Id"
                    onChange={event => patchAdvanced({ request_id_header: event.target.value })}
                  />
                </Field>
                <Field label="回捞的追踪头">
                  <StringListEditor
                    items={advanced.trace_capture_headers}
                    onChange={trace_capture_headers => patchAdvanced({ trace_capture_headers })}
                    placeholder="响应头名"
                    addLabel="添加追踪头"
                  />
                </Field>
              </Field>
            </div>
            <div className="md:col-span-2">
              <Field label="分阶段负载" hint="按阶段切换目标 QPS；与 target_qps / ramp_up 二选一">
                <StagesEditor stages={advanced.stages} onChange={stages => patchAdvanced({ stages })} />
              </Field>
            </div>
          </div>
        ) : null}

        {tab === 'chaos' ? (
          <div className="flex flex-col gap-2">
            <p className="text-[11px] text-subtle">
              全局混沌配置；如果画布里已有 CHAOS_INJECT 节点，两者只能保留一个，否则编译会报冲突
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
                清除全局混沌配置
              </button>
            ) : null}
          </div>
        ) : null}

        {tab === 'data' ? (
          <div className="flex flex-col gap-3">
            <EditorSection title="CSV 数据驱动" hint="来自 CSV 的列名放入 variables，请求里用 {{.列名}} 引用">
              <div className="grid grid-cols-2 gap-2">
                <Field label="CSV 文件路径">
                  <TemplateInput
                    value={csv.path ?? ''}
                    onChange={next => patchCsv({ path: next })}
                    placeholder="data/users.csv"
                    variables={variableNames}
                    mono
                  />
                </Field>
                <Field label="分隔符">
                  <input
                    className="input h-8 font-mono text-[11px]"
                    value={csv.delimiter ?? ''}
                    placeholder=","
                    onChange={event => patchCsv({ delimiter: event.target.value })}
                  />
                </Field>
                <Field label="共享范围">
                  <Select
                    className="input h-8"
                    value={csv.sharing || ''}
                    onChange={event => patchCsv({ sharing: event.target.value })}
                  >
                    <option value="">默认</option>
                    <option value="all">all 全部 VU 共享</option>
                    <option value="vu">vu 每个 VU 独立</option>
                  </Select>
                </Field>
                <Field label="分片（序号 / 总数）">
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
              <Field label="CSV 列名 → 变量名">
                <StringListEditor
                  items={csv.variables}
                  onChange={variablesList => patchCsv({ variables: variablesList })}
                  placeholder="列名"
                  addLabel="添加列名"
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
                  忽略表头行
                </label>
                <label className="flex items-center gap-2 text-xs text-muted-fg">
                  <input
                    type="checkbox"
                    className="size-3.5 accent-[var(--primary)]"
                    checked={csv.recycle ?? false}
                    onChange={event => patchCsv({ recycle: event.target.checked })}
                  />
                  数据用尽后回绕
                </label>
                <label className="flex items-center gap-2 text-xs text-muted-fg">
                  <input
                    type="checkbox"
                    className="size-3.5 accent-[var(--primary)]"
                    checked={csv.bind_row ?? false}
                    onChange={event => patchCsv({ bind_row: event.target.checked })}
                  />
                  按请求序列绑定同一行
                </label>
                <Field label="行轮换次数">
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
            <EditorSection title="环境" hint="每个环境可覆盖 Host、公共请求头、环境变量与凭证映射">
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
              数据源连接（connections）、结果投递（outputs）、通知（notify）、令牌续期（token）、
              收尾钩子（hook）、准备阶段（setup）、全局处理器/脚本与协议客户端配置都在这里编辑；
              内容为 JSON 对象，留空表示清空这些字段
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
            {extraError ? <p className="text-[11px] text-danger">JSON 解析失败：{extraError}</p> : null}
            <p className="text-[11px] text-subtle">
              当前顶层字段示例：{EXTRA_KEYS.join(' / ')}
            </p>
          </div>
        ) : null}
      </div>
    </Drawer>
  )
}
