/**
 * 积木画布：基于 @xyflow/react 的节点/连线编辑
 *
 * 画布只负责展示与交互（拖拽、连线、选中），节点坐标存在组件外部的 positions 状态里；
 * 真正的保存结构仍是统一 Flow IR，坐标只在本地记忆。
 *
 * [EN] React Flow canvas: renders flow IR nodes/edges and emits selection/connect/move events.
 */
import { useEffect, useMemo, useRef, useState } from 'react'
import {
  Background,
  Controls,
  Handle,
  MarkerType,
  MiniMap,
  Panel,
  Position,
  ReactFlow,
  ReactFlowProvider,
  useReactFlow,
  type Connection,
  type Edge,
  type Node,
  type NodeProps,
  type OnNodesChange,
} from '@xyflow/react'
import '@xyflow/react/dist/style.css'
import clsx from 'clsx'
import { IconCopy, IconEye, IconEyeOff, IconSearch, IconTrash, IconX } from '@tabler/icons-react'
import type { V1Flow, V1FlowEdge, V1FlowIssue, V1FlowNode, V1FlowNodeType } from '@/lib/api/business'
import { useI18n } from '@/lib/i18n'
import { metaOf, nodeSummary, requestOf } from './node-catalog'
import { NODE_HEIGHT, NODE_WIDTH, type Point } from './flow-utils'

type FlowNodeData = {
  node: V1FlowNode
  issueCount: number
  onDuplicate: (id: string) => void
  onToggleEnabled: (id: string) => void
  onDelete: (id: string) => void
}

type FlowRfNode = Node<FlowNodeData, 'flowNode'>
type FlowRfEdge = Edge<{ condition?: string }>

function toneText(tone: string): string {
  return tone.split(' ').find(item => item.startsWith('text-')) ?? ''
}

function toneBg(tone: string): string {
  return tone.split(' ').find(item => item.startsWith('bg-')) ?? ''
}

function stop(event: React.MouseEvent): void {
  event.stopPropagation()
}

function FlowNodeCard({ data, selected }: NodeProps<FlowRfNode>) {
  const { node, issueCount, onDuplicate, onToggleEnabled, onDelete } = data
  const { t } = useI18n()
  const meta = metaOf(node.type)
  const Icon = meta.icon
  const disabled = node.enabled === false
  const badges: Array<{ label: string; tone?: string }> = []
  if (node.retry && node.retry > 0) badges.push({ label: t('cases.canvas.badge.retry', { count: node.retry }) })
  if (node.timeout) badges.push({ label: t('cases.canvas.badge.timeout', { value: node.timeout }) })
  if (node.condition?.trim()) badges.push({ label: t('cases.canvas.badge.condition') })
  if (node.think_time?.delay) badges.push({ label: t('cases.canvas.badge.thinkTime', { value: node.think_time.delay }) })
  const request = requestOf(node)
  if (request?.repeat && request.repeat > 1) badges.push({ label: t('cases.canvas.badge.repeat', { count: request.repeat }) })
  if (request?.once) badges.push({ label: t('cases.canvas.badge.once') })
  if (disabled) badges.push({ label: t('cases.canvas.badge.disabled'), tone: 'is-muted' })
  if (issueCount > 0) badges.push({ label: t('cases.canvas.badge.issues', { count: issueCount }), tone: 'is-bad' })

  return (
    <div
      className={clsx(
        'flow-node-card',
        selected && 'is-selected',
        disabled && 'is-disabled',
        issueCount > 0 && 'has-issue',
      )}
      style={{ width: NODE_WIDTH }}
    >
      <Handle type="target" position={Position.Left} className="flow-handle" />
      <div className="flow-node-head">
        <span className={clsx('flow-node-icon', toneText(meta.tone))}>
          <Icon size={15} stroke={1.9} />
        </span>
        <div className="min-w-0 flex-1">
          <div className="flow-node-title" title={node.name || node.id}>
            {node.name || meta.label}
          </div>
          <div className="flow-node-kind">{meta.label}</div>
        </div>
        <div className="flow-node-actions nodrag nopan">
          <button
            type="button"
            title={disabled ? t('cases.canvas.enableNode') : t('cases.canvas.disableNode')}
            onClick={event => {
              stop(event)
              onToggleEnabled(node.id as string)
            }}
          >
            {disabled ? <IconEye size={12} stroke={1.8} /> : <IconEyeOff size={12} stroke={1.8} />}
          </button>
          <button
            type="button"
            title={t('cases.canvas.duplicateNode')}
            onClick={event => {
              stop(event)
              onDuplicate(node.id as string)
            }}
          >
            <IconCopy size={12} stroke={1.8} />
          </button>
          <button
            type="button"
            title={t('cases.canvas.deleteNode')}
            onClick={event => {
              stop(event)
              onDelete(node.id as string)
            }}
          >
            <IconTrash size={12} stroke={1.8} />
          </button>
        </div>
      </div>
      <div className="flow-node-summary" title={nodeSummary(node)}>
        {nodeSummary(node)}
      </div>
      <div className="flow-node-foot">
        <span className={clsx('flow-node-strip', toneBg(meta.tone))} />
        <div className="flow-node-badges">
          {badges.slice(0, 4).map((badge, index) => (
            <span key={index} className={clsx('flow-node-badge', badge.tone)}>
              {badge.label}
            </span>
          ))}
        </div>
      </div>
      <Handle type="source" position={Position.Right} className="flow-handle" />
    </div>
  )
}

const nodeTypes = { flowNode: FlowNodeCard }

export interface FlowCanvasProps {
  flow: V1Flow
  positions: Record<string, Point>
  selectedNodeId: string | null
  selectedEdgeId: string | null
  issues: V1FlowIssue[]
  fitSignal: number
  onSelectNode: (id: string | null) => void
  onSelectEdge: (id: string | null) => void
  onMoveNode: (id: string, position: Point) => void
  onConnect: (from: string, to: string) => void
  onDropNode: (type: V1FlowNodeType, position: Point) => void
  onDuplicateNode: (id: string) => void
  onToggleNode: (id: string) => void
  onDeleteNode: (id: string) => void
}

function issueCountFor(issues: V1FlowIssue[], nodeId: string): number {
  return issues.filter(issue => issue.node_id === nodeId || issue.node_id?.endsWith(`/${nodeId}`)).length
}

function FlowCanvasInner(props: FlowCanvasProps) {
  const {
    flow,
    positions,
    selectedNodeId,
    selectedEdgeId,
    issues,
    fitSignal,
    onSelectNode,
    onSelectEdge,
    onMoveNode,
    onConnect,
    onDropNode,
    onDuplicateNode,
    onToggleNode,
    onDeleteNode,
  } = props
  const { t, locale } = useI18n()
  const instance = useReactFlow()
  const lastFit = useRef(0)
  const [locateOpen, setLocateOpen] = useState(false)
  const [locateKeyword, setLocateKeyword] = useState('')
  const locateInputRef = useRef<HTMLInputElement>(null)

  const openLocate = () => {
    setLocateOpen(true)
    window.setTimeout(() => locateInputRef.current?.focus(), 0)
  }

  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'k') {
        event.preventDefault()
        openLocate()
        return
      }
      if (event.key === 'Escape' && locateOpen) {
        setLocateOpen(false)
        setLocateKeyword('')
      }
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [locateOpen])

  const locateResults = useMemo(() => {
    const query = locateKeyword.trim().toLowerCase()
    const nodes = (flow.nodes ?? []).filter((node): node is V1FlowNode & { id: string } => Boolean(node?.id))
    if (!query) return nodes.slice(0, 30)
    return nodes
      .filter(node => {
        const meta = metaOf(node.type)
        return [node.name, node.id, meta.label, nodeSummary(node), requestOf(node)?.path, requestOf(node)?.url]
          .filter(Boolean)
          .join(' ')
          .toLowerCase()
          .includes(query)
      })
      .slice(0, 30)
  }, [flow.nodes, locateKeyword, locale])

  const locateNode = (id: string) => {
    const position = positions[id] ?? { x: 0, y: 0 }
    onSelectEdge(null)
    onSelectNode(id)
    void instance.setCenter(position.x + NODE_WIDTH / 2, position.y + NODE_HEIGHT / 2, {
      zoom: 1,
      duration: 220,
    })
    setLocateOpen(false)
    setLocateKeyword('')
  }

  useEffect(() => {
    if (fitSignal <= 0 || fitSignal === lastFit.current) return
    lastFit.current = fitSignal
    const timer = window.setTimeout(() => {
      void instance.fitView({ padding: 0.2, duration: 180 })
    }, 60)
    return () => window.clearTimeout(timer)
  }, [fitSignal, instance])

  const rfNodes = useMemo<FlowRfNode[]>(() => {
    return (flow.nodes ?? [])
      .filter((node): node is V1FlowNode & { id: string } => Boolean(node?.id))
      .map(node => {
        const position = positions[node.id] ?? { x: 0, y: 0 }
        return {
          id: node.id,
          type: 'flowNode',
          position,
          selected: node.id === selectedNodeId,
          draggable: true,
          data: {
            node,
            issueCount: issueCountFor(issues, node.id),
            onDuplicate: onDuplicateNode,
            onToggleEnabled: onToggleNode,
            onDelete: onDeleteNode,
          },
        }
      })
  }, [flow.nodes, positions, selectedNodeId, issues, onDuplicateNode, onToggleNode, onDeleteNode])

  const rfEdges = useMemo<FlowRfEdge[]>(() => {
    return (flow.edges ?? [])
      .filter((edge): edge is V1FlowEdge & { from: string; to: string } => Boolean(edge?.from && edge?.to))
      .map(edge => {
        const id = `${edge.from}->${edge.to}`
        const condition = edge.condition?.trim()
        return {
          id,
          source: edge.from,
          target: edge.to,
          type: 'smoothstep',
          selected: id === selectedEdgeId,
          markerEnd: { type: MarkerType.ArrowClosed, width: 14, height: 14 },
          label: condition || undefined,
          labelStyle: { fontSize: 10, fontFamily: 'var(--font-mono)', fill: 'var(--muted-foreground)' },
          labelBgStyle: { fill: 'var(--card)', stroke: 'var(--border)' },
          data: { condition: edge.condition },
        }
      })
  }, [flow.edges, selectedEdgeId])

  const handleNodesChange: OnNodesChange<FlowRfNode> = changes => {
    for (const change of changes.getByType('position')) {
      if (change.position) onMoveNode(change.id, change.position)
    }
  }

  const handleConnect = (connection: Connection) => {
    if (!connection.source || !connection.target) return
    if (connection.source === connection.target) return
    onConnect(connection.source, connection.target)
  }

  const handleDrop = (event: React.DragEvent<HTMLDivElement>) => {
    event.preventDefault()
    const type = event.dataTransfer.getData('application/x-go-stress-node-type')
    if (!type) return
    const position = instance.screenToFlowPosition({ x: event.clientX, y: event.clientY })
    onDropNode(type as V1FlowNodeType, { x: position.x - NODE_WIDTH / 2, y: position.y - 40 })
  }

  return (
    <div
      className="flow-canvas relative h-full w-full"
      onDragOver={event => {
        event.preventDefault()
        event.dataTransfer.dropEffect = 'copy'
      }}
      onDrop={handleDrop}
    >
      <ReactFlow
        nodes={rfNodes}
        edges={rfEdges}
        nodeTypes={nodeTypes}
        onNodesChange={handleNodesChange}
        onConnect={handleConnect}
        onNodeClick={(_event, node) => onSelectNode(node.id)}
        onEdgeClick={(_event, edge) => onSelectEdge(edge.id)}
        onPaneClick={() => {
          onSelectNode(null)
          onSelectEdge(null)
        }}
        fitView
        fitViewOptions={{ padding: 0.2 }}
        minZoom={0.25}
        maxZoom={1.75}
        deleteKeyCode={null}
        proOptions={{ hideAttribution: true }}
        defaultEdgeOptions={{ type: 'smoothstep' }}
      >
        <Panel position="top-left" className="m-3">
          {locateOpen ? (
            <div className="flex w-[300px] flex-col overflow-hidden rounded-[10px] border border-border bg-card shadow-lg">
              <div className="flex items-center gap-1.5 border-b border-border px-2.5 py-2">
                <IconSearch size={14} stroke={1.8} className="shrink-0 text-subtle" />
                <input
                  ref={locateInputRef}
                  className="min-w-0 flex-1 bg-transparent text-xs text-foreground outline-none placeholder:text-subtle"
                  value={locateKeyword}
                  placeholder={t('cases.canvas.locatePlaceholder')}
                  onChange={event => setLocateKeyword(event.target.value)}
                  onKeyDown={event => {
                    if (event.key === 'Enter' && locateResults[0]) {
                      event.preventDefault()
                      locateNode(locateResults[0].id)
                    }
                  }}
                />
                <button
                  type="button"
                  className="rounded p-0.5 text-subtle hover:bg-muted hover:text-foreground"
                  title={t('cases.canvas.closeEsc')}
                  onClick={() => {
                    setLocateOpen(false)
                    setLocateKeyword('')
                  }}
                >
                  <IconX size={13} stroke={1.8} />
                </button>
              </div>
              <div className="max-h-[260px] overflow-auto p-1">
                {locateResults.length === 0 ? (
                  <p className="px-2 py-3 text-center text-[11px] text-subtle">{t('cases.canvas.noMatch')}</p>
                ) : (
                  locateResults.map(node => {
                    const meta = metaOf(node.type)
                    const NodeIcon = meta.icon
                    const count = issueCountFor(issues, node.id)
                    return (
                      <button
                        key={node.id}
                        type="button"
                        className="flex w-full items-center gap-2 rounded-[7px] px-2 py-1.5 text-left text-xs hover:bg-muted"
                        onClick={() => locateNode(node.id)}
                      >
                        <span
                          className={clsx(
                            'flow-node-icon shrink-0',
                            meta.tone.split(' ').find(token => token.startsWith('text-')),
                          )}
                        >
                          <NodeIcon size={12} stroke={1.9} />
                        </span>
                        <span className="min-w-0 flex-1">
                          <span className="block truncate font-medium text-foreground">
                            {node.name || meta.label}
                          </span>
                          <span className="block truncate text-[10px] text-subtle">
                            {meta.label} · {nodeSummary(node)}
                          </span>
                        </span>
                        {count > 0 ? (
                          <span className="shrink-0 rounded bg-danger-soft px-1.5 py-0.5 text-[10px] text-danger">
                            {count}
                          </span>
                        ) : null}
                      </button>
                    )
                  })
                )}
              </div>
              <div className="border-t border-border px-2.5 py-1.5 text-[10px] text-subtle">
                {t('cases.canvas.locateFooter')}
              </div>
            </div>
          ) : (
            <button
              type="button"
              className="btn btn-xs border border-border bg-card/95 shadow-sm backdrop-blur"
              title={t('cases.canvas.locateTitle')}
              onClick={openLocate}
            >
              <IconSearch size={13} stroke={1.8} />
              {t('cases.canvas.locate')}
              <span className="ml-0.5 rounded bg-muted px-1 font-mono text-[10px] text-subtle">⌘K</span>
            </button>
          )}
        </Panel>
        <Background gap={18} size={1} color="var(--border-strong)" />
        <Controls showInteractive={false} position="bottom-right" />
        <MiniMap
          pannable
          zoomable
          position="top-right"
          style={{ width: 132, height: 88 }}
          maskColor="color-mix(in oklab, var(--muted) 65%, transparent)"
          nodeColor="var(--border-strong)"
          nodeStrokeWidth={0}
        />
      </ReactFlow>
    </div>
  )
}

export function FlowCanvas(props: FlowCanvasProps) {
  return (
    <ReactFlowProvider>
      <FlowCanvasInner {...props} />
    </ReactFlowProvider>
  )
}
