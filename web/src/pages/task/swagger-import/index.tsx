import { useMemo, useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { useNavigate } from 'react-router'
import { toast } from 'sonner'
import { api, errorText, type SwaggerAnalysis, type SwaggerOperationInfo } from '@/lib/api'
import { Field, Panel, PanelHead } from '@/components/ui'
import { copyText } from '@/lib/clipboard'
import { MethodTag } from '../record/method-tag'
import { PHASES, type Phase } from './types'

/**
 * Swagger / OpenAPI 导入向导
 *
 * 文档里动辄几十个接口，直接全量生成一份配置既跑不动也不好读这里把流程拆成
 * 「解析 → 选接口 → 排顺序 → 确认变量」四步：先看清单再决定压哪几个，
 * 顺序决定步骤链，最后确认路径/查询参数的变量默认值再生成配置
 */
export function SwaggerImportPage() {
  const navigate = useNavigate()

  const [phase, setPhase] = useState<Phase>('source')
  const [source, setSource] = useState('')
  const [baseURL, setBaseURL] = useState('')
  const [analysis, setAnalysis] = useState<SwaggerAnalysis | null>(null)
  const [order, setOrder] = useState<number[]>([])
  const [variables, setVariables] = useState<Record<string, string>>({})
  const [yamlText, setYamlText] = useState('')

  const operations = analysis?.operations ?? []
  const selected = useMemo(() => new Set(order), [order])

  const analyzeMutation = useMutation({
    mutationFn: (input: { source: string; base_url: string }) => api.analyzeSwagger(input),
    onSuccess: data => {
      const ops = data.operations ?? []
      if (ops.length === 0) {
        toast.error('文档里没有可导入的接口')
        return
      }
      setAnalysis(data)
      setBaseURL(data.base_url)
      setOrder(ops.map(item => item.index))
      setVariables(
        Object.fromEntries(Object.entries(data.variables ?? {}).map(([key, value]) => [key, String(value ?? '')])),
      )
      setYamlText('')
      setPhase('endpoints')
      toast.success(`已解析 ${ops.length} 个接口，请选择要压的接口与顺序`)
    },
    onError: error => toast.error(`解析失败：${errorText(error)}`),
  })

  const buildMutation = useMutation({
    mutationFn: () =>
      api.buildSwagger({
        source,
        base_url: baseURL.trim(),
        order,
        variables,
      }),
    onSuccess: data => {
      setYamlText(data.yaml)
      setPhase('preview')
      toast.success(`已生成 ${data.api_count} 个接口的配置`)
    },
    onError: error => toast.error(`生成配置失败：${errorText(error)}`),
  })

  const resetAll = () => {
    setPhase('source')
    setAnalysis(null)
    setOrder([])
    setVariables({})
    setYamlText('')
  }

  const handleFile = async (file: File | undefined) => {
    if (!file) return
    try {
      setSource(await file.text())
      toast.success(`已读取 ${file.name}`)
    } catch (error) {
      toast.error(`读取文件失败：${errorText(error)}`)
    }
  }

  const toggle = (index: number) => {
    setOrder(prev => (prev.includes(index) ? prev.filter(item => item !== index) : [...prev, index]))
  }

  const move = (position: number, delta: number) => {
    setOrder(prev => {
      const target = position + delta
      if (target < 0 || target >= prev.length) return prev
      const next = [...prev]
      ;[next[position], next[target]] = [next[target], next[position]]
      return next
    })
  }

  /** 阶段可达性：没解析过文档时不允许跳到后续步骤 */
  const phaseReachable = (key: Phase): boolean => {
    switch (key) {
      case 'source':
        return true
      case 'endpoints':
        return Boolean(analysis)
      case 'variables':
        return Boolean(analysis) && order.length > 0
      default:
        return Boolean(yamlText)
    }
  }

  return (
    <Panel>
      <PanelHead
        title="从 Swagger 导入"
        subtitle="先解析接口清单，选要压的接口并排好步骤顺序，再确认变量后生成配置"
        actions={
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
        }
      />

      {phase === 'source' ? (
        <div className="flex flex-col gap-4 px-5 py-4">
          <div className="rounded-lg border border-dashed border-border px-4 py-6 text-center">
            <p className="text-sm font-semibold">选择 Swagger / OpenAPI 文档</p>
            <p className="hint mt-1">支持 OpenAPI 3 与 Swagger 2.0，JSON / YAML 均可</p>
            <label className="btn btn-sm btn-primary mt-3 inline-flex cursor-pointer">
              选择文件
              <input
                type="file"
                accept=".json,.yaml,.yml,application/json"
                className="hidden"
                onChange={event => {
                  void handleFile(event.target.files?.[0])
                  event.target.value = ''
                }}
              />
            </label>
          </div>

          <Field label="或者粘贴文档 URL / 内容" hint="填 URL 会由 Master 下载；也可以直接粘贴 JSON / YAML 原文">
            <textarea
              className="textarea mono"
              rows={10}
              spellCheck={false}
              placeholder="https://api.example.com/openapi.json"
              value={source}
              onChange={event => setSource(event.target.value)}
            />
          </Field>

          <Field label="目标地址覆盖（可选）" hint="留空使用文档里的 host / basePath / servers">
            <input
              className="input mono"
              placeholder="https://api.example.com"
              value={baseURL}
              onChange={event => setBaseURL(event.target.value)}
            />
          </Field>

          <div className="flex justify-end">
            <button
              type="button"
              className="btn btn-primary"
              disabled={!source.trim() || analyzeMutation.isPending}
              onClick={() => analyzeMutation.mutate({ source: source.trim(), base_url: baseURL.trim() })}
            >
              {analyzeMutation.isPending ? '解析中…' : '解析文档'}
            </button>
          </div>
        </div>
      ) : null}

      {phase === 'endpoints' && analysis ? (
        <div className="flex flex-col gap-4 px-5 py-4">
          <div className="rounded-lg border border-border bg-muted px-4 py-3 text-xs text-subtle">
            {analysis.title}
            {analysis.version ? ` · ${analysis.version}` : ''} · 共 {operations.length} 个接口，已选 {order.length} 个
            列表顺序即执行顺序；接口之间不自动提取变量，需要传值请用变量表
          </div>

          <Field label="目标地址" hint="生成的配置会以该地址作为 Host">
            <input
              className="input mono"
              value={baseURL}
              onChange={event => setBaseURL(event.target.value)}
            />
          </Field>

          <div className="flex flex-wrap items-center gap-2">
            <button
              type="button"
              className="btn btn-xs"
              onClick={() => setOrder(operations.map(item => item.index))}
            >
              全选
            </button>
            <button type="button" className="btn btn-xs" onClick={() => setOrder([])}>
              清空
            </button>
            <span className="hint">选中后可用 ↑↓ 调整步骤顺序</span>
          </div>

          <ol className="flex flex-col gap-2">
            {order.map((index, position) => {
              const operation = operations.find(item => item.index === index)
              if (!operation) return null
              return (
                <EndpointRow
                  key={index}
                  operation={operation}
                  position={position}
                  total={order.length}
                  checked
                  onToggle={() => toggle(index)}
                  onMove={delta => move(position, delta)}
                />
              )
            })}
          </ol>

          {operations.some(item => !selected.has(item.index)) ? (
            <>
              <p className="text-xs text-subtle">未选中（点击加入）</p>
              <ol className="flex flex-col gap-2">
                {operations
                  .filter(item => !selected.has(item.index))
                  .map(operation => (
                    <EndpointRow
                      key={operation.index}
                      operation={operation}
                      position={0}
                      total={0}
                      checked={false}
                      onToggle={() => toggle(operation.index)}
                      onMove={() => undefined}
                    />
                  ))}
              </ol>
            </>
          ) : null}

          {analysis.skipped && analysis.skipped.length > 0 ? (
            <details className="text-xs text-subtle">
              <summary className="cursor-pointer">跳过 {analysis.skipped.length} 项</summary>
              <ul className="mt-1 list-disc pl-5">
                {analysis.skipped.map(item => (
                  <li key={item}>{item}</li>
                ))}
              </ul>
            </details>
          ) : null}

          <div className="flex flex-wrap items-center justify-between gap-2">
            <span className="hint">只导入 fetch / HTTP 接口；$ref 与安全定义需要人工补鉴权头</span>
            <div className="flex gap-2">
              <button type="button" className="btn btn-sm" onClick={resetAll}>
                重新选择文档
              </button>
              <button
                type="button"
                className="btn btn-sm btn-primary"
                disabled={order.length === 0}
                onClick={() => setPhase('variables')}
              >
                下一步：确认变量
              </button>
            </div>
          </div>
        </div>
      ) : null}

      {phase === 'variables' && analysis ? (
        <div className="flex flex-col gap-4 px-5 py-4">
          <div className="rounded-lg border border-border bg-muted px-4 py-3 text-xs text-subtle">
            路径参数与查询参数都已识别并写成 {"{{.变量名}}"}，下面的值会写进配置的 variables；
            查询参数留空表示不传该参数
          </div>

          {Object.keys(variables).length === 0 ? (
            <p className="hint">这份文档没有路径参数或必填查询参数，无需配置变量</p>
          ) : (
            <div className="flex flex-col gap-2">
              {Object.entries(variables).map(([name, value]) => (
                <div className="key-value-item" key={name}>
                  <input className="input mono" value={name} readOnly />
                  <input
                    className="input mono"
                    value={value}
                    placeholder="变量值"
                    onChange={event =>
                      setVariables(prev => ({ ...prev, [name]: event.target.value }))
                    }
                  />
                </div>
              ))}
            </div>
          )}

          <div className="flex flex-wrap items-center justify-between gap-2">
            <span className="hint">
              已选 {order.length} 个接口 · 目标 {baseURL || analysis.base_url}
            </span>
            <div className="flex gap-2">
              <button type="button" className="btn btn-sm" onClick={() => setPhase('endpoints')}>
                返回接口列表
              </button>
              <button
                type="button"
                className="btn btn-sm btn-primary"
                disabled={buildMutation.isPending}
                onClick={() => buildMutation.mutate()}
              >
                {buildMutation.isPending ? '生成中…' : '生成配置'}
              </button>
            </div>
          </div>
        </div>
      ) : null}

      {phase === 'preview' ? (
        <div className="flex flex-col gap-4 px-5 py-4">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <span className="text-sm font-semibold">生成的配置</span>
            <div className="flex gap-2">
              <button
                type="button"
                className="btn btn-sm"
                onClick={() => void copyText(yamlText, '已复制 YAML')}
              >
                复制 YAML
              </button>
              <button type="button" className="btn btn-sm" onClick={() => setPhase('variables')}>
                返回调整
              </button>
              <button
                type="button"
                className="btn btn-sm btn-primary"
                onClick={() => navigate('/plans/new', { state: { configText: yamlText } })}
              >
                去创建任务
              </button>
            </div>
          </div>
          <pre
            className="mono max-h-[520px] overflow-auto rounded-lg border border-border bg-muted px-4 py-3 text-xs"
            style={{ whiteSpace: 'pre' }}
          >
            {yamlText}
          </pre>
        </div>
      ) : null}
    </Panel>
  )
}

/** 接口行：选中状态、顺序、参数与请求体标记 */
function EndpointRow({
  operation,
  position,
  total,
  checked,
  onToggle,
  onMove,
}: {
  operation: SwaggerOperationInfo
  position: number
  total: number
  checked: boolean
  onToggle: () => void
  onMove: (delta: number) => void
}) {
  const params = operation.parameters ?? []
  return (
    <li className="flex flex-wrap items-center gap-3 rounded-lg border border-border px-3 py-2.5">
      <input type="checkbox" checked={checked} onChange={onToggle} />
      {checked ? (
        <span className="text-xs font-semibold" style={{ color: 'var(--primary)' }}>
          {position + 1}
        </span>
      ) : null}
      <MethodTag method={operation.method} />
      <span className="mono min-w-0 flex-1 truncate text-sm" title={operation.path}>
        {operation.path}
      </span>
      <span className="text-xs text-subtle">
        {operation.name}
        {params.length > 0 ? ` · ${params.length} 参数` : ''}
        {operation.has_body ? ' · 有请求体' : ''}
      </span>
      {checked ? (
        <div className="flex gap-1">
          <button type="button" className="btn btn-xs" disabled={position === 0} onClick={() => onMove(-1)}>
            上移
          </button>
          <button
            type="button"
            className="btn btn-xs"
            disabled={position === total - 1}
            onClick={() => onMove(1)}
          >
            下移
          </button>
        </div>
      ) : null}
    </li>
  )
}
