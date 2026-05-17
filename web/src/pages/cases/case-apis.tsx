/**
 * 用例的流程积木页签
 *
 * 用例在这里不再是一张接口表格，而是按依赖顺序排列的积木链：请求节点可直接调试/压测，
 * 控制块、断言、提取器等节点同样可见；右上角可一键进入积木画布继续编排。
 */
import { useState } from 'react'
import { useNavigate } from 'react-router'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { IconAlertTriangle, IconLayoutGrid, IconPlayerPlay, IconPlugConnected } from '@tabler/icons-react'
import { api, errorText, flowApi } from '@/lib/api'
import { EmptyState, TableSkeleton } from '@/components/ui'
import { DefSyncDialog } from './api-defs'
import { FlowChain } from './scenario/flow-chain'
import { metaOf } from './scenario/node-catalog'

export function CaseApis({
  caseId,
  dirty,
  onRunApi,
  onOpenScenario,
}: {
  caseId: string
  dirty: boolean
  /** 用某个接口起一轮压测：空串表示整份用例 */
  onRunApi: (apiName: string) => void
  /** 切到场景编排画布 */
  onOpenScenario: () => void
}) {
  const navigate = useNavigate()
  const queryClient = useQueryClient()
  const query = useQuery({
    queryKey: ['case-preview', caseId],
    queryFn: () => api.previewCase(caseId),
  })
  const flowQuery = useQuery({
    queryKey: ['case-flow', caseId],
    queryFn: () => flowApi.getFlow(caseId),
  })
  // 正在同步的接口名：非空时打开差异对比弹窗
  const [syncApi, setSyncApi] = useState<{ name: string; refName: string } | null>(null)

  if (query.isPending || flowQuery.isPending) return <TableSkeleton rows={3} />
  if (query.isError) {
    return (
      <EmptyState
        icon="!"
        title="流程与接口清单加载失败"
        hint={errorText(query.error)}
        action={
          <button type="button" className="btn btn-sm" onClick={() => void query.refetch()}>
            重试
          </button>
        }
      />
    )
  }
  if (flowQuery.isError) {
    return (
      <EmptyState
        icon="!"
        title="积木流程加载失败"
        hint={errorText(flowQuery.error)}
        action={
          <button type="button" className="btn btn-sm" onClick={() => void flowQuery.refetch()}>
            重试
          </button>
        }
      />
    )
  }

  const apis = query.data.apis ?? []
  const validation = query.data.validation
  const flow = flowQuery.data
  const nodes = flow?.nodes ?? []
  const requestApis = new Map(apis.map(item => [item.name, item]))
  const requestCount = nodes.filter(node => metaOf(node.type).request).length

  // 调试是整页操作：带接口名跳到独立路由，刷新或分享后仍停在同一接口
  const openDebug = (apiName: string) => {
    navigate(`/cases/${encodeURIComponent(caseId)}/debug${apiName ? `?api=${encodeURIComponent(apiName)}` : ''}`)
  }

  return (
    <div className="flex flex-col gap-3">
      {dirty ? (
        <p className="rounded-[8px] border border-border bg-background px-3 py-2 text-xs text-warning">
          当前有未提交的修改：流程积木来自已提交内容，提交后自动刷新
        </p>
      ) : null}

      {!validation.ok ? (
        <p className="flex items-start gap-1.5 rounded-[8px] border border-border px-3 py-2 text-xs text-danger">
          <IconAlertTriangle size={14} stroke={1.8} className="mt-0.5 shrink-0" />
          配置未通过校验，积木链可能不完整：{validation.error || '请到「编辑」页签检查 YAML'}
        </p>
      ) : null}

      <div className="flex flex-wrap items-center justify-between gap-2">
        <h3 className="flex items-center gap-1.5 text-sm font-semibold">
          <IconPlugConnected size={15} stroke={1.7} className="text-subtle" />
          流程积木（{nodes.length} 个节点 · {requestCount} 个请求 · {flow?.edges?.length ?? 0} 条依赖）
        </h3>
        <div className="flex items-center gap-2">
          <span className="text-[11px] text-subtle">按依赖顺序排列，点请求积木可调试或压测</span>
          <button type="button" className="btn btn-xs btn-primary" onClick={onOpenScenario}>
            <IconLayoutGrid size={13} stroke={1.8} /> 积木画布编排
          </button>
        </div>
      </div>

      {nodes.length === 0 ? (
        <EmptyState
          icon="∅"
          title="还没有积木节点"
          hint="进入积木画布添加请求节点与控制块，或先到「编辑」页签检查配置"
          action={
            <button type="button" className="btn btn-sm btn-primary" onClick={onOpenScenario}>
              打开积木画布
            </button>
          }
        />
      ) : (
        <FlowChain
          flow={flow}
          actions={node => {
            const meta = metaOf(node.type)
            if (!meta.request) {
              return <span className="badge badge-muted">{meta.group}</span>
            }
            const name = node.name ?? ''
            const apiInfo = requestApis.get(name)
            const syncable = apiInfo?.ref && apiInfo.ref_stale && !apiInfo.ref_deleted
            return (
              <>
                {apiInfo?.ref ? (
                  apiInfo.ref_deleted ? (
                    <span className="badge badge-bad">定义已删除</span>
                  ) : apiInfo.ref_stale ? (
                    <span className="badge badge-warn">
                      <span className="dot" /> {apiInfo.ref_name} 有更新
                    </span>
                  ) : (
                    <span className="badge badge-muted">{apiInfo.ref_name}</span>
                  )
                ) : null}
                {syncable && apiInfo?.ref_name ? (
                  <button
                    type="button"
                    className="btn btn-xs"
                    title="定义已更新：查看差异并同步"
                    onClick={() => setSyncApi({ name, refName: apiInfo.ref_name ?? '' })}
                  >
                    同步
                  </button>
                ) : null}
                <button type="button" className="btn btn-xs" onClick={() => openDebug(name)}>
                  调试
                </button>
                <button
                  type="button"
                  className="btn btn-xs btn-primary"
                  title="只对这个接口发起压测"
                  onClick={() => onRunApi(name)}
                >
                  <IconPlayerPlay size={12} stroke={2} /> 压测
                </button>
              </>
            )
          }}
        />
      )}

      {syncApi ? (
        <DefSyncDialog
          open
          caseId={caseId}
          apiName={syncApi.name}
          defName={syncApi.refName}
          onClose={() => setSyncApi(null)}
          onSynced={() => {
            // 同步会生成新版本：流程与预览一起失效，积木链立即刷新
            void queryClient.invalidateQueries({ queryKey: ['case-flow', caseId] })
            void queryClient.invalidateQueries({ queryKey: ['case-preview', caseId] })
            void queryClient.invalidateQueries({ queryKey: ['cases'] })
          }}
        />
      ) : null}
    </div>
  )
}
