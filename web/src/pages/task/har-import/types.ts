import type { HAROccurrence, HARValueSource } from '@/lib/api'

/** 向导阶段：导入 → 排序 → 配变量 → 预览 */
export type Phase = 'source' | 'order' | 'variables' | 'preview'

/** 注入位置的编辑态：是否启用、引用哪个提取器 */
export interface OccurrenceDraft extends HAROccurrence {
  enabled: boolean
  refKey: string
}

/** 正在配置（或已配置）的变量 */
export interface VariableDraft {
  key: string
  stepIndex: number
  stepName: string
  source: HARValueSource
  jsonpath: string
  header: string
  leftBoundary: string
  rightBoundary: string
  name: string
  defaultValue: string
  occurrences: OccurrenceDraft[]
}

export const PHASES: Array<{ key: Phase; labelKey: string }> = [
  { key: 'source', labelKey: 'task.har.phase.source' },
  { key: 'order', labelKey: 'task.har.phase.order' },
  { key: 'variables', labelKey: 'task.har.phase.variables' },
  { key: 'preview', labelKey: 'task.har.phase.preview' },
]

export const VAR_NAME_PATTERN = /^[A-Za-z_][A-Za-z0-9_]*$/
