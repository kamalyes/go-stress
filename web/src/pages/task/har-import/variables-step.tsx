import { useMemo } from 'react'
import type { HARAnalysis } from '@/lib/api'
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
          <span className="text-sm font-semibold">已配置变量</span>
          {configured.map(item => (
            <div
              key={item.key}
              className="flex flex-wrap items-center gap-2 rounded-lg border border-border px-3 py-2"
            >
              <span className="mono font-semibold">{item.name}</span>
              {primaryKey === item.key ? (
                <span className="badge badge-good">
                  <span className="dot" />
                  主变量
                </span>
              ) : null}
              <span className="text-xs text-subtle">
                来自第 {item.stepIndex} 步 · {sourceText(item)}
              </span>
              <span className="text-xs text-subtle">
                {item.occurrences.filter(occurrence => occurrence.enabled).length} 处注入
              </span>
              <div className="ml-auto flex gap-1">
                <button
                  type="button"
                  className="btn btn-xs"
                  disabled={primaryKey === item.key}
                  onClick={() => onSetPrimary(item.key)}
                >
                  设为主变量
                </button>
                <button type="button" className="btn btn-xs" onClick={() => onDraftChange(cloneDraft(item))}>
                  编辑
                </button>
                <button type="button" className="btn btn-xs" onClick={() => onRemove(item.key)}>
                  删除
                </button>
              </div>
            </div>
          ))}
        </div>
      ) : null}

      {analysis.variables.length === 0 ? (
        <EmptyState
          title="没有发现可注入的变量"
          hint="当前顺序下，没有任何响应值被后续请求原样携带可以直接生成配置，或返回上一步调整顺序"
        />
      ) : (
        <div className="overflow-x-auto">
          <table className="gs-table">
            <thead>
              <tr>
                <th>来源步骤</th>
                <th>建议变量</th>
                <th>提取方式</th>
                <th>脱敏值</th>
                <th>可注入位置</th>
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
                      <div className="text-xs text-subtle">第 {candidate.step_index} 步</div>
                    </td>
                    <td className="mono text-sm">{configuredItem?.name ?? candidate.name}</td>
                    <td className="text-xs text-subtle">
                      {candidate.source === 'jsonpath'
                        ? `JSONPath ${candidate.jsonpath}`
                        : `响应头 ${candidate.header}`}
                    </td>
                    <td className="mono text-xs">{candidate.value_preview}</td>
                    <td className="text-xs text-subtle">{candidate.occurrences.length} 处</td>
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
                        {configuredItem ? '编辑' : primaryKey ? '配置该变量' : '设为主变量'}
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
        <span className="hint">先配一个主变量，再逐个配置其余变量；注入位置可以改引用前面步骤的提取器</span>
        <div className="flex gap-2">
          <button type="button" className="btn btn-sm" onClick={onBack}>
            上一步：调整顺序
          </button>
          <button type="button" className="btn btn-sm btn-primary" disabled={pending} onClick={onBuild}>
            {pending ? '生成中…' : configured.length > 0 ? '生成配置' : '跳过变量，直接生成'}
          </button>
        </div>
      </div>
    </div>
  )
}
