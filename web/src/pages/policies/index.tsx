/**
 * 审批策略管理
 *
 * 规则按工具、命令正则、路径前缀、域名与风险级别决定 allow / deny / ask；
 * 命中规则直接生效，未命中时回落到「工具审批模式」的默认行为
 */
import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { IconTrash } from '@tabler/icons-react'
import { toast } from 'sonner'
import { useConfirm } from '@/components/confirm'
import { EmptyState, Field, Panel, PanelHead, StatusBadge, TableSkeleton } from '@/components/ui'
import { api, errorText, type AssistantApprovalPolicy } from '@/lib/api'

const ACTIONS: Array<{ value: AssistantApprovalPolicy['action']; label: string; hint: string }> = [
  { value: 'allow', label: '允许', hint: '命中后直接放行，不弹授权卡片' },
  { value: 'ask', label: '询问', hint: '命中后弹授权卡片等待确认' },
  { value: 'deny', label: '拒绝', hint: '命中后直接拒绝执行' },
]

function splitList(raw: string): string[] {
  return raw
    .split(/[,，\n]/)
    .map(item => item.trim())
    .filter(Boolean)
}

function actionTone(action: string): 'good' | 'bad' | 'warn' {
  if (action === 'allow') return 'good'
  if (action === 'deny') return 'bad'
  return 'warn'
}

function actionLabel(action: string): string {
  if (action === 'allow') return '允许'
  if (action === 'deny') return '拒绝'
  return '询问'
}

function conditionSummary(policy: AssistantApprovalPolicy): string {
  const parts: string[] = []
  if (policy.kinds?.length) parts.push(`类型 ${policy.kinds.join(',')}`)
  if (policy.tools?.length) parts.push(`工具 ${policy.tools.join(',')}`)
  if (policy.risk_levels?.length) parts.push(`风险 ${policy.risk_levels.join(',')}`)
  if (policy.command_patterns?.length) parts.push(`命令 ${policy.command_patterns.join(' | ')}`)
  if (policy.path_prefixes?.length) parts.push(`路径 ${policy.path_prefixes.join(',')}`)
  if (policy.host_patterns?.length) parts.push(`域名 ${policy.host_patterns.join(',')}`)
  return parts.join(' · ') || '—'
}

export function PoliciesPage() {
  const queryClient = useQueryClient()
  const confirm = useConfirm()
  const listQuery = useQuery({
    queryKey: ['assistant-approval-policies'],
    queryFn: api.assistantApprovalPolicies,
  })

  const [name, setName] = useState('')
  const [action, setAction] = useState<AssistantApprovalPolicy['action']>('allow')
  const [priority, setPriority] = useState('0')
  const [enabled, setEnabled] = useState(true)
  const [tools, setTools] = useState('')
  const [kinds, setKinds] = useState('')
  const [riskLevels, setRiskLevels] = useState('')
  const [commandPatterns, setCommandPatterns] = useState('')
  const [pathPrefixes, setPathPrefixes] = useState('')
  const [hostPatterns, setHostPatterns] = useState('')
  const [reason, setReason] = useState('')

  const saveMutation = useMutation({
    mutationFn: () =>
      api.saveAssistantApprovalPolicy({
        name: name.trim() || undefined,
        action,
        priority: Number(priority) || 0,
        enabled,
        kinds: splitList(kinds),
        tools: splitList(tools),
        risk_levels: splitList(riskLevels),
        command_patterns: splitList(commandPatterns),
        path_prefixes: splitList(pathPrefixes),
        host_patterns: splitList(hostPatterns),
        reason: reason.trim() || undefined,
      }),
    onSuccess: () => {
      toast.success('审批策略已保存')
      setName('')
      setTools('')
      setKinds('')
      setRiskLevels('')
      setCommandPatterns('')
      setPathPrefixes('')
      setHostPatterns('')
      setReason('')
      void queryClient.invalidateQueries({ queryKey: ['assistant-approval-policies'] })
    },
    onError: error => toast.error(`保存失败：${errorText(error)}`),
  })

  const deleteMutation = useMutation({
    mutationFn: (id: string) => api.deleteAssistantApprovalPolicy(id),
    onSuccess: () => {
      toast.success('策略已删除')
      void queryClient.invalidateQueries({ queryKey: ['assistant-approval-policies'] })
    },
    onError: error => toast.error(`删除失败：${errorText(error)}`),
  })

  const policies = listQuery.data?.policies ?? []

  const handleDelete = async (policy: AssistantApprovalPolicy) => {
    if (!policy.id) return
    const ok = await confirm({
      title: '删除审批策略',
      message: `确定删除策略「${policy.name || policy.id}」吗？`,
      confirmText: '删除',
      danger: true,
    })
    if (ok) deleteMutation.mutate(policy.id)
  }

  return (
    <div className="flex flex-col gap-4">
      <Panel>
        <PanelHead
          title="新增策略"
          subtitle={`当前审批模式：${listQuery.data?.mode ?? '—'} · 命中策略优先于默认模式`}
        />
        <div className="flex flex-col gap-3 p-4">
          <div className="grid gap-3 sm:grid-cols-4">
            <Field label="策略名称">
              <input
                className="input"
                value={name}
                placeholder="如 允许只读查询"
                onChange={event => setName(event.target.value)}
              />
            </Field>
            <Field label="动作" hint={ACTIONS.find(item => item.value === action)?.hint}>
              <select
                className="select"
                value={action}
                onChange={event => setAction(event.target.value as AssistantApprovalPolicy['action'])}
              >
                {ACTIONS.map(item => (
                  <option key={item.value} value={item.value}>
                    {item.label}
                  </option>
                ))}
              </select>
            </Field>
            <Field label="优先级" hint="数值越大越先匹配">
              <input
                className="input"
                type="number"
                value={priority}
                onChange={event => setPriority(event.target.value)}
              />
            </Field>
            <Field label="状态">
              <label className="flex h-9 items-center gap-2 text-sm text-muted-fg">
                <input
                  type="checkbox"
                  checked={enabled}
                  onChange={event => setEnabled(event.target.checked)}
                />
                启用策略
              </label>
            </Field>
          </div>

          <div className="grid gap-3 sm:grid-cols-2">
            <Field label="工具名" hint="逗号分隔，支持前缀通配如 shell_*">
              <input
                className="input mono"
                value={tools}
                placeholder="stress_run,shell_*"
                onChange={event => setTools(event.target.value)}
              />
            </Field>
            <Field label="类型" hint="browser_host / tool">
              <input
                className="input mono"
                value={kinds}
                placeholder="tool"
                onChange={event => setKinds(event.target.value)}
              />
            </Field>
            <Field label="风险级别" hint="low / medium / high">
              <input
                className="input mono"
                value={riskLevels}
                placeholder="low,medium"
                onChange={event => setRiskLevels(event.target.value)}
              />
            </Field>
            <Field label="域名" hint="支持 *.example.com 与 *">
              <input
                className="input mono"
                value={hostPatterns}
                placeholder="*.example.com"
                onChange={event => setHostPatterns(event.target.value)}
              />
            </Field>
            <Field label="路径前缀" hint="逗号分隔">
              <input
                className="input mono"
                value={pathPrefixes}
                placeholder="/tmp,/workspace"
                onChange={event => setPathPrefixes(event.target.value)}
              />
            </Field>
            <Field label="命令正则" hint="逗号分隔，按正则匹配命令文本">
              <input
                className="input mono"
                value={commandPatterns}
                placeholder="^curl\\s+.*"
                onChange={event => setCommandPatterns(event.target.value)}
              />
            </Field>
          </div>

          <Field label="命中说明" hint="命中策略时展示给模型与用户的原因">
            <input
              className="input"
              value={reason}
              placeholder="只读查询已放行"
              onChange={event => setReason(event.target.value)}
            />
          </Field>

          <div className="flex justify-end">
            <button
              type="button"
              className="btn btn-sm btn-primary"
              disabled={saveMutation.isPending}
              onClick={() => saveMutation.mutate()}
            >
              {saveMutation.isPending ? '保存中…' : '保存策略'}
            </button>
          </div>
        </div>
      </Panel>

      <Panel>
        <PanelHead title="策略列表" subtitle="按优先级从高到低匹配，首条命中的策略生效" />
        {listQuery.isPending ? (
          <TableSkeleton rows={3} />
        ) : listQuery.isError ? (
          <EmptyState
            icon="!"
            title="加载策略失败"
            hint={errorText(listQuery.error)}
            action={
              <button type="button" className="btn btn-sm" onClick={() => void listQuery.refetch()}>
                重新加载
              </button>
            }
          />
        ) : policies.length === 0 ? (
          <EmptyState icon="⚖" title="还没有审批策略" hint="在上方新增规则，命中后自动决定放行、询问或拒绝" />
        ) : (
          <div className="overflow-x-auto">
            <table className="gs-table">
              <thead>
                <tr>
                  <th>策略</th>
                  <th>动作</th>
                  <th>优先级</th>
                  <th>状态</th>
                  <th>匹配条件</th>
                  <th>说明</th>
                  <th className="cell-actions">操作</th>
                </tr>
              </thead>
              <tbody>
                {policies.map(policy => (
                  <tr key={policy.id}>
                    <td>
                      <div className="flex flex-col">
                        <span className="font-medium">{policy.name || '未命名策略'}</span>
                        <span className="mono text-[11px] text-subtle">{policy.id}</span>
                      </div>
                    </td>
                    <td>
                      <StatusBadge tone={actionTone(policy.action)}>{actionLabel(policy.action)}</StatusBadge>
                    </td>
                    <td className="cell-num">{policy.priority ?? 0}</td>
                    <td>
                      <StatusBadge tone={policy.enabled ? 'good' : 'muted'}>
                        {policy.enabled ? '启用' : '停用'}
                      </StatusBadge>
                    </td>
                    <td className="cell-muted max-w-[360px] break-words">{conditionSummary(policy)}</td>
                    <td className="cell-muted">{policy.reason || '—'}</td>
                    <td className="cell-actions">
                      <button
                        type="button"
                        className="btn btn-xs btn-ghost text-danger"
                        onClick={() => void handleDelete(policy)}
                      >
                        <IconTrash size={12} stroke={1.8} /> 删除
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
