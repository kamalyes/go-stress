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
import { useI18n } from '@/lib/i18n'

function SummaryItem({ label, value }: { label: string; value: string | number }) {
  return (
    <div className="flex flex-col gap-0.5 rounded-[8px] border border-border bg-background px-3 py-2">
      <span className="text-[11px] text-subtle">{label}</span>
      <span className="truncate text-sm font-medium">{value}</span>
    </div>
  )
}

export function CasePreview({ caseId, dirty }: { caseId: string; dirty: boolean }) {
  const { t } = useI18n()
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
        title={t('cases.previewPanel.fetchFailed')}
        hint={errorText(query.error)}
        action={
          <button type="button" className="btn btn-sm" onClick={() => void query.refetch()}>
            {t('cases.common.retry')}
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
          {t('cases.previewPanel.dirtyHint')}
        </p>
      ) : null}

      <div className="grid grid-cols-2 gap-2 md:grid-cols-4">
        <SummaryItem label={t('cases.previewPanel.protocol')} value={validation.protocol || '—'} />
        <SummaryItem label={t('cases.previewPanel.concurrency')} value={validation.concurrency ?? '—'} />
        <SummaryItem
          label={t('cases.previewPanel.durationOrRequests')}
          value={
            validation.duration_seconds
              ? `${validation.duration_seconds}s`
              : validation.requests
                ? t('cases.previewPanel.requestsPerConcurrency', { count: validation.requests })
                : '—'
          }
        />
        <SummaryItem label={t('cases.previewPanel.version')} value={`v${preview.revision_count || 0}`} />
      </div>

      <div className="flex flex-wrap items-center gap-2 text-sm">
        <IconFileDescription size={15} stroke={1.7} className="text-subtle" />
        <span className="text-subtle">{t('cases.previewPanel.target')}</span>
        <code className="break-all text-xs">{validation.target || '—'}</code>
      </div>

      {!validation.ok ? (
        <div
          className="rounded-[8px] border border-border p-3"
          style={{ background: 'var(--danger-soft)' }}
        >
          <p className="flex items-center gap-1.5 text-sm text-danger">
            <IconAlertTriangle size={15} stroke={1.8} /> {t('cases.previewPanel.invalid')}
          </p>
          <pre className="mt-1 whitespace-pre-wrap break-all text-xs text-danger">{validation.error}</pre>
        </div>
      ) : null}

      {validation.missing_env?.length ? (
        <p className="flex items-start gap-1.5 text-xs text-warning">
          <IconAlertTriangle size={14} stroke={1.8} className="mt-0.5 shrink-0" />
          {t('cases.previewPanel.missingEnv', { names: validation.missing_env.join(t('cases.common.listSeparator')) })}
        </p>
      ) : null}

      {validation.provided_env?.length ? (
        <p className="text-xs text-success">{t('cases.previewPanel.providedEnv', { names: validation.provided_env.join(t('cases.common.listSeparator')) })}</p>
      ) : null}

      <div className="flex flex-wrap items-center gap-2 rounded-[8px] border border-border bg-background px-3 py-2 text-xs">
        <IconHistory size={14} stroke={1.7} className="text-subtle" />
        <span className="text-subtle">{t('cases.previewPanel.lastRun')}</span>
        {preview.last_run_at ? (
          <>
            <span>{formatDateTime(preview.last_run_at)}</span>
            {preview.report_url ? (
              <a className="text-primary underline-offset-2 hover:underline" href={preview.report_url} target="_blank" rel="noreferrer">
                {t('cases.previewPanel.viewReport')}
              </a>
            ) : (
              <span className="text-subtle">{t('cases.previewPanel.reportPending')}</span>
            )}
          </>
        ) : (
          <span className="text-subtle">{t('cases.previewPanel.neverRun')}</span>
        )}
      </div>

      <div>
        <h3 className="mb-2 text-sm font-semibold">{t('cases.previewPanel.apiOrder', { count: preview.apis?.length ?? 0 })}</h3>
        {preview.apis?.length ? (
          <div className="overflow-x-auto">
            <table className="gs-table">
              <thead>
                <tr>
                  <th>#</th>
                  <th>{t('cases.previewPanel.col.name')}</th>
                  <th>{t('cases.previewPanel.col.method')}</th>
                  <th>{t('cases.previewPanel.col.url')}</th>
                  <th>{t('cases.previewPanel.col.depends')}</th>
                  <th className="cell-num">{t('cases.previewPanel.col.weight')}</th>
                  <th className="cell-num">{t('cases.previewPanel.col.repeat')}</th>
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
          <p className="text-xs text-subtle">{t('cases.previewPanel.noApis')}</p>
        )}
      </div>

      <div>
        <h3 className="mb-2 text-sm font-semibold">{t('cases.previewPanel.references', { count: references.length })}</h3>
        {referencesQuery.isPending ? (
          <p className="text-xs text-subtle">{t('cases.previewPanel.loadingReferences')}</p>
        ) : references.length === 0 ? (
          <p className="text-xs text-subtle">{t('cases.previewPanel.noReferences')}</p>
        ) : (
          <div className="overflow-x-auto">
            <table className="gs-table">
              <thead>
                <tr>
                  <th>{t('cases.previewPanel.col.plan')}</th>
                  <th>{t('cases.previewPanel.col.stage')}</th>
                  <th>{t('cases.previewPanel.col.enabled')}</th>
                </tr>
              </thead>
              <tbody>
                {references.map(item => (
                  <tr key={`${item.plan_id}-${item.stage_index}`}>
                    <td className="max-w-[280px] truncate" title={item.plan_name}>
                      {item.plan_name}
                    </td>
                    <td>
                      {item.stage_name
                        ? t('cases.previewPanel.stageWithName', { index: item.stage_index, name: item.stage_name })
                        : t('cases.previewPanel.stageIndex', { index: item.stage_index })}
                    </td>
                    <td>
                      <span className={item.enabled ? 'badge badge-good' : 'badge badge-muted'}>
                        {item.enabled ? t('cases.previewPanel.enabled') : t('cases.previewPanel.disabled')}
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
          <h3 className="mb-1.5 text-sm font-semibold">{t('cases.previewPanel.script')}</h3>
          {preview.has_script ? (
            <p className="text-xs text-muted-fg">
              {t('cases.previewPanel.scriptEnabled', { engine: preview.script_engine || 'lua' })}
            </p>
          ) : (
            <p className="text-xs text-subtle">{t('cases.previewPanel.scriptNone')}</p>
          )}
        </div>

        <div>
          <h3 className="mb-1.5 text-sm font-semibold">{t('cases.previewPanel.variables', { count: preview.variables?.length ?? 0 })}</h3>
          {preview.variables?.length ? (
            <div className="flex flex-wrap gap-1">
              {preview.variables.map(name => (
                <span key={name} className="badge badge-muted">
                  {name}
                </span>
              ))}
            </div>
          ) : (
            <p className="text-xs text-subtle">{t('cases.previewPanel.noVariables')}</p>
          )}
        </div>

        <div>
          <h3 className="mb-1.5 text-sm font-semibold">{t('cases.previewPanel.connections', { count: preview.connections?.length ?? 0 })}</h3>
          {preview.connections?.length ? (
            <div className="flex flex-wrap gap-1">
              {preview.connections.map(name => (
                <span key={name} className="badge badge-info">
                  {name}
                </span>
              ))}
            </div>
          ) : (
            <p className="text-xs text-subtle">{t('cases.previewPanel.noConnections')}</p>
          )}
        </div>

        <div>
          <h3 className="mb-1.5 text-sm font-semibold">{t('cases.previewPanel.thresholds')}</h3>
          {preview.thresholds && Object.keys(preview.thresholds).length > 0 ? (
            <ul className="flex flex-col gap-1 text-xs text-muted-fg">
              {Object.entries(preview.thresholds).map(([metric, rules]) => (
                <li key={metric}>
                  <code>{metric}</code>{t('cases.common.kvSeparator')}{rules.join(t('cases.common.listSeparator'))}
                </li>
              ))}
            </ul>
          ) : (
            <p className="text-xs text-subtle">{t('cases.previewPanel.noThresholds')}</p>
          )}
        </div>
      </div>
    </div>
  )
}
