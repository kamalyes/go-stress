import { useEffect, useMemo, useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { useLocation, useNavigate } from 'react-router'
import { toast } from 'sonner'
import { api, errorText, type HARAnalysis, type HARStep } from '@/lib/api'
import { Panel, PanelHead } from '@/components/ui'
import { OrderStep } from './order-step'
import { PreviewStep } from './preview-step'
import { SourceStep } from './source-step'
import { VariablesStep } from './variables-step'
import { buildVariablePayload } from './helpers'
import { PHASES, VAR_NAME_PATTERN, type Phase, type VariableDraft } from './types'

/**
 * HAR 导入向导
 *
 * HAR 记录的是浏览器发出的请求，文件顺序并不等于真实业务流程：同一页面的并发
 * 请求可能后发先记，登录与查列表也可能被记反因此这里先让用户把步骤排成真实
 * 顺序，再基于该顺序分析「哪一步的响应值被后面的步骤带上了」
 *
 * 变量配置是逐个确认的：先选中一个作为主变量，配置名称与注入位置；确认后可继续
 * 选下一个每个注入位置还能改引用前面已配置的其它提取器，对应配置里的
 * {{.步骤名.变量名}}
 */
export function HARImportPage() {
  const navigate = useNavigate()
  const location = useLocation()

  // 录制页导出 HAR 后跳到这里：自动带内容并开始解析
  const importedHAR = (location.state as { harText?: string } | null)?.harText ?? ''

  const [phase, setPhase] = useState<Phase>('source')
  const [harText, setHarText] = useState(importedHAR)
  const [fileName, setFileName] = useState(importedHAR ? '录制导出' : '')

  // recordedSteps 保持录制顺序，用于排序阶段展示；analysis.steps 是排定后的顺序
  const [recordedSteps, setRecordedSteps] = useState<HARStep[]>([])
  const [order, setOrder] = useState<number[]>([])
  const [analysis, setAnalysis] = useState<HARAnalysis | null>(null)

  const [configured, setConfigured] = useState<VariableDraft[]>([])
  const [primaryKey, setPrimaryKey] = useState('')
  const [draft, setDraft] = useState<VariableDraft | null>(null)
  const [yamlText, setYamlText] = useState('')

  const configuredByKey = useMemo(() => {
    const map = new Map<string, VariableDraft>()
    for (const item of configured) map.set(item.key, item)
    return map
  }, [configured])

  const analyzeMutation = useMutation({
    mutationFn: (payload: { har: string; order?: number[] }) => api.analyzeHAR(payload.har, payload.order),
    onSuccess: (data, payload) => {
      setAnalysis(data)
      if (!payload.order) {
        setRecordedSteps(data.steps)
        setOrder(data.steps.map(step => step.index - 1))
        setConfigured([])
        setPrimaryKey('')
        setDraft(null)
        setPhase('order')
        toast.success(`已解析 ${data.steps.length} 个请求，请先确认执行顺序`)
        return
      }
      // 顺序变了，之前的变量配置与注入位置都不再成立
      setConfigured([])
      setPrimaryKey('')
      setDraft(null)
      setPhase('variables')
      toast.success(`已按新顺序分析，发现 ${data.variables.length} 个可注入变量`)
    },
    onError: error => toast.error(`解析 HAR 失败：${errorText(error)}`),
  })

  const buildMutation = useMutation({
    mutationFn: () => api.buildHAR(harText, order, buildVariablePayload(configured, configuredByKey)),
    onSuccess: data => {
      setYamlText(data.yaml)
      setPhase('preview')
      toast.success(`已生成 ${data.steps} 个步骤的配置`)
    },
    onError: error => toast.error(`生成配置失败：${errorText(error)}`),
  })

  // 从录制页带进来的 HAR：直接解析，并清掉 history state 避免刷新重复触发
  useEffect(() => {
    if (!importedHAR) return
    analyzeMutation.mutate({ har: importedHAR })
    navigate(location.pathname, { replace: true, state: null })
    // analyzeMutation / navigate 每次渲染都是新引用，这里只按内容触发一次
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [importedHAR])

  const resetAll = () => {
    setPhase('source')
    setHarText('')
    setFileName('')
    setRecordedSteps([])
    setOrder([])
    setAnalysis(null)
    setConfigured([])
    setPrimaryKey('')
    setDraft(null)
    setYamlText('')
  }

  const handleFile = async (file: File | undefined) => {
    if (!file) return
    try {
      const text = await file.text()
      setHarText(text)
      setFileName(file.name)
      setAnalysis(null)
      setRecordedSteps([])
      setOrder([])
      setConfigured([])
      setPrimaryKey('')
      setDraft(null)
      analyzeMutation.mutate({ har: text })
    } catch (error) {
      toast.error(`读取文件失败：${errorText(error)}`)
    }
  }

  const moveOrder = (position: number, delta: number) => {
    setOrder(prev => {
      const target = position + delta
      if (target < 0 || target >= prev.length) return prev
      const next = [...prev]
      ;[next[position], next[target]] = [next[target], next[position]]
      return next
    })
  }

  const pinTop = (position: number) => {
    setOrder(prev => {
      if (position <= 0) return prev
      const next = [...prev]
      const [item] = next.splice(position, 1)
      next.unshift(item)
      return next
    })
  }

  const confirmDraft = () => {
    if (!draft) return
    const name = draft.name.trim()
    if (!VAR_NAME_PATTERN.test(name)) {
      toast.error('变量名只能使用字母、数字、下划线，且不能以数字开头')
      return
    }
    const duplicated = configured.some(
      item => item.key !== draft.key && item.stepIndex === draft.stepIndex && item.name === name,
    )
    if (duplicated) {
      toast.error(`第 ${draft.stepIndex} 步已经有同名变量 ${name}`)
      return
    }

    const next = { ...draft, name }
    setConfigured(prev => {
      const exists = prev.some(item => item.key === next.key)
      return exists ? prev.map(item => (item.key === next.key ? next : item)) : [...prev, next]
    })
    if (!primaryKey) setPrimaryKey(next.key)
    setDraft(null)
  }

  const removeConfigured = (key: string) => {
    setConfigured(prev => {
      const next = prev.filter(item => item.key !== key)
      if (primaryKey === key) setPrimaryKey(next[0]?.key ?? '')
      return next
    })
  }

  const orderSteps = order.map(recordedIndex => recordedSteps[recordedIndex]).filter(Boolean)

  /** 阶段是否可达：避免点到「生成配置」却还是旧内容 */
  const phaseReachable = (key: Phase): boolean => {
    switch (key) {
      case 'source':
        return true
      case 'order':
        return Boolean(analysis)
      case 'variables':
        return Boolean(analysis) && (phase === 'variables' || phase === 'preview')
      default:
        return phase === 'preview' && Boolean(yamlText)
    }
  }

  return (
    <Panel>
      <PanelHead
        title="从 HAR 导入"
        subtitle="先排真实执行顺序，再逐个确认要注入的变量，最后生成可提交的配置"
        actions={
          <div className="flex flex-wrap items-center gap-2">
            <div className="segmented">
              {PHASES.map(item => (
                <button
                  type="button"
                  key={item.key}
                  className={phase === item.key ? 'is-active' : undefined}
                  disabled={!phaseReachable(item.key)}
                  onClick={() => {
                    if (item.key === phase) return
                    if (item.key === 'source') {
                      resetAll()
                      return
                    }
                    setPhase(item.key)
                  }}
                >
                  {item.label}
                </button>
              ))}
            </div>
          </div>
        }
      />

      {phase === 'source' ? (
        <SourceStep
          harText={harText}
          fileName={fileName}
          pending={analyzeMutation.isPending}
          onTextChange={value => {
            setHarText(value)
            setFileName('')
          }}
          onFile={file => void handleFile(file)}
          onAnalyze={() => analyzeMutation.mutate({ har: harText })}
        />
      ) : null}

      {phase === 'order' ? (
        <OrderStep
          steps={orderSteps}
          pending={analyzeMutation.isPending}
          onPin={pinTop}
          onMove={moveOrder}
          onReset={resetAll}
          onNext={() => analyzeMutation.mutate({ har: harText, order })}
        />
      ) : null}

      {phase === 'variables' && analysis ? (
        <VariablesStep
          analysis={analysis}
          configured={configured}
          primaryKey={primaryKey}
          draft={draft}
          pending={buildMutation.isPending}
          onSetPrimary={setPrimaryKey}
          onRemove={removeConfigured}
          onDraftChange={setDraft}
          onSaveDraft={confirmDraft}
          onBack={() => setPhase('order')}
          onBuild={() => buildMutation.mutate()}
        />
      ) : null}

      {phase === 'preview' ? (
        <PreviewStep
          yamlText={yamlText}
          onBack={() => setPhase('variables')}
          onCreate={() => navigate('/plans/new', { state: { configText: yamlText } })}
        />
      ) : null}
    </Panel>
  )
}
