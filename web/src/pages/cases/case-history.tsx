/**
 * 用例版本历史：提交记录、diff 查看与回滚
 *
 * 交互对齐 Git：每次提交是一个快照，可以看「这次改了什么」，
 * 也可以把某个旧版本重新提交成新版本（而不是抹掉中间历史）
 */
import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { IconGitCommit, IconRotateClockwise } from '@tabler/icons-react'
import { toast } from 'sonner'
import { useConfirm } from '@/components/confirm'
import { EmptyState, TableSkeleton } from '@/components/ui'
import { DiffView } from '@/components/diff-view'
import { api, errorText } from '@/lib/api'
import { formatBytes, formatDateTime } from '@/lib/format'
import { useI18n } from '@/lib/i18n'

export function CaseHistory({ caseId }: { caseId: string }) {
  const queryClient = useQueryClient()
  const confirm = useConfirm()
  const { t } = useI18n()
  const [diffSpan, setDiffSpan] = useState<{ from: number; to: number } | null>(null)

  const revisionsQuery = useQuery({
    queryKey: ['case-revisions', caseId],
    queryFn: () => api.caseRevisions(caseId),
  })

  const diffQuery = useQuery({
    queryKey: ['case-diff', caseId, diffSpan?.from ?? 0, diffSpan?.to ?? 0],
    queryFn: () => api.caseDiff(caseId, diffSpan?.from ?? 0, diffSpan?.to ?? 0),
    enabled: Boolean(diffSpan),
  })

  const revert = useMutation({
    mutationFn: (seq: number) => api.revertCase(caseId, seq),
    onSuccess: (_, seq) => {
      toast.success(t('cases.history.revertedToast', { seq }), { description: t('cases.history.revertedDesc') })
      void queryClient.invalidateQueries({ queryKey: ['case-revisions', caseId] })
      void queryClient.invalidateQueries({ queryKey: ['case', caseId] })
      void queryClient.invalidateQueries({ queryKey: ['cases'] })
      void queryClient.invalidateQueries({ queryKey: ['case-preview', caseId] })
      setDiffSpan(null)
    },
    onError: error => toast.error(t('cases.history.revertFailed'), { description: errorText(error) }),
  })

  if (revisionsQuery.isPending) return <TableSkeleton rows={4} />
  if (revisionsQuery.isError) {
    return (
      <EmptyState
        icon="!"
        title={t('cases.history.loadFailed')}
        hint={errorText(revisionsQuery.error)}
        action={
          <button type="button" className="btn btn-sm" onClick={() => void revisionsQuery.refetch()}>
            {t('cases.common.retry')}
          </button>
        }
      />
    )
  }

  const revisions = [...(revisionsQuery.data?.revisions ?? [])].reverse()

  if (revisions.length === 0) {
    return (
      <EmptyState
        icon="◷"
        title={t('cases.history.emptyTitle')}
        hint={t('cases.history.emptyHint')}
      />
    )
  }

  return (
    <div className="flex flex-col gap-3">
      <p className="text-xs text-subtle">
        {t('cases.history.summary', { count: revisions.length })}
      </p>

      <div className="overflow-x-auto">
        <table className="gs-table">
          <thead>
            <tr>
              <th>{t('cases.history.col.version')}</th>
              <th>{t('cases.history.col.message')}</th>
              <th>{t('cases.history.col.time')}</th>
              <th className="cell-num">{t('cases.history.col.size')}</th>
              <th className="cell-actions">{t('cases.history.col.actions')}</th>
            </tr>
          </thead>
          <tbody>
            {revisions.map(revision => (
              <tr key={revision.seq}>
                <td>
                  <span className="badge badge-muted">v{revision.seq}</span>
                  {revision.revert_of ? (
                    <span className="badge badge-warn ml-1">{t('cases.history.revertedFrom', { seq: revision.revert_of })}</span>
                  ) : null}
                </td>
                <td className="max-w-[380px] truncate" title={revision.message}>
                  {revision.message}
                </td>
                <td className="text-muted-fg">{formatDateTime(revision.created_at)}</td>
                <td className="cell-num">{formatBytes(revision.size)}</td>
                <td className="cell-actions">
                  <div className="flex items-center justify-end gap-1">
                    <button
                      type="button"
                      className="btn btn-xs btn-ghost"
                      onClick={() => setDiffSpan({ from: Math.max(revision.seq - 1, 0), to: revision.seq })}
                    >
                      {t('cases.history.viewChanges')}
                    </button>
                    <button
                      type="button"
                      className="btn btn-xs btn-ghost"
                      disabled={revert.isPending}
                      onClick={async () => {
                        const ok = await confirm({
                          title: t('cases.history.revertConfirmTitle'),
                          message: t('cases.history.revertConfirmMsg', {
                            seq: revision.seq,
                            next: revisions[0].seq + 1,
                          }),
                          confirmText: t('cases.history.revert'),
                        })
                        if (ok) revert.mutate(revision.seq)
                      }}
                    >
                      <IconRotateClockwise size={13} stroke={1.8} /> {t('cases.history.revert')}
                    </button>
                  </div>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>

      {diffSpan ? (
        <div>
          <div className="mb-1.5 flex items-center gap-2 text-xs text-subtle">
            <IconGitCommit size={14} stroke={1.8} />
            <span>
              {t('cases.history.diffCompare', { from: diffSpan.from, to: diffSpan.to })}
            </span>
            <button type="button" className="btn btn-xs btn-ghost ml-auto" onClick={() => setDiffSpan(null)}>
              {t('cases.history.collapse')}
            </button>
          </div>
          {diffQuery.isPending ? (
            <div className="text-xs text-muted-fg">{t('cases.history.generatingDiff')}</div>
          ) : diffQuery.isError ? (
            <p className="text-xs text-danger">{errorText(diffQuery.error)}</p>
          ) : (
            <DiffView diff={diffQuery.data.diff} />
          )}
        </div>
      ) : null}
    </div>
  )
}
