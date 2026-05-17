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

export function CaseHistory({ caseId }: { caseId: string }) {
  const queryClient = useQueryClient()
  const confirm = useConfirm()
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
      toast.success(`已回滚到 v${seq}`, { description: '回滚本身也是一次新提交，历史保持完整' })
      void queryClient.invalidateQueries({ queryKey: ['case-revisions', caseId] })
      void queryClient.invalidateQueries({ queryKey: ['case', caseId] })
      void queryClient.invalidateQueries({ queryKey: ['cases'] })
      void queryClient.invalidateQueries({ queryKey: ['case-preview', caseId] })
      setDiffSpan(null)
    },
    onError: error => toast.error('回滚失败', { description: errorText(error) }),
  })

  if (revisionsQuery.isPending) return <TableSkeleton rows={4} />
  if (revisionsQuery.isError) {
    return (
      <EmptyState
        icon="!"
        title="加载历史失败"
        hint={errorText(revisionsQuery.error)}
        action={
          <button type="button" className="btn btn-sm" onClick={() => void revisionsQuery.refetch()}>
            重试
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
        title="还没有版本记录"
        hint="这份用例创建于版本功能上线前；下一次提交后，历史会从这里开始累积"
      />
    )
  }

  return (
    <div className="flex flex-col gap-3">
      <p className="text-xs text-subtle">
        共 {revisions.length} 个版本 · 每次提交都会保存完整快照，可随时查看变更或回滚
      </p>

      <div className="overflow-x-auto">
        <table className="gs-table">
          <thead>
            <tr>
              <th>版本</th>
              <th>提交说明</th>
              <th>时间</th>
              <th className="cell-num">大小</th>
              <th className="cell-actions">操作</th>
            </tr>
          </thead>
          <tbody>
            {revisions.map(revision => (
              <tr key={revision.seq}>
                <td>
                  <span className="badge badge-muted">v{revision.seq}</span>
                  {revision.revert_of ? (
                    <span className="badge badge-warn ml-1">回滚自 v{revision.revert_of}</span>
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
                      查看变更
                    </button>
                    <button
                      type="button"
                      className="btn btn-xs btn-ghost"
                      disabled={revert.isPending}
                      onClick={async () => {
                        const ok = await confirm({
                          title: '回滚版本',
                          message: `把用例内容回滚到 v${revision.seq}？回滚会生成一个新的 v${revisions[0].seq + 1}，历史不会被覆盖`,
                          confirmText: '回滚',
                        })
                        if (ok) revert.mutate(revision.seq)
                      }}
                    >
                      <IconRotateClockwise size={13} stroke={1.8} /> 回滚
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
              对比 v{diffSpan.from} → v{diffSpan.to}
            </span>
            <button type="button" className="btn btn-xs btn-ghost ml-auto" onClick={() => setDiffSpan(null)}>
              收起
            </button>
          </div>
          {diffQuery.isPending ? (
            <div className="text-xs text-muted-fg">生成 diff…</div>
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
