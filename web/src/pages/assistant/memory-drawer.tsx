import { useEffect, useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { IconTrash } from '@tabler/icons-react'
import clsx from 'clsx'
import { toast } from 'sonner'
import { Drawer } from '@/components/drawer'
import { useConfirm } from '@/components/confirm'
import { Field, SearchInput, Segmented } from '@/components/ui'
import { api, errorText, type AssistantMemory } from '@/lib/api'
import { formatDateTime, formatNumber, formatTimeAgo } from '@/lib/format'
import { badgeClass, type BadgeTone } from '@/lib/labels'

/** 记忆类别：与服务端 memory.Kind 一一对应 */
const KIND_META: Record<string, { label: string; tone: BadgeTone }> = {
  fact: { label: '事实', tone: 'info' },
  preference: { label: '偏好', tone: 'warn' },
  conclusion: { label: '结论', tone: 'good' },
}

type MemoryKind = 'fact' | 'preference' | 'conclusion'
type MemoryFilter = 'all' | MemoryKind

const FILTER_OPTIONS: Array<{ value: MemoryFilter; label: string }> = [
  { value: 'all', label: '全部' },
  { value: 'fact', label: '事实' },
  { value: 'preference', label: '偏好' },
  { value: 'conclusion', label: '结论' },
]

const KIND_OPTIONS: Array<{ value: MemoryKind; label: string }> = [
  { value: 'fact', label: '事实' },
  { value: 'preference', label: '偏好' },
  { value: 'conclusion', label: '结论' },
]

/** 一次渲染的条数：记忆上限 2000，全部挂 DOM 会明显卡顿 */
const PAGE_SIZE = 40

/**
 * 长期记忆抽屉
 *
 * 数据与服务端 ~/.go-stress/memory 同一份：上面看召回指标，中间补录，
 * 下面按类别与关键词筛选列表；删除只影响记忆，不动会话历史
 */
export function AssistantMemoryDrawer({ open, onClose }: { open: boolean; onClose: () => void }) {
  const queryClient = useQueryClient()
  const confirm = useConfirm()

  const memoryQuery = useQuery({
    queryKey: ['assistant-memory'],
    queryFn: api.listAssistantMemories,
    enabled: open,
  })

  const [keyword, setKeyword] = useState('')
  const [filter, setFilter] = useState<MemoryFilter>('all')
  const [draft, setDraft] = useState('')
  const [draftKind, setDraftKind] = useState<MemoryKind>('fact')
  const [limit, setLimit] = useState(PAGE_SIZE)

  // 换筛选条件后重置分页，避免停在上一次的滚动位置
  useEffect(() => {
    setLimit(PAGE_SIZE)
  }, [keyword, filter])

  const addMutation = useMutation({
    mutationFn: () => api.addAssistantMemory(draft.trim(), draftKind),
    onSuccess: () => {
      setDraft('')
      toast.success('已写入长期记忆，下一轮对话即可召回')
      void queryClient.invalidateQueries({ queryKey: ['assistant-memory'] })
    },
    onError: error => toast.error(`写入记忆失败：${errorText(error)}`),
  })

  const deleteMutation = useMutation({
    mutationFn: (id: string) => api.deleteAssistantMemory(id),
    onSuccess: () => void queryClient.invalidateQueries({ queryKey: ['assistant-memory'] }),
    onError: error => toast.error(`删除记忆失败：${errorText(error)}`),
  })

  const memories = memoryQuery.data?.memories ?? []
  const stats = memoryQuery.data?.stats
  const items = useMemo(() => filterMemories(memories, keyword, filter), [memories, keyword, filter])
  const visible = items.slice(0, limit)

  const removeMemory = async (item: AssistantMemory) => {
    const ok = await confirm({
      title: '删除这条记忆',
      message: (
        <>
          删除后不会再被召回，会话历史不受影响：
          <br />
          <span className="text-muted-fg">{item.text}</span>
        </>
      ),
      confirmText: '删除',
      danger: true,
    })
    if (ok) deleteMutation.mutate(item.id)
  }

  return (
    <Drawer
      open={open}
      width={760}
      title="长期记忆"
      subtitle="跨会话复用的结论都在这，下一轮对话按问题相关性自动召回"
      onClose={onClose}
      footer={
        <>
          <span className="text-xs text-muted-fg">
            共 {memories.length} 条 · 召回 {formatNumber(stats?.searches)} 次
          </span>
          <button
            type="button"
            className="btn btn-sm ml-auto"
            disabled={memoryQuery.isFetching}
            onClick={() => void memoryQuery.refetch()}
          >
            {memoryQuery.isFetching ? '刷新中…' : '刷新'}
          </button>
        </>
      }
    >
      <div className="flex flex-col gap-4">
        <section className="grid grid-cols-2 gap-2 sm:grid-cols-4">
          <Stat label="记忆总量" value={`${formatNumber(stats?.total)} / ${formatNumber(stats?.max)}`} />
          <Stat label="召回次数" value={formatNumber(stats?.searches)} />
          <Stat label="命中 / 未命中" value={`${formatNumber(stats?.hit_searches)} / ${formatNumber(stats?.miss_searches)}`} />
          <Stat
            label="关键词降级"
            value={formatNumber(stats?.keyword_only)}
            tone={stats && stats.keyword_only > 0 && stats.keyword_only === stats.searches ? 'warn' : undefined}
          />
          <Stat label="召回注入" value={formatNumber(stats?.recall_blocks)} />
          <Stat label="自动入库" value={formatNumber(stats?.auto_saved)} />
          <Stat
            label="向量化失败"
            value={formatNumber(stats?.embed_failures)}
            tone={stats && stats.embed_failures > 0 ? 'warn' : undefined}
          />
          <Stat
            label="落盘失败"
            value={formatNumber(stats?.flush_errors)}
            tone={stats && stats.flush_errors > 0 ? 'bad' : undefined}
          />
        </section>

        <div className="rounded-lg border border-border bg-muted px-3 py-2 text-xs text-subtle">
          <p>
            存储目录：
            <span className="mono break-all text-muted-fg">{memoryQuery.data?.dir ?? '—'}</span>
          </p>
          <p className="mt-1">
            召回方式：
            {memoryQuery.data?.embed
              ? `向量（${memoryQuery.data.embed}）+ 关键词`
              : '关键词（未配置 GO_STRESS_EMBED_MODEL）'}
          </p>
          {stats?.load_error ? <p className="mt-1 text-[var(--danger)]">{stats.load_error}</p> : null}
        </div>

        <Field label="手动补录" hint="自动提炼漏掉的结论在这里补；写入后按相关性参与召回">
          <textarea
            className="textarea mono"
            rows={2}
            spellCheck={false}
            value={draft}
            placeholder="例如：核心接口 p95 达标线是 300ms"
            onChange={event => setDraft(event.target.value)}
          />
          <div className="mt-2 flex flex-wrap items-center gap-2">
            <Segmented options={KIND_OPTIONS} value={draftKind} onChange={setDraftKind} />
            <button
              type="button"
              className="btn btn-sm btn-primary ml-auto"
              disabled={addMutation.isPending || !draft.trim()}
              onClick={() => addMutation.mutate()}
            >
              {addMutation.isPending ? '写入中…' : '写入记忆'}
            </button>
          </div>
        </Field>

        <div className="flex flex-col gap-2">
          <div className="flex flex-wrap items-center gap-2">
            <SearchInput value={keyword} onChange={setKeyword} placeholder="搜索记忆内容" />
            <Segmented options={FILTER_OPTIONS} value={filter} onChange={setFilter} />
          </div>

          {memoryQuery.isPending ? (
            <p className="text-sm text-subtle">加载中…</p>
          ) : memoryQuery.isError ? (
            <p className="text-sm text-[var(--danger)]">读取记忆失败：{errorText(memoryQuery.error)}</p>
          ) : items.length === 0 ? (
            <p className="py-6 text-center text-sm text-subtle">
              {memories.length === 0 ? '还没有记忆：多聊几轮，或用上面的输入框补一条' : '没有匹配的记忆'}
            </p>
          ) : (
            <>
              <ul className="flex flex-col gap-2">
                {visible.map(item => (
                  <MemoryRow
                    key={item.id}
                    memory={item}
                    removing={deleteMutation.isPending && deleteMutation.variables === item.id}
                    onDelete={() => void removeMemory(item)}
                  />
                ))}
              </ul>
              {items.length > visible.length ? (
                <button
                  type="button"
                  className="btn btn-sm"
                  onClick={() => setLimit(current => current + PAGE_SIZE)}
                >
                  加载更多（{visible.length}/{items.length}）
                </button>
              ) : null}
            </>
          )}
        </div>
      </div>
    </Drawer>
  )
}

function MemoryRow({
  memory,
  removing,
  onDelete,
}: {
  memory: AssistantMemory
  removing: boolean
  onDelete: () => void
}) {
  const meta = KIND_META[memory.kind] ?? { label: memory.kind || '事实', tone: 'muted' as BadgeTone }

  return (
    <li className="rounded-lg border border-border bg-card px-3 py-2">
      <div className="flex items-start gap-2">
        <span className={clsx(badgeClass(meta.tone), 'shrink-0')}>
          <span className="dot" />
          {meta.label}
        </span>
        <p className="min-w-0 flex-1 break-words text-[13px] leading-relaxed">{memory.text}</p>
        <button
          type="button"
          className="btn-remove shrink-0"
          title="删除这条记忆"
          disabled={removing}
          onClick={onDelete}
        >
          <IconTrash size={14} stroke={1.8} />
        </button>
      </div>
      <div className="mt-1.5 flex flex-wrap items-center gap-x-3 gap-y-1 font-mono text-[11px] text-subtle">
        <span>命中 {memory.hits} 次</span>
        <span>{memory.source === 'auto' ? '自动提炼' : '手动补录'}</span>
        <span title={formatDateTime(memory.updated_at)}>更新于 {formatTimeAgo(memory.updated_at)}</span>
      </div>
    </li>
  )
}

function Stat({ label, value, tone }: { label: string; value: string; tone?: 'warn' | 'bad' }) {
  return (
    <div className="rounded-lg border border-border bg-card px-3 py-2">
      <span className="text-[11px] text-subtle">{label}</span>
      <p
        className={clsx(
          'mono text-[15px] font-medium',
          tone === 'warn' && 'text-warning',
          tone === 'bad' && 'text-[var(--danger)]',
        )}
      >
        {value}
      </p>
    </div>
  )
}

/** 按类别与关键词过滤：只做本地筛选，记忆总量上限 2000 条 */
function filterMemories(
  memories: AssistantMemory[],
  keyword: string,
  filter: MemoryFilter,
): AssistantMemory[] {
  const query = keyword.trim().toLowerCase()
  return memories.filter(item => {
    if (filter !== 'all' && item.kind !== filter) return false
    return !query || item.text.toLowerCase().includes(query)
  })
}
