import { useEffect, useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { IconRefresh, IconShieldCheck, IconTrash } from '@tabler/icons-react'
import clsx from 'clsx'
import { toast } from 'sonner'
import { Drawer } from '@/components/drawer'
import { useConfirm } from '@/components/confirm'
import { Field, SearchInput, Segmented } from '@/components/ui'
import { api, errorText, type AssistantMemory } from '@/lib/api'
import { formatDateTime, formatNumber, formatTimeAgo } from '@/lib/format'
import { useI18n } from '@/lib/i18n'
import { badgeClass, type BadgeTone } from '@/lib/labels'

/** 记忆类别：与服务端 memory.Kind 一一对应 */
const KIND_META: Record<string, { labelKey: string; tone: BadgeTone }> = {
  fact: { labelKey: 'assistant.memory.kind.fact', tone: 'info' },
  preference: { labelKey: 'assistant.memory.kind.preference', tone: 'warn' },
  conclusion: { labelKey: 'assistant.memory.kind.conclusion', tone: 'good' },
  experience: { labelKey: 'assistant.memory.kind.experience', tone: 'good' },
  reflection: { labelKey: 'assistant.memory.kind.reflection', tone: 'bad' },
}

/** 内置通用作用域：系统按文案自动学习归类，不需要手选 */
const SCOPE_META: Record<string, { labelKey: string; tone: BadgeTone }> = {
  global: { labelKey: 'assistant.memory.scope.global', tone: 'muted' },
  project: { labelKey: 'assistant.memory.scope.project', tone: 'info' },
  env: { labelKey: 'assistant.memory.scope.env', tone: 'warn' },
  session: { labelKey: 'assistant.memory.scope.session', tone: 'good' },
}

type MemoryKind = 'fact' | 'preference' | 'conclusion' | 'experience' | 'reflection'
type MemoryFilter = 'all' | MemoryKind
type ScopeFilter = 'all' | 'global' | 'project' | 'env' | 'session'

const FILTER_OPTIONS: Array<{ value: MemoryFilter; labelKey: string }> = [
  { value: 'all', labelKey: 'assistant.memory.filter.all' },
  { value: 'fact', labelKey: 'assistant.memory.kind.fact' },
  { value: 'preference', labelKey: 'assistant.memory.kind.preference' },
  { value: 'conclusion', labelKey: 'assistant.memory.kind.conclusion' },
  { value: 'experience', labelKey: 'assistant.memory.kind.experience' },
  { value: 'reflection', labelKey: 'assistant.memory.kind.reflection' },
]

const SCOPE_OPTIONS: Array<{ value: ScopeFilter; labelKey: string }> = [
  { value: 'all', labelKey: 'assistant.memory.scope.all' },
  { value: 'global', labelKey: 'assistant.memory.scope.global' },
  { value: 'project', labelKey: 'assistant.memory.scope.project' },
  { value: 'env', labelKey: 'assistant.memory.scope.env' },
  { value: 'session', labelKey: 'assistant.memory.scope.session' },
]

const KIND_OPTIONS: Array<{ value: MemoryKind; labelKey: string }> = [
  { value: 'fact', labelKey: 'assistant.memory.kind.fact' },
  { value: 'preference', labelKey: 'assistant.memory.kind.preference' },
  { value: 'conclusion', labelKey: 'assistant.memory.kind.conclusion' },
  { value: 'experience', labelKey: 'assistant.memory.kind.experience' },
  { value: 'reflection', labelKey: 'assistant.memory.kind.reflection' },
]

/** 一次渲染的条数：记忆上限 2000，全部挂 DOM 会明显卡顿 */
const PAGE_SIZE = 40

/**
 * 长期记忆抽屉
 *
 * 数据与服务端 ~/.go-stress/memory 同一份：上面看召回指标与质量体检，
 * 中间补录，下面按类别、作用域与关键词筛选列表；删除只影响记忆，不动会话历史
 */
export function AssistantMemoryDrawer({ open, onClose }: { open: boolean; onClose: () => void }) {
  const { t } = useI18n()
  const queryClient = useQueryClient()
  const confirm = useConfirm()

  const memoryQuery = useQuery({
    queryKey: ['assistant-memory'],
    queryFn: api.listAssistantMemories,
    enabled: open,
  })

  const [keyword, setKeyword] = useState('')
  const [filter, setFilter] = useState<MemoryFilter>('all')
  const [scopeFilter, setScopeFilter] = useState<ScopeFilter>('all')
  const [draft, setDraft] = useState('')
  const [draftKind, setDraftKind] = useState<MemoryKind>('fact')
  const [limit, setLimit] = useState(PAGE_SIZE)

  // 换筛选条件后重置分页，避免停在上一次的滚动位置
  useEffect(() => {
    setLimit(PAGE_SIZE)
  }, [keyword, filter, scopeFilter])

  const addMutation = useMutation({
    mutationFn: () => api.addAssistantMemory(draft.trim(), draftKind),
    onSuccess: () => {
      setDraft('')
      toast.success(t('assistant.memory.toast.added'))
      void queryClient.invalidateQueries({ queryKey: ['assistant-memory'] })
    },
    onError: error => toast.error(t('assistant.memory.toast.addFailed', { error: errorText(error) })),
  })

  const deleteMutation = useMutation({
    mutationFn: (id: string) => api.deleteAssistantMemory(id),
    onSuccess: () => void queryClient.invalidateQueries({ queryKey: ['assistant-memory'] }),
    onError: error =>
      toast.error(t('assistant.memory.toast.deleteFailed', { error: errorText(error) })),
  })

  const cleanupMutation = useMutation({
    mutationFn: () => api.cleanupAssistantMemories(),
    onSuccess: data => {
      toast.success(
        t('assistant.memory.toast.cleaned', {
          expired: data.result.expired_marked,
          removed: data.result.duplicates_removed,
        }),
      )
      void queryClient.invalidateQueries({ queryKey: ['assistant-memory'] })
    },
    onError: error => toast.error(t('assistant.memory.toast.cleanFailed', { error: errorText(error) })),
  })

  const memories = memoryQuery.data?.memories ?? []
  const stats = memoryQuery.data?.stats
  const health = memoryQuery.data?.health
  const items = useMemo(
    () => filterMemories(memories, keyword, filter, scopeFilter),
    [memories, keyword, filter, scopeFilter],
  )
  const visible = items.slice(0, limit)
  const dirty = (health?.expired ?? 0) + (health?.duplicates ?? 0) > 0

  const removeMemory = async (item: AssistantMemory) => {
    const ok = await confirm({
      title: t('assistant.memory.confirm.delete.title'),
      message: (
        <>
          {t('assistant.memory.confirm.delete.message')}
          <br />
          <span className="text-muted-fg">{item.text}</span>
        </>
      ),
      confirmText: t('assistant.memory.confirm.delete.confirm'),
      danger: true,
    })
    if (ok) deleteMutation.mutate(item.id)
  }

  const runCleanup = async () => {
    const ok = await confirm({
      title: t('assistant.memory.confirm.cleanup.title'),
      message: t('assistant.memory.confirm.cleanup.message'),
      confirmText: t('assistant.memory.confirm.cleanup.confirm'),
    })
    if (ok) cleanupMutation.mutate()
  }

  const kindOptions = KIND_OPTIONS.map(item => ({ value: item.value, label: t(item.labelKey) }))
  const filterOptions = FILTER_OPTIONS.map(item => ({ value: item.value, label: t(item.labelKey) }))
  const scopeOptions = SCOPE_OPTIONS.map(item => ({ value: item.value, label: t(item.labelKey) }))
  const learned = memoryQuery.data?.learned

  return (
    <Drawer
      open={open}
      width={820}
      title={t('assistant.memory.title')}
      subtitle={t('assistant.memory.subtitle')}
      onClose={onClose}
      footer={
        <>
          <span className="text-xs text-muted-fg">
            {t('assistant.memory.footer.stats', {
              count: memories.length,
              searches: formatNumber(stats?.searches),
            })}
          </span>
          <button
            type="button"
            className="btn btn-sm ml-auto"
            disabled={memoryQuery.isFetching}
            onClick={() => void memoryQuery.refetch()}
          >
            {memoryQuery.isFetching
              ? t('assistant.memory.action.refreshing')
              : t('assistant.memory.action.refresh')}
          </button>
        </>
      }
    >
      <div className="flex flex-col gap-4">
        <section className="grid grid-cols-2 gap-2 sm:grid-cols-4">
          <Stat
            label={t('assistant.memory.stat.total')}
            value={`${formatNumber(stats?.total)} / ${formatNumber(stats?.max)}`}
          />
          <Stat label={t('assistant.memory.stat.searches')} value={formatNumber(stats?.searches)} />
          <Stat
            label={t('assistant.memory.stat.hitMiss')}
            value={`${formatNumber(stats?.hit_searches)} / ${formatNumber(stats?.miss_searches)}`}
          />
          <Stat
            label={t('assistant.memory.stat.keywordOnly')}
            value={formatNumber(stats?.keyword_only)}
            tone={stats && stats.keyword_only > 0 && stats.keyword_only === stats.searches ? 'warn' : undefined}
          />
          <Stat
            label={t('assistant.memory.stat.recallBlocks')}
            value={formatNumber(stats?.recall_blocks)}
          />
          <Stat label={t('assistant.memory.stat.autoSaved')} value={formatNumber(stats?.auto_saved)} />
          <Stat
            label={t('assistant.memory.stat.embedFailures')}
            value={formatNumber(stats?.embed_failures)}
            tone={stats && stats.embed_failures > 0 ? 'warn' : undefined}
          />
          <Stat
            label={t('assistant.memory.stat.flushErrors')}
            value={formatNumber(stats?.flush_errors)}
            tone={stats && stats.flush_errors > 0 ? 'bad' : undefined}
          />
        </section>

        <div className="rounded-lg border border-border bg-muted px-3 py-2 text-xs text-subtle">
          <p>
            {t('assistant.memory.info.dir')}
            <span className="mono break-all text-muted-fg">{memoryQuery.data?.dir ?? '—'}</span>
          </p>
          <p className="mt-1">
            {t('assistant.memory.info.recallMode')}
            {memoryQuery.data?.embed
              ? t('assistant.memory.info.recall.embed', { model: memoryQuery.data.embed })
              : t('assistant.memory.info.recall.keyword')}
          </p>
          {stats?.load_error ? <p className="mt-1 text-[var(--danger)]">{stats.load_error}</p> : null}
        </div>

        {/* 质量体检：过期、重复、冲突与未验证一眼看清，能自动处理的给清理入口 */}
        <section className="rounded-lg border border-border bg-card px-3 py-3">
          <div className="flex flex-wrap items-center gap-2">
            <IconShieldCheck size={15} stroke={1.9} className="text-subtle" />
            <span className="text-[13px] font-medium text-foreground">
              {t('assistant.memory.health.title')}
            </span>
            {health ? (
              <span className={clsx(badgeClass(health.healthy ? 'good' : 'warn'))}>
                <span className="dot" />
                {health.healthy ? t('assistant.memory.health.ok') : t('assistant.memory.health.issue')}
              </span>
            ) : null}
            <button
              type="button"
              className="btn btn-sm ml-auto"
              disabled={!dirty || cleanupMutation.isPending}
              onClick={() => void runCleanup()}
            >
              <IconRefresh size={13} stroke={1.9} />
              {cleanupMutation.isPending
                ? t('assistant.memory.health.cleaning')
                : t('assistant.memory.health.cleanup')}
            </button>
          </div>
          {health ? (
            <>
              <div className="mt-2 flex flex-wrap gap-2 font-mono text-[11px] text-subtle">
                <HealthChip
                  label={t('assistant.memory.health.expired')}
                  value={health.expired}
                  tone={health.expired > 0 ? 'warn' : undefined}
                />
                <HealthChip
                  label={t('assistant.memory.health.duplicates')}
                  value={health.duplicates}
                  tone={health.duplicates > 0 ? 'warn' : undefined}
                />
                <HealthChip
                  label={t('assistant.memory.health.conflicts')}
                  value={health.conflicts}
                  tone={health.conflicts > 0 ? 'bad' : undefined}
                />
                <HealthChip
                  label={t('assistant.memory.health.unverified')}
                  value={health.unverified}
                  tone={health.unverified > 0 ? 'warn' : undefined}
                />
                <HealthChip label={t('assistant.memory.health.stale')} value={health.stale} />
              </div>
              {health.issues?.length ? (
                <ul className="mt-2 flex flex-col gap-1 text-[12px] text-subtle">
                  {health.issues.slice(0, 4).map((issue, index) => (
                    <li key={`${issue.type}-${index}`} className="flex gap-1.5">
                      <span className="mono shrink-0 text-muted-fg">{issue.type}</span>
                      <span className="min-w-0 break-words">{issue.detail}</span>
                    </li>
                  ))}
                </ul>
              ) : null}
            </>
          ) : (
            <p className="mt-2 text-xs text-subtle">{t('assistant.memory.loading')}</p>
          )}
          <p className="mt-2 text-[11px] text-subtle">{t('assistant.memory.scope.hint')}</p>
          <div className="mt-1.5 flex flex-wrap items-center gap-1.5">
            {(memoryQuery.data?.scopes ?? []).map(scope => (
              <span key={scope.name} className={clsx(badgeClass(SCOPE_META[scope.name]?.tone ?? 'muted'))} title={scope.description}>
                <span className="dot" />
                {scope.title} · {scope.name}
              </span>
            ))}
            {learned && (learned.projects?.length || learned.envs?.length) ? (
              <span className="ml-1 font-mono text-[11px] text-subtle">
                {t('assistant.memory.learned.label', {
                  projects: (learned.projects ?? []).join(', ') || '—',
                  envs: (learned.envs ?? []).join(', ') || '—',
                })}
              </span>
            ) : null}
          </div>
        </section>

        <Field label={t('assistant.memory.field.manual.label')} hint={t('assistant.memory.field.manual.hint')}>
          <textarea
            className="textarea mono"
            rows={2}
            spellCheck={false}
            value={draft}
            placeholder={t('assistant.memory.field.manual.placeholder')}
            onChange={event => setDraft(event.target.value)}
          />
          <div className="mt-2 flex flex-wrap items-center gap-2">
            <Segmented options={kindOptions} value={draftKind} onChange={setDraftKind} />
            <button
              type="button"
              className="btn btn-sm btn-primary ml-auto"
              disabled={addMutation.isPending || !draft.trim()}
              onClick={() => addMutation.mutate()}
            >
              {addMutation.isPending
                ? t('assistant.memory.action.saving')
                : t('assistant.memory.action.save')}
            </button>
          </div>
        </Field>

        <div className="flex flex-col gap-2">
          <div className="flex flex-wrap items-center gap-2">
            <SearchInput
              value={keyword}
              onChange={setKeyword}
              placeholder={t('assistant.memory.search.placeholder')}
            />
            <Segmented options={filterOptions} value={filter} onChange={setFilter} />
          </div>
          <div className="flex flex-wrap items-center gap-2">
            <span className="text-[11px] text-subtle">{t('assistant.memory.filter.scope')}</span>
            <Segmented options={scopeOptions} value={scopeFilter} onChange={setScopeFilter} />
          </div>

          {memoryQuery.isPending ? (
            <p className="text-sm text-subtle">{t('assistant.memory.loading')}</p>
          ) : memoryQuery.isError ? (
            <p className="text-sm text-[var(--danger)]">
              {t('assistant.memory.loadFailed', { error: errorText(memoryQuery.error) })}
            </p>
          ) : items.length === 0 ? (
            <p className="py-6 text-center text-sm text-subtle">
              {memories.length === 0
                ? t('assistant.memory.empty.none')
                : t('assistant.memory.empty.noMatch')}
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
                  {t('assistant.memory.action.loadMore', {
                    shown: visible.length,
                    total: items.length,
                  })}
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
  const { t } = useI18n()
  const tone = KIND_META[memory.kind]?.tone ?? ('muted' as BadgeTone)
  const label = KIND_META[memory.kind]
    ? t(KIND_META[memory.kind].labelKey)
    : memory.kind || t('assistant.memory.kind.fact')
  const scopeKey = memory.scope || 'global'
  const scopeInfo = SCOPE_META[scopeKey]
  const status = memory.status || 'active'

  return (
    <li className="rounded-lg border border-border bg-card px-3 py-2">
      <div className="flex items-start gap-2">
        <span className={clsx(badgeClass(tone), 'shrink-0')}>
          <span className="dot" />
          {label}
        </span>
        {scopeInfo ? (
          <span className={clsx(badgeClass(scopeInfo.tone), 'shrink-0')}>
            {t(scopeInfo.labelKey)}
          </span>
        ) : null}
        {status !== 'active' ? (
          <span className={clsx(badgeClass(status === 'expired' ? 'warn' : 'muted'), 'shrink-0')}>
            {t(`assistant.memory.status.${status}`)}
          </span>
        ) : null}
        <p className="min-w-0 flex-1 break-words text-[13px] leading-relaxed">{memory.text}</p>
        <button
          type="button"
          className="btn-remove shrink-0"
          title={t('assistant.memory.confirm.delete.title')}
          disabled={removing}
          onClick={onDelete}
        >
          <IconTrash size={14} stroke={1.8} />
        </button>
      </div>
      {memory.rule || memory.trigger || memory.evidence ? (
        <div className="mt-1.5 flex flex-col gap-0.5 rounded-md bg-muted px-2 py-1.5 text-[12px] leading-relaxed text-muted-fg">
          {memory.trigger ? (
            <span>
              <span className="text-subtle">{t('assistant.memory.row.trigger')}</span>
              {memory.trigger}
            </span>
          ) : null}
          {memory.rule ? (
            <span>
              <span className="text-subtle">{t('assistant.memory.row.rule')}</span>
              {memory.rule}
            </span>
          ) : null}
          {memory.evidence ? (
            <span>
              <span className="text-subtle">{t('assistant.memory.row.evidence')}</span>
              {memory.evidence}
            </span>
          ) : null}
        </div>
      ) : null}
      <div className="mt-1.5 flex flex-wrap items-center gap-x-3 gap-y-1 font-mono text-[11px] text-subtle">
        <span>{t('assistant.memory.row.hits', { count: memory.hits })}</span>
        <span>
          {memory.verified
            ? t('assistant.memory.row.verified')
            : t('assistant.memory.row.unverified')}
        </span>
        <span>
          {memory.source === 'auto'
            ? t('assistant.memory.row.source.auto')
            : memory.source === 'mcp'
              ? t('assistant.memory.row.source.mcp')
              : t('assistant.memory.row.source.manual')}
        </span>
        {memory.expires_at ? (
          <span title={formatDateTime(memory.expires_at)}>
            {t('assistant.memory.row.expiresAt', { time: formatDateTime(memory.expires_at) })}
          </span>
        ) : null}
        <span title={formatDateTime(memory.updated_at)}>
          {t('assistant.memory.row.updatedAt', { time: formatTimeAgo(memory.updated_at) })}
        </span>
      </div>
    </li>
  )
}

function HealthChip({
  label,
  value,
  tone,
}: {
  label: string
  value: number
  tone?: 'warn' | 'bad'
}) {
  return (
    <span
      className={clsx(
        'rounded border border-border bg-muted px-2 py-0.5',
        tone === 'warn' && 'text-warning',
        tone === 'bad' && 'text-[var(--danger)]',
      )}
    >
      {label} {formatNumber(value)}
    </span>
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

/** 按类别、作用域与关键词过滤：只做本地筛选，记忆总量上限 2000 条 */
function filterMemories(
  memories: AssistantMemory[],
  keyword: string,
  filter: MemoryFilter,
  scopeFilter: ScopeFilter,
): AssistantMemory[] {
  const query = keyword.trim().toLowerCase()
  return memories.filter(item => {
    if (filter !== 'all' && item.kind !== filter) return false
    if (scopeFilter !== 'all' && (item.scope || 'global') !== scopeFilter) return false
    return !query || item.text.toLowerCase().includes(query)
  })
}
