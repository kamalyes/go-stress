import { useEffect, useMemo, useRef, useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { useNavigate } from 'react-router'
import { toast } from 'sonner'
import { api, errorText, type HARAnalysis, type HARStep } from '@/lib/api'
import { useI18n } from '@/lib/i18n'
import { Drawer } from '@/components/drawer'
import { OrderStep } from './order-step'
import { PreviewStep } from './preview-step'
import { SourceStep } from './source-step'
import { VariablesStep } from './variables-step'
import { buildVariablePayload } from './helpers'
import { PHASES, VAR_NAME_PATTERN, type Phase, type VariableDraft } from './types'

/**
 * HAR 导入向导（抽屉）
 *
 * HAR 记录的是浏览器发出的请求，文件顺序并不等于真实业务流程：同一页面的并发
 * 请求可能后发先记，登录与查列表也可能被记反因此这里先让用户把步骤排成真实
 * 顺序，再基于该顺序分析「哪一步的响应值被后面的步骤带上了」
 *
 * 变量配置是逐个确认的：先选中一个作为主变量，配置名称与注入位置；确认后可继续
 * 选下一个每个注入位置还能改引用前面已配置的其它提取器，对应配置里的
 * {{.步骤名.变量名}}
 */
export function HARImportDrawer({
  open,
  initialHarText,
  onClose,
}: {
  open: boolean
  initialHarText?: string
  onClose: () => void
}) {
  const { t } = useI18n()
  if (!open) return null
  return (
    <Drawer
      open
      width={1000}
      title={t('task.har.title')}
      subtitle={t('task.har.subtitle')}
      onClose={onClose}
    >
      <HARImportContent initialHarText={initialHarText} onClose={onClose} />
    </Drawer>
  )
}

function HARImportContent({
  initialHarText,
  onClose,
}: {
  initialHarText?: string
  onClose: () => void
}) {
  const navigate = useNavigate()
  const { t } = useI18n()

  const [phase, setPhase] = useState<Phase>('source')
  const [harText, setHarText] = useState(initialHarText ?? '')
  const [fileName, setFileName] = useState(initialHarText ? t('task.har.recordedExport') : '')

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
        toast.success(t('task.har.toast.parsed', { count: data.steps.length }))
        return
      }
      // 顺序变了，之前的变量配置与注入位置都不再成立
      setConfigured([])
      setPrimaryKey('')
      setDraft(null)
      setPhase('variables')
      toast.success(t('task.har.toast.analyzed', { count: data.variables.length }))
    },
    onError: error => toast.error(t('task.har.toast.analyzeFailed', { error: errorText(error) })),
  })

  const buildMutation = useMutation({
    mutationFn: () => api.buildHAR(harText, order, buildVariablePayload(configured, configuredByKey)),
    onSuccess: data => {
      setYamlText(data.yaml)
      setPhase('preview')
      toast.success(t('task.har.toast.built', { count: data.steps }))
    },
    onError: error => toast.error(t('task.har.toast.buildFailed', { error: errorText(error) })),
  })

  // 从录制抽屉带进来的 HAR：直接解析
  const startedRef = useRef(false)
  useEffect(() => {
    if (!initialHarText || startedRef.current) return
    startedRef.current = true
    analyzeMutation.mutate({ har: initialHarText })
    // analyzeMutation 每次渲染都是新引用，这里只按内容触发一次
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [initialHarText])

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
      toast.error(t('task.har.toast.readFailed', { error: errorText(error) }))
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
      toast.error(t('task.har.toast.invalidName'))
      return
    }
    const duplicated = configured.some(
      item => item.key !== draft.key && item.stepIndex === draft.stepIndex && item.name === name,
    )
    if (duplicated) {
      toast.error(t('task.har.toast.duplicate', { step: draft.stepIndex, name }))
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

  /** 不可达阶段的引导文案：点击时用 toast 告诉用户下一步该做什么 */
  const phaseHint = (key: Phase): string => {
    switch (key) {
      case 'order':
        return t('task.har.hint.order')
      case 'variables':
        return t('task.har.hint.variables')
      case 'preview':
        return t('task.har.hint.preview')
      default:
        return ''
    }
  }

  return (
    <div className="flex flex-col gap-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <div className="segmented">
          {PHASES.map((item, index) => {
            const reachable = phaseReachable(item.key)
            return (
              <button
                type="button"
                key={item.key}
                className={
                  phase === item.key
                    ? 'is-active'
                    : !reachable
                      ? 'opacity-55'
                      : undefined
                }
                aria-disabled={!reachable}
                title={reachable ? undefined : phaseHint(item.key)}
                onClick={() => {
                  if (item.key === phase) return
                  // 回到第一步只切换视图，不清空已导入内容
                  if (item.key === 'source') {
                    setPhase('source')
                    return
                  }
                  if (!reachable) {
                    toast.info(t('task.har.toast.unreachable', { phase: t(item.labelKey) }), {
                      description: phaseHint(item.key),
                    })
                    return
                  }
                  setPhase(item.key)
                }}
              >
                <span className="mr-1 text-[10px] opacity-70">{index + 1}</span>
                {t(item.labelKey)}
              </button>
            )
          })}
        </div>
        <span className="text-[11px] text-subtle">
          {t('task.har.stepCounter', {
            current: PHASES.findIndex(item => item.key === phase) + 1,
            total: PHASES.length,
          })}
        </span>
      </div>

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
          onCreate={() => {
            onClose()
            navigate('/plans/new', { state: { configText: yamlText } })
          }}
        />
      ) : null}
    </div>
  )
}
