/**
 * 计划编辑器（右侧抽屉）
 *
 * 交互对齐 MeterSphere 的 createAndEditPlanDrawer：
 * 表单 label 在输入框上方、触发方式用分段按钮、阶段折叠成一栏、
 * 低频项收进「更多阶段设置」，底部按钮固定不随内容滚动
 */
import { Select } from '@/components/select'
import { useEffect, useMemo, useState } from 'react'
import {
  IconArrowDown,
  IconArrowUp,
  IconChevronDown,
  IconChevronRight,
  IconGripVertical,
  IconPlus,
  IconTrash,
} from '@tabler/icons-react'
import clsx from 'clsx'
import { CronField } from '@/components/cron-field'
import { Drawer } from '@/components/drawer'
import { Field } from '@/components/ui'
import type { CaseItem, Folder, Plan } from '@/lib/api'
import {
  draftFromPlan,
  emptyStage,
  loadPressurePresets,
  toPlanInput,
  validateDraft,
  type PlanDraft,
  type PressurePreset,
  type StageDraft,
} from './plan-shared'
import { PlanExecutionFields } from './plan-execution-fields'

interface PlanDialogProps {
  open: boolean
  /** null 表示新建 */
  plan: Plan | null
  cases: CaseItem[]
  /** 目录树：计划按目录归类，改动同步到左侧树 */
  folders: Folder[]
  /** 新建时的默认目录（当前选中的目录） */
  defaultFolderId?: string
  pending: boolean
  /** 服务端返回的校验错误 */
  error?: string | null
  onClose: () => void
  onSubmit: (input: ReturnType<typeof toPlanInput>, runAfter: boolean) => void
}

const MODES: Array<{ value: PlanDraft['mode']; label: string }> = [
  { value: 'manual', label: '手动' },
  { value: 'interval', label: '间隔' },
  { value: 'cron', label: 'cron' },
]

/** 单个阶段：折叠头 + 用例选择 + 覆盖项 + 更多设置 */
export function StageCard({
  stage,
  index,
  total,
  expanded,
  cases,
  onToggleExpand,
  onChange,
  onRemove,
  onMove,
}: {
  stage: StageDraft
  index: number
  total: number
  expanded: boolean
  cases: CaseItem[]
  onToggleExpand: () => void
  onChange: (patch: Partial<StageDraft>) => void
  onRemove: () => void
  onMove: (offset: number) => void
}) {
  const [keyword, setKeyword] = useState('')
  const [advancedOpen, setAdvancedOpen] = useState(false)
  // 拖动排序：记录被拖起的下标，松手落到目标行即可调整阶段内执行顺序
  const [dragIndex, setDragIndex] = useState<number | null>(null)
  const caseById = useMemo(() => new Map(cases.map(item => [item.id, item])), [cases])
  const selected = useMemo(() => new Set(stage.cases), [stage.cases])

  const candidates = useMemo(() => {
    const query = keyword.trim().toLowerCase()
    return cases.filter(item => {
      if (!query) return true
      return [item.name, item.folder, item.id, ...(item.tags ?? [])]
        .filter(Boolean)
        .some(value => String(value).toLowerCase().includes(query))
    })
  }, [cases, keyword])

  // 右侧只列还没加入阶段的：已选用例留在左侧执行顺序里，避免两边重复展示
  const availableCases = useMemo(
    () => candidates.filter(item => !selected.has(item.id)),
    [candidates, selected],
  )

  const presets = loadPressurePresets()
  const hasOverride = Boolean(
    stage.concurrency.trim() || stage.duration.trim() || stage.requests.trim(),
  )
  const isPresetActive = (preset: PressurePreset) =>
    String(preset.concurrency) === stage.concurrency.trim() &&
    String(preset.durationSeconds) === stage.duration.trim() &&
    (preset.requests ? String(preset.requests) : '') === stage.requests.trim()

  const advancedSummary = [
    stage.continueOnError ? '失败后继续' : '',
    Number(stage.pauseSeconds) > 0 ? `阶段间隔 ${stage.pauseSeconds} 秒` : '',
  ]
    .filter(Boolean)
    .join(' · ')
  // 折叠时把关键覆盖值带在标题上，不用展开也知道这一阶段跑多大压力
  const overrideSummary = [
    stage.concurrency.trim() ? `${stage.concurrency.trim()} 并发` : '',
    stage.requests.trim()
      ? `${stage.requests.trim()} 请求`
      : stage.duration.trim()
        ? `${stage.duration.trim()} 秒`
        : '',
  ]
    .filter(Boolean)
    .join(' / ')

  const toggle = (caseId: string) => {
    onChange({
      cases: selected.has(caseId)
        ? stage.cases.filter(id => id !== caseId)
        : [...stage.cases, caseId],
    })
  }

  const clearOverrides = () => onChange({ concurrency: '', duration: '', requests: '' })

  const dropCase = (targetIndex: number) => {
    if (dragIndex === null || dragIndex === targetIndex) return
    const next = [...stage.cases]
    const [moved] = next.splice(dragIndex, 1)
    next.splice(targetIndex, 0, moved)
    onChange({ cases: next })
    setDragIndex(null)
  }

  const moveCase = (from: number, offset: number) => {
    const to = from + offset
    if (to < 0 || to >= stage.cases.length) return
    const next = [...stage.cases]
    const [moved] = next.splice(from, 1)
    next.splice(to, 0, moved)
    onChange({ cases: next })
  }

  return (
    <div
      className={clsx(
        'rounded-[10px] border bg-card transition',
        expanded ? 'border-border shadow-sm' : 'border-border/70',
      )}
    >
      <div className="flex items-center gap-2 px-3 py-2">
        <button
          type="button"
          className="grid h-6 w-6 shrink-0 place-items-center rounded-md text-muted-fg hover:bg-muted"
          onClick={onToggleExpand}
          aria-label={expanded ? '收起阶段' : '展开阶段'}
        >
          {expanded ? <IconChevronDown size={14} /> : <IconChevronRight size={14} />}
        </button>
        <span className="badge badge-muted shrink-0">阶段 {index + 1}</span>
        <input
          className="input h-7 min-w-0 flex-1 border-transparent bg-transparent px-1 text-[13px] font-medium hover:border-border focus:border-border"
          value={stage.name}
          placeholder="阶段名称，如 基线 / 峰值"
          onChange={event => onChange({ name: event.target.value })}
        />
        {!expanded && overrideSummary ? (
          <span className="hidden shrink-0 rounded bg-muted px-1.5 py-0.5 text-[11px] text-subtle sm:inline">
            {overrideSummary}
          </span>
        ) : null}
        <span className="shrink-0 text-xs text-subtle">{stage.cases.length} 个用例</span>
        <button
          type="button"
          className="btn btn-xs btn-ghost"
          title="上移"
          disabled={index === 0}
          onClick={() => onMove(-1)}
        >
          <IconArrowUp size={13} stroke={1.8} />
        </button>
        <button
          type="button"
          className="btn btn-xs btn-ghost"
          title="下移"
          disabled={index === total - 1}
          onClick={() => onMove(1)}
        >
          <IconArrowDown size={13} stroke={1.8} />
        </button>
        <button
          type="button"
          className="btn btn-xs btn-ghost"
          title="删除阶段"
          disabled={total === 1}
          onClick={onRemove}
        >
          <IconTrash size={13} stroke={1.8} />
        </button>
      </div>

      {expanded ? (
        <div className="flex flex-col gap-3 border-t border-border px-3 py-3">
          <div className="grid grid-cols-1 gap-3 md:grid-cols-2">
            <div className="flex flex-col gap-1.5">
              <div className="flex items-center justify-between gap-2">
                <span className="text-xs font-medium text-muted-fg">
                  执行顺序 · {stage.cases.length} 个用例
                </span>
                {stage.cases.length > 0 ? (
                  <button
                    type="button"
                    className="text-[11px] text-subtle transition hover:text-[var(--danger)]"
                    onClick={() => onChange({ cases: [] })}
                  >
                    清空
                  </button>
                ) : null}
              </div>
              {stage.cases.length === 0 ? (
                <div className="flex min-h-[88px] flex-col items-center justify-center gap-1 rounded-lg border border-dashed border-border px-3 py-4 text-center text-xs text-subtle">
                  <span>还没有选用例</span>
                  <span className="text-[11px]">从右侧点选，加入顺序就是执行顺序</span>
                </div>
              ) : (
                <ol className="flex max-h-[190px] flex-col gap-1 overflow-y-auto">
                  {stage.cases.map((caseId, caseIndex) => {
                    const item = caseById.get(caseId)
                    return (
                      <li
                        key={caseId}
                        onDragOver={event => {
                          if (dragIndex === null || dragIndex === caseIndex) return
                          event.preventDefault()
                          event.dataTransfer.dropEffect = 'move'
                        }}
                        onDrop={event => {
                          event.preventDefault()
                          dropCase(caseIndex)
                        }}
                        className={clsx(
                          'flex items-center gap-2 rounded-lg border px-2 py-1.5 text-xs transition',
                          dragIndex === caseIndex
                            ? 'border-primary/50 bg-primary/5 opacity-60'
                            : 'border-transparent bg-muted hover:border-border',
                        )}
                      >
                        <span
                          className="shrink-0 cursor-grab text-subtle hover:text-muted-fg active:cursor-grabbing"
                          title="拖动调整执行顺序"
                          draggable
                          onDragStart={event => {
                            setDragIndex(caseIndex)
                            event.dataTransfer.effectAllowed = 'move'
                            event.dataTransfer.setData('text/plain', caseId)
                          }}
                          onDragEnd={() => setDragIndex(null)}
                        >
                          <IconGripVertical size={13} stroke={1.8} />
                        </span>
                        <span className="grid h-4 w-4 shrink-0 place-items-center rounded-full bg-card text-[10px] font-medium text-muted-fg">
                          {caseIndex + 1}
                        </span>
                        <span className="min-w-0 flex-1 truncate" title={item?.name ?? caseId}>
                          {item?.name ?? `已删除的用例 ${caseId}`}
                          {item?.folder ? (
                            <span className="ml-1 text-subtle">· {item.folder}</span>
                          ) : null}
                        </span>
                        <button
                          type="button"
                          className="btn-remove"
                          title="上移"
                          disabled={caseIndex === 0}
                          onClick={() => moveCase(caseIndex, -1)}
                        >
                          <IconArrowUp size={12} stroke={1.9} />
                        </button>
                        <button
                          type="button"
                          className="btn-remove"
                          title="下移"
                          disabled={caseIndex === stage.cases.length - 1}
                          onClick={() => moveCase(caseIndex, 1)}
                        >
                          <IconArrowDown size={12} stroke={1.9} />
                        </button>
                        <button
                          type="button"
                          className="btn-remove"
                          title="移出本阶段"
                          onClick={() => toggle(caseId)}
                        >
                          <IconTrash size={12} stroke={1.9} />
                        </button>
                      </li>
                    )
                  })}
                </ol>
              )}
            </div>

            <div className="flex flex-col gap-1.5">
              <div className="flex items-center justify-between gap-2">
                <span className="text-xs font-medium text-muted-fg">用例库</span>
                {cases.length > 0 ? (
                  <span className="text-[11px] text-subtle">{availableCases.length} 个可选</span>
                ) : null}
              </div>
              <input
                className="input h-8"
                value={keyword}
                placeholder="搜索用例名称 / 目录 / 标签"
                spellCheck={false}
                onChange={event => setKeyword(event.target.value)}
              />
              <div className="flex max-h-[190px] min-h-[88px] flex-col gap-0.5 overflow-y-auto rounded-lg border border-border p-1">
                {cases.length === 0 ? (
                  <span className="px-2 py-3 text-xs text-subtle">
                    用例库为空，先到「用例库」建一份配置
                  </span>
                ) : candidates.length === 0 ? (
                  <span className="px-2 py-3 text-xs text-subtle">没有匹配的用例</span>
                ) : availableCases.length === 0 ? (
                  <span className="px-2 py-3 text-xs text-subtle">
                    {keyword.trim() ? '匹配的用例都已加入本阶段' : '用例已全部加入本阶段'}
                  </span>
                ) : (
                  availableCases.map(item => (
                    <button
                      key={item.id}
                      type="button"
                      onClick={() => toggle(item.id)}
                      className="group flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left text-xs transition hover:bg-muted"
                      title={`加入阶段：${item.name}`}
                    >
                      <span className="grid h-4 w-4 shrink-0 place-items-center rounded border border-border text-subtle transition group-hover:border-primary group-hover:text-primary">
                        <IconPlus size={10} stroke={2.4} />
                      </span>
                      <span className="min-w-0 flex-1 truncate">{item.name}</span>
                      {item.folder ? (
                        <span className="max-w-[42%] shrink-0 truncate text-[11px] text-subtle">
                          {item.folder}
                        </span>
                      ) : null}
                    </button>
                  ))
                )}
              </div>
            </div>
          </div>

          <div className="grid grid-cols-2 gap-3 md:grid-cols-3">
            <Field label="并发覆盖" hint="留空沿用用例">
              <input
                type="number"
                min={1}
                className="input h-8"
                value={stage.concurrency}
                placeholder="如 200"
                onChange={event => onChange({ concurrency: event.target.value })}
              />
            </Field>
            <Field label="时长覆盖（秒）" hint="留空沿用用例">
              <input
                type="number"
                min={1}
                className="input h-8"
                value={stage.duration}
                placeholder="如 300"
                onChange={event => onChange({ duration: event.target.value })}
              />
            </Field>
            <Field label="请求数覆盖" hint="优先于时长">
              <input
                type="number"
                min={1}
                className="input h-8"
                value={stage.requests}
                placeholder="如 10000"
                onChange={event => onChange({ requests: event.target.value })}
              />
            </Field>
          </div>

          <div className="flex flex-wrap items-center gap-1.5">
            <span className="text-[11px] text-subtle">压力预设：</span>
            {presets.map(preset => {
              const active = isPresetActive(preset)
              return (
                <button
                  key={preset.id}
                  type="button"
                  className={clsx('btn btn-xs', active && 'btn-primary')}
                  title={preset.description}
                  aria-pressed={active}
                  onClick={() =>
                    onChange({
                      concurrency: String(preset.concurrency),
                      duration: String(preset.durationSeconds),
                      requests: preset.requests ? String(preset.requests) : '',
                    })
                  }
                >
                  {preset.label}
                </button>
              )
            })}
            {presets.length === 0 ? (
              <span className="text-[11px] text-subtle">还没有预设，可在「新建压测」里管理</span>
            ) : null}
            {hasOverride ? (
              <button
                type="button"
                className="ml-auto text-[11px] text-subtle transition hover:underline hover:opacity-70"
                onClick={clearOverrides}
              >
                清除覆盖
              </button>
            ) : null}
          </div>

          <div className="rounded-lg border border-border/70">
            <button
              type="button"
              className="flex w-full items-center gap-1.5 rounded-lg px-3 py-2 text-left text-xs text-muted-fg transition hover:bg-muted/60"
              aria-expanded={advancedOpen}
              onClick={() => setAdvancedOpen(open => !open)}
            >
              {advancedOpen ? <IconChevronDown size={13} /> : <IconChevronRight size={13} />}
              <span>更多阶段设置</span>
              <span className="text-[11px] text-subtle">
                · {advancedSummary || '失败处理与阶段间隔'}
              </span>
            </button>
            {advancedOpen ? (
              <div className="flex flex-wrap items-center gap-x-5 gap-y-2 border-t border-border/70 px-3 py-2.5">
                <label className="switch">
                  <input
                    type="checkbox"
                    checked={stage.continueOnError}
                    onChange={event => onChange({ continueOnError: event.target.checked })}
                  />
                  <span className="track" />
                  用例失败后继续执行后续用例
                </label>
                <label className="flex items-center gap-2 text-xs text-muted-fg">
                  阶段结束等待
                  <input
                    type="number"
                    min={0}
                    className="input h-8 w-20"
                    value={stage.pauseSeconds}
                    placeholder="0"
                    onChange={event => onChange({ pauseSeconds: event.target.value })}
                  />
                  秒
                </label>
              </div>
            ) : null}
          </div>
        </div>
      ) : null}
    </div>
  )
}

export function PlanDialog({
  open,
  plan,
  cases,
  folders,
  defaultFolderId,
  pending,
  error,
  onClose,
  onSubmit,
}: PlanDialogProps) {
  const [draft, setDraft] = useState<PlanDraft>(() => draftFromPlan(plan))
  const [runAfter, setRunAfter] = useState(false)
  const [expanded, setExpanded] = useState<string[]>([])

  // 每次打开都按当前计划重置：编辑到一半关抽屉放弃修改是预期行为
  useEffect(() => {
    if (!open) return
    const next = draftFromPlan(plan)
    // 新建时落在当前选中的目录下，省得建完再拖一次
    if (!plan && defaultFolderId) next.folderId = defaultFolderId
    setDraft(next)
    setRunAfter(false)
    // 只有一个阶段时直接展开，多个阶段先折叠，方便一眼看到全局
    setExpanded(next.stages.length === 1 ? [next.stages[0].id] : [])
  }, [open, plan, defaultFolderId])

  const patch = (value: Partial<PlanDraft>) => setDraft(previous => ({ ...previous, ...value }))

  const patchStage = (id: string, value: Partial<StageDraft>) =>
    setDraft(previous => ({
      ...previous,
      stages: previous.stages.map(stage => (stage.id === id ? { ...stage, ...value } : stage)),
    }))

  const removeStage = (id: string) =>
    setDraft(previous => ({
      ...previous,
      stages: previous.stages.filter(stage => stage.id !== id),
    }))

  const moveStage = (index: number, offset: number) => {
    const target = index + offset
    if (target < 0 || target >= draft.stages.length) return
    const stages = [...draft.stages]
    const [moved] = stages.splice(index, 1)
    stages.splice(target, 0, moved)
    patch({ stages })
  }

  const localError = validateDraft(draft)
  const totalCases = draft.stages.reduce((sum, stage) => sum + stage.cases.length, 0)

  return (
    <Drawer
      open={open}
      title={plan ? `编辑计划 · ${plan.name}` : '新建计划'}
      subtitle={`${draft.stages.length} 个阶段串行执行 · ${totalCases} 个用例`}
      width={820}
      onClose={onClose}
      footer={
        <>
          {localError || error ? (
            <span className="mr-auto text-xs" style={{ color: 'var(--danger)' }}>
              {error ?? localError}
            </span>
          ) : (
            <label className="switch mr-auto">
              <input
                type="checkbox"
                checked={runAfter}
                onChange={event => setRunAfter(event.target.checked)}
              />
              <span className="track" />
              保存后立即运行
            </label>
          )}
          <button type="button" className="btn btn-sm" onClick={onClose}>
            取消
          </button>
          <button
            type="button"
            className="btn btn-sm btn-primary"
            disabled={pending || Boolean(localError)}
            onClick={() => onSubmit(toPlanInput(draft), runAfter)}
          >
            {pending ? '保存中…' : plan ? '保存' : '创建'}
          </button>
        </>
      }
    >
      <div className="flex flex-col gap-5">
        <div className="flex flex-col gap-3">
          <span className="text-[11px] font-semibold uppercase tracking-wide text-subtle">基本信息</span>
          <Field label="计划名称" required>
            <input
              className="input"
              value={draft.name}
              placeholder="如 每日基线回归"
              autoFocus
              onChange={event => patch({ name: event.target.value })}
            />
          </Field>
          <Field label="说明">
            <input
              className="input"
              value={draft.description}
              placeholder="这个计划压什么、什么时候跑"
              onChange={event => patch({ description: event.target.value })}
            />
          </Field>
          <Field label="目录" hint="左侧目录树按这里归类，留空即未分组">
            <Select
              className="select"
              value={draft.folderId}
              onChange={event => patch({ folderId: event.target.value })}
            >
              <option value="">未分组</option>
              {folders.map(folder => (
                <option key={folder.id} value={folder.id}>
                  {`${'　'.repeat(Math.max(0, folder.level - 1))}${folder.name}`}
                </option>
              ))}
            </Select>
          </Field>
        </div>

        <div className="flex flex-col gap-3 border-t border-border pt-4">
          <span className="text-[11px] font-semibold uppercase tracking-wide text-subtle">
            环境与节点
          </span>
          <PlanExecutionFields draft={draft} onChange={patch} />
        </div>

        <div className="flex flex-col gap-3 border-t border-border pt-4">
          <span className="text-[11px] font-semibold uppercase tracking-wide text-subtle">触发方式</span>
          <div className="grid grid-cols-3 gap-1 rounded-[10px] border border-border p-1">
            {MODES.map(mode => (
              <button
                key={mode.value}
                type="button"
                className={clsx(
                  'rounded-md px-2 py-1.5 text-xs transition',
                  draft.mode === mode.value
                    ? 'bg-primary font-medium text-primary-fg shadow-sm'
                    : 'text-muted-fg hover:bg-muted',
                )}
                onClick={() => patch({ mode: mode.value })}
              >
                {mode.label}
              </button>
            ))}
          </div>

          {draft.mode === 'manual' ? (
            <span className="text-xs text-subtle">只在控制台手动点「运行」时触发</span>
          ) : draft.mode === 'interval' ? (
            <Field label="间隔（秒）" hint="最小 10 秒；上一次跑完才开始计时">
              <input
                type="number"
                min={10}
                className="input"
                value={draft.interval}
                onChange={event => patch({ interval: event.target.value })}
              />
            </Field>
          ) : (
            <CronField
              label="cron 表达式"
              value={draft.cron}
              onChange={value => patch({ cron: value })}
            />
          )}

          <label className="switch">
            <input
              type="checkbox"
              checked={draft.enabled}
              onChange={event => patch({ enabled: event.target.checked })}
            />
            <span className="track" />
            启用定时调度（手动触发不受影响）
          </label>
        </div>

        <div className="flex flex-col gap-3 border-t border-border pt-4">
          <span className="text-[11px] font-semibold uppercase tracking-wide text-subtle">
            目标闸门 · 验收标准（可选）
          </span>
          <Field label="目标描述" hint="告诉团队这次压测要达成什么">
            <input
              className="input"
              value={draft.goalDescription}
              placeholder="如 核心接口 P95 低于 300ms 且成功率不低于 99%"
              onChange={event => patch({ goalDescription: event.target.value })}
            />
          </Field>
          <Field
            label="验收标准"
            hint="每行「指标: 表达式列表」，如 http_req_duration: p(95)<300；支持 http_req_failed: rate<0.01、http_req_success: rate>=0.99、http_reqs: rate>=100"
          >
            <textarea
              className="textarea mono"
              rows={3}
              spellCheck={false}
              value={draft.goalCriteriaText}
              placeholder={'http_req_duration: p(95)<300, p(99)<500\nhttp_req_failed: rate<0.01'}
              onChange={event => patch({ goalCriteriaText: event.target.value })}
            />
          </Field>
        </div>

        <div className="flex flex-col gap-2 border-t border-border pt-4">
          <div className="flex items-center justify-between">
            <span className="text-[11px] font-semibold uppercase tracking-wide text-subtle">
              阶段 · 按上下顺序执行
            </span>
            <button
              type="button"
              className="btn btn-xs btn-ghost"
              onClick={() => {
                const next = emptyStage(draft.stages.length + 1)
                patch({ stages: [...draft.stages, next] })
                setExpanded(previous => [...previous, next.id])
              }}
            >
              <IconPlus size={13} stroke={1.9} /> 添加阶段
            </button>
          </div>

          <div className="flex flex-col gap-2">
            {draft.stages.map((stage, index) => (
              <StageCard
                key={stage.id}
                stage={stage}
                index={index}
                total={draft.stages.length}
                expanded={expanded.includes(stage.id)}
                cases={cases}
                onToggleExpand={() =>
                  setExpanded(previous =>
                    previous.includes(stage.id)
                      ? previous.filter(id => id !== stage.id)
                      : [...previous, stage.id],
                  )
                }
                onChange={value => patchStage(stage.id, value)}
                onRemove={() => removeStage(stage.id)}
                onMove={offset => moveStage(index, offset)}
              />
            ))}
          </div>

          <p className="text-xs text-subtle">
            阶段内的用例串行执行；覆盖项留空即沿用用例自身配置，请求数优先于时长。
            用例只存 ID，用例更新后计划自动用上新版本。
          </p>
        </div>
      </div>
    </Drawer>
  )
}
