/**
 * 知识库管理
 *
 * 团队文档入库、检索测试与删除；AI 助手对话时会自动召回相关片段并标注来源
 */
import { useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { IconFileText, IconLink, IconSearch, IconTrash, IconUpload } from '@tabler/icons-react'
import { toast } from 'sonner'
import { useConfirm } from '@/components/confirm'
import { EmptyState, Field, Panel, PanelHead, StatusBadge, TableSkeleton } from '@/components/ui'
import { api, errorText, type AssistantKnowledgeInput } from '@/lib/api'
import { formatDateTime, formatNumber } from '@/lib/format'
import { useI18n } from '@/lib/i18n'

type AddMode = 'text' | 'url' | 'file'

export function KnowledgePage() {
  const { t } = useI18n()
  const queryClient = useQueryClient()
  const confirm = useConfirm()
  const [mode, setMode] = useState<AddMode>('text')
  const [title, setTitle] = useState('')
  const [scope, setScope] = useState('global')
  const [tags, setTags] = useState('')
  const [content, setContent] = useState('')
  const [url, setUrl] = useState('')
  const [file, setFile] = useState<File | null>(null)
  const [query, setQuery] = useState('')

  const listQuery = useQuery({ queryKey: ['assistant-knowledge'], queryFn: api.assistantKnowledge })
  const searchQuery = useQuery({
    queryKey: ['assistant-knowledge-search', query],
    queryFn: () => api.searchAssistantKnowledge(query),
    enabled: query.trim().length > 0,
  })

  const addMutation = useMutation({
    mutationFn: () => {
      if (mode === 'file') {
        if (!file) throw new Error(t('knowledge.noFile'))
        const form = new FormData()
        form.append('file', file)
        if (title.trim()) form.append('title', title.trim())
        form.append('scope', scope.trim() || 'global')
        if (tags.trim()) form.append('tags', tags.trim())
        return api.addAssistantKnowledge(form)
      }
      const input: AssistantKnowledgeInput = {
        title: title.trim() || undefined,
        scope: scope.trim() || 'global',
        tags: tags
          .split(/[,，]/)
          .map(item => item.trim())
          .filter(Boolean),
      }
      if (mode === 'url') {
        input.url = url.trim()
      } else {
        input.content = content.trim()
      }
      return api.addAssistantKnowledge(input)
    },
    onSuccess: () => {
      toast.success(t('knowledge.toast.added'))
      setTitle('')
      setContent('')
      setUrl('')
      setFile(null)
      void queryClient.invalidateQueries({ queryKey: ['assistant-knowledge'] })
    },
    onError: error => toast.error(t('knowledge.toast.addFailed', { error: errorText(error) })),
  })

  const deleteMutation = useMutation({
    mutationFn: (id: string) => api.deleteAssistantKnowledge(id),
    onSuccess: () => {
      toast.success(t('knowledge.toast.deleted'))
      void queryClient.invalidateQueries({ queryKey: ['assistant-knowledge'] })
      void queryClient.invalidateQueries({ queryKey: ['assistant-knowledge-search'] })
    },
    onError: error => toast.error(t('knowledge.toast.deleteFailed', { error: errorText(error) })),
  })

  const documents = listQuery.data?.documents ?? []
  const stats = listQuery.data?.stats
  const hits = useMemo(() => searchQuery.data?.hits ?? [], [searchQuery.data])

  const handleDelete = async (id: string, docTitle: string) => {
    const ok = await confirm({
      title: t('knowledge.delete.title'),
      message: t('knowledge.delete.message', { title: docTitle }),
      confirmText: t('knowledge.delete.confirm'),
      danger: true,
    })
    if (ok) deleteMutation.mutate(id)
  }

  return (
    <div className="flex flex-col gap-4">
      <Panel>
        <PanelHead
          title={t('knowledge.panel.title')}
          subtitle={
            stats
              ? t('knowledge.panel.stats', {
                  documents: stats.documents,
                  chunks: stats.chunks,
                  embeddings: stats.embeddings,
                })
              : t('knowledge.panel.subtitle')
          }
        />
        <div className="flex flex-col gap-3 p-4">
          <div className="flex items-center gap-1 rounded-lg border border-border bg-muted/50 p-0.5 w-fit">
            {(
              [
                { value: 'text', label: t('knowledge.mode.text'), icon: IconFileText },
                { value: 'url', label: t('knowledge.mode.url'), icon: IconLink },
                { value: 'file', label: t('knowledge.mode.file'), icon: IconUpload },
              ] as const
            ).map(item => (
              <button
                key={item.value}
                type="button"
                className={
                  mode === item.value
                    ? 'flex items-center gap-1 rounded-md bg-card px-2.5 py-1 text-[11.5px] font-medium text-foreground shadow-sm'
                    : 'flex items-center gap-1 rounded-md px-2.5 py-1 text-[11.5px] text-muted-fg hover:text-foreground'
                }
                onClick={() => setMode(item.value)}
              >
                <item.icon size={13} stroke={1.8} />
                {item.label}
              </button>
            ))}
          </div>

          <div className="grid gap-3 sm:grid-cols-3">
            <Field label={t('knowledge.field.title')} hint={t('knowledge.field.titleHint')}>
              <input
                className="input"
                value={title}
                placeholder={t('knowledge.field.titlePlaceholder')}
                onChange={event => setTitle(event.target.value)}
              />
            </Field>
            <Field label={t('knowledge.field.scope')} hint={t('knowledge.field.scopeHint')}>
              <input
                className="input"
                value={scope}
                placeholder="global"
                onChange={event => setScope(event.target.value)}
              />
            </Field>
            <Field label={t('knowledge.field.tags')} hint={t('knowledge.field.tagsHint')}>
              <input
                className="input"
                value={tags}
                placeholder={t('knowledge.field.tagsPlaceholder')}
                onChange={event => setTags(event.target.value)}
              />
            </Field>
          </div>

          {mode === 'text' ? (
            <Field label={t('knowledge.field.content')} required>
              <textarea
                className="textarea"
                rows={5}
                value={content}
                placeholder={t('knowledge.field.contentPlaceholder')}
                onChange={event => setContent(event.target.value)}
              />
            </Field>
          ) : mode === 'url' ? (
            <Field label={t('knowledge.field.url')} required hint={t('knowledge.field.urlHint')}>
              <input
                className="input mono"
                value={url}
                spellCheck={false}
                placeholder="https://example.com/docs/guide"
                onChange={event => setUrl(event.target.value)}
              />
            </Field>
          ) : (
            <Field label={t('knowledge.field.file')} required hint={t('knowledge.field.fileHint')}>
              <input
                type="file"
                className="input"
                onChange={event => setFile(event.target.files?.[0] ?? null)}
              />
            </Field>
          )}

          <div className="flex justify-end">
            <button
              type="button"
              className="btn btn-sm btn-primary"
              disabled={
                addMutation.isPending ||
                (mode === 'text' && !content.trim()) ||
                (mode === 'url' && !url.trim()) ||
                (mode === 'file' && !file)
              }
              onClick={() => addMutation.mutate()}
            >
              {addMutation.isPending ? t('knowledge.submitting') : t('knowledge.submit')}
            </button>
          </div>
        </div>
      </Panel>

      <Panel>
        <PanelHead
          title={t('knowledge.search.title')}
          subtitle={t('knowledge.search.subtitle')}
        />
        <div className="flex flex-col gap-3 p-4">
          <div className="flex items-center gap-2 rounded-lg border border-border bg-background px-3">
            <IconSearch size={15} className="shrink-0 text-muted-fg" />
            <input
              className="h-9 w-full bg-transparent text-sm outline-none"
              value={query}
              placeholder={t('knowledge.search.placeholder')}
              onChange={event => setQuery(event.target.value)}
            />
          </div>
          {searchQuery.isFetching ? (
            <p className="text-xs text-subtle">{t('knowledge.search.searching')}</p>
          ) : query.trim() && hits.length === 0 ? (
            <p className="text-xs text-subtle">{t('knowledge.search.empty')}</p>
          ) : (
            <div className="flex flex-col gap-2">
              {hits.map((hit, index) => (
                <div
                  key={`${hit.document_id}-${hit.chunk_index}-${index}`}
                  className="rounded-lg border border-border bg-surface p-3"
                >
                  <div className="flex flex-wrap items-center gap-2 text-xs">
                    <span className="font-medium">
                      {t('knowledge.search.hit', { title: hit.title, index: hit.chunk_index + 1 })}
                    </span>
                    {hit.scope ? <span className="badge badge-muted">{hit.scope}</span> : null}
                    <span className="ml-auto font-mono text-subtle">
                      {t('knowledge.search.scores', {
                        score: formatNumber(hit.score, 3),
                        keyword: formatNumber(hit.keyword_score, 3),
                        vector: formatNumber(hit.vector_score, 3),
                      })}
                    </span>
                  </div>
                  <p className="mt-1.5 whitespace-pre-wrap break-words text-[12px] text-muted-fg">{hit.text}</p>
                </div>
              ))}
            </div>
          )}
        </div>
      </Panel>

      <Panel>
        <PanelHead title={t('knowledge.docs.title')} subtitle={t('knowledge.docs.subtitle')} />
        {listQuery.isPending ? (
          <TableSkeleton rows={3} />
        ) : listQuery.isError ? (
          <EmptyState
            icon="!"
            title={t('knowledge.docs.loadFailed')}
            hint={errorText(listQuery.error)}
            action={
              <button type="button" className="btn btn-sm" onClick={() => void listQuery.refetch()}>
                {t('knowledge.docs.reload')}
              </button>
            }
          />
        ) : documents.length === 0 ? (
          <EmptyState
            icon="▤"
            title={t('knowledge.docs.emptyTitle')}
            hint={t('knowledge.docs.emptyHint')}
          />
        ) : (
          <div className="overflow-x-auto">
            <table className="gs-table">
              <thead>
                <tr>
                  <th>{t('knowledge.docs.col.title')}</th>
                  <th>{t('knowledge.docs.col.scope')}</th>
                  <th>{t('knowledge.docs.col.tags')}</th>
                  <th className="cell-num">{t('knowledge.docs.col.size')}</th>
                  <th className="cell-num">{t('knowledge.docs.col.chunks')}</th>
                  <th>{t('knowledge.docs.col.updatedAt')}</th>
                  <th className="cell-actions">{t('knowledge.docs.col.actions')}</th>
                </tr>
              </thead>
              <tbody>
                {documents.map(doc => (
                  <tr key={doc.id}>
                    <td>
                      <div className="flex flex-col">
                        <span className="font-medium">{doc.title}</span>
                        {doc.source ? (
                          <span className="mono text-[11px] text-subtle">{doc.source}</span>
                        ) : null}
                      </div>
                    </td>
                    <td>
                      <StatusBadge tone="info">{doc.scope || 'global'}</StatusBadge>
                    </td>
                    <td className="cell-muted">{(doc.tags ?? []).join(', ') || '—'}</td>
                    <td className="cell-num">{formatNumber(doc.size)} B</td>
                    <td className="cell-num">
                      {doc.chunks} / {doc.embedded}
                    </td>
                    <td className="cell-muted">{formatDateTime(doc.updated_at || doc.created_at)}</td>
                    <td className="cell-actions">
                      <button
                        type="button"
                        className="btn btn-xs btn-ghost text-danger"
                        onClick={() => void handleDelete(doc.id, doc.title)}
                      >
                        <IconTrash size={12} stroke={1.8} /> {t('knowledge.docs.delete')}
                      </button>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </Panel>
    </div>
  )
}
