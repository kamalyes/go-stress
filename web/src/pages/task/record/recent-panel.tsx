import { useMemo, useRef, useState } from 'react'
import { useMutation, useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'
import { api, errorText, type RecordEntryView } from '@/lib/api'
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
      toast.success('已删除该条录制记录')
      queryClient.setQueryData(['record-status'], data)
      queryClient.removeQueries({ queryKey: ['record-entry'] })
    },
    onError: error => toast.error(`删除失败：${errorText(error)}`),
  })

  const onRemove = (entry: RecordEntryView) => {
    void confirm({
      title: '删除录制记录',
      message: `${entry.method} ${entry.url}\n删除后不会进入后续生成的 HAR`,
      confirmText: '删除',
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
        title="最近录制"
        subtitle={
          recording
            ? `实时流入中 · 本次已录 ${entries.length} 条`
            : '每 2 秒自动刷新；只展示最近 50 条'
        }
        actions={<SearchInput value={filter} onChange={setFilter} placeholder="过滤 URL…" />}
      />
      {visible.length === 0 ? (
        <EmptyState
          title={
            entries.length === 0
              ? recording
                ? '还没有录到请求'
                : '尚未开始录制'
              : '没有匹配过滤条件的请求'
          }
          hint={
            entries.length === 0
              ? recording
                ? '确认浏览器代理已指向上面的地址，并触发一次接口请求'
                : '点击「开始录制」后再操作被测系统'
              : '换个关键字试试'
          }
        />
      ) : (
        <div className="overflow-x-auto">
          <table className="gs-table">
            <thead>
              <tr>
                <th>时间</th>
                <th>方法</th>
                <th>URL</th>
                <th>状态码</th>
                <th className="cell-actions">操作</th>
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
                        详情
                      </button>
                      <button
                        type="button"
                        className="btn text-[var(--danger)]"
                        title="删除该条"
                        disabled={removeMutation.isPending}
                        onClick={() => onRemove(entry)}
                      >
                        删除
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
