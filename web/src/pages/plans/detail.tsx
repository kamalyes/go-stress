/**
 * 计划详情
 *
 * 点列表里的计划进到这里：页头固定名称、状态、下次运行与主操作，
 * 下面用 Tabs 分「概览 / 运行历史 / 配置」，比把所有内容塞进弹窗更好读
 */
import { useMemo, useState } from 'react'
import { useMutation, useQueries, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  IconArrowLeft,
  IconLayoutGrid,
  IconPencil,
  IconPlayerPlay,
  IconPlayerStop,
  IconTrash,
} from '@tabler/icons-react'
import { useNavigate, useParams } from 'react-router'
import { toast } from 'sonner'
import { useConfirm } from '@/components/confirm'
import { EmptyState, Panel, PanelHead, StatusBadge, TableSkeleton } from '@/components/ui'
import { api, errorText, flowApi, type Plan, type PlanStage } from '@/lib/api'
import { formatDateTime, formatTimeAgo, truncate } from '@/lib/format'
import { badgeClass, taskStateLabel, taskStateTone } from '@/lib/labels'
import { PlanDialog } from './plan-dialog'
import { StageProgress } from './stage-progress'
import { triggerLabel } from './plan-shared'

type Tab = 'overview' | 'runs' | 'config'

const TABS: Array<{ value: Tab; label: string }> = [
  { value: 'overview', label: '概览' },
  { value: 'runs', label: '压测记录' },
  { value: 'config', label: '配置' },
]

/** 阶段里被覆盖掉的执行参数：只展示真正填了的项 */
function stageOverrides(stage: PlanStage): string[] {
  const items: string[] = []
  if (stage.concurrency) items.push(`并发 ${stage.concurrency}`)
  if (stage.requests) items.push(`请求数 ${stage.requests}`)
  else if (stage.duration_seconds) items.push(`时长 ${stage.duration_seconds}s`)
  if (stage.continue_on_error) items.push('失败继续')
  if (stage.pause_seconds) items.push(`间隔 ${stage.pause_seconds}s`)
  return items
}

function nextRunValue(plan: Plan): string {
  const raw = plan.next_run_at
  return raw && !raw.startsWith('0001') ? raw : ''
}

export function PlanDetailPage() {
  const { planId = '' } = useParams()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const confirm = useConfirm()

  const [tab, setTab] = useState<Tab>('overview')
  const [editOpen, setEditOpen] = useState(false)

  const detailQuery = useQuery({
    queryKey: ['plan', planId],
    queryFn: () => api.getPlan(planId),
    enabled: Boolean(planId),
    refetchInterval: query => (query.state.data?.plan.running ? 2000 : false),
  })
  const casesQuery = useQuery({ queryKey: ['cases'], queryFn: api.listCases })
  const trendQuery = useQuery({
    queryKey: ['plan-trend', planId],
    queryFn: () => api.planTrend(planId, 20),
    enabled: Boolean(planId) && tab === 'runs',
    refetchInterval: 15000,
  })
  // 编辑抽屉里要选目录：这里顺手取一次，目录量很小
  const foldersQuery = useQuery({ queryKey: ['folders'], queryFn: api.listFolders })
  const folders = foldersQuery.data?.folders ?? []
  const plan = detailQuery.data?.plan
  const runs = detailQuery.data?.runs ?? []
  const cases = casesQuery.data?.cases ?? []
  const caseName = useMemo(() => {
    const map = new Map(cases.map(item => [item.id, item.name]))
    return (caseId: string) => map.get(caseId) ?? `已删除的用例 ${caseId}`
  }, [cases])

  // 计划里每个用例的积木流程摘要：与场景画布共用同一份 Flow IR 查询缓存
  const planCaseIds = useMemo(() => {
    const ids: string[] = []
    const seen = new Set<string>()
    for (const stage of plan?.stages ?? []) {
      for (const caseId of stage.cases ?? []) {
        if (caseId && !seen.has(caseId)) {
          seen.add(caseId)
          ids.push(caseId)
        }
      }
    }
    return ids
  }, [plan?.stages])
  const flowQueries = useQueries({
    queries: planCaseIds.map(caseId => ({
      queryKey: ['case-flow', caseId],
      queryFn: () => flowApi.getFlow(caseId),
      staleTime: 5000,
    })),
  })
  const flowSummaries = useMemo(() => {
    const map = new Map<string, { nodes: number; controls: number; edges: number }>()
    planCaseIds.forEach((caseId, index) => {
      const flow = flowQueries[index]?.data
      if (!flow) return
      const nodes = flow.nodes ?? []
      map.set(caseId, {
        nodes: nodes.length,
        controls: nodes.filter(node =>
          !String(node.type ?? '').match(/HTTP_REQUEST|GRPC_REQUEST|WS_SESSION/),
        ).length,
        edges: (flow.edges ?? []).length,
      })
    })
    return map
  }, [planCaseIds, flowQueries])
  const totalFlowNodes = useMemo(() => {
    let total = 0
    for (const item of flowSummaries.values()) total += item.nodes
    return total
  }, [flowSummaries])

  const invalidate = () => {
    void queryClient.invalidateQueries({ queryKey: ['plan', planId] })
    void queryClient.invalidateQueries({ queryKey: ['plans'] })
    void queryClient.invalidateQueries({ queryKey: ['runs'] })
  }

  const save = useMutation({
    mutationFn: (input: Parameters<typeof api.updatePlan>[1]) => api.updatePlan(planId, input),
    onSuccess: ({ plan: saved }) => {
      toast.success(`计划已保存：${saved.name}`)
      setEditOpen(false)
      invalidate()
    },
  })

  const run = useMutation({
    mutationFn: () => api.runPlan(planId),
    onSuccess: () => {
      toast.success('计划已开始执行', { description: '进度会实时刷新在「概览」里' })
      invalidate()
    },
    onError: error => toast.error(`触发失败：${errorText(error)}`),
  })

  const stop = useMutation({
    mutationFn: () => api.stopPlan(planId),
    onSuccess: () => {
      toast.warning('计划已停止')
      invalidate()
    },
    onError: error => toast.error(`停止失败：${errorText(error)}`),
  })

  const remove = useMutation({
    mutationFn: () => api.deletePlan(planId),
    onSuccess: () => {
      toast.success('计划已删除')
      navigate('/plans')
    },
    onError: error => toast.error(`删除失败：${errorText(error)}`),
  })

  const handleDelete = async (target: Plan) => {
    const ok = await confirm({
      title: '删除计划',
      message: (
        <>
          计划 <strong>{target.name}</strong> 的定义会被删除，已经跑出来的任务与报告不受影响
        </>
      ),
      confirmText: '删除',
      danger: true,
    })
    if (ok) remove.mutate()
  }

  const busy = run.isPending || stop.isPending || remove.isPending

  if (detailQuery.isPending) {
    return (
      <Panel>
        <PanelHead title="计划详情" />
        <div className="p-5">
          <TableSkeleton rows={4} />
        </div>
      </Panel>
    )
  }

  if (detailQuery.isError || !plan) {
    return (
      <Panel>
        <EmptyState
          icon="!"
          title="计划不存在或已删除"
          hint={detailQuery.isError ? errorText(detailQuery.error) : `计划 ${planId} 找不到`}
          action={
            <button type="button" className="btn btn-sm" onClick={() => navigate('/plans')}>
              返回计划列表
            </button>
          }
        />
      </Panel>
    )
  }

  return (
    <>
      <button
        type="button"
        className="btn btn-sm btn-ghost -ml-2 w-fit"
        onClick={() => navigate('/plans')}
      >
        <IconArrowLeft size={14} stroke={1.9} /> 计划列表
      </button>

      <Panel>
        <div className="flex flex-wrap items-start justify-between gap-3 px-5 py-4">
          <div className="flex min-w-0 flex-col gap-1.5">
            <div className="flex flex-wrap items-center gap-2">
              <h2 className="text-[17px] font-semibold tracking-[-0.01em]">{plan.name}</h2>
              {plan.running ? (
                <StatusBadge tone="info">运行中</StatusBadge>
              ) : plan.last_error ? (
                <StatusBadge tone="bad">上次失败</StatusBadge>
              ) : (
                <StatusBadge tone="good">空闲</StatusBadge>
              )}
              <span className={badgeClass(plan.enabled ? 'info' : 'muted')}>
                <span className="dot" />
                {plan.enabled ? '调度已启用' : '调度已停用'}
              </span>
            </div>
            <span className="text-xs text-muted-fg">
              {plan.description || '未填写说明'} · {triggerLabel(plan)}
              {plan.environment ? ` · 环境 ${plan.environment}` : ''} · 更新于{' '}
              {formatTimeAgo(plan.updated_at)}
            </span>
            <span className="text-xs text-subtle">
              {nextRunValue(plan)
                ? `下次运行：${formatDateTime(nextRunValue(plan))}`
                : plan.trigger?.mode === 'manual'
                  ? '手动触发，无自动运行'
                  : '下次运行时间待计算'}
            </span>
          </div>

          <div className="flex items-center gap-2">
            {plan.running ? (
              <button
                type="button"
                className="btn btn-sm btn-danger"
                disabled={busy}
                onClick={() => stop.mutate()}
              >
                <IconPlayerStop size={13} stroke={1.9} /> 停止
              </button>
            ) : (
              <button
                type="button"
                className="btn btn-sm btn-primary"
                disabled={busy}
                onClick={() => run.mutate()}
              >
                <IconPlayerPlay size={13} stroke={1.9} /> 运行
              </button>
            )}
            <button type="button" className="btn btn-sm" onClick={() => setEditOpen(true)}>
              <IconPencil size={13} stroke={1.9} /> 编辑
            </button>
            <button
              type="button"
              className="btn btn-sm btn-ghost"
              title={plan.running ? '运行中需先停止' : '删除计划'}
              disabled={plan.running || busy}
              onClick={() => void handleDelete(plan)}
            >
              <IconTrash size={13} stroke={1.9} />
            </button>
          </div>
        </div>

        <div className="flex items-center gap-1 border-t border-border px-5 py-2">
          {TABS.map(item => (
            <button
              key={item.value}
              type="button"
              className={
                tab === item.value
                  ? 'rounded-md bg-muted px-3 py-1.5 text-xs font-medium text-foreground'
                  : 'rounded-md px-3 py-1.5 text-xs text-muted-fg hover:bg-muted'
              }
              onClick={() => setTab(item.value)}
            >
              {item.label}
              {item.value === 'runs' && runs.length > 0 ? (
                <span className="ml-1 text-subtle">{runs.length}</span>
              ) : null}
            </button>
          ))}
        </div>
      </Panel>

      {tab === 'overview' ? (
        <>
        <StageProgress plan={plan} caseName={caseName} onRetry={() => run.mutate()} busy={busy} />
        {plan.goal ? (
          <Panel>
            <PanelHead
              title="目标闸门"
              subtitle={plan.goal.description || '本次计划的可验收标准'}
              actions={
                plan.goal.status ? (
                  <StatusBadge
                    tone={
                      plan.goal.status === 'met'
                        ? 'good'
                        : plan.goal.status === 'unmet'
                          ? 'bad'
                          : 'muted'
                    }
                  >
                    {plan.goal.status === 'met'
                      ? '目标达成'
                      : plan.goal.status === 'unmet'
                        ? '目标未达成'
                        : '未判定'}
                  </StatusBadge>
                ) : null
              }
            />
            <div className="flex flex-col gap-2 p-4">
              {plan.goal.summary ? (
                <p className="text-xs text-muted-fg">{plan.goal.summary}</p>
              ) : null}
              {plan.goal.criteria && Object.keys(plan.goal.criteria).length > 0 ? (
                <div className="flex flex-col gap-1.5">
                  {Object.entries(plan.goal.criteria).map(([metric, list]) => (
                    <div key={metric} className="flex flex-wrap items-center gap-2 text-xs">
                      <span className="mono font-medium">{metric}</span>
                      {(list.values ?? []).map(value => (
                        <span key={value} className="badge badge-muted mono">
                          {value}
                        </span>
                      ))}
                    </div>
                  ))}
                </div>
              ) : null}
              {plan.goal.evaluated_at ? (
                <span className="text-[11px] text-subtle">
                  最近判定：{formatDateTime(plan.goal.evaluated_at)}
                </span>
              ) : null}
            </div>
          </Panel>
        ) : null}
        <Panel>
          <PanelHead
            title="阶段与用例"
            subtitle={`${plan.stages?.length ?? 0} 个阶段${plan.execution_mode === 'parallel' ? '并行' : '串行'}执行${
              plan.slave_ids?.length
                ? ` · 指定 ${plan.slave_ids.length} 个节点`
                : plan.slave_region
                  ? ` · 区域 ${plan.slave_region}`
                  : ''
            } · 共 ${
              plan.stages?.reduce((sum, stage) => sum + stage.cases.length, 0) ?? 0
            } 个用例${totalFlowNodes > 0 ? ` · ${totalFlowNodes} 个积木节点` : ''}`}
          />
          <div className="flex flex-col gap-0 p-4">
            {(plan.stages ?? []).length === 0 ? (
              <EmptyState icon="⌁" title="还没有阶段" hint="点右上角「编辑」添加阶段并选用例" />
            ) : (
              (plan.stages ?? []).map((stage, index) => {
                const overrides = stageOverrides(stage)
                return (
                  <div key={`${stage.name}-${index}`} className="flow-stage-row">
                    {index > 0 ? (
                      <div className="flow-stage-connector">
                        <span>上一阶段完成后串行进入</span>
                      </div>
                    ) : null}
                    <div className="flow-stage-card">
                      <div className="flow-stage-head">
                        <span className="flow-stage-index">{index + 1}</span>
                        <span className="text-sm font-semibold">{stage.name}</span>
                        <span className="badge badge-muted">{stage.cases.length} 个用例</span>
                        {overrides.map(item => (
                          <span key={item} className="badge badge-muted">
                            {item}
                          </span>
                        ))}
                      </div>
                      {stage.cases.length === 0 ? (
                        <div className="px-3 py-3 text-xs text-subtle">该阶段还没有选用例</div>
                      ) : (
                        <div className="flow-stage-cases">
                          {stage.cases.map((caseId, caseIndex) => {
                            const summary = flowSummaries.get(caseId)
                            return (
                              <div key={`${caseId}-${caseIndex}`} className="flow-stage-case">
                                <span className="flow-stage-case-index">{caseIndex + 1}</span>
                                <span className="flow-stage-case-name" title={caseId}>
                                  {caseName(caseId)}
                                </span>
                                {summary ? (
                                  <span className="badge badge-muted">
                                    {summary.nodes} 积木
                                    {summary.controls > 0 ? ` · ${summary.controls} 控制块` : ''}
                                  </span>
                                ) : null}
                                {plan.running && plan.current_case === caseId ? (
                                  <span className={badgeClass('info')}>
                                    <span className="dot" />
                                    执行中
                                  </span>
                                ) : null}
                                <button
                                  type="button"
                                  className="btn btn-xs"
                                  title="在积木画布中查看这份用例的流程"
                                  onClick={() => navigate(`/cases?caseId=${encodeURIComponent(caseId)}`)}
                                >
                                  <IconLayoutGrid size={12} stroke={1.8} /> 积木
                                </button>
                              </div>
                            )
                          })}
                        </div>
                      )}
                    </div>
                  </div>
                )
              })
            )}
          </div>
        </Panel>
        </>
      ) : tab === 'runs' ? (
        <>
        <Panel>
          <PanelHead
            title="运行趋势"
            subtitle={`${trendQuery.data?.summary.runs ?? 0} 次运行 · 平均成功率 ${
              trendQuery.data?.summary.avg_success_rate !== undefined
                ? `${trendQuery.data.summary.avg_success_rate.toFixed(1)}%`
                : '—'
            } · 平均 QPS ${trendQuery.data?.summary.avg_qps?.toFixed(1) ?? '—'} · 平均 P95 ${
              trendQuery.data?.summary.avg_p95_ms?.toFixed(0) ?? '—'
            } ms`}
          />
          <div className="overflow-x-auto p-4">
            {(trendQuery.data?.points ?? []).length === 0 ? (
              <EmptyState icon="◇" title="暂无趋势数据" hint="计划运行完成后会按轮次聚合成功率、QPS 与 P95" />
            ) : (
              <table className="gs-table">
                <thead>
                  <tr>
                    <th>运行</th>
                    <th>成功率</th>
                    <th>QPS</th>
                    <th>P95</th>
                    <th>失败请求</th>
                    <th>目标</th>
                  </tr>
                </thead>
                <tbody>
                  {(trendQuery.data?.points ?? []).map(point => (
                    <tr key={point.run_id} className="is-clickable" onClick={() => navigate(`/tasks/${point.run_id}`)}>
                      <td className="font-mono text-xs">{truncate(point.run_id, 22)}</td>
                      <td className="tabular-nums">
                        {point.success_rate !== undefined ? `${point.success_rate.toFixed(1)}%` : '—'}
                      </td>
                      <td className="tabular-nums">{point.qps !== undefined ? point.qps.toFixed(1) : '—'}</td>
                      <td className="tabular-nums">
                        {point.p95_ms !== undefined ? `${point.p95_ms.toFixed(0)} ms` : '—'}
                      </td>
                      <td className="tabular-nums">{point.failed_requests ?? 0}</td>
                      <td>
                        {point.goal_status ? (
                          <StatusBadge tone={point.goal_status === 'met' ? 'good' : point.goal_status === 'unmet' ? 'bad' : 'info'}>
                            {point.goal_status === 'met' ? '达标' : point.goal_status === 'unmet' ? '未达标' : '未设置'}
                          </StatusBadge>
                        ) : (
                          '—'
                        )}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            )}
            {(trendQuery.data?.summary.top_errors ?? []).length > 0 && (
              <div className="mt-3 flex flex-wrap gap-2">
                {(trendQuery.data?.summary.top_errors ?? []).map(item => (
                  <StatusBadge key={item} tone="warn">
                    {truncate(item, 32)}
                  </StatusBadge>
                ))}
              </div>
            )}
          </div>
        </Panel>
        <Panel>
          <PanelHead title="压测记录" subtitle="只保留计划最近若干次运行的任务摘要" />
          {runs.length === 0 ? (
            <EmptyState
              icon="⇢"
              title="还没有运行记录"
              hint="点右上角「运行」手动触发，或等定时调度到点"
            />
          ) : (
            <div className="overflow-x-auto">
              <table className="gs-table">
                <thead>
                  <tr>
                    <th>任务</th>
                    <th>状态</th>
                    <th>目标</th>
                    <th>报告</th>
                  </tr>
                </thead>
                <tbody>
                  {runs.map(item => (
                    <tr
                      key={item.task_id}
                      className="is-clickable"
                      onClick={() => navigate(`/tasks/${item.task_id}`)}
                    >
                      <td className="font-mono text-xs">{truncate(item.task_id, 22)}</td>
                      <td>
                        <StatusBadge tone={taskStateTone(item.state)}>
                          {taskStateLabel(item.state)}
                        </StatusBadge>
                      </td>
                      <td className="cell-muted">{truncate(item.target, 48) || '—'}</td>
                      <td onClick={event => event.stopPropagation()}>
                        {item.report_url ? (
                          <a
                            href={item.report_url}
                            target="_blank"
                            rel="noreferrer"
                            className="text-primary hover:underline"
                          >
                            查看报告
                          </a>
                        ) : (
                          <span className="text-subtle">—</span>
                        )}
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </Panel>
        </>
      ) : (
        <Panel>
          <PanelHead title="配置原文" subtitle="计划定义原样展示，便于对照排查" />
          <pre className="max-h-[480px] overflow-auto p-4 text-xs">
            {JSON.stringify(plan, null, 2)}
          </pre>
        </Panel>
      )}

      <PlanDialog
        open={editOpen}
        plan={plan}
        cases={cases}
        folders={folders}
        pending={save.isPending}
        error={save.isError ? errorText(save.error) : null}
        onClose={() => {
          setEditOpen(false)
          save.reset()
        }}
        onSubmit={input => save.mutate(input)}
      />
    </>
  )
}
