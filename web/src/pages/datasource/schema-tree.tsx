import { useEffect, useMemo, useState, type MouseEvent as ReactMouseEvent } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import {
  AlignLeft,
  ChevronDown,
  ChevronRight,
  Copy,
  Download,
  Eye,
  FileCode2,
  Hash,
  KeyRound,
  List,
  Pin,
  PinOff,
  Play,
  RefreshCw,
  Search,
  Table2,
  X,
} from 'lucide-react'
import { toast } from 'sonner'
import {
  api,
  errorText,
  type DataSource,
  type SQLField,
  type SQLIndex,
  type SQLTable,
} from '@/lib/api'
import { useI18n } from '@/lib/i18n'

const PINNED_KEY = 'go-stress.schema.pinned'

function loadPinned(): string[] {
  try {
    const raw = window.localStorage.getItem(PINNED_KEY)
    const parsed = raw ? (JSON.parse(raw) as unknown) : []
    return Array.isArray(parsed) ? parsed.filter((item): item is string => typeof item === 'string') : []
  } catch {
    return []
  }
}

function downloadText(filename: string, text: string, type: string) {
  const blob = new Blob([text], { type })
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = filename
  link.click()
  URL.revokeObjectURL(url)
}

function toCSV(columns: string[], rows: (string | null)[][]): string {
  const escape = (value: string | null) => {
    if (value === null) return ''
    return /[",\n]/.test(value) ? `"${value.replace(/"/g, '""')}"` : value
  }
  return [columns.map(escape).join(','), ...rows.map(row => row.map(escape).join(','))].join('\n')
}

/** 表的全限定名：默认 schema 不带前缀 */
function tableRef(schema: string, table: SQLTable): string {
  return schema && schema !== '默认' ? `${schema}.${table.name}` : table.name
}

/** 右键菜单：位置 + 作用于哪个 schema / 表 */
type MenuState =
  | { kind: 'schema'; schema: string; x: number; y: number }
  | { kind: 'table'; table: SQLTable; schema: string; x: number; y: number }

/**
 * 库表结构树：连接 → schema → 表 → 字段
 *
 * 对齐 dbx 的侧栏：schema 是带图标与数量的分组行，表行右侧带注释，
 * 右键分组 / 表各有自己的菜单（展开全部、刷新、复制表名…）
 */
export function SchemaTree({
  source,
  onInsert,
  onOpenTable,
  onBrowseTables,
}: {
  source: DataSource
  onInsert: (table: SQLTable) => void
  onOpenTable: (table: SQLTable) => void
  /** 浏览表清单：右键分组时按 schema 打开 */
  onBrowseTables?: (schema: string) => void
}) {
  const { t } = useI18n()
  const [keyword, setKeyword] = useState('')
  /** 收起的 schema */
  const [collapsed, setCollapsed] = useState<string[]>([])
  const [menu, setMenu] = useState<MenuState | null>(null)
  /** 置顶的分组：本地排序用，和 dbx 的「置顶」一致 */
  const [pinned, setPinned] = useState<string[]>(loadPinned)
  const schemaQuery = useQuery({
    queryKey: ['sql-schema', source.name],
    queryFn: () => api.sqlSchema(source.name),
    staleTime: 30_000,
  })
  const queryClient = useQueryClient()

  /** 刷新结构时，已经展开的表信息也一起作废，免得看到旧字段 */
  const refreshAll = () => {
    void schemaQuery.refetch()
    void queryClient.invalidateQueries({ queryKey: ['sql-table-info', source.name] })
  }

  const tables = schemaQuery.data?.tables ?? []
  const visible = useMemo(() => {
    const query = keyword.trim().toLowerCase()
    if (!query) return tables
    return tables.filter(table =>
      `${table.schema ?? ''}.${table.name} ${table.comment ?? ''}`.toLowerCase().includes(query),
    )
  }, [keyword, tables])

  // 按 schema 分组：平铺几十张表看花眼；置顶的排前面
  const grouped = useMemo(() => {
    const map = new Map<string, SQLTable[]>()
    for (const table of visible) {
      const key = table.schema || '默认'
      const list = map.get(key) ?? []
      list.push(table)
      map.set(key, list)
    }
    return [...map.entries()].sort(
      (left, right) => Number(pinned.includes(right[0])) - Number(pinned.includes(left[0])),
    )
  }, [visible, pinned])

  const searching = keyword.trim() !== ''
  const toggle = (schema: string) =>
    setCollapsed(previous =>
      previous.includes(schema) ? previous.filter(item => item !== schema) : [...previous, schema],
    )

  useEffect(() => {
    if (!menu) return
    const close = () => setMenu(null)
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') close()
    }
    window.addEventListener('pointerdown', close)
    window.addEventListener('keydown', onKeyDown)
    window.addEventListener('resize', close)
    window.addEventListener('wheel', close, { passive: true })
    return () => {
      window.removeEventListener('pointerdown', close)
      window.removeEventListener('keydown', onKeyDown)
      window.removeEventListener('resize', close)
      window.removeEventListener('wheel', close)
    }
  }, [menu])

  const openMenu = (state: MenuState) => {
    setMenu({
      ...state,
      x: Math.min(state.x, window.innerWidth - 190),
      y: Math.min(state.y, window.innerHeight - 200),
    })
  }

  const expandSchema = (schema: string) => setCollapsed(previous => previous.filter(item => item !== schema))

  const togglePinned = (schema: string) => {
    setPinned(previous => {
      const next = previous.includes(schema)
        ? previous.filter(item => item !== schema)
        : [...previous, schema]
      try {
        window.localStorage.setItem(PINNED_KEY, JSON.stringify(next))
      } catch {
        // 存不下只影响下次打开
      }
      return next
    })
  }

  /** 导出某个 schema 的表清单，方便交给别人对结构 */
  const exportSchema = (schema: string) => {
    const rows = tables
      .filter(table => (table.schema || '默认') === schema)
      .map(table => ({
        schema: table.schema ?? '',
        name: table.name,
        kind: table.kind,
        comment: table.comment ?? '',
      }))
    downloadText(`${schema}-tables.json`, JSON.stringify(rows, null, 2), 'application/json')
    toast.success(t('datasource.schema.exportedTables', { count: rows.length }))
  }

  /** 复制建表语句：DDL 要走一次表信息接口 */
  const copyDDL = async (schema: string, table: SQLTable) => {
    const key = tableRef(schema, table)
    try {
      const info = await api.sqlTable(source.name, key)
      await navigator.clipboard.writeText(info.ddl)
      toast.success(t('datasource.schema.copiedDdl', { key }))
    } catch {
      toast.error(t('datasource.schema.copyDdlFailed'))
    }
  }

  /** 导出前 1000 行：先跑一条 SELECT 再拼 CSV */
  const exportTableCSV = async (schema: string, table: SQLTable) => {
    const key = tableRef(schema, table)
    try {
      const data = await api.sqlQuery(source.name, `SELECT * FROM ${key} LIMIT 1000`, 1000)
      const columns = (data.columns ?? []).map(column => column.name)
      const rows = data.rows ?? []
      downloadText(`${table.name}.csv`, toCSV(columns, rows), 'text/csv;charset=utf-8')
      toast.success(t('datasource.schema.exportedRows', { count: rows.length }))
    } catch (error) {
      toast.error(t('datasource.common.exportFailed', { error: errorText(error) }))
    }
  }

  const focusSearch = () => {
    const input = document.querySelector<HTMLInputElement>('.dbx__tree-head .dbx__search input')
    input?.focus()
    input?.select()
  }

  return (
    <>
      <div className="dbx__tree-head">
        <div className="dbx__search">
          <Search size={11} strokeWidth={2} />
          <input
            value={keyword}
            onChange={event => setKeyword(event.target.value)}
            placeholder={t('datasource.schema.searchPlaceholder')}
          />
          {keyword ? (
            <button type="button" title={t('datasource.common.clear')} onClick={() => setKeyword('')}>
              <X size={11} strokeWidth={2} />
            </button>
          ) : null}
        </div>
        <button
          type="button"
          className="dbx__icon-btn"
          title={t('datasource.schema.refresh')}
          onClick={refreshAll}
        >
          <RefreshCw size={12} strokeWidth={1.9} />
        </button>
      </div>

      <div className="dbx__tree-body">
        {schemaQuery.isLoading ? (
          <p className="dbx__tree-empty">{t('datasource.schema.loading')}</p>
        ) : schemaQuery.isError ? (
          <p className="dbx__tree-empty is-danger">{errorText(schemaQuery.error)}</p>
        ) : grouped.length === 0 ? (
          <p className="dbx__tree-empty">
            {searching ? t('datasource.tables.noMatch', { keyword: keyword.trim() }) : t('datasource.schema.empty')}
          </p>
        ) : (
          <>
            {searching ? (
              <p className="dbx__tree-hint">
                {t('datasource.schema.matched', { visible: visible.length, total: tables.length })}
              </p>
            ) : null}
            {grouped.map(([schema, list]) => {
              const folded = collapsed.includes(schema) && !searching
              return (
                <div key={schema} className="dbx__schema">
                  <button
                    type="button"
                    className={folded ? 'dbx__schema-head' : 'dbx__schema-head is-open'}
                    onClick={() => toggle(schema)}
                    onContextMenu={event => {
                      event.preventDefault()
                      openMenu({ kind: 'schema', schema, x: event.clientX, y: event.clientY })
                    }}
                    title={folded ? t('datasource.schema.expand') : t('datasource.schema.collapse')}
                  >
                    {folded ? (
                      <ChevronRight size={11} strokeWidth={2.2} />
                    ) : (
                      <ChevronDown size={11} strokeWidth={2.2} />
                    )}
                    <Table2 size={11} strokeWidth={1.8} className="dbx__schema-icon" />
                    <span className="dbx__schema-name">
                      {schema === '默认' ? t('datasource.schema.defaultGroup') : schema}
                    </span>
                    <span className="dbx__schema-count">{list.length}</span>
                  </button>
                  {folded
                    ? null
                    : list.map(table => (
                        <TableNode
                          key={`${schema}.${table.name}`}
                          source={source.name}
                          schema={schema}
                          table={table}
                          onInsert={() => onInsert(table)}
                          onOpen={() => onOpenTable(table)}
                          onMenu={event => {
                            event.preventDefault()
                            openMenu({
                              kind: 'table',
                              table,
                              schema,
                              x: event.clientX,
                              y: event.clientY,
                            })
                          }}
                        />
                      ))}
                </div>
              )
            })}
          </>
        )}
      </div>

      {menu ? (
        <div
          className="dbx__ctx"
          style={{ left: menu.x, top: menu.y }}
          role="menu"
          onPointerDown={event => event.stopPropagation()}
        >
          {menu.kind === 'schema' ? (
            <>
              <button
                type="button"
                className="dbx__ctx-item"
                onClick={() => {
                  onBrowseTables?.(menu.schema === '默认' ? '' : menu.schema)
                  setMenu(null)
                }}
                disabled={!onBrowseTables}
              >
                <Table2 size={12} strokeWidth={1.9} />
                {t('datasource.tables.browse')}
              </button>
              <span className="dbx__ctx-sep" />
              <button
                type="button"
                className="dbx__ctx-item"
                onClick={() => {
                  const first = grouped.find(([name]) => name === menu.schema)?.[1][0]
                  if (first) onInsert(first)
                  setMenu(null)
                }}
                disabled={!grouped.find(([name]) => name === menu.schema)?.length}
              >
                <Play size={12} strokeWidth={1.9} />
                {t('datasource.query.new')}
              </button>
              <button
                type="button"
                className="dbx__ctx-item"
                onClick={() => {
                  togglePinned(menu.schema)
                  setMenu(null)
                }}
              >
                {pinned.includes(menu.schema) ? (
                  <PinOff size={12} strokeWidth={1.9} />
                ) : (
                  <Pin size={12} strokeWidth={1.9} />
                )}
                {pinned.includes(menu.schema) ? t('datasource.schema.unpin') : t('datasource.schema.pin')}
              </button>
              <span className="dbx__ctx-sep" />
              <button
                type="button"
                className="dbx__ctx-item"
                onClick={() => {
                  expandSchema(menu.schema)
                  setMenu(null)
                }}
              >
                <ChevronDown size={12} strokeWidth={1.9} />
                {t('datasource.schema.expandGroup')}
              </button>
              <button
                type="button"
                className="dbx__ctx-item"
                onClick={() => {
                  setCollapsed([menu.schema])
                  setMenu(null)
                }}
              >
                <ChevronRight size={12} strokeWidth={1.9} />
                {t('datasource.schema.collapseGroup')}
              </button>
              <span className="dbx__ctx-sep" />
              <button
                type="button"
                className="dbx__ctx-item"
                onClick={() => {
                  exportSchema(menu.schema)
                  setMenu(null)
                }}
              >
                <Download size={12} strokeWidth={1.9} />
                {t('datasource.schema.exportList')}
              </button>
              <button
                type="button"
                className="dbx__ctx-item"
                onClick={() => {
                  void navigator.clipboard
                    ?.writeText(menu.schema)
                    .then(() => toast.success(t('datasource.common.copied', { name: menu.schema })))
                    .catch(() => toast.error(t('datasource.common.copyFailed')))
                  setMenu(null)
                }}
              >
                <Copy size={12} strokeWidth={1.9} />
                {t('datasource.schema.copyGroup')}
              </button>
              <button
                type="button"
                className="dbx__ctx-item"
                onClick={() => {
                  focusSearch()
                  setMenu(null)
                }}
              >
                <Search size={12} strokeWidth={1.9} />
                {t('datasource.schema.filterMenu')}
              </button>
              <span className="dbx__ctx-sep" />
              <button
                type="button"
                className="dbx__ctx-item"
                onClick={() => {
                  setMenu(null)
                  refreshAll()
                }}
              >
                <RefreshCw size={12} strokeWidth={1.9} />
                {t('datasource.schema.refresh')}
              </button>
            </>
          ) : (
            <>
              <button
                type="button"
                className="dbx__ctx-item"
                onClick={() => {
                  onInsert(menu.table)
                  setMenu(null)
                }}
              >
                <Play size={12} strokeWidth={1.9} />
                {t('datasource.tables.queryData')}
              </button>
              <button
                type="button"
                className="dbx__ctx-item"
                onClick={() => {
                  onOpenTable(menu.table)
                  setMenu(null)
                }}
              >
                <Table2 size={12} strokeWidth={1.9} />
                {t('datasource.schema.viewTableInfo')}
              </button>
              <span className="dbx__ctx-sep" />
              <button
                type="button"
                className="dbx__ctx-item"
                onClick={() => {
                  const name = tableRef(menu.schema, menu.table)
                  void navigator.clipboard
                    ?.writeText(name)
                    .then(() => toast.success(t('datasource.common.copied', { name })))
                    .catch(() => toast.error(t('datasource.common.copyFailed')))
                  setMenu(null)
                }}
              >
                <Copy size={12} strokeWidth={1.9} />
                {t('datasource.schema.copyTableName')}
              </button>
              <button
                type="button"
                className="dbx__ctx-item"
                onClick={() => {
                  void copyDDL(menu.schema, menu.table)
                  setMenu(null)
                }}
              >
                <FileCode2 size={12} strokeWidth={1.9} />
                {t('datasource.tableInfo.copyDdl')}
              </button>
              <button
                type="button"
                className="dbx__ctx-item"
                onClick={() => {
                  void exportTableCSV(menu.schema, menu.table)
                  setMenu(null)
                }}
              >
                <Download size={12} strokeWidth={1.9} />
                {t('datasource.schema.exportRows')}
              </button>
              <span className="dbx__ctx-sep" />
              <button
                type="button"
                className="dbx__ctx-item"
                onClick={() => {
                  setMenu(null)
                  refreshAll()
                }}
              >
                <RefreshCw size={12} strokeWidth={1.9} />
                {t('datasource.schema.refresh')}
              </button>
            </>
          )}
        </div>
      ) : null}
    </>
  )
}

/** 字段索引标记：主键 / 唯一索引 / 普通索引，决定图标与配色 */
type ColumnMark = 'pk' | 'unique' | 'index'

/** 表节点：展开后按 dbx 的样式列出「字段 / 索引」两组 */
function TableNode({
  source,
  schema,
  table,
  onInsert,
  onOpen,
  onMenu,
}: {
  source: string
  schema: string
  table: SQLTable
  onInsert: () => void
  onOpen: () => void
  onMenu: (event: ReactMouseEvent) => void
}) {
  const { t } = useI18n()
  const [open, setOpen] = useState(false)
  /** 展开后哪一组是收起的：字段、索引分别记忆 */
  const [folded, setFolded] = useState<string[]>([])
  const tableKey = schema && schema !== '默认' ? `${schema}.${table.name}` : table.name
  const infoQuery = useQuery({
    queryKey: ['sql-table-info', source, tableKey],
    queryFn: () => api.sqlTable(source, tableKey),
    enabled: open && Boolean(source),
    staleTime: 60_000,
  })

  const columns = infoQuery.data?.columns ?? []
  const indexes = infoQuery.data?.indexes ?? []

  // 字段图标：索引信息比 information_schema 的 column_key 更全，
  // 主键优先，其次唯一索引，再普通索引，其余按普通字段渲染
  const marks = useMemo(() => {
    const map = new Map<string, ColumnMark>()
    for (const index of indexes) {
      const mark: ColumnMark = index.primary ? 'pk' : index.unique ? 'unique' : 'index'
      for (const column of index.columns) {
        const current = map.get(column)
        if (current === 'pk') continue
        if (current === 'unique' && mark === 'index') continue
        map.set(column, mark)
      }
    }
    for (const column of columns) {
      if (column.key === 'PK' && !map.has(column.name)) map.set(column.name, 'pk')
    }
    return map
  }, [columns, indexes])

  const toggleGroup = (group: string) =>
    setFolded(previous =>
      previous.includes(group) ? previous.filter(item => item !== group) : [...previous, group],
    )

  const renderColumn = (column: SQLField) => {
    const mark = marks.get(column.name)
    return (
      <div
        key={column.name}
        className="dbx__col"
        title={`${column.name} ${column.type}${column.comment ? ` · ${column.comment}` : ''}`}
      >
        {mark === 'pk' ? (
          <KeyRound size={11} strokeWidth={2} className="dbx__col-icon is-pk" />
        ) : mark === 'unique' ? (
          <Hash size={11} strokeWidth={2.4} className="dbx__col-icon is-unique" />
        ) : mark === 'index' ? (
          <Hash size={11} strokeWidth={2.4} className="dbx__col-icon is-index" />
        ) : (
          <AlignLeft size={11} strokeWidth={1.7} className="dbx__col-icon" />
        )}
        <span className="dbx__col-name">{column.name}</span>
        <span className="dbx__col-type">({column.type})</span>
        {column.nullable ? (
          <span className="dbx__col-null">{t('datasource.schema.nullable')}</span>
        ) : (
          <span className="dbx__col-null is-notnull">{t('datasource.schema.notNull')}</span>
        )}
        {column.comment ? <span className="dbx__col-comment">{column.comment}</span> : null}
      </div>
    )
  }

  const renderIndex = (index: SQLIndex) => (
    <div key={index.name} className="dbx__col" title={`${index.name} (${index.columns.join(', ')})`}>
      <KeyRound size={11} strokeWidth={2} className="dbx__col-icon is-pk" />
      <span className="dbx__col-name is-index-name">{index.name}</span>
      <span className="dbx__col-type">({index.columns.join(', ')})</span>
    </div>
  )

  return (
    <>
      <div className={open ? 'dbx__tree-row is-open' : 'dbx__tree-row'} onContextMenu={onMenu}>
        <button
          type="button"
          className="dbx__tree-toggle"
          onClick={() => setOpen(value => !value)}
          title={open ? t('datasource.schema.collapseFields') : t('datasource.schema.expandFields')}
        >
          {open ? <ChevronDown size={11} strokeWidth={2.2} /> : <ChevronRight size={11} strokeWidth={2.2} />}
        </button>
        {table.kind === 'view' ? (
          <Eye size={12} strokeWidth={1.7} className="dbx__tree-icon" />
        ) : (
          <Table2 size={12} strokeWidth={1.8} className="dbx__tree-icon" />
        )}
        <button
          type="button"
          className="dbx__tree-name"
          onClick={onOpen}
          title={t('datasource.schema.tableTitle', { key: tableKey, kind: table.kind })}
        >
          {table.name}
        </button>
        {table.comment ? (
          <span className="dbx__tree-comment" title={table.comment}>
            {table.comment}
          </span>
        ) : null}
        <button type="button" className="dbx__tree-query" onClick={onInsert} title={t('datasource.schema.insertSelect')}>
          <Play size={9} strokeWidth={2.6} />
          {t('datasource.tables.query')}
        </button>
      </div>
      {open ? (
        <div className="dbx__tree-cols">
          {infoQuery.isLoading ? (
            <p className="dbx__tree-empty">{t('datasource.schema.loadingFields')}</p>
          ) : infoQuery.isError ? (
            <p className="dbx__tree-empty is-danger">{errorText(infoQuery.error)}</p>
          ) : columns.length === 0 ? (
            <p className="dbx__tree-empty">{t('datasource.schema.noFields')}</p>
          ) : (
            <>
              <button
                type="button"
                className="dbx__col-group"
                onClick={() => toggleGroup('columns')}
                title={t('datasource.tableInfo.columns')}
              >
                {folded.includes('columns') ? (
                  <ChevronRight size={11} strokeWidth={2.2} />
                ) : (
                  <ChevronDown size={11} strokeWidth={2.2} />
                )}
                <List size={11} strokeWidth={1.9} className="dbx__col-group-icon" />
                <span className="dbx__col-group-name">{t('datasource.tableInfo.columns')}</span>
                <span className="dbx__col-group-count">{columns.length}</span>
              </button>
              {folded.includes('columns') ? null : columns.map(renderColumn)}

              <button
                type="button"
                className="dbx__col-group"
                onClick={() => toggleGroup('indexes')}
                title={t('datasource.tableInfo.indexes')}
              >
                {folded.includes('indexes') ? (
                  <ChevronRight size={11} strokeWidth={2.2} />
                ) : (
                  <ChevronDown size={11} strokeWidth={2.2} />
                )}
                <KeyRound size={11} strokeWidth={2.1} className="dbx__col-group-icon is-pk" />
                <span className="dbx__col-group-name">{t('datasource.tableInfo.indexes')}</span>
                <span className="dbx__col-group-count">{indexes.length}</span>
              </button>
              {folded.includes('indexes') ? null : indexes.map(renderIndex)}
            </>
          )}
        </div>
      ) : null}
    </>
  )
}
