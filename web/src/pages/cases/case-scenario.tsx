/**
 * 场景编排：积木画布 + YAML 源码双视图（替换旧表格编排）
 *
 * - 左侧积木面板（请求/控制流/数据/脚本/故障/复用）→ 中间画布（@xyflow/react）→ 右侧检查器
 * - 顶部：校验、编译预览、保存版本、全局设置/变量、运行、自动布局、画布/YAML 切换
 * - 单步试跑直接复用 FlowDebugNode；YAML 视图与画布共用同一份 Flow IR
 *
 * [EN] Scenario orchestrator: block canvas + YAML source dual view over the unified flow IR.
 */
import { Select } from '@/components/select'
import {
  useCallback,
  useEffect,
  useMemo,
  useRef,
  useState,
  type CSSProperties,
  type KeyboardEvent as ReactKeyboardEvent,
  type PointerEvent as ReactPointerEvent,
} from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  IconAlertTriangle,
  IconChecklist,
  IconDeviceFloppy,
  IconDots,
  IconLayoutGrid,
  IconInfoCircle,
  IconPlayerPlay,
  IconPlus,
  IconRefresh,
  IconSettings,
  IconVariable,
  IconWand,
} from '@tabler/icons-react'
import clsx from 'clsx'
import { toast } from 'sonner'
import { api, errorText, flowApi, type CaseItem } from '@/lib/api'
import type {
  V1Flow,
  V1FlowEdge,
  V1FlowIssue,
  V1FlowNode,
  V1FlowNodeType,
} from '@/lib/api/business'
import { AddStepsDialog } from '@/components/add-steps-dialog'
import { useConfirm } from '@/components/confirm'
import { FloatingPanel } from '@/components/floating-panel'
import { EmptyState, TableSkeleton } from '@/components/ui'
import { RunCaseDialog } from './case-dialogs'
import type { CaseRunOptions } from './case-shared'
import { FlowCanvas } from './scenario/flow-canvas'
import { FlowYamlView } from './scenario/flow-yaml-view'
import { FlowSettingsDialog, type SettingsTab } from './scenario/flow-settings-dialog'
import { FlowCompileDialog } from './scenario/flow-compile-dialog'
import { FlowInspector } from './scenario/flow-inspector'
import { FlowPalette } from './scenario/flow-palette'
import { createNode, metaOf } from './scenario/node-catalog'
import {
  autoLayout,
  clearPositions,
  cloneFlow,
  loadPositions,
  mergeVariables,
  NODE_HEIGHT,
  NODE_WIDTH,
  normalizeFlow,
  resolvePositions,
  savePositions,
  withSyncedDeps,
  type Point,
} from './scenario/flow-utils'

const PALETTE_WIDTH_KEY = 'go-stress.flow-palette-width'
const INSPECTOR_WIDTH_KEY = 'go-stress.flow-inspector-width'
const PALETTE_DEFAULT = 240
const PALETTE_MIN = 180
const PALETTE_MAX = 420
const INSPECTOR_DEFAULT = 360
const INSPECTOR_MIN = 300
const INSPECTOR_MAX = 560

function clampWidth(value: number, min: number, max: number): number {
  return Math.min(max, Math.max(min, Math.round(value)))
}

function loadWidth(key: string, fallback: number, min: number, max: number): number {
  try {
    const saved = Number(localStorage.getItem(key))
    return Number.isFinite(saved) && saved > 0 ? clampWidth(saved, min, max) : fallback
  } catch {
    return fallback
  }
}

export function CaseScenarioView({
  cases,
  initialCaseId,
  locked = false,
  onDirtyChange,
}: {
  cases: CaseItem[]
  /** 从列表带过来的当前用例：为空时退回第一份用例 */
  initialCaseId?: string
  /** 工作台内嵌模式：用例由外层锁定，不显示用例下拉框 */
  locked?: boolean
  /** 画布脏状态变化时通知外层（用于关闭确认与页头提示） */
  onDirtyChange?: (dirty: boolean) => void
}) {
  const queryClient = useQueryClient()
  const confirm = useConfirm()
  const [caseId, setCaseId] = useState(initialCaseId ?? cases[0]?.id ?? '')
  const [view, setView] = useState<'canvas' | 'yaml'>('canvas')
  const [dirty, setDirtyState] = useState(false)
  const dirtyRef = useRef(false)
  const setDirty = useCallback((value: boolean) => {
    dirtyRef.current = value
    setDirtyState(value)
  }, [])

  const [flow, setFlow] = useState<V1Flow | null>(null)
  const [positions, setPositions] = useState<Record<string, Point>>({})
  const [selectedNodeId, setSelectedNodeId] = useState<string | null>(null)
  const [selectedEdgeId, setSelectedEdgeId] = useState<string | null>(null)
  const [issues, setIssues] = useState<V1FlowIssue[]>([])
  const [fitSignal, setFitSignal] = useState(0)
  // 窄屏下检查器以抽屉形式覆盖在画布右侧，选中节点或点「检查器」时展开
  const [inspectorOpen, setInspectorOpen] = useState(false)
  const [addOpen, setAddOpen] = useState(false)
  const [runOpen, setRunOpen] = useState(false)
  const [moreOpen, setMoreOpen] = useState(false)
  const moreTriggerRef = useRef<HTMLButtonElement>(null)
  // 左右拖拽调整积木面板与右侧检查器宽度：记住上次位置，默认值见上方常量
  const [paletteWidth, setPaletteWidth] = useState(() =>
    loadWidth(PALETTE_WIDTH_KEY, PALETTE_DEFAULT, PALETTE_MIN, PALETTE_MAX),
  )
  const [inspectorWidth, setInspectorWidth] = useState(() =>
    loadWidth(INSPECTOR_WIDTH_KEY, INSPECTOR_DEFAULT, INSPECTOR_MIN, INSPECTOR_MAX),
  )
  const [resizing, setResizing] = useState<'palette' | 'inspector' | null>(null)
  const [settingsOpen, setSettingsOpen] = useState<SettingsTab | null>(null)
  const [compilePreview, setCompilePreview] = useState<{ yaml: string; json: string } | null>(null)
  const lastCaseRef = useRef('')
  const hasFlowRef = useRef(false)

  // 外部指定了要看的用例（例如刚生成完自动跳过来 / 工作台切换用例）就跟着切过去
  useEffect(() => {
    if (initialCaseId) {
      setCaseId(initialCaseId)
    }
  }, [initialCaseId])

  // 脏状态同步给外层工作台：关闭前确认、页头提示都要用
  useEffect(() => {
    onDirtyChange?.(dirty)
  }, [dirty, onDirtyChange])

  // 浏览器刷新 / 关闭标签页前提醒还有未保存的流程改动
  useEffect(() => {
    if (!dirty) return
    const handler = (event: BeforeUnloadEvent) => {
      event.preventDefault()
      event.returnValue = ''
    }
    window.addEventListener('beforeunload', handler)
    return () => window.removeEventListener('beforeunload', handler)
  }, [dirty])

  // 记住拖拽后的面板宽度
  useEffect(() => {
    try {
      localStorage.setItem(PALETTE_WIDTH_KEY, String(paletteWidth))
    } catch {
      // 隐私模式下不可写：本次会话内仍然生效
    }
  }, [paletteWidth])

  useEffect(() => {
    try {
      localStorage.setItem(INSPECTOR_WIDTH_KEY, String(inspectorWidth))
    } catch {
      // 隐私模式下不可写：本次会话内仍然生效
    }
  }, [inspectorWidth])

  // 拖拽时给 body 加列宽光标并禁用文本选择，松手即恢复
  useEffect(() => {
    document.body.classList.toggle('is-resizing-col', resizing !== null)
    return () => document.body.classList.remove('is-resizing-col')
  }, [resizing])

  useEffect(() => {
    if (!caseId) {
      setCaseId(initialCaseId ?? cases[0]?.id ?? '')
    }
  }, [caseId, initialCaseId, cases])

  // 切换用例：清空本地状态，等待新流程加载
  useEffect(() => {
    setDirty(false)
    setFlow(null)
    setPositions({})
    setSelectedNodeId(null)
    setSelectedEdgeId(null)
    setIssues([])
    setView('canvas')
    setInspectorOpen(false)
    hasFlowRef.current = false
  }, [caseId, setDirty])

  const flowQuery = useQuery({
    queryKey: ['case-flow', caseId],
    queryFn: () => flowApi.getFlow(caseId),
    enabled: caseId !== '',
  })

  // 查询结果到达：没有未保存修改时刷新本地流程与布局
  useEffect(() => {
    const data = flowQuery.data
    if (!data || !caseId || dirtyRef.current) return
    const next = cloneFlow(data)
    setFlow(next)
    const stored = loadPositions(caseId)
    setPositions(resolvePositions(next, stored))
    if (lastCaseRef.current !== caseId || !hasFlowRef.current) {
      lastCaseRef.current = caseId
      hasFlowRef.current = true
      setFitSignal(signal => signal + 1)
    }
  }, [flowQuery.data, caseId])

  const selectedNode = useMemo(
    () => (flow?.nodes ?? []).find(node => node.id === selectedNodeId) ?? null,
    [flow, selectedNodeId],
  )
  const selectedEdge = useMemo(
    () => (flow?.edges ?? []).find(edge => `${edge?.from}->${edge?.to}` === selectedEdgeId) ?? null,
    [flow, selectedEdgeId],
  )

  const markDirty = () => setDirty(true)

  /** 给新节点找一块不压住现有节点的位置：撞上就把候选点往下让 */
  const freeSpot = useCallback((base: Point, existing: Record<string, Point>, ignoreId?: string): Point => {
    const candidates = Object.entries(existing).filter(([id]) => id !== ignoreId)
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
  }, [])

  const addNode = useCallback(
    (type: V1FlowNodeType, position?: Point) => {
      if (!flow) return
      if (flow.layout === 'single') {
        toast.warning('单接口布局只允许一个请求节点', {
          description: '需要多步骤编排时请在 YAML 视图改为 apis 结构',
        })
        return
      }
      const node = createNode(type, flow.nodes ?? [])
      const nextFlow: V1Flow = { ...flow, nodes: [...(flow.nodes ?? []), node] }
      let target: Point
      if (position) {
        // 拖入画布：尊重落点
        target = position
      } else {
        // 点击添加：优先接在选中节点下面，否则走自动布局，再避开重叠
        const anchor = selectedNodeId ? positions[selectedNodeId] : undefined
        const fallback = anchor
          ? { x: anchor.x, y: anchor.y + NODE_HEIGHT + 32 }
          : autoLayout(nextFlow)[node.id as string] ?? { x: 0, y: 0 }
        target = freeSpot(fallback, positions)
      }
      setPositions(prev => {
        const next = { ...prev, [node.id as string]: target }
        savePositions(caseId, next)
        return next
      })
      setFlow(nextFlow)
      setSelectedNodeId(node.id ?? null)
      setSelectedEdgeId(null)
      setInspectorOpen(true)
      if (!position) setFitSignal(signal => signal + 1)
      markDirty()
    },
    [flow, caseId, selectedNodeId, positions, freeSpot],
  )

  const handleConnect = useCallback((from: string, to: string) => {
    setFlow(current => {
      if (!current) return current
      const exists = (current.edges ?? []).some(edge => edge?.from === from && edge?.to === to)
      if (exists) return current
      return withSyncedDeps({
        ...current,
        edges: [...(current.edges ?? []), { from, to, condition: '' }],
      })
    })
    setDirty(true)
  }, [setDirty])

  const handleMoveNode = useCallback(
    (id: string, position: Point) => {
      setPositions(prev => {
        const next = { ...prev, [id]: position }
        savePositions(caseId, next)
        return next
      })
    },
    [caseId],
  )

  const handleChangeNode = useCallback(
    (next: V1FlowNode) => {
      setFlow(current => {
        if (!current) return current
        return {
          ...current,
          nodes: (current.nodes ?? []).map(node => (node.id === next.id ? next : node)),
        }
      })
      setDirty(true)
    },
    [setDirty],
  )

  const handleDeleteNode = useCallback(
    (id: string) => {
      if (flow?.layout === 'single' && (flow.nodes ?? []).length <= 1) {
        toast.warning('单接口布局至少保留一个请求节点', {
          description: '需要多步骤编排时请在 YAML 视图改为 apis 结构',
        })
        return
      }
      setFlow(current => {
        if (!current) return current
        return withSyncedDeps({
          ...current,
          nodes: (current.nodes ?? []).filter(node => node.id !== id),
          edges: (current.edges ?? []).filter(edge => edge?.from !== id && edge?.to !== id),
        })
      })
      setPositions(prev => {
        if (!(id in prev)) return prev
        const next = { ...prev }
        delete next[id]
        savePositions(caseId, next)
        return next
      })
      setSelectedNodeId(current => (current === id ? null : current))
      setSelectedEdgeId(null)
      setInspectorOpen(false)
      setDirty(true)
    },
    [caseId, flow, setDirty],
  )

  const handleDuplicateNode = useCallback(
    (id: string) => {
      if (!flow) return
      if (flow.layout === 'single') {
        toast.warning('单接口布局只允许一个请求节点', {
          description: '需要多步骤编排时请在 YAML 视图改为 apis 结构',
        })
        return
      }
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
      if (meta.request) {
        copy.name = copyId
      } else if (copy.name) {
        copy.name = `${copy.name} 副本${index > 1 ? ` ${index}` : ''}`
      }
      const nextFlow: V1Flow = { ...flow, nodes: [...(flow.nodes ?? []), copy] }
      const sourcePos =
        positions[id] ?? autoLayout(flow)[id] ?? { x: 0, y: 0 }
      const target = { x: sourcePos.x, y: sourcePos.y + NODE_HEIGHT + 26 }
      setPositions(prev => {
        const next = { ...prev, [copyId]: target }
        savePositions(caseId, next)
        return next
      })
      setFlow(nextFlow)
      setSelectedNodeId(copyId)
      setSelectedEdgeId(null)
      setInspectorOpen(true)
      setDirty(true)
    },
    [flow, positions, caseId, setDirty],
  )

  const handleToggleNode = useCallback(
    (id: string) => {
      setFlow(current => {
        if (!current) return current
        return {
          ...current,
          nodes: (current.nodes ?? []).map(node =>
            node.id === id
              ? { ...node, enabled: node.enabled === false ? undefined : false }
              : node,
          ),
        }
      })
      setDirty(true)
    },
    [setDirty],
  )

  const handleChangeEdge = useCallback(
    (next: V1FlowEdge) => {
      setFlow(current => {
        if (!current) return current
        return withSyncedDeps({
          ...current,
          edges: (current.edges ?? []).map(edge =>
            edge?.from === next.from && edge?.to === next.to ? next : edge,
          ),
        })
      })
      setDirty(true)
    },
    [setDirty],
  )

  const handleDeleteEdge = useCallback(
    (edge: V1FlowEdge) => {
      setFlow(current => {
        if (!current) return current
        return withSyncedDeps({
          ...current,
          edges: (current.edges ?? []).filter(
            item => !(item?.from === edge.from && item?.to === edge.to),
          ),
        })
      })
      setSelectedEdgeId(null)
      setDirty(true)
    },
    [setDirty],
  )

  const handleMergeVariables = useCallback(
    (record: Record<string, string>) => {
      setFlow(current =>
        current ? { ...current, variables: mergeVariables(current.variables, record) } : current,
      )
      setDirty(true)
    },
    [setDirty],
  )

  const handleSelectNode = useCallback((id: string | null) => {
    setSelectedNodeId(id)
    if (id) setSelectedEdgeId(null)
    setInspectorOpen(Boolean(id))
  }, [])

  const handleSelectEdge = useCallback((id: string | null) => {
    setSelectedEdgeId(id)
    if (id) setSelectedNodeId(null)
    setInspectorOpen(Boolean(id))
  }, [])

  const relayout = useCallback(() => {
    if (!flow) return
    clearPositions(caseId)
    const next = autoLayout(flow)
    setPositions(next)
    savePositions(caseId, next)
    setFitSignal(signal => signal + 1)
    toast.success('已按依赖关系重新布局')
  }, [flow, caseId])

  // 保存版本
  const save = useMutation({
    mutationFn: () => {
      if (!flow) throw new Error('流程尚未加载')
      return flowApi.saveFlow(caseId, normalizeFlow(flow), '积木流程：更新场景编排')
    },
    onSuccess: result => {
      const revision = result.revision?.seq ?? 0
      toast.success('流程已保存', {
        description: `已生成第 ${revision} 个版本` + (result.revision?.message ? `：${result.revision.message}` : ''),
      })
      setDirty(false)
      setIssues([])
      if (result.flow) {
        setFlow(cloneFlow(result.flow))
        queryClient.setQueryData(['case-flow', caseId], result.flow)
      }
      void queryClient.invalidateQueries({ queryKey: ['cases'] })
      void queryClient.invalidateQueries({ queryKey: ['case', caseId] })
      void queryClient.invalidateQueries({ queryKey: ['case-preview', caseId] })
      void queryClient.invalidateQueries({ queryKey: ['case-revisions', caseId] })
    },
    onError: error => toast.error('保存流程失败', { description: errorText(error) }),
  })

  // 校验
  const validate = useMutation({
    mutationFn: () => {
      if (!flow) throw new Error('流程尚未加载')
      return flowApi.validateFlow({ flow: normalizeFlow(flow) })
    },
    onSuccess: result => {
      const list = result.issues ?? []
      setIssues(list)
      if (result.ok) {
        toast.success('校验通过', { description: '结构、依赖与控制块配置都没有问题' })
      } else {
        toast.error(`校验发现 ${list.length} 个问题`, { description: list[0]?.message })
      }
    },
    onError: error => toast.error('校验失败', { description: errorText(error) }),
  })

  // 编译预览
  const compile = useMutation({
    mutationFn: () => {
      if (!flow) throw new Error('流程尚未加载')
      return flowApi.compileFlow({ flow: normalizeFlow(flow) })
    },
    onSuccess: result => {
      setCompilePreview({ yaml: result.yaml ?? '', json: result.json ?? '' })
    },
    onError: error => toast.error('编译失败', { description: errorText(error) }),
  })

  // 运行（试跑）：有未保存修改时先保存再启动
  const run = useMutation({
    mutationFn: async (options: CaseRunOptions) => {
      if (!flow) throw new Error('流程尚未加载')
      let savedFlow: V1Flow | null = null
      if (dirtyRef.current) {
        const saved = await flowApi.saveFlow(caseId, normalizeFlow(flow), '保存并试跑')
        savedFlow = saved.flow ? cloneFlow(saved.flow) : null
      }
      const result = await api.runCase(caseId, options)
      return { savedFlow, result }
    },
    onSuccess: ({ savedFlow, result }) => {
      if (savedFlow) {
        setFlow(savedFlow)
        setDirty(false)
        setIssues([])
        queryClient.setQueryData(['case-flow', caseId], savedFlow)
        void queryClient.invalidateQueries({ queryKey: ['cases'] })
        void queryClient.invalidateQueries({ queryKey: ['case-preview', caseId] })
        void queryClient.invalidateQueries({ queryKey: ['case', caseId] })
      }
      if (result.warning) {
        toast.warning('任务已创建，但未启动', { description: result.warning })
      } else {
        toast.success(result.started ? '压测任务已启动' : '压测任务已创建', {
          description: `task ${result.task_id}`,
        })
      }
    },
    onError: error => toast.error('试跑失败', { description: errorText(error) }),
  })

  // Cmd/Ctrl + S 直接保存当前流程版本，省去每次去点工具条
  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (!(event.metaKey || event.ctrlKey) || event.key.toLowerCase() !== 's') return
      event.preventDefault()
      if (dirty && !save.isPending) save.mutate()
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [dirty, save])

  const handleReset = () => {
    const data = flowQuery.data
    if (!data) return
    setFlow(cloneFlow(data))
    setDirty(false)
    setIssues([])
    setSelectedNodeId(null)
    setSelectedEdgeId(null)
    setInspectorOpen(false)
    toast.success('已恢复到已保存版本')
  }

  const switchCase = async (nextId: string) => {
    if (nextId === caseId) return
    if (dirtyRef.current) {
      const ok = await confirm({
        title: '放弃未保存的画布修改？',
        message: '切换用例会丢弃当前画布上未保存的修改；先保存版本再切换更安全',
        confirmText: '放弃并切换',
        danger: true,
      })
      if (!ok) return
    }
    setCaseId(nextId)
  }

  const switchView = async (next: 'canvas' | 'yaml') => {
    if (next === view) return
    if (next === 'yaml' && dirty) {
      const ok = await confirm({
        title: '放弃未保存的画布修改？',
        message: '切换到 YAML 源码视图会丢弃画布上未保存的修改；先保存版本再切换更安全',
        confirmText: '放弃并切换',
        danger: true,
      })
      if (!ok) return
      if (flowQuery.data) setFlow(cloneFlow(flowQuery.data))
      setDirty(false)
    }
    if (next === 'canvas') {
      void queryClient.invalidateQueries({ queryKey: ['case-flow', caseId] })
    }
    setView(next)
  }

  const jumpToIssue = (issue: V1FlowIssue) => {
    if (!issue.node_id) return
    const id = issue.node_id.includes('/') ? (issue.node_id.split('/').pop() ?? '') : issue.node_id
    if (id) handleSelectNode(id)
  }

  // 左右拖拽分隔条：向左拖变窄、向右拖变宽；检查器方向相反
  const beginResize = (kind: 'palette' | 'inspector', event: ReactPointerEvent<HTMLDivElement>) => {
    event.preventDefault()
    const startX = event.clientX
    const startWidth = kind === 'palette' ? paletteWidth : inspectorWidth
    setResizing(kind)
    const onMove = (moveEvent: PointerEvent) => {
      const delta = moveEvent.clientX - startX
      if (kind === 'palette') {
        setPaletteWidth(clampWidth(startWidth + delta, PALETTE_MIN, PALETTE_MAX))
      } else {
        setInspectorWidth(clampWidth(startWidth - delta, INSPECTOR_MIN, INSPECTOR_MAX))
      }
    }
    const onUp = () => {
      window.removeEventListener('pointermove', onMove)
      window.removeEventListener('pointerup', onUp)
      window.removeEventListener('pointercancel', onUp)
      setResizing(null)
    }
    window.addEventListener('pointermove', onMove)
    window.addEventListener('pointerup', onUp)
    window.addEventListener('pointercancel', onUp)
  }

  const handleResizeKey = (kind: 'palette' | 'inspector', event: ReactKeyboardEvent<HTMLDivElement>) => {
    const delta = event.key === 'ArrowRight' ? 16 : event.key === 'ArrowLeft' ? -16 : 0
    if (delta === 0) return
    event.preventDefault()
    if (kind === 'palette') {
      setPaletteWidth(previous => clampWidth(previous + delta, PALETTE_MIN, PALETTE_MAX))
    } else {
      setInspectorWidth(previous => clampWidth(previous - delta, INSPECTOR_MIN, INSPECTOR_MAX))
    }
  }

  if (cases.length === 0) {
    return (
      <EmptyState
        icon="∅"
        title="还没有用例可以编排"
        hint="先到「用例」页签新建或导入一份用例，再回来编排场景"
      />
    )
  }

  if (!caseId) {
    return (
      <EmptyState
        icon="∅"
        title="请选择要编排的用例"
        hint="在上方下拉框里选一份用例，开始积木式场景编排"
      />
    )
  }

  if (flowQuery.isPending) {
    return (
      <div className="p-4">
        <TableSkeleton rows={6} />
      </div>
    )
  }

  if (flowQuery.isError) {
    return (
      <EmptyState
        icon="!"
        title="流程加载失败"
        hint={errorText(flowQuery.error)}
        action={
          <button type="button" className="btn btn-sm" onClick={() => void flowQuery.refetch()}>
            重试
          </button>
        }
      />
    )
  }

  if (!flow) {
    return (
      <div className="p-4">
        <TableSkeleton rows={6} />
      </div>
    )
  }

  const isSingle = flow.layout === 'single'

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      {/* 顶部操作区：切换用例/视图与主操作集中在这里 */}
      <div className="flex flex-wrap items-center gap-2 border-b border-border px-4 py-2.5">
        {locked ? null : (
          <Select
            className="input h-8 max-w-[240px]"
            value={caseId}
            title="选择要编排的用例"
            onChange={event => void switchCase(event.target.value)}
          >
            {cases.map(item => (
              <option key={item.id} value={item.id}>
                {item.name}
              </option>
            ))}
          </Select>
        )}

        <div className="segmented">
          <button
            type="button"
            className={clsx(view === 'canvas' && 'is-active')}
            onClick={() => void switchView('canvas')}
          >
            画布
          </button>
          <button
            type="button"
            className={clsx(view === 'yaml' && 'is-active')}
            onClick={() => void switchView('yaml')}
          >
            YAML
          </button>
        </div>

        {view === 'canvas' ? (
          <>
            <button
              type="button"
              className="btn btn-sm"
              title="从接口定义 / 其它用例 / 手写添加请求步骤"
              onClick={() => setAddOpen(true)}
            >
              <IconPlus size={15} stroke={1.8} /> 添加请求
            </button>
            <button
              type="button"
              className="btn btn-sm btn-ghost"
              title="编辑流程变量"
              onClick={() => setSettingsOpen('variables')}
            >
              <IconVariable size={15} stroke={1.8} /> 变量
            </button>
            <button
              type="button"
              className="btn btn-sm btn-ghost"
              title="并发、时长、环境、数据驱动、故障注入与高级参数"
              onClick={() => setSettingsOpen('load')}
            >
              <IconSettings size={15} stroke={1.8} /> 全局设置
            </button>
            <button
              type="button"
              className="btn btn-sm"
              title="校验流程结构、依赖与控制块配置"
              disabled={validate.isPending}
              onClick={() => validate.mutate()}
            >
              <IconChecklist size={15} stroke={1.8} />
              {validate.isPending ? '校验中…' : '校验'}
            </button>
            <button
              type="button"
              className="btn btn-sm btn-primary"
              title="保存为新的用例版本（⌘/Ctrl + S）"
              disabled={!dirty || save.isPending}
              onClick={() => save.mutate()}
            >
              <IconDeviceFloppy size={15} stroke={1.8} />
              {save.isPending ? '保存中…' : '保存版本'}
            </button>
            <button
              type="button"
              className="btn btn-sm"
              title="启动一轮压测"
              onClick={() => setRunOpen(true)}
            >
              <IconPlayerPlay size={15} stroke={1.8} /> 试跑
            </button>
            <button
              ref={moreTriggerRef}
              type="button"
              className={clsx('btn btn-sm btn-ghost', moreOpen && 'btn-primary')}
              aria-haspopup="menu"
              aria-expanded={moreOpen}
              title="编译预览、自动布局、重载与重置"
              onClick={() => setMoreOpen(previous => !previous)}
            >
              <IconDots size={15} stroke={1.8} /> 更多
            </button>
            <FloatingPanel
              anchorRef={moreTriggerRef}
              open={moreOpen}
              onClose={() => setMoreOpen(false)}
              align="end"
              width={236}
            >
              <div className="action-menu">
                <div className="action-menu-head">流程工具</div>
                <button
                  type="button"
                  className="action-menu-item"
                  disabled={compile.isPending}
                  onClick={() => {
                    setMoreOpen(false)
                    compile.mutate()
                  }}
                >
                  <IconWand size={15} stroke={1.8} />
                  {compile.isPending ? '编译中…' : '编译预览'}
                  <span className="action-menu-hint">可执行配置</span>
                </button>
                <button
                  type="button"
                  className="action-menu-item"
                  onClick={() => {
                    setMoreOpen(false)
                    relayout()
                  }}
                >
                  <IconLayoutGrid size={15} stroke={1.8} /> 自动布局
                  <span className="action-menu-hint">按依赖排布</span>
                </button>
                <button
                  type="button"
                  className="action-menu-item"
                  onClick={() => {
                    setMoreOpen(false)
                    void queryClient.invalidateQueries({ queryKey: ['case-flow', caseId] })
                  }}
                >
                  <IconRefresh size={15} stroke={1.8} /> 重新加载流程
                </button>
                <div className="column-menu-divider" />
                <button
                  type="button"
                  className="action-menu-item is-danger"
                  disabled={!dirty}
                  onClick={() => {
                    setMoreOpen(false)
                    handleReset()
                  }}
                >
                  重置为已保存版本
                </button>
              </div>
            </FloatingPanel>
            <button
              type="button"
              className="btn btn-sm btn-ghost lg:hidden"
              title="打开流程概览与节点检查器"
              onClick={() => setInspectorOpen(true)}
            >
              <IconInfoCircle size={15} stroke={1.8} /> 检查器
            </button>
          </>
        ) : null}

        <span className="ml-auto flex items-center gap-1 text-[11px] text-subtle">
          {view === 'canvas'
            ? dirty
              ? '有未保存的修改：保存后生成新版本，可到「历史」页签对比或回滚'
              : '点击积木添加节点 · 拖圆点连线表达依赖 · 点击节点配置与单步试跑'
            : 'YAML 与画布是同一份流程 IR 的两个视图'}
        </span>
      </div>

      {view === 'yaml' ? (
        <FlowYamlView caseId={caseId} onIssues={setIssues} />
      ) : (
        <>
          {issues.length > 0 ? (
            <div className="flex flex-wrap items-center gap-2 border-b border-border bg-danger-soft/50 px-4 py-1.5 text-[11px] text-danger">
              <span className="flex items-center gap-1 font-medium">
                <IconAlertTriangle size={13} stroke={1.8} /> 校验发现 {issues.length} 个问题
              </span>
              {issues.slice(0, 4).map((issue, index) => (
                <button
                  key={index}
                  type="button"
                  className="max-w-[260px] truncate rounded border border-border bg-background px-1.5 py-0.5 text-left hover:bg-muted"
                  title={`${issue.node_id ? `${issue.node_id}: ` : ''}${issue.message}`}
                  onClick={() => jumpToIssue(issue)}
                >
                  {issue.node_id ? `${issue.node_id} · ` : ''}
                  {issue.message}
                </button>
              ))}
              {issues.length > 4 ? <span className="text-subtle">等 {issues.length} 条</span> : null}
              <button
                type="button"
                className="ml-auto text-subtle hover:text-foreground"
                onClick={() => setIssues([])}
              >
                清除
              </button>
            </div>
          ) : null}

          <div
            className="relative flex min-h-0 flex-1"
            style={
              {
                '--palette-width': `${paletteWidth}px`,
                '--inspector-width': `${inspectorWidth}px`,
              } as CSSProperties
            }
          >
            <FlowPalette disabled={isSingle} onAdd={type => addNode(type)} />
            <div
              className={clsx('flow-resize-handle', resizing === 'palette' && 'is-active')}
              role="separator"
              aria-orientation="vertical"
              aria-valuemin={PALETTE_MIN}
              aria-valuemax={PALETTE_MAX}
              aria-valuenow={paletteWidth}
              aria-label="拖拽调整积木面板宽度"
              title="左右拖拽调整积木面板宽度，双击恢复默认"
              tabIndex={0}
              onPointerDown={event => beginResize('palette', event)}
              onDoubleClick={() => setPaletteWidth(PALETTE_DEFAULT)}
              onKeyDown={event => handleResizeKey('palette', event)}
            />

            <div className="flex min-h-0 min-w-0 flex-1 flex-col">
              <FlowCanvas
                flow={flow}
                positions={positions}
                selectedNodeId={selectedNodeId}
                selectedEdgeId={selectedEdgeId}
                issues={issues}
                fitSignal={fitSignal}
                onSelectNode={handleSelectNode}
                onSelectEdge={handleSelectEdge}
                onMoveNode={handleMoveNode}
                onConnect={handleConnect}
                onDropNode={(type, position) => addNode(type, position)}
                onDuplicateNode={handleDuplicateNode}
                onToggleNode={handleToggleNode}
                onDeleteNode={handleDeleteNode}
              />
              <div className="flex flex-wrap items-center gap-3 border-t border-border px-4 py-1.5 text-[11px] text-subtle">
                <span>节点 {flow.nodes?.length ?? 0}</span>
                <span>依赖 {flow.edges?.length ?? 0}</span>
                <span>变量 {flow.variables?.length ?? 0}</span>
                {isSingle ? <span className="text-warning">单接口布局：仅支持一个请求节点</span> : null}
                <span className="ml-auto">
                  节点坐标保存在本地浏览器；版本历史只记录流程 IR
                </span>
              </div>
            </div>

            <div
              className={clsx('flow-resize-handle max-lg:hidden', resizing === 'inspector' && 'is-active')}
              role="separator"
              aria-orientation="vertical"
              aria-valuemin={INSPECTOR_MIN}
              aria-valuemax={INSPECTOR_MAX}
              aria-valuenow={inspectorWidth}
              aria-label="拖拽调整检查器宽度"
              title="左右拖拽调整检查器宽度，双击恢复默认"
              tabIndex={0}
              onPointerDown={event => beginResize('inspector', event)}
              onDoubleClick={() => setInspectorWidth(INSPECTOR_DEFAULT)}
              onKeyDown={event => handleResizeKey('inspector', event)}
            />
            <aside
              className={clsx(
                'flow-inspector flex flex-col border-l border-border bg-card',
                'lg:relative lg:z-auto lg:shrink-0 lg:shadow-none',
                'max-lg:absolute max-lg:inset-y-0 max-lg:right-0 max-lg:z-30 max-lg:shadow-2xl',
                !(inspectorOpen || selectedNode || selectedEdge) && 'max-lg:hidden',
              )}
            >
              <div className="flex items-center justify-between border-b border-border px-3 py-2 lg:hidden">
                <span className="text-[12px] font-semibold">
                  {selectedNode ? '节点配置' : selectedEdge ? '连线条件' : '流程概览'}
                </span>
                <button
                  type="button"
                  className="btn btn-xs btn-ghost"
                  onClick={() => {
                    setSelectedNodeId(null)
                    setSelectedEdgeId(null)
                    setInspectorOpen(false)
                  }}
                >
                  收起
                </button>
              </div>
              <div className="flex min-h-0 flex-1 flex-col">
                <FlowInspector
                  caseId={caseId}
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
                  onSelectNode={handleSelectNode}
                />
              </div>
            </aside>
          </div>
        </>
      )}

      {settingsOpen ? (
        <FlowSettingsDialog
          flow={flow}
          initialTab={settingsOpen}
          onClose={() => setSettingsOpen(null)}
          onApply={next => {
            setFlow(current =>
              current
                ? { ...current, variables: next.variables, settings: next.settings }
                : current,
            )
            markDirty()
          }}
        />
      ) : null}

      {compilePreview ? (
        <FlowCompileDialog
          yaml={compilePreview.yaml}
          json={compilePreview.json}
          onClose={() => setCompilePreview(null)}
        />
      ) : null}

      {addOpen ? (
        <AddStepsDialog
          caseId={caseId}
          cases={cases}
          onClose={() => setAddOpen(false)}
          onAdded={() => {
            setDirty(false)
            void queryClient.invalidateQueries({ queryKey: ['case-flow', caseId] })
            void queryClient.invalidateQueries({ queryKey: ['case-preview', caseId] })
            void queryClient.invalidateQueries({ queryKey: ['cases'] })
          }}
        />
      ) : null}

      {runOpen ? (
        <RunCaseDialog
          open
          caseName={flow.name || caseId}
          pending={run.isPending}
          onClose={() => setRunOpen(false)}
          onSubmit={options => {
            run.mutate(options, { onSuccess: () => setRunOpen(false) })
          }}
        />
      ) : null}
    </div>
  )
}
