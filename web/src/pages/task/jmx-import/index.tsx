import { useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { IconFileImport, IconPlayerPlay } from '@tabler/icons-react'
import { useNavigate } from 'react-router'
import { toast } from 'sonner'
import { api, errorText, type JMXImportResult } from '@/lib/api'
import { copyText } from '@/lib/clipboard'
import { Panel, PanelHead, StatusBadge } from '@/components/ui'

/** 转换报告里一条未导入元素的配色：FATAL 会改变负载，WARN 只损失校验语义 */
const SEVERITY_TONE = {
  FATAL: 'bad',
  WARN: 'warn',
  INFO: 'muted',
} as const

/**
 * JMeter 导入
 *
 * 与 HAR 导入同构：把 .jmx 内容交给 Master 转换，转换报告与原配置一起回来
 * 报告是主体——JMeter 的控制器、定时器、断言并不都有等价物，哪条没搬过来
 * 必须逐条说清；存在会改变负载的丢失项时，需要显式确认有损导入
 */
export function JMXImportPage() {
  const navigate = useNavigate()

  const [jmxText, setJmxText] = useState('')
  const [fileName, setFileName] = useState('')
  const [result, setResult] = useState<JMXImportResult | null>(null)

  const importMutation = useMutation({
    mutationFn: (payload: { jmx: string; allowLossy: boolean }) =>
      api.importJMeter(payload.jmx, payload.allowLossy),
    onSuccess: data => {
      setResult(data)
      if (data.yaml) {
        toast.success(`已转换 ${data.apis ?? 0} 个 HTTP 取样器`)
        return
      }
      toast.warning('脚本中有会改变负载的元素，确认报告后可允许有损导入')
    },
    onError: error => toast.error(`导入 JMeter 脚本失败：${errorText(error)}`),
  })

  const createMutation = useMutation({
    mutationFn: (configFile: string) => api.createTask(configFile),
    onSuccess: data => {
      toast.success(`任务已创建：${data.task_id}`)
      navigate('/')
    },
    onError: error => toast.error(`创建任务失败：${errorText(error)}`),
  })

  const pending = importMutation.isPending || createMutation.isPending

  const resetAll = () => {
    setJmxText('')
    setFileName('')
    setResult(null)
  }

  const handleFile = async (file: File | undefined) => {
    if (!file) return
    try {
      const text = await file.text()
      setJmxText(text)
      setFileName(file.name)
      setResult(null)
    } catch (error) {
      toast.error(`读取文件失败：${errorText(error)}`)
    }
  }

  const runImport = (allowLossy: boolean) => importMutation.mutate({ jmx: jmxText, allowLossy })

  const mapped = result?.mapped ?? []
  const drops = result?.drops ?? []

  return (
    <Panel>
      <PanelHead
        title="从 JMeter 导入"
        subtitle="上传 .jmx 转成 go-stress 配置；没搬过来的元素会逐条列在转换报告里"
        actions={
          <button type="button" className="btn btn-sm btn-ghost" onClick={resetAll} disabled={pending}>
            重置
          </button>
        }
      />

      <div className="flex flex-col gap-4 px-5 py-4">
        <div className="rounded-lg border border-dashed border-border px-4 py-6 text-center">
          <p className="text-sm font-semibold">选择 JMeter 导出的 .jmx 脚本</p>
          <p className="hint mt-1">JMeter 菜单 File → Save Test Plan as，或直接使用现有的 .jmx 文件</p>
          <label className="btn btn-sm btn-primary mt-3 inline-flex cursor-pointer">
            <IconFileImport size={15} stroke={1.7} />
            选择 .jmx 文件
            <input
              type="file"
              accept=".jmx,application/xml,text/xml"
              className="hidden"
              onChange={event => {
                void handleFile(event.target.files?.[0])
                event.target.value = ''
              }}
            />
          </label>
          {fileName ? <p className="mt-2 text-xs text-subtle">已选择：{fileName}</p> : null}
        </div>

        <div className="flex flex-col gap-2">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <span className="text-sm font-semibold">或者直接粘贴 .jmx 内容</span>
            <span className="text-xs text-subtle">
              线程组、HTTP 请求、断言、CSV 数据文件会尽量原样映射
            </span>
          </div>
          <textarea
            className="textarea mono"
            rows={12}
            spellCheck={false}
            placeholder='<?xml version="1.0" encoding="UTF-8"?><jmeterTestPlan version="1.2">…</jmeterTestPlan>'
            value={jmxText}
            onChange={event => {
              setJmxText(event.target.value)
              setResult(null)
            }}
          />
        </div>

        <div className="flex justify-end">
          <button
            type="button"
            className="btn btn-primary"
            disabled={!jmxText.trim() || pending}
            onClick={() => runImport(false)}
          >
            {importMutation.isPending ? '转换中…' : '转换并查看报告'}
          </button>
        </div>
      </div>

      {result ? (
        <div className="border-t border-border px-5 py-4">
          <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
            <h3 className="text-sm font-semibold">转换报告</h3>
            <div className="flex flex-wrap items-center gap-2 text-xs text-subtle">
              {result.version ? <span>JMeter {result.version}</span> : null}
              <span>已映射 {mapped.length} 项</span>
              <span>未导入 {drops.length} 项</span>
            </div>
          </div>

          {drops.length > 0 ? (
            <div className="flex flex-col gap-2">
              {drops.map((drop, index) => (
                <div className="rule-item" key={`${drop.element}-${index}`}>
                  <div className="flex flex-wrap items-center gap-2">
                    <StatusBadge tone={SEVERITY_TONE[drop.severity] ?? 'muted'}>
                      {drop.severity}
                    </StatusBadge>
                    <span className="text-sm font-medium">{drop.element}</span>
                    {drop.name ? <span className="text-xs text-subtle">{drop.name}</span> : null}
                  </div>
                  <p className="hint mt-1.5">{drop.reason}</p>
                </div>
              ))}
            </div>
          ) : (
            <p className="hint">脚本里的元素都已映射，没有丢失项</p>
          )}

          {mapped.length > 0 ? (
            <details className="mt-3">
              <summary className="cursor-pointer text-xs text-muted-fg">查看已映射的 {mapped.length} 项</summary>
              <ul className="mt-2 flex flex-col gap-1 text-xs text-subtle">
                {mapped.map((item, index) => (
                  <li key={index}>· {item}</li>
                ))}
              </ul>
            </details>
          ) : null}

          {result.fatal && !result.yaml ? (
            <div className="mt-4 rounded-lg border border-border bg-muted px-4 py-3">
              <p className="text-sm font-medium">需要确认有损导入</p>
              <p className="hint mt-1">
                {result.message ??
                  '脚本中有会改变施加负载的元素，按原样导入得到的压力模型与 JMeter 不一致'}
              </p>
              <div className="mt-3 flex flex-wrap gap-2">
                <button
                  type="button"
                  className="btn btn-sm btn-primary"
                  disabled={pending}
                  onClick={() => runImport(true)}
                >
                  允许有损导入并继续
                </button>
                <button type="button" className="btn btn-sm" onClick={resetAll}>
                  换个脚本
                </button>
              </div>
            </div>
          ) : null}

          {result.yaml ? (
            <div className="mt-4 flex flex-col gap-2">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <span className="text-sm font-semibold">生成的配置</span>
                <div className="flex flex-wrap gap-2">
                  <button
                    type="button"
                    className="btn btn-sm"
                    onClick={() => void copyText(result.yaml ?? '', '已复制 YAML')}
                  >
                    复制 YAML
                  </button>
                  <button
                    type="button"
                    className="btn btn-sm"
                    onClick={() => navigate('/plans/new', { state: { configText: result.yaml } })}
                  >
                    去新建压测编辑
                  </button>
                  <button
                    type="button"
                    className="btn btn-sm btn-primary"
                    disabled={pending}
                    onClick={() => createMutation.mutate(result.yaml ?? '')}
                  >
                    <IconPlayerPlay size={15} stroke={1.7} />
                    创建任务
                  </button>
                </div>
              </div>
              <pre
                className="mono max-h-[520px] overflow-auto rounded-lg border border-border bg-muted px-4 py-3 text-xs"
                style={{ whiteSpace: 'pre' }}
              >
                {result.yaml}
              </pre>
            </div>
          ) : null}
        </div>
      ) : null}
    </Panel>
  )
}
