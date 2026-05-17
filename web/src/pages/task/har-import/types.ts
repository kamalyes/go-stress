import type { HAROccurrence } from '@/lib/api'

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
  source: 'jsonpath' | 'header'
  jsonpath: string
  header: string
  name: string
  defaultValue: string
  occurrences: OccurrenceDraft[]
}

export const PHASES: Array<{ key: Phase; label: string }> = [
  { key: 'source', label: '导入 HAR' },
  { key: 'order', label: '确认顺序' },
  { key: 'variables', label: '配置变量' },
  { key: 'preview', label: '生成配置' },
]

export const VAR_NAME_PATTERN = /^[A-Za-z_][A-Za-z0-9_]*$/
