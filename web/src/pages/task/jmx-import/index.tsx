import { useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { IconFileImport, IconPlayerPlay } from '@tabler/icons-react'
import { useNavigate } from 'react-router'
import { toast } from 'sonner'
import { api, errorText, type JMXImportResult } from '@/lib/api'
import { copyText } from '@/lib/clipboard'
import { useI18n } from '@/lib/i18n'
import { Drawer } from '@/components/drawer'
import { StatusBadge } from '@/components/ui'

/** 转换报告里一条未导入元素的配色：FATAL 会改变负载，WARN 只损失校验语义 */
const SEVERITY_TONE = {
  FATAL: 'bad',
  WARN: 'warn',
  INFO: 'muted',
} as const

/**
 * JMeter 导入（抽屉）
 *
 * 与 HAR 导入同构：把 .jmx 内容交给 Master 转换，转换报告与原配置一起回来
 * 报告是主体——JMeter 的控制器、定时器、断言并不都有等价物，哪条没搬过来
 * 必须逐条说清；存在会改变负载的丢失项时，需要显式确认有损导入
 */
export function JMXImportDrawer({
  open,
  onClose,
}: {
  open: boolean
  onClose: () => void
}) {
  const { t } = useI18n()
  if (!open) return null
  return (
    <Drawer
      open
      width={920}
      title={t('task.jmx.title')}
      subtitle={t('task.jmx.subtitle')}
      onClose={onClose}
    >
      <JMXImportContent onClose={onClose} />
    </Drawer>
  )
}

function JMXImportContent({ onClose }: { onClose: () => void }) {
  const navigate = useNavigate()
  const { t } = useI18n()

  const [jmxText, setJmxText] = useState('')
  const [fileName, setFileName] = useState('')
  const [result, setResult] = useState<JMXImportResult | null>(null)

  const importMutation = useMutation({
    mutationFn: (payload: { jmx: string; allowLossy: boolean }) =>
      api.importJMeter(payload.jmx, payload.allowLossy),
    onSuccess: data => {
      setResult(data)
      if (data.yaml) {
        toast.success(t('task.jmx.toast.converted', { count: data.apis ?? 0 }))
        return
      }
      toast.warning(t('task.jmx.toast.lossyWarn'))
    },
    onError: error => toast.error(t('task.jmx.toast.importFailed', { error: errorText(error) })),
  })

  const createMutation = useMutation({
    mutationFn: (configFile: string) => api.createTask(configFile),
    onSuccess: data => {
      toast.success(t('task.jmx.toast.created', { id: data.task_id ?? '' }))
      onClose()
      navigate('/')
    },
    onError: error => toast.error(t('task.jmx.toast.createFailed', { error: errorText(error) })),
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
      toast.error(t('task.har.toast.readFailed', { error: errorText(error) }))
    }
  }

  const runImport = (allowLossy: boolean) => importMutation.mutate({ jmx: jmxText, allowLossy })

  const mapped = result?.mapped ?? []
  const drops = result?.drops ?? []

  return (
    <div className="flex flex-col gap-4">
      <div className="flex items-center justify-end">
        <button type="button" className="btn btn-sm btn-ghost" onClick={resetAll} disabled={pending}>
          {t('task.jmx.action.reset')}
        </button>
      </div>

      <div className="rounded-lg border border-dashed border-border px-4 py-6 text-center">
        <p className="text-sm font-semibold">{t('task.jmx.source.pickTitle')}</p>
        <p className="hint mt-1">{t('task.jmx.source.pickHint')}</p>
        <label className="btn btn-sm btn-primary mt-3 inline-flex cursor-pointer">
          <IconFileImport size={15} stroke={1.7} />
          {t('task.jmx.source.pickFile')}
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
        {fileName ? <p className="mt-2 text-xs text-subtle">{t('task.har.source.selected', { name: fileName })}</p> : null}
      </div>

      <div className="flex flex-col gap-2">
        <div className="flex flex-wrap items-center justify-between gap-2">
          <span className="text-sm font-semibold">{t('task.jmx.paste.title')}</span>
          <span className="text-xs text-subtle">{t('task.jmx.paste.hint')}</span>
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
          {importMutation.isPending ? t('task.jmx.action.converting') : t('task.jmx.action.convert')}
        </button>
      </div>

      {result ? (
        <div className="border-t border-border pt-4">
          <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
            <h3 className="text-sm font-semibold">{t('task.jmx.report.title')}</h3>
            <div className="flex flex-wrap items-center gap-2 text-xs text-subtle">
              {result.version ? <span>JMeter {result.version}</span> : null}
              <span>{t('task.jmx.report.mappedCount', { count: mapped.length })}</span>
              <span>{t('task.jmx.report.dropCount', { count: drops.length })}</span>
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
            <p className="hint">{t('task.jmx.report.noDrops')}</p>
          )}

          {mapped.length > 0 ? (
            <details className="mt-3">
              <summary className="cursor-pointer text-xs text-muted-fg">
                {t('task.jmx.report.viewMapped', { count: mapped.length })}
              </summary>
              <ul className="mt-2 flex flex-col gap-1 text-xs text-subtle">
                {mapped.map((item, index) => (
                  <li key={index}>· {item}</li>
                ))}
              </ul>
            </details>
          ) : null}

          {result.fatal && !result.yaml ? (
            <div className="mt-4 rounded-lg border border-border bg-muted px-4 py-3">
              <p className="text-sm font-medium">{t('task.jmx.lossy.title')}</p>
              <p className="hint mt-1">{result.message ?? t('task.jmx.lossy.message')}</p>
              <div className="mt-3 flex flex-wrap gap-2">
                <button
                  type="button"
                  className="btn btn-sm btn-primary"
                  disabled={pending}
                  onClick={() => runImport(true)}
                >
                  {t('task.jmx.lossy.allow')}
                </button>
                <button type="button" className="btn btn-sm" onClick={resetAll}>
                  {t('task.jmx.lossy.other')}
                </button>
              </div>
            </div>
          ) : null}

          {result.yaml ? (
            <div className="mt-4 flex flex-col gap-2">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <span className="text-sm font-semibold">{t('task.har.preview.title')}</span>
                <div className="flex flex-wrap gap-2">
                  <button
                    type="button"
                    className="btn btn-sm"
                    onClick={() => void copyText(result.yaml ?? '', t('task.har.preview.copied'))}
                  >
                    {t('task.har.preview.copyYaml')}
                  </button>
                  <button
                    type="button"
                    className="btn btn-sm"
                    onClick={() => {
                      onClose()
                      navigate('/plans/new', { state: { configText: result.yaml } })
                    }}
                  >
                    {t('task.jmx.result.editInNewPlan')}
                  </button>
                  <button
                    type="button"
                    className="btn btn-sm btn-primary"
                    disabled={pending}
                    onClick={() => createMutation.mutate(result.yaml ?? '')}
                  >
                    <IconPlayerPlay size={15} stroke={1.7} />
                    {t('task.jmx.result.createTask')}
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
    </div>
  )
}
