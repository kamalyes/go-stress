import { useMemo, useRef, useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'
import { api, errorText, type RecordEntryView } from '@/lib/api'
import { useI18n } from '@/lib/i18n'
import { useConfirm } from '@/components/confirm'
import { EmptyState, Panel, PanelHead, SearchInput } from '@/components/ui'
import { EntryDialog } from './entry-dialog'
import { MethodTag } from './method-tag'

/** 最近录制：每 2 秒刷新，只展示最近 50 条 */
export function RecentPanel({
  recording,
  entries,
}: {
  recording: boolean
  entries: RecordEntryView[]
}) {
  const { t } = useI18n()
  const queryClient = useQueryClient()
  const confirm = useConfirm()
  const [filter, setFilter] = useState('')
  const [detailEntry, setDetailEntry] = useState<RecordEntryView | null>(null)

  // 记录上一轮见过的 seq，录制中新增的行加渐入高亮（首轮全量出现不算新）
  const seenRef = useRef<Set<number> | null>(null)
  const freshSeqs = useMemo(() => {
    if (seenRef.current === null) {
      seenRef.current = new Set(entries.map(entry => entry.seq))
      return new Set<number>()
    }
    const fresh = new Set<number>()
    for (const entry of entries) {
      if (!seenRef.current.has(entry.seq)) fresh.add(entry.seq)
    }
    seenRef.current = new Set(entries.map(entry => entry.seq))
    return fresh
  }, [entries])

  const removeMutation = useMutation({
    mutationFn: (seq: number) => api.deleteRecordEntry(seq),
    onSuccess: data => {
      toast.success(t('task.record.toast.deleted'))
      queryClient.setQueryData(['record-status'], data)
      queryClient.removeQueries({ queryKey: ['record-entry'] })
    },
    onError: error => toast.error(t('task.record.toast.deleteFailed', { error: errorText(error) })),
  })

  const onRemove = (entry: RecordEntryView) => {
    void confirm({
      title: t('task.record.confirm.delete.title'),
      message: t('task.record.confirm.delete.message', { method: entry.method, url: entry.url }),
      confirmText: t('task.record.confirm.delete.confirm'),
      danger: true,
    }).then(ok => {
      if (ok) removeMutation.mutate(entry.seq)
    })
  }

  const keyword = filter.trim().toLowerCase()
  const visible = keyword
    ? entries.filter(entry => entry.url.toLowerCase().includes(keyword))
    : entries

  return (
    <Panel>
      <PanelHead
        title={t('task.record.recent.title')}
        subtitle={
          recording
            ? t('task.record.recent.subtitleRecording', { count: entries.length })
            : t('task.record.recent.subtitleIdle')
        }
        actions={
          <SearchInput
            value={filter}
            onChange={setFilter}
            placeholder={t('task.record.recent.searchPlaceholder')}
          />
        }
      />
      {visible.length === 0 ? (
        <EmptyState
          title={
            entries.length === 0
              ? recording
                ? t('task.record.recent.empty.noRequests')
                : t('task.record.recent.empty.notStarted')
              : t('task.record.recent.empty.noMatch')
          }
          hint={
            entries.length === 0
              ? recording
                ? t('task.record.recent.empty.noRequestsHint')
                : t('task.record.recent.empty.notStartedHint')
              : t('task.record.recent.empty.noMatchHint')
          }
        />
      ) : (
        <div className="overflow-x-auto">
          <table className="gs-table">
            <thead>
              <tr>
                <th>{t('task.record.col.time')}</th>
                <th>{t('task.record.col.method')}</th>
                <th>URL</th>
                <th>{t('task.record.col.status')}</th>
                <th className="cell-actions">{t('task.record.col.actions')}</th>
              </tr>
            </thead>
            <tbody>
              {visible.map(entry => (
                <tr
                  key={entry.seq}
                  className={freshSeqs.has(entry.seq) ? 'is-new' : undefined}
                >
                  <td className="whitespace-nowrap text-xs text-subtle">
                    {new Date(entry.time).toLocaleTimeString()}
                  </td>
                  <td>
                    <MethodTag method={entry.method} />
                  </td>
                  <td className="mono max-w-[520px] truncate text-xs" title={entry.url}>
                    {entry.url}
                  </td>
                  <td className={entry.status >= 400 ? 'text-[var(--danger)]' : undefined}>
                    {entry.status}
                  </td>
                  <td className="cell-actions">
                    <div className="cell-actions-inner">
                      <button type="button" className="btn" onClick={() => setDetailEntry(entry)}>
                        {t('task.record.action.detail')}
                      </button>
                      <button
                        type="button"
                        className="btn text-[var(--danger)]"
                        title={t('task.record.action.deleteOne')}
                        disabled={removeMutation.isPending}
                        onClick={() => onRemove(entry)}
                      >
                        {t('task.record.action.delete')}
                      </button>
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      {detailEntry ? (
        <EntryDialog entry={detailEntry} onClose={() => setDetailEntry(null)} />
      ) : null}
    </Panel>
  )
}
