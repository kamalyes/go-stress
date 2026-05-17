import { IconCertificate, IconPlayerPlay, IconPlugConnected } from '@tabler/icons-react'
import { toast } from 'sonner'
import { Panel, PanelHead } from '@/components/ui'
import { api, errorText, type RecordStatus } from '@/lib/api'
import { copyText } from '@/lib/clipboard'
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
      toast.error(`下载证书失败：${errorText(error)}`)
    }
  }

  return (
    <Panel>
      <PanelHead
        title="录制代理"
        subtitle="浏览器设置代理后访问被测系统，命中的接口会实时出现在下方"
        actions={
          recording ? (
            <button
              type="button"
              className="btn btn-sm"
              disabled={toggling}
              onClick={() => onToggle(false)}
            >
              停止录制
            </button>
          ) : (
            <button
              type="button"
              className="btn btn-sm btn-primary"
              disabled={toggling}
              onClick={() => onToggle(true)}
            >
              开始录制
            </button>
          )
        }
      />

      <div className="px-5 py-4">
        <FlowPreview title="录制链路" live={recording} liveText={recording ? '录制中' : '待开始'}>
          <FlowNode
            icon={IconPlugConnected}
            label="代理"
            value={status.addr}
            hint="系统或浏览器 HTTP/HTTPS 代理指向这里"
            action={
              <button
                type="button"
                className="btn btn-xs"
                onClick={() => void copyText(status.addr, '代理地址已复制')}
              >
                复制
              </button>
            }
          />
          <FlowArrow />
          <FlowNode
            icon={IconCertificate}
            label="证书"
            value="root.ca"
            hint="挂上代理后访问即可直接下载，安装并信任只需一次"
            action={
              <button type="button" className="btn btn-xs" onClick={() => void downloadCA()}>
                下载证书
              </button>
            }
          />
          <FlowArrow />
          <FlowNode
            icon={IconPlayerPlay}
            label="录制"
            value={`${status.entries} 条`}
            hint={
              recording
                ? '正在记录命中接口，图片、脚本、字体等静态资源自动忽略'
                : '完整操作一遍被测流程后停止，再生成压测配置'
            }
          />
        </FlowPreview>
      </div>

      <div className="flex flex-wrap items-center justify-between gap-2 border-t border-border bg-muted px-5 py-3">
        <span className="hint">
          录制代理只监听 {status.addr.startsWith('0.0.0.0') ? '所有网卡（请确认网络隔离）' : '本机回环'}
        </span>
        <div className="flex gap-2">
          <button
            type="button"
            className="btn btn-sm"
            disabled={clearing || status.entries === 0}
            onClick={onClear}
          >
            清空
          </button>
          <button
            type="button"
            className="btn btn-sm btn-primary"
            disabled={status.entries === 0 || snapshotting}
            onClick={onExport}
          >
            {snapshotting ? '导出中…' : '生成压测配置'}
          </button>
        </div>
      </div>
    </Panel>
  )
}
