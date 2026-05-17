/**
 * 键值行编辑表格（通用组件）
 *
 * 请求头 / Query / REST 参数等「名称 + 值 (+ 说明)」的成行编辑都复用这一份：
 * 统一成带表头底色的卡片表格，空表给出引导，行内输入去掉多余边框避免视觉噪音。
 */
import { IconPlus, IconTrash } from '@tabler/icons-react'
import { TemplateInput } from '@/components/template-input'

export interface KVRow {
  key: string
  value: string
  description?: string
}

export function KVTable({
  rows,
  onChange,
  withDescription = true,
  keyPlaceholder = '名称',
  valuePlaceholder = '值',
  emptyHint = '暂无内容，点下面「添加一行」',
  templateValues = false,
  variables,
}: {
  rows: KVRow[]
  onChange: (rows: KVRow[]) => void
  /** 是否带「说明」列：REST / 请求头有说明列，Query 精简成两列 */
  withDescription?: boolean
  keyPlaceholder?: string
  valuePlaceholder?: string
  emptyHint?: string
  /** 值列启用模板补全，支持 {{randomInt 1 100}} 这类函数 */
  templateValues?: boolean
  variables?: string[]
}) {
  const patchRow = (index: number, part: Partial<KVRow>) => {
    const next = rows.map((row, i) => (i === index ? { ...row, ...part } : row))
    onChange(next)
  }
  return (
    <div className="def-kv">
      <table className="def-kv-table">
        <colgroup>
          {withDescription ? (
            <>
              <col style={{ width: '20%' }} />
              <col />
              <col style={{ width: '24%' }} />
              <col style={{ width: 36 }} />
            </>
          ) : (
            <>
              <col style={{ width: '24%' }} />
              <col />
              <col style={{ width: 36 }} />
            </>
          )}
        </colgroup>
        <thead>
          <tr>
            <th>名称</th>
            <th>值</th>
            {withDescription ? <th>说明</th> : null}
            <th aria-label="操作" />
          </tr>
        </thead>
        <tbody>
          {rows.length === 0 ? (
            <tr>
              <td colSpan={withDescription ? 4 : 3} className="def-kv-empty">
                {emptyHint}
              </td>
            </tr>
          ) : (
            rows.map((row, index) => (
              <tr key={index} className="def-kv-row">
                <td>
                  <input
                    className="def-kv-input font-mono"
                    value={row.key}
                    onChange={event => patchRow(index, { key: event.target.value })}
                    placeholder={keyPlaceholder}
                  />
                </td>
                <td>
                  {templateValues ? (
                    <TemplateInput
                      className="def-kv-input font-mono"
                      value={row.value}
                      onChange={value => patchRow(index, { value })}
                      placeholder={valuePlaceholder}
                      variables={variables}
                      mono
                    />
                  ) : (
                    <input
                      className="def-kv-input font-mono"
                      value={row.value}
                      onChange={event => patchRow(index, { value: event.target.value })}
                      placeholder={valuePlaceholder}
                    />
                  )}
                </td>
                {withDescription ? (
                  <td>
                    <input
                      className="def-kv-input"
                      value={row.description ?? ''}
                      onChange={event => patchRow(index, { description: event.target.value })}
                      placeholder="说明（可选）"
                    />
                  </td>
                ) : null}
                <td className="def-kv-actions">
                  <button
                    type="button"
                    className="def-kv-remove"
                    title="删除该行"
                    aria-label="删除该行"
                    onClick={() => onChange(rows.filter((_, i) => i !== index))}
                  >
                    <IconTrash size={13} stroke={1.8} />
                  </button>
                </td>
              </tr>
            ))
          )}
        </tbody>
      </table>
      <div className="def-kv-foot">
        <span className="text-[11px] text-subtle">
          {rows.length > 0 ? `共 ${rows.length} 行` : '支持按行增删'}
        </span>
        <button
          type="button"
          className="btn btn-xs"
          onClick={() => onChange([...rows, { key: '', value: '', description: '' }])}
        >
          <IconPlus size={12} stroke={2} /> 添加一行
        </button>
      </div>
    </div>
  )
}
