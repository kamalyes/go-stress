import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { useNavigate } from 'react-router'
import { toast } from 'sonner'
import { api, errorText } from '@/lib/api'
import { useConfirm } from '@/components/confirm'
import { EmptyState, Panel, PanelHead } from '@/components/ui'
import { ProxyPanel } from './proxy-panel'
import { RecentPanel } from './recent-panel'

/**
 * 流量录制
 *
 * 浏览器把代理指向 Master 的录制端口，命中的接口会被记下来；
 * HTTPS 由本地 CA 做中间人解密（需一次性安装证书）录完导出成 HAR 后直接进入
 * 导入向导，重排顺序、配置步骤间变量、生成压测配置
 */
export function RecordPage() {
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const confirm = useConfirm()
  const [snapshotting, setSnapshotting] = useState(false)

  const statusQuery = useQuery({
    queryKey: ['record-status'],
    queryFn: api.recordStatus,
    refetchInterval: 2000,
  })
  const status = statusQuery.data

  const toggleMutation = useMutation({
    mutationFn: (enabled: boolean) => (enabled ? api.startRecord() : api.stopRecord()),
    onSuccess: data => {
      toast.success(data.enabled ? '录制已开启，去操作被测系统吧' : '录制已停止，已录内容保留')
      queryClient.setQueryData(['record-status'], data)
    },
    onError: error => toast.error(`操作失败：${errorText(error)}`),
  })

  const clearMutation = useMutation({
    mutationFn: api.clearRecord,
    onSuccess: data => {
      toast.success('已清空录制内容')
      queryClient.setQueryData(['record-status'], data)
    },
    onError: error => toast.error(`清空失败：${errorText(error)}`),
  })

  const exportConfig = async () => {
    setSnapshotting(true)
    try {
      const har = await api.recordSnapshot()
      navigate('/har', { state: { harText: har } })
    } catch (error) {
      toast.error(`导出录制失败：${errorText(error)}`)
    } finally {
      setSnapshotting(false)
    }
  }

  if (!status) {
    return (
      <Panel>
        <PanelHead title="流量录制" subtitle="正在连接 Master…" />
        <div className="px-5 py-8 text-sm text-subtle">加载中…</div>
      </Panel>
    )
  }

  if (!status.available) {
    return (
      <Panel>
        <PanelHead title="流量录制" subtitle="通过代理录制真实流量，再生成压测配置" />
        <EmptyState
          title="录制代理未启用"
          hint="以 Master 模式启动并指定 -record-port（如 8899）端口被占用或 CA 目录不可写时也会回落成未启用，具体原因见 Master 日志"
        />
      </Panel>
    )
  }

  const recording = status.enabled

  return (
    <>
      <ProxyPanel
        status={status}
        recording={recording}
        toggling={toggleMutation.isPending}
        clearing={clearMutation.isPending}
        snapshotting={snapshotting}
        onToggle={enabled => toggleMutation.mutate(enabled)}
        onClear={() => {
          void confirm({
            title: '清空录制内容',
            message: `将删除已录制的 ${status.entries} 条请求，操作不可撤销`,
            confirmText: '清空',
            danger: true,
          }).then(ok => {
            if (ok) clearMutation.mutate()
          })
        }}
        onExport={() => void exportConfig()}
      />

      <RecentPanel recording={recording} entries={status.recent ?? []} />
    </>
  )
}
