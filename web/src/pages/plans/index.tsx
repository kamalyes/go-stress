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
import { badgeClass, taskStateLabel, taskStateTone } from '@/lib/labels'
import { useRefresh } from '@/lib/refresh'
import { TaskListPage } from '@/pages/task'
import { PlanDialog } from './plan-dialog'
import { draftFromPlan, planSummary, toPlanInput, triggerLabel } from './plan-shared'
import { PlanTree, type FolderSelection } from './plan-tree'

type Filter = 'all' | 'running' | 'scheduled' | 'disabled'

const FILTERS: Array<{ value: Filter; label: string }> = [
  { value: 'all', label: '全部' },
  { value: 'running', label: '运行中' },
  { value: 'scheduled', label: '定时' },
  { value: 'disabled', label: '已停用' },
]

/** 后端零值时间表示「没有下次运行」，不要渲染成 0001 年 */
function nextRunValue(plan: Plan): string {
  const raw = plan.next_run_at
  return raw && !raw.startsWith('0001') ? raw : ''
}

export function PlansPage() {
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
      toast.success(isEdit ? `计划已保存：${plan.name}` : `计划已创建：${plan.name}`, {
        description: runAfter ? '已开始执行第一个阶段' : '可在列表中随时手动触发',
      })
      setDialogOpen(false)
      setEditing(null)
      invalidate()
    },
  })

  const run = useMutation({
    mutationFn: (planId: string) => api.runPlan(planId),
    onSuccess: () => {
      toast.success('计划已开始执行', { description: '阶段与用例进度会实时显示在列表里' })
      invalidate()
    },
    onError: error => toast.error(`触发失败：${errorText(error)}`),
  })

  const stop = useMutation({
    mutationFn: (planId: string) => api.stopPlan(planId),
    onSuccess: () => {
      toast.warning('计划已停止', { description: '正在执行的任务会一并停止' })
      invalidate()
    },
    onError: error => toast.error(`停止失败：${errorText(error)}`),
  })

  const remove = useMutation({
    mutationFn: (planId: string) => api.deletePlan(planId),
    onSuccess: () => {
      toast.success('计划已删除')
      invalidate()
    },
    onError: error => toast.error(`删除失败：${errorText(error)}`),
  })

  // 单个启用/停用也走整体更新：后端不接受只改字段
  const updateOne = useMutation({
    mutationFn: ({ plan, input }: { plan: Plan; input: PlanInput }) =>
      api.updatePlan(plan.id, input),
    onSuccess: ({ plan }) => {
      toast.success(plan.enabled ? `已启用：${plan.name}` : `已停用：${plan.name}`)
      invalidate()
    },
    onError: error => toast.error(`更新失败：${errorText(error)}`),
  })

  // 复制：保留阶段与用例，名称加副本、默认不参与定时，避免复制完立刻双跑
  const duplicate = useMutation({
    mutationFn: (plan: Plan) => {
      const draft = draftFromPlan(plan)
      return api.createPlan(
        toPlanInput({ ...draft, name: `${plan.name} 副本`, enabled: false, mode: 'manual' }),
      )
    },
    onSuccess: ({ plan }) => {
      toast.success(`已复制为「${plan.name}」`, { description: '复制出来的计划默认只手动触发' })
      invalidate()
    },
    onError: error => toast.error(`复制失败：${errorText(error)}`),
  })

  // 目录：新建 / 改名 / 删除都走目录接口，计划只保存 folder_id
  const createFolder = useMutation({
    mutationFn: (input: { parentId: string; name: string }) =>
      api.createFolder({ name: input.name, parent_id: input.parentId }),
    onSuccess: ({ folder }) => {
      toast.success(`目录已创建：${folder.path}`)
      void queryClient.invalidateQueries({ queryKey: ['folders'] })
    },
    onError: error => toast.error(`新建目录失败：${errorText(error)}`),
  })

  const renameFolder = useMutation({
    mutationFn: (input: { id: string; name: string }) =>
      api.updateFolder(input.id, { name: input.name }),
    onSuccess: ({ folder }) => {
      toast.success(`目录已改名：${folder.path}`)
      void queryClient.invalidateQueries({ queryKey: ['folders'] })
    },
    onError: error => toast.error(`改名失败：${errorText(error)}`),
  })

  const removeFolder = useMutation({
    mutationFn: (id: string) => api.deleteFolder(id),
    onSuccess: () => {
      toast.success('目录已删除')
      void queryClient.invalidateQueries({ queryKey: ['folders'] })
    },
    onError: error => toast.error(`删除目录失败：${errorText(error)}`),
  })

  const handleDeleteFolder = async (folder: Folder) => {
    const ok = await confirm({
      title: '删除目录',
      message: (
        <>
          目录 <strong>{folder.path}</strong> 会被删除。只有空目录能删，
          底下还有子目录或计划时会提示先搬走
        </>
      ),
      confirmText: '删除',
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
      const verb =
        action === 'delete' ? '删除' : action === 'enable' ? '启用' : '停用'
      toast.success(`已${verb} ${ids.length} 个计划`)
      setSelected([])
      invalidate()
    },
    onError: error => toast.error(`批量操作失败：${errorText(error)}`),
  })

  const handleBatchDelete = async () => {
    const ok = await confirm({
      title: '批量删除计划',
      message: (
        <>
          将删除 <strong>{selected.length}</strong> 个计划，已经跑出来的任务与报告不受影响
        </>
      ),
      confirmText: '删除',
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
      title: '删除计划',
      message: (
        <>
          计划 <strong>{plan.name}</strong> 的定义会被删除，已经跑出来的任务与报告不受影响
        </>
      ),
      confirmText: '删除',
      danger: true,
    })
    if (ok) remove.mutate(plan.id)
  }

  return (
    <>
      <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
        <Segmented
          options={[
            { value: 'plans', label: '压测计划' },
            { value: 'tasks', label: '压测任务' },
          ]}
          value={tab}
          onChange={value => setTab(String(value))}
        />
        <span className="text-xs text-subtle">压测计划包含压测任务：计划按阶段编排，每次执行生成一条压测任务</span>
      </div>

      {tab === 'tasks' ? (
        <TaskListPage />
      ) : (
        <>
      <div className="kpi-grid">
        <Kpi label="计划总数" value={plans.length} foot="阶段化编排的用例集合" />
        <Kpi label="运行中" value={runningCount} tone="info" foot="同一计划同时只跑一份" />
        <Kpi label="定时启用" value={scheduledCount} foot="按间隔或 cron 到点自动触发" />
        <Kpi
          label="有错误"
          value={errorCount}
          tone={errorCount > 0 ? 'bad' : 'good'}
          foot={errorCount > 0 ? '查看最近一次失败原因' : '最近执行无失败'}
        />
      </div>

      <Panel className="flex h-[calc(100dvh-20rem)] min-h-[520px] flex-col">
        <PanelHead
          title="压测计划"
          subtitle={
            plans.length > 0
              ? `共 ${plans.length} 个 · 当前显示 ${filtered.length} 个`
              : '把用例按阶段串起来，手动或按间隔触发'
          }
          actions={
            <>
              <SearchInput
                value={keyword}
                onChange={value => {
                  setKeyword(value)
                  setPage(1)
                }}
                placeholder="搜索计划名称 / 阶段"
              />
              <Segmented
                options={FILTERS}
                value={filter}
                onChange={value => {
                  setFilter(value)
                  setPage(1)
                }}
              />
              <button
                type="button"
                className="btn btn-sm btn-ghost"
                title="刷新"
                onClick={() => void plansQuery.refetch()}
              >
                <IconRefresh size={15} stroke={1.8} />
              </button>
              <button type="button" className="btn btn-sm btn-primary" onClick={openCreate}>
                <IconPlus size={14} stroke={1.9} />
                新建计划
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
            unavailable={
              folderDatabase
                ? undefined
                : '目录服务暂时不可用：请检查 Master 是否正常运行或存储目录是否可写'
            }
            onCreatePlan={openCreate}
            onCreateFolder={(parentId, name) => createFolder.mutateAsync({ parentId, name })}
            onRenameFolder={(id, name) => renameFolder.mutateAsync({ id, name })}
            onDeleteFolder={folder => void handleDeleteFolder(folder)}
          />

          <div className="flex min-h-0 min-w-0 flex-1 flex-col">
        {selected.length > 0 ? (
          <div className="flex flex-wrap items-center gap-2 border-b border-border bg-muted px-5 py-2 text-xs">
            <span className="font-medium">已选 {selected.length} 个</span>
            <button
              type="button"
              className="btn btn-xs"
              disabled={batch.isPending}
              onClick={() => batch.mutate({ ids: selected, action: 'enable' })}
            >
              批量启用
            </button>
            <button
              type="button"
              className="btn btn-xs"
              disabled={batch.isPending}
              onClick={() => batch.mutate({ ids: selected, action: 'disable' })}
            >
              批量停用
            </button>
            <button
              type="button"
              className="btn btn-xs btn-danger"
              disabled={batch.isPending}
              onClick={() => void handleBatchDelete()}
            >
              批量删除
            </button>
            <button
              type="button"
              className="btn btn-xs btn-ghost ml-auto"
              onClick={() => setSelected([])}
            >
              取消选择
            </button>
          </div>
        ) : null}

        {plansQuery.isPending ? (
          <TableSkeleton />
        ) : plansQuery.isError ? (
          <EmptyState
            icon="!"
            title="加载计划失败"
            hint={errorText(plansQuery.error)}
            action={
              <button type="button" className="btn btn-sm" onClick={() => void plansQuery.refetch()}>
                重新加载
              </button>
            }
          />
        ) : filtered.length === 0 ? (
          <EmptyState
            icon="⌁"
            title={
              plans.length === 0
                ? '还没有计划'
                : keyword
                  ? `没有匹配「${keyword}」的计划`
                  : '该筛选下暂无计划'
            }
            hint={
              plans.length === 0
                ? cases.length === 0
                  ? '先在用例库准备至少一份配置，再回来把它们编排成阶段'
                  : '把用例按「基线 → 峰值 → 收尾」编成阶段，一键触发整条流水线'
                : '调整筛选条件或清空搜索词后重试'
            }
            action={
              plans.length === 0 ? (
                cases.length === 0 ? (
                  <button type="button" className="btn btn-sm" onClick={() => navigate('/cases')}>
                    去用例库
                  </button>
                ) : (
                  <button type="button" className="btn btn-sm btn-primary" onClick={openCreate}>
                    新建计划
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
                      aria-label="全选当前页"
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
                  <th>计划</th>
                  <th>阶段</th>
                  <th>触发</th>
                  <th>状态</th>
                  <th>最近运行</th>
                  <th>更新时间</th>
                  <th className="cell-actions">操作</th>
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
                          aria-label={`选择 ${plan.name}`}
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
                                    ? `下次执行：${
                                        nextRunValue(plan) ? formatDateTime(nextRunValue(plan)) : '待计算'
                                      }`
                                    : '定时调度已停用'
                                }
                              >
                                <span className="dot" />
                                {plan.trigger.mode === 'cron' ? 'cron' : '间隔'}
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
                              {truncate(plan.description, 40) || `计划 ${shortId(plan.id)}`}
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
                              <span className="ml-1 text-xs text-subtle">（已停用）</span>
                            ) : null}
                          </span>
                          {nextRunValue(plan) ? (
                            <span className="text-xs text-subtle">
                              下次 {formatDateTime(nextRunValue(plan))}
                            </span>
                          ) : plan.trigger?.mode !== 'manual' && plan.enabled ? (
                            <span className="text-xs text-subtle">下次时间待计算</span>
                          ) : null}
                        </div>
                      </td>
                      <td>
                        <div className="flex flex-col gap-1">
                          {plan.running ? (
                            <StatusBadge tone="info">运行中</StatusBadge>
                          ) : plan.last_error ? (
                            <StatusBadge tone="bad">上次失败</StatusBadge>
                          ) : (
                            <StatusBadge tone="good">空闲</StatusBadge>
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
                          <span className="text-subtle">从未运行</span>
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
                              <IconPlayerStop size={12} stroke={1.9} /> 停止
                            </button>
                          ) : (
                            <button
                              type="button"
                              className="btn btn-xs btn-primary"
                              disabled={busyPlanId === plan.id}
                              onClick={() => run.mutate(plan.id)}
                            >
                              <IconPlayerPlay size={12} stroke={1.9} /> 运行
                            </button>
                          )}
                          <RowMenu
                            items={[
                              {
                                label: '编辑',
                                icon: <IconPencil size={13} stroke={1.9} />,
                                onSelect: () => openEdit(plan),
                              },
                              {
                                label: '复制',
                                icon: <IconCopy size={13} stroke={1.9} />,
                                onSelect: () => duplicate.mutate(plan),
                              },
                              {
                                label: plan.enabled ? '停用调度' : '启用调度',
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
                                label: '删除',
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
              第 {currentPage} / {pageCount} 页 · 共 {filtered.length} 个
            </span>
            <div className="flex items-center gap-2">
              <label className="flex items-center gap-1">
                每页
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
                条
              </label>
              <button
                type="button"
                className="btn btn-xs"
                disabled={currentPage <= 1}
                onClick={() => setPage(currentPage - 1)}
              >
                上一页
              </button>
              <button
                type="button"
                className="btn btn-xs"
                disabled={currentPage >= pageCount}
                onClick={() => setPage(currentPage + 1)}
              >
                下一页
              </button>
            </div>
          </div>
        ) : null}

        <div className="border-t border-border px-5 py-3 text-xs text-muted-fg">
          计划只保存用例 ID：用例更新后，下次运行自动用上新版本；阶段覆盖项留空时沿用用例自身配置。
          目录、计划与阶段存放在 PostgreSQL 的 ops 层，运行结果汇总在 dw 层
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
