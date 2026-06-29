import { useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'
import {
  IconCopy,
  IconDownload,
  IconPlugConnected,
  IconPlus,
  IconSearch,
  IconSparkles,
} from '@tabler/icons-react'
import { api, type AssistantToolSpec } from '@/lib/api'
import { useI18n } from '@/lib/i18n'

function errorText(error: unknown): string {
  if (error instanceof Error) return error.message
  return String(error)
}

/**
 * 工具与技能页：把 MCP 能力摊开给人看，也是技能自我进化的入口
 *
 * 工具清单来自助手自己的注册表（与模型可用的一致），技能列表区分内置与自建，
 * 导入 / 新建都复用 MCP 的 skill_import / skill_create，规则只有一份
 */
export function ToolsPage() {
  const { t } = useI18n()
  const queryClient = useQueryClient()
  const [keyword, setKeyword] = useState('')
  const [group, setGroup] = useState('')
  const [expanded, setExpanded] = useState('')

  const toolsQuery = useQuery({ queryKey: ['assistant-tools'], queryFn: api.assistantTools })
  const skillsQuery = useQuery({ queryKey: ['assistant-skills'], queryFn: api.listAssistantSkills })
  const routerQuery = useQuery({ queryKey: ['assistant-tool-router'], queryFn: api.toolRouter })

  const resetRouterMutation = useMutation({
    mutationFn: api.resetToolRouter,
    onSuccess: () => {
      toast.success(t('tools.toast.routerReset'))
      void queryClient.invalidateQueries({ queryKey: ['assistant-tool-router'] })
    },
    onError: error => toast.error(t('tools.toast.resetFailed', { error: errorText(error) })),
  })

  const tools = toolsQuery.data?.tools ?? []
  const skills = skillsQuery.data?.skills ?? []
  const mcp = toolsQuery.data?.mcp

  const groups = useMemo(() => {
    const map = new Map<string, string>()
    for (const tool of tools) map.set(tool.group, tool.group_label)
    return [...map.entries()]
  }, [tools])

  const visibleTools = useMemo(() => {
    const query = keyword.trim().toLowerCase()
    return tools.filter(tool => {
      if (group && tool.group !== group) return false
      if (!query) return true
      return (
        tool.name.toLowerCase().includes(query) ||
        tool.description.toLowerCase().includes(query)
      )
    })
  }, [group, keyword, tools])

  const importMutation = useMutation({
    mutationFn: api.importAssistantSkill,
    onSuccess: data => {
      toast.success(t('tools.toast.imported'))
      if (data.result) toast.info(data.result, { duration: 6000 })
      void queryClient.invalidateQueries({ queryKey: ['assistant-skills'] })
    },
    onError: error => toast.error(t('tools.toast.importFailed', { error: errorText(error) })),
  })

  const createMutation = useMutation({
    mutationFn: api.createAssistantSkill,
    onSuccess: () => {
      toast.success(t('tools.toast.created'))
      void queryClient.invalidateQueries({ queryKey: ['assistant-skills'] })
    },
    onError: error => toast.error(t('tools.toast.createFailed', { error: errorText(error) })),
  })

  const [importForm, setImportForm] = useState({ source: '', name: '', overwrite: false })
  const [createForm, setCreateForm] = useState({
    name: '',
    title: '',
    description: '',
    triggers: '',
    instructions: '',
  })

  const submitImport = () => {
    const source = importForm.source.trim()
    if (!source) {
      toast.error(t('tools.toast.sourceRequired'))
      return
    }
    const payload = {
      name: importForm.name.trim() || undefined,
      overwrite: importForm.overwrite,
      ...(source.startsWith('http://') || source.startsWith('https://')
        ? { url: source }
        : { path: source }),
    }
    importMutation.mutate(payload)
  }

  const submitCreate = () => {
    if (!createForm.name.trim() || !createForm.instructions.trim()) {
      toast.error(t('tools.toast.required'))
      return
    }
    createMutation.mutate({
      name: createForm.name.trim(),
      title: createForm.title.trim(),
      description: createForm.description.trim(),
      triggers: createForm.triggers
        .split(/[,，\s]+/)
        .map(item => item.trim())
        .filter(Boolean),
      instructions: createForm.instructions.trim(),
      overwrite: true,
    })
  }

  return (
    <div className="flex flex-col gap-5">
      <div className="grid gap-4 lg:grid-cols-3">
        <div className="rounded-[12px] border border-border bg-surface p-4">
          <div className="flex items-center gap-2 text-[13px] font-medium text-foreground">
            <IconPlugConnected size={15} stroke={1.8} className="text-primary" />
            {t('tools.mcp.title')}
          </div>
          <p className="mt-2 font-mono text-[12px] text-muted-fg">
            {mcp ? `${mcp.endpoint} · ${mcp.protocol}` : t('tools.loading')}
          </p>
          <p className="mt-1 text-[11px] leading-relaxed text-subtle">
            {mcp?.hint ?? t('tools.mcp.defaultHint')}
          </p>
          <button
            type="button"
            className="btn btn-sm mt-2"
            onClick={() => {
              const url = `${window.location.origin}${mcp?.endpoint ?? '/mcp'}`
              void navigator.clipboard?.writeText(url)
              toast.success(t('tools.toast.mcpCopied'))
            }}
          >
            <IconCopy size={13} stroke={1.8} />
            {t('tools.mcp.copy')}
          </button>
        </div>

        <div className="rounded-[12px] border border-border bg-surface p-4">
          <div className="flex items-center gap-2 text-[13px] font-medium text-foreground">
            <IconSparkles size={15} stroke={1.8} className="text-primary" />
            {t('tools.tools.title')}
          </div>
          <p className="mt-2 text-[22px] font-semibold text-foreground">{tools.length}</p>
          <p className="text-[11px] text-subtle">{t('tools.tools.groups', { count: groups.length })}</p>
        </div>

        <div className="rounded-[12px] border border-border bg-surface p-4">
          <div className="flex items-center gap-2 text-[13px] font-medium text-foreground">
            <IconDownload size={15} stroke={1.8} className="text-primary" />
            {t('tools.skills.title')}
          </div>
          <p className="mt-2 text-[22px] font-semibold text-foreground">{skills.length}</p>
          <p className="text-[11px] text-subtle">
            {t('tools.skills.builtin', {
              builtin: skills.filter(item => item.source === 'builtin').length,
              custom: skills.filter(item => item.source !== 'builtin').length,
            })}
          </p>
        </div>
      </div>

      <section className="rounded-[12px] border border-border bg-surface">
        <div className="flex flex-wrap items-center gap-2 border-b border-border px-4 py-3">
          <h3 className="text-[13px] font-medium text-foreground">{t('tools.router.title')}</h3>
          <span className="text-[11px] text-subtle">{t('tools.router.subtitle')}</span>
          <button
            type="button"
            className="btn btn-xs ml-auto"
            disabled={resetRouterMutation.isPending || (routerQuery.data?.stats?.length ?? 0) === 0}
            onClick={() => resetRouterMutation.mutate()}
          >
            {t('tools.router.reset')}
          </button>
        </div>
        <div className="overflow-x-auto">
          {routerQuery.isLoading ? (
            <p className="px-4 py-4 text-[12px] text-subtle">{t('tools.loading')}</p>
          ) : (routerQuery.data?.stats?.length ?? 0) === 0 ? (
            <p className="px-4 py-4 text-[12px] text-subtle">{t('tools.router.empty')}</p>
          ) : (
            <table className="gs-table">
              <thead>
                <tr>
                  <th>{t('tools.router.col.tool')}</th>
                  <th className="cell-num">{t('tools.router.col.calls')}</th>
                  <th className="cell-num">{t('tools.router.col.successRate')}</th>
                  <th className="cell-num">{t('tools.router.col.avgLatency')}</th>
                  <th className="cell-num">{t('tools.router.col.weight')}</th>
                </tr>
              </thead>
              <tbody>
                {(routerQuery.data?.stats ?? []).map(stat => {
                  const weight = routerQuery.data?.weights?.find(item => item.name === stat.name)
                  const successRate = stat.calls > 0 ? (stat.success / stat.calls) * 100 : 0
                  const avgMS = stat.calls > 0 ? stat.total_ms / stat.calls : 0
                  return (
                    <tr key={stat.name}>
                      <td className="cell-id font-mono text-[11.5px]">{stat.name}</td>
                      <td className="cell-num">{stat.calls}</td>
                      <td className="cell-num">{successRate.toFixed(1)}%</td>
                      <td className="cell-num">{avgMS.toFixed(0)} ms</td>
                      <td className="cell-num">
                        <div className="flex items-center justify-end gap-1.5">
                          <div className="h-1 w-16 overflow-hidden rounded-full bg-muted">
                            <div
                              className="h-full rounded-full bg-primary"
                              style={{ width: `${Math.min(100, Math.round((weight?.weight ?? 0) * 100))}%` }}
                            />
                          </div>
                          <span className="w-9 text-right tabular-nums">
                            {(weight?.weight ?? 0).toFixed(2)}
                          </span>
                        </div>
                      </td>
                    </tr>
                  )
                })}
              </tbody>
            </table>
          )}
        </div>
      </section>

      <section className="rounded-[12px] border border-border bg-surface">
        <div className="flex flex-wrap items-center gap-2 border-b border-border px-4 py-3">
          <h3 className="text-[13px] font-medium text-foreground">{t('tools.tools.sectionTitle')}</h3>
          <div className="ml-auto flex min-w-0 items-center gap-2">
            <div className="relative">
              <IconSearch size={13} className="absolute left-2 top-1/2 -translate-y-1/2 text-subtle" />
              <input
                value={keyword}
                onChange={event => setKeyword(event.target.value)}
                placeholder={t('tools.tools.searchPlaceholder')}
                className="input h-8 w-48 pl-7 text-[12px]"
              />
            </div>
          </div>
        </div>
        <div className="flex flex-wrap gap-1.5 px-4 py-2.5">
          <button
            type="button"
            onClick={() => setGroup('')}
            className={
              group === ''
                ? 'rounded-full bg-primary px-2 py-0.5 text-[11px] text-primary-fg'
                : 'rounded-full border border-border px-2 py-0.5 text-[11px] text-muted-fg transition hover:bg-muted'
            }
          >
            {t('tools.tools.all')}
          </button>
          {groups.map(([key, label]) => (
            <button
              key={key}
              type="button"
              onClick={() => setGroup(current => (current === key ? '' : key))}
              className={
                group === key
                  ? 'rounded-full bg-primary px-2 py-0.5 text-[11px] text-primary-fg'
                  : 'rounded-full border border-border px-2 py-0.5 text-[11px] text-muted-fg transition hover:bg-muted'
              }
            >
              {label}
            </button>
          ))}
        </div>
        <div className="divide-y divide-border border-t border-border">
          {visibleTools.length === 0 ? (
            <p className="px-4 py-6 text-center text-[12px] text-subtle">
              {toolsQuery.isLoading ? t('tools.loading') : t('tools.tools.empty')}
            </p>
          ) : (
            visibleTools.map(tool => (
              <div key={tool.name} className="px-4 py-2.5">
                <button
                  type="button"
                  className="flex w-full items-start gap-2 text-left"
                  onClick={() => setExpanded(current => (current === tool.name ? '' : tool.name))}
                >
                  <span className="font-mono text-[12px] text-primary">{tool.name}</span>
                  {tool.title ? (
                    <span className="shrink-0 text-[12px] text-foreground">{tool.title}</span>
                  ) : null}
                  <span className="mt-0.5 shrink-0 rounded bg-muted px-1.5 py-0.5 text-[10px] text-muted-fg">
                    {tool.group_label}
                  </span>
                  <span className="min-w-0 flex-1 truncate text-[12px] text-muted-fg">
                    {tool.description}
                  </span>
                </button>
                {expanded === tool.name ? (
                  <ToolSchema tool={tool} />
                ) : null}
              </div>
            ))
          )}
        </div>
      </section>

      <section className="grid gap-4 lg:grid-cols-[minmax(0,1fr)_320px]">
        <div className="rounded-[12px] border border-border bg-surface">
          <div className="flex items-center justify-between border-b border-border px-4 py-3">
            <h3 className="text-[13px] font-medium text-foreground">
              {t('tools.skills.sectionTitle', { count: skills.length })}
            </h3>
            <span className="font-mono text-[11px] text-subtle">{skillsQuery.data?.dir ?? ''}</span>
          </div>
          <div className="divide-y divide-border">
            {skills.map(skill => (
              <div key={skill.name} className="px-4 py-2.5">
                <div className="flex flex-wrap items-center gap-2">
                  <span className="font-mono text-[12px] text-primary">/{skill.name}</span>
                  <span className="text-[12px] font-medium text-foreground">{skill.title}</span>
                  <span
                    className={
                      skill.source === 'builtin'
                        ? 'rounded bg-muted px-1.5 py-0.5 text-[10px] text-muted-fg'
                        : 'rounded bg-primary/10 px-1.5 py-0.5 text-[10px] text-primary'
                    }
                  >
                    {skill.source === 'builtin' ? t('tools.skills.source.builtin') : t('tools.skills.source.custom')}
                  </span>
                </div>
                <p className="mt-0.5 text-[11.5px] leading-relaxed text-subtle">{skill.description}</p>
                {skill.triggers && skill.triggers.length > 0 ? (
                  <p className="mt-1 flex flex-wrap gap-1">
                    {skill.triggers.map(trigger => (
                      <span
                        key={trigger}
                        className="rounded-full border border-border px-1.5 py-0.5 font-mono text-[10px] text-muted-fg"
                      >
                        {trigger}
                      </span>
                    ))}
                  </p>
                ) : null}
              </div>
            ))}
            {skills.length === 0 ? (
              <p className="px-4 py-6 text-center text-[12px] text-subtle">{t('tools.skills.empty')}</p>
            ) : null}
          </div>
        </div>

        <div className="flex flex-col gap-4">
          <div className="rounded-[12px] border border-border bg-surface p-4">
            <h3 className="text-[13px] font-medium text-foreground">{t('tools.import.title')}</h3>
            <p className="mt-1 text-[11px] leading-relaxed text-subtle">
              {t('tools.import.subtitle')}
            </p>
            <div className="mt-2 flex flex-col gap-2">
              <input
                className="input h-8 text-[12px]"
                placeholder={t('tools.import.sourcePlaceholder')}
                value={importForm.source}
                onChange={event => setImportForm({ ...importForm, source: event.target.value })}
              />
              <input
                className="input h-8 text-[12px]"
                placeholder={t('tools.import.namePlaceholder')}
                value={importForm.name}
                onChange={event => setImportForm({ ...importForm, name: event.target.value })}
              />
              <label className="flex items-center gap-2 text-[11px] text-muted-fg">
                <input
                  type="checkbox"
                  checked={importForm.overwrite}
                  onChange={event => setImportForm({ ...importForm, overwrite: event.target.checked })}
                />
                {t('tools.import.overwrite')}
              </label>
              <button
                type="button"
                className="btn btn-sm"
                disabled={importMutation.isPending}
                onClick={submitImport}
              >
                <IconDownload size={13} stroke={1.8} />
                {importMutation.isPending ? t('tools.import.submitting') : t('tools.import.submit')}
              </button>
            </div>
          </div>

          <div className="rounded-[12px] border border-border bg-surface p-4">
            <h3 className="text-[13px] font-medium text-foreground">{t('tools.create.title')}</h3>
            <p className="mt-1 text-[11px] leading-relaxed text-subtle">
              {t('tools.create.subtitle')}
            </p>
            <div className="mt-2 flex flex-col gap-2">
              <input
                className="input h-8 text-[12px]"
                placeholder={t('tools.create.namePlaceholder')}
                value={createForm.name}
                onChange={event => setCreateForm({ ...createForm, name: event.target.value })}
              />
              <input
                className="input h-8 text-[12px]"
                placeholder={t('tools.create.titlePlaceholder')}
                value={createForm.title}
                onChange={event => setCreateForm({ ...createForm, title: event.target.value })}
              />
              <input
                className="input h-8 text-[12px]"
                placeholder={t('tools.create.descriptionPlaceholder')}
                value={createForm.description}
                onChange={event => setCreateForm({ ...createForm, description: event.target.value })}
              />
              <input
                className="input h-8 text-[12px]"
                placeholder={t('tools.create.triggersPlaceholder')}
                value={createForm.triggers}
                onChange={event => setCreateForm({ ...createForm, triggers: event.target.value })}
              />
              <textarea
                className="textarea min-h-24 text-[12px]"
                placeholder={t('tools.create.instructionsPlaceholder')}
                value={createForm.instructions}
                onChange={event => setCreateForm({ ...createForm, instructions: event.target.value })}
              />
              <button
                type="button"
                className="btn btn-sm"
                disabled={createMutation.isPending}
                onClick={submitCreate}
              >
                <IconPlus size={13} stroke={1.8} />
                {createMutation.isPending ? t('tools.create.saving') : t('tools.create.submit')}
              </button>
            </div>
          </div>
        </div>
      </section>
    </div>
  )
}

/** 工具的入参 schema：展开时才渲染，避免 50 多个 JSON 一起塞进 DOM */
function ToolSchema({ tool }: { tool: AssistantToolSpec }) {
  const { t } = useI18n()
  const text = useMemo(() => {
    try {
      return JSON.stringify(tool.schema ?? {}, null, 2)
    } catch {
      return t('tools.schema.serializeFailed')
    }
  }, [tool.schema, t])
  const annotations = tool.annotations ?? {}
  const flags: string[] = []
  if (annotations.readOnlyHint) flags.push(t('tools.annotations.readOnly'))
  if (annotations.destructiveHint) flags.push(t('tools.annotations.destructive'))
  if (annotations.openWorldHint) flags.push(t('tools.annotations.openWorld'))
  return (
    <>
      {flags.length > 0 ? (
        <div className="mt-2 flex flex-wrap gap-1.5">
          {flags.map(flag => (
            <span
              key={flag}
              className="rounded-full border border-border px-1.5 py-0.5 text-[10px] text-muted-fg"
            >
              {flag}
            </span>
          ))}
        </div>
      ) : null}
      <pre className="mt-2 max-h-64 overflow-auto rounded-[8px] border border-border bg-muted px-2.5 py-2 font-mono text-[11px] leading-relaxed text-foreground">
        {text}
      </pre>
    </>
  )
}
