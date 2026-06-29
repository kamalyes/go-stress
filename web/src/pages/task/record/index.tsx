import { useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'
import { api, errorText } from '@/lib/api'
import { useI18n } from '@/lib/i18n'
import { useConfirm } from '@/components/confirm'
import { Drawer } from '@/components/drawer'
import { EmptyState } from '@/components/ui'
import { ProxyPanel } from './proxy-panel'
import { RecentPanel } from './recent-panel'

/**
 * 流量录制（抽屉）
 *
 * 浏览器把代理指向 Master 的录制端口，命中的接口会被记下来；
 * HTTPS 由本地 CA 做中间人解密（需一次性安装证书）录完导出成 HAR 后直接进入
 * 导入向导，重排顺序、配置步骤间变量、生成压测配置
 */
export function RecordDrawer({
  open,
  onClose,
  onExportHAR,
}: {
  open: boolean
  onClose: () => void
  onExportHAR: (har: string) => void
}) {
  const { t } = useI18n()
  if (!open) return null
  return (
    <Drawer
      open
      width={1000}
      title={t('task.record.title')}
      subtitle={t('task.record.subtitle')}
      onClose={onClose}
    >
      <RecordContent onExportHAR={onExportHAR} />
    </Drawer>
  )
}

function RecordContent({ onExportHAR }: { onExportHAR: (har: string) => void }) {
  const { t } = useI18n()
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
      toast.success(data.enabled ? t('task.record.toast.started') : t('task.record.toast.stopped'))
      queryClient.setQueryData(['record-status'], data)
    },
    onError: error => toast.error(t('task.record.toast.toggleFailed', { error: errorText(error) })),
  })

  const clearMutation = useMutation({
    mutationFn: api.clearRecord,
    onSuccess: data => {
      toast.success(t('task.record.toast.cleared'))
      queryClient.setQueryData(['record-status'], data)
    },
    onError: error => toast.error(t('task.record.toast.clearFailed', { error: errorText(error) })),
  })

  const exportConfig = async () => {
    setSnapshotting(true)
    try {
      const har = await api.recordSnapshot()
      onExportHAR(har)
    } catch (error) {
      toast.error(t('task.record.toast.exportFailed', { error: errorText(error) }))
    } finally {
      setSnapshotting(false)
    }
  }

  if (!status) {
    return <div className="px-1 py-8 text-sm text-subtle">{t('task.record.loading')}</div>
  }

  if (!status.available) {
    return (
      <EmptyState
        title={t('task.record.unavailable.title')}
        hint={t('task.record.unavailable.hint')}
      />
    )
  }

  const recording = status.enabled

  return (
    <div className="flex flex-col gap-4">
      <ProxyPanel
        status={status}
        recording={recording}
        toggling={toggleMutation.isPending}
        clearing={clearMutation.isPending}
        snapshotting={snapshotting}
        onToggle={enabled => toggleMutation.mutate(enabled)}
        onClear={() => {
          void confirm({
            title: t('task.record.confirm.clear.title'),
            message: t('task.record.confirm.clear.message', { count: status.entries }),
            confirmText: t('task.record.confirm.clear.confirm'),
            danger: true,
          }).then(ok => {
            if (ok) clearMutation.mutate()
          })
        }}
        onExport={() => void exportConfig()}
      />

      <RecentPanel recording={recording} entries={status.recent ?? []} />
    </div>
  )
}
