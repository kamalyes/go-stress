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
import { useI18n } from '@/lib/i18n'

export function CaseSnapshotDialog({ open, onClose }: { open: boolean; onClose: () => void }) {
  const queryClient = useQueryClient()
  const confirm = useConfirm()
  const { t } = useI18n()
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
      toast.success(t('cases.snapshots.restoredToast'), { description: t('cases.snapshots.restoredDesc') })
      void queryClient.invalidateQueries({ queryKey: ['cases'] })
      void queryClient.invalidateQueries({ queryKey: ['case-snapshots'] })
      void queryClient.invalidateQueries({ queryKey: ['case-snapshot-diff'] })
      onClose()
    },
    onError: error => toast.error(t('cases.snapshots.restoreFailed'), { description: errorText(error) }),
  })

  const snapshots = listQuery.data?.snapshots ?? []
  const changes = diffQuery.data?.changes ?? []
  const current = snapshots.find(item => item.id === selected)

  return (
    <Drawer
      open={open}
      width={960}
      title={t('cases.snapshots.title')}
      subtitle={t('cases.snapshots.subtitle')}
      onClose={onClose}
      footer={
        <>
          <span className="mr-auto text-xs text-muted-fg">
            {t('cases.snapshots.subtitle')}
          </span>
          <button
            type="button"
            className="btn btn-sm"
            onClick={() => {
              void listQuery.refetch()
              if (selected) void diffQuery.refetch()
            }}
          >
            <IconRefresh size={14} stroke={1.8} /> {t('cases.common.refresh')}
          </button>
          <button
            type="button"
            className="btn btn-sm btn-danger"
            disabled={!selected || restore.isPending}
            onClick={async () => {
              if (!current) return
              const ok = await confirm({
                title: t('cases.snapshots.restoreConfirmTitle'),
                message: t('cases.snapshots.restoreConfirmMsg', { time: formatDateTime(current.created_at) }),
                danger: true,
                confirmText: t('cases.snapshots.restoreConfirmButton'),
              })
              if (ok) restore.mutate(current.id)
            }}
          >
            {restore.isPending ? t('cases.snapshots.restoring') : t('cases.snapshots.restoreButton')}
          </button>
        </>
      }
    >
      <div className="flex h-[calc(100dvh-14rem)] min-h-[360px] gap-3">
        <div className="w-48 shrink-0 overflow-y-auto rounded-md border border-border">
          {listQuery.isPending ? (
            <p className="p-3 text-xs text-muted-fg">{t('cases.snapshots.loading')}</p>
          ) : snapshots.length === 0 ? (
            <p className="p-3 text-xs text-muted-fg">
              {t('cases.snapshots.empty')}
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
                <span className="truncate text-fg">{item.note || t('cases.snapshots.autoSnapshot')}</span>
                <span className="text-[11px] text-subtle">{t('cases.snapshots.filesCount', { count: item.files?.length ?? 0 })}</span>
              </button>
            ))
          )}
        </div>

        <div className="min-w-0 flex-1 overflow-auto rounded-md border border-border bg-muted/30 p-3">
          {!selected ? (
            <p className="text-xs text-muted-fg">{t('cases.snapshots.selectHint')}</p>
          ) : diffQuery.isPending ? (
            <p className="text-xs text-muted-fg">{t('cases.snapshots.comparing')}</p>
          ) : diffQuery.isError ? (
            <p className="text-xs text-danger">{errorText(diffQuery.error)}</p>
          ) : changes.length === 0 ? (
            <p className="text-xs text-muted-fg">{t('cases.snapshots.identical')}</p>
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
                      {change.type === 'added'
                        ? t('cases.snapshots.changeAdded')
                        : change.type === 'removed'
                          ? t('cases.snapshots.changeRemoved')
                          : t('cases.snapshots.changeModified')}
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
