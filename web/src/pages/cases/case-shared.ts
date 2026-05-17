/**
 * 用例库共享类型与常量
 */

/** 编辑器草稿：标签用逗号串保存，避免受控数组频繁触发重渲染 */
export interface CaseDraft {
  name: string
  /** 历史目录标签（zip 导入时留下的相对路径），只作展示 */
  folder: string
  /** 所属目录 ID：空串表示未分组 */
  folderId: string
  tags: string
  content: string
}

export const EMPTY_DRAFT: CaseDraft = {
  name: '',
  folder: '',
  folderId: '',
  tags: '',
  content: '',
}

/** 试跑覆盖参数：只影响本次任务，不改用例文件 */
export interface CaseRunOptions {
  concurrency?: number
  duration_seconds?: number
  requests?: number
  start?: boolean
  /** 只压这一个接口（连同 depends_on 依赖链），空表示整份用例 */
  api_name?: string
}

/** 新建用例的起步模板：只保留能直接预检通过的最小配置 */
export const NEW_CASE_TEMPLATE = `protocol: http
host: https://example.com
concurrency: 10
requests: 100
timeout: 10s

headers:
  Content-Type: application/json

apis:
  - name: ping
    path: /ping
    method: GET
`

/** 把标签输入拆成数组 */
export function parseTags(raw: string): string[] {
  return raw
    .split(/[,，;；\s]+/)
    .map(tag => tag.trim())
    .filter(Boolean)
}

/** 草稿里可编辑的字段 */
export type CaseDraftPatch = Partial<CaseDraft>
