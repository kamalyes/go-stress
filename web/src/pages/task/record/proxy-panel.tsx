import { IconCertificate, IconPlayerPlay, IconPlugConnected } from '@tabler/icons-react'
import { toast } from 'sonner'
import { Panel, PanelHead } from '@/components/ui'
import { api, errorText, type RecordStatus } from '@/lib/api'
import { copyText } from '@/lib/clipboard'
import { useI18n } from '@/lib/i18n'
import { FlowArrow, FlowNode, FlowPreview } from './flow-steps'

/**
 * 录制代理面板
 *
 * 代理地址、根证书与录制进度合并在同一条「录制链路」里：每段链路既是说明，
 * 也承载自己的动作（复制地址、下载证书），避免同一组信息在两处重复出现
 */
export function ProxyPanel({
  status,
  recording,
  toggling,
  clearing,
  snapshotting,
  onToggle,
  onClear,
  onExport,
}: {
  status: RecordStatus
  recording: boolean
  toggling: boolean
  clearing: boolean
  snapshotting: boolean
  onToggle: (enabled: boolean) => void
  onClear: () => void
  onExport: () => void
}) {
  const { t } = useI18n()
  const downloadCA = async () => {
    try {
      const { pem, filename } = await api.recordCA()
      const url = URL.createObjectURL(new Blob([pem], { type: 'application/x-x509-ca-cert' }))
      const link = document.createElement('a')
      link.href = url
      link.download = filename || 'go-stress-record-ca.pem'
      link.click()
      URL.revokeObjectURL(url)
    } catch (error) {
      toast.error(t('task.record.toast.downloadCaFailed', { error: errorText(error) }))
    }
  }

  return (
    <Panel>
      <PanelHead
        title={t('task.record.proxy.title')}
        subtitle={t('task.record.proxy.subtitle')}
        actions={
          recording ? (
            <button
              type="button"
              className="btn btn-sm"
              disabled={toggling}
              onClick={() => onToggle(false)}
            >
              {t('task.record.action.stop')}
            </button>
          ) : (
            <button
              type="button"
              className="btn btn-sm btn-primary"
              disabled={toggling}
              onClick={() => onToggle(true)}
            >
              {t('task.record.action.start')}
            </button>
          )
        }
      />

      <div className="px-5 py-4">
        <FlowPreview
          title={t('task.record.flow.title')}
          live={recording}
          liveText={recording ? t('task.record.flow.live') : t('task.record.flow.idle')}
        >
          <FlowNode
            icon={IconPlugConnected}
            label={t('task.record.proxy.proxyLabel')}
            value={status.addr}
            hint={t('task.record.proxy.proxyHint')}
            action={
              <button
                type="button"
                className="btn btn-xs"
                onClick={() => void copyText(status.addr, t('task.record.proxy.copied'))}
              >
                {t('task.record.action.copy')}
              </button>
            }
          />
          <FlowArrow />
          <FlowNode
            icon={IconCertificate}
            label={t('task.record.proxy.caLabel')}
            value="root.ca"
            hint={t('task.record.proxy.caHint')}
            action={
              <button type="button" className="btn btn-xs" onClick={() => void downloadCA()}>
                {t('task.record.proxy.caDownload')}
              </button>
            }
          />
          <FlowArrow />
          <FlowNode
            icon={IconPlayerPlay}
            label={t('task.record.proxy.recordLabel')}
            value={t('task.record.proxy.recordCount', { count: status.entries })}
            hint={
              recording ? t('task.record.proxy.recordingHint') : t('task.record.proxy.idleHint')
            }
          />
        </FlowPreview>
      </div>

      <div className="flex flex-wrap items-center justify-between gap-2 border-t border-border bg-muted px-5 py-3">
        <span className="hint">
          {t('task.record.proxy.listen', {
            target: status.addr.startsWith('0.0.0.0')
              ? t('task.record.proxy.listenAll')
              : t('task.record.proxy.listenLoopback'),
          })}
        </span>
        <div className="flex gap-2">
          <button
            type="button"
            className="btn btn-sm"
            disabled={clearing || status.entries === 0}
            onClick={onClear}
          >
            {t('task.record.action.clear')}
          </button>
          <button
            type="button"
            className="btn btn-sm btn-primary"
            disabled={status.entries === 0 || snapshotting}
            onClick={onExport}
          >
            {snapshotting ? t('task.record.action.exporting') : t('task.record.action.export')}
          </button>
        </div>
      </div>
    </Panel>
  )
}
