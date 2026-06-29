/**
 * 子 Agent 角色管理
 *
 * 内置 explore / coder / reviewer / ops 可修改、可复制但不可删除；
 * 自定义角色可配置工具白名单、模型通道、技能、步数、超时与 token 预算。
 * 列表优先展示，新建 / 编辑 / 复制统一走右侧抽屉，提交前做与后端一致的前端校验。
 */
import { useCallback, useMemo, useRef, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { IconCopy, IconPlus, IconSearch, IconTrash } from '@tabler/icons-react'
import { toast } from 'sonner'
import { useConfirm } from '@/components/confirm'
import { Drawer } from '@/components/drawer'
import { EmptyState, Field, Panel, PanelHead, Segmented, StatusBadge, TableSkeleton } from '@/components/ui'
import { api, errorText, type AssistantAgentRole } from '@/lib/api'
import { useI18n } from '@/lib/i18n'
import { AgentMap } from './agent-map'

/** 与后端 validateRole 保持一致的角色名规则 */
const ROLE_NAME_RE = /^[a-z0-9][a-z0-9-]{0,31}$/

function splitList(raw: string): string[] {
  return raw
    .split(/[,，\n]/)
    .map(item => item.trim())
    .filter(Boolean)
}

const EMPTY_FORM = {
  name: '',
  title: '',
  description: '',
  systemPrompt: '',
  tools: '',
  model: '',
  skills: '',
  maxSteps: '12',
  timeoutSeconds: '180',
  tokenBudget: '0',
}

type RoleForm = typeof EMPTY_FORM
type EditorMode = 'create' | 'edit' | 'copy'

function roleToForm(role: AssistantAgentRole): RoleForm {
  return {
    name: role.name,
    title: role.title,
    description: role.description,
    systemPrompt: role.system_prompt ?? '',
    tools: (role.tools ?? []).join(', '),
    model: role.model ?? '',
    skills: (role.skills ?? []).join(', '),
    maxSteps: String(role.max_steps ?? 12),
    timeoutSeconds: String(role.timeout_seconds ?? 0),
    tokenBudget: String(role.token_budget ?? 0),
  }
}

/** 复制角色时生成不冲突的新名字；名字上限 32 字符，超长时截断原角色名 */
function suggestCopyName(source: string, existing: Set<string>): string {
  let candidate = `${source.slice(0, 32 - '-copy'.length)}-copy`
  let index = 2
  while (existing.has(candidate)) {
    const tag = `-copy-${index}`
    candidate = `${source.slice(0, 32 - tag.length)}${tag}`
    index++
  }
  return candidate
}

function parseBoundedInt(raw: string): number {
  const text = raw.trim()
  if (text === '') return 0
  const value = Number(text)
  return Number.isFinite(value) ? Math.trunc(value) : Number.NaN
}

export function AgentsPage() {
  const { t } = useI18n()
  const queryClient = useQueryClient()
  const confirm = useConfirm()
  const listQuery = useQuery({ queryKey: ['assistant-agents'], queryFn: api.assistantAgents })
  const [view, setView] = useState<'list' | 'map'>('list')
  const toolsQuery = useQuery({ queryKey: ['assistant-tools'], queryFn: api.assistantTools, enabled: view === 'map' })
  const [form, setForm] = useState<RoleForm>(EMPTY_FORM)
  const [baseline, setBaseline] = useState(() => JSON.stringify(EMPTY_FORM))
  const [editorMode, setEditorMode] = useState<EditorMode>('create')
  const [editorOpen, setEditorOpen] = useState(false)
  const [keyword, setKeyword] = useState('')

  const agents = useMemo(() => listQuery.data?.agents ?? [], [listQuery.data])
  const existingNames = useMemo(() => new Set(agents.map(agent => agent.name)), [agents])

  const patch = (key: keyof RoleForm, value: string) => setForm(prev => ({ ...prev, [key]: value }))

  const openEditor = (mode: EditorMode, nextForm: RoleForm) => {
    setForm(nextForm)
    setBaseline(JSON.stringify(nextForm))
    setEditorMode(mode)
    setEditorOpen(true)
  }

  const dirty = JSON.stringify(form) !== baseline

  const closeEditor = async () => {
    if (dirty) {
      const ok = await confirm({
        title: t('agents.confirmDiscard.title'),
        message: t('agents.confirmDiscard.message'),
        confirmText: t('agents.confirmDiscard.confirm'),
        danger: true,
      })
      if (!ok) return
    }
    setEditorOpen(false)
    setForm(EMPTY_FORM)
    setBaseline(JSON.stringify(EMPTY_FORM))
  }

  const openCreate = () => openEditor('create', EMPTY_FORM)

  const handleEdit = (role: AssistantAgentRole) => openEditor('edit', roleToForm(role))
  const editRef = useRef(handleEdit)
  editRef.current = handleEdit
  const openFromMap = useCallback((role: AssistantAgentRole) => editRef.current(role), [])

  const handleCopy = (role: AssistantAgentRole) =>
    openEditor('copy', {
      ...roleToForm(role),
      name: suggestCopyName(role.name, existingNames),
    })

  // 前端校验与后端 validateRole 对齐，避免等到接口报错才知道哪里不合法
  const validation = useMemo(() => {
    const name = form.name.trim().toLowerCase()
    const maxSteps = parseBoundedInt(form.maxSteps)
    const timeout = parseBoundedInt(form.timeoutSeconds)
    const budget = parseBoundedInt(form.tokenBudget)
    const nameConflict = editorMode !== 'edit' && existingNames.has(name)
    return {
      name: !ROLE_NAME_RE.test(name)
        ? t('agents.validation.nameInvalid')
        : nameConflict
          ? t('agents.validation.nameTaken', { name })
          : '',
      systemPrompt: form.systemPrompt.trim() === '' ? t('agents.validation.systemPromptRequired') : '',
      maxSteps: !Number.isFinite(maxSteps) || maxSteps < 0 || maxSteps > 64 ? t('agents.validation.maxSteps') : '',
      timeoutSeconds: !Number.isFinite(timeout) || timeout < 0 || timeout > 600 ? t('agents.validation.timeout') : '',
      tokenBudget: !Number.isFinite(budget) || budget < 0 ? t('agents.validation.tokenBudget') : '',
    }
  }, [existingNames, editorMode, form, t])

  const invalid = Object.values(validation).some(Boolean)

  const saveMutation = useMutation({
    mutationFn: () =>
      api.saveAssistantAgent({
        name: form.name.trim().toLowerCase(),
        title: form.title.trim(),
        description: form.description.trim(),
        system_prompt: form.systemPrompt.trim(),
        tools: splitList(form.tools),
        model: form.model.trim().toLowerCase(),
        skills: splitList(form.skills),
        max_steps: parseBoundedInt(form.maxSteps),
        timeout_seconds: parseBoundedInt(form.timeoutSeconds),
        token_budget: parseBoundedInt(form.tokenBudget),
      }),
    onSuccess: result => {
      toast.success(t('agents.toast.saved', { name: result.agent.name }))
      setEditorOpen(false)
      setForm(EMPTY_FORM)
      setBaseline(JSON.stringify(EMPTY_FORM))
      void queryClient.invalidateQueries({ queryKey: ['assistant-agents'] })
    },
    onError: error => toast.error(t('agents.toast.saveFailed', { error: errorText(error) })),
  })

  const deleteMutation = useMutation({
    mutationFn: (name: string) => api.deleteAssistantAgent(name),
    onSuccess: () => {
      toast.success(t('agents.toast.deleted'))
      void queryClient.invalidateQueries({ queryKey: ['assistant-agents'] })
    },
    onError: error => toast.error(t('agents.toast.deleteFailed', { error: errorText(error) })),
  })

  const handleDelete = async (role: AssistantAgentRole) => {
    const ok = await confirm({
      title: t('agents.delete.title'),
      message: t('agents.delete.message', { name: role.title || role.name }),
      confirmText: t('agents.delete.confirm'),
      danger: true,
    })
    if (ok) deleteMutation.mutate(role.name)
  }

  const builtinCount = agents.filter(agent => agent.builtin).length
  const filteredAgents = useMemo(() => {
    const query = keyword.trim().toLowerCase()
    if (!query) return agents
    return agents.filter(agent =>
      [agent.name, agent.title, agent.description, ...(agent.tools ?? []), ...(agent.skills ?? [])]
        .join(' ')
        .toLowerCase()
        .includes(query),
    )
  }, [agents, keyword])

  const editorTitle =
    editorMode === 'create'
      ? t('agents.editor.titleCreate')
      : editorMode === 'copy'
        ? t('agents.editor.titleCopy', { name: form.name })
        : t('agents.editor.titleEdit', { name: form.title || form.name })

  const editorSubtitle =
    editorMode === 'edit' ? t('agents.editor.subtitleEdit') : t('agents.editor.subtitleCreate')

  return (
    <div className="flex flex-col gap-4">
      <Panel>
        <PanelHead
          title={t('agents.list.title')}
          subtitle={
            keyword.trim()
              ? t('agents.list.matched', { matched: filteredAgents.length, total: agents.length })
              : t('agents.list.counts', { builtin: builtinCount, custom: agents.length - builtinCount })
          }
          actions={
            <div className="flex items-center gap-2">
              <Segmented
                options={[
                  { value: 'list', label: t('agents.view.list') },
                  { value: 'map', label: t('agents.view.map') },
                ]}
                value={view}
                onChange={setView}
              />
              <SmartSearchInput value={keyword} onChange={setKeyword} />
              <button type="button" className="btn btn-sm btn-primary" onClick={openCreate}>
                <IconPlus size={14} stroke={1.8} />
                {t('agents.list.create')}
              </button>
            </div>
          }
        />
        {listQuery.isPending ? (
          <TableSkeleton rows={4} />
        ) : listQuery.isError ? (
          <EmptyState
            icon="!"
            title={t('agents.list.loadFailed')}
            hint={errorText(listQuery.error)}
            action={
              <button type="button" className="btn btn-sm" onClick={() => void listQuery.refetch()}>
                {t('agents.list.reload')}
              </button>
            }
          />
        ) : agents.length === 0 ? (
          <EmptyState
            icon="🤖"
            title={t('agents.list.emptyTitle')}
            hint={t('agents.list.emptyHint')}
            action={
              <button type="button" className="btn btn-sm btn-primary" onClick={openCreate}>
                <IconPlus size={14} stroke={1.8} />
                {t('agents.list.create')}
              </button>
            }
          />
        ) : filteredAgents.length === 0 ? (
          <EmptyState
            icon="🔍"
            title={t('agents.list.noMatchTitle')}
            hint={t('agents.list.noMatchHint', { keyword: keyword.trim() })}
            action={
              <button type="button" className="btn btn-sm" onClick={() => setKeyword('')}>
                {t('agents.list.clearSearch')}
              </button>
            }
          />
        ) : view === 'map' ? (
          <AgentMap roles={filteredAgents} tools={toolsQuery.data?.tools ?? []} onOpen={openFromMap} />
        ) : (
          <div className="overflow-x-auto">
            <table className="gs-table">
              <thead>
                <tr>
                  <th>{t('agents.col.role')}</th>
                  <th>{t('agents.col.source')}</th>
                  <th>{t('agents.col.tools')}</th>
                  <th>{t('agents.col.modelSkills')}</th>
                  <th>{t('agents.col.limits')}</th>
                  <th className="cell-actions">{t('agents.col.actions')}</th>
                </tr>
              </thead>
              <tbody>
                {filteredAgents.map(role => (
                  <tr key={role.name}>
                    <td>
                      <div className="flex flex-col">
                        <span className="max-w-[240px] truncate font-medium" title={role.title || role.name}>
                          {role.title || role.name}
                        </span>
                        <span className="mono text-[11px] text-subtle">{role.name}</span>
                        {role.description ? (
                          <span className="max-w-[240px] truncate text-[12px] text-muted-fg" title={role.description}>
                            {role.description}
                          </span>
                        ) : null}
                      </div>
                    </td>
                    <td>
                      <StatusBadge tone={role.builtin ? 'info' : 'good'}>
                        {role.builtin ? t('agents.builtin') : t('agents.custom')}
                      </StatusBadge>
                    </td>
                    <td className="cell-muted">
                      {role.tools?.length ? (
                        <div
                          className="flex max-w-[220px] items-center gap-1.5"
                          title={role.tools.join(', ')}
                        >
                          <span className="min-w-0 flex-1 truncate">{role.tools.join(', ')}</span>
                          <span className="shrink-0 text-[11px] text-subtle">
                            {t('agents.toolCount', { count: role.tools.length })}
                          </span>
                        </div>
                      ) : (
                        t('agents.inheritAll')
                      )}
                    </td>
                    <td className="cell-muted">
                      <div className="max-w-[180px]">
                        <div className="truncate" title={role.model || t('agents.default')}>
                          {t('agents.modelLabel', { model: role.model || t('agents.default') })}
                        </div>
                        <div
                          className="truncate"
                          title={role.skills?.length ? role.skills.join(', ') : '—'}
                        >
                          {t('agents.skillsLabel', {
                            skills: role.skills?.length ? role.skills.join(', ') : '—',
                          })}
                        </div>
                      </div>
                    </td>
                    <td className="cell-num">
                      {role.max_steps || t('agents.default')} / {role.timeout_seconds || t('agents.default')}s /{' '}
                      {role.token_budget || t('agents.unlimited')}
                    </td>
                    <td className="cell-actions">
                      <div className="flex items-center justify-end gap-1">
                        <button
                          type="button"
                          className="btn btn-xs btn-ghost"
                          onClick={() => handleEdit(role)}
                        >
                          {t('agents.edit')}
                        </button>
                        <button
                          type="button"
                          className="btn btn-xs btn-ghost"
                          onClick={() => handleCopy(role)}
                        >
                          <IconCopy size={12} stroke={1.8} /> {t('agents.copy')}
                        </button>
                        {role.builtin ? null : (
                          <button
                            type="button"
                            className="btn btn-xs btn-ghost text-danger"
                            onClick={() => void handleDelete(role)}
                          >
                            <IconTrash size={12} stroke={1.8} /> {t('agents.delete')}
                          </button>
                        )}
                      </div>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </Panel>

      <Drawer
        open={editorOpen}
        width={760}
        title={editorTitle}
        subtitle={editorSubtitle}
        onClose={() => void closeEditor()}
        footer={
          <>
            <button type="button" className="btn btn-sm" onClick={() => void closeEditor()}>
              {t('agents.cancel')}
            </button>
            <button
              type="button"
              className="btn btn-sm btn-primary ml-auto"
              disabled={saveMutation.isPending || invalid}
              onClick={() => saveMutation.mutate()}
            >
              {saveMutation.isPending ? t('agents.saving') : t('agents.save')}
            </button>
          </>
        }
      >
        <div className="flex flex-col gap-4">
          <div className="grid gap-3 sm:grid-cols-3">
            <Field
              label={t('agents.field.name')}
              required
              hint={
                validation.name ? (
                  <span className="text-danger">{validation.name}</span>
                ) : (
                  t('agents.hint.name')
                )
              }
            >
              <input
                className="input mono"
                value={form.name}
                placeholder="sql-audit"
                disabled={editorMode === 'edit'}
                aria-invalid={Boolean(validation.name)}
                onChange={event => patch('name', event.target.value)}
              />
            </Field>
            <Field label={t('agents.field.title')}>
              <input
                className="input"
                value={form.title}
                placeholder={t('agents.placeholder.title')}
                onChange={event => patch('title', event.target.value)}
              />
            </Field>
            <Field label={t('agents.field.description')}>
              <input
                className="input"
                value={form.description}
                placeholder={t('agents.placeholder.description')}
                onChange={event => patch('description', event.target.value)}
              />
            </Field>
          </div>

          <Field
            label={t('agents.field.systemPrompt')}
            required
            hint={
              validation.systemPrompt ? (
                <span className="text-danger">{validation.systemPrompt}</span>
              ) : (
                t('agents.hint.systemPrompt')
              )
            }
          >
            <textarea
              className="input mono min-h-[120px]"
              value={form.systemPrompt}
              placeholder={t('agents.placeholder.systemPrompt')}
              aria-invalid={Boolean(validation.systemPrompt)}
              onChange={event => patch('systemPrompt', event.target.value)}
            />
          </Field>

          <div className="grid gap-3 sm:grid-cols-3">
            <Field label={t('agents.field.tools')} hint={t('agents.hint.tools')}>
              <input
                className="input mono"
                value={form.tools}
                placeholder="workspace_read,workspace_grep,shell_run"
                onChange={event => patch('tools', event.target.value)}
              />
            </Field>
            <Field label={t('agents.field.model')} hint={t('agents.hint.model')}>
              <input
                className="input mono"
                value={form.model}
                placeholder="agent"
                onChange={event => patch('model', event.target.value)}
              />
            </Field>
            <Field label={t('agents.field.skills')} hint={t('agents.hint.skills')}>
              <input
                className="input mono"
                value={form.skills}
                placeholder="report,debug"
                onChange={event => patch('skills', event.target.value)}
              />
            </Field>
          </div>

          <div className="grid gap-3 sm:grid-cols-3">
            <Field
              label={t('agents.field.maxSteps')}
              hint={
                validation.maxSteps ? (
                  <span className="text-danger">{validation.maxSteps}</span>
                ) : (
                  t('agents.hint.maxSteps')
                )
              }
            >
              <input
                className="input"
                type="number"
                min={0}
                max={64}
                value={form.maxSteps}
                onChange={event => patch('maxSteps', event.target.value)}
              />
            </Field>
            <Field
              label={t('agents.field.timeout')}
              hint={
                validation.timeoutSeconds ? (
                  <span className="text-danger">{validation.timeoutSeconds}</span>
                ) : (
                  t('agents.hint.timeout')
                )
              }
            >
              <input
                className="input"
                type="number"
                min={0}
                max={600}
                value={form.timeoutSeconds}
                onChange={event => patch('timeoutSeconds', event.target.value)}
              />
            </Field>
            <Field
              label={t('agents.field.tokenBudget')}
              hint={
                validation.tokenBudget ? (
                  <span className="text-danger">{validation.tokenBudget}</span>
                ) : (
                  t('agents.hint.tokenBudget')
                )
              }
            >
              <input
                className="input"
                type="number"
                min={0}
                value={form.tokenBudget}
                onChange={event => patch('tokenBudget', event.target.value)}
              />
            </Field>
          </div>
        </div>
      </Drawer>
    </div>
  )
}

/** 带搜索图标的轻量输入框；不引新依赖，直接复用现有 input 样式 */
function SmartSearchInput({ value, onChange }: { value: string; onChange: (value: string) => void }) {
  const { t } = useI18n()
  return (
    <div className="relative">
      <IconSearch
        size={14}
        stroke={1.8}
        className="pointer-events-none absolute left-2 top-1/2 -translate-y-1/2 text-subtle"
      />
      <input
        className="input h-7 w-44 pl-7 text-xs"
        value={value}
        placeholder={t('agents.placeholder.search')}
        onChange={event => onChange(event.target.value)}
      />
    </div>
  )
}
