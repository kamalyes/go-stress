import { useMemo } from 'react'
import type { HARAnalysis } from '@/lib/api'
import { useI18n } from '@/lib/i18n'
import { EmptyState } from '@/components/ui'
import { candidateKey, cloneDraft, draftFromCandidate, sourceText } from './helpers'
import { VariableEditor } from './variable-editor'
import type { VariableDraft } from './types'

/** 第三步：逐个确认要注入的变量，每个注入位置可改引用更早步骤的提取器 */
export function VariablesStep({
  analysis,
  configured,
  primaryKey,
  draft,
  pending,
  onSetPrimary,
  onRemove,
  onDraftChange,
  onSaveDraft,
  onBack,
  onBuild,
}: {
  analysis: HARAnalysis
  configured: VariableDraft[]
  primaryKey: string
  draft: VariableDraft | null
  pending: boolean
  onSetPrimary: (key: string) => void
  onRemove: (key: string) => void
  onDraftChange: (draft: VariableDraft | null) => void
  onSaveDraft: () => void
  onBack: () => void
  onBuild: () => void
}) {
  const { t } = useI18n()
  const configuredByKey = useMemo(() => {
    const map = new Map<string, VariableDraft>()
    for (const item of configured) map.set(item.key, item)
    return map
  }, [configured])

  return (
    <div className="flex flex-col gap-4 px-5 py-4">
      <div className="flex flex-wrap items-center gap-2">
        {analysis.steps.map(step => (
          <span
            key={step.name}
            className="rounded-full border border-border px-2.5 py-1 text-xs"
            title={step.url}
          >
            {step.index}. {step.method} {step.name.replace(/^step\d+_/, '')}
          </span>
        ))}
      </div>

      {configured.length > 0 ? (
        <div className="flex flex-col gap-2">
          <span className="text-sm font-semibold">{t('task.har.vars.configured')}</span>
          {configured.map(item => (
            <div
              key={item.key}
              className="flex flex-wrap items-center gap-2 rounded-lg border border-border px-3 py-2"
            >
              <span className="mono font-semibold">{item.name}</span>
              {primaryKey === item.key ? (
                <span className="badge badge-good">
                  <span className="dot" />
                  {t('task.har.vars.primary')}
                </span>
              ) : null}
              <span className="text-xs text-subtle">
                {t('task.har.vars.from', { step: item.stepIndex, source: sourceText(item) })}
              </span>
              <span className="text-xs text-subtle">
                {t('task.har.vars.injections', {
                  count: item.occurrences.filter(occurrence => occurrence.enabled).length,
                })}
              </span>
              <div className="ml-auto flex gap-1">
                <button
                  type="button"
                  className="btn btn-xs"
                  disabled={primaryKey === item.key}
                  onClick={() => onSetPrimary(item.key)}
                >
                  {t('task.har.vars.setPrimary')}
                </button>
                <button type="button" className="btn btn-xs" onClick={() => onDraftChange(cloneDraft(item))}>
                  {t('task.har.vars.edit')}
                </button>
                <button type="button" className="btn btn-xs" onClick={() => onRemove(item.key)}>
                  {t('task.har.vars.delete')}
                </button>
              </div>
            </div>
          ))}
        </div>
      ) : null}

      {analysis.variables.length === 0 ? (
        <EmptyState title={t('task.har.vars.emptyTitle')} hint={t('task.har.vars.emptyHint')} />
      ) : (
        <div className="overflow-x-auto">
          <table className="gs-table">
            <thead>
              <tr>
                <th>{t('task.har.vars.col.source')}</th>
                <th>{t('task.har.vars.col.suggested')}</th>
                <th>{t('task.har.vars.col.extract')}</th>
                <th>{t('task.har.vars.col.masked')}</th>
                <th>{t('task.har.vars.col.injectable')}</th>
                <th />
              </tr>
            </thead>
            <tbody>
              {analysis.variables.map(candidate => {
                const configuredItem = configuredByKey.get(candidateKey(candidate))
                return (
                  <tr key={candidateKey(candidate)}>
                    <td>
                      <div className="text-sm">{candidate.step_name}</div>
                      <div className="text-xs text-subtle">
                        {t('task.har.order.step', { step: candidate.step_index })}
                      </div>
                    </td>
                    <td className="mono text-sm">{configuredItem?.name ?? candidate.name}</td>
                    <td className="text-xs text-subtle">
                      {sourceText({
                        source: candidate.source,
                        jsonpath: candidate.jsonpath ?? '',
                        header: candidate.header ?? '',
                        leftBoundary: candidate.left_boundary ?? '',
                        rightBoundary: candidate.right_boundary ?? '',
                      })}
                    </td>
                    <td className="mono text-xs">{candidate.value_preview}</td>
                    <td className="text-xs text-subtle">
                      {t('task.har.vars.count', { count: candidate.occurrences.length })}
                    </td>
                    <td className="text-right">
                      <button
                        type="button"
                        className="btn btn-xs"
                        onClick={() =>
                          onDraftChange(
                            configuredItem ? cloneDraft(configuredItem) : draftFromCandidate(candidate),
                          )
                        }
                      >
                        {configuredItem
                          ? t('task.har.vars.edit')
                          : primaryKey
                            ? t('task.har.vars.configure')
                            : t('task.har.vars.setPrimary')}
                      </button>
                    </td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        </div>
      )}

      {draft ? (
        <VariableEditor
          draft={draft}
          configured={configured}
          primaryKey={primaryKey}
          isConfigured={configuredByKey.has(draft.key)}
          onChange={onDraftChange}
          onCancel={() => onDraftChange(null)}
          onSave={onSaveDraft}
        />
      ) : null}

      <div className="flex flex-wrap items-center justify-between gap-2 border-t border-border pt-3">
        <span className="hint">{t('task.har.vars.hint')}</span>
        <div className="flex gap-2">
          <button type="button" className="btn btn-sm" onClick={onBack}>
            {t('task.har.vars.back')}
          </button>
          <button type="button" className="btn btn-sm btn-primary" disabled={pending} onClick={onBuild}>
            {pending
              ? t('task.har.vars.generating')
              : configured.length > 0
                ? t('task.har.vars.generate')
                : t('task.har.vars.skipAndGenerate')}
          </button>
        </div>
      </div>
    </div>
  )
}
