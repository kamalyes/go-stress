/**
 * 子 Agent 角色管理
 *
 * 内置 explore / coder / reviewer / ops 可修改、可复制但不可删除；
 * 自定义角色可配置工具白名单、模型通道、技能、步数、超时与 token 预算。
 * 列表优先展示，新建 / 编辑 / 复制统一走右侧抽屉，提交前做与后端一致的前端校验。
 */
import { useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { IconCopy, IconPlus, IconSearch, IconTrash } from '@tabler/icons-react'
import { toast } from 'sonner'
import { useConfirm } from '@/components/confirm'
import { Drawer } from '@/components/drawer'
import { EmptyState, Field, Panel, PanelHead, StatusBadge, TableSkeleton } from '@/components/ui'
import { api, errorText, type AssistantAgentRole } from '@/lib/api'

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
  const queryClient = useQueryClient()
  const confirm = useConfirm()
  const listQuery = useQuery({ queryKey: ['assistant-agents'], queryFn: api.assistantAgents })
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
        title: '放弃修改',
        message: '抽屉里还有未保存的修改，确定关闭吗？',
        confirmText: '放弃修改',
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
        ? '角色名只允许小写字母、数字与连字符，长度 1-32'
        : nameConflict
          ? `角色 ${name} 已存在，换个名字`
          : '',
      systemPrompt: form.systemPrompt.trim() === '' ? '系统提示词不能为空' : '',
      maxSteps: !Number.isFinite(maxSteps) || maxSteps < 0 || maxSteps > 64 ? '最大步数范围 0-64' : '',
      timeoutSeconds: !Number.isFinite(timeout) || timeout < 0 || timeout > 600 ? '超时范围 0-600 秒' : '',
      tokenBudget: !Number.isFinite(budget) || budget < 0 ? 'token 预算不能为负数' : '',
    }
  }, [existingNames, editorMode, form])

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
      toast.success(`角色 ${result.agent.name} 已保存`)
      setEditorOpen(false)
      setForm(EMPTY_FORM)
      setBaseline(JSON.stringify(EMPTY_FORM))
      void queryClient.invalidateQueries({ queryKey: ['assistant-agents'] })
    },
    onError: error => toast.error(`保存失败：${errorText(error)}`),
  })

  const deleteMutation = useMutation({
    mutationFn: (name: string) => api.deleteAssistantAgent(name),
    onSuccess: () => {
      toast.success('角色已删除')
      void queryClient.invalidateQueries({ queryKey: ['assistant-agents'] })
    },
    onError: error => toast.error(`删除失败：${errorText(error)}`),
  })

  const handleDelete = async (role: AssistantAgentRole) => {
    const ok = await confirm({
      title: '删除角色',
      message: `确定删除自定义角色「${role.title || role.name}」吗？`,
      confirmText: '删除',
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
      ? '新建角色'
      : editorMode === 'copy'
        ? `复制角色：${form.name}`
        : `编辑角色：${form.title || form.name}`

  const editorSubtitle =
    editorMode === 'edit'
      ? '角色名创建后不可修改；保存后下一轮对话立即生效'
      : '角色名用于 task(role=...) 引用；保存后下一轮对话立即生效'

  return (
    <div className="flex flex-col gap-4">
      <Panel>
        <PanelHead
          title="角色列表"
          subtitle={
            keyword.trim()
              ? `匹配 ${filteredAgents.length} / ${agents.length} 个角色`
              : `内置 ${builtinCount} 个 · 自定义 ${agents.length - builtinCount} 个`
          }
          actions={
            <div className="flex items-center gap-2">
              <SmartSearchInput value={keyword} onChange={setKeyword} />
              <button type="button" className="btn btn-sm btn-primary" onClick={openCreate}>
                <IconPlus size={14} stroke={1.8} />
                新建角色
              </button>
            </div>
          }
        />
        {listQuery.isPending ? (
          <TableSkeleton rows={4} />
        ) : listQuery.isError ? (
          <EmptyState
            icon="!"
            title="加载角色失败"
            hint={errorText(listQuery.error)}
            action={
              <button type="button" className="btn btn-sm" onClick={() => void listQuery.refetch()}>
                重新加载
              </button>
            }
          />
        ) : agents.length === 0 ? (
          <EmptyState
            icon="🤖"
            title="还没有角色"
            hint="点击右上角「新建角色」，或从内置角色复制一份再修改"
            action={
              <button type="button" className="btn btn-sm btn-primary" onClick={openCreate}>
                <IconPlus size={14} stroke={1.8} />
                新建角色
              </button>
            }
          />
        ) : filteredAgents.length === 0 ? (
          <EmptyState
            icon="🔍"
            title="没有匹配的角色"
            hint={`没有找到包含「${keyword.trim()}」的角色`}
            action={
              <button type="button" className="btn btn-sm" onClick={() => setKeyword('')}>
                清空搜索
              </button>
            }
          />
        ) : (
          <div className="overflow-x-auto">
            <table className="gs-table">
              <thead>
                <tr>
                  <th>角色</th>
                  <th>来源</th>
                  <th>工具白名单</th>
                  <th>模型 / 技能</th>
                  <th>步数 / 超时 / 预算</th>
                  <th className="cell-actions">操作</th>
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
                        {role.builtin ? '内置' : '自定义'}
                      </StatusBadge>
                    </td>
                    <td className="cell-muted">
                      {role.tools?.length ? (
                        <div
                          className="flex max-w-[220px] items-center gap-1.5"
                          title={role.tools.join(', ')}
                        >
                          <span className="min-w-0 flex-1 truncate">{role.tools.join(', ')}</span>
                          <span className="shrink-0 text-[11px] text-subtle">{role.tools.length} 个</span>
                        </div>
                      ) : (
                        '继承全部'
                      )}
                    </td>
                    <td className="cell-muted">
                      <div className="max-w-[180px]">
                        <div className="truncate" title={role.model || '默认'}>
                          模型：{role.model || '默认'}
                        </div>
                        <div
                          className="truncate"
                          title={role.skills?.length ? role.skills.join(', ') : '—'}
                        >
                          技能：{role.skills?.length ? role.skills.join(', ') : '—'}
                        </div>
                      </div>
                    </td>
                    <td className="cell-num">
                      {role.max_steps || '默认'} / {role.timeout_seconds || '默认'}s /{' '}
                      {role.token_budget || '不限'}
                    </td>
                    <td className="cell-actions">
                      <div className="flex items-center justify-end gap-1">
                        <button
                          type="button"
                          className="btn btn-xs btn-ghost"
                          onClick={() => handleEdit(role)}
                        >
                          编辑
                        </button>
                        <button
                          type="button"
                          className="btn btn-xs btn-ghost"
                          onClick={() => handleCopy(role)}
                        >
                          <IconCopy size={12} stroke={1.8} /> 复制
                        </button>
                        {role.builtin ? null : (
                          <button
                            type="button"
                            className="btn btn-xs btn-ghost text-danger"
                            onClick={() => void handleDelete(role)}
                          >
                            <IconTrash size={12} stroke={1.8} /> 删除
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
              取消
            </button>
            <button
              type="button"
              className="btn btn-sm btn-primary ml-auto"
              disabled={saveMutation.isPending || invalid}
              onClick={() => saveMutation.mutate()}
            >
              {saveMutation.isPending ? '保存中…' : '保存角色'}
            </button>
          </>
        }
      >
        <div className="flex flex-col gap-4">
          <div className="grid gap-3 sm:grid-cols-3">
            <Field
              label="角色名"
              required
              hint={
                validation.name ? (
                  <span className="text-danger">{validation.name}</span>
                ) : (
                  '小写字母、数字与连字符，创建后不可改名'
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
            <Field label="展示名">
              <input
                className="input"
                value={form.title}
                placeholder="SQL 审计"
                onChange={event => patch('title', event.target.value)}
              />
            </Field>
            <Field label="适用场景">
              <input
                className="input"
                value={form.description}
                placeholder="一句话说明这个角色适合做什么"
                onChange={event => patch('description', event.target.value)}
              />
            </Field>
          </div>

          <Field
            label="系统提示词"
            required
            hint={
              validation.systemPrompt ? (
                <span className="text-danger">{validation.systemPrompt}</span>
              ) : (
                '角色执行时作为 system 消息注入，写清职责、步骤与输出格式'
              )
            }
          >
            <textarea
              className="input mono min-h-[120px]"
              value={form.systemPrompt}
              placeholder="你是……先……再……结论必须带文件路径与证据"
              aria-invalid={Boolean(validation.systemPrompt)}
              onChange={event => patch('systemPrompt', event.target.value)}
            />
          </Field>

          <div className="grid gap-3 sm:grid-cols-3">
            <Field label="工具白名单" hint="逗号分隔，留空表示继承全部工具">
              <input
                className="input mono"
                value={form.tools}
                placeholder="workspace_read,workspace_grep,shell_run"
                onChange={event => patch('tools', event.target.value)}
              />
            </Field>
            <Field label="模型通道" hint="main / agent / embedding 或通道自定义角色">
              <input
                className="input mono"
                value={form.model}
                placeholder="agent"
                onChange={event => patch('model', event.target.value)}
              />
            </Field>
            <Field label="附加技能" hint="逗号分隔，只在该角色执行时注入">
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
              label="最大步数"
              hint={
                validation.maxSteps ? (
                  <span className="text-danger">{validation.maxSteps}</span>
                ) : (
                  '0 表示使用默认值 14，范围 0-64'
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
              label="超时秒数"
              hint={
                validation.timeoutSeconds ? (
                  <span className="text-danger">{validation.timeoutSeconds}</span>
                ) : (
                  '0 表示默认 180 秒，范围 0-600'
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
              label="Token 预算"
              hint={
                validation.tokenBudget ? (
                  <span className="text-danger">{validation.tokenBudget}</span>
                ) : (
                  '0 表示不限制'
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
        placeholder="搜索角色"
        onChange={event => onChange(event.target.value)}
      />
    </div>
  )
}
