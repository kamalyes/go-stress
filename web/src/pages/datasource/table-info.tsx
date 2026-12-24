import { useMemo, useState, type ReactNode } from 'react'
import { useQuery } from '@tanstack/react-query'
import { ChevronRight, Copy, KeyRound, Play, RefreshCw, Search, X } from 'lucide-react'
import { toast } from 'sonner'
import { api, errorText, type DataSource } from '@/lib/api'
import { useI18n } from '@/lib/i18n'

type Tab = 'columns' | 'indexes' | 'ddl'

/**
 * 表信息：字段、索引与 DDL
 *
 * 版面照 dbx 的结构页来：面包屑 + 分段标签条（右侧放筛选和复制），
 * 下面是紧凑的结构表格，一屏能看更多字段
 */
export function TableInfo({
  source,
  tableKey,
  onQuery,
  onBack,
}: {
  source: DataSource
  tableKey: string
  onQuery: () => void
  onBack: () => void
}) {
  const { t } = useI18n()
  const [tab, setTab] = useState<Tab>('columns')
  const [keyword, setKeyword] = useState('')
  const infoQuery = useQuery({
    queryKey: ['sql-table', source.name, tableKey],
    queryFn: () => api.sqlTable(source.name, tableKey),
  })
  const info = infoQuery.data
  const columns = info?.columns ?? []
  const indexes = info?.indexes ?? []

  const [schemaName, ...rest] = tableKey.split('.')
  const tableName = rest.length > 0 ? rest.join('.') : schemaName
  const pureSchema = rest.length > 0 ? schemaName : ''

  const filteredColumns = useMemo(() => {
    const query = keyword.trim().toLowerCase()
    if (!query) return columns
    return columns.filter(column =>
      `${column.name} ${column.type} ${column.comment ?? ''}`.toLowerCase().includes(query),
    )
  }, [columns, keyword])

  const copyColumnNames = () => {
    const names = columns.map(column => column.name).join(', ')
    if (!names) {
      toast.error(t('datasource.tableInfo.noColumns'))
      return
    }
    void navigator.clipboard
      ?.writeText(names)
      .then(() => toast.success(t('datasource.tableInfo.copiedColumns', { count: columns.length })))
      .catch(() => toast.error(t('datasource.common.copyFailed')))
  }

  return (
    <div className="dbx__tableinfo">
      <div className="dbx__tableinfo-crumb">
        <button type="button" className="dbx__crumb-link" onClick={onBack} title={t('datasource.tableInfo.backHome')}>
          {source.name}
        </button>
        <ChevronRight size={11} strokeWidth={2} className="dbx__crumb-sep" />
        {pureSchema ? (
          <>
            <span className="dbx__crumb-text">{pureSchema}</span>
            <ChevronRight size={11} strokeWidth={2} className="dbx__crumb-sep" />
          </>
        ) : null}
        <span className="dbx__crumb-current">{tableName}</span>
        <span className="dbx__crumb-right">
          <span className="dbx__crumb-driver">{info?.driver || source.driver || ''}</span>
          <button
            type="button"
            className="dbx__icon-btn"
            title={t('datasource.common.refresh')}
            onClick={() => void infoQuery.refetch()}
          >
            <RefreshCw size={12} strokeWidth={2} />
          </button>
          <button type="button" className="dbx__tableinfo-query" onClick={onQuery}>
            <Play size={11} strokeWidth={2.4} />
            {t('datasource.tables.queryData')}
          </button>
        </span>
      </div>

      {infoQuery.isLoading ? (
        <p className="dbx__hint">{t('datasource.tableInfo.loading')}</p>
      ) : infoQuery.isError ? (
        <p className="dbx__hint is-danger">{errorText(infoQuery.error)}</p>
      ) : !info ? (
        <p className="dbx__hint">{t('datasource.tableInfo.empty')}</p>
      ) : (
        <>
          <div className="dbx__structure-bar">
            <div className="dbx__seg">
              <SegItem active={tab === 'columns'} onClick={() => setTab('columns')}>
                {t('datasource.tableInfo.columns')}
                <em>{columns.length}</em>
              </SegItem>
              <SegItem active={tab === 'indexes'} onClick={() => setTab('indexes')}>
                {t('datasource.tableInfo.indexes')}
                <em>{indexes.length}</em>
              </SegItem>
              <SegItem active={tab === 'ddl'} onClick={() => setTab('ddl')}>
                DDL
              </SegItem>
            </div>
            <span className="dbx__structure-actions">
              {tab === 'columns' ? (
                <>
                  <span className="dbx__search dbx__search--inline">
                    <Search size={11} strokeWidth={2} />
                    <input
                      value={keyword}
                      onChange={event => setKeyword(event.target.value)}
                      placeholder={t('datasource.tableInfo.searchPlaceholder')}
                    />
                    {keyword ? (
                      <button type="button" title={t('datasource.common.clear')} onClick={() => setKeyword('')}>
                        <X size={11} strokeWidth={2} />
                      </button>
                    ) : null}
                  </span>
                  <button type="button" className="dbx__structure-btn" onClick={copyColumnNames}>
                    <Copy size={11} strokeWidth={2} />
                    {t('datasource.tableInfo.copyColumns')}
                  </button>
                </>
              ) : null}
              {tab === 'ddl' ? (
                <button
                  type="button"
                  className="dbx__structure-btn"
                  onClick={() => {
                    void navigator.clipboard
                      ?.writeText(info.ddl)
                      .then(() => toast.success(t('datasource.tableInfo.ddlCopied')))
                      .catch(() => toast.error(t('datasource.common.copyFailed')))
                  }}
                >
                  <Copy size={11} strokeWidth={2} />
                  {t('datasource.tableInfo.copyDdl')}
                </button>
              ) : null}
            </span>
          </div>

          <div className="dbx__tableinfo-body">
            {tab === 'columns' ? (
              <table className="dbx__fields is-dense">
                <thead>
                  <tr>
                    <th className="dbx__fields-index">#</th>
                    <th>{t('datasource.tableInfo.field.name')}</th>
                    <th>{t('datasource.common.type')}</th>
                    <th className="dbx__fields-center">{t('datasource.tableInfo.field.nullable')}</th>
                    <th className="dbx__fields-center">{t('datasource.tableInfo.field.primary')}</th>
                    <th>{t('datasource.tableInfo.field.default')}</th>
                    <th>{t('datasource.common.comment')}</th>
                  </tr>
                </thead>
                <tbody>
                  {filteredColumns.map((column, index) => {
                    const primary = column.key === 'PK' || column.key === 'PRI'
                    return (
                      <tr key={column.name}>
                        <td className="dbx__fields-index">{index + 1}</td>
                        <td className="dbx__fields-name">{column.name}</td>
                        <td className="dbx__fields-type">{column.type}</td>
                        <td className="dbx__fields-center">
                          {column.nullable ? t('datasource.common.yes') : t('datasource.common.no')}
                        </td>
                        <td className="dbx__fields-center">
                          {primary ? <KeyRound size={10} strokeWidth={2.2} className="dbx__fields-pk" /> : null}
                        </td>
                        <td className="dbx__fields-muted">{column.default ?? ''}</td>
                        <td className="dbx__fields-muted">{column.comment || column.extra || ''}</td>
                      </tr>
                    )
                  })}
                </tbody>
              </table>
            ) : tab === 'indexes' ? (
              indexes.length === 0 ? (
                <p className="dbx__tableinfo-empty">{t('datasource.tableInfo.noIndexes')}</p>
              ) : (
                <table className="dbx__fields is-dense">
                  <thead>
                    <tr>
                      <th>{t('datasource.common.name')}</th>
                      <th>{t('datasource.common.type')}</th>
                      <th>{t('datasource.tableInfo.indexColumns')}</th>
                    </tr>
                  </thead>
                  <tbody>
                    {indexes.map(index => (
                      <tr key={index.name}>
                        <td className="dbx__fields-name">
                          {index.primary ? <KeyRound size={10} strokeWidth={2.2} className="dbx__fields-pk" /> : null}
                          {index.name}
                        </td>
                        <td className="dbx__fields-type">
                          {index.primary ? 'PRIMARY' : index.unique ? 'UNIQUE' : 'INDEX'}
                        </td>
                        <td className="dbx__fields-muted">{index.columns.join(', ')}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              )
            ) : (
              <div className="dbx__tableinfo-ddl">
                <pre>{info.ddl}</pre>
              </div>
            )}
          </div>
        </>
      )}
    </div>
  )
}

function SegItem({
  active,
  onClick,
  children,
}: {
  active: boolean
  onClick: () => void
  children: ReactNode
}) {
  return (
    <button
      type="button"
      className={active ? 'dbx__seg-item is-active' : 'dbx__seg-item'}
      onClick={onClick}
    >
      {children}
    </button>
  )
}
