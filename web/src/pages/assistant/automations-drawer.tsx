import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  IconBolt,
  IconClock,
  IconPencil,
  IconPlus,
  IconRefresh,
  IconTrash,
  IconX,
} from '@tabler/icons-react'
import clsx from 'clsx'
import { toast } from 'sonner'
import { Drawer } from '@/components/drawer'
import { useConfirm } from '@/components/confirm'
import { Field } from '@/components/ui'
import { api, errorText, type AssistantAutomation } from '@/lib/api'
import { formatDateTime, formatTimeAgo } from '@/lib/format'
import { useI18n } from '@/lib/i18n'
import { badgeClass } from '@/lib/labels'

interface DraftState {
  id: string
  name: string
  prompt: string
  freq: 'daily' | 'interval'
  time: string
  intervalMinutes: string
  notifyKind: '' | 'dingtalk' | 'wecom'
  notifyUrl: string
  enabled: boolean
}

const EMPTY_DRAFT: DraftState = {
  id: '',
  name: '',
  prompt: '',
  freq: 'daily',
  time: '09:00',
  intervalMinutes: '60',
  notifyKind: '',
  notifyUrl: '',
  enabled: true,
}

function draftOf(item: AssistantAutomation): DraftState {
  return {
    id: item.id,
    name: item.name,
    prompt: item.prompt,
    freq: item.freq === 'interval' ? 'interval' : 'daily',
    time: item.time || '09:00',
    intervalMinutes: String(item.interval_minutes || 60),
    notifyKind: (item.notify_kind as DraftState['notifyKind']) || '',
    notifyUrl: item.notify_url || '',
    enabled: item.enabled,
  }
}

/**
 * 定时任务抽屉
 *
 * 任务是「到点把提示词派发给助手」：执行结果落进会话列表（任务中心），
 * 配置了钉钉/企业微信 webhook 时同步把结论推到 IM
 */
export function AssistantAutomationsDrawer({
  open,
  onClose,
  onOpenSession,
}: {
  open: boolean
  onClose: () => void
  onOpenSession?: (id: string) => void
}) {
  const { t } = useI18n()
  const queryClient = useQueryClient()
  const confirm = useConfirm()
  const [draft, setDraft] = useState<DraftState>(EMPTY_DRAFT)
  const [formVisible, setFormVisible] = useState(false)

  const listQuery = useQuery({
    queryKey: ['assistant-automations'],
    queryFn: api.assistantAutomations,
    enabled: open,
    // 抽屉打开时定时刷新：手动触发的任务跑完能自动看到结果
    refetchInterval: open ? 5000 : false,
  })
  const invalidate = () => void queryClient.invalidateQueries({ queryKey: ['assistant-automations'] })

  const saveMutation = useMutation({
    mutationFn: () =>
      api.saveAssistantAutomation({
        id: draft.id || undefined,
        name: draft.name.trim(),
        prompt: draft.prompt.trim(),
        freq: draft.freq,
        time: draft.freq === 'daily' ? draft.time : undefined,
        interval_minutes: draft.freq === 'interval' ? Number(draft.intervalMinutes) : undefined,
        enabled: draft.enabled,
        notify_kind: draft.notifyKind,
        notify_url: draft.notifyUrl.trim(),
      }),
    onSuccess: () => {
      setDraft(EMPTY_DRAFT)
      setFormVisible(false)
      toast.success(t('assistant.automation.toast.saved'))
      invalidate()
    },
    onError: error => toast.error(t('assistant.automation.toast.saveFailed', { error: errorText(error) })),
  })

  const actionMutation = useMutation({
    mutationFn: (input: { action: 'toggle' | 'run' | 'delete'; id: string }) =>
      api.assistantAutomationAction(input.action, input.id),
    onSuccess: (_result, variables) => {
      if (variables.action === 'run') toast.success(t('assistant.automation.toast.started'))
      invalidate()
    },
    onError: error => toast.error(t('assistant.automation.toast.actionFailed', { error: errorText(error) })),
  })

  const items = listQuery.data?.automations ?? []
  const startCreate = () => {
    setDraft(EMPTY_DRAFT)
    setFormVisible(true)
  }
  const startEdit = (item: AssistantAutomation) => {
    setDraft(draftOf(item))
    setFormVisible(true)
  }
  const removeItem = async (item: AssistantAutomation) => {
    const ok = await confirm({
      title: t('assistant.automation.confirm.delete.title'),
      message: t('assistant.automation.confirm.delete.message', { name: item.name }),
      confirmText: t('assistant.automation.confirm.delete.confirm'),
      danger: true,
    })
    if (ok) actionMutation.mutate({ action: 'delete', id: item.id })
  }

  return (
    <Drawer
      open={open}
      width={720}
      title={t('assistant.automation.title')}
      subtitle={t('assistant.automation.subtitle')}
      onClose={onClose}
      footer={
        <>
          <span className="text-xs text-muted-fg">
            {t('assistant.automation.footer.count', { count: items.length })}
          </span>
          <button
            type="button"
            className="btn btn-sm ml-auto"
            disabled={listQuery.isFetching}
            onClick={() => void listQuery.refetch()}
          >
            <IconRefresh size={13} stroke={1.8} />
            {listQuery.isFetching
              ? t('assistant.automation.action.refreshing')
              : t('assistant.automation.action.refresh')}
          </button>
        </>
      }
    >
      <div className="flex flex-col gap-4">
        <div className="flex items-center justify-between gap-2">
          <p className="text-xs leading-relaxed text-subtle">{t('assistant.automation.info')}</p>
          <button type="button" className="btn btn-sm btn-primary shrink-0" onClick={startCreate}>
            <IconPlus size={13} stroke={2} />
            {t('assistant.automation.action.new')}
          </button>
        </div>

        {formVisible ? (
          <section className="flex flex-col gap-3 rounded-lg border border-border bg-card p-3">
            <div className="flex items-center justify-between">
              <span className="text-[13px] font-medium">
                {draft.id
                  ? t('assistant.automation.form.editTitle')
                  : t('assistant.automation.form.createTitle')}
              </span>
              <button
                type="button"
                className="btn-remove"
                onClick={() => {
                  setFormVisible(false)
                  setDraft(EMPTY_DRAFT)
                }}
                aria-label={t('assistant.automation.action.cancel')}
              >
                <IconX size={14} stroke={1.8} />
              </button>
            </div>
            <Field label={t('assistant.automation.field.name.label')}>
              <input
                className="input"
                value={draft.name}
                maxLength={60}
                placeholder={t('assistant.automation.field.name.placeholder')}
                onChange={event => setDraft({ ...draft, name: event.target.value })}
              />
            </Field>
            <Field
              label={t('assistant.automation.field.prompt.label')}
              hint={t('assistant.automation.field.prompt.hint')}
            >
              <textarea
                className="textarea mono"
                rows={3}
                spellCheck={false}
                value={draft.prompt}
                placeholder={t('assistant.automation.field.prompt.placeholder')}
                onChange={event => setDraft({ ...draft, prompt: event.target.value })}
              />
            </Field>
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <Field label={t('assistant.automation.field.freq.label')}>
                <select
                  className="input"
                  value={draft.freq}
                  onChange={event =>
                    setDraft({ ...draft, freq: event.target.value as DraftState['freq'] })
                  }
                >
                  <option value="daily">{t('assistant.automation.field.freq.daily')}</option>
                  <option value="interval">{t('assistant.automation.field.freq.interval')}</option>
                </select>
              </Field>
              {draft.freq === 'daily' ? (
                <Field label={t('assistant.automation.field.time.label')}>
                  <input
                    type="time"
                    className="input mono"
                    value={draft.time}
                    onChange={event => setDraft({ ...draft, time: event.target.value })}
                  />
                </Field>
              ) : (
                <Field label={t('assistant.automation.field.interval.label')}>
                  <input
                    type="number"
                    className="input mono"
                    min={5}
                    max={10080}
                    value={draft.intervalMinutes}
                    onChange={event => setDraft({ ...draft, intervalMinutes: event.target.value })}
                  />
                </Field>
              )}
            </div>
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
              <Field label={t('assistant.automation.field.notify.label')}>
                <select
                  className="input"
                  value={draft.notifyKind}
                  onChange={event =>
                    setDraft({ ...draft, notifyKind: event.target.value as DraftState['notifyKind'] })
                  }
                >
                  <option value="">{t('assistant.automation.field.notify.none')}</option>
                  <option value="dingtalk">{t('assistant.automation.field.notify.dingtalk')}</option>
                  <option value="wecom">{t('assistant.automation.field.notify.wecom')}</option>
                </select>
              </Field>
              <div className="sm:col-span-2">
                <Field
                  label={t('assistant.automation.field.notifyUrl.label')}
                  hint={t('assistant.automation.field.notifyUrl.hint')}
                >
                  <input
                    className="input mono"
                    value={draft.notifyUrl}
                    placeholder={t('assistant.automation.field.notifyUrl.placeholder')}
                    onChange={event => setDraft({ ...draft, notifyUrl: event.target.value })}
                  />
                </Field>
              </div>
            </div>
            <div className="flex flex-wrap items-center gap-2">
              <label className="flex items-center gap-1.5 text-xs text-muted-fg">
                <input
                  type="checkbox"
                  checked={draft.enabled}
                  onChange={event => setDraft({ ...draft, enabled: event.target.checked })}
                />
                {t('assistant.automation.field.enabled.label')}
              </label>
              <button
                type="button"
                className="btn btn-sm ml-auto"
                onClick={() => {
                  setFormVisible(false)
                  setDraft(EMPTY_DRAFT)
                }}
              >
                {t('assistant.automation.action.cancel')}
              </button>
              <button
                type="button"
                className="btn btn-sm btn-primary"
                disabled={saveMutation.isPending || !draft.prompt.trim()}
                onClick={() => saveMutation.mutate()}
              >
                {saveMutation.isPending
                  ? t('assistant.automation.action.saving')
                  : t('assistant.automation.action.save')}
              </button>
            </div>
          </section>
        ) : null}

        {listQuery.isPending ? (
          <p className="text-sm text-subtle">{t('assistant.automation.loading')}</p>
        ) : listQuery.isError ? (
          <p className="text-sm text-[var(--danger)]">
            {t('assistant.automation.loadFailed', { error: errorText(listQuery.error) })}
          </p>
        ) : items.length === 0 ? (
          <p className="py-6 text-center text-sm text-subtle">{t('assistant.automation.empty')}</p>
        ) : (
          <ul className="flex flex-col gap-2">
            {items.map(item => (
              <AutomationRow
                key={item.id}
                item={item}
                busy={actionMutation.isPending && actionMutation.variables?.id === item.id}
                onRun={() => actionMutation.mutate({ action: 'run', id: item.id })}
                onToggle={() => actionMutation.mutate({ action: 'toggle', id: item.id })}
                onEdit={() => startEdit(item)}
                onDelete={() => void removeItem(item)}
                onOpenSession={onOpenSession}
              />
            ))}
          </ul>
        )}
      </div>
    </Drawer>
  )
}

function AutomationRow({
  item,
  busy,
  onRun,
  onToggle,
  onEdit,
  onDelete,
  onOpenSession,
}: {
  item: AssistantAutomation
  busy: boolean
  onRun: () => void
  onToggle: () => void
  onEdit: () => void
  onDelete: () => void
  onOpenSession?: (id: string) => void
}) {
  const { t } = useI18n()
  const schedule =
    item.freq === 'interval'
      ? t('assistant.automation.schedule.interval', { minutes: item.interval_minutes ?? 0 })
      : t('assistant.automation.schedule.daily', { time: item.time || '09:00' })
  const last = item.last_run
  return (
    <li className="rounded-lg border border-border bg-card px-3 py-2">
      <div className="flex items-start gap-2">
        <div className="min-w-0 flex-1">
          <div className="flex flex-wrap items-center gap-2">
            <span className="truncate text-[13px] font-medium">{item.name}</span>
            <span className={clsx(badgeClass(item.enabled ? 'good' : 'muted'), 'shrink-0')}>
              <span className="dot" />
              {item.enabled
                ? t('assistant.automation.state.enabled')
                : t('assistant.automation.state.disabled')}
            </span>
          </div>
          <p className="mt-1 line-clamp-2 break-words text-xs leading-relaxed text-muted-fg">
            {item.prompt}
          </p>
        </div>
        <div className="flex shrink-0 items-center gap-1">
          <button
            type="button"
            className="btn-remove"
            title={t('assistant.automation.action.run')}
            disabled={busy}
            onClick={onRun}
          >
            <IconBolt size={14} stroke={1.8} />
          </button>
          <button
            type="button"
            className="btn-remove"
            title={
              item.enabled
                ? t('assistant.automation.action.disable')
                : t('assistant.automation.action.enable')
            }
            disabled={busy}
            onClick={onToggle}
          >
            <IconClock size={14} stroke={1.8} />
          </button>
          <button
            type="button"
            className="btn-remove"
            title={t('assistant.automation.action.edit')}
            onClick={onEdit}
          >
            <IconPencil size={14} stroke={1.8} />
          </button>
          <button
            type="button"
            className="btn-remove"
            title={t('assistant.automation.confirm.delete.title')}
            disabled={busy}
            onClick={onDelete}
          >
            <IconTrash size={14} stroke={1.8} />
          </button>
        </div>
      </div>
      <div className="mt-1.5 flex flex-wrap items-center gap-x-3 gap-y-1 font-mono text-[11px] text-subtle">
        <span>{schedule}</span>
        <span>
          {item.enabled
            ? t('assistant.automation.nextRun', { time: formatDateTime(item.next_run_at) })
            : t('assistant.automation.state.paused')}
        </span>
        {item.notify_url ? <span>{t('assistant.automation.row.notify')}</span> : null}
      </div>
      {last ? (
        <div className="mt-1 flex flex-wrap items-center gap-x-2 gap-y-1 text-[11px] text-subtle">
          <span
            className={clsx(
              badgeClass(last.status === 'ok' ? 'good' : 'bad'),
              'shrink-0',
            )}
          >
            <span className="dot" />
            {last.status === 'ok'
              ? t('assistant.automation.lastRun.ok')
              : t('assistant.automation.lastRun.error')}
          </span>
          <span title={formatDateTime(last.at)}>
            {t('assistant.automation.lastRun.at', { time: formatTimeAgo(last.at) })}
          </span>
          {last.error ? (
            <span className="break-all text-[var(--danger)]">{last.error}</span>
          ) : last.summary ? (
            <span className="min-w-0 flex-1 truncate" title={last.summary}>
              {last.summary}
            </span>
          ) : null}
          {last.session_id && onOpenSession ? (
            <button
              type="button"
              className="link shrink-0"
              onClick={() => {
                onOpenSession(last.session_id ?? '')
              }}
            >
              {t('assistant.automation.action.openSession')}
            </button>
          ) : null}
        </div>
      ) : (
        <p className="mt-1 font-mono text-[11px] text-subtle">
          {t('assistant.automation.lastRun.never')}
        </p>
      )}
    </li>
  )
}
