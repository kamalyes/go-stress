/**
 * 键值行编辑表格（通用组件）
 *
 * 请求头 / Query / REST 参数等「名称 + 值 (+ 说明)」的成行编辑都复用这一份：
 * 统一成带表头底色的卡片表格，空表给出引导，行内输入去掉多余边框避免视觉噪音。
 */
import { IconPlus, IconTrash } from '@tabler/icons-react'
import { TemplateInput } from '@/components/template-input'
import { useI18n } from '@/lib/i18n'

export interface KVRow {
  key: string
  value: string
  description?: string
}

export function KVTable({
  rows,
  onChange,
  withDescription = true,
  keyPlaceholder,
  valuePlaceholder,
  emptyHint,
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
  const { t } = useI18n()
  const keyPlaceholderText = keyPlaceholder ?? t('components.kvTable.keyPlaceholder')
  const valuePlaceholderText = valuePlaceholder ?? t('components.kvTable.valuePlaceholder')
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
            <th>{t('components.kvTable.key')}</th>
            <th>{t('components.kvTable.value')}</th>
            {withDescription ? <th>{t('components.kvTable.description')}</th> : null}
            <th aria-label={t('components.kvTable.actions')} />
          </tr>
        </thead>
        <tbody>
          {rows.length === 0 ? (
            <tr>
              <td colSpan={withDescription ? 4 : 3} className="def-kv-empty">
                {emptyHint ?? t('components.kvTable.emptyHint')}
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
                    placeholder={keyPlaceholderText}
                  />
                </td>
                <td>
                  {templateValues ? (
                    <TemplateInput
                      className="def-kv-input font-mono"
                      value={row.value}
                      onChange={value => patchRow(index, { value })}
                      placeholder={valuePlaceholderText}
                      variables={variables}
                      mono
                    />
                  ) : (
                    <input
                      className="def-kv-input font-mono"
                      value={row.value}
                      onChange={event => patchRow(index, { value: event.target.value })}
                      placeholder={valuePlaceholderText}
                    />
                  )}
                </td>
                {withDescription ? (
                  <td>
                    <input
                      className="def-kv-input"
                      value={row.description ?? ''}
                      onChange={event => patchRow(index, { description: event.target.value })}
                      placeholder={t('components.kvTable.descriptionPlaceholder')}
                    />
                  </td>
                ) : null}
                <td className="def-kv-actions">
                  <button
                    type="button"
                    className="def-kv-remove"
                    title={t('components.kvTable.deleteRow')}
                    aria-label={t('components.kvTable.deleteRow')}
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
          {rows.length > 0
            ? t('components.kvTable.rowCount', { count: rows.length })
            : t('components.kvTable.rowsHint')}
        </span>
        <button
          type="button"
          className="btn btn-xs"
          onClick={() => onChange([...rows, { key: '', value: '', description: '' }])}
        >
          <IconPlus size={12} stroke={2} /> {t('components.kvTable.addRow')}
        </button>
      </div>
    </div>
  )
}
