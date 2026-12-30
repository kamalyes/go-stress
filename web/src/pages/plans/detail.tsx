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
import { planTaskPath } from '@/lib/plan-navigation'
import { Link, useNavigate, useParams, useSearchParams } from 'react-router'
import { toast } from 'sonner'
import { useConfirm } from '@/components/confirm'
import { EmptyState, Panel, PanelHead, StatusBadge, TableSkeleton } from '@/components/ui'
import { api, errorText, flowApi, type Plan, type PlanStage } from '@/lib/api'
import { formatDateTime, formatTimeAgo, truncate } from '@/lib/format'
import { translate, useI18n } from '@/lib/i18n'
import { badgeClass, taskStateLabel, taskStateTone } from '@/lib/labels'
import { usePlanNodes } from './use-plan-nodes'
import { PlanDialog } from './plan-dialog'
import { StageProgress } from './stage-progress'
import { stagePressure, triggerLabel } from './plan-shared'

type Tab = 'overview' | 'runs' | 'config'

const TABS: Array<{ value: Tab; labelKey: string }> = [
  { value: 'overview', labelKey: 'plans.tab.overview' },
  { value: 'runs', labelKey: 'plans.tab.runs' },
  { value: 'config', labelKey: 'plans.tab.config' },
]

/** 阶段里被覆盖掉的执行参数：只展示真正填了的项 */
function stageOverrides(stage: PlanStage): string[] {
  const items = stagePressure(stage)
  if (stage.continue_on_error) items.push(translate('plans.override.continueOnError'))
  if (stage.pause_seconds) items.push(translate('plans.override.pause', { value: stage.pause_seconds }))
  return items
}

function nextRunValue(plan: Plan): string {
  const raw = plan.next_run_at
  return raw && !raw.startsWith('0001') ? raw : ''
}

export function PlanDetailPage() {
  const { t } = useI18n()
  const { planId = '' } = useParams()
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const confirm = useConfirm()

  const [params, setParams] = useSearchParams()
  const tab = TABS.find(item => item.value === params.get('tab'))?.value ?? 'overview'
  const setTab = (next: Tab) => {
    const updated = new URLSearchParams(params)
    if (next === 'overview') updated.delete('tab')
    else updated.set('tab', next)
    setParams(updated, { replace: true })
  }
  const [editOpen, setEditOpen] = useState(false)

  const detailQuery = useQuery({
    queryKey: ['plan', planId],
    queryFn: () => api.getPlan(planId),
    enabled: Boolean(planId),
    refetchInterval: query => (query.state.data?.plan.running ? 2000 : false),
  })
  const casesQuery = useQuery({ queryKey: ['cases'], queryFn: api.listCases })
  const trendQuery = useQuery({
    queryKey: ['plan-trend', planId, detailQuery.data?.plan.last_run_at, detailQuery.data?.plan.running],
    queryFn: () => api.planTrend(planId, 20),
    enabled: Boolean(detailQuery.data?.plan) && tab === 'runs',
    refetchInterval: 15000,
  })
  // 编辑抽屉里要选目录：这里顺手取一次，目录量很小
  const foldersQuery = useQuery({ queryKey: ['folders'], queryFn: api.listFolders })
  const folders = foldersQuery.data?.folders ?? []
  const plan = detailQuery.data?.plan
  const nodeStatus = usePlanNodes(Boolean(plan && !plan.running))
  const canRun = plan && nodeStatus.canRun(plan)
  const runs = detailQuery.data?.runs ?? []
  const cases = casesQuery.data?.cases ?? []
  const caseName = useMemo(() => {
    const map = new Map(cases.map(item => [item.id, item.name]))
    return (caseId: string) => map.get(caseId) ?? translate('plans.deletedCase', { id: caseId })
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
    mutationFn: ({ input }: { input: Parameters<typeof api.updatePlan>[1]; runAfter: boolean }) => api.updatePlan(planId, input),
    onSuccess: ({ plan: saved }, { runAfter }) => {
      toast.success(t('plans.toast.saved', { name: saved.name }))
      setEditOpen(false)
      invalidate()
      if (runAfter) run.mutate()
    },
  })

  const run = useMutation({
    mutationFn: () => api.runPlan(planId),
    onSuccess: () => {
      toast.success(t('plans.toast.runStarted'), {
        description: t('plans.toast.runStartedDetailDesc'),
      })
      invalidate()
    },
    onError: error => toast.error(t('plans.toast.runFailed', { error: errorText(error) })),
  })

  const stop = useMutation({
    mutationFn: () => api.stopPlan(planId),
    onSuccess: () => {
      toast.warning(t('plans.toast.stopped'))
      invalidate()
    },
    onError: error => toast.error(t('plans.toast.stopFailed', { error: errorText(error) })),
  })

  const remove = useMutation({
    mutationFn: () => api.deletePlan(planId),
    onSuccess: () => {
      toast.success(t('plans.toast.deleted'))
      navigate('/plans')
    },
    onError: error => toast.error(t('plans.toast.deleteFailed', { error: errorText(error) })),
  })

  const handleDelete = async (target: Plan) => {
    const ok = await confirm({
      title: t('plans.action.deletePlan'),
      message: (
        <>
          {t('plans.confirm.deleteBefore')} <strong>{target.name}</strong>{' '}
          {t('plans.confirm.deleteAfter')}
        </>
      ),
      confirmText: t('plans.action.delete'),
      danger: true,
    })
    if (ok) remove.mutate()
  }

  const busy = run.isPending || stop.isPending || remove.isPending

  if (detailQuery.isPending) {
    return (
      <Panel>
        <PanelHead title={t('page.planDetail.title')} />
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
          title={t('plans.detail.notFoundTitle')}
          hint={
            detailQuery.isError
              ? errorText(detailQuery.error)
              : t('plans.detail.notFoundHint', { id: planId })
          }
          action={
            <button type="button" className="btn btn-sm" onClick={() => navigate('/plans')}>
              {t('plans.detail.backToList')}
            </button>
          }
        />
      </Panel>
    )
  }

  const stagesSubtitle = [
    t('plans.stages.subtitleMode', {
      count: plan.stages?.length ?? 0,
      mode:
        plan.execution_mode === 'parallel'
          ? t('plans.stages.modeParallel')
          : t('plans.stages.modeSequential'),
    }),
    plan.slave_ids?.length
      ? t('plans.stages.subtitleNodes', { count: plan.slave_ids.length })
      : plan.slave_region
        ? t('plans.stages.subtitleRegion', { region: plan.slave_region })
        : '',
    t('plans.stages.subtitleCases', {
      count: plan.stages?.reduce((sum, stage) => sum + stage.cases.length, 0) ?? 0,
    }),
    totalFlowNodes > 0 ? t('plans.stages.subtitleBlocks', { count: totalFlowNodes }) : '',
  ]
    .filter(Boolean)
    .join(' · ')

  return (
    <>
      <button
        type="button"
        className="btn btn-sm btn-ghost -ml-2 w-fit"
        onClick={() => navigate('/plans')}
      >
        <IconArrowLeft size={14} stroke={1.9} /> {t('plans.detail.back')}
      </button>

      <Panel>
        <div className="flex flex-wrap items-start justify-between gap-3 px-5 py-4">
          <div className="flex min-w-0 flex-col gap-1.5">
            <div className="flex flex-wrap items-center gap-2">
              <h2 className="text-[17px] font-semibold tracking-[-0.01em]">{plan.name}</h2>
              {plan.running ? (
                <StatusBadge tone="info">{t('plans.status.running')}</StatusBadge>
              ) : plan.last_error ? (
                <StatusBadge tone="bad">{t('plans.status.lastFailed')}</StatusBadge>
              ) : (
                <StatusBadge tone="good">{t('plans.status.idle')}</StatusBadge>
              )}
              {plan.trigger?.mode !== 'manual' ? (
                <span className={badgeClass(plan.enabled ? 'info' : 'muted')}>
                  <span className="dot" />
                  {plan.enabled ? t('plans.detail.scheduleOn') : t('plans.detail.scheduleOff')}
                </span>
              ) : null}
            </div>
            <span className="text-xs text-muted-fg">
              {plan.description || t('plans.detail.noDescription')} · {triggerLabel(plan)}
              {plan.environment ? ` · ${t('plans.detail.env', { env: plan.environment })}` : ''} ·{' '}
              {t('plans.detail.updatedAt', { time: formatTimeAgo(plan.updated_at) })}
            </span>
            {!plan.running && !canRun ? (
              <span className="text-xs text-warning" role="status">{t(nodeStatus.unavailableKey)}</span>
            ) : null}
            <span className="text-xs text-subtle">
              {nextRunValue(plan)
                ? t('plans.detail.nextRunAt', { time: formatDateTime(nextRunValue(plan)) })
                : plan.trigger?.mode === 'manual'
                  ? t('plans.detail.manualHint')
                  : t('plans.detail.nextRunPending')}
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
                <IconPlayerStop size={13} stroke={1.9} /> {t('plans.action.stop')}
              </button>
            ) : (
              <button
                type="button"
                className="btn btn-sm btn-primary"
                disabled={busy || !canRun}
                onClick={() => run.mutate()}
              >
                <IconPlayerPlay size={13} stroke={1.9} /> {t('plans.action.run')}
              </button>
            )}
            <button type="button" className="btn btn-sm" onClick={() => setEditOpen(true)}>
              <IconPencil size={13} stroke={1.9} /> {t('plans.action.edit')}
            </button>
            <button
              type="button"
              className="btn btn-sm btn-ghost"
              title={plan.running ? t('plans.detail.deleteBusyTitle') : t('plans.action.deletePlan')}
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
              {t(item.labelKey)}
              {item.value === 'runs' && runs.length > 0 ? (
                <span className="ml-1 text-subtle">{runs.length}</span>
              ) : null}
            </button>
          ))}
        </div>
      </Panel>

      {tab === 'overview' ? (
        <>
        <StageProgress plan={plan} caseName={caseName} onRetry={() => run.mutate()} busy={busy || !canRun} />
        {plan.goal ? (
          <Panel>
            <PanelHead
              title={t('plans.goal.title')}
              subtitle={plan.goal.description || t('plans.goal.defaultDesc')}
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
                      ? t('plans.goal.met')
                      : plan.goal.status === 'unmet'
                        ? t('plans.goal.unmet')
                        : t('plans.goal.undecided')}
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
                  {t('plans.goal.evaluatedAt', { time: formatDateTime(plan.goal.evaluated_at) })}
                </span>
              ) : null}
            </div>
          </Panel>
        ) : null}
        <Panel>
          <PanelHead
            title={t('plans.stages.title')}
            subtitle={stagesSubtitle}
          />
          <div className="flex flex-col gap-0 p-4">
            {(plan.stages ?? []).length === 0 ? (
              <EmptyState
                icon="⌁"
                title={t('plans.stages.emptyTitle')}
                hint={t('plans.stages.emptyHint')}
              />
            ) : (
              (plan.stages ?? []).map((stage, index) => {
                const overrides = stageOverrides(stage)
                return (
                  <div key={`${stage.name}-${index}`} className="flow-stage-row">
                    {index > 0 ? (
                      <div className="flow-stage-connector">
                        <span>{t('plans.stages.connector')}</span>
                      </div>
                    ) : null}
                    <div className="flow-stage-card">
                      <div className="flow-stage-head">
                        <span className="flow-stage-index">{index + 1}</span>
                        <span className="text-sm font-semibold">{stage.name}</span>
                        <span className="badge badge-muted">
                          {t('plans.stages.caseCount', { count: stage.cases.length })}
                        </span>
                        {overrides.map(item => (
                          <span key={item} className="badge badge-muted">
                            {item}
                          </span>
                        ))}
                      </div>
                      {stage.cases.length === 0 ? (
                        <div className="px-3 py-3 text-xs text-subtle">{t('plans.stages.stageEmpty')}</div>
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
                                    {t('plans.stages.blocks', { count: summary.nodes })}
                                    {summary.controls > 0
                                      ? ` · ${t('plans.stages.controls', { count: summary.controls })}`
                                      : ''}
                                  </span>
                                ) : null}
                                {plan.running && plan.current_case === caseId ? (
                                  <span className={badgeClass('info')}>
                                    <span className="dot" />
                                    {t('plans.stageState.running')}
                                  </span>
                                ) : null}
                                <button
                                  type="button"
                                  className="btn btn-xs"
                                  title={t('plans.stages.viewFlowTitle')}
                                  onClick={() => navigate(`/cases?caseId=${encodeURIComponent(caseId)}`)}
                                >
                                  <IconLayoutGrid size={12} stroke={1.8} /> {t('plans.stages.blocksButton')}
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
            title={t('plans.trend.title')}
            subtitle={t('plans.trend.subtitle', {
              runs: trendQuery.data?.summary.runs ?? 0,
              successRate:
                trendQuery.data?.summary.avg_success_rate !== undefined
                  ? `${trendQuery.data.summary.avg_success_rate.toFixed(1)}%`
                  : '—',
              qps: trendQuery.data?.summary.avg_qps?.toFixed(1) ?? '—',
              p95: trendQuery.data?.summary.avg_p95_ms?.toFixed(0) ?? '—',
            })}
          />
          <div className="overflow-x-auto p-4">
            {(trendQuery.data?.points ?? []).length === 0 ? (
              <EmptyState
                icon="◇"
                title={t('plans.trend.emptyTitle')}
                hint={t('plans.trend.emptyHint')}
              />
            ) : (
              <table className="gs-table">
                <thead>
                  <tr>
                    <th>{t('run.col.run')}</th>
                    <th>{t('run.col.successRate')}</th>
                    <th>{t('run.col.qps')}</th>
                    <th>{t('run.col.p95')}</th>
                    <th>{t('plans.trend.col.failedRequests')}</th>
                    <th>{t('run.col.target')}</th>
                  </tr>
                </thead>
                <tbody>
                  {(trendQuery.data?.points ?? []).map(point => (
                    <tr key={point.run_id} className="is-clickable" onClick={() => navigate(planTaskPath(point.run_id, planId, 'runs'))}>
                      <td className="font-mono text-xs">
                        <Link className="text-primary hover:underline" to={planTaskPath(point.run_id, planId, 'runs')} onClick={event => event.stopPropagation()}>
                          {truncate(point.run_id, 22)}
                        </Link>
                      </td>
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
                            {point.goal_status === 'met'
                              ? t('run.passed')
                              : point.goal_status === 'unmet'
                                ? t('run.failed')
                                : t('plans.trend.goalUnset')}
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
          <PanelHead title={t('run.title')} subtitle={t('plans.runs.subtitle')} />
          {runs.length === 0 ? (
            <EmptyState
              icon="⇢"
              title={t('plans.runs.emptyTitle')}
              hint={t('plans.runs.emptyHint')}
            />
          ) : (
            <div className="overflow-x-auto">
              <table className="gs-table">
                <thead>
                  <tr>
                    <th>{t('plans.runs.col.task')}</th>
                    <th>{t('run.col.state')}</th>
                    <th>{t('run.col.target')}</th>
                    <th>{t('run.col.report')}</th>
                  </tr>
                </thead>
                <tbody>
                  {runs.map(item => (
                    <tr
                      key={item.task_id}
                      className="is-clickable"
                      onClick={() => navigate(planTaskPath(item.task_id, planId, 'runs'))}
                    >
                      <td className="font-mono text-xs">
                        <Link className="text-primary hover:underline" to={planTaskPath(item.task_id, planId, 'runs')} onClick={event => event.stopPropagation()}>
                          {truncate(item.task_id, 22)}
                        </Link>
                      </td>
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
                            {t('plans.runs.viewReport')}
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
          <PanelHead title={t('plans.config.title')} subtitle={t('plans.config.subtitle')} />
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
        onSubmit={(input, runAfter) => save.mutate({ input, runAfter })}
      />
    </>
  )
}
