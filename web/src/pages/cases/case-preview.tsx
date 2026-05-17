/**
 * 用例预览：把配置解析成「将要跑什么」的结构化视图
 *
 * 与预检的分工：预检回答能不能跑，预览回答跑什么（接口顺序、依赖、脚本、门禁）
 */
import { useQuery } from '@tanstack/react-query'
import { IconAlertTriangle, IconFileDescription, IconHistory } from '@tabler/icons-react'
import { api, errorText } from '@/lib/api'
import { formatDateTime } from '@/lib/format'
import { EmptyState, TableSkeleton } from '@/components/ui'

function SummaryItem({ label, value }: { label: string; value: string | number }) {
  return (
    <div className="flex flex-col gap-0.5 rounded-[8px] border border-border bg-background px-3 py-2">
      <span className="text-[11px] text-subtle">{label}</span>
      <span className="truncate text-sm font-medium">{value}</span>
    </div>
  )
}

export function CasePreview({ caseId, dirty }: { caseId: string; dirty: boolean }) {
  const query = useQuery({
    queryKey: ['case-preview', caseId],
    queryFn: () => api.previewCase(caseId),
  })

  // 引用关系独立查询：计划改动频繁，不与预览缓存绑在一起
  const referencesQuery = useQuery({
    queryKey: ['case-references', caseId],
    queryFn: () => api.caseReferences(caseId),
  })
  const references = referencesQuery.data?.references ?? []

  if (query.isPending) return <TableSkeleton rows={3} />
  if (query.isError) {
    return (
      <EmptyState
        icon="!"
        title="预览失败"
        hint={errorText(query.error)}
        action={
          <button type="button" className="btn btn-sm" onClick={() => void query.refetch()}>
            重试
          </button>
        }
      />
    )
  }

  const preview = query.data
  const validation = preview.validation

  return (
    <div className="flex flex-col gap-4">
      {dirty ? (
        <p className="rounded-[8px] border border-border bg-background px-3 py-2 text-xs text-warning">
          当前有未提交的修改：预览展示的是已提交内容，提交后自动刷新
        </p>
      ) : null}

      <div className="grid grid-cols-2 gap-2 md:grid-cols-4">
        <SummaryItem label="协议" value={validation.protocol || '—'} />
        <SummaryItem label="并发" value={validation.concurrency ?? '—'} />
        <SummaryItem
          label="时长 / 请求数"
          value={
            validation.duration_seconds
              ? `${validation.duration_seconds}s`
              : validation.requests
                ? `${validation.requests} 次/并发`
                : '—'
          }
        />
        <SummaryItem label="版本" value={`v${preview.revision_count || 0}`} />
      </div>

      <div className="flex flex-wrap items-center gap-2 text-sm">
        <IconFileDescription size={15} stroke={1.7} className="text-subtle" />
        <span className="text-subtle">目标</span>
        <code className="break-all text-xs">{validation.target || '—'}</code>
      </div>

      {!validation.ok ? (
        <div
          className="rounded-[8px] border border-border p-3"
          style={{ background: 'var(--danger-soft)' }}
        >
          <p className="flex items-center gap-1.5 text-sm text-danger">
            <IconAlertTriangle size={15} stroke={1.8} /> 配置未通过校验
          </p>
          <pre className="mt-1 whitespace-pre-wrap break-all text-xs text-danger">{validation.error}</pre>
        </div>
      ) : null}

      {validation.missing_env?.length ? (
        <p className="flex items-start gap-1.5 text-xs text-warning">
          <IconAlertTriangle size={14} stroke={1.8} className="mt-0.5 shrink-0" />
          缺少凭证：{validation.missing_env.join('、')}，可在「凭证库」页面配置
        </p>
      ) : null}

      {validation.provided_env?.length ? (
        <p className="text-xs text-success">已由凭证库提供：{validation.provided_env.join('、')}</p>
      ) : null}

      <div className="flex flex-wrap items-center gap-2 rounded-[8px] border border-border bg-background px-3 py-2 text-xs">
        <IconHistory size={14} stroke={1.7} className="text-subtle" />
        <span className="text-subtle">最近试跑</span>
        {preview.last_run_at ? (
          <>
            <span>{formatDateTime(preview.last_run_at)}</span>
            {preview.report_url ? (
              <a className="text-primary underline-offset-2 hover:underline" href={preview.report_url} target="_blank" rel="noreferrer">
                查看报告
              </a>
            ) : (
              <span className="text-subtle">报告尚未生成</span>
            )}
          </>
        ) : (
          <span className="text-subtle">还没有跑过</span>
        )}
      </div>

      <div>
        <h3 className="mb-2 text-sm font-semibold">接口顺序（{preview.apis?.length ?? 0}）</h3>
        {preview.apis?.length ? (
          <div className="overflow-x-auto">
            <table className="gs-table">
              <thead>
                <tr>
                  <th>#</th>
                  <th>名称</th>
                  <th>方法</th>
                  <th>地址</th>
                  <th>依赖</th>
                  <th className="cell-num">权重</th>
                  <th className="cell-num">重复</th>
                </tr>
              </thead>
              <tbody>
                {preview.apis.map((item, index) => (
                  <tr key={`${item.name}-${index}`}>
                    <td className="cell-num">{index + 1}</td>
                    <td>{item.name || '—'}</td>
                    <td>
                      <span className="badge badge-muted">{item.method || 'GET'}</span>
                    </td>
                    <td className="max-w-[360px] truncate" title={item.url}>
                      {item.url}
                    </td>
                    <td>{item.depends_on?.length ? item.depends_on.join(', ') : '—'}</td>
                    <td className="cell-num">{item.weight || 1}</td>
                    <td className="cell-num">{item.repeat || 1}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        ) : (
          <p className="text-xs text-subtle">没有 apis 段：单接口配置，直接使用顶层 URL</p>
        )}
      </div>

      <div>
        <h3 className="mb-2 text-sm font-semibold">引用关系（{references.length}）</h3>
        {referencesQuery.isPending ? (
          <p className="text-xs text-subtle">载入引用关系…</p>
        ) : references.length === 0 ? (
          <p className="text-xs text-subtle">暂无计划引用该用例，单独试跑不受影响</p>
        ) : (
          <div className="overflow-x-auto">
            <table className="gs-table">
              <thead>
                <tr>
                  <th>计划</th>
                  <th>阶段</th>
                  <th>启用</th>
                </tr>
              </thead>
              <tbody>
                {references.map(item => (
                  <tr key={`${item.plan_id}-${item.stage_index}`}>
                    <td className="max-w-[280px] truncate" title={item.plan_name}>
                      {item.plan_name}
                    </td>
                    <td>
                      第 {item.stage_index} 阶段{item.stage_name ? ` · ${item.stage_name}` : ''}
                    </td>
                    <td>
                      <span className={item.enabled ? 'badge badge-good' : 'badge badge-muted'}>
                        {item.enabled ? '启用' : '停用'}
                      </span>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </div>

      <div className="grid gap-3 md:grid-cols-2">
        <div>
          <h3 className="mb-1.5 text-sm font-semibold">脚本</h3>
          {preview.has_script ? (
            <p className="text-xs text-muted-fg">
              已启用 · 引擎 {preview.script_engine || 'lua'}（脚本已随配置内联，Slave 无需脚本文件）
            </p>
          ) : (
            <p className="text-xs text-subtle">未配置脚本钩子</p>
          )}
        </div>

        <div>
          <h3 className="mb-1.5 text-sm font-semibold">变量（{preview.variables?.length ?? 0}）</h3>
          {preview.variables?.length ? (
            <div className="flex flex-wrap gap-1">
              {preview.variables.map(name => (
                <span key={name} className="badge badge-muted">
                  {name}
                </span>
              ))}
            </div>
          ) : (
            <p className="text-xs text-subtle">没有静态变量</p>
          )}
        </div>

        <div>
          <h3 className="mb-1.5 text-sm font-semibold">数据源连接（{preview.connections?.length ?? 0}）</h3>
          {preview.connections?.length ? (
            <div className="flex flex-wrap gap-1">
              {preview.connections.map(name => (
                <span key={name} className="badge badge-info">
                  {name}
                </span>
              ))}
            </div>
          ) : (
            <p className="text-xs text-subtle">未引用 connections</p>
          )}
        </div>

        <div>
          <h3 className="mb-1.5 text-sm font-semibold">达标线</h3>
          {preview.thresholds && Object.keys(preview.thresholds).length > 0 ? (
            <ul className="flex flex-col gap-1 text-xs text-muted-fg">
              {Object.entries(preview.thresholds).map(([metric, rules]) => (
                <li key={metric}>
                  <code>{metric}</code>：{rules.join('、')}
                </li>
              ))}
            </ul>
          ) : (
            <p className="text-xs text-subtle">未配置 thresholds</p>
          )}
        </div>
      </div>
    </div>
  )
}
