/**
 * 用例库整库快照
 *
 * Master 在每次写用例（新建 / 提交 / 导入 / 删除 / 回滚）之前自动留一份快照，
 * 这里只负责查看与回滚：左侧快照列表，右侧与当前用例库的行级差异。
 */
import { useEffect, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { IconClock, IconRefresh } from '@tabler/icons-react'
import { toast } from 'sonner'
import { useConfirm } from '@/components/confirm'
import { DiffView } from '@/components/diff-view'
import { api, errorText } from '@/lib/api'
import { formatDateTime } from '@/lib/format'
import { Drawer } from '@/components/drawer'

export function CaseSnapshotDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  const queryClient = useQueryClient()
  const confirm = useConfirm()
  const [selected, setSelected] = useState<string | null>(null)

  const listQuery = useQuery({
    queryKey: ['case-snapshots'],
    queryFn: api.listCaseSnapshots,
    enabled: open,
  })

  // 默认选中最新一份，打开就能看到「当前相对上一次写操作改了什么」
  useEffect(() => {
    if (!open) return
    const first = listQuery.data?.snapshots?.[0]?.id ?? null
    if (!selected && first) setSelected(first)
  }, [open, listQuery.data, selected])

  const diffQuery = useQuery({
    queryKey: ['case-snapshot-diff', selected],
    queryFn: () => api.diffCaseSnapshot(selected ?? ''),
    enabled: open && Boolean(selected),
  })

  const restore = useMutation({
    mutationFn: (id: string) => api.restoreCaseSnapshot(id),
    onSuccess: () => {
      toast.success('用例库已回滚', { description: '回滚前的状态已自动存为快照' })
      void queryClient.invalidateQueries({ queryKey: ['cases'] })
      void queryClient.invalidateQueries({ queryKey: ['case-snapshots'] })
      void queryClient.invalidateQueries({ queryKey: ['case-snapshot-diff'] })
      onClose()
    },
    onError: error => toast.error('回滚失败', { description: errorText(error) }),
  })

  const snapshots = listQuery.data?.snapshots ?? []
  const changes = diffQuery.data?.changes ?? []
  const current = snapshots.find(item => item.id === selected)

  return (
    <Drawer
      open={open}
      width={960}
      title="用例库快照"
      subtitle="每次写用例前自动留存，最多保留 20 份"
      onClose={onClose}
      footer={
        <>
          <span className="mr-auto text-xs text-muted-fg">
            每次写用例前自动留存，最多保留 20 份
          </span>
          <button
            type="button"
            className="btn btn-sm"
            onClick={() => {
              void listQuery.refetch()
              if (selected) void diffQuery.refetch()
            }}
          >
            <IconRefresh size={14} stroke={1.8} /> 刷新
          </button>
          <button
            type="button"
            className="btn btn-sm btn-danger"
            disabled={!selected || restore.isPending}
            onClick={async () => {
              if (!current) return
              const ok = await confirm({
                title: '回滚用例库',
                message: `全部用例将恢复到 ${formatDateTime(current.created_at)} 的快照；之后新导入的用例会被移除。回滚前的状态会自动存为新快照。`,
                danger: true,
                confirmText: '回滚',
              })
              if (ok) restore.mutate(current.id)
            }}
          >
            {restore.isPending ? '回滚中…' : '回滚到该快照'}
          </button>
        </>
      }
    >
      <div className="flex h-[calc(100dvh-14rem)] min-h-[360px] gap-3">
        <div className="w-48 shrink-0 overflow-y-auto rounded-md border border-border">
          {listQuery.isPending ? (
            <p className="p-3 text-xs text-muted-fg">加载中…</p>
          ) : snapshots.length === 0 ? (
            <p className="p-3 text-xs text-muted-fg">
              还没有快照。下一次新建、提交或导入用例时会自动生成。
            </p>
          ) : (
            snapshots.map(item => (
              <button
                key={item.id}
                type="button"
                onClick={() => setSelected(item.id)}
                className={`flex w-full flex-col gap-0.5 border-b border-border px-3 py-2 text-left text-xs last:border-b-0 ${
                  selected === item.id ? 'bg-muted' : 'hover:bg-muted/60'
                }`}
              >
                <span className="flex items-center gap-1 text-[11px] text-muted-fg">
                  <IconClock size={12} stroke={1.8} />
                  {formatDateTime(item.created_at)}
                </span>
                <span className="truncate text-fg">{item.note || '自动快照'}</span>
                <span className="text-[11px] text-subtle">{item.files?.length ?? 0} 个文件</span>
              </button>
            ))
          )}
        </div>

        <div className="min-w-0 flex-1 overflow-auto rounded-md border border-border bg-muted/30 p-3">
          {!selected ? (
            <p className="text-xs text-muted-fg">选择左侧快照查看与当前用例库的差异</p>
          ) : diffQuery.isPending ? (
            <p className="text-xs text-muted-fg">对比中…</p>
          ) : diffQuery.isError ? (
            <p className="text-xs text-danger">{errorText(diffQuery.error)}</p>
          ) : changes.length === 0 ? (
            <p className="text-xs text-muted-fg">当前用例库与该快照一致</p>
          ) : (
            <div className="flex flex-col gap-3">
              {changes.map(change => (
                <div key={`${change.type}-${change.path}`}>
                  <p className="mb-1 text-xs font-medium">
                    <span
                      className={
                        change.type === 'added'
                          ? 'text-success'
                          : change.type === 'removed'
                            ? 'text-danger'
                            : 'text-warning'
                      }
                    >
                      {change.type === 'added' ? '新增' : change.type === 'removed' ? '删除' : '修改'}
                    </span>{' '}
                    <span className="font-mono text-[11px]">{change.path}</span>
                  </p>
                  {change.diff ? (
                    <DiffView diff={change.diff} bare className="text-[11px]" />
                  ) : null}
                </div>
              ))}
            </div>
          )}
        </div>
      </div>
    </Drawer>
  )
}
