/**
 * 压测计划
 *
 * 一个计划把用例按阶段编排成流水线：阶段内串行、阶段间可并行，支持环境与节点选择。
 * 新建计划与新建压测统一走 /create 向导；列表直接暴露「运行 / 停止 / 编辑 / 删除」，
 * 运行中的计划显示到阶段与用例级别，有任务在跑时缩短轮询间隔，不用手动刷新
 */
import { Select } from '@/components/select'
import { useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  IconCopy,
  IconFolder,
  IconPencil,
  IconPlayerPlay,
  IconPlayerStop,
  IconPlus,
  IconPower,
  IconRefresh,
  IconTrash,
} from '@tabler/icons-react'
import { useNavigate, useSearchParams } from 'react-router'
import { toast } from 'sonner'
import { useConfirm } from '@/components/confirm'
import { RowMenu } from '@/components/row-menu'
import { EmptyState, Kpi, Panel, PanelHead, SearchInput, Segmented, StatusBadge, TableSkeleton } from '@/components/ui'
import { api, errorText, type Folder, type Plan, type PlanInput, type RunRecord } from '@/lib/api'
import { formatDateTime, formatTimeAgo, shortId, truncate } from '@/lib/format'
import { useI18n } from '@/lib/i18n'
import { badgeClass, taskStateLabel, taskStateTone } from '@/lib/labels'
import { useRefresh } from '@/lib/refresh'
import { TaskListPage } from '@/pages/task'
import { PlanDialog } from './plan-dialog'
import { draftFromPlan, planSummary, toPlanInput, triggerLabel } from './plan-shared'
import { PlanTree, type FolderSelection } from './plan-tree'

type Filter = 'all' | 'running' | 'scheduled' | 'disabled'

const FILTERS: Array<{ value: Filter; labelKey: string }> = [
  { value: 'all', labelKey: 'run.all' },
  { value: 'running', labelKey: 'plans.status.running' },
  { value: 'scheduled', labelKey: 'plans.filter.scheduled' },
  { value: 'disabled', labelKey: 'plans.filter.disabled' },
]

/** 后端零值时间表示「没有下次运行」，不要渲染成 0001 年 */
function nextRunValue(plan: Plan): string {
  const raw = plan.next_run_at
  return raw && !raw.startsWith('0001') ? raw : ''
}

export function PlansPage() {
  const { t } = useI18n()
  const { enabled, interval } = useRefresh()
  const queryClient = useQueryClient()
  const confirm = useConfirm()
  const navigate = useNavigate()
  const [searchParams, setSearchParams] = useSearchParams()
  const tab = searchParams.get('tab') === 'tasks' ? 'tasks' : 'plans'
  const setTab = (next: string) => {
    const params = new URLSearchParams(searchParams)
    if (next === 'tasks') params.set('tab', 'tasks')
    else params.delete('tab')
    setSearchParams(params, { replace: true })
  }

  const [filter, setFilter] = useState<Filter>('all')
  const [keyword, setKeyword] = useState('')
  const [dialogOpen, setDialogOpen] = useState(false)
  const [editing, setEditing] = useState<Plan | null>(null)
  const [page, setPage] = useState(1)
  const [pageSize, setPageSize] = useState(20)
  const [selected, setSelected] = useState<string[]>([])
  /** null = 全部计划，'' = 未分组，其余为目录 ID */
  const [folderSelection, setFolderSelection] = useState<FolderSelection>(null)

  const plansQuery = useQuery({
    queryKey: ['plans'],
    queryFn: api.listPlans,
    // 有计划在跑就盯紧一点，否则跟随全局刷新开关
    refetchInterval: query => {
      const list = query.state.data?.plans ?? []
      return list.some(plan => plan.running) ? 2000 : enabled ? interval : false
    },
  })

  // 有用例在被引用时才会用到名字：一次拉全量，弹窗与列表共用
  const casesQuery = useQuery({ queryKey: ['cases'], queryFn: api.listCases })
  const cases = casesQuery.data?.cases ?? []
  const caseName = useMemo(() => {
    const map = new Map(cases.map(item => [item.id, item.name]))
    return (caseId?: string) => (caseId ? map.get(caseId) ?? caseId : '')
  }, [cases])

  const plans = plansQuery.data?.plans ?? []
  const anyRunning = plans.some(plan => plan.running)

  // 目录树：节点与计数由服务端算好，前端只按 parent_id 组树
  const foldersQuery = useQuery({ queryKey: ['folders'], queryFn: api.listFolders, retry: 1 })
  const folders = foldersQuery.data?.folders ?? []
  const folderDatabase = foldersQuery.data?.database ?? false
  const folderById = useMemo(() => new Map(folders.map(folder => [folder.id, folder])), [folders])

  // 选中父目录时把子目录的计划一起带上：点开「回归」看不到「回归/每日」会很奇怪
  const folderScope = useMemo(() => {
    if (folderSelection === null) return null
    if (folderSelection === '') return ''
    const scope = new Set([folderSelection])
    let grown = true
    while (grown) {
      grown = false
      for (const folder of folders) {
        if (folder.parent_id && scope.has(folder.parent_id) && !scope.has(folder.id)) {
          scope.add(folder.id)
          grown = true
        }
      }
    }
    return scope
  }, [folderSelection, folders])

  // 最近运行的状态从运行历史里取，避免为每条计划各开一次详情请求
  const runsQuery = useQuery({
    queryKey: ['runs'],
    queryFn: api.listRuns,
    enabled: plans.some(plan => (plan.last_run_ids?.length ?? 0) > 0),
    refetchInterval: anyRunning ? 4000 : false,
  })
  const runById = useMemo(() => {
    const map = new Map<string, RunRecord>()
    for (const run of runsQuery.data?.runs ?? []) map.set(run.task_id, run)
    return map
  }, [runsQuery.data])

  const filtered = useMemo(() => {
    const query = keyword.trim().toLowerCase()
    return plans.filter(plan => {
      if (folderScope === '') {
        if (plan.folder_id) return false
      } else if (folderScope instanceof Set) {
        if (!plan.folder_id || !folderScope.has(plan.folder_id)) return false
      }
      if (filter === 'running' && !plan.running) return false
      if (filter === 'scheduled' && !(plan.enabled && plan.trigger?.mode !== 'manual')) return false
      if (filter === 'disabled' && plan.enabled) return false
      if (!query) return true
      return [plan.name, plan.description, plan.id, plan.current_stage]
        .filter(Boolean)
        .some(value => String(value).toLowerCase().includes(query))
    })
  }, [plans, filter, keyword, folderScope])

  // 本地分页：计划数量通常不多，一次拉全量再切片，避免为翻页多发请求
  const pageCount = Math.max(1, Math.ceil(filtered.length / pageSize))
  const currentPage = Math.min(page, pageCount)
  const paged = filtered.slice((currentPage - 1) * pageSize, currentPage * pageSize)

  const invalidate = () => {
    void queryClient.invalidateQueries({ queryKey: ['plans'] })
    void queryClient.invalidateQueries({ queryKey: ['runs'] })
    void queryClient.invalidateQueries({ queryKey: ['tasks'] })
  }

  const save = useMutation({
    mutationFn: async (input: { plan: PlanInput; runAfter: boolean }) => {
      const saved = editing
        ? await api.updatePlan(editing.id, input.plan)
        : await api.createPlan(input.plan)
      if (input.runAfter) await api.runPlan(saved.plan.id)
      return { plan: saved.plan, runAfter: input.runAfter, editing: Boolean(editing) }
    },
    onSuccess: ({ plan, runAfter, editing: isEdit }) => {
      toast.success(
        isEdit
          ? t('plans.toast.saved', { name: plan.name })
          : t('plans.toast.created', { name: plan.name }),
        {
          description: runAfter ? t('plans.toast.runAfterOn') : t('plans.toast.runAfterOff'),
        },
      )
      setDialogOpen(false)
      setEditing(null)
      invalidate()
    },
  })

  const run = useMutation({
    mutationFn: (planId: string) => api.runPlan(planId),
    onSuccess: () => {
      toast.success(t('plans.toast.runStarted'), { description: t('plans.toast.runStartedDesc') })
      invalidate()
    },
    onError: error => toast.error(t('plans.toast.runFailed', { error: errorText(error) })),
  })

  const stop = useMutation({
    mutationFn: (planId: string) => api.stopPlan(planId),
    onSuccess: () => {
      toast.warning(t('plans.toast.stopped'), { description: t('plans.toast.stoppedDesc') })
      invalidate()
    },
    onError: error => toast.error(t('plans.toast.stopFailed', { error: errorText(error) })),
  })

  const remove = useMutation({
    mutationFn: (planId: string) => api.deletePlan(planId),
    onSuccess: () => {
      toast.success(t('plans.toast.deleted'))
      invalidate()
    },
    onError: error => toast.error(t('plans.toast.deleteFailed', { error: errorText(error) })),
  })

  // 单个启用/停用也走整体更新：后端不接受只改字段
  const updateOne = useMutation({
    mutationFn: ({ plan, input }: { plan: Plan; input: PlanInput }) =>
      api.updatePlan(plan.id, input),
    onSuccess: ({ plan }) => {
      toast.success(
        plan.enabled
          ? t('plans.toast.enabled', { name: plan.name })
          : t('plans.toast.disabled', { name: plan.name }),
      )
      invalidate()
    },
    onError: error => toast.error(t('plans.toast.updateFailed', { error: errorText(error) })),
  })

  // 复制：保留阶段与用例，名称加副本、默认不参与定时，避免复制完立刻双跑
  const duplicate = useMutation({
    mutationFn: (plan: Plan) => {
      const draft = draftFromPlan(plan)
      return api.createPlan(
        toPlanInput({
          ...draft,
          name: t('plans.duplicate.name', { name: plan.name }),
          enabled: false,
          mode: 'manual',
        }),
      )
    },
    onSuccess: ({ plan }) => {
      toast.success(t('plans.toast.duplicated', { name: plan.name }), {
        description: t('plans.toast.duplicatedDesc'),
      })
      invalidate()
    },
    onError: error => toast.error(t('plans.toast.duplicateFailed', { error: errorText(error) })),
  })

  // 目录：新建 / 改名 / 删除都走目录接口，计划只保存 folder_id
  const createFolder = useMutation({
    mutationFn: (input: { parentId: string; name: string }) =>
      api.createFolder({ name: input.name, parent_id: input.parentId }),
    onSuccess: ({ folder }) => {
      toast.success(t('plans.toast.folderCreated', { path: folder.path }))
      void queryClient.invalidateQueries({ queryKey: ['folders'] })
    },
    onError: error => toast.error(t('plans.toast.folderCreateFailed', { error: errorText(error) })),
  })

  const renameFolder = useMutation({
    mutationFn: (input: { id: string; name: string }) =>
      api.updateFolder(input.id, { name: input.name }),
    onSuccess: ({ folder }) => {
      toast.success(t('plans.toast.folderRenamed', { path: folder.path }))
      void queryClient.invalidateQueries({ queryKey: ['folders'] })
    },
    onError: error => toast.error(t('plans.toast.folderRenameFailed', { error: errorText(error) })),
  })

  const removeFolder = useMutation({
    mutationFn: (id: string) => api.deleteFolder(id),
    onSuccess: () => {
      toast.success(t('plans.toast.folderDeleted'))
      void queryClient.invalidateQueries({ queryKey: ['folders'] })
    },
    onError: error => toast.error(t('plans.toast.folderDeleteFailed', { error: errorText(error) })),
  })

  const handleDeleteFolder = async (folder: Folder) => {
    const ok = await confirm({
      title: t('plans.confirm.deleteFolderTitle'),
      message: (
        <>
          {t('plans.confirm.deleteFolderBefore')} <strong>{folder.path}</strong>{' '}
          {t('plans.confirm.deleteFolderAfter')}
        </>
      ),
      confirmText: t('plans.action.delete'),
      danger: true,
    })
    if (ok) removeFolder.mutate(folder.id)
  }

  const batch = useMutation({
    mutationFn: async (input: { ids: string[]; action: 'delete' | 'enable' | 'disable' }) => {
      for (const id of input.ids) {
        if (input.action === 'delete') {
          await api.deletePlan(id)
          continue
        }
        const detail = await api.getPlan(id)
        const draft = draftFromPlan(detail.plan)
        await api.updatePlan(id, toPlanInput({ ...draft, enabled: input.action === 'enable' }))
      }
      return input
    },
    onSuccess: ({ ids, action }) => {
      const key =
        action === 'delete'
          ? 'plans.toast.batchDelete'
          : action === 'enable'
            ? 'plans.toast.batchEnable'
            : 'plans.toast.batchDisable'
      toast.success(t(key, { count: ids.length }))
      setSelected([])
      invalidate()
    },
    onError: error => toast.error(t('plans.toast.batchFailed', { error: errorText(error) })),
  })

  const handleBatchDelete = async () => {
    const ok = await confirm({
      title: t('plans.confirm.batchDeleteTitle'),
      message: (
        <>
          {t('plans.confirm.batchBefore')} <strong>{selected.length}</strong>{' '}
          {t('plans.confirm.batchAfter')}
        </>
      ),
      confirmText: t('plans.action.delete'),
      danger: true,
    })
    if (ok) batch.mutate({ ids: selected, action: 'delete' })
  }

  const busyPlanId =
    (run.isPending && run.variables) ||
    (stop.isPending && stop.variables) ||
    (remove.isPending && remove.variables) ||
    null

  const runningCount = plans.filter(plan => plan.running).length
  const scheduledCount = plans.filter(
    plan => plan.enabled && plan.trigger?.mode !== 'manual',
  ).length
  const errorCount = plans.filter(plan => Boolean(plan.last_error)).length

  const openCreate = () => {
    // 统一入口在压测计划：新建压测与新建计划都走 /plans/new 向导
    navigate('/plans/new?kind=plan')
  }

  const openEdit = (plan: Plan) => {
    setEditing(plan)
    setDialogOpen(true)
  }

  const handleDelete = async (plan: Plan) => {
    const ok = await confirm({
      title: t('plans.action.deletePlan'),
      message: (
        <>
          {t('plans.confirm.deleteBefore')} <strong>{plan.name}</strong>{' '}
          {t('plans.confirm.deleteAfter')}
        </>
      ),
      confirmText: t('plans.action.delete'),
      danger: true,
    })
    if (ok) remove.mutate(plan.id)
  }

  return (
    <>
      <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
        <Segmented
          options={[
            { value: 'plans', label: t('plans.list.title') },
            { value: 'tasks', label: t('plans.tab.tasks') },
          ]}
          value={tab}
          onChange={value => setTab(String(value))}
        />
        <span className="text-xs text-subtle">{t('plans.tabsHint')}</span>
      </div>

      {tab === 'tasks' ? (
        <TaskListPage />
      ) : (
        <>
      <div className="kpi-grid">
        <Kpi label={t('plans.kpi.total')} value={plans.length} foot={t('plans.kpi.totalFoot')} />
        <Kpi
          label={t('plans.status.running')}
          value={runningCount}
          tone="info"
          foot={t('plans.kpi.runningFoot')}
        />
        <Kpi label={t('plans.kpi.scheduled')} value={scheduledCount} foot={t('plans.kpi.scheduledFoot')} />
        <Kpi
          label={t('plans.kpi.errors')}
          value={errorCount}
          tone={errorCount > 0 ? 'bad' : 'good'}
          foot={errorCount > 0 ? t('plans.kpi.errorsFoot') : t('plans.kpi.noErrorsFoot')}
        />
      </div>

      <Panel className="flex h-[calc(100dvh-20rem)] min-h-[520px] flex-col">
        <PanelHead
          title={t('plans.list.title')}
          subtitle={
            plans.length > 0
              ? t('plans.list.subtitleCount', { total: plans.length, visible: filtered.length })
              : t('plans.list.subtitleEmpty')
          }
          actions={
            <>
              <SearchInput
                value={keyword}
                onChange={value => {
                  setKeyword(value)
                  setPage(1)
                }}
                placeholder={t('plans.list.searchPlaceholder')}
              />
              <Segmented
                options={FILTERS.map(item => ({ value: item.value, label: t(item.labelKey) }))}
                value={filter}
                onChange={value => {
                  setFilter(value)
                  setPage(1)
                }}
              />
              <button
                type="button"
                className="btn btn-sm btn-ghost"
                title={t('shell.refresh')}
                onClick={() => void plansQuery.refetch()}
              >
                <IconRefresh size={15} stroke={1.8} />
              </button>
              <button type="button" className="btn btn-sm btn-primary" onClick={openCreate}>
                <IconPlus size={14} stroke={1.9} />
                {t('plans.new')}
              </button>
            </>
          }
        />

        <div className="flex min-h-0 flex-1 max-lg:flex-col">
          <PlanTree
            folders={folders}
            planTotal={plans.length}
            ungroupedCount={plans.filter(plan => !plan.folder_id).length}
            selectedId={folderSelection}
            onSelect={value => {
              setFolderSelection(value)
              setPage(1)
              setSelected([])
            }}
            loading={foldersQuery.isPending}
            error={foldersQuery.isError ? errorText(foldersQuery.error) : ''}
            onRetry={() => void foldersQuery.refetch()}
            unavailable={folderDatabase ? undefined : t('plans.folders.unavailable')}
            onCreatePlan={openCreate}
            onCreateFolder={(parentId, name) => createFolder.mutateAsync({ parentId, name })}
            onRenameFolder={(id, name) => renameFolder.mutateAsync({ id, name })}
            onDeleteFolder={folder => void handleDeleteFolder(folder)}
          />

          <div className="flex min-h-0 min-w-0 flex-1 flex-col">
        {selected.length > 0 ? (
          <div className="flex flex-wrap items-center gap-2 border-b border-border bg-muted px-5 py-2 text-xs">
            <span className="font-medium">{t('plans.selectedCount', { count: selected.length })}</span>
            <button
              type="button"
              className="btn btn-xs"
              disabled={batch.isPending}
              onClick={() => batch.mutate({ ids: selected, action: 'enable' })}
            >
              {t('plans.batch.enable')}
            </button>
            <button
              type="button"
              className="btn btn-xs"
              disabled={batch.isPending}
              onClick={() => batch.mutate({ ids: selected, action: 'disable' })}
            >
              {t('plans.batch.disable')}
            </button>
            <button
              type="button"
              className="btn btn-xs btn-danger"
              disabled={batch.isPending}
              onClick={() => void handleBatchDelete()}
            >
              {t('plans.batch.delete')}
            </button>
            <button
              type="button"
              className="btn btn-xs btn-ghost ml-auto"
              onClick={() => setSelected([])}
            >
              {t('plans.batch.cancel')}
            </button>
          </div>
        ) : null}

        {plansQuery.isPending ? (
          <TableSkeleton />
        ) : plansQuery.isError ? (
          <EmptyState
            icon="!"
            title={t('plans.loadFailed')}
            hint={errorText(plansQuery.error)}
            action={
              <button type="button" className="btn btn-sm" onClick={() => void plansQuery.refetch()}>
                {t('run.reload')}
              </button>
            }
          />
        ) : filtered.length === 0 ? (
          <EmptyState
            icon="⌁"
            title={
              plans.length === 0
                ? t('plans.empty.title')
                : keyword
                  ? t('plans.empty.noMatch', { keyword })
                  : t('plans.empty.filtered')
            }
            hint={
              plans.length === 0
                ? cases.length === 0
                  ? t('plans.empty.hintNoCases')
                  : t('plans.empty.hintNoPlans')
                : t('plans.empty.hintFiltered')
            }
            action={
              plans.length === 0 ? (
                cases.length === 0 ? (
                  <button type="button" className="btn btn-sm" onClick={() => navigate('/cases')}>
                    {t('plans.empty.goCases')}
                  </button>
                ) : (
                  <button type="button" className="btn btn-sm btn-primary" onClick={openCreate}>
                    {t('plans.new')}
                  </button>
                )
              ) : undefined
            }
          />
        ) : (
          <div className="min-h-0 flex-1 overflow-auto">
            <table className="gs-table">
              <thead>
                <tr>
                  <th className="w-9">
                    <input
                      type="checkbox"
                      aria-label={t('plans.list.selectAll')}
                      checked={paged.length > 0 && paged.every(plan => selected.includes(plan.id))}
                      onChange={event => {
                        const ids = paged.map(plan => plan.id)
                        setSelected(previous =>
                          event.target.checked
                            ? Array.from(new Set([...previous, ...ids]))
                            : previous.filter(id => !ids.includes(id)),
                        )
                      }}
                    />
                  </th>
                  <th>{t('plans.col.plan')}</th>
                  <th>{t('plans.col.stages')}</th>
                  <th>{t('plans.col.trigger')}</th>
                  <th>{t('run.col.state')}</th>
                  <th>{t('plans.col.lastRun')}</th>
                  <th>{t('plans.col.updatedAt')}</th>
                  <th className="cell-actions">{t('plans.col.actions')}</th>
                </tr>
              </thead>
              <tbody>
                {paged.map((plan, rowIndex) => {
                  const lastRunId = plan.last_run_ids?.[plan.last_run_ids.length - 1]
                  const lastRun = lastRunId ? runById.get(lastRunId) : undefined
                  return (
                    <tr
                      key={plan.id}
                      className="is-clickable"
                      onClick={() => navigate(`/plans/${plan.id}`)}
                    >
                      <td onClick={event => event.stopPropagation()}>
                        <input
                          type="checkbox"
                          aria-label={t('plans.list.selectPlan', { name: plan.name })}
                          checked={selected.includes(plan.id)}
                          onChange={() =>
                            setSelected(previous =>
                              previous.includes(plan.id)
                                ? previous.filter(id => id !== plan.id)
                                : [...previous, plan.id],
                            )
                          }
                        />
                      </td>
                      <td>
                        <div className="flex flex-col gap-0.5">
                          <span className="flex items-center gap-1.5">
                            <span className="w-5 shrink-0 text-right text-xs text-subtle">
                              {(currentPage - 1) * pageSize + rowIndex + 1}
                            </span>
                            <span className="font-medium">{plan.name}</span>
                            {plan.trigger?.mode !== 'manual' ? (
                              <span
                                className={badgeClass(plan.enabled ? 'info' : 'muted')}
                                title={
                                  plan.enabled
                                    ? t('plans.nextRunAt', {
                                        time: nextRunValue(plan)
                                          ? formatDateTime(nextRunValue(plan))
                                          : t('plans.nextRunPending'),
                                      })
                                    : t('plans.scheduleDisabled')
                                }
                              >
                                <span className="dot" />
                                {plan.trigger.mode === 'cron' ? 'cron' : t('plans.trigger.intervalBadge')}
                              </span>
                            ) : null}
                          </span>
                          <span className="flex items-center gap-1.5 text-xs text-subtle">
                            {plan.folder_id && folderById.get(plan.folder_id) ? (
                              <span
                                className="inline-flex max-w-[160px] shrink-0 items-center gap-1 rounded border border-border px-1 py-0 text-[11px]"
                                title={folderById.get(plan.folder_id)?.path}
                              >
                                <IconFolder size={10} stroke={1.9} />
                                <span className="truncate">
                                  {folderById.get(plan.folder_id)?.name}
                                </span>
                              </span>
                            ) : null}
                            <span className="truncate">
                              {truncate(plan.description, 40) || t('plans.list.planFallback', { id: shortId(plan.id) })}
                            </span>
                          </span>
                        </div>
                      </td>
                      <td className="text-muted-fg">{planSummary(plan)}</td>
                      <td className="text-muted-fg">
                        <div className="flex flex-col gap-0.5">
                          <span>
                            {triggerLabel(plan)}
                            {plan.trigger?.mode !== 'manual' && !plan.enabled ? (
                              <span className="ml-1 text-xs text-subtle">{t('plans.disabledSuffix')}</span>
                            ) : null}
                          </span>
                          {nextRunValue(plan) ? (
                            <span className="text-xs text-subtle">
                              {t('plans.nextRun', { time: formatDateTime(nextRunValue(plan)) })}
                            </span>
                          ) : plan.trigger?.mode !== 'manual' && plan.enabled ? (
                            <span className="text-xs text-subtle">{t('plans.nextRunPendingText')}</span>
                          ) : null}
                        </div>
                      </td>
                      <td>
                        <div className="flex flex-col gap-1">
                          {plan.running ? (
                            <StatusBadge tone="info">{t('plans.status.running')}</StatusBadge>
                          ) : plan.last_error ? (
                            <StatusBadge tone="bad">{t('plans.status.lastFailed')}</StatusBadge>
                          ) : (
                            <StatusBadge tone="good">{t('plans.status.idle')}</StatusBadge>
                          )}
                          {plan.running && (plan.current_stage || plan.current_case) ? (
                            <span className="text-xs text-subtle">
                              {plan.current_stage || '—'}
                              {plan.current_case ? ` · ${caseName(plan.current_case)}` : ''}
                            </span>
                          ) : null}
                          {!plan.running && plan.last_error ? (
                            <span
                              className="max-w-[220px] truncate text-xs"
                              style={{ color: 'var(--danger)' }}
                              title={plan.last_error}
                            >
                              {plan.last_error}
                            </span>
                          ) : null}
                        </div>
                      </td>
                      <td className="cell-muted">
                        {lastRunId ? (
                          <button
                            type="button"
                            className="flex flex-col items-start gap-0.5 text-left"
                            onClick={event => {
                              event.stopPropagation()
                              navigate(`/tasks/${lastRunId}`)
                            }}
                          >
                            <span className="flex items-center gap-1.5">
                              <StatusBadge tone={taskStateTone(lastRun?.state)}>
                                {taskStateLabel(lastRun?.state)}
                              </StatusBadge>
                              <span
                                className="font-mono text-[11px] text-subtle"
                                title={lastRunId}
                              >
                                {shortId(lastRunId)}
                              </span>
                            </span>
                            <span className="text-xs text-subtle">
                              {formatDateTime(plan.last_run_at)}
                            </span>
                          </button>
                        ) : (
                          <span className="text-subtle">{t('plans.neverRun')}</span>
                        )}
                      </td>
                      <td className="cell-muted">{formatTimeAgo(plan.updated_at)}</td>
                      <td className="cell-actions" onClick={event => event.stopPropagation()}>
                        <div className="cell-actions-inner">
                          {plan.running ? (
                            <button
                              type="button"
                              className="btn btn-xs btn-danger"
                              disabled={busyPlanId === plan.id}
                              onClick={() => stop.mutate(plan.id)}
                            >
                              <IconPlayerStop size={12} stroke={1.9} /> {t('plans.action.stop')}
                            </button>
                          ) : (
                            <button
                              type="button"
                              className="btn btn-xs btn-primary"
                              disabled={busyPlanId === plan.id}
                              onClick={() => run.mutate(plan.id)}
                            >
                              <IconPlayerPlay size={12} stroke={1.9} /> {t('plans.action.run')}
                            </button>
                          )}
                          <RowMenu
                            items={[
                              {
                                label: t('plans.action.edit'),
                                icon: <IconPencil size={13} stroke={1.9} />,
                                onSelect: () => openEdit(plan),
                              },
                              {
                                label: t('plans.action.duplicate'),
                                icon: <IconCopy size={13} stroke={1.9} />,
                                onSelect: () => duplicate.mutate(plan),
                              },
                              {
                                label: plan.enabled
                                  ? t('plans.action.disableSchedule')
                                  : t('plans.action.enableSchedule'),
                                icon: <IconPower size={13} stroke={1.9} />,
                                onSelect: () =>
                                  updateOne.mutate({
                                    plan,
                                    input: toPlanInput({
                                      ...draftFromPlan(plan),
                                      enabled: !plan.enabled,
                                    }),
                                  }),
                              },
                              {
                                label: t('plans.action.delete'),
                                icon: <IconTrash size={13} stroke={1.9} />,
                                danger: true,
                                disabled: plan.running || busyPlanId === plan.id,
                                onSelect: () => void handleDelete(plan),
                              },
                            ]}
                          />
                        </div>
                      </td>
                    </tr>
                  )
                })}
              </tbody>
            </table>
          </div>
        )}

        {filtered.length > 0 ? (
          <div className="flex flex-wrap items-center justify-between gap-2 border-t border-border px-5 py-2.5 text-xs text-muted-fg">
            <span>
              {t('plans.pagination.pageInfo', {
                page: currentPage,
                pages: pageCount,
                total: filtered.length,
              })}
            </span>
            <div className="flex items-center gap-2">
              <label className="flex items-center gap-1">
                {t('plans.pagination.perPage')}
                <Select
                  className="select h-7 w-[92px] px-1 text-xs"
                  value={pageSize}
                  onChange={event => {
                    setPageSize(Number(event.target.value))
                    setPage(1)
                  }}
                >
                  <option value={10}>10</option>
                  <option value={20}>20</option>
                  <option value={50}>50</option>
                </Select>
                {t('plans.pagination.unit')}
              </label>
              <button
                type="button"
                className="btn btn-xs"
                disabled={currentPage <= 1}
                onClick={() => setPage(currentPage - 1)}
              >
                {t('plans.pagination.prev')}
              </button>
              <button
                type="button"
                className="btn btn-xs"
                disabled={currentPage >= pageCount}
                onClick={() => setPage(currentPage + 1)}
              >
                {t('plans.pagination.next')}
              </button>
            </div>
          </div>
        ) : null}

        <div className="border-t border-border px-5 py-3 text-xs text-muted-fg">
          {t('plans.list.footNote')}
        </div>
          </div>
        </div>
      </Panel>

      <PlanDialog
        open={dialogOpen}
        plan={editing}
        cases={cases}
        folders={folders}
        defaultFolderId={folderSelection && folderSelection !== '' ? folderSelection : undefined}
        pending={save.isPending}
        error={save.isError ? errorText(save.error) : null}
        onClose={() => {
          setDialogOpen(false)
          setEditing(null)
          save.reset()
        }}
        onSubmit={(input, runAfter) => save.mutate({ plan: input, runAfter })}
      />
        </>
      )}
    </>
  )
}
