/**
 * 运营与资产台：用例资产台账、接口资产图、证据回归库、出口回执、长稳断点与远程 MCP
 *
 * 一个页面覆盖阶段二的资产与治理能力，全部数据来自控制台内置接口
 */
import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'
import { useConfirm } from '@/components/confirm'
import { useI18n } from '@/lib/i18n'
import { formatDateTime } from '@/lib/format'
import { EmptyState, Field, Kpi, Panel, PanelHead, StatusBadge, TableSkeleton } from '@/components/ui'
import {
  api,
  errorText,
  type AssetGraphNode,
  type CaseAsset,
  type RegressionReplayResult,
  type UpdateCheckView,
  type UpdateDownloadView,
  type UpdateRecordView,
} from '@/lib/api'

type TabKey = 'assets' | 'graph' | 'regression' | 'egress' | 'mcp' | 'update'

const TABS: Array<{ key: TabKey; labelKey: string }> = [
  { key: 'assets', labelKey: 'operations.tab.assets' },
  { key: 'graph', labelKey: 'operations.tab.graph' },
  { key: 'regression', labelKey: 'operations.tab.regression' },
  { key: 'egress', labelKey: 'operations.tab.egress' },
  { key: 'mcp', labelKey: 'operations.tab.mcp' },
  { key: 'update', labelKey: 'operations.tab.update' },
]

function AssetsTab() {
  const { t } = useI18n()
  const queryClient = useQueryClient()
  const listQuery = useQuery({ queryKey: ['case-assets'], queryFn: () => api.listCaseAssets() })
  const [suite, setSuite] = useState('')
  const [csv, setCsv] = useState('')
  const assets = listQuery.data?.assets ?? []

  const updateMutation = useMutation({
    mutationFn: (asset: CaseAsset) =>
      api.updateCaseAsset(asset.id, {
        test_type: asset.test_type,
        priority: asset.priority,
        suite: asset.suite,
        review_status: asset.review_status,
        owner: asset.owner,
      }),
    onSuccess: () => {
      toast.success(t('operations.assets.updated'))
      void queryClient.invalidateQueries({ queryKey: ['case-assets'] })
    },
    onError: error => toast.error(t('operations.assets.updateFailed', { error: errorText(error) })),
  })

  const importMutation = useMutation({
    mutationFn: () => api.importCaseAssets(csv),
    onSuccess: result => {
      toast.success(
        t('operations.assets.imported', { imported: result.imported.length, skipped: result.errors.length }),
      )
      setCsv('')
      void queryClient.invalidateQueries({ queryKey: ['case-assets'] })
    },
    onError: error => toast.error(t('operations.assets.importFailed', { error: errorText(error) })),
  })

  const handleExport = async () => {
    try {
      const text = await api.exportCaseAssets()
      const blob = new Blob([text], { type: 'text/csv;charset=utf-8' })
      const url = URL.createObjectURL(blob)
      const anchor = document.createElement('a')
      anchor.href = url
      anchor.download = 'case-assets.csv'
      anchor.click()
      URL.revokeObjectURL(url)
    } catch (error) {
      toast.error(t('operations.assets.exportFailed', { error: errorText(error) }))
    }
  }

  const filtered = suite.trim()
    ? assets.filter(asset => (asset.suite ?? '').toLowerCase().includes(suite.trim().toLowerCase()))
    : assets

  return (
    <div className="flex flex-col gap-4">
      <Panel>
        <PanelHead
          title={t('operations.assets.listTitle')}
          subtitle={t('operations.assets.listSubtitle', { visible: filtered.length, total: assets.length })}
          actions={
            <div className="flex items-center gap-2">
              <input
                className="input h-8 w-36 text-xs"
                placeholder={t('operations.assets.suiteFilter')}
                value={suite}
                onChange={event => setSuite(event.target.value)}
              />
              <button className="btn btn-secondary h-8 text-xs" onClick={handleExport}>
                {t('operations.assets.exportCsv')}
              </button>
            </div>
          }
        />
        <div className="p-4">
          {listQuery.isLoading ? (
            <TableSkeleton rows={5} />
          ) : filtered.length === 0 ? (
            <EmptyState
              icon="◇"
              title={t('operations.assets.emptyTitle')}
              hint={t('operations.assets.emptyHint')}
            />
          ) : (
            <div className="overflow-auto">
              <table className="w-full text-left text-xs">
                <thead className="text-muted-fg">
                  <tr>
                    <th className="py-2 pr-3">{t('operations.assets.col.case')}</th>
                    <th className="py-2 pr-3">{t('operations.assets.col.testType')}</th>
                    <th className="py-2 pr-3">{t('operations.assets.col.priority')}</th>
                    <th className="py-2 pr-3">{t('operations.assets.col.suite')}</th>
                    <th className="py-2 pr-3">{t('operations.assets.col.reviewStatus')}</th>
                    <th className="py-2 pr-3">{t('operations.assets.col.owner')}</th>
                    <th className="py-2">{t('operations.assets.col.action')}</th>
                  </tr>
                </thead>
                <tbody>
                  {filtered.map(asset => (
                    <tr key={asset.id} className="border-t border-border">
                      <td className="max-w-[220px] truncate py-2 pr-3 text-foreground">{asset.name}</td>
                      <td className="py-2 pr-3">
                        <input
                          className="input h-7 w-24 text-xs"
                          value={asset.test_type ?? ''}
                          onChange={event =>
                            updateMutation.mutate({ ...asset, test_type: event.target.value })
                          }
                        />
                      </td>
                      <td className="py-2 pr-3">
                        <input
                          className="input h-7 w-14 text-xs"
                          value={asset.priority ?? ''}
                          onChange={event => updateMutation.mutate({ ...asset, priority: event.target.value })}
                        />
                      </td>
                      <td className="py-2 pr-3">
                        <input
                          className="input h-7 w-24 text-xs"
                          value={asset.suite ?? ''}
                          onChange={event => updateMutation.mutate({ ...asset, suite: event.target.value })}
                        />
                      </td>
                      <td className="py-2 pr-3">
                        <input
                          className="input h-7 w-24 text-xs"
                          value={asset.review_status ?? ''}
                          onChange={event =>
                            updateMutation.mutate({ ...asset, review_status: event.target.value })
                          }
                        />
                      </td>
                      <td className="py-2 pr-3">
                        <input
                          className="input h-7 w-24 text-xs"
                          value={asset.owner ?? ''}
                          onChange={event => updateMutation.mutate({ ...asset, owner: event.target.value })}
                        />
                      </td>
                      <td className="py-2 text-muted-fg">{asset.id}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          )}
        </div>
      </Panel>

      <Panel>
        <PanelHead title={t('operations.assets.importTitle')} subtitle={t('operations.assets.importHint')} />
        <div className="flex flex-col gap-3 p-4">
          <textarea
            className="input mono min-h-[100px] text-xs"
            value={csv}
            placeholder="id,name,description,test_type,priority,suite,review_status,owner,tags"
            onChange={event => setCsv(event.target.value)}
          />
          <button
            className="btn btn-primary self-start"
            disabled={!csv.trim() || importMutation.isPending}
            onClick={() => importMutation.mutate()}
          >
            {importMutation.isPending ? t('operations.assets.importing') : t('operations.assets.import')}
          </button>
        </div>
      </Panel>
    </div>
  )
}

function GraphTab() {
  const { t } = useI18n()
  const graphQuery = useQuery({ queryKey: ['asset-graph'], queryFn: api.assetGraph })
  const [kind, setKind] = useState<'all' | 'api' | 'case' | 'plan'>('all')
  const graph = graphQuery.data
  const nodes = (graph?.nodes ?? []).filter(node => kind === 'all' || node.kind === kind)
  const nodeMap = new Map<string, AssetGraphNode>((graph?.nodes ?? []).map(node => [node.id, node]))

  return (
    <div className="flex flex-col gap-4">
      <div className="grid grid-cols-2 gap-3 sm:grid-cols-6">
        <Kpi label={t('operations.graph.kpi.apis')} value={String(graph?.summary.apis ?? 0)} />
        <Kpi label={t('operations.graph.kpi.cases')} value={String(graph?.summary.cases ?? 0)} />
        <Kpi label={t('operations.graph.kpi.plans')} value={String(graph?.summary.plans ?? 0)} />
        <Kpi label={t('operations.graph.kpi.edges')} value={String(graph?.summary.edges ?? 0)} />
        <Kpi label={t('operations.graph.kpi.orphans')} value={String(graph?.summary.orphans ?? 0)} />
        <Kpi label={t('operations.graph.kpi.danglingEdges')} value={String(graph?.summary.dangling_edges ?? 0)} />
      </div>
      <Panel>
        <PanelHead
          title={t('operations.graph.title')}
          subtitle={t('operations.graph.subtitle')}
          actions={
            <div className="flex items-center gap-1">
              {(['all', 'api', 'case', 'plan'] as const).map(item => (
                <button
                  key={item}
                  className={`btn h-8 px-3 text-xs ${kind === item ? 'btn-primary' : 'btn-secondary'}`}
                  onClick={() => setKind(item)}
                >
                  {item === 'all'
                    ? t('operations.graph.kind.all')
                    : item === 'api'
                      ? t('operations.graph.kind.api')
                      : item === 'case'
                        ? t('operations.graph.kind.case')
                        : t('operations.graph.kind.plan')}
                </button>
              ))}
            </div>
          }
        />
        <div className="grid gap-4 p-4 lg:grid-cols-[minmax(0,1fr)_minmax(0,1fr)]">
          <div className="flex flex-col gap-2">
            {graphQuery.isLoading ? (
              <TableSkeleton rows={4} />
            ) : nodes.length === 0 ? (
              <EmptyState icon="◇" title={t('operations.graph.emptyTitle')} hint={t('operations.graph.emptyHint')} />
            ) : (
              nodes.map(node => (
                <div key={node.id} className="rounded-lg border border-border px-3 py-2">
                  <div className="flex items-center gap-2">
                    <StatusBadge tone={node.kind === 'api' ? 'info' : node.kind === 'case' ? 'good' : 'warn'}>
                      {node.kind === 'api'
                        ? t('operations.graph.kind.api')
                        : node.kind === 'case'
                          ? t('operations.graph.kind.case')
                          : t('operations.graph.kind.plan')}
                    </StatusBadge>
                    <span className="truncate text-sm text-foreground">{node.label || node.id}</span>
                  </div>
                  {node.detail && <div className="mt-1 truncate text-xs text-muted-fg">{node.detail}</div>}
                </div>
              ))
            )}
          </div>
          <div className="flex flex-col gap-2">
            {(graph?.edges ?? []).map(edge => (
              <div key={`${edge.from}-${edge.to}-${edge.kind}`} className="rounded-lg border border-border px-3 py-2 text-xs">
                <div className="flex items-center gap-2 text-foreground">
                  <span className="truncate">{nodeMap.get(edge.from)?.label || edge.from}</span>
                  <span className="text-muted-fg">→</span>
                  <span className="truncate">{nodeMap.get(edge.to)?.label || edge.to}</span>
                </div>
                <div className="mt-1 text-muted-fg">
                  {edge.kind === 'references'
                    ? t('operations.graph.edge.references')
                    : edge.kind === 'depends_on'
                      ? t('operations.graph.edge.dependsOn')
                      : t('operations.graph.edge.contains')}
                </div>
              </div>
            ))}
          </div>
        </div>
      </Panel>
    </div>
  )
}

function RegressionTab() {
  const { t } = useI18n()
  const queryClient = useQueryClient()
  const confirm = useConfirm()
  const listQuery = useQuery({ queryKey: ['regressions'], queryFn: api.listRegressions })
  const [runId, setRunId] = useState('')
  const [results, setResults] = useState<Record<string, RegressionReplayResult>>({})

  const buildMutation = useMutation({
    mutationFn: () => api.buildRegressions(runId.trim()),
    onSuccess: result => {
      toast.success(
        t('operations.regression.generated', { count: result.specs.length, l4: result.levels.l4 }),
      )
      void queryClient.invalidateQueries({ queryKey: ['regressions'] })
    },
    onError: error => toast.error(t('operations.regression.generateFailed', { error: errorText(error) })),
  })

  const replayMutation = useMutation({
    mutationFn: (id: string) => api.replayRegression(id),
    onSuccess: response => {
      setResults(prev => ({ ...prev, [response.result.spec_id]: response.result }))
      toast[response.result.passed ? 'success' : 'error'](
        response.result.passed
          ? t('operations.regression.replayPassed', {
              code: response.result.status_code,
              ms: response.result.elapsed_ms,
            })
          : t('operations.regression.replayFailed', {
              actual: response.result.status_code,
              expected: response.result.expected_status,
            }),
      )
    },
    onError: error => toast.error(t('operations.regression.replayError', { error: errorText(error) })),
  })

  const deleteMutation = useMutation({
    mutationFn: (id: string) => api.deleteRegression(id),
    onSuccess: () => {
      toast.success(t('operations.regression.deleted'))
      void queryClient.invalidateQueries({ queryKey: ['regressions'] })
    },
    onError: error => toast.error(t('operations.common.deleteFailed', { error: errorText(error) })),
  })

  const specs = listQuery.data?.specs ?? []

  return (
    <div className="flex flex-col gap-4">
      <Panel>
        <PanelHead title={t('operations.regression.buildTitle')} subtitle={t('operations.regression.buildSubtitle')} />
        <div className="flex flex-wrap items-end gap-2 p-4">
          <Field label={t('operations.regression.runId')} hint={t('operations.regression.runIdHint')}>
            <input
              className="input mono w-64"
              value={runId}
              placeholder="run-20261219-001"
              onChange={event => setRunId(event.target.value)}
            />
          </Field>
          <button
            className="btn btn-primary"
            disabled={!runId.trim() || buildMutation.isPending}
            onClick={() => buildMutation.mutate()}
          >
            {buildMutation.isPending ? t('operations.regression.generating') : t('operations.regression.build')}
          </button>
        </div>
      </Panel>
      <Panel>
        <PanelHead
          title={t('operations.regression.listTitle')}
          subtitle={t('operations.regression.listSubtitle', { count: specs.length })}
        />
        <div className="flex flex-col gap-2 p-4">
          {listQuery.isLoading ? (
            <TableSkeleton rows={4} />
          ) : specs.length === 0 ? (
            <EmptyState
              icon="◇"
              title={t('operations.regression.emptyTitle')}
              hint={t('operations.regression.emptyHint')}
            />
          ) : (
            specs.map(spec => {
              const result = results[spec.id]
              return (
                <div key={spec.id} className="rounded-lg border border-border px-3 py-2">
                  <div className="flex flex-wrap items-center gap-2">
                    <StatusBadge tone="info">{spec.evidence_level}</StatusBadge>
                    <span className="mono text-xs text-foreground">{spec.method}</span>
                    <span className="min-w-0 flex-1 truncate text-xs text-muted-fg">{spec.url}</span>
                    {result && (
                      <StatusBadge tone={result.passed ? 'good' : 'bad'}>
                        {result.passed
                          ? t('operations.regression.passBadge', { code: result.status_code })
                          : t('operations.regression.failBadge', {
                              actual: result.status_code,
                              expected: result.expected_status,
                            })}
                      </StatusBadge>
                    )}
                    <button
                      className="btn btn-secondary h-7 text-xs"
                      disabled={replayMutation.isPending}
                      onClick={() => replayMutation.mutate(spec.id)}
                    >
                      {t('operations.regression.replay')}
                    </button>
                    <button
                      className="text-xs text-danger hover:underline"
                      onClick={async () => {
                        const ok = await confirm({
                          title: t('operations.regression.deleteTitle'),
                          message: t('operations.regression.deleteMessage', { name: spec.name }),
                          confirmText: t('operations.common.delete'),
                          danger: true,
                        })
                        if (ok) deleteMutation.mutate(spec.id)
                      }}
                    >
                      {t('operations.common.delete')}
                    </button>
                  </div>
                  {spec.error_msg && <div className="mt-1 truncate text-xs text-muted-fg">{spec.error_msg}</div>}
                  {result?.error && <div className="mt-1 truncate text-xs text-danger">{result.error}</div>}
                </div>
              )
            })
          )}
        </div>
      </Panel>
    </div>
  )
}

function EgressTab() {
  const { t } = useI18n()
  const queryClient = useQueryClient()
  const receiptsQuery = useQuery({
    queryKey: ['egress-receipts'],
    queryFn: () => api.egressReceipts(100),
    refetchInterval: 5000,
  })
  const checkpointsQuery = useQuery({ queryKey: ['checkpoints'], queryFn: api.listCheckpoints })
  const [proxy, setProxy] = useState('')
  const [probe, setProbe] = useState('')
  const [validateInput, setValidateInput] = useState('{\n  "mode": "proxy",\n  "proxies": ["http://127.0.0.1:7890"],\n  "strategy": "round_robin"\n}')

  const validateMutation = useMutation({
    mutationFn: () => api.validateEgress(JSON.parse(validateInput) as Record<string, unknown>),
    onSuccess: result =>
      toast[result.ok ? 'success' : 'error'](
        result.ok ? t('operations.egress.valid') : result.error || t('operations.egress.invalid'),
      ),
    onError: error => toast.error(t('operations.egress.validateFailed', { error: errorText(error) })),
  })

  const testMutation = useMutation({
    mutationFn: () => api.testEgressProxy(proxy.trim(), probe.trim()),
    onSuccess: result =>
      toast[result.ok ? 'success' : 'error'](
        result.ok ? t('operations.egress.proxyOk') : result.error || t('operations.egress.proxyUnreachable'),
      ),
    onError: error => toast.error(t('operations.egress.probeFailed', { error: errorText(error) })),
  })

  const deleteMutation = useMutation({
    mutationFn: (taskId: string) => api.deleteCheckpoint(taskId),
    onSuccess: () => {
      toast.success(t('operations.egress.checkpointDeleted'))
      void queryClient.invalidateQueries({ queryKey: ['checkpoints'] })
    },
    onError: error => toast.error(t('operations.common.deleteFailed', { error: errorText(error) })),
  })

  const receipts = receiptsQuery.data?.receipts ?? []
  const checkpoints = checkpointsQuery.data?.checkpoints ?? []

  return (
    <div className="flex flex-col gap-4">
      <div className="grid gap-4 lg:grid-cols-2">
        <Panel>
          <PanelHead title={t('operations.egress.validateTitle')} subtitle={t('operations.egress.validateSubtitle')} />
          <div className="flex flex-col gap-3 p-4">
            <textarea
              className="input mono min-h-[110px] text-xs"
              value={validateInput}
              onChange={event => setValidateInput(event.target.value)}
            />
            <button className="btn btn-primary self-start" disabled={validateMutation.isPending} onClick={() => validateMutation.mutate()}>
              {t('operations.egress.validate')}
            </button>
            <div className="flex flex-wrap items-end gap-2">
              <Field label={t('operations.egress.proxyProbe')} hint={t('operations.egress.proxyProbeHint')}>
                <input
                  className="input mono w-56"
                  value={proxy}
                  placeholder="http://127.0.0.1:7890"
                  onChange={event => setProxy(event.target.value)}
                />
              </Field>
              <input
                className="input w-48"
                value={probe}
                placeholder={t('operations.egress.probePlaceholder')}
                onChange={event => setProbe(event.target.value)}
              />
              <button
                className="btn btn-secondary"
                disabled={!proxy.trim() || testMutation.isPending}
                onClick={() => testMutation.mutate()}
              >
                {t('operations.egress.probe')}
              </button>
            </div>
          </div>
        </Panel>

        <Panel>
          <PanelHead
            title={t('operations.egress.checkpointsTitle')}
            subtitle={t('operations.egress.checkpointsSubtitle', { count: checkpoints.length })}
          />
          <div className="flex flex-col gap-2 p-4">
            {checkpointsQuery.isLoading ? (
              <TableSkeleton rows={3} />
            ) : checkpoints.length === 0 ? (
              <EmptyState
                icon="◇"
                title={t('operations.egress.checkpointsEmptyTitle')}
                hint={t('operations.egress.checkpointsEmptyHint')}
              />
            ) : (
              checkpoints.map(checkpoint => (
                <div key={checkpoint.task_id} className="flex items-center gap-3 rounded-lg border border-border px-3 py-2">
                  <div className="min-w-0 flex-1">
                    <div className="truncate text-xs text-foreground">{checkpoint.task_id}</div>
                    <div className="text-xs text-muted-fg">
                      {checkpoint.completed_requests}/{checkpoint.total_requests || t('operations.egress.durationMode')} · {checkpoint.phase}
                      {checkpoint.paused_reason ? ` · ${checkpoint.paused_reason}` : ''}
                    </div>
                  </div>
                  <StatusBadge tone={checkpoint.phase === 'done' ? 'good' : checkpoint.phase === 'paused' ? 'warn' : 'info'}>
                    {checkpoint.phase}
                  </StatusBadge>
                  <button className="text-xs text-danger hover:underline" onClick={() => deleteMutation.mutate(checkpoint.task_id)}>
                    {t('operations.common.delete')}
                  </button>
                </div>
              ))
            )}
          </div>
        </Panel>
      </div>

      <Panel>
        <PanelHead
          title={t('operations.egress.receiptsTitle')}
          subtitle={t('operations.egress.receiptsSubtitle', { count: receipts.length })}
        />
        <div className="max-h-[360px] overflow-auto p-4">
          {receipts.length === 0 ? (
            <EmptyState
              icon="◇"
              title={t('operations.egress.receiptsEmptyTitle')}
              hint={t('operations.egress.receiptsEmptyHint')}
            />
          ) : (
            <table className="w-full text-left text-xs">
              <thead className="text-muted-fg">
                <tr>
                  <th className="py-1 pr-3">{t('operations.egress.col.time')}</th>
                  <th className="py-1 pr-3">{t('operations.egress.col.task')}</th>
                  <th className="py-1 pr-3">{t('operations.egress.col.mode')}</th>
                  <th className="py-1 pr-3">{t('operations.egress.col.proxy')}</th>
                  <th className="py-1">{t('operations.egress.col.target')}</th>
                </tr>
              </thead>
              <tbody>
                {receipts.map(receipt => (
                  <tr key={receipt.id} className="border-t border-border">
                    <td className="py-1 pr-3 text-muted-fg">{receipt.at}</td>
                    <td className="py-1 pr-3">{receipt.task_id || '—'}</td>
                    <td className="py-1 pr-3">{receipt.mode}</td>
                    <td className="mono py-1 pr-3">{receipt.proxy || t('operations.egress.direct')}</td>
                    <td className="max-w-[320px] truncate py-1">{receipt.target}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          )}
        </div>
      </Panel>
    </div>
  )
}

function MCPTab() {
  const { t } = useI18n()
  const queryClient = useQueryClient()
  const confirm = useConfirm()
  const listQuery = useQuery({ queryKey: ['remote-mcp'], queryFn: api.listRemoteMCP })
  const [name, setName] = useState('')
  const [url, setUrl] = useState('')
  const [token, setToken] = useState('')

  const saveMutation = useMutation({
    mutationFn: () => api.saveRemoteMCP({ name: name.trim(), url: url.trim(), token: token.trim(), enabled: true }),
    onSuccess: () => {
      toast.success(t('operations.mcp.saved'))
      setName('')
      setUrl('')
      setToken('')
      void queryClient.invalidateQueries({ queryKey: ['remote-mcp'] })
    },
    onError: error => toast.error(t('operations.common.saveFailed', { error: errorText(error) })),
  })

  const testMutation = useMutation({
    mutationFn: (server: { name?: string; url?: string }) => api.testRemoteMCP(server),
    onSuccess: result => toast[result.ok ? 'success' : 'error'](
      result.ok
        ? t('operations.mcp.testOk', { count: result.tools?.length ?? 0 })
        : result.error || t('operations.mcp.connectFailed'),
    ),
    onError: error => toast.error(t('operations.mcp.testError', { error: errorText(error) })),
  })

  const deleteMutation = useMutation({
    mutationFn: (serverName: string) => api.deleteRemoteMCP(serverName),
    onSuccess: () => {
      toast.success(t('operations.mcp.deleted'))
      void queryClient.invalidateQueries({ queryKey: ['remote-mcp'] })
    },
    onError: error => toast.error(t('operations.common.deleteFailed', { error: errorText(error) })),
  })

  const servers = listQuery.data?.servers ?? []

  return (
    <div className="flex flex-col gap-4">
      <Panel>
        <PanelHead title={t('operations.mcp.title')} subtitle={t('operations.mcp.subtitle')} />
        <div className="grid gap-3 p-4 sm:grid-cols-4">
          <Field label={t('operations.mcp.name')}>
            <input className="input mono" value={name} placeholder="lark" onChange={event => setName(event.target.value)} />
          </Field>
          <Field label={t('operations.mcp.url')}>
            <input className="input mono" value={url} placeholder="https://mcp.example.com/mcp" onChange={event => setUrl(event.target.value)} />
          </Field>
          <Field label={t('operations.mcp.token')}>
            <input className="input mono" type="password" value={token} onChange={event => setToken(event.target.value)} />
          </Field>
          <div className="flex items-end">
            <button
              className="btn btn-primary"
              disabled={!name.trim() || !url.trim() || saveMutation.isPending}
              onClick={() => saveMutation.mutate()}
            >
              {saveMutation.isPending ? t('operations.common.saving') : t('operations.mcp.save')}
            </button>
          </div>
        </div>
      </Panel>
      <Panel>
        <PanelHead
          title={t('operations.mcp.listTitle')}
          subtitle={t('operations.mcp.listSubtitle', { count: servers.length })}
        />
        <div className="flex flex-col gap-2 p-4">
          {listQuery.isLoading ? (
            <TableSkeleton rows={3} />
          ) : servers.length === 0 ? (
            <EmptyState icon="◇" title={t('operations.mcp.emptyTitle')} hint={t('operations.mcp.emptyHint')} />
          ) : (
            servers.map(server => (
              <div key={server.name} className="rounded-lg border border-border px-3 py-2">
                <div className="flex flex-wrap items-center gap-2">
                  <StatusBadge tone={server.enabled ? 'good' : 'info'}>
                    {server.enabled ? t('operations.mcp.enabled') : t('operations.mcp.disabled')}
                  </StatusBadge>
                  <span className="text-sm text-foreground">{server.name}</span>
                  <span className="mono min-w-0 flex-1 truncate text-xs text-muted-fg">{server.url}</span>
                  <button className="btn btn-secondary h-7 text-xs" onClick={() => testMutation.mutate({ name: server.name })}>
                    {t('operations.mcp.test')}
                  </button>
                  <button
                    className="text-xs text-danger hover:underline"
                    onClick={async () => {
                      const ok = await confirm({
                        title: t('operations.mcp.deleteTitle'),
                        message: t('operations.mcp.deleteMessage', { name: server.name }),
                        confirmText: t('operations.common.delete'),
                        danger: true,
                      })
                      if (ok) deleteMutation.mutate(server.name)
                    }}
                  >
                    {t('operations.common.delete')}
                  </button>
                </div>
                <div className="mt-1 text-xs text-muted-fg">
                  {t('operations.mcp.tools', { count: server.tools?.length ?? 0 })}
                  {server.last_error ? ` · ${t('operations.mcp.lastError', { error: server.last_error })}` : ''}
                </div>
              </div>
            ))
          )}
        </div>
      </Panel>
    </div>
  )
}

const UPDATE_STATUS_KEY: Record<string, string> = {
  UPDATE_STATUS_APPLIED: 'operations.update.status.applied',
  UPDATE_STATUS_FAILED: 'operations.update.status.failed',
  UPDATE_STATUS_ROLLED_BACK: 'operations.update.status.rolledBack',
}

function updateStatusTone(status?: string): 'good' | 'bad' | 'warn' | 'muted' {
  if (status === 'UPDATE_STATUS_APPLIED') return 'good'
  if (status === 'UPDATE_STATUS_FAILED') return 'bad'
  if (status === 'UPDATE_STATUS_ROLLED_BACK') return 'warn'
  return 'muted'
}

const DOWNLOAD_PHASE_KEY: Record<string, string> = {
  UPDATE_DOWNLOAD_PHASE_IDLE: 'operations.update.phase.idle',
  UPDATE_DOWNLOAD_PHASE_DOWNLOADING: 'operations.update.phase.downloading',
  UPDATE_DOWNLOAD_PHASE_VERIFYING: 'operations.update.phase.verifying',
  UPDATE_DOWNLOAD_PHASE_READY: 'operations.update.phase.ready',
  UPDATE_DOWNLOAD_PHASE_APPLYING: 'operations.update.phase.applying',
  UPDATE_DOWNLOAD_PHASE_FAILED: 'operations.update.phase.failed',
  UPDATE_DOWNLOAD_PHASE_CANCELED: 'operations.update.phase.canceled',
}

function toByteNumber(bytes?: number | string): number {
  const value = Number(bytes ?? 0)
  return Number.isFinite(value) && value > 0 ? value : 0
}

function downloadPercent(status?: UpdateDownloadView): number {
  const total = toByteNumber(status?.total_bytes)
  if (total <= 0) return 0
  return Math.min(100, Math.round((toByteNumber(status?.received_bytes) / total) * 100))
}

function formatBytes(bytes?: number | string): string {
  const value = toByteNumber(bytes)
  if (value < 1024) return `${value} B`
  if (value < 1024 * 1024) return `${(value / 1024).toFixed(1)} KB`
  return `${(value / 1024 / 1024).toFixed(1)} MB`
}

function UpdateTab() {
  const { t } = useI18n()
  const queryClient = useQueryClient()
  const confirm = useConfirm()
  const [check, setCheck] = useState<UpdateCheckView | null>(null)
  const [applyResult, setApplyResult] = useState<{
    ok?: boolean
    backup?: string
    sha256?: string
    docker_hint?: string
  } | null>(null)

  const recordsQuery = useQuery({ queryKey: ['update-records'], queryFn: api.listUpdateRecords })

  const checkMutation = useMutation({
    mutationFn: () => api.checkUpdate(),
    onSuccess: result => {
      setCheck(result)
      setApplyResult(null)
      if (result.has_update) {
        toast.success(t('operations.update.found', { version: result.latest_version ?? '' }))
      } else {
        toast.info(t('operations.update.latest'))
      }
    },
    onError: error => toast.error(t('operations.update.checkFailed', { error: errorText(error) })),
  })

  const applyMutation = useMutation({
    mutationFn: (asset: { url?: string; sha256?: string; useDownloaded?: boolean }) => api.applyUpdate(asset),
    onSuccess: result => {
      setApplyResult(result)
      toast.success(result.ok ? t('operations.update.applied') : t('operations.update.handled'))
      void queryClient.invalidateQueries({ queryKey: ['update-records'] })
      void queryClient.invalidateQueries({ queryKey: ['update-download'] })
    },
    onError: error => toast.error(t('operations.update.applyFailed', { error: errorText(error) })),
  })

  const downloadQuery = useQuery({
    queryKey: ['update-download'],
    queryFn: api.getUpdateDownload,
    refetchInterval: query => {
      const data = query.state.data as UpdateDownloadView | undefined
      return data?.active ? 1000 : false
    },
  })

  const startDownloadMutation = useMutation({
    mutationFn: (asset: { url: string; sha256?: string }) =>
      api.startUpdateDownload({
        url: asset.url,
        sha256: asset.sha256,
        version: check?.latest_version,
      }),
    onSuccess: status => {
      queryClient.setQueryData(['update-download'], status)
      toast.info(t('operations.update.downloadStarted'))
    },
    onError: error => toast.error(t('operations.update.downloadStartFailed', { error: errorText(error) })),
  })

  const cancelDownloadMutation = useMutation({
    mutationFn: () => api.cancelUpdateDownload(),
    onSuccess: status => {
      queryClient.setQueryData(['update-download'], status)
      toast.info(t('operations.update.downloadCanceled'))
    },
    onError: error => toast.error(t('operations.update.cancelFailed', { error: errorText(error) })),
  })

  const download = downloadQuery.data
  const downloadActive = Boolean(download?.active)

  const records: UpdateRecordView[] = recordsQuery.data?.records ?? []
  const release = check?.release
  const asset = check?.platform_asset

  return (
    <div className="flex flex-col gap-4">
      <Panel>
        <PanelHead
          title={t('operations.update.checkTitle')}
          subtitle={t('operations.update.checkSubtitle')}
          actions={
            <button
              type="button"
              className="btn btn-sm btn-primary"
              disabled={checkMutation.isPending}
              onClick={() => checkMutation.mutate()}
            >
              {checkMutation.isPending ? t('operations.update.checking') : t('operations.update.check')}
            </button>
          }
        />
        <div className="flex flex-col gap-3 p-4 text-xs">
          {!check ? (
            <EmptyState
              icon="⟳"
              title={t('operations.update.notCheckedTitle')}
              hint={t('operations.update.notCheckedHint')}
            />
          ) : (
            <>
              <div className="grid grid-cols-2 gap-2 sm:grid-cols-4">
                <Kpi label={t('operations.update.kpi.current')} value={check.current_version || '—'} />
                <Kpi label={t('operations.update.kpi.latest')} value={check.latest_version || '—'} />
                <Kpi
                  label={t('operations.update.kpi.hasUpdate')}
                  value={check.has_update ? t('operations.update.hasUpdateYes') : t('operations.update.hasUpdateNo')}
                />
                <Kpi label={t('operations.update.kpi.asset')} value={asset?.name || '—'} />
              </div>
              {release?.notes ? (
                <div className="rounded-lg border border-border px-3 py-2">
                  <div className="mb-1 text-[11px] font-medium text-muted-fg">
                    {t('operations.update.releaseNotes')}
                    {release.published_at ? ` · ${release.published_at}` : ''}
                  </div>
                  <pre className="max-h-48 overflow-auto whitespace-pre-wrap break-words font-sans text-[11.5px] text-foreground">
                    {release.notes}
                  </pre>
                </div>
              ) : null}
              {asset ? (
                <div className="rounded-lg border border-border px-3 py-2 text-[11.5px] text-muted-fg">
                  <div>
                    {t('operations.update.assetLabel')}
                    <span className="mono text-foreground">{asset.name || '—'}</span>
                    {asset.size ? t('operations.update.assetBytes', { size: asset.size }) : ''}
                  </div>
                  <div className="mt-0.5 break-all">
                    SHA256：<span className="mono text-foreground">{asset.sha256 || '—'}</span>
                  </div>
                </div>
              ) : null}
              {check.docker_hint ? (
                <div className="rounded-lg border border-border bg-muted/40 px-3 py-2 text-[11.5px] text-muted-fg">
                  {check.docker_hint}
                </div>
              ) : null}
              {check.has_update && asset?.url ? (
                <div className="flex flex-col gap-2">
                  <div className="flex flex-wrap items-center gap-2">
                    <button
                      type="button"
                      className="btn btn-primary btn-sm"
                      disabled={startDownloadMutation.isPending || downloadActive}
                      onClick={() => startDownloadMutation.mutate({ url: asset.url ?? '', sha256: asset.sha256 })}
                    >
                      {startDownloadMutation.isPending
                        ? t('operations.update.starting')
                        : downloadActive
                          ? t('operations.update.downloadingBackground')
                          : t('operations.update.downloadBackground')}
                    </button>
                    <button
                      type="button"
                      className="btn btn-sm"
                      disabled={applyMutation.isPending || downloadActive}
                      onClick={async () => {
                        const ok = await confirm({
                          title: t('operations.update.applyConfirmTitle'),
                          message: t('operations.update.applyConfirmMessage', { version: check.latest_version ?? '' }),
                          confirmText: t('operations.update.applyConfirmOk'),
                          danger: true,
                        })
                        if (ok) {
                          applyMutation.mutate({ url: asset.url ?? '', sha256: asset.sha256 ?? '' })
                        }
                      }}
                    >
                      {applyMutation.isPending ? t('operations.update.verifyingApply') : t('operations.update.apply')}
                    </button>
                    <a className="btn btn-sm" href={asset.url} target="_blank" rel="noopener">
                      {t('operations.update.manualDownload')}
                    </a>
                  </div>
                  {download && download.phase && download.phase !== 'UPDATE_DOWNLOAD_PHASE_IDLE' ? (
                    <div className="rounded-lg border border-border px-3 py-2 text-[11.5px]">
                      <div className="flex flex-wrap items-center gap-2">
                        <StatusBadge
                          tone={
                            download.phase === 'UPDATE_DOWNLOAD_PHASE_READY'
                              ? 'good'
                              : download.phase === 'UPDATE_DOWNLOAD_PHASE_FAILED'
                                ? 'bad'
                                : download.phase === 'UPDATE_DOWNLOAD_PHASE_CANCELED'
                                  ? 'warn'
                                  : 'muted'
                          }
                        >
                          {t(DOWNLOAD_PHASE_KEY[download.phase] ?? download.phase)}
                        </StatusBadge>
                        {download.version ? <span className="text-muted-fg">{download.version}</span> : null}
                        {download.phase === 'UPDATE_DOWNLOAD_PHASE_DOWNLOADING' ||
                        download.phase === 'UPDATE_DOWNLOAD_PHASE_VERIFYING' ? (
                          <button
                            type="button"
                            className="btn btn-sm ml-auto"
                            disabled={cancelDownloadMutation.isPending}
                            onClick={() => cancelDownloadMutation.mutate()}
                          >
                            {t('operations.update.cancelDownload')}
                          </button>
                        ) : null}
                        {download.phase === 'UPDATE_DOWNLOAD_PHASE_READY' ? (
                          <button
                            type="button"
                            className="btn btn-primary btn-sm ml-auto"
                            disabled={applyMutation.isPending}
                            onClick={() => applyMutation.mutate({ useDownloaded: true })}
                          >
                            {applyMutation.isPending
                              ? t('operations.update.applyingShort')
                              : t('operations.update.installDownloaded')}
                          </button>
                        ) : null}
                      </div>
                      {download.phase === 'UPDATE_DOWNLOAD_PHASE_DOWNLOADING' ? (
                        <div className="mt-2">
                          <div className="h-1.5 overflow-hidden rounded-full bg-muted">
                            <div
                              className="h-full rounded-full bg-primary transition-all"
                              style={{ width: `${toByteNumber(download.total_bytes) ? downloadPercent(download) : 15}%` }}
                            />
                          </div>
                          <div className="mt-1 flex justify-between text-[11px] text-muted-fg">
                            <span>
                              {formatBytes(download.received_bytes)}
                              {toByteNumber(download.total_bytes) ? ` / ${formatBytes(download.total_bytes)}` : ''}
                            </span>
                            <span>
                              {toByteNumber(download.total_bytes)
                                ? `${downloadPercent(download)}%`
                                : t('operations.update.phase.downloading')}
                            </span>
                          </div>
                        </div>
                      ) : null}
                      {download.error ? <div className="mt-1 text-destructive">{download.error}</div> : null}
                    </div>
                  ) : null}
                </div>
              ) : null}
              {applyResult ? (
                <div className="rounded-lg border border-success/40 bg-success/10 px-3 py-2 text-[11.5px]">
                  <div className="font-medium text-foreground">
                    {applyResult.ok ? t('operations.update.applyOk') : t('operations.update.applyNotOk')}
                  </div>
                  {applyResult.backup ? (
                    <div className="text-muted-fg">{t('operations.update.backupFile', { path: applyResult.backup })}</div>
                  ) : null}
                  {applyResult.sha256 ? (
                    <div className="break-all text-muted-fg">SHA256：{applyResult.sha256}</div>
                  ) : null}
                  {applyResult.docker_hint ? (
                    <div className="mt-1 text-muted-fg">{applyResult.docker_hint}</div>
                  ) : null}
                </div>
              ) : null}
            </>
          )}
        </div>
      </Panel>

      <Panel>
        <PanelHead
          title={t('operations.update.recordsTitle')}
          subtitle={t('operations.update.recordsSubtitle', { count: records.length })}
          actions={
            <button
              type="button"
              className="btn btn-sm"
              disabled={recordsQuery.isFetching}
              onClick={() => void recordsQuery.refetch()}
            >
              {recordsQuery.isFetching ? t('operations.update.refreshing') : t('operations.common.refresh')}
            </button>
          }
        />
        <div className="flex flex-col gap-2 p-4">
          {recordsQuery.isLoading ? (
            <TableSkeleton rows={3} />
          ) : records.length === 0 ? (
            <EmptyState
              icon="◇"
              title={t('operations.update.recordsEmptyTitle')}
              hint={t('operations.update.recordsEmptyHint')}
            />
          ) : (
            records.map((record, index) => (
              <div
                key={`${record.version}-${record.at ?? index}`}
                className="rounded-lg border border-border px-3 py-2 text-xs"
              >
                <div className="flex flex-wrap items-center gap-2">
                  <StatusBadge tone={updateStatusTone(record.status)}>
                    {t(UPDATE_STATUS_KEY[record.status ?? ''] ?? record.status ?? 'operations.common.unknown')}
                  </StatusBadge>
                  <span className="font-medium text-foreground">
                    {record.previous_version || '—'} → {record.version || '—'}
                  </span>
                  <span className="ml-auto text-[11px] text-muted-fg">{formatDateTime(record.at)}</span>
                </div>
                {record.sha256 ? (
                  <div className="mt-1 break-all font-mono text-[10.5px] text-muted-fg">
                    SHA256：{record.sha256}
                  </div>
                ) : null}
                {record.error ? (
                  <div className="mt-1 break-words text-[11.5px] text-danger">{record.error}</div>
                ) : null}
              </div>
            ))
          )}
        </div>
      </Panel>
    </div>
  )
}

export function OperationsPage() {
  const { t } = useI18n()
  const [tab, setTab] = useState<TabKey>('assets')

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center gap-1">
        {TABS.map(item => (
          <button
            key={item.key}
            className={`btn h-8 px-3 text-xs ${tab === item.key ? 'btn-primary' : 'btn-secondary'}`}
            onClick={() => setTab(item.key)}
          >
            {t(item.labelKey)}
          </button>
        ))}
      </div>
      {tab === 'assets' && <AssetsTab />}
      {tab === 'graph' && <GraphTab />}
      {tab === 'regression' && <RegressionTab />}
      {tab === 'egress' && <EgressTab />}
      {tab === 'mcp' && <MCPTab />}
      {tab === 'update' && <UpdateTab />}
    </div>
  )
}
