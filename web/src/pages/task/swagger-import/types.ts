/** Swagger 导入向导的阶段 */
export type Phase = 'source' | 'endpoints' | 'variables' | 'preview'

export const PHASES: { key: Phase; label: string }[] = [
  { key: 'source', label: '配置源' },
  { key: 'endpoints', label: '选择接口' },
  { key: 'variables', label: '变量与请求体' },
  { key: 'preview', label: '预览生成' },
]
