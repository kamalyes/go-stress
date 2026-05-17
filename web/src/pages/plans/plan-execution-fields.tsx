/**
 * 执行环境与节点选择（压测计划编辑与统一创建向导共用）
 *
 * 对齐 MeterSphere 的「环境 + 资源池」交互：
 * 选环境后套用全局环境；节点支持全部 / 按区域 / 指定节点；多阶段可选串行或并行
 */
import { Select } from '@/components/select'
import { useMemo } from 'react'
import { useQuery } from '@tanstack/react-query'
import clsx from 'clsx'
import { Field } from '@/components/ui'
import { api } from '@/lib/api'
import { slaveStateLabel } from '@/lib/labels'
import type { PlanDraft } from './plan-shared'

type DraftPatch = Partial<
  Pick<PlanDraft, 'environment' | 'executionMode' | 'nodeMode' | 'slaveRegion' | 'slaveIds'>
>

const NODE_MODES: Array<{ value: PlanDraft['nodeMode']; label: string }> = [
  { value: 'all', label: '全部可用节点' },
  { value: 'region', label: '按区域' },
  { value: 'specific', label: '指定节点' },
]

export function PlanExecutionFields({
  draft,
  onChange,
  showExecutionMode = true,
  environmentLabel = '执行环境',
}: {
  draft: Pick<PlanDraft, 'environment' | 'executionMode' | 'nodeMode' | 'slaveRegion' | 'slaveIds'>
  onChange: (patch: DraftPatch) => void
  showExecutionMode?: boolean
  environmentLabel?: string
}) {
  const environmentsQuery = useQuery({
    queryKey: ['environments'],
    queryFn: api.listEnvironments,
    staleTime: 30_000,
  })
  const slavesQuery = useQuery({
    queryKey: ['slaves'],
    queryFn: api.listSlaves,
    refetchInterval: 5000,
  })

  const environments = environmentsQuery.data?.environments ?? []
  const slaves = useMemo(
    () => (slavesQuery.data?.slaves ?? []).slice().sort((a, b) => (a.id ?? '').localeCompare(b.id ?? '')),
    [slavesQuery.data],
  )
  const regions = useMemo(
    () => Array.from(new Set(slaves.map(slave => slave.region).filter(Boolean))) as string[],
    [slaves],
  )
  const selectedEnvironment = environments.find(item => item.name === draft.environment)

  const toggleSlave = (id: string) => {
    onChange({
      slaveIds: draft.slaveIds.includes(id)
        ? draft.slaveIds.filter(item => item !== id)
        : [...draft.slaveIds, id],
    })
  }

  return (
    <div className="flex flex-col gap-4">
      <div className="grid gap-3 md:grid-cols-2">
        <Field
          label={environmentLabel}
          hint={
            selectedEnvironment
              ? selectedEnvironment.host
                ? `Host：${selectedEnvironment.host}`
                : '该环境未设置 Host，只套用变量与请求头'
              : '可选：套用「环境配置」里的 host、公共请求头与变量'
          }
        >
          <Select
            className="select"
            value={draft.environment}
            onChange={event => onChange({ environment: event.target.value })}
          >
            <option value="">不使用环境（沿用用例自身）</option>
            {environments.map(item => (
              <option key={item.name} value={item.name}>
                {item.name}
                {item.host ? ` · ${item.host}` : ''}
              </option>
            ))}
          </Select>
        </Field>

        {showExecutionMode ? (
          <Field label="执行方式" hint="串行按阶段顺序执行；并行时所有阶段同时启动">
            <div className="grid grid-cols-2 gap-1 rounded-[10px] border border-border p-1">
              {(
                [
                  { value: 'sequential', label: '串行执行' },
                  { value: 'parallel', label: '并行执行' },
                ] as const
              ).map(item => (
                <button
                  key={item.value}
                  type="button"
                  className={clsx(
                    'rounded-md px-2 py-1.5 text-xs transition',
                    draft.executionMode === item.value
                      ? 'bg-primary font-medium text-primary-fg shadow-sm'
                      : 'text-muted-fg hover:bg-muted',
                  )}
                  onClick={() => onChange({ executionMode: item.value })}
                >
                  {item.label}
                </button>
              ))}
            </div>
          </Field>
        ) : null}
      </div>

      <Field label="执行节点" hint="对应 MeterSphere 的资源池选择；指定阶段失败后是否继续由阶段配置决定">
        <div className="flex flex-col gap-2">
          <div className="grid grid-cols-3 gap-1 rounded-[10px] border border-border p-1">
            {NODE_MODES.map(item => (
              <button
                key={item.value}
                type="button"
                className={clsx(
                  'rounded-md px-2 py-1.5 text-xs transition',
                  draft.nodeMode === item.value
                    ? 'bg-primary font-medium text-primary-fg shadow-sm'
                    : 'text-muted-fg hover:bg-muted',
                )}
                onClick={() => onChange({ nodeMode: item.value })}
              >
                {item.label}
              </button>
            ))}
          </div>

          {draft.nodeMode === 'region' ? (
            <div className="flex flex-col gap-1.5">
              <input
                className="input h-8"
                value={draft.slaveRegion}
                placeholder="填写区域名，如 east / cn-hangzhou"
                onChange={event => onChange({ slaveRegion: event.target.value })}
              />
              {regions.length > 0 ? (
                <div className="flex flex-wrap items-center gap-1.5">
                  <span className="text-[11px] text-subtle">可用区域：</span>
                  {regions.map(region => (
                    <button
                      key={region}
                      type="button"
                      className={clsx('btn btn-xs', draft.slaveRegion === region && 'btn-primary')}
                      onClick={() => onChange({ slaveRegion: region })}
                    >
                      {region}
                    </button>
                  ))}
                </div>
              ) : null}
            </div>
          ) : null}

          {draft.nodeMode === 'specific' ? (
            <div className="flex max-h-[180px] flex-col gap-1 overflow-y-auto rounded-lg border border-border p-2">
              {slaves.length === 0 ? (
                <span className="px-1 py-2 text-xs text-subtle">
                  当前没有在线节点，稍后启动时会因无可用节点而失败
                </span>
              ) : (
                slaves.map(slave => (
                  <label
                    key={slave.id}
                    className="flex cursor-pointer items-center gap-2 rounded-md px-1.5 py-1 text-xs hover:bg-muted"
                  >
                    <input
                      type="checkbox"
                      checked={draft.slaveIds.includes(slave.id ?? '')}
                      onChange={() => toggleSlave(slave.id ?? '')}
                    />
                    <span className="font-mono">{slave.id}</span>
                    <span className="text-subtle">
                      {slaveStateLabel(slave.state)} · {slave.region || 'default'}
                    </span>
                  </label>
                ))
              )}
            </div>
          ) : (
            <span className="text-xs text-subtle">
              {draft.nodeMode === 'all'
                ? `将从全部可用节点调度（当前 ${slaves.length} 个在线）`
                : '按区域选择执行节点'}
            </span>
          )}
        </div>
      </Field>
    </div>
  )
}
