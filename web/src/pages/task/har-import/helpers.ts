import type {
  HAROccurrence,
  HARVariableCandidate,
  HARVariableChoice,
} from '@/lib/api'
import { translate } from '@/lib/i18n'
import type { OccurrenceDraft, VariableDraft } from './types'

/** 候选的唯一键：同一响应里同一提取路径只会出现一次 */
export function candidateKey(candidate: HARVariableCandidate): string {
  const path = candidate.jsonpath || candidate.header || `${candidate.left_boundary}…${candidate.right_boundary}`
  return `${candidate.step_index}|${candidate.source}|${path}`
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
    leftBoundary: candidate.left_boundary ?? '',
    rightBoundary: candidate.right_boundary ?? '',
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
      return translate('task.har.location.url', { step: occurrence.step_index })
    case 'header':
      return translate('task.har.location.header', {
        step: occurrence.step_index,
        field: occurrence.field ?? '',
      })
    default:
      return translate('task.har.location.body', { step: occurrence.step_index })
  }
}

export function sourceText(draft: Pick<VariableDraft, 'source' | 'jsonpath' | 'header' | 'leftBoundary' | 'rightBoundary'>): string {
  switch (draft.source) {
    case 'jsonpath':
      return `JSONPath ${draft.jsonpath}`
    case 'boundary':
      return translate('task.har.source.boundary', { left: draft.leftBoundary, right: draft.rightBoundary })
    default:
      return translate('task.har.source.header', { header: draft.header })
  }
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
    left_boundary: item.source === 'boundary' ? item.leftBoundary : undefined,
    right_boundary: item.source === 'boundary' ? item.rightBoundary : undefined,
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
  const options = [
    {
      key: current.key,
      label: translate('task.har.ref.self', {
        name: current.name || translate('task.har.ref.unnamed'),
      }),
    },
  ]
  for (const item of configured) {
    if (item.key === current.key) continue
    if (item.stepIndex >= occurrence.step_index) continue
    options.push({
      key: item.key,
      label: translate('task.har.ref.other', { name: item.name, step: item.stepIndex }),
    })
  }
  return options
}
