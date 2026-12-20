/**
 * 子 Agent 角色管理
 *
 * 内置 explore / coder / reviewer / ops 可修改、可复制但不可删除；
 * 自定义角色可配置工具白名单、模型通道、技能、步数、超时与 token 预算。
 * 列表优先展示，新建与编辑统一走右侧抽屉，避免空表单长期占屏。
 */
import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { IconCopy, IconPlus, IconTrash } from '@tabler/icons-react'
import { toast } from 'sonner'
import { useConfirm } from '@/components/confirm'
import { Drawer } from '@/components/drawer'
import { EmptyState, Field, Panel, PanelHead, StatusBadge, TableSkeleton } from '@/components/ui'
import { api, errorText, type AssistantAgentRole } from '@/lib/api'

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
type EditorMode = 'create' | 'edit'

function roleToForm(role: AssistantAgentRole): RoleForm {
  return {
    name: role.name,
    title: role.title,
    description: role.description,
    systemPrompt: role.system_prompt ?? '',
    tools: (role.tools ?? []).join(', '),
    model: role.model ?? '',
    skills: (role.skills ?? []).join(', '),
    maxSteps: String(role.max_steps || 12),
    timeoutSeconds: String(role.timeout_seconds ?? 0),
    tokenBudget: String(role.token_budget ?? 0),
  }
}

export function AgentsPage() {
  const queryClient = useQueryClient()
  const confirm = useConfirm()
  const listQuery = useQuery({ queryKey: ['assistant-agents'], queryFn: api.assistantAgents })
  const [form, setForm] = useState<RoleForm>(EMPTY_FORM)
  const [editingBuiltin, setEditingBuiltin] = useState(false)
  const [editorOpen, setEditorOpen] = useState(false)
  const [editorMode, setEditorMode] = useState<EditorMode>('create')

  const patch = (key: keyof RoleForm, value: string) => setForm(prev => ({ ...prev, [key]: value }))

  const closeEditor = () => setEditorOpen(false)

  const openCreate = () => {
    setForm(EMPTY_FORM)
    setEditingBuiltin(false)
    setEditorMode('create')
    setEditorOpen(true)
  }

  const saveMutation = useMutation({
    mutationFn: () =>
      api.saveAssistantAgent({
        name: form.name.trim(),
        title: form.title.trim(),
        description: form.description.trim(),
        system_prompt: form.systemPrompt.trim(),
        tools: splitList(form.tools),
        model: form.model.trim(),
        skills: splitList(form.skills),
        max_steps: Number(form.maxSteps) || 0,
        timeout_seconds: Number(form.timeoutSeconds) || 0,
        token_budget: Number(form.tokenBudget) || 0,
      }),
    onSuccess: () => {
      toast.success('角色已保存')
      setForm(EMPTY_FORM)
      setEditingBuiltin(false)
      setEditorOpen(false)
      void queryClient.invalidateQueries({ queryKey: ['assistant-agents'] })
    },
    onError: error => toast.error(`保存失败：${errorText(error)}`),
  })

  const copyMutation = useMutation({
    mutationFn: ({ source, name }: { source: string; name: string }) => api.copyAssistantAgent(source, name),
    onSuccess: result => {
      toast.success(`已复制为 ${result.agent.name}`)
      setForm(roleToForm(result.agent))
      setEditingBuiltin(false)
      setEditorMode('edit')
      setEditorOpen(true)
      void queryClient.invalidateQueries({ queryKey: ['assistant-agents'] })
    },
    onError: error => toast.error(`复制失败：${errorText(error)}`),
  })

  const deleteMutation = useMutation({
    mutationFn: (name: string) => api.deleteAssistantAgent(name),
    onSuccess: () => {
      toast.success('角色已删除')
      void queryClient.invalidateQueries({ queryKey: ['assistant-agents'] })
    },
    onError: error => toast.error(`删除失败：${errorText(error)}`),
  })

  const agents = listQuery.data?.agents ?? []

  const handleEdit = (role: AssistantAgentRole) => {
    setForm(roleToForm(role))
    setEditingBuiltin(Boolean(role.builtin))
    setEditorMode('edit')
    setEditorOpen(true)
  }

  const handleCopy = (role: AssistantAgentRole) => {
    copyMutation.mutate({ source: role.name, name: `${role.name}-copy` })
  }

  const handleDelete = async (role: AssistantAgentRole) => {
    const ok = await confirm({
      title: '删除角色',
      message: `确定删除自定义角色「${role.title || role.name}」吗？`,
      confirmText: '删除',
      danger: true,
    })
    if (ok) deleteMutation.mutate(role.name)
  }

  const editorTitle =
    editorMode === 'create'
      ? '新建角色'
      : editingBuiltin
        ? `编辑内置角色：${form.name}`
        : `编辑角色：${form.title || form.name}`

  return (
    <div className="flex flex-col gap-4">
      <Panel>
        <PanelHead
          title="角色列表"
          subtitle="内置角色作为默认能力，自定义角色保存后可直接在助手输入框点名派发"
          actions={
            <button type="button" className="btn btn-sm btn-primary" onClick={openCreate}>
              <IconPlus size={14} stroke={1.8} />
              新建角色
            </button>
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
                {agents.map(role => (
                  <tr key={role.name}>
                    <td>
                      <div className="flex flex-col">
                        <span className="font-medium">{role.title || role.name}</span>
                        <span className="mono text-[11px] text-subtle">{role.name}</span>
                        {role.description ? (
                          <span className="text-[12px] text-muted-fg">{role.description}</span>
                        ) : null}
                      </div>
                    </td>
                    <td>
                      <StatusBadge tone={role.builtin ? 'info' : 'good'}>
                        {role.builtin ? '内置' : '自定义'}
                      </StatusBadge>
                    </td>
                    <td className="cell-muted max-w-[260px] break-words">
                      {role.tools?.length ? role.tools.join(', ') : '继承全部'}
                    </td>
                    <td className="cell-muted max-w-[200px] break-words">
                      <div>模型：{role.model || '默认'}</div>
                      <div>技能：{role.skills?.length ? role.skills.join(', ') : '—'}</div>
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
                          disabled={copyMutation.isPending}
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
        subtitle="内置角色可修改、可复制但不可删除；角色配置保存后下一轮对话立即生效"
        onClose={closeEditor}
        footer={
          <>
            <button type="button" className="btn btn-sm" onClick={closeEditor}>
              取消
            </button>
            <button
              type="button"
              className="btn btn-sm btn-primary ml-auto"
              disabled={saveMutation.isPending}
              onClick={() => saveMutation.mutate()}
            >
              {saveMutation.isPending ? '保存中…' : '保存角色'}
            </button>
          </>
        }
      >
        <div className="flex flex-col gap-4">
          <div className="grid gap-3 sm:grid-cols-3">
            <Field label="角色名" hint="小写字母、数字与连字符，模型通过 task(role=...) 引用">
              <input
                className="input mono"
                value={form.name}
                placeholder="sql-audit"
                disabled={editingBuiltin}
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

          <Field label="系统提示词" hint="角色执行时作为 system 消息注入，写清职责、步骤与输出格式">
            <textarea
              className="input mono min-h-[120px]"
              value={form.systemPrompt}
              placeholder="你是……先……再……结论必须带文件路径与证据"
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
            <Field label="最大步数" hint="0 表示使用默认值 14">
              <input
                className="input"
                type="number"
                value={form.maxSteps}
                onChange={event => patch('maxSteps', event.target.value)}
              />
            </Field>
            <Field label="超时秒数" hint="0 表示默认 180 秒，上限 600">
              <input
                className="input"
                type="number"
                value={form.timeoutSeconds}
                onChange={event => patch('timeoutSeconds', event.target.value)}
              />
            </Field>
            <Field label="Token 预算" hint="0 表示不限制">
              <input
                className="input"
                type="number"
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
