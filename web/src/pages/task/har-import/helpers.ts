import type {
  HAROccurrence,
  HARVariableCandidate,
  HARVariableChoice,
} from '@/lib/api'
import type { OccurrenceDraft, VariableDraft } from './types'

/** 候选的唯一键：同一响应里同一提取路径只会出现一次 */
export function candidateKey(candidate: HARVariableCandidate): string {
  return `${candidate.step_index}|${candidate.source}|${candidate.jsonpath || candidate.header || ''}`
}

export function draftFromCandidate(candidate: HARVariableCandidate): VariableDraft {
  const key = candidateKey(candidate)
  return {
    key,
    stepIndex: candidate.step_index,
    stepName: candidate.step_name,
    source: candidate.source,
    jsonpath: candidate.jsonpath ?? '',
    header: candidate.header ?? '',
    name: candidate.name,
    defaultValue: '',
    occurrences: candidate.occurrences.map(item => ({ ...item, enabled: true, refKey: key })),
  }
}

export function cloneDraft(draft: VariableDraft): VariableDraft {
  return { ...draft, occurrences: draft.occurrences.map(item => ({ ...item })) }
}

export function locationText(occurrence: HAROccurrence): string {
  switch (occurrence.location) {
    case 'url':
      return `第 ${occurrence.step_index} 步 URL`
    case 'header':
      return `第 ${occurrence.step_index} 步请求头 ${occurrence.field ?? ''}`
    default:
      return `第 ${occurrence.step_index} 步请求体`
  }
}

export function sourceText(draft: VariableDraft): string {
  return draft.source === 'jsonpath' ? `JSONPath ${draft.jsonpath}` : `响应头 ${draft.header}`
}

/** 把向导里的配置映射成接口负载 */
export function buildVariablePayload(
  configured: VariableDraft[],
  configuredByKey: Map<string, VariableDraft>,
): HARVariableChoice[] {
  return configured.map(item => ({
    step_index: item.stepIndex,
    name: item.name,
    source: item.source,
    jsonpath: item.source === 'jsonpath' ? item.jsonpath : undefined,
    header: item.source === 'header' ? item.header : undefined,
    default: item.defaultValue.trim() || undefined,
    occurrences: item.occurrences
      .filter(occurrence => occurrence.enabled)
      .map(occurrence => {
        const ref = occurrence.refKey === item.key ? item : configuredByKey.get(occurrence.refKey)
        // 引用的变量必须比注入位置更早；被删掉或顺序不成立时退回变量自身
        const target = ref && ref.stepIndex < occurrence.step_index ? ref : item
        return {
          step_index: occurrence.step_index,
          location: occurrence.location,
          field: occurrence.field,
          ref_step_index: target.key === item.key ? undefined : target.stepIndex,
          ref_name: target.key === item.key ? undefined : target.name,
        }
      }),
  }))
}

/** 某个注入位置可选的引用来源：自身 + 已配置且更早的变量 */
export function buildRefOptions(
  configured: VariableDraft[],
  current: VariableDraft,
  occurrence: OccurrenceDraft,
): Array<{ key: string; label: string }> {
  const options = [{ key: current.key, label: `${current.name || '本变量'}（当前步骤提取）` }]
  for (const item of configured) {
    if (item.key === current.key) continue
    if (item.stepIndex >= occurrence.step_index) continue
    options.push({ key: item.key, label: `${item.name}（第 ${item.stepIndex} 步）` })
  }
  return options
}
