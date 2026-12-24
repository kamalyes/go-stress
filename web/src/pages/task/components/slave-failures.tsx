/**
 * 失败按节点拆分：从实时载荷的 by_slave 找出「哪个 Worker 失败了、失败在哪、为什么」
 *
 * 支持三种口径：整任务、某个步骤（API）、某类错误；每行可直达节点详情与该节点的失败明细
 *
 * [EN] Per-slave failure breakdown built from RealtimePayload.by_slave, with links to node detail
 * [EN] and to the node's failed-request list.
 */
import { Link } from 'react-router'
import { IconAlertTriangle, IconExternalLink } from '@tabler/icons-react'
import type { RealtimePayload, Slave } from '@/lib/api'
import { formatNumber } from '@/lib/format'
import { translate } from '@/lib/i18n'

export type FailureFilter = {
  /** 只看某个步骤：按 API 名或 URL 匹配 | EN restrict to one step, matched by name or url */
  apiName?: string
  apiUrl?: string
  /** 只看某类错误 | EN restrict to one error message */
  error?: string
}

export type SlaveFailure = {
  slaveId: string
  failed: number
  requests: number
  errors: Array<[string, number]>
}

function num(value: string | number | undefined | null): number {
  const parsed = Number(value ?? 0)
  return Number.isFinite(parsed) ? parsed : 0
}

function sortedErrors(raw: Record<string, string | number> | undefined): Array<[string, number]> {
  return Object.entries(raw ?? {})
    .map(([message, count]) => [message, num(count)] as [string, number])
    .filter(([, count]) => count > 0)
    .sort((left, right) => right[1] - left[1])
}

/** 按口径统计每个节点的失败，只返回有失败的节点，失败多的在前 */
export function slaveFailures(realtime: RealtimePayload | null | undefined, filter: FailureFilter = {}): SlaveFailure[] {
  const result: SlaveFailure[] = []
  for (const [slaveId, stats] of Object.entries(realtime?.by_slave ?? {})) {
    if (!stats) continue
    let failed = num(stats.failed_requests)
    let requests = num(stats.total_requests)
    let errors = sortedErrors(stats.error_types)

    if (filter.apiName || filter.apiUrl) {
      const api = (stats.api_stats ?? []).find(
        item => item && ((filter.apiName && item.name === filter.apiName) || (filter.apiUrl && item.url === filter.apiUrl)),
      )
      if (!api) continue
      failed = num(api.failed)
      requests = num(api.requests)
      errors = sortedErrors(api.errors)
    }

    if (filter.error) {
      const hit = errors.find(([message]) => message === filter.error)
      failed = hit ? hit[1] : 0
      errors = hit ? [hit] : []
    }

    if (failed > 0) result.push({ slaveId, failed, requests, errors })
  }
  return result.sort((left, right) => right.failed - left.failed)
}

/** 节点实时报告链接，tab=failed 直接落在失败明细 */
export function slaveReportUrl(slaveId: string, taskId: string, slave?: Slave, failedOnly = false): string {
  const params = new URLSearchParams({ slave_id: slaveId })
  if (taskId) params.set('task_id', taskId)
  if (slave?.ip && slave.realtime_port) params.set('realtime_url', `http://${slave.ip}:${slave.realtime_port}`)
  if (failedOnly) params.set('tab', 'failed')
  return `/realtime?${params.toString()}`
}

export function SlaveFailureList({
  failures,
  taskId,
  slaves = [],
  empty = translate('task.failures.empty'),
  compact = false,
}: {
  failures: SlaveFailure[]
  taskId: string
  slaves?: Slave[]
  empty?: string
  compact?: boolean
}) {
  if (failures.length === 0) return <span className="text-xs text-subtle">{empty}</span>

  return (
    <ul className="flex flex-col gap-1.5">
      {failures.map(item => {
        const slave = slaves.find(entry => entry.id === item.slaveId)
        return (
          <li
            key={item.slaveId}
            className="flex flex-col gap-1 rounded-control border border-danger/30 bg-danger/5 px-2.5 py-2"
          >
            <div className="flex flex-wrap items-center gap-x-3 gap-y-1">
              <Link className="mono text-xs font-medium text-foreground" to={`/slaves/${item.slaveId}`} title={translate('task.failures.slaveDetail')}>
                {item.slaveId}
              </Link>
              <span className="mono text-[11px] text-danger">{translate('task.failures.failed', { count: formatNumber(item.failed) })}</span>
              <span className="mono text-[11px] text-subtle">{translate('task.failures.requests', { count: formatNumber(item.requests) })}</span>
              <a
                className="ml-auto inline-flex items-center gap-1 text-xs"
                href={slaveReportUrl(item.slaveId, taskId, slave, true)}
                target="_blank"
                rel="noopener"
              >
                {translate('task.detail.assigned.failureDetail')} <IconExternalLink size={12} stroke={1.8} />
              </a>
            </div>
            {item.errors.length > 0 ? (
              <ul className="flex flex-col gap-0.5">
                {item.errors.slice(0, compact ? 2 : 5).map(([message, count]) => (
                  <li key={message} className="flex items-center gap-1.5 text-[11px]">
                    <IconAlertTriangle size={12} stroke={1.8} className="shrink-0 text-danger" />
                    <span className="mono min-w-0 flex-1 truncate" title={message}>
                      {message}
                    </span>
                    <span className="mono text-subtle">× {formatNumber(count)}</span>
                  </li>
                ))}
              </ul>
            ) : null}
          </li>
        )
      })}
    </ul>
  )
}
