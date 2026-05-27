/**
 * 运营与资产台：需求评审与用例草稿、用例资产台账、接口资产图、证据回归库、出口回执、长稳断点与远程 MCP
 *
 * 一个页面覆盖阶段二的资产与治理能力，全部数据来自控制台内置接口
 */
import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'
import { useConfirm } from '@/components/confirm'
import { formatDateTime } from '@/lib/format'
import { EmptyState, Field, Kpi, Panel, PanelHead, StatusBadge, TableSkeleton } from '@/components/ui'
import {
  api,
  errorText,
  type AssetGraphNode,
  type CaseAsset,
  type RegressionReplayResult,
  type RequirementRecord,
  type UpdateCheckView,
  type UpdateDownloadView,
  type UpdateRecordView,
} from '@/lib/api'

type TabKey = 'requirement' | 'assets' | 'graph' | 'regression' | 'egress' | 'mcp' | 'update'

const TABS: Array<{ key: TabKey; label: string }> = [
  { key: 'requirement', label: '需求评审' },
  { key: 'assets', label: '用例资产' },
  { key: 'graph', label: '接口资产图' },
  { key: 'regression', label: '证据回归库' },
  { key: 'egress', label: '出口与断点' },
  { key: 'mcp', label: '远程 MCP' },
  { key: 'update', label: '版本更新' },
]

function RequirementTab() {
  const queryClient = useQueryClient()
  const confirm = useConfirm()
  const listQuery = useQuery({ queryKey: ['requirements'], queryFn: api.listRequirements })
  const [title, setTitle] = useState('')
  const [text, setText] = useState('')
  const [selected, setSelected] = useState<RequirementRecord | null>(null)

  const reviewMutation = useMutation({
    mutationFn: () => api.reviewRequirement({ title: title.trim(), text: text.trim() }),
    onSuccess: record => {
      toast.success('需求评审完成')
      setSelected(record)
      void queryClient.invalidateQueries({ queryKey: ['requirements'] })
    },
    onError: error => toast.error(`评审失败：${errorText(error)}`),
  })

  const convertMutation = useMutation({
    mutationFn: (id: string) => api.convertRequirement(id),
    onSuccess: result => {
      toast.success(`已转为 ${result.created.length} 条用例`)
      setSelected(result.requirement)
      void queryClient.invalidateQueries({ queryKey: ['requirements'] })
    },
    onError: error => toast.error(`转换失败：${errorText(error)}`),
  })

  const deleteMutation = useMutation({
    mutationFn: (id: string) => api.deleteRequirement(id),
    onSuccess: () => {
      toast.success('需求已删除')
      setSelected(null)
      void queryClient.invalidateQueries({ queryKey: ['requirements'] })
    },
    onError: error => toast.error(`删除失败：${errorText(error)}`),
  })

  const requirements = listQuery.data?.reviews ?? []
  const review = selected

  return (
    <div className="grid gap-4 lg:grid-cols-[minmax(0,1fr)_minmax(0,1.2fr)]">
      <Panel>
        <PanelHead title="提交需求评审" subtitle="输入需求标题与描述，自动给出六维评分、测试点与用例草稿" />
        <div className="flex flex-col gap-3 p-4">
          <Field label="需求标题">
            <input
              className="input"
              value={title}
              placeholder="下单接口支持优惠券叠加"
              onChange={event => setTitle(event.target.value)}
            />
          </Field>
          <Field label="需求描述" hint="越具体越好：触发条件、边界、依赖系统、性能与安全要求">
            <textarea
              className="input min-h-[140px]"
              value={text}
              placeholder="用户在结算页可选择多张优惠券……"
              onChange={event => setText(event.target.value)}
            />
          </Field>
          <button
            className="btn btn-primary self-start"
            disabled={!title.trim() || !text.trim() || reviewMutation.isPending}
            onClick={() => reviewMutation.mutate()}
          >
            {reviewMutation.isPending ? '评审中…' : '开始评审'}
          </button>

          <div className="mt-2 flex flex-col gap-2">
            {listQuery.isLoading ? (
              <TableSkeleton rows={3} />
            ) : requirements.length === 0 ? (
              <EmptyState icon="◇" title="暂无评审记录" hint="提交一条需求后这里会保留评审结果" />
            ) : (
              requirements.map(item => (
                <div
                  key={item.id}
                  className="flex items-center justify-between gap-3 rounded-lg border border-border px-3 py-2"
                >
                  <button className="min-w-0 flex-1 text-left" onClick={() => setSelected(item)}>
                    <div className="truncate text-sm text-foreground">{item.title}</div>
                    <div className="truncate text-xs text-muted-fg">{item.requirement}</div>
                  </button>
                  <StatusBadge tone={item.grade === 'A' ? 'good' : item.grade === 'D' ? 'bad' : 'info'}>
                    {item.total_score !== undefined ? `${item.total_score} 分 · ${item.grade ?? ''}` : '未评审'}
                  </StatusBadge>
                  <button
                    className="text-xs text-danger hover:underline"
                    onClick={async () => {
                      const ok = await confirm({
                        title: '删除需求',
                        message: `确定删除需求「${item.title}」吗？`,
                        confirmText: '删除',
                        danger: true,
                      })
                      if (ok) deleteMutation.mutate(item.id)
                    }}
                  >
                    删除
                  </button>
                </div>
              ))
            )}
          </div>
        </div>
      </Panel>

      <Panel>
        <PanelHead
          title={selected ? `评审结果：${selected.title ?? ''}` : '评审结果'}
          subtitle={review ? `按六维规则打分 · 总分 ${review.total_score ?? 0}` : '选择左侧记录或提交新需求查看'}
        />
        <div className="flex flex-col gap-3 p-4">
          {!review ? (
            <EmptyState icon="◇" title="还没有评审结果" hint="提交需求后展示清晰度、可测性、边界、依赖、性能与安全评分" />
          ) : (
            <>
              <div className="grid grid-cols-2 gap-2 sm:grid-cols-4">
                <Kpi label="总分" value={String(review.total_score ?? 0)} />
                <Kpi label="等级" value={review.grade ?? '—'} />
                <Kpi label="测试点" value={String(review.test_points?.length ?? 0)} />
                <Kpi label="用例草稿" value={String(review.drafts?.length ?? 0)} />
              </div>
              <div className="grid gap-2 sm:grid-cols-2">
                {(review.dimensions ?? []).map(item => (
                  <div key={item.name} className="rounded-lg border border-border px-3 py-2">
                    <div className="flex items-center justify-between text-xs text-muted-fg">
                      <span>{item.name}</span>
                      <span className="tabular-nums">{item.score}</span>
                    </div>
                    <div className="mt-1 text-xs text-foreground">{item.reason}</div>
                  </div>
                ))}
              </div>
              {(review.dimensions ?? []).some(item => Boolean(item.suggestion)) && (
                <div className="rounded-lg border border-border px-3 py-2 text-xs text-muted-fg">
                  <div className="mb-1 text-foreground">改进建议</div>
                  {(review.dimensions ?? [])
                    .map(item => item.suggestion)
                    .filter((item): item is string => Boolean(item))
                    .map(item => (
                      <div key={item}>· {item}</div>
                    ))}
                </div>
              )}
              <div className="flex flex-col gap-2">
                {(review.drafts ?? []).map(draft => (
                  <div key={draft.id} className="rounded-lg border border-border px-3 py-2">
                    <div className="flex items-center gap-2 text-sm text-foreground">
                      <StatusBadge tone="info">{draft.priority || 'P2'}</StatusBadge>
                      <span className="truncate">{draft.name}</span>
                    </div>
                    <div className="mt-1 text-xs text-muted-fg">{draft.description}</div>
                    {draft.steps && draft.steps.length > 0 && (
                      <ol className="mt-1 list-decimal pl-4 text-xs text-muted-fg">
                        {draft.steps.map((step, index) => (
                          <li key={`${draft.id}-${index}`}>
                            {step.action}
                            {step.expected ? ` → ${step.expected}` : ''}
                          </li>
                        ))}
                      </ol>
                    )}
                  </div>
                ))}
              </div>
              <button
                className="btn btn-primary self-start"
                disabled={convertMutation.isPending}
                onClick={() => convertMutation.mutate(selected.id)}
              >
                {convertMutation.isPending ? '转换中…' : '一键转为用例'}
              </button>
            </>
          )}
        </div>
      </Panel>
    </div>
  )
}

function AssetsTab() {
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
      toast.success('资产已更新')
      void queryClient.invalidateQueries({ queryKey: ['case-assets'] })
    },
    onError: error => toast.error(`更新失败：${errorText(error)}`),
  })

  const importMutation = useMutation({
    mutationFn: () => api.importCaseAssets(csv),
    onSuccess: result => {
      toast.success(`导入 ${result.imported.length} 条，跳过 ${result.errors.length} 条`)
      setCsv('')
      void queryClient.invalidateQueries({ queryKey: ['case-assets'] })
    },
    onError: error => toast.error(`导入失败：${errorText(error)}`),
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
      toast.error(`导出失败：${errorText(error)}`)
    }
  }

  const filtered = suite.trim()
    ? assets.filter(asset => (asset.suite ?? '').toLowerCase().includes(suite.trim().toLowerCase()))
    : assets

  return (
    <div className="flex flex-col gap-4">
      <Panel>
        <PanelHead
          title="用例资产台账"
          subtitle={`${filtered.length} / ${assets.length} 条 · 维护测试类型、优先级、套件、评审状态与负责人`}
          actions={
            <div className="flex items-center gap-2">
              <input
                className="input h-8 w-36 text-xs"
                placeholder="按套件筛选"
                value={suite}
                onChange={event => setSuite(event.target.value)}
              />
              <button className="btn btn-secondary h-8 text-xs" onClick={handleExport}>
                导出 CSV
              </button>
            </div>
          }
        />
        <div className="p-4">
          {listQuery.isLoading ? (
            <TableSkeleton rows={5} />
          ) : filtered.length === 0 ? (
            <EmptyState icon="◇" title="暂无用例资产" hint="在用例库创建用例，或从下方粘贴 CSV 导入" />
          ) : (
            <div className="overflow-auto">
              <table className="w-full text-left text-xs">
                <thead className="text-muted-fg">
                  <tr>
                    <th className="py-2 pr-3">用例</th>
                    <th className="py-2 pr-3">测试类型</th>
                    <th className="py-2 pr-3">优先级</th>
                    <th className="py-2 pr-3">套件</th>
                    <th className="py-2 pr-3">评审状态</th>
                    <th className="py-2 pr-3">负责人</th>
                    <th className="py-2">操作</th>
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
        <PanelHead title="导入用例资产 CSV" subtitle="表头：id,name,description,test_type,priority,suite,review_status,owner,tags" />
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
            {importMutation.isPending ? '导入中…' : '导入 CSV'}
          </button>
        </div>
      </Panel>
    </div>
  )
}

function GraphTab() {
  const graphQuery = useQuery({ queryKey: ['asset-graph'], queryFn: api.assetGraph })
  const [kind, setKind] = useState<'all' | 'api' | 'case' | 'plan'>('all')
  const graph = graphQuery.data
  const nodes = (graph?.nodes ?? []).filter(node => kind === 'all' || node.kind === kind)
  const nodeMap = new Map<string, AssetGraphNode>((graph?.nodes ?? []).map(node => [node.id, node]))

  return (
    <div className="flex flex-col gap-4">
      <div className="grid grid-cols-2 gap-3 sm:grid-cols-6">
        <Kpi label="接口节点" value={String(graph?.summary.apis ?? 0)} />
        <Kpi label="用例节点" value={String(graph?.summary.cases ?? 0)} />
        <Kpi label="计划节点" value={String(graph?.summary.plans ?? 0)} />
        <Kpi label="关系边" value={String(graph?.summary.edges ?? 0)} />
        <Kpi label="孤立节点" value={String(graph?.summary.orphans ?? 0)} />
        <Kpi label="悬空边" value={String(graph?.summary.dangling_edges ?? 0)} />
      </div>
      <Panel>
        <PanelHead
          title="接口资产图与执行链路"
          subtitle="计划 → 用例 → 接口 → 依赖接口；依赖来自 depends_on，不另建维护源"
          actions={
            <div className="flex items-center gap-1">
              {(['all', 'api', 'case', 'plan'] as const).map(item => (
                <button
                  key={item}
                  className={`btn h-8 px-3 text-xs ${kind === item ? 'btn-primary' : 'btn-secondary'}`}
                  onClick={() => setKind(item)}
                >
                  {item === 'all' ? '全部' : item === 'api' ? '接口' : item === 'case' ? '用例' : '计划'}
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
              <EmptyState icon="◇" title="暂无节点" hint="先创建接口定义、用例或计划" />
            ) : (
              nodes.map(node => (
                <div key={node.id} className="rounded-lg border border-border px-3 py-2">
                  <div className="flex items-center gap-2">
                    <StatusBadge tone={node.kind === 'api' ? 'info' : node.kind === 'case' ? 'good' : 'warn'}>
                      {node.kind === 'api' ? '接口' : node.kind === 'case' ? '用例' : '计划'}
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
                  {edge.kind === 'references' ? '引用接口' : edge.kind === 'depends_on' ? '接口依赖' : '包含用例'}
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
  const queryClient = useQueryClient()
  const confirm = useConfirm()
  const listQuery = useQuery({ queryKey: ['regressions'], queryFn: api.listRegressions })
  const [runId, setRunId] = useState('')
  const [results, setResults] = useState<Record<string, RegressionReplayResult>>({})

  const buildMutation = useMutation({
    mutationFn: () => api.buildRegressions(runId.trim()),
    onSuccess: result => {
      toast.success(`生成 ${result.specs.length} 条回归规格（L4 ${result.levels.l4} 条）`)
      void queryClient.invalidateQueries({ queryKey: ['regressions'] })
    },
    onError: error => toast.error(`生成失败：${errorText(error)}`),
  })

  const replayMutation = useMutation({
    mutationFn: (id: string) => api.replayRegression(id),
    onSuccess: response => {
      setResults(prev => ({ ...prev, [response.result.spec_id]: response.result }))
      toast[response.result.passed ? 'success' : 'error'](
        response.result.passed
          ? `重放通过（${response.result.status_code}，${response.result.elapsed_ms}ms）`
          : `重放失败（实际 ${response.result.status_code}，期望 ${response.result.expected_status}）`,
      )
    },
    onError: error => toast.error(`重放失败：${errorText(error)}`),
  })

  const deleteMutation = useMutation({
    mutationFn: (id: string) => api.deleteRegression(id),
    onSuccess: () => {
      toast.success('回归规格已删除')
      void queryClient.invalidateQueries({ queryKey: ['regressions'] })
    },
    onError: error => toast.error(`删除失败：${errorText(error)}`),
  })

  const specs = listQuery.data?.specs ?? []

  return (
    <div className="flex flex-col gap-4">
      <Panel>
        <PanelHead title="从运行报告生成回归规格" subtitle="读取失败样本转为确定性请求，按 L1-L4 证据分级统计" />
        <div className="flex flex-wrap items-end gap-2 p-4">
          <Field label="运行 ID" hint="报告目录下的 run_id">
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
            {buildMutation.isPending ? '生成中…' : '生成并入库'}
          </button>
        </div>
      </Panel>
      <Panel>
        <PanelHead title="回归规格" subtitle={`${specs.length} 条 · 支持一键重放验证修复`} />
        <div className="flex flex-col gap-2 p-4">
          {listQuery.isLoading ? (
            <TableSkeleton rows={4} />
          ) : specs.length === 0 ? (
            <EmptyState icon="◇" title="暂无回归规格" hint="输入运行 ID 从失败样本生成，或等待任务运行完成" />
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
                        {result.passed ? `通过 ${result.status_code}` : `失败 ${result.status_code}/${result.expected_status}`}
                      </StatusBadge>
                    )}
                    <button
                      className="btn btn-secondary h-7 text-xs"
                      disabled={replayMutation.isPending}
                      onClick={() => replayMutation.mutate(spec.id)}
                    >
                      重放
                    </button>
                    <button
                      className="text-xs text-danger hover:underline"
                      onClick={async () => {
                        const ok = await confirm({
                          title: '删除回归规格',
                          message: `确定删除 ${spec.name} 吗？`,
                          confirmText: '删除',
                          danger: true,
                        })
                        if (ok) deleteMutation.mutate(spec.id)
                      }}
                    >
                      删除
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
    onSuccess: result => toast[result.ok ? 'success' : 'error'](result.ok ? '出口策略校验通过' : result.error || '校验失败'),
    onError: error => toast.error(`校验失败：${errorText(error)}`),
  })

  const testMutation = useMutation({
    mutationFn: () => api.testEgressProxy(proxy.trim(), probe.trim()),
    onSuccess: result => toast[result.ok ? 'success' : 'error'](result.ok ? '代理连通' : result.error || '代理不可用'),
    onError: error => toast.error(`探测失败：${errorText(error)}`),
  })

  const deleteMutation = useMutation({
    mutationFn: (taskId: string) => api.deleteCheckpoint(taskId),
    onSuccess: () => {
      toast.success('断点已删除')
      void queryClient.invalidateQueries({ queryKey: ['checkpoints'] })
    },
    onError: error => toast.error(`删除失败：${errorText(error)}`),
  })

  const receipts = receiptsQuery.data?.receipts ?? []
  const checkpoints = checkpointsQuery.data?.checkpoints ?? []

  return (
    <div className="flex flex-col gap-4">
      <div className="grid gap-4 lg:grid-cols-2">
        <Panel>
          <PanelHead title="出口策略校验" subtitle="代理池、策略与暂停窗口在任务启动前先校验" />
          <div className="flex flex-col gap-3 p-4">
            <textarea
              className="input mono min-h-[110px] text-xs"
              value={validateInput}
              onChange={event => setValidateInput(event.target.value)}
            />
            <button className="btn btn-primary self-start" disabled={validateMutation.isPending} onClick={() => validateMutation.mutate()}>
              校验策略
            </button>
            <div className="flex flex-wrap items-end gap-2">
              <Field label="代理地址探测" hint="通过代理发 HEAD 请求验证连通性">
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
                placeholder="探测地址（可选）"
                onChange={event => setProbe(event.target.value)}
              />
              <button
                className="btn btn-secondary"
                disabled={!proxy.trim() || testMutation.isPending}
                onClick={() => testMutation.mutate()}
              >
                探测
              </button>
            </div>
          </div>
        </Panel>

        <Panel>
          <PanelHead title="长稳断点" subtitle={`${checkpoints.length} 个断点 · 重启后按策略续压或原地恢复`} />
          <div className="flex flex-col gap-2 p-4">
            {checkpointsQuery.isLoading ? (
              <TableSkeleton rows={3} />
            ) : checkpoints.length === 0 ? (
              <EmptyState icon="◇" title="暂无断点" hint="长稳压测运行时会定期落盘断点快照" />
            ) : (
              checkpoints.map(checkpoint => (
                <div key={checkpoint.task_id} className="flex items-center gap-3 rounded-lg border border-border px-3 py-2">
                  <div className="min-w-0 flex-1">
                    <div className="truncate text-xs text-foreground">{checkpoint.task_id}</div>
                    <div className="text-xs text-muted-fg">
                      {checkpoint.completed_requests}/{checkpoint.total_requests || '时长模式'} · {checkpoint.phase}
                      {checkpoint.paused_reason ? ` · ${checkpoint.paused_reason}` : ''}
                    </div>
                  </div>
                  <StatusBadge tone={checkpoint.phase === 'done' ? 'good' : checkpoint.phase === 'paused' ? 'warn' : 'info'}>
                    {checkpoint.phase}
                  </StatusBadge>
                  <button className="text-xs text-danger hover:underline" onClick={() => deleteMutation.mutate(checkpoint.task_id)}>
                    删除
                  </button>
                </div>
              ))
            )}
          </div>
        </Panel>
      </div>

      <Panel>
        <PanelHead title="最近出口回执" subtitle={`${receipts.length} 条 · 记录每次请求实际使用的出口与代理`} />
        <div className="max-h-[360px] overflow-auto p-4">
          {receipts.length === 0 ? (
            <EmptyState icon="◇" title="暂无出口回执" hint="配置出口策略并运行压测后这里会显示出口记录" />
          ) : (
            <table className="w-full text-left text-xs">
              <thead className="text-muted-fg">
                <tr>
                  <th className="py-1 pr-3">时间</th>
                  <th className="py-1 pr-3">任务</th>
                  <th className="py-1 pr-3">模式</th>
                  <th className="py-1 pr-3">代理</th>
                  <th className="py-1">目标</th>
                </tr>
              </thead>
              <tbody>
                {receipts.map(receipt => (
                  <tr key={receipt.id} className="border-t border-border">
                    <td className="py-1 pr-3 text-muted-fg">{receipt.at}</td>
                    <td className="py-1 pr-3">{receipt.task_id || '—'}</td>
                    <td className="py-1 pr-3">{receipt.mode}</td>
                    <td className="mono py-1 pr-3">{receipt.proxy || '直连'}</td>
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
  const queryClient = useQueryClient()
  const confirm = useConfirm()
  const listQuery = useQuery({ queryKey: ['remote-mcp'], queryFn: api.listRemoteMCP })
  const [name, setName] = useState('')
  const [url, setUrl] = useState('')
  const [token, setToken] = useState('')

  const saveMutation = useMutation({
    mutationFn: () => api.saveRemoteMCP({ name: name.trim(), url: url.trim(), token: token.trim(), enabled: true }),
    onSuccess: () => {
      toast.success('远程 MCP 已保存并重新发现工具')
      setName('')
      setUrl('')
      setToken('')
      void queryClient.invalidateQueries({ queryKey: ['remote-mcp'] })
    },
    onError: error => toast.error(`保存失败：${errorText(error)}`),
  })

  const testMutation = useMutation({
    mutationFn: (server: { name?: string; url?: string }) => api.testRemoteMCP(server),
    onSuccess: result => toast[result.ok ? 'success' : 'error'](
      result.ok ? `连接成功，发现 ${result.tools?.length ?? 0} 个工具` : result.error || '连接失败',
    ),
    onError: error => toast.error(`测试失败：${errorText(error)}`),
  })

  const deleteMutation = useMutation({
    mutationFn: (serverName: string) => api.deleteRemoteMCP(serverName),
    onSuccess: () => {
      toast.success('远程 MCP 已删除')
      void queryClient.invalidateQueries({ queryKey: ['remote-mcp'] })
    },
    onError: error => toast.error(`删除失败：${errorText(error)}`),
  })

  const servers = listQuery.data?.servers ?? []

  return (
    <div className="flex flex-col gap-4">
      <Panel>
        <PanelHead title="接入远程 MCP" subtitle="工具以 remote__<服务>__<工具> 注册，只读工具自动标注，令牌只写不读" />
        <div className="grid gap-3 p-4 sm:grid-cols-4">
          <Field label="服务名">
            <input className="input mono" value={name} placeholder="lark" onChange={event => setName(event.target.value)} />
          </Field>
          <Field label="地址">
            <input className="input mono" value={url} placeholder="https://mcp.example.com/mcp" onChange={event => setUrl(event.target.value)} />
          </Field>
          <Field label="令牌（可选）">
            <input className="input mono" type="password" value={token} onChange={event => setToken(event.target.value)} />
          </Field>
          <div className="flex items-end">
            <button
              className="btn btn-primary"
              disabled={!name.trim() || !url.trim() || saveMutation.isPending}
              onClick={() => saveMutation.mutate()}
            >
              {saveMutation.isPending ? '保存中…' : '保存并发现工具'}
            </button>
          </div>
        </div>
      </Panel>
      <Panel>
        <PanelHead title="已接入服务" subtitle={`${servers.length} 个远程 MCP`} />
        <div className="flex flex-col gap-2 p-4">
          {listQuery.isLoading ? (
            <TableSkeleton rows={3} />
          ) : servers.length === 0 ? (
            <EmptyState icon="◇" title="暂无远程 MCP" hint="保存一个服务地址后自动发现工具" />
          ) : (
            servers.map(server => (
              <div key={server.name} className="rounded-lg border border-border px-3 py-2">
                <div className="flex flex-wrap items-center gap-2">
                  <StatusBadge tone={server.enabled ? 'good' : 'info'}>{server.enabled ? '启用' : '停用'}</StatusBadge>
                  <span className="text-sm text-foreground">{server.name}</span>
                  <span className="mono min-w-0 flex-1 truncate text-xs text-muted-fg">{server.url}</span>
                  <button className="btn btn-secondary h-7 text-xs" onClick={() => testMutation.mutate({ name: server.name })}>
                    测试
                  </button>
                  <button
                    className="text-xs text-danger hover:underline"
                    onClick={async () => {
                      const ok = await confirm({
                        title: '删除远程 MCP',
                        message: `确定删除 ${server.name} 吗？其注册的工具会一并移除`,
                        confirmText: '删除',
                        danger: true,
                      })
                      if (ok) deleteMutation.mutate(server.name)
                    }}
                  >
                    删除
                  </button>
                </div>
                <div className="mt-1 text-xs text-muted-fg">
                  工具 {server.tools?.length ?? 0} 个{server.last_error ? ` · 最近错误：${server.last_error}` : ''}
                </div>
              </div>
            ))
          )}
        </div>
      </Panel>
    </div>
  )
}

const UPDATE_STATUS_LABEL: Record<string, string> = {
  UPDATE_STATUS_APPLIED: '已换装',
  UPDATE_STATUS_FAILED: '失败',
  UPDATE_STATUS_ROLLED_BACK: '已回滚',
}

function updateStatusTone(status?: string): 'good' | 'bad' | 'warn' | 'muted' {
  if (status === 'UPDATE_STATUS_APPLIED') return 'good'
  if (status === 'UPDATE_STATUS_FAILED') return 'bad'
  if (status === 'UPDATE_STATUS_ROLLED_BACK') return 'warn'
  return 'muted'
}

const DOWNLOAD_PHASE_LABEL: Record<string, string> = {
  UPDATE_DOWNLOAD_PHASE_IDLE: '空闲',
  UPDATE_DOWNLOAD_PHASE_DOWNLOADING: '下载中',
  UPDATE_DOWNLOAD_PHASE_VERIFYING: '校验中',
  UPDATE_DOWNLOAD_PHASE_READY: '已就绪',
  UPDATE_DOWNLOAD_PHASE_APPLYING: '换装中',
  UPDATE_DOWNLOAD_PHASE_FAILED: '下载失败',
  UPDATE_DOWNLOAD_PHASE_CANCELED: '已取消',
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
        toast.success(`发现新版本 ${result.latest_version ?? ''}`)
      } else {
        toast.info('当前已是最新版本')
      }
    },
    onError: error => toast.error(`检查更新失败：${errorText(error)}`),
  })

  const applyMutation = useMutation({
    mutationFn: (asset: { url?: string; sha256?: string; useDownloaded?: boolean }) => api.applyUpdate(asset),
    onSuccess: result => {
      setApplyResult(result)
      toast.success(result.ok ? '更新已换装，重启控制台后生效' : '更新已处理，请查看记录')
      void queryClient.invalidateQueries({ queryKey: ['update-records'] })
      void queryClient.invalidateQueries({ queryKey: ['update-download'] })
    },
    onError: error => toast.error(`应用更新失败：${errorText(error)}`),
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
      toast.info('后台下载已开始，可关闭页面或继续操作')
    },
    onError: error => toast.error(`启动后台下载失败：${errorText(error)}`),
  })

  const cancelDownloadMutation = useMutation({
    mutationFn: () => api.cancelUpdateDownload(),
    onSuccess: status => {
      queryClient.setQueryData(['update-download'], status)
      toast.info('已取消后台下载')
    },
    onError: error => toast.error(`取消下载失败：${errorText(error)}`),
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
          title="检查更新"
          subtitle="从 GitHub Release 检查新版本，下载后校验 SHA256 并原子换装，失败自动回滚"
          actions={
            <button
              type="button"
              className="btn btn-sm btn-primary"
              disabled={checkMutation.isPending}
              onClick={() => checkMutation.mutate()}
            >
              {checkMutation.isPending ? '检查中…' : '检查更新'}
            </button>
          }
        />
        <div className="flex flex-col gap-3 p-4 text-xs">
          {!check ? (
            <EmptyState icon="⟳" title="尚未检查更新" hint="点击右上角「检查更新」获取最新版本与平台安装包信息" />
          ) : (
            <>
              <div className="grid grid-cols-2 gap-2 sm:grid-cols-4">
                <Kpi label="当前版本" value={check.current_version || '—'} />
                <Kpi label="最新版本" value={check.latest_version || '—'} />
                <Kpi label="是否有更新" value={check.has_update ? '有' : '无'} />
                <Kpi label="平台安装包" value={asset?.name || '—'} />
              </div>
              {release?.notes ? (
                <div className="rounded-lg border border-border px-3 py-2">
                  <div className="mb-1 text-[11px] font-medium text-muted-fg">
                    发布说明{release.published_at ? ` · ${release.published_at}` : ''}
                  </div>
                  <pre className="max-h-48 overflow-auto whitespace-pre-wrap break-words font-sans text-[11.5px] text-foreground">
                    {release.notes}
                  </pre>
                </div>
              ) : null}
              {asset ? (
                <div className="rounded-lg border border-border px-3 py-2 text-[11.5px] text-muted-fg">
                  <div>
                    安装包：<span className="mono text-foreground">{asset.name || '—'}</span>
                    {asset.size ? ` · ${asset.size} bytes` : ''}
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
                      {startDownloadMutation.isPending ? '启动中…' : downloadActive ? '后台下载中…' : '后台下载'}
                    </button>
                    <button
                      type="button"
                      className="btn btn-sm"
                      disabled={applyMutation.isPending || downloadActive}
                      onClick={async () => {
                        const ok = await confirm({
                          title: '应用更新',
                          message: `将下载 ${check.latest_version ?? ''} 并原子替换当前二进制，失败会自动回滚。确定继续吗？`,
                          confirmText: '下载并换装',
                          danger: true,
                        })
                        if (ok) {
                          applyMutation.mutate({ url: asset.url ?? '', sha256: asset.sha256 ?? '' })
                        }
                      }}
                    >
                      {applyMutation.isPending ? '下载校验中…' : '下载并换装'}
                    </button>
                    <a className="btn btn-sm" href={asset.url} target="_blank" rel="noopener">
                      手动下载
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
                          {DOWNLOAD_PHASE_LABEL[download.phase] ?? download.phase}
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
                            取消下载
                          </button>
                        ) : null}
                        {download.phase === 'UPDATE_DOWNLOAD_PHASE_READY' ? (
                          <button
                            type="button"
                            className="btn btn-primary btn-sm ml-auto"
                            disabled={applyMutation.isPending}
                            onClick={() => applyMutation.mutate({ useDownloaded: true })}
                          >
                            {applyMutation.isPending ? '换装中…' : '安装已下载更新'}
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
                              {toByteNumber(download.total_bytes) ? `${downloadPercent(download)}%` : '下载中'}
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
                    {applyResult.ok ? '更新已换装' : '更新未完成'}
                  </div>
                  {applyResult.backup ? <div className="text-muted-fg">备份文件：{applyResult.backup}</div> : null}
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
          title="更新记录"
          subtitle={`${records.length} 条记录`}
          actions={
            <button
              type="button"
              className="btn btn-sm"
              disabled={recordsQuery.isFetching}
              onClick={() => void recordsQuery.refetch()}
            >
              {recordsQuery.isFetching ? '刷新中…' : '刷新'}
            </button>
          }
        />
        <div className="flex flex-col gap-2 p-4">
          {recordsQuery.isLoading ? (
            <TableSkeleton rows={3} />
          ) : records.length === 0 ? (
            <EmptyState icon="◇" title="暂无更新记录" hint="应用一次更新后这里会保留版本、校验值与结果" />
          ) : (
            records.map((record, index) => (
              <div
                key={`${record.version}-${record.at ?? index}`}
                className="rounded-lg border border-border px-3 py-2 text-xs"
              >
                <div className="flex flex-wrap items-center gap-2">
                  <StatusBadge tone={updateStatusTone(record.status)}>
                    {UPDATE_STATUS_LABEL[record.status ?? ''] ?? record.status ?? '未知'}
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
  const [tab, setTab] = useState<TabKey>('requirement')

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center gap-1">
        {TABS.map(item => (
          <button
            key={item.key}
            className={`btn h-8 px-3 text-xs ${tab === item.key ? 'btn-primary' : 'btn-secondary'}`}
            onClick={() => setTab(item.key)}
          >
            {item.label}
          </button>
        ))}
      </div>
      {tab === 'requirement' && <RequirementTab />}
      {tab === 'assets' && <AssetsTab />}
      {tab === 'graph' && <GraphTab />}
      {tab === 'regression' && <RegressionTab />}
      {tab === 'egress' && <EgressTab />}
      {tab === 'mcp' && <MCPTab />}
      {tab === 'update' && <UpdateTab />}
    </div>
  )
}
