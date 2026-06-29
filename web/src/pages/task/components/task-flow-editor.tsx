/**
 * 任务创建「积木模式」：不绑定用例的内存流程编辑器
 *
 * 复用场景编排的积木面板 / 画布 / 检查器，新建任务前先用积木拼出流程，
 * 再走 FlowService 校验与编译成可执行配置，直接产出任务配置。
 *
 * [EN] In-memory flow editor embedded in task creation, reusing scenario canvas blocks.
 */
import { useMemo, useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import {
  IconAlertTriangle,
  IconChecklist,
  IconSettings,
  IconWand,
} from '@tabler/icons-react'
import { toast } from 'sonner'
import { errorText, flowApi } from '@/lib/api'
import { translate, useI18n } from '@/lib/i18n'
import type {
  V1Flow,
  V1FlowEdge,
  V1FlowIssue,
  V1FlowNode,
  V1FlowNodeType,
} from '@/lib/api/business'
import { FlowCanvas } from '@/pages/cases/scenario/flow-canvas'
import { FlowInspector } from '@/pages/cases/scenario/flow-inspector'
import { FlowPalette } from '@/pages/cases/scenario/flow-palette'
import { FlowSettingsDialog, type SettingsTab } from '@/pages/cases/scenario/flow-settings-dialog'
import { NODE_TYPE, createNode, metaOf } from '@/pages/cases/scenario/node-catalog'
import {
  autoLayout,
  cloneFlow,
  mergeVariables,
  NODE_HEIGHT,
  NODE_WIDTH,
  normalizeFlow,
  type Point,
} from '@/pages/cases/scenario/flow-utils'

function createDefaultFlow(): V1Flow {
  const node = createNode(NODE_TYPE.HTTP_REQUEST, [])
  node.id = 'step_1'
  node.name = translate('task.flow.defaultStepName', { index: 1 })
  return {
    layout: 'apis',
    settings: {
      protocol: 'http',
      host: 'http://127.0.0.1:8080',
      concurrency: '10',
      requests: '100',
    },
    nodes: [node],
    edges: [],
    variables: [],
  }
}

function hasIssueFor(issues: V1FlowIssue[], nodeId: string): number {
  return issues.filter(issue => issue.node_id === nodeId || issue.node_id?.endsWith(`/${nodeId}`)).length
}

export function TaskFlowEditor({
  onUseConfig,
}: {
  /** 编译成功后回传 YAML / JSON，交给任务创建页的配置模式 */
  onUseConfig: (config: { yaml: string; json: string }) => void
}) {
  const { t } = useI18n()
  const [flow, setFlow] = useState<V1Flow>(() => createDefaultFlow())
  const [positions, setPositions] = useState<Record<string, Point>>(() => autoLayout(createDefaultFlow()))
  const [selectedNodeId, setSelectedNodeId] = useState<string | null>(null)
  const [selectedEdgeId, setSelectedEdgeId] = useState<string | null>(null)
  const [issues, setIssues] = useState<V1FlowIssue[]>([])
  const [settingsOpen, setSettingsOpen] = useState<SettingsTab | null>(null)
  const [fitSignal, setFitSignal] = useState(1)

  const selectedNode = useMemo(
    () => (flow.nodes ?? []).find(node => node.id === selectedNodeId) ?? null,
    [flow, selectedNodeId],
  )
  const selectedEdge = useMemo(
    () => (flow.edges ?? []).find(edge => `${edge?.from}->${edge?.to}` === selectedEdgeId) ?? null,
    [flow, selectedEdgeId],
  )

  const updateFlow = (updater: (current: V1Flow) => V1Flow, normalize = false) => {
    setFlow(current => {
      const next = updater(current)
      return normalize ? normalizeFlow(next) : next
    })
  }

  /** 给新节点找一块不压住现有节点的位置：撞上就把候选点往下让 */
  const freeSpot = (base: Point, existing: Record<string, Point>): Point => {
    const candidates = Object.entries(existing)
    const gapX = 24
    const gapY = 24
    let next = { x: base.x, y: base.y }
    for (let step = 0; step < 60; step += 1) {
      const blocked = candidates.some(([, point]) =>
        Math.abs(point.x - next.x) < NODE_WIDTH + gapX &&
        Math.abs(point.y - next.y) < NODE_HEIGHT + gapY,
      )
      if (!blocked) break
      next = { x: next.x, y: next.y + NODE_HEIGHT + 32 }
    }
    return next
  }

  const addNode = (type: V1FlowNodeType, position?: Point) => {
    const node = createNode(type, flow.nodes ?? [])
    const nextFlow: V1Flow = { ...flow, nodes: [...(flow.nodes ?? []), node] }
    let target: Point
    if (position) {
      target = position
    } else {
      // 点击添加：优先接在选中节点下面，否则走自动布局，再避开重叠
      const anchor = selectedNodeId ? positions[selectedNodeId] : undefined
      const fallback = anchor
        ? { x: anchor.x, y: anchor.y + NODE_HEIGHT + 32 }
        : autoLayout(nextFlow)[node.id as string] ?? { x: 0, y: 0 }
      target = freeSpot(fallback, positions)
    }
    setPositions(prev => ({ ...prev, [node.id as string]: target }))
    setFlow(nextFlow)
    setSelectedNodeId(node.id ?? null)
    setSelectedEdgeId(null)
    // 拖入画布时尊重落点，点击添加时重新居中让新节点一眼可见
    if (!position) setFitSignal(signal => signal + 1)
  }

  const handleConnect = (from: string, to: string) => {
    updateFlow(
      current => ({
        ...current,
        edges: [...(current.edges ?? []), { from, to, condition: '' }],
      }),
      true,
    )
  }

  const handleDeleteNode = (id: string) => {
    updateFlow(
      current => ({
        ...current,
        nodes: (current.nodes ?? []).filter(node => node.id !== id),
        edges: (current.edges ?? []).filter(edge => edge?.from !== id && edge?.to !== id),
      }),
      true,
    )
    setPositions(prev => {
      if (!(id in prev)) return prev
      const next = { ...prev }
      delete next[id]
      return next
    })
    setSelectedNodeId(current => (current === id ? null : current))
    setSelectedEdgeId(null)
  }

  const handleDuplicateNode = (id: string) => {
    const source = (flow.nodes ?? []).find(node => node.id === id)
    if (!source) return
    const taken = new Set<string>()
    for (const node of flow.nodes ?? []) {
      if (node.id) taken.add(node.id)
      if (node.name) taken.add(node.name)
    }
    let copyId = `${source.id}_copy`
    let index = 1
    while (taken.has(copyId)) {
      index += 1
      copyId = `${source.id}_copy${index}`
    }
    const meta = metaOf(source.type)
    const copy: V1FlowNode = cloneFlow(source)
    copy.id = copyId
    if (meta.request) copy.name = copyId
    else if (copy.name) copy.name = `${copy.name}${t('task.flow.copyNameSuffix')}${index > 1 ? ` ${index}` : ''}`
    const sourcePos = positions[id] ?? autoLayout(flow)[id] ?? { x: 0, y: 0 }
    setPositions(prev => ({ ...prev, [copyId]: { x: sourcePos.x, y: sourcePos.y + 130 } }))
    setFlow({ ...flow, nodes: [...(flow.nodes ?? []), copy] })
    setSelectedNodeId(copyId)
    setSelectedEdgeId(null)
  }

  const handleToggleNode = (id: string) => {
    updateFlow(current => ({
      ...current,
      nodes: (current.nodes ?? []).map(node =>
        node.id === id ? { ...node, enabled: node.enabled === false ? undefined : false } : node,
      ),
    }))
  }

  const handleChangeNode = (next: V1FlowNode) => {
    updateFlow(current => ({
      ...current,
      nodes: (current.nodes ?? []).map(node => (node.id === next.id ? next : node)),
    }))
  }

  const handleChangeEdge = (next: V1FlowEdge) => {
    updateFlow(
      current => ({
        ...current,
        edges: (current.edges ?? []).map(edge =>
          edge?.from === next.from && edge?.to === next.to ? next : edge,
        ),
      }),
      true,
    )
  }

  const handleDeleteEdge = (edge: V1FlowEdge) => {
    updateFlow(
      current => ({
        ...current,
        edges: (current.edges ?? []).filter(item => !(item?.from === edge.from && item?.to === edge.to)),
      }),
      true,
    )
    setSelectedEdgeId(null)
  }

  const handleMoveNode = (id: string, position: Point) => {
    setPositions(prev => ({ ...prev, [id]: position }))
  }

  const handleMergeVariables = (record: Record<string, string>) => {
    updateFlow(current => ({ ...current, variables: mergeVariables(current.variables, record) }))
  }

  const validate = useMutation({
    mutationFn: () => flowApi.validateFlow({ flow }),
    onSuccess: resp => {
      setIssues(resp.issues ?? [])
      if (resp.ok) toast.success(t('task.flow.toast.validateOk'))
      else
        toast.warning(t('task.flow.toast.validateIssues', { count: resp.issues?.length ?? 0 }), {
          description: resp.issues?.[0]?.message,
        })
    },
    onError: error => toast.error(t('task.flow.toast.validateFailed'), { description: errorText(error) }),
  })

  const compile = useMutation({
    mutationFn: () => flowApi.compileFlow({ flow }),
    onSuccess: resp => {
      setIssues([])
      onUseConfig({ yaml: resp.yaml ?? '', json: resp.json ?? '' })
      toast.success(t('task.flow.toast.compiled'))
    },
    onError: error => toast.error(t('task.flow.toast.compileFailed'), { description: errorText(error) }),
  })

  const relayout = () => {
    setPositions(autoLayout(flow))
    setFitSignal(signal => signal + 1)
  }

  return (
    <div className="flex flex-col gap-3 border-t border-border px-5 py-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="flex flex-col gap-0.5">
          <h3 className="text-sm font-semibold">{t('task.flow.title')}</h3>
          <span className="text-[11px] text-subtle">
            {t('task.flow.subtitle')}
          </span>
        </div>
        <div className="flex flex-wrap items-center gap-2">
          <button type="button" className="btn btn-sm" onClick={relayout}>
            <IconWand size={14} stroke={1.8} /> {t('task.flow.action.relayout')}
          </button>
          <button type="button" className="btn btn-sm" onClick={() => setSettingsOpen('load')}>
            <IconSettings size={14} stroke={1.8} /> {t('task.flow.action.settings')}
          </button>
          <button
            type="button"
            className="btn btn-sm"
            disabled={validate.isPending}
            onClick={() => validate.mutate()}
          >
            <IconChecklist size={14} stroke={1.8} /> {validate.isPending ? t('task.flow.action.validating') : t('task.flow.action.validate')}
          </button>
          <button
            type="button"
            className="btn btn-sm btn-primary"
            disabled={compile.isPending}
            onClick={() => compile.mutate()}
          >
            {compile.isPending ? t('task.flow.action.compiling') : t('task.flow.action.compile')}
          </button>
        </div>
      </div>

      {issues.length > 0 ? (
        <div className="flex flex-col gap-1 rounded-[10px] border border-border bg-background px-3 py-2 text-xs text-danger">
          <span className="flex items-center gap-1.5 font-medium">
            <IconAlertTriangle size={14} stroke={1.8} /> {t('task.flow.issuesFound', { count: issues.length })}
          </span>
          {issues.slice(0, 6).map((issue, index) => (
            <span key={index} className="text-[11px]">
              {issue.node_id ? `${issue.node_id}(${issue.field}): ` : ''}
              {issue.message}
            </span>
          ))}
        </div>
      ) : null}

      <div className="flow-flow-editor">
        <FlowPalette onAdd={type => addNode(type)} />
        <div className="flex min-h-0 min-w-0 flex-1 flex-col">
          <FlowCanvas
            flow={flow}
            positions={positions}
            selectedNodeId={selectedNodeId}
            selectedEdgeId={selectedEdgeId}
            issues={issues}
            fitSignal={fitSignal}
            onSelectNode={id => {
              setSelectedNodeId(id)
              if (id) setSelectedEdgeId(null)
            }}
            onSelectEdge={id => {
              setSelectedEdgeId(id)
              if (id) setSelectedNodeId(null)
            }}
            onMoveNode={handleMoveNode}
            onConnect={handleConnect}
            onDropNode={(type, position) => addNode(type, position)}
            onDuplicateNode={handleDuplicateNode}
            onToggleNode={handleToggleNode}
            onDeleteNode={handleDeleteNode}
          />
          <div className="flex flex-wrap items-center gap-3 border-t border-border px-3 py-1.5 text-[11px] text-subtle">
            <span>{t('task.flow.stats.nodes', { count: flow.nodes?.length ?? 0 })}</span>
            <span>{t('task.flow.stats.edges', { count: flow.edges?.length ?? 0 })}</span>
            <span>{t('task.flow.stats.variables', { count: flow.variables?.length ?? 0 })}</span>
            <span>
              {t('task.flow.stats.issueNodes', {
                count: selectedNode ? hasIssueFor(issues, selectedNode.id as string) : 0,
              })}
            </span>
            <span className="ml-auto">{t('task.flow.compileHint')}</span>
          </div>
        </div>
        <aside className="flex w-[min(360px,42vw)] shrink-0 flex-col border-l border-border bg-card max-md:hidden">
          <div className="flex min-h-0 flex-1 flex-col">
            <FlowInspector
              caseId=""
              flow={flow}
              node={selectedNode}
              edge={selectedEdge}
              issues={issues}
              onChangeNode={handleChangeNode}
              onDeleteNode={handleDeleteNode}
              onDuplicateNode={handleDuplicateNode}
              onToggleNode={handleToggleNode}
              onChangeEdge={handleChangeEdge}
              onDeleteEdge={handleDeleteEdge}
              onMergeVariables={handleMergeVariables}
              onSelectNode={id => {
                setSelectedNodeId(id)
                setSelectedEdgeId(null)
              }}
            />
          </div>
        </aside>
      </div>

      {settingsOpen ? (
        <FlowSettingsDialog
          flow={flow}
          initialTab={settingsOpen}
          onClose={() => setSettingsOpen(null)}
          onApply={next => {
            updateFlow(current => ({
              ...current,
              variables: next.variables,
              settings: next.settings,
            }))
          }}
        />
      ) : null}
    </div>
  )
}
