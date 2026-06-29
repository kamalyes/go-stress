import { useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  IconCheck,
  IconChevronDown,
  IconChevronRight,
  IconPlayerPlay,
  IconShieldCheck,
  IconSparkles,
  IconTrash,
} from '@tabler/icons-react'
import clsx from 'clsx'
import { toast } from 'sonner'
import { Drawer } from '@/components/drawer'
import { useConfirm } from '@/components/confirm'
import { SearchInput, Segmented } from '@/components/ui'
import {
  api,
  errorText,
  type AssistantCheckpoint,
  type AssistantRunbook,
} from '@/lib/api'
import { formatDateTime, formatTimeAgo } from '@/lib/format'
import { useI18n } from '@/lib/i18n'
import { badgeClass, type BadgeTone } from '@/lib/labels'

type WorkspaceTab = 'runbooks' | 'checkpoints' | 'gates'

const RUNBOOK_STATUS: Record<string, { labelKey: string; tone: BadgeTone }> = {
  builtin: { labelKey: 'assistant.workspace.runbook.builtinBadge', tone: 'info' },
  draft: { labelKey: 'assistant.workspace.runbook.draftBadge', tone: 'warn' },
  custom: { labelKey: 'assistant.workspace.runbook.customBadge', tone: 'good' },
}

const CHECKPOINT_STATUS: Record<string, { labelKey: string; tone: BadgeTone }> = {
  open: { labelKey: 'assistant.workspace.checkpoint.status.open', tone: 'info' },
  paused: { labelKey: 'assistant.workspace.checkpoint.status.paused', tone: 'warn' },
  blocked: { labelKey: 'assistant.workspace.checkpoint.status.blocked', tone: 'bad' },
  done: { labelKey: 'assistant.workspace.checkpoint.status.done', tone: 'good' },
}

const STEP_TONE: Record<string, BadgeTone> = {
  todo: 'muted',
  doing: 'info',
  done: 'good',
  blocked: 'bad',
}

/**
 * 压测工作台抽屉
 *
 * 把压测 Runbook、任务检查点与内置门禁放在同一处：
 * Runbook 支持从经验自动生成草稿并确认；检查点展示跨会话续接的当前进度
 */
export function AssistantStressWorkspaceDrawer({ open, onClose }: { open: boolean; onClose: () => void }) {
  const { t } = useI18n()
  const queryClient = useQueryClient()
  const confirm = useConfirm()

  const [tab, setTab] = useState<WorkspaceTab>('runbooks')
  const [keyword, setKeyword] = useState('')

  const runbooksQuery = useQuery({
    queryKey: ['assistant-runbooks'],
    queryFn: api.listAssistantRunbooks,
    enabled: open,
  })
  const checkpointsQuery = useQuery({
    queryKey: ['assistant-checkpoints'],
    queryFn: api.listAssistantCheckpoints,
    enabled: open && tab === 'checkpoints',
  })
  const gatesQuery = useQuery({
    queryKey: ['assistant-gates'],
    queryFn: api.listAssistantGates,
    enabled: open && tab === 'gates',
  })

  const generateMutation = useMutation({
    mutationFn: () => api.generateAssistantRunbookDrafts(),
    onSuccess: data => {
      toast.success(t('assistant.workspace.runbook.generated', { count: data.count }))
      void queryClient.invalidateQueries({ queryKey: ['assistant-runbooks'] })
    },
    onError: error =>
      toast.error(t('assistant.workspace.runbook.generateFailed', { error: errorText(error) })),
  })
  const approveMutation = useMutation({
    mutationFn: (id: string) => api.approveAssistantRunbook(id),
    onSuccess: () => {
      toast.success(t('assistant.workspace.runbook.approved'))
      void queryClient.invalidateQueries({ queryKey: ['assistant-runbooks'] })
    },
    onError: error =>
      toast.error(t('assistant.workspace.runbook.generateFailed', { error: errorText(error) })),
  })
  const deleteRunbookMutation = useMutation({
    mutationFn: (id: string) => api.deleteAssistantRunbook(id),
    onSuccess: () => {
      toast.success(t('assistant.workspace.runbook.deleted'))
      void queryClient.invalidateQueries({ queryKey: ['assistant-runbooks'] })
    },
    onError: error =>
      toast.error(t('assistant.workspace.runbook.deleteFailed', { error: errorText(error) })),
  })
  const closeCheckpointMutation = useMutation({
    mutationFn: (id: string) => api.closeAssistantCheckpoint(id),
    onSuccess: () => {
      toast.success(t('assistant.workspace.checkpoint.closed'))
      void queryClient.invalidateQueries({ queryKey: ['assistant-checkpoints'] })
    },
    onError: error =>
      toast.error(t('assistant.workspace.checkpoint.closeFailed', { error: errorText(error) })),
  })
  const deleteCheckpointMutation = useMutation({
    mutationFn: (id: string) => api.deleteAssistantCheckpoint(id),
    onSuccess: () => {
      toast.success(t('assistant.workspace.checkpoint.deleted'))
      void queryClient.invalidateQueries({ queryKey: ['assistant-checkpoints'] })
    },
    onError: error =>
      toast.error(t('assistant.workspace.checkpoint.deleteFailed', { error: errorText(error) })),
  })

  const runbooks = runbooksQuery.data?.runbooks ?? []
  const filteredRunbooks = useMemo(() => {
    const query = keyword.trim().toLowerCase()
    if (!query) return runbooks
    return runbooks.filter(item =>
      [item.title, item.scenario ?? '', item.goal ?? '', item.category ?? '', ...(item.keywords ?? [])]
        .join(' ')
        .toLowerCase()
        .includes(query),
    )
  }, [runbooks, keyword])
  const cards = checkpointsQuery.data?.cards ?? []
  const gates = gatesQuery.data?.gates ?? []

  const confirmDeleteRunbook = async (item: AssistantRunbook) => {
    const ok = await confirm({
      title: t('assistant.workspace.confirmDeleteTitle'),
      message: t('assistant.workspace.confirmDeleteMessage', { title: item.title }),
      confirmText: t('assistant.workspace.action.delete'),
      danger: true,
    })
    if (ok) deleteRunbookMutation.mutate(item.id)
  }

  const confirmDeleteCheckpoint = async (card: AssistantCheckpoint) => {
    const ok = await confirm({
      title: t('assistant.workspace.confirmDeleteTitle'),
      message: t('assistant.workspace.confirmDeleteMessage', { title: card.title }),
      confirmText: t('assistant.workspace.action.delete'),
      danger: true,
    })
    if (ok) deleteCheckpointMutation.mutate(card.id)
  }

  const refreshing =
    (tab === 'runbooks' && runbooksQuery.isFetching) ||
    (tab === 'checkpoints' && checkpointsQuery.isFetching) ||
    (tab === 'gates' && gatesQuery.isFetching)

  const refresh = () => {
    if (tab === 'runbooks') void runbooksQuery.refetch()
    else if (tab === 'checkpoints') void checkpointsQuery.refetch()
    else void gatesQuery.refetch()
  }

  const tabOptions = [
    { value: 'runbooks' as const, label: t('assistant.workspace.tab.runbooks') },
    { value: 'checkpoints' as const, label: t('assistant.workspace.tab.checkpoints') },
    { value: 'gates' as const, label: t('assistant.workspace.tab.gates') },
  ]

  return (
    <Drawer
      open={open}
      width={860}
      title={t('assistant.workspace.title')}
      subtitle={t('assistant.workspace.subtitle')}
      onClose={onClose}
      footer={
        <>
          <Segmented options={tabOptions} value={tab} onChange={setTab} />
          <button
            type="button"
            className="btn btn-sm ml-auto"
            disabled={refreshing}
            onClick={refresh}
          >
            {refreshing
              ? t('assistant.workspace.action.refreshing')
              : t('assistant.workspace.action.refresh')}
          </button>
        </>
      }
    >
      <div className="flex flex-col gap-3">
        {tab === 'runbooks' ? (
          <>
            <div className="flex flex-wrap items-center gap-2">
              <SearchInput
                value={keyword}
                onChange={setKeyword}
                placeholder={t('assistant.workspace.runbook.searchPlaceholder')}
              />
              <button
                type="button"
                className="btn btn-sm btn-primary ml-auto"
                disabled={generateMutation.isPending}
                onClick={() => generateMutation.mutate()}
              >
                <IconSparkles size={14} stroke={1.9} />
                {generateMutation.isPending
                  ? t('assistant.workspace.runbook.generating')
                  : t('assistant.workspace.runbook.generate')}
              </button>
            </div>
            <p className="text-xs text-subtle">{t('assistant.workspace.runbook.generateHint')}</p>

            {runbooksQuery.isPending ? (
              <p className="text-sm text-subtle">{t('assistant.workspace.loading')}</p>
            ) : runbooksQuery.isError ? (
              <p className="text-sm text-[var(--danger)]">
                {t('assistant.workspace.loadFailed', { error: errorText(runbooksQuery.error) })}
              </p>
            ) : filteredRunbooks.length === 0 ? (
              <p className="py-6 text-center text-sm text-subtle">
                {t('assistant.workspace.runbook.empty')}
              </p>
            ) : (
              <ul className="flex flex-col gap-2">
                {filteredRunbooks.map(item => (
                  <RunbookCard
                    key={item.id}
                    runbook={item}
                    approving={approveMutation.isPending && approveMutation.variables === item.id}
                    deleting={deleteRunbookMutation.isPending && deleteRunbookMutation.variables === item.id}
                    onApprove={() => approveMutation.mutate(item.id)}
                    onDelete={() => void confirmDeleteRunbook(item)}
                  />
                ))}
              </ul>
            )}
          </>
        ) : null}

        {tab === 'checkpoints' ? (
          checkpointsQuery.isPending ? (
            <p className="text-sm text-subtle">{t('assistant.workspace.loading')}</p>
          ) : checkpointsQuery.isError ? (
            <p className="text-sm text-[var(--danger)]">
              {t('assistant.workspace.loadFailed', { error: errorText(checkpointsQuery.error) })}
            </p>
          ) : cards.length === 0 ? (
            <div className="rounded-lg border border-dashed border-border px-4 py-8 text-center text-sm text-subtle">
              <p>{t('assistant.workspace.checkpoint.empty')}</p>
              <p className="mt-1 text-xs">{t('assistant.workspace.checkpoint.emptyHint')}</p>
            </div>
          ) : (
            <ul className="flex flex-col gap-2">
              {cards.map(card => (
                <CheckpointCard
                  key={card.id}
                  card={card}
                  closing={closeCheckpointMutation.isPending && closeCheckpointMutation.variables === card.id}
                  deleting={
                    deleteCheckpointMutation.isPending && deleteCheckpointMutation.variables === card.id
                  }
                  onClose={() => closeCheckpointMutation.mutate(card.id)}
                  onDelete={() => void confirmDeleteCheckpoint(card)}
                />
              ))}
            </ul>
          )
        ) : null}

        {tab === 'gates' ? (
          <>
            <p className="rounded-lg border border-border bg-muted px-3 py-2 text-xs text-subtle">
              {t('assistant.workspace.gate.builtinHint')}
            </p>
            {gatesQuery.isPending ? (
              <p className="text-sm text-subtle">{t('assistant.workspace.loading')}</p>
            ) : gatesQuery.isError ? (
              <p className="text-sm text-[var(--danger)]">
                {t('assistant.workspace.loadFailed', { error: errorText(gatesQuery.error) })}
              </p>
            ) : (
              <ul className="flex flex-col gap-2">
                {gates.map(gate => (
                  <li key={gate.id} className="rounded-lg border border-border bg-card px-3 py-2">
                    <div className="flex items-center gap-2">
                      <IconShieldCheck size={14} stroke={1.9} className="shrink-0 text-subtle" />
                      <span className="text-[13px] font-medium text-foreground">{gate.title}</span>
                      <span className="mono ml-auto text-[11px] text-subtle">{gate.id}</span>
                    </div>
                    <p className="mt-1 text-[13px] leading-relaxed text-muted-fg">{gate.rule}</p>
                    <div className="mt-1.5 flex flex-col gap-0.5 text-[11px] text-subtle">
                      <span>
                        {t('assistant.workspace.gate.trigger')}
                        {gate.trigger}
                      </span>
                      <span>
                        {t('assistant.workspace.gate.evidence')}
                        {gate.evidence}
                      </span>
                    </div>
                  </li>
                ))}
              </ul>
            )}
          </>
        ) : null}
      </div>
    </Drawer>
  )
}

function RunbookCard({
  runbook,
  approving,
  deleting,
  onApprove,
  onDelete,
}: {
  runbook: AssistantRunbook
  approving: boolean
  deleting: boolean
  onApprove: () => void
  onDelete: () => void
}) {
  const { t } = useI18n()
  const [expanded, setExpanded] = useState(false)
  const statusMeta = RUNBOOK_STATUS[runbook.status] ?? RUNBOOK_STATUS.custom
  const isBuiltin = runbook.status === 'builtin'
  const isDraft = runbook.status === 'draft'

  return (
    <li className="rounded-lg border border-border bg-card px-3 py-2">
      <div className="flex flex-wrap items-center gap-2">
        <button
          type="button"
          className="flex min-w-0 flex-1 items-center gap-1.5 text-left"
          onClick={() => setExpanded(value => !value)}
        >
          {expanded ? (
            <IconChevronDown size={14} stroke={1.9} className="shrink-0 text-subtle" />
          ) : (
            <IconChevronRight size={14} stroke={1.9} className="shrink-0 text-subtle" />
          )}
          <span className="truncate text-[13px] font-medium text-foreground">{runbook.title}</span>
        </button>
        <span className={clsx(badgeClass(statusMeta.tone), 'shrink-0')}>
          <span className="dot" />
          {t(statusMeta.labelKey)}
        </span>
        {runbook.category ? (
          <span className="mono shrink-0 text-[11px] text-subtle">{runbook.category}</span>
        ) : null}
      </div>
      {runbook.scenario ? (
        <p className="mt-1 text-[12px] leading-relaxed text-muted-fg">{runbook.scenario}</p>
      ) : null}
      <div className="mt-1.5 flex flex-wrap items-center gap-1.5 font-mono text-[11px] text-subtle">
        <span>{t('assistant.workspace.runbook.stepCount', { count: runbook.steps.length })}</span>
        {(runbook.params ?? []).map(param => (
          <span key={param.name} className="rounded border border-border bg-muted px-1.5 py-0.5">
            {param.name}
            {param.required ? '*' : ''}
          </span>
        ))}
        {runbook.source ? <span>{runbook.source}</span> : null}
      </div>

      {expanded ? (
        <div className="mt-2 flex flex-col gap-2 border-t border-border pt-2">
          {runbook.goal ? <p className="text-[12px] text-muted-fg">{runbook.goal}</p> : null}
          {(runbook.preconditions ?? []).length ? (
            <div>
              <span className="text-[11px] font-medium text-subtle">
                {t('assistant.workspace.runbook.preconditions')}
              </span>
              <ul className="mt-1 flex flex-col gap-0.5 text-[12px] text-muted-fg">
                {(runbook.preconditions ?? []).map((item, index) => (
                  <li key={index}>· {item}</li>
                ))}
              </ul>
            </div>
          ) : null}
          <div>
            <span className="text-[11px] font-medium text-subtle">
              {t('assistant.workspace.runbook.steps')}
            </span>
            <ol className="mt-1 flex flex-col gap-1.5">
              {runbook.steps.map(step => (
                <li key={step.index} className="rounded-md bg-muted px-2 py-1.5 text-[12px] leading-relaxed">
                  <div className="flex flex-wrap items-center gap-1.5">
                    <span className="mono text-subtle">{step.index}.</span>
                    <span className="font-medium text-foreground">{step.title}</span>
                    {step.approval ? (
                      <span className={clsx(badgeClass('warn'), 'shrink-0')}>
                        {t('assistant.workspace.runbook.stepApproval')}
                      </span>
                    ) : null}
                    {step.optional ? (
                      <span className="text-[11px] text-subtle">
                        {t('assistant.workspace.runbook.stepOptional')}
                      </span>
                    ) : null}
                  </div>
                  <p className="mt-0.5 text-muted-fg">{step.goal}</p>
                  {step.tools?.length ? (
                    <p className="mono mt-0.5 break-all text-[11px] text-subtle">
                      {step.tools.join(' / ')}
                      {step.params ? ` · ${step.params}` : ''}
                    </p>
                  ) : null}
                  {step.verify || step.evidence ? (
                    <p className="mt-0.5 text-[11px] text-subtle">
                      {step.verify ? `${t('assistant.workspace.runbook.stepVerify')}${step.verify}` : ''}
                      {step.evidence
                        ? ` ${t('assistant.workspace.runbook.stepEvidence')}${step.evidence}`
                        : ''}
                    </p>
                  ) : null}
                </li>
              ))}
            </ol>
          </div>
          {(runbook.guardrails ?? []).length ? (
            <div>
              <span className="text-[11px] font-medium text-subtle">
                {t('assistant.workspace.runbook.guardrails')}
              </span>
              <ul className="mt-1 flex flex-col gap-0.5 text-[12px] text-muted-fg">
                {(runbook.guardrails ?? []).map((item, index) => (
                  <li key={index}>· {item}</li>
                ))}
              </ul>
            </div>
          ) : null}
          {(runbook.done_criteria ?? []).length ? (
            <div>
              <span className="text-[11px] font-medium text-subtle">
                {t('assistant.workspace.runbook.doneCriteria')}
              </span>
              <ul className="mt-1 flex flex-col gap-0.5 text-[12px] text-muted-fg">
                {(runbook.done_criteria ?? []).map((item, index) => (
                  <li key={index}>· {item}</li>
                ))}
              </ul>
            </div>
          ) : null}
        </div>
      ) : null}

      {!isBuiltin ? (
        <div className="mt-2 flex items-center gap-2">
          {isDraft ? (
            <button
              type="button"
              className="btn btn-sm btn-primary"
              disabled={approving || deleting}
              onClick={onApprove}
            >
              <IconCheck size={13} stroke={2} />
              {approving
                ? t('assistant.workspace.runbook.approving')
                : t('assistant.workspace.runbook.approve')}
            </button>
          ) : null}
          <button
            type="button"
            className="btn btn-sm ml-auto"
            disabled={approving || deleting}
            onClick={onDelete}
          >
            <IconTrash size={13} stroke={1.9} />
            {t('assistant.workspace.action.delete')}
          </button>
        </div>
      ) : null}
    </li>
  )
}

function CheckpointCard({
  card,
  closing,
  deleting,
  onClose,
  onDelete,
}: {
  card: AssistantCheckpoint
  closing: boolean
  deleting: boolean
  onClose: () => void
  onDelete: () => void
}) {
  const { t } = useI18n()
  const statusMeta = CHECKPOINT_STATUS[card.status] ?? CHECKPOINT_STATUS.open
  const done = card.status === 'done'

  return (
    <li className="rounded-lg border border-border bg-card px-3 py-2">
      <div className="flex flex-wrap items-center gap-2">
        <span className="min-w-0 flex-1 truncate text-[13px] font-medium text-foreground">
          {card.title}
        </span>
        <span className={clsx(badgeClass(statusMeta.tone), 'shrink-0')}>
          <span className="dot" />
          {t(statusMeta.labelKey)}
        </span>
        <span className="mono shrink-0 text-[11px] text-subtle" title={formatDateTime(card.updated_at)}>
          {formatTimeAgo(card.updated_at)}
        </span>
      </div>
      {card.goal ? <p className="mt-1 text-[12px] leading-relaxed text-muted-fg">{card.goal}</p> : null}
      <div className="mt-1.5 flex flex-wrap items-center gap-1.5 font-mono text-[11px] text-subtle">
        {card.target ? (
          <span className="rounded border border-border bg-muted px-1.5 py-0.5">
            {t('assistant.workspace.checkpoint.target')} {card.target}
          </span>
        ) : null}
        {card.run_id ? (
          <span className="rounded border border-border bg-muted px-1.5 py-0.5">run {card.run_id}</span>
        ) : null}
        {card.task_id ? (
          <span className="rounded border border-border bg-muted px-1.5 py-0.5">task {card.task_id}</span>
        ) : null}
        {(card.criteria ?? []).map((item, index) => (
          <span key={index} className="rounded border border-border bg-muted px-1.5 py-0.5">
            {item}
          </span>
        ))}
      </div>
      {card.danger ? (
        <p className="mt-1.5 rounded-md border border-warning/40 bg-warning-soft px-2 py-1 text-[12px] text-warning">
          {card.danger}
        </p>
      ) : null}
      {(card.steps ?? []).length ? (
        <ol className="mt-2 flex flex-col gap-1">
          {(card.steps ?? []).map((step, index) => (
            <li key={index} className="flex flex-wrap items-baseline gap-1.5 text-[12px]">
              <span className={clsx(badgeClass(STEP_TONE[step.status] ?? 'muted'), 'shrink-0')}>
                {t(`assistant.workspace.checkpoint.step.${step.status || 'todo'}`)}
              </span>
              <span className="text-foreground">{step.title}</span>
              {step.evidence ? (
                <span className="mono text-[11px] text-subtle">· {step.evidence}</span>
              ) : null}
            </li>
          ))}
        </ol>
      ) : null}
      <div className="mt-2 flex flex-col gap-1 text-[12px] text-muted-fg">
        {(card.blockers ?? []).length ? (
          <p>
            <span className="text-subtle">{t('assistant.workspace.checkpoint.blockers')}</span>
            {(card.blockers ?? []).join('；')}
          </p>
        ) : null}
        {(card.next ?? []).length ? (
          <p>
            <span className="text-subtle">{t('assistant.workspace.checkpoint.next')}</span>
            {(card.next ?? []).join('；')}
          </p>
        ) : null}
        {(card.evidence ?? []).length ? (
          <p>
            <span className="text-subtle">{t('assistant.workspace.checkpoint.evidence')}</span>
            {(card.evidence ?? []).join('；')}
          </p>
        ) : null}
      </div>
      <div className="mt-2 flex items-center gap-2">
        {!done ? (
          <button type="button" className="btn btn-sm" disabled={closing || deleting} onClick={onClose}>
            <IconPlayerPlay size={13} stroke={1.9} />
            {t('assistant.workspace.checkpoint.close')}
          </button>
        ) : null}
        <button
          type="button"
          className="btn btn-sm ml-auto"
          disabled={closing || deleting}
          onClick={onDelete}
        >
          <IconTrash size={13} stroke={1.9} />
          {t('assistant.workspace.action.delete')}
        </button>
      </div>
    </li>
  )
}
