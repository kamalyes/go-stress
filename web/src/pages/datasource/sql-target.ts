/**
 * 从 SQL 里认出「单表」查询，供内联编辑定位主键
 *
 * 只认最简单的 SELECT ... FROM x：带 JOIN、子查询、聚合的都返回 null，
 * 免得把不能按主键改的结果误当成可编辑表格
 */
export function singleTableOf(sql: string): string | null {
  const text = sql
    .replace(/--[^\n]*/g, ' ')
    .replace(/\/\*[\s\S]*?\*\//g, ' ')
    .trim()
  if (!/^select\b/i.test(text)) return null
  if (/\bjoin\b/i.test(text)) return null
  if (/\bgroup\s+by\b/i.test(text)) return null
  const match = text.match(/\bfrom\s+([A-Za-z0-9_$.]+)/i)
  if (!match) return null
  return match[1]
}
