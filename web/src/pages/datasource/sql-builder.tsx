import { Select } from '@/components/select'
import { useState } from 'react'
import { Play, X } from 'lucide-react'
import type { SQLColumn } from '@/lib/api'
import { useI18n } from '@/lib/i18n'

/**
 * 服务端筛选 / 排序：套一层子查询再拼 WHERE / ORDER BY
 *
 * 客户端筛选只作用于已取回的行；这里把条件交给数据库，
 * 命中范围是整张表，适合「先筛再拉」而不是「拉了再筛」
 */
export function SqlFilterBuilder({
  columns,
  driver,
  baseSQL,
  onApply,
  onClose,
}: {
  columns: SQLColumn[]
  driver: string
  baseSQL: string
  onApply: (sql: string) => void
  onClose: () => void
}) {
  const { t } = useI18n()
  const [column, setColumn] = useState(columns[0]?.name ?? '')
  const [operator, setOperator] = useState('=')
  const [value, setValue] = useState('')
  const [orderColumn, setOrderColumn] = useState('')
  const [orderDir, setOrderDir] = useState<'ASC' | 'DESC'>('DESC')
  const [limitRows, setLimitRows] = useState(200)

  const quote = (name: string) =>
    driver === 'postgres' ? `"${name.replace(/"/g, '""')}"` : '`' + name.replace(/`/g, '``') + '`'

  const build = (): string => {
    const trimmed = value.trim()
    let condition = ''
    if (operator === 'IS NULL' || operator === 'IS NOT NULL') {
      condition = `${quote(column)} ${operator}`
    } else if (trimmed) {
      const literal = /^-?\d+(\.\d+)?$/.test(trimmed)
        ? trimmed
        : `'${trimmed.replace(/'/g, "''")}'`
      condition = `${quote(column)} ${operator} ${literal}`
    }
    const where = condition ? ` WHERE ${condition}` : ''
    const order = orderColumn ? ` ORDER BY ${quote(orderColumn)} ${orderDir}` : ''
    return `SELECT * FROM (${baseSQL.replace(/;\s*$/, '')}) AS gs_result${where}${order} LIMIT ${limitRows}`
  }

  const sql = build()

  return (
    <div className="dbw__builder">
      <div className="dbw__builder-row">
        <span className="dbw__builder-label">WHERE</span>
        <Select value={column} onChange={event => setColumn(event.target.value)}>
          {columns.map(item => (
            <option key={item.name} value={item.name}>
              {item.name}
            </option>
          ))}
        </Select>
        <Select value={operator} onChange={event => setOperator(event.target.value)}>
          {['=', '<>', '>', '>=', '<', '<=', 'LIKE', 'NOT LIKE', 'IS NULL', 'IS NOT NULL'].map(op => (
            <option key={op} value={op}>
              {op}
            </option>
          ))}
        </Select>
        <input
          value={value}
          onChange={event => setValue(event.target.value)}
          placeholder={t('datasource.builder.value')}
          disabled={operator === 'IS NULL' || operator === 'IS NOT NULL'}
        />
      </div>
      <div className="dbw__builder-row">
        <span className="dbw__builder-label">ORDER BY</span>
        <Select value={orderColumn} onChange={event => setOrderColumn(event.target.value)}>
          <option value="">{t('datasource.builder.noOrder')}</option>
          {columns.map(item => (
            <option key={item.name} value={item.name}>
              {item.name}
            </option>
          ))}
        </Select>
        <Select value={orderDir} onChange={event => setOrderDir(event.target.value as 'ASC' | 'DESC')}>
          <option value="ASC">{t('datasource.builder.asc')}</option>
          <option value="DESC">{t('datasource.builder.desc')}</option>
        </Select>
        <span className="dbw__builder-label">LIMIT</span>
        <input
          type="number"
          min={1}
          max={1000}
          value={limitRows}
          onChange={event => setLimitRows(Number(event.target.value) || 200)}
          className="dbw__builder-num"
        />
        <button type="button" className="dbw__run" onClick={() => onApply(sql)}>
          <Play size={11} strokeWidth={2.4} />
          {t('datasource.builder.apply')}
        </button>
        <button type="button" className="dbw__icon-btn" title={t('datasource.common.close')} onClick={onClose}>
          <X size={13} strokeWidth={2} />
        </button>
      </div>
      <pre className="dbw__builder-sql">{sql}</pre>
    </div>
  )
}
