/**
 * Agent 地图：主助手 → 子智能体 → 工具分组
 *
 * 一眼看清每个子智能体能动哪些工具、用哪个模型通道与技能；
 * 白名单里写了但助手里不存在的工具单独归到「未注册」，方便发现配置写错。
 */
import { useMemo } from 'react'
import {
  Background,
  Controls,
  Handle,
  MarkerType,
  Position,
  ReactFlow,
  ReactFlowProvider,
  type Edge,
  type Node,
  type NodeProps,
} from '@xyflow/react'
import '@xyflow/react/dist/style.css'
import clsx from 'clsx'
import type { AssistantAgentRole, AssistantToolSpec } from '@/lib/api'
import { useI18n } from '@/lib/i18n'

const COL_X = [0, 300, 660]
const ROLE_H = 112
const GROUP_H = 112
const UNKNOWN_GROUP = '__unknown__'
const ALL_GROUP = '__all__'

type MainData = { title: string; hint: string }
type RoleData = { role: AssistantAgentRole; onOpen: (role: AssistantAgentRole) => void }
type GroupData = { label: string; tools: string[]; tone: 'normal' | 'all' | 'warn'; hint?: string }

type MapNode = Node<MainData, 'main'> | Node<RoleData, 'role'> | Node<GroupData, 'toolGroup'>

function MainNode({ data }: NodeProps<Node<MainData, 'main'>>) {
  return (
    <div className="agent-map-node agent-map-main">
      <div className="text-[13px] font-semibold">{data.title}</div>
      <div className="mt-1 text-[11px] text-muted-fg">{data.hint}</div>
      <Handle type="source" position={Position.Right} />
    </div>
  )
}

function RoleNode({ data }: NodeProps<Node<RoleData, 'role'>>) {
  const { t } = useI18n()
  const { role, onOpen } = data
  return (
    <button type="button" className="agent-map-node agent-map-role" onClick={() => onOpen(role)}>
      <Handle type="target" position={Position.Left} />
      <div className="flex items-center gap-2">
        <span className="min-w-0 flex-1 truncate text-[13px] font-semibold">{role.title || role.name}</span>
        <span className={clsx('agent-map-tag', role.builtin ? 'is-info' : 'is-good')}>
          {role.builtin ? t('agents.builtin') : t('agents.custom')}
        </span>
      </div>
      <div className="mono text-[11px] text-subtle">{role.name}</div>
      <div className="mt-1.5 flex flex-wrap gap-1">
        <span className="agent-map-chip">
          {role.tools?.length ? t('agents.map.toolChip', { count: role.tools.length }) : t('agents.inheritAll')}
        </span>
        <span className="agent-map-chip">{t('agents.modelLabel', { model: role.model || t('agents.default') })}</span>
        {(role.skills ?? []).slice(0, 2).map(skill => (
          <span key={skill} className="agent-map-chip">
            {skill}
          </span>
        ))}
        {(role.skills?.length ?? 0) > 2 ? (
          <span className="agent-map-chip">+{(role.skills?.length ?? 0) - 2}</span>
        ) : null}
      </div>
      <Handle type="source" position={Position.Right} />
    </button>
  )
}

function GroupNode({ data }: NodeProps<Node<GroupData, 'toolGroup'>>) {
  const { t } = useI18n()
  return (
    <div className={clsx('agent-map-node agent-map-group', `is-${data.tone}`)} title={data.tools.join('\n')}>
      <Handle type="target" position={Position.Left} />
      <div className="flex items-center gap-2">
        <span className="min-w-0 flex-1 truncate text-[13px] font-semibold">{data.label}</span>
        <span className="text-[11px] text-subtle">{t('agents.toolCount', { count: data.tools.length })}</span>
      </div>
      <div className="mt-1 line-clamp-2 text-[11px] text-muted-fg">{data.hint ?? data.tools.join(', ')}</div>
    </div>
  )
}

const nodeTypes = { main: MainNode, role: RoleNode, toolGroup: GroupNode }

/** 把角色白名单按工具分组汇总成节点与连线 */
function buildGraph(
  roles: AssistantAgentRole[],
  tools: AssistantToolSpec[],
  labels: { main: string; mainHint: string; all: string; allHint: string; unknown: string; unknownHint: string },
  onOpen: (role: AssistantAgentRole) => void,
): { nodes: MapNode[]; edges: Edge[] } {
  const byName = new Map(tools.map(tool => [tool.name, tool]))
  const groupLabel = new Map(tools.map(tool => [tool.group, tool.group_label || tool.group]))
  const groupTools = new Map<string, Set<string>>()
  const edges: Edge[] = []
  const edgeStyle = { stroke: 'var(--color-border-strong)' }

  roles.forEach(role => {
    const roleId = `role:${role.name}`
    edges.push({
      id: `main->${roleId}`,
      source: 'main',
      target: roleId,
      style: edgeStyle,
      markerEnd: { type: MarkerType.ArrowClosed },
    })
    if (!role.tools?.length) {
      groupTools.set(ALL_GROUP, groupTools.get(ALL_GROUP) ?? new Set())
      edges.push({ id: `${roleId}->all`, source: roleId, target: `group:${ALL_GROUP}`, style: { ...edgeStyle, strokeDasharray: '4 4' } })
      return
    }
    const perGroup = new Map<string, number>()
    role.tools.forEach(name => {
      const group = byName.get(name)?.group ?? UNKNOWN_GROUP
      const set = groupTools.get(group) ?? new Set<string>()
      set.add(name)
      groupTools.set(group, set)
      perGroup.set(group, (perGroup.get(group) ?? 0) + 1)
    })
    perGroup.forEach((_, group) => {
      edges.push({
        id: `${roleId}->${group}`,
        source: roleId,
        target: `group:${group}`,
        style: group === UNKNOWN_GROUP ? { stroke: 'var(--color-danger)' } : edgeStyle,
      })
    })
  })

  const groupIds = [...groupTools.keys()].sort((a, b) => {
    const rank = (id: string) => (id === ALL_GROUP ? 0 : id === UNKNOWN_GROUP ? 2 : 1)
    return rank(a) - rank(b) || (groupLabel.get(a) ?? a).localeCompare(groupLabel.get(b) ?? b)
  })

  const roleTop = 0
  const groupTop = ((roles.length * ROLE_H) - groupIds.length * GROUP_H) / 2
  const nodes: MapNode[] = [
    {
      id: 'main',
      type: 'main',
      position: { x: COL_X[0], y: (roles.length * ROLE_H) / 2 - 36 },
      data: { title: labels.main, hint: labels.mainHint },
      draggable: false,
    },
    ...roles.map<MapNode>((role, index) => ({
      id: `role:${role.name}`,
      type: 'role',
      position: { x: COL_X[1], y: roleTop + index * ROLE_H },
      data: { role, onOpen },
      draggable: false,
    })),
    ...groupIds.map<MapNode>((group, index) => {
      const all = group === ALL_GROUP
      const unknown = group === UNKNOWN_GROUP
      return {
        id: `group:${group}`,
        type: 'toolGroup',
        position: { x: COL_X[2], y: groupTop + index * GROUP_H },
        data: {
          label: all ? labels.all : unknown ? labels.unknown : groupLabel.get(group) ?? group,
          tools: all ? tools.map(tool => tool.name) : [...(groupTools.get(group) ?? [])].sort(),
          tone: all ? 'all' : unknown ? 'warn' : 'normal',
          hint: all ? labels.allHint : unknown ? labels.unknownHint : undefined,
        },
        draggable: false,
      }
    }),
  ]
  return { nodes, edges }
}

export function AgentMap({
  roles,
  tools,
  onOpen,
}: {
  roles: AssistantAgentRole[]
  tools: AssistantToolSpec[]
  onOpen: (role: AssistantAgentRole) => void
}) {
  const { t } = useI18n()
  const { nodes, edges } = useMemo(
    () =>
      buildGraph(
        roles,
        tools,
        {
          main: t('agents.map.main'),
          mainHint: t('agents.map.mainHint', { count: tools.length }),
          all: t('agents.map.all'),
          allHint: t('agents.map.allHint'),
          unknown: t('agents.map.unknown'),
          unknownHint: t('agents.map.unknownHint'),
        },
        onOpen,
      ),
    [roles, tools, onOpen, t],
  )
  const height = Math.max(360, Math.max(roles.length * ROLE_H, 4 * GROUP_H) + 140)

  return (
    <div className="agent-map" style={{ height }}>
      <ReactFlowProvider>
        <ReactFlow
          nodes={nodes}
          edges={edges}
          nodeTypes={nodeTypes}
          fitView
          fitViewOptions={{ padding: 0.16 }}
          nodesConnectable={false}
          elementsSelectable={false}
          proOptions={{ hideAttribution: true }}
          minZoom={0.3}
        >
          <Background gap={20} />
          <Controls showInteractive={false} />
        </ReactFlow>
      </ReactFlowProvider>
    </div>
  )
}
