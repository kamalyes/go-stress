/**
 * 积木画布：基于 @xyflow/react 的节点/连线编辑
 *
 * 画布只负责展示与交互（拖拽、连线、选中），节点坐标存在组件外部的 positions 状态里；
 * 真正的保存结构仍是统一 Flow IR，坐标只在本地记忆。
 *
 * [EN] React Flow canvas: renders flow IR nodes/edges and emits selection/connect/move events.
 */
import { useEffect, useMemo, useRef } from 'react'
import {
  Background,
  Controls,
  Handle,
  MarkerType,
  MiniMap,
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
import { IconCopy, IconEye, IconEyeOff, IconTrash } from '@tabler/icons-react'
import type { V1Flow, V1FlowEdge, V1FlowIssue, V1FlowNode, V1FlowNodeType } from '@/lib/api/business'
import { metaOf, nodeSummary, requestOf } from './node-catalog'
import { NODE_WIDTH, type Point } from './flow-utils'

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
  const meta = metaOf(node.type)
  const Icon = meta.icon
  const disabled = node.enabled === false
  const badges: Array<{ label: string; tone?: string }> = []
  if (node.retry && node.retry > 0) badges.push({ label: `重试 ${node.retry}` })
  if (node.timeout) badges.push({ label: `超时 ${node.timeout}` })
  if (node.condition?.trim()) badges.push({ label: '条件' })
  if (node.think_time?.delay) badges.push({ label: `思考 ${node.think_time.delay}` })
  const request = requestOf(node)
  if (request?.repeat && request.repeat > 1) badges.push({ label: `重复 ${request.repeat}` })
  if (request?.once) badges.push({ label: '仅一次' })
  if (disabled) badges.push({ label: '已禁用', tone: 'is-muted' })
  if (issueCount > 0) badges.push({ label: `${issueCount} 个问题`, tone: 'is-bad' })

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
            title={disabled ? '启用节点' : '禁用节点'}
            onClick={event => {
              stop(event)
              onToggleEnabled(node.id as string)
            }}
          >
            {disabled ? <IconEye size={12} stroke={1.8} /> : <IconEyeOff size={12} stroke={1.8} />}
          </button>
          <button
            type="button"
            title="复制节点"
            onClick={event => {
              stop(event)
              onDuplicate(node.id as string)
            }}
          >
            <IconCopy size={12} stroke={1.8} />
          </button>
          <button
            type="button"
            title="删除节点"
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
  const instance = useReactFlow()
  const lastFit = useRef(0)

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
