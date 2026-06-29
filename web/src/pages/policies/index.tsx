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
import { translate, useI18n } from '@/lib/i18n'

const ACTIONS: Array<{ value: AssistantApprovalPolicy['action']; label: string; hint: string }> = [
  { value: 'allow', label: 'policies.action.allow', hint: 'policies.actionHint.allow' },
  { value: 'ask', label: 'policies.action.ask', hint: 'policies.actionHint.ask' },
  { value: 'deny', label: 'policies.action.deny', hint: 'policies.actionHint.deny' },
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
  if (action === 'allow') return translate('policies.action.allow')
  if (action === 'deny') return translate('policies.action.deny')
  return translate('policies.action.ask')
}

function conditionSummary(policy: AssistantApprovalPolicy): string {
  const parts: string[] = []
  if (policy.kinds?.length) {
    parts.push(translate('policies.condition.kinds', { value: policy.kinds.join(',') }))
  }
  if (policy.tools?.length) {
    parts.push(translate('policies.condition.tools', { value: policy.tools.join(',') }))
  }
  if (policy.risk_levels?.length) {
    parts.push(translate('policies.condition.risk', { value: policy.risk_levels.join(',') }))
  }
  if (policy.command_patterns?.length) {
    parts.push(translate('policies.condition.command', { value: policy.command_patterns.join(' | ') }))
  }
  if (policy.path_prefixes?.length) {
    parts.push(translate('policies.condition.path', { value: policy.path_prefixes.join(',') }))
  }
  if (policy.host_patterns?.length) {
    parts.push(translate('policies.condition.host', { value: policy.host_patterns.join(',') }))
  }
  return parts.join(' · ') || '—'
}

export function PoliciesPage() {
  const { t } = useI18n()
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
      toast.success(t('policies.toast.saved'))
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
    onError: error => toast.error(t('policies.toast.saveFailed', { error: errorText(error) })),
  })

  const deleteMutation = useMutation({
    mutationFn: (id: string) => api.deleteAssistantApprovalPolicy(id),
    onSuccess: () => {
      toast.success(t('policies.toast.deleted'))
      void queryClient.invalidateQueries({ queryKey: ['assistant-approval-policies'] })
    },
    onError: error => toast.error(t('policies.toast.deleteFailed', { error: errorText(error) })),
  })

  const policies = listQuery.data?.policies ?? []
  const activeAction = ACTIONS.find(item => item.value === action)

  const handleDelete = async (policy: AssistantApprovalPolicy) => {
    if (!policy.id) return
    const ok = await confirm({
      title: t('policies.delete.title'),
      message: t('policies.delete.message', { name: policy.name || policy.id }),
      confirmText: t('policies.delete.confirm'),
      danger: true,
    })
    if (ok) deleteMutation.mutate(policy.id)
  }

  return (
    <div className="flex flex-col gap-4">
      <Panel>
        <PanelHead
          title={t('policies.form.title')}
          subtitle={t('policies.form.subtitle', { mode: listQuery.data?.mode ?? '—' })}
        />
        <div className="flex flex-col gap-3 p-4">
          <div className="grid gap-3 sm:grid-cols-4">
            <Field label={t('policies.field.name')}>
              <input
                className="input"
                value={name}
                placeholder={t('policies.field.namePlaceholder')}
                onChange={event => setName(event.target.value)}
              />
            </Field>
            <Field label={t('policies.field.action')} hint={activeAction ? t(activeAction.hint) : undefined}>
              <select
                className="select"
                value={action}
                onChange={event => setAction(event.target.value as AssistantApprovalPolicy['action'])}
              >
                {ACTIONS.map(item => (
                  <option key={item.value} value={item.value}>
                    {t(item.label)}
                  </option>
                ))}
              </select>
            </Field>
            <Field label={t('policies.field.priority')} hint={t('policies.field.priorityHint')}>
              <input
                className="input"
                type="number"
                value={priority}
                onChange={event => setPriority(event.target.value)}
              />
            </Field>
            <Field label={t('policies.field.status')}>
              <label className="flex h-9 items-center gap-2 text-sm text-muted-fg">
                <input
                  type="checkbox"
                  checked={enabled}
                  onChange={event => setEnabled(event.target.checked)}
                />
                {t('policies.field.enabled')}
              </label>
            </Field>
          </div>

          <div className="grid gap-3 sm:grid-cols-2">
            <Field label={t('policies.field.tools')} hint={t('policies.field.toolsHint')}>
              <input
                className="input mono"
                value={tools}
                placeholder="stress_run,shell_*"
                onChange={event => setTools(event.target.value)}
              />
            </Field>
            <Field label={t('policies.field.kinds')} hint="browser_host / tool">
              <input
                className="input mono"
                value={kinds}
                placeholder="tool"
                onChange={event => setKinds(event.target.value)}
              />
            </Field>
            <Field label={t('policies.field.risk')} hint="low / medium / high">
              <input
                className="input mono"
                value={riskLevels}
                placeholder="low,medium"
                onChange={event => setRiskLevels(event.target.value)}
              />
            </Field>
            <Field label={t('policies.field.hosts')} hint={t('policies.field.hostsHint')}>
              <input
                className="input mono"
                value={hostPatterns}
                placeholder="*.example.com"
                onChange={event => setHostPatterns(event.target.value)}
              />
            </Field>
            <Field label={t('policies.field.paths')} hint={t('policies.field.pathsHint')}>
              <input
                className="input mono"
                value={pathPrefixes}
                placeholder="/tmp,/workspace"
                onChange={event => setPathPrefixes(event.target.value)}
              />
            </Field>
            <Field label={t('policies.field.commands')} hint={t('policies.field.commandsHint')}>
              <input
                className="input mono"
                value={commandPatterns}
                placeholder="^curl\\s+.*"
                onChange={event => setCommandPatterns(event.target.value)}
              />
            </Field>
          </div>

          <Field label={t('policies.field.reason')} hint={t('policies.field.reasonHint')}>
            <input
              className="input"
              value={reason}
              placeholder={t('policies.field.reasonPlaceholder')}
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
              {saveMutation.isPending ? t('policies.form.saving') : t('policies.form.save')}
            </button>
          </div>
        </div>
      </Panel>

      <Panel>
        <PanelHead title={t('policies.list.title')} subtitle={t('policies.list.subtitle')} />
        {listQuery.isPending ? (
          <TableSkeleton rows={3} />
        ) : listQuery.isError ? (
          <EmptyState
            icon="!"
            title={t('policies.list.loadFailed')}
            hint={errorText(listQuery.error)}
            action={
              <button type="button" className="btn btn-sm" onClick={() => void listQuery.refetch()}>
                {t('policies.list.reload')}
              </button>
            }
          />
        ) : policies.length === 0 ? (
          <EmptyState
            icon="⚖"
            title={t('policies.list.emptyTitle')}
            hint={t('policies.list.emptyHint')}
          />
        ) : (
          <div className="overflow-x-auto">
            <table className="gs-table">
              <thead>
                <tr>
                  <th>{t('policies.col.policy')}</th>
                  <th>{t('policies.col.action')}</th>
                  <th>{t('policies.col.priority')}</th>
                  <th>{t('policies.col.status')}</th>
                  <th>{t('policies.col.conditions')}</th>
                  <th>{t('policies.col.reason')}</th>
                  <th className="cell-actions">{t('policies.col.actions')}</th>
                </tr>
              </thead>
              <tbody>
                {policies.map(policy => (
                  <tr key={policy.id}>
                    <td>
                      <div className="flex flex-col">
                        <span className="font-medium">{policy.name || t('policies.unnamed')}</span>
                        <span className="mono text-[11px] text-subtle">{policy.id}</span>
                      </div>
                    </td>
                    <td>
                      <StatusBadge tone={actionTone(policy.action)}>{actionLabel(policy.action)}</StatusBadge>
                    </td>
                    <td className="cell-num">{policy.priority ?? 0}</td>
                    <td>
                      <StatusBadge tone={policy.enabled ? 'good' : 'muted'}>
                        {policy.enabled ? t('policies.enabled') : t('policies.disabled')}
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
                        <IconTrash size={12} stroke={1.8} /> {t('policies.delete.action')}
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
