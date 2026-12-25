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
  IconArrowBackUp,
  IconArrowForwardUp,
  IconChecklist,
  IconDeviceFloppy,
  IconDots,
  IconFileExport,
  IconFileImport,
  IconLayoutGrid,
  IconInfoCircle,
  IconPlayerPlay,
  IconPlus,
  IconRefresh,
  IconSettings,
  IconTerminal2,
  IconVariable,
  IconWand,
} from '@tabler/icons-react'
import clsx from 'clsx'
import { toast } from 'sonner'
import { api, errorText, flowApi, type CaseItem } from '@/lib/api'
import { useI18n } from '@/lib/i18n'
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
import { CurlImportDialog } from './scenario/curl-import-dialog'
import type { ParsedCurl } from './scenario/curl-import'
import { TextCaseImportDialog } from './scenario/text-case-import-dialog'
import { TextCaseExportDialog } from './scenario/text-case-export-dialog'
import type { ParsedTextImport } from './scenario/text-case-import'
import { createNode, metaOf, NODE_TYPE } from './scenario/node-catalog'
import {
  autoLayout,
  clearFlowDraft,
  clearPositions,
  cloneFlow,
  loadFlowDraft,
  loadPositions,
  mergeVariables,
  NODE_HEIGHT,
  NODE_WIDTH,
  normalizeFlow,
  resolvePositions,
  saveFlowDraft,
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
  const { t } = useI18n()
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
  const [curlOpen, setCurlOpen] = useState(false)
  const [textImportOpen, setTextImportOpen] = useState(false)
  const [textExportOpen, setTextExportOpen] = useState(false)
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

  // 撤销 / 重做：以流程 IR 快照为历史，节点坐标仍在本地位置表里单独维护
  type FlowHistoryEntry = { flow: V1Flow; label: string }
  const [historyVersion, setHistoryVersion] = useState(0)
  const historyRef = useRef<FlowHistoryEntry[]>([])
  const futureRef = useRef<FlowHistoryEntry[]>([])
  const lastEditRef = useRef<{ key: string; at: number } | null>(null)
  const canUndo = historyVersion >= 0 && historyRef.current.length > 0
  const canRedo = historyVersion >= 0 && futureRef.current.length > 0

  const clearHistory = useCallback(() => {
    historyRef.current = []
    futureRef.current = []
    lastEditRef.current = null
    setHistoryVersion(value => value + 1)
  }, [])

  const commitFlow = useCallback(
    (label: string, updater: (current: V1Flow) => V1Flow, coalesceKey = label) => {
      if (!flow) return
      const next = updater(flow)
      if (next === flow) return
      const now = Date.now()
      const last = lastEditRef.current
      const coalesce = Boolean(
        last && last.key === coalesceKey && now - last.at < 800 && historyRef.current.length > 0,
      )
      if (!coalesce) {
        historyRef.current = [...historyRef.current.slice(-49), { flow: cloneFlow(flow), label }]
      }
      lastEditRef.current = { key: coalesceKey, at: now }
      futureRef.current = []
      setFlow(next)
      setDirty(true)
      setHistoryVersion(value => value + 1)
    },
    [flow, setDirty],
  )

  const restoreFlow = useCallback(
    (target: V1Flow) => {
      const restored = cloneFlow(target)
      setFlow(restored)
      setPositions(prev => {
        const next = resolvePositions(restored, prev)
        savePositions(caseId, next)
        return next
      })
      setSelectedNodeId(current =>
        (restored.nodes ?? []).some(node => node.id === current) ? current : null,
      )
      setSelectedEdgeId(current =>
        (restored.edges ?? []).some(edge => `${edge?.from}->${edge?.to}` === current) ? current : null,
      )
      setDirty(true)
    },
    [caseId, setDirty],
  )

  const undo = useCallback(() => {
    const entry = historyRef.current.pop()
    if (!entry || !flow) return
    futureRef.current.push({ flow: cloneFlow(flow), label: entry.label })
    lastEditRef.current = null
    restoreFlow(entry.flow)
    setHistoryVersion(value => value + 1)
    toast(t('cases.scenario.undo', { label: entry.label }))
  }, [flow, restoreFlow])

  const redo = useCallback(() => {
    const entry = futureRef.current.pop()
    if (!entry || !flow) return
    historyRef.current.push({ flow: cloneFlow(flow), label: entry.label })
    lastEditRef.current = null
    restoreFlow(entry.flow)
    setHistoryVersion(value => value + 1)
    toast(t('cases.scenario.redo', { label: entry.label }))
  }, [flow, restoreFlow])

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
    clearHistory()
    setFlow(null)
    setPositions({})
    setSelectedNodeId(null)
    setSelectedEdgeId(null)
    setIssues([])
    setView('canvas')
    setInspectorOpen(false)
    hasFlowRef.current = false
  }, [caseId, clearHistory, setDirty])

  const flowQuery = useQuery({
    queryKey: ['case-flow', caseId],
    queryFn: () => flowApi.getFlow(caseId),
    enabled: caseId !== '',
  })

  // 查询结果到达：没有未保存修改时刷新本地流程与布局；存在本机草稿时优先恢复
  useEffect(() => {
    const data = flowQuery.data
    if (!data || !caseId || dirtyRef.current) return
    const serverFlow = cloneFlow(data)
    const draft = loadFlowDraft(caseId)
    const serverText = JSON.stringify(normalizeFlow(serverFlow))
    const draftText = draft ? JSON.stringify(normalizeFlow(draft.flow)) : ''
    let restored = serverFlow
    if (draft && draftText !== serverText) {
      restored = cloneFlow(draft.flow)
      setDirty(true)
      dirtyRef.current = true
      const savedAt = new Date(draft.savedAt).toLocaleString('zh-CN', {
        month: '2-digit',
        day: '2-digit',
        hour: '2-digit',
        minute: '2-digit',
      })
      toast(t('cases.scenario.draftRestored', { time: savedAt }), {
        description: t('cases.scenario.draftRestoredDesc'),
        duration: 10000,
        action: {
          label: t('cases.scenario.discardDraft'),
          onClick: () => {
            clearFlowDraft(caseId)
            setFlow(cloneFlow(serverFlow))
            setDirty(false)
            setIssues([])
            clearHistory()
            setPositions(resolvePositions(serverFlow, loadPositions(caseId)))
            setSelectedNodeId(null)
            setSelectedEdgeId(null)
            setInspectorOpen(false)
            toast.success(t('cases.scenario.draftDiscarded'))
          },
        },
      })
    } else if (draft) {
      clearFlowDraft(caseId)
    }
    setFlow(restored)
    clearHistory()
    const stored = loadPositions(caseId)
    setPositions(resolvePositions(restored, stored))
    if (lastCaseRef.current !== caseId || !hasFlowRef.current) {
      lastCaseRef.current = caseId
      hasFlowRef.current = true
      setFitSignal(signal => signal + 1)
    }
  }, [flowQuery.data, caseId, clearHistory])

  // 有未保存修改时自动把草稿写到本机，刷新/误关页面后可恢复
  useEffect(() => {
    if (!caseId || !flow || !dirty) return
    const timer = window.setTimeout(() => saveFlowDraft(caseId, flow), 400)
    return () => window.clearTimeout(timer)
  }, [caseId, flow, dirty])

  const selectedNode = useMemo(
    () => (flow?.nodes ?? []).find(node => node.id === selectedNodeId) ?? null,
    [flow, selectedNodeId],
  )
  const selectedEdge = useMemo(
    () => (flow?.edges ?? []).find(edge => `${edge?.from}->${edge?.to}` === selectedEdgeId) ?? null,
    [flow, selectedEdgeId],
  )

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
        toast.warning(t('cases.scenario.singleWarn'), {
          description: t('cases.scenario.singleWarnDesc'),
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
      commitFlow(t('cases.scenario.step.addNode'), () => nextFlow)
      setSelectedNodeId(node.id ?? null)
      setSelectedEdgeId(null)
      setInspectorOpen(true)
      if (!position) setFitSignal(signal => signal + 1)
    },
    [flow, caseId, selectedNodeId, positions, freeSpot, commitFlow],
  )

  const handleConnect = useCallback(
    (from: string, to: string) => {
      commitFlow(t('cases.scenario.step.connect'), current => {
        const exists = (current.edges ?? []).some(edge => edge?.from === from && edge?.to === to)
        if (exists) return current
        return withSyncedDeps({
          ...current,
          edges: [...(current.edges ?? []), { from, to, condition: '' }],
        })
      })
    },
    [commitFlow],
  )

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
      commitFlow(
        t('cases.scenario.step.editNode'),
        current => ({
          ...current,
          nodes: (current.nodes ?? []).map(node => (node.id === next.id ? next : node)),
        }),
        `node:${next.id}`,
      )
    },
    [commitFlow],
  )

  const handleDeleteNode = useCallback(
    (id: string) => {
      if (flow?.layout === 'single' && (flow.nodes ?? []).length <= 1) {
        toast.warning(t('cases.scenario.singleMinWarn'), {
          description: t('cases.scenario.singleWarnDesc'),
        })
        return
      }
      commitFlow(t('cases.scenario.step.deleteNode'), current => {
        return withSyncedDeps({
          ...current,
          nodes: (current.nodes ?? []).filter(item => item.id !== id),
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
    },
    [caseId, flow, commitFlow],
  )

  const handleDuplicateNode = useCallback(
    (id: string) => {
      if (!flow) return
      if (flow.layout === 'single') {
        toast.warning(t('cases.scenario.singleWarn'), {
          description: t('cases.scenario.singleWarnDesc'),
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
        copy.name =
          index > 1
            ? t('cases.scenario.copyNameIndex', { name: copy.name, index })
            : t('cases.scenario.copyName', { name: copy.name })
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
      commitFlow(t('cases.scenario.step.duplicateNode'), () => nextFlow)
      setSelectedNodeId(copyId)
      setSelectedEdgeId(null)
      setInspectorOpen(true)
    },
    [flow, positions, caseId, commitFlow],
  )

  const handleImportCurl = useCallback(
    (parsed: ParsedCurl) => {
      if (!flow) return
      if (flow.layout === 'single') {
        toast.warning(t('cases.scenario.singleWarn'), {
          description: t('cases.scenario.singleWarnDesc'),
        })
        return
      }
      const node = createNode(NODE_TYPE.HTTP_REQUEST, flow.nodes ?? [])
      const id = node.id as string
      const nextNode: V1FlowNode = {
        ...node,
        name: parsed.name || id,
        http: {
          ...(node.http ?? {}),
          method: parsed.method,
          url: parsed.url,
          headers: parsed.headers,
          body: parsed.body,
        },
      }
      const nextFlow: V1Flow = { ...flow, nodes: [...(flow.nodes ?? []), nextNode] }
      const base = autoLayout(nextFlow)[id] ?? { x: 0, y: 0 }
      const target = freeSpot(base, positions)
      setPositions(prev => {
        const next = { ...prev, [id]: target }
        savePositions(caseId, next)
        return next
      })
      commitFlow(t('cases.scenario.step.importCurl'), () => nextFlow)
      setSelectedNodeId(id)
      setSelectedEdgeId(null)
      setInspectorOpen(true)
      setCurlOpen(false)
      toast.success(t('cases.scenario.curlImported', { method: parsed.method, name: parsed.name }), {
        description: Object.keys(parsed.headers).length > 0
          ? t('cases.scenario.curlImportedHeaders', { count: Object.keys(parsed.headers).length })
          : t('cases.scenario.inspectorHint'),
      })
    },
    [flow, positions, caseId, freeSpot, commitFlow],
  )

  const handleImportText = useCallback(
    (result: ParsedTextImport) => {
      if (!flow) return
      if (flow.layout === 'single') {
        toast.warning(t('cases.scenario.singleWarn'), {
          description: t('cases.scenario.singleWarnDesc'),
        })
        return
      }
      if (result.requests.length === 0) {
        toast.warning(t('cases.scenario.textNoRequest'))
        return
      }
      const existing = flow.nodes ?? []
      let nodes = existing
      const created: V1FlowNode[] = []
      const nameToId = new Map<string, string>()
      for (const request of result.requests) {
        const node = createNode(NODE_TYPE.HTTP_REQUEST, nodes)
        const id = node.id as string
        const usedNames = new Set(
          nodes.map(item => item.name).filter((name): name is string => Boolean(name)),
        )
        let name = request.name || id
        if (usedNames.has(name)) {
          let suffix = 2
          while (usedNames.has(`${name} ${suffix}`)) suffix += 1
          name = `${name} ${suffix}`
        }
        const nextNode: V1FlowNode = {
          ...node,
          name,
          http: {
            ...(node.http ?? {}),
            method: request.method,
            url: request.url,
            headers: request.headers,
            body: request.body,
            verify: request.verify,
            extractors: request.extractors,
          },
        }
        created.push(nextNode)
        nodes = [...nodes, nextNode]
        if (request.refName) nameToId.set(request.refName, id)
        if (request.name) nameToId.set(request.name, id)
        nameToId.set(name, id)
      }

      const edges: V1FlowEdge[] = [...(flow.edges ?? [])]
      const edgeKeys = new Set(edges.map(edge => `${edge?.from}->${edge?.to}`))
      const addEdge = (from: string | undefined, to: string | undefined) => {
        if (!from || !to || from === to) return
        const key = `${from}->${to}`
        if (edgeKeys.has(key)) return
        edgeKeys.add(key)
        edges.push({ from, to, condition: '' })
      }
      const hasRefs = result.requests.some(request => request.refs.length > 0)
      if (hasRefs) {
        result.requests.forEach((request, index) => {
          const toId = created[index].id
          for (const ref of request.refs) addEdge(nameToId.get(ref), toId)
        })
      } else {
        for (let index = 1; index < created.length; index += 1) {
          addEdge(created[index - 1].id, created[index].id)
        }
      }

      const variableRecord: Record<string, string> = {}
      for (const variable of result.variables) {
        if (variable.name) variableRecord[variable.name] = variable.value
      }
      const nextFlow: V1Flow = withSyncedDeps({
        ...flow,
        nodes,
        edges,
        variables: mergeVariables(flow.variables, variableRecord),
      })

      const auto = autoLayout(nextFlow)
      setPositions(prev => {
        const next = { ...prev }
        for (const node of created) {
          const id = node.id as string
          const base = auto[id] ?? { x: 0, y: 0 }
          next[id] = freeSpot(base, next)
        }
        savePositions(caseId, next)
        return next
      })
      const formatLabel =
        result.format === 'hurl' ? 'Hurl' : result.format === 'bruno' ? 'Bruno' : '.http'
      commitFlow(t('cases.scenario.step.importFormat', { format: formatLabel }), () => nextFlow)
      setSelectedNodeId(created[0].id ?? null)
      setSelectedEdgeId(null)
      setInspectorOpen(true)
      setTextImportOpen(false)
      const verifyCount = result.requests.reduce((sum, item) => sum + item.verify.length, 0)
      toast.success(t('cases.scenario.textImported', { count: created.length }), {
        description:
          verifyCount > 0
            ? t('cases.scenario.textImportedVerify', { count: verifyCount })
            : t('cases.scenario.inspectorHint'),
      })
    },
    [flow, caseId, freeSpot, commitFlow],
  )

  const handleToggleNode = useCallback(
    (id: string) => {
      commitFlow(t('cases.scenario.step.toggleNode'), current => ({
        ...current,
        nodes: (current.nodes ?? []).map(node =>
          node.id === id
            ? { ...node, enabled: node.enabled === false ? undefined : false }
            : node,
        ),
      }))
    },
    [commitFlow],
  )

  const handleChangeEdge = useCallback(
    (next: V1FlowEdge) => {
      commitFlow(
        t('cases.scenario.step.editEdge'),
        current =>
          withSyncedDeps({
            ...current,
            edges: (current.edges ?? []).map(edge =>
              edge?.from === next.from && edge?.to === next.to ? next : edge,
            ),
          }),
        `edge:${next.from}->${next.to}`,
      )
    },
    [commitFlow],
  )

  const handleDeleteEdge = useCallback(
    (edge: V1FlowEdge) => {
      commitFlow(t('cases.scenario.step.deleteEdge'), current =>
        withSyncedDeps({
          ...current,
          edges: (current.edges ?? []).filter(
            item => !(item?.from === edge.from && item?.to === edge.to),
          ),
        }),
      )
      setSelectedEdgeId(null)
    },
    [commitFlow],
  )

  const handleMergeVariables = useCallback(
    (record: Record<string, string>) => {
      commitFlow(t('cases.scenario.step.mergeVariables'), current => ({
        ...current,
        variables: mergeVariables(current.variables, record),
      }))
    },
    [commitFlow],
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
    toast.success(t('cases.scenario.relayoutDone'))
  }, [flow, caseId])

  // 保存版本
  const save = useMutation({
    mutationFn: () => {
      if (!flow) throw new Error(t('cases.scenario.flowNotLoaded'))
      return flowApi.saveFlow(caseId, normalizeFlow(flow), t('cases.scenario.saveCommitMessage'))
    },
    onSuccess: result => {
      const revision = result.revision?.seq ?? 0
      toast.success(t('cases.scenario.saved'), {
        description: t('cases.scenario.savedDesc', {
          revision,
          message: result.revision?.message ? t('cases.common.kvSeparator') + result.revision.message : '',
        }),
      })
      setDirty(false)
      clearFlowDraft(caseId)
      clearHistory()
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
    onError: error => toast.error(t('cases.scenario.saveFailed'), { description: errorText(error) }),
  })

  // 校验
  const validate = useMutation({
    mutationFn: () => {
      if (!flow) throw new Error(t('cases.scenario.flowNotLoaded'))
      return flowApi.validateFlow({ flow: normalizeFlow(flow) })
    },
    onSuccess: result => {
      const list = result.issues ?? []
      setIssues(list)
      if (result.ok) {
        toast.success(t('cases.scenario.validPassed'), { description: t('cases.scenario.validPassedDesc') })
      } else {
        toast.error(t('cases.scenario.validIssues', { count: list.length }), { description: list[0]?.message })
      }
    },
    onError: error => toast.error(t('cases.scenario.validFailed'), { description: errorText(error) }),
  })

  // 编译预览
  const compile = useMutation({
    mutationFn: () => {
      if (!flow) throw new Error(t('cases.scenario.flowNotLoaded'))
      return flowApi.compileFlow({ flow: normalizeFlow(flow) })
    },
    onSuccess: result => {
      setCompilePreview({ yaml: result.yaml ?? '', json: result.json ?? '' })
    },
    onError: error => toast.error(t('cases.scenario.compileFailed'), { description: errorText(error) }),
  })

  // 运行（试跑）：有未保存修改时先保存再启动
  const run = useMutation({
    mutationFn: async (options: CaseRunOptions) => {
      if (!flow) throw new Error(t('cases.scenario.flowNotLoaded'))
      let savedFlow: V1Flow | null = null
      if (dirtyRef.current) {
        const saved = await flowApi.saveFlow(caseId, normalizeFlow(flow), t('cases.scenario.saveAndRun'))
        savedFlow = saved.flow ? cloneFlow(saved.flow) : null
      }
      const result = await api.runCase(caseId, options)
      return { savedFlow, result }
    },
    onSuccess: ({ savedFlow, result }) => {
      if (savedFlow) {
        setFlow(savedFlow)
        setDirty(false)
        clearFlowDraft(caseId)
        clearHistory()
        setIssues([])
        queryClient.setQueryData(['case-flow', caseId], savedFlow)
        void queryClient.invalidateQueries({ queryKey: ['cases'] })
        void queryClient.invalidateQueries({ queryKey: ['case-preview', caseId] })
        void queryClient.invalidateQueries({ queryKey: ['case', caseId] })
      }
      if (result.warning) {
        toast.warning(t('cases.lib.createdNotStarted'), { description: result.warning })
      } else {
        toast.success(result.started ? t('cases.scenario.taskStarted') : t('cases.scenario.taskCreated'), {
          description: `task ${result.task_id}`,
        })
      }
    },
    onError: error => toast.error(t('cases.scenario.runFailed'), { description: errorText(error) }),
  })

  // 快捷键：Cmd/Ctrl+S 保存、Cmd/Ctrl+Z 撤销、Shift+Cmd/Ctrl+Z 重做、Cmd/Ctrl+D 复制、Delete 删除
  useEffect(() => {
    const isEditable = (target: EventTarget | null) => {
      const element = target as HTMLElement | null
      if (!element) return false
      const tag = element.tagName
      return tag === 'INPUT' || tag === 'TEXTAREA' || tag === 'SELECT' || element.isContentEditable
    }
    const onKeyDown = (event: KeyboardEvent) => {
      const mod = event.metaKey || event.ctrlKey
      const key = event.key.toLowerCase()
      if (mod && key === 's') {
        event.preventDefault()
        if (dirty && !save.isPending) save.mutate()
        return
      }
      if (view !== 'canvas') return
      if (mod && key === 'z') {
        if (isEditable(event.target)) return
        event.preventDefault()
        if (event.shiftKey) redo()
        else undo()
        return
      }
      if (mod && key === 'y') {
        if (isEditable(event.target)) return
        event.preventDefault()
        redo()
        return
      }
      if (mod && key === 'd') {
        if (isEditable(event.target) || !selectedNodeId) return
        event.preventDefault()
        handleDuplicateNode(selectedNodeId)
        return
      }
      if ((event.key === 'Delete' || event.key === 'Backspace') && !isEditable(event.target)) {
        if (selectedNodeId) {
          event.preventDefault()
          handleDeleteNode(selectedNodeId)
        } else if (selectedEdge) {
          event.preventDefault()
          handleDeleteEdge(selectedEdge)
        }
      }
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [
    dirty,
    save,
    view,
    undo,
    redo,
    selectedNodeId,
    selectedEdge,
    handleDuplicateNode,
    handleDeleteNode,
    handleDeleteEdge,
  ])

  const handleReset = () => {
    const data = flowQuery.data
    if (!data) return
    setFlow(cloneFlow(data))
    setDirty(false)
    clearFlowDraft(caseId)
    clearHistory()
    setIssues([])
    setSelectedNodeId(null)
    setSelectedEdgeId(null)
    setInspectorOpen(false)
    toast.success(t('cases.scenario.resetDone'))
  }

  const switchCase = async (nextId: string) => {
    if (nextId === caseId) return
    if (dirtyRef.current) {
      const ok = await confirm({
        title: t('cases.scenario.switchTitle'),
        message: t('cases.scenario.switchCaseMsg'),
        confirmText: t('cases.scenario.discardAndSwitch'),
        danger: true,
      })
      if (!ok) return
      clearFlowDraft(caseId)
    }
    setCaseId(nextId)
  }

  const switchView = async (next: 'canvas' | 'yaml') => {
    if (next === view) return
    if (next === 'yaml' && dirty) {
      const ok = await confirm({
        title: t('cases.scenario.switchTitle'),
        message: t('cases.scenario.switchViewMsg'),
        confirmText: t('cases.scenario.discardAndSwitch'),
        danger: true,
      })
      if (!ok) return
      if (flowQuery.data) setFlow(cloneFlow(flowQuery.data))
      setDirty(false)
      clearFlowDraft(caseId)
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
        title={t('cases.scenario.noCasesTitle')}
        hint={t('cases.scenario.noCasesHint')}
      />
    )
  }

  if (!caseId) {
    return (
      <EmptyState
        icon="∅"
        title={t('cases.scenario.selectCaseTitle')}
        hint={t('cases.scenario.selectCaseHint')}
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
        title={t('cases.scenario.flowLoadFailed')}
        hint={errorText(flowQuery.error)}
        action={
          <button type="button" className="btn btn-sm" onClick={() => void flowQuery.refetch()}>
            {t('cases.common.retry')}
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
            title={t('cases.scenario.selectCaseTitleAttr')}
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
            {t('cases.scenario.view.canvas')}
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
              title={t('cases.scenario.addRequestTitle')}
              onClick={() => setAddOpen(true)}
            >
              <IconPlus size={15} stroke={1.8} /> {t('cases.scenario.addRequest')}
            </button>
            <button
              type="button"
              className="btn btn-sm"
              title={t('cases.scenario.importCurlTitle')}
              onClick={() => setCurlOpen(true)}
            >
              <IconTerminal2 size={15} stroke={1.8} /> {t('cases.debug.importCurl')}
            </button>
            <button
              type="button"
              className="btn btn-sm"
              title={t('cases.scenario.importTextTitle')}
              onClick={() => setTextImportOpen(true)}
            >
              <IconFileImport size={15} stroke={1.8} /> {t('cases.scenario.importText')}
            </button>
            <button
              type="button"
              className="btn btn-sm btn-ghost px-1.5"
              disabled={!canUndo}
              title={canUndo ? t('cases.scenario.undoTitle') : t('cases.scenario.undoDisabled')}
              onClick={undo}
            >
              <IconArrowBackUp size={15} stroke={1.8} />
            </button>
            <button
              type="button"
              className="btn btn-sm btn-ghost px-1.5"
              disabled={!canRedo}
              title={canRedo ? t('cases.scenario.redoTitle') : t('cases.scenario.redoDisabled')}
              onClick={redo}
            >
              <IconArrowForwardUp size={15} stroke={1.8} />
            </button>
            <button
              type="button"
              className="btn btn-sm btn-ghost"
              title={t('cases.scenario.variablesTitle')}
              onClick={() => setSettingsOpen('variables')}
            >
              <IconVariable size={15} stroke={1.8} /> {t('cases.scenario.variables')}
            </button>
            <button
              type="button"
              className="btn btn-sm btn-ghost"
              title={t('cases.scenario.globalSettingsTitle')}
              onClick={() => setSettingsOpen('load')}
            >
              <IconSettings size={15} stroke={1.8} /> {t('cases.scenario.globalSettings')}
            </button>
            <button
              type="button"
              className="btn btn-sm"
              title={t('cases.scenario.validateTitle')}
              disabled={validate.isPending}
              onClick={() => validate.mutate()}
            >
              <IconChecklist size={15} stroke={1.8} />
              {validate.isPending ? t('cases.scenario.validating') : t('cases.scenario.validate')}
            </button>
            <button
              type="button"
              className="btn btn-sm btn-primary"
              title={t('cases.scenario.saveVersionTitle')}
              disabled={!dirty || save.isPending}
              onClick={() => save.mutate()}
            >
              <IconDeviceFloppy size={15} stroke={1.8} />
              {save.isPending ? t('cases.scenario.saving') : t('cases.scenario.saveVersion')}
            </button>
            <button
              type="button"
              className="btn btn-sm"
              title={t('cases.scenario.runTitle')}
              onClick={() => setRunOpen(true)}
            >
              <IconPlayerPlay size={15} stroke={1.8} /> {t('cases.scenario.run')}
            </button>
            <button
              ref={moreTriggerRef}
              type="button"
              className={clsx('btn btn-sm btn-ghost', moreOpen && 'btn-primary')}
              aria-haspopup="menu"
              aria-expanded={moreOpen}
              title={t('cases.scenario.moreTitle')}
              onClick={() => setMoreOpen(previous => !previous)}
            >
              <IconDots size={15} stroke={1.8} /> {t('cases.scenario.more')}
            </button>
            <FloatingPanel
              anchorRef={moreTriggerRef}
              open={moreOpen}
              onClose={() => setMoreOpen(false)}
              align="end"
              width={236}
            >
              <div className="action-menu">
                <div className="action-menu-head">{t('cases.scenario.toolsHead')}</div>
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
                  {compile.isPending ? t('cases.scenario.compiling') : t('cases.scenario.compilePreview')}
                  <span className="action-menu-hint">{t('cases.scenario.compileHint')}</span>
                </button>
                <button
                  type="button"
                  className="action-menu-item"
                  onClick={() => {
                    setMoreOpen(false)
                    relayout()
                  }}
                >
                  <IconLayoutGrid size={15} stroke={1.8} /> {t('cases.scenario.autoLayout')}
                  <span className="action-menu-hint">{t('cases.scenario.autoLayoutHint')}</span>
                </button>
                <button
                  type="button"
                  className="action-menu-item"
                  onClick={() => {
                    setMoreOpen(false)
                    setTextExportOpen(true)
                  }}
                >
                  <IconFileExport size={15} stroke={1.8} /> {t('cases.scenario.exportText')}
                  <span className="action-menu-hint">{t('cases.scenario.exportTextHint')}</span>
                </button>
                <button
                  type="button"
                  className="action-menu-item"
                  onClick={() => {
                    setMoreOpen(false)
                    void queryClient.invalidateQueries({ queryKey: ['case-flow', caseId] })
                  }}
                >
                  <IconRefresh size={15} stroke={1.8} /> {t('cases.scenario.reloadFlow')}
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
                  {t('cases.scenario.resetSaved')}
                </button>
              </div>
            </FloatingPanel>
            <button
              type="button"
              className="btn btn-sm btn-ghost lg:hidden"
              title={t('cases.scenario.inspectorTitle')}
              onClick={() => setInspectorOpen(true)}
            >
              <IconInfoCircle size={15} stroke={1.8} /> {t('cases.scenario.inspector')}
            </button>
          </>
        ) : null}

        {/* 未保存提示一直显示；操作说明只在宽屏露出，避免把工具条挤成两行 */}
        {view === 'canvas' && dirty ? (
          <span className="badge badge-warn ml-auto">{t('cases.scenario.statusUnsaved')}</span>
        ) : (
          <span className="ml-auto hidden items-center gap-1 text-[11px] text-subtle 2xl:flex">
            {view === 'canvas' ? t('cases.scenario.statusCanvasHint') : t('cases.scenario.statusYamlHint')}
          </span>
        )}
      </div>

      {view === 'yaml' ? (
        <FlowYamlView caseId={caseId} onIssues={setIssues} />
      ) : (
        <>
          {issues.length > 0 ? (
            <div className="flex flex-wrap items-center gap-2 border-b border-border bg-danger-soft/50 px-4 py-1.5 text-[11px] text-danger">
              <span className="flex items-center gap-1 font-medium">
                <IconAlertTriangle size={13} stroke={1.8} /> {t('cases.scenario.issuesBanner', { count: issues.length })}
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
              {issues.length > 4 ? <span className="text-subtle">{t('cases.scenario.issuesMore', { count: issues.length })}</span> : null}
              <button
                type="button"
                className="ml-auto text-subtle hover:text-foreground"
                onClick={() => setIssues([])}
              >
                {t('cases.scenario.clear')}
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
              aria-label={t('cases.scenario.resizePaletteAria')}
              title={t('cases.scenario.resizePaletteTitle')}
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
                <span>{t('cases.scenario.statNodes', { count: flow.nodes?.length ?? 0 })}</span>
                <span>{t('cases.scenario.statEdges', { count: flow.edges?.length ?? 0 })}</span>
                <span>{t('cases.scenario.statVars', { count: flow.variables?.length ?? 0 })}</span>
                {isSingle ? <span className="text-warning">{t('cases.scenario.singleLayoutHint')}</span> : null}
                <span className="ml-auto">
                  {t('cases.scenario.localPositionsHint')}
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
              aria-label={t('cases.scenario.resizeInspectorAria')}
              title={t('cases.scenario.resizeInspectorTitle')}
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
                  {selectedNode
                    ? t('cases.scenario.panel.nodeConfig')
                    : selectedEdge
                      ? t('cases.scenario.panel.edgeCondition')
                      : t('cases.scenario.panel.overview')}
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
                  {t('cases.scenario.collapse')}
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
            commitFlow(t('cases.scenario.step.editSettings'), current => ({
              ...current,
              variables: next.variables,
              settings: next.settings,
            }))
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
            clearFlowDraft(caseId)
            void queryClient.invalidateQueries({ queryKey: ['case-flow', caseId] })
            void queryClient.invalidateQueries({ queryKey: ['case-preview', caseId] })
            void queryClient.invalidateQueries({ queryKey: ['cases'] })
          }}
        />
      ) : null}

      {curlOpen ? (
        <CurlImportDialog onClose={() => setCurlOpen(false)} onImport={handleImportCurl} />
      ) : null}

      {textImportOpen ? (
        <TextCaseImportDialog
          onClose={() => setTextImportOpen(false)}
          onImport={handleImportText}
        />
      ) : null}

      {textExportOpen ? (
        <TextCaseExportDialog flow={flow} onClose={() => setTextExportOpen(false)} />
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
