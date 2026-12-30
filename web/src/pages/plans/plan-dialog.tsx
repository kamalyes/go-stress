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
import { usePlanNodes } from './use-plan-nodes'
import { hasExecutionNode } from '@/lib/scheduling'
import { useI18n } from '@/lib/i18n'
import {
  draftFromPlan,
  emptyStage,
  loadPressurePresets,
  pressurePresetDescription,
  pressurePresetLabel,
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

const MODES: Array<{ value: PlanDraft['mode']; labelKey: string }> = [
  { value: 'manual', labelKey: 'plans.mode.manual' },
  { value: 'interval', labelKey: 'plans.mode.interval' },
  { value: 'cron', labelKey: 'plans.mode.cron' },
]

/** 单个阶段：折叠头 + 用例选择 + 覆盖项 + 更多设置 */
export function StageCard({
  stage,
  index,
  total,
  expanded,
  cases,
  onCreateCase,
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
  onCreateCase?: () => void
  onToggleExpand: () => void
  onChange: (patch: Partial<StageDraft>) => void
  onRemove: () => void
  onMove: (offset: number) => void
}) {
  const { t } = useI18n()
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
    stage.continueOnError ? t('plans.stage.continueOnErrorSummary') : '',
    Number(stage.pauseSeconds) > 0
      ? t('plans.stage.pauseSummary', { seconds: stage.pauseSeconds })
      : '',
  ]
    .filter(Boolean)
    .join(' · ')
  // 折叠时把关键覆盖值带在标题上，不用展开也知道这一阶段跑多大压力
  const overrideSummary = [
    stage.concurrency.trim()
      ? t('plans.stage.overrideConcurrency', { value: stage.concurrency.trim() })
      : '',
    stage.requests.trim()
      ? t('plans.stage.overrideRequests', { value: stage.requests.trim() })
      : stage.duration.trim()
        ? t('plans.stage.overrideDuration', { value: stage.duration.trim() })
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
      <div className="flex items-center gap-2 px-3 py-2 max-sm:flex-wrap">
        <button
          type="button"
          className="grid h-6 w-6 shrink-0 place-items-center rounded-md text-muted-fg hover:bg-muted"
          aria-expanded={expanded}
          onClick={onToggleExpand}
          aria-label={expanded ? t('plans.stage.collapse') : t('plans.stage.expand')}
        >
          {expanded ? <IconChevronDown size={14} /> : <IconChevronRight size={14} />}
        </button>
        <span className="badge badge-muted shrink-0">
          {t('plans.stage.index', { index: index + 1 })}
        </span>
        <input
          className="input h-7 min-w-0 flex-1 max-sm:order-last max-sm:flex-none max-sm:w-full border-transparent bg-transparent px-1 text-[13px] font-medium hover:border-border focus:border-border"
          aria-label={t('plans.stage.namePlaceholder')}
          value={stage.name}
          placeholder={t('plans.stage.namePlaceholder')}
          onChange={event => onChange({ name: event.target.value })}
        />
        {!expanded && overrideSummary ? (
          <span className="hidden shrink-0 rounded bg-muted px-1.5 py-0.5 text-[11px] text-subtle sm:inline">
            {overrideSummary}
          </span>
        ) : null}
        <span className="shrink-0 text-xs text-subtle">
          {t('plans.stages.caseCount', { count: stage.cases.length })}
        </span>
        <button
          type="button"
          className="btn btn-xs btn-ghost"
          title={t('plans.action.moveUp')}
          disabled={index === 0}
          onClick={() => onMove(-1)}
        >
          <IconArrowUp size={13} stroke={1.8} />
        </button>
        <button
          type="button"
          className="btn btn-xs btn-ghost"
          title={t('plans.action.moveDown')}
          disabled={index === total - 1}
          onClick={() => onMove(1)}
        >
          <IconArrowDown size={13} stroke={1.8} />
        </button>
        <button
          type="button"
          className="btn btn-xs btn-ghost"
          title={t('plans.stage.remove')}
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
                  {t('plans.stage.orderTitle', { count: stage.cases.length })}
                </span>
                {onCreateCase ? (
                  <button type="button" className="btn btn-xs" onClick={onCreateCase}>
                    {t('task.create.newScenario')}
                  </button>
                ) : null}
                {stage.cases.length > 0 ? (
                  <button
                    type="button"
                    className="text-[11px] text-subtle transition hover:text-[var(--danger)]"
                    onClick={() => onChange({ cases: [] })}
                  >
                    {t('plans.stage.clear')}
                  </button>
                ) : null}
              </div>
              {stage.cases.length === 0 ? (
                <div className="flex min-h-[88px] flex-col items-center justify-center gap-1 rounded-lg border border-dashed border-border px-3 py-4 text-center text-xs text-subtle">
                  <span>{t('plans.stage.noCases')}</span>
                  <span className="text-[11px]">{t('plans.stage.noCasesHint')}</span>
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
                          title={t('plans.stage.dragHint')}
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
                          {item?.name ?? t('plans.deletedCase', { id: caseId })}
                          {item?.folder ? (
                            <span className="ml-1 text-subtle">· {item.folder}</span>
                          ) : null}
                        </span>
                        <button
                          type="button"
                          className="btn-remove"
                          title={t('plans.action.moveUp')}
                          disabled={caseIndex === 0}
                          onClick={() => moveCase(caseIndex, -1)}
                        >
                          <IconArrowUp size={12} stroke={1.9} />
                        </button>
                        <button
                          type="button"
                          className="btn-remove"
                          title={t('plans.action.moveDown')}
                          disabled={caseIndex === stage.cases.length - 1}
                          onClick={() => moveCase(caseIndex, 1)}
                        >
                          <IconArrowDown size={12} stroke={1.9} />
                        </button>
                        <button
                          type="button"
                          className="btn-remove"
                          title={t('plans.case.remove')}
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
                <span className="text-xs font-medium text-muted-fg">{t('plans.stage.caseLibrary')}</span>
                {cases.length > 0 ? (
                  <span className="text-[11px] text-subtle">
                    {t('plans.stage.availableCount', { count: availableCases.length })}
                  </span>
                ) : null}
              </div>
              <input
                className="input h-8"
                value={keyword}
                placeholder={t('plans.stage.searchCases')}
                spellCheck={false}
                onChange={event => setKeyword(event.target.value)}
              />
              <div className="flex max-h-[190px] min-h-[88px] flex-col gap-0.5 overflow-y-auto rounded-lg border border-border p-1">
                {cases.length === 0 ? (
                  <span className="px-2 py-3 text-xs text-subtle">
                    {t('plans.stage.libraryEmpty')}
                  </span>
                ) : candidates.length === 0 ? (
                  <span className="px-2 py-3 text-xs text-subtle">{t('plans.stage.noMatchingCases')}</span>
                ) : availableCases.length === 0 ? (
                  <span className="px-2 py-3 text-xs text-subtle">
                    {keyword.trim() ? t('plans.stage.allMatchedAdded') : t('plans.stage.allAdded')}
                  </span>
                ) : (
                  availableCases.map(item => (
                    <button
                      key={item.id}
                      type="button"
                      onClick={() => toggle(item.id)}
                      className="group flex w-full items-center gap-2 rounded-md px-2 py-1.5 text-left text-xs transition hover:bg-muted"
                      title={t('plans.stage.addCase', { name: item.name })}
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
            <Field label={t('plans.field.concurrency')} hint={t('plans.field.inheritHint')}>
              <input
                type="number"
                min={1}
                className="input h-8"
                value={stage.concurrency}
                placeholder={t('plans.field.concurrencyPlaceholder')}
                onChange={event => onChange({ concurrency: event.target.value })}
              />
            </Field>
            <Field label={t('plans.field.duration')} hint={t('plans.field.inheritHint')}>
              <input
                type="number"
                min={1}
                className="input h-8"
                value={stage.duration}
                placeholder={t('plans.field.durationPlaceholder')}
                onChange={event => onChange({ duration: event.target.value })}
              />
            </Field>
            <Field label={t('plans.field.requests')} hint={t('plans.field.requestsHint')}>
              <input
                type="number"
                min={1}
                className="input h-8"
                value={stage.requests}
                placeholder={t('plans.field.requestsPlaceholder')}
                onChange={event => onChange({ requests: event.target.value })}
              />
            </Field>
          </div>

          <div className="flex flex-wrap items-center gap-1.5">
            <span className="text-[11px] text-subtle">{t('plans.preset.label')}</span>
            {presets.map(preset => {
              const active = isPresetActive(preset)
              return (
                <button
                  key={preset.id}
                  type="button"
                  className={clsx('btn btn-xs', active && 'btn-primary')}
                  title={pressurePresetDescription(preset)}
                  aria-pressed={active}
                  onClick={() =>
                    onChange({
                      concurrency: String(preset.concurrency),
                      duration: String(preset.durationSeconds),
                      requests: preset.requests ? String(preset.requests) : '',
                    })
                  }
                >
                  {pressurePresetLabel(preset)}
                </button>
              )
            })}
            {presets.length === 0 ? (
              <span className="text-[11px] text-subtle">{t('plans.preset.managerEmptyHint')}</span>
            ) : null}
            {hasOverride ? (
              <button
                type="button"
                className="ml-auto text-[11px] text-subtle transition hover:underline hover:opacity-70"
                onClick={clearOverrides}
              >
                {t('plans.preset.clearOverride')}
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
              <span>{t('plans.stage.advanced')}</span>
              <span className="text-[11px] text-subtle">
                · {advancedSummary || t('plans.stage.advancedDefault')}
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
                  {t('plans.stage.continueOnErrorLabel')}
                </label>
                <label className="flex items-center gap-2 text-xs text-muted-fg">
                  {t('plans.stage.pauseLabel')}
                  <input
                    type="number"
                    min={0}
                    className="input h-8 w-20"
                    value={stage.pauseSeconds}
                    placeholder="0"
                    onChange={event => onChange({ pauseSeconds: event.target.value })}
                  />
                  {t('plans.stage.pauseUnit')}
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
  const { t } = useI18n()
  const [draft, setDraft] = useState<PlanDraft>(() => draftFromPlan(plan))
  const [runAfter, setRunAfter] = useState(false)
  const nodeStatus = usePlanNodes(open)
  const canRun = !plan?.running && nodeStatus.ready && hasExecutionNode(
    nodeStatus.nodes,
    draft.nodeMode === 'specific' ? draft.slaveIds : [],
    draft.nodeMode === 'region' ? draft.slaveRegion.trim() : '',
  )
  useEffect(() => {
    if (!canRun) setRunAfter(false)
  }, [canRun])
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
      title={plan ? t('plans.drawer.editTitle', { name: plan.name }) : t('plans.new')}
      subtitle={t('plans.drawer.subtitle', { stages: draft.stages.length, cases: totalCases })}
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
                checked={canRun && runAfter}
                disabled={!canRun || pending}
                onChange={event => setRunAfter(event.target.checked)}
              />
              <span className="track" />
              {t('plans.footer.runAfter')}
            </label>
          )}
          <button type="button" className="btn btn-sm" onClick={onClose}>
            {t('plans.action.cancel')}
          </button>
          <button
            type="button"
            className="btn btn-sm btn-primary"
            disabled={pending || Boolean(localError)}
            onClick={() => onSubmit(toPlanInput(draft), canRun && runAfter)}
          >
            {pending
              ? t('plans.action.saving')
              : plan
                ? t('plans.action.save')
                : t('plans.action.create')}
          </button>
        </>
      }
    >
      <div className="flex flex-col gap-5">
        <div className="flex flex-col gap-3">
          <span className="text-[11px] font-semibold uppercase tracking-wide text-subtle">
            {t('plans.section.basic')}
          </span>
          <Field label={t('plans.field.name')} required>
            <input
              className="input"
              value={draft.name}
              placeholder={t('plans.field.namePlaceholder')}
              autoFocus
              onChange={event => patch({ name: event.target.value })}
            />
          </Field>
          <Field label={t('plans.field.description')}>
            <input
              className="input"
              value={draft.description}
              placeholder={t('plans.field.descriptionPlaceholder')}
              onChange={event => patch({ description: event.target.value })}
            />
          </Field>
          <Field label={t('plans.field.folder')} hint={t('plans.field.folderHint')}>
            <Select
              className="select"
              value={draft.folderId}
              onChange={event => patch({ folderId: event.target.value })}
            >
              <option value="">{t('plans.folder.ungrouped')}</option>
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
            {t('plans.section.execution')}
          </span>
          <PlanExecutionFields draft={draft} onChange={patch} />
        </div>

        <div className="flex flex-col gap-3 border-t border-border pt-4">
          <span className="text-[11px] font-semibold uppercase tracking-wide text-subtle">
            {t('plans.section.trigger')}
          </span>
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
                {t(mode.labelKey)}
              </button>
            ))}
          </div>

          {draft.mode === 'manual' ? (
            <span className="text-xs text-subtle">{t('plans.trigger.manualHint')}</span>
          ) : draft.mode === 'interval' ? (
            <Field label={t('plans.field.interval')} hint={t('plans.field.intervalHint')}>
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
              label={t('plans.field.cron')}
              value={draft.cron}
              onChange={value => patch({ cron: value })}
            />
          )}

          {draft.mode !== 'manual' ? (
            <label className="switch">
              <input
                type="checkbox"
                checked={draft.enabled}
                onChange={event => patch({ enabled: event.target.checked })}
              />
              <span className="track" />
              {t('plans.trigger.enableLabel')}
            </label>
          ) : null}
        </div>

        <div className="flex flex-col gap-3 border-t border-border pt-4">
          <span className="text-[11px] font-semibold uppercase tracking-wide text-subtle">
            {t('plans.section.goal')}
          </span>
          <Field label={t('plans.field.goalDescription')} hint={t('plans.field.goalDescriptionHint')}>
            <input
              className="input"
              value={draft.goalDescription}
              placeholder={t('plans.field.goalDescriptionPlaceholder')}
              onChange={event => patch({ goalDescription: event.target.value })}
            />
          </Field>
          <Field
            label={t('plans.field.goalCriteria')}
            hint={t('plans.field.goalCriteriaHint')}
          >
            <textarea
              className="textarea mono"
              rows={3}
              spellCheck={false}
              value={draft.goalCriteriaText}
              placeholder={'http_req_duration: p(95)<300, p(99)<500\nhttp_req_failed: rate<0.01\nserver{metric=cpu}: max<4'}
              onChange={event => patch({ goalCriteriaText: event.target.value })}
            />
          </Field>
        </div>

        <div className="flex flex-col gap-2 border-t border-border pt-4">
          <div className="flex items-center justify-between">
            <span className="text-[11px] font-semibold uppercase tracking-wide text-subtle">
              {t('plans.section.stages')}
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
              <IconPlus size={13} stroke={1.9} /> {t('plans.stage.add')}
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
            {t('plans.stage.note')}
          </p>
        </div>
      </div>
    </Drawer>
  )
}
