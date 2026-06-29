import { Select } from '@/components/select'
import { useMemo, useRef, useState, type MouseEvent as ReactMouseEvent } from 'react'
import { Filter, Pencil, Search, X } from 'lucide-react'
import { toast } from 'sonner'
import { api, errorText, type SQLQueryResult } from '@/lib/api'
import { useI18n } from '@/lib/i18n'

/** 每列默认最大展示宽度；拖宽后按用户设定 */
const DEFAULT_COL_WIDTH = 180

/** 内联编辑要定位到一行：表名 + 主键列，缺一个都不给改 */
interface EditTarget {
  table: string
  pkColumn: string
}

interface EditEntry {
  row: number
  col: number
  value: string | null
}

type SortDir = 'asc' | 'desc'

interface FilterState {
  op: 'contains' | 'equals' | 'not'
  value: string
}

interface SortState {
  index: number
  dir: SortDir
}

function compareCell(left: string | null, right: string | null, dir: SortDir): number {
  // NULL 永远排在最后：升序降序都不挡着看数据
  if (left === null && right === null) return 0
  if (left === null) return 1
  if (right === null) return -1
  const leftNumber = Number(left)
  const rightNumber = Number(right)
  let result = 0
  if (left.trim() !== '' && right.trim() !== '' && !Number.isNaN(leftNumber) && !Number.isNaN(rightNumber)) {
    result = leftNumber - rightNumber
  } else {
    result = left.localeCompare(right, 'zh-Hans-CN')
  }
  return dir === 'asc' ? result : -result
}

function matchFilter(value: string | null, filter: FilterState): boolean {
  const target = (value ?? '').toLowerCase()
  const keyword = filter.value.trim().toLowerCase()
  if (!keyword) return true
  if (filter.op === 'equals') return target === keyword
  if (filter.op === 'not') return target !== keyword
  return target.includes(keyword)
}

/**
 * 结果网格：排序、筛选、分页、列宽拖拽、单元格详情
 *
 * 参考 dbx 的 DataGrid：表头点一下排序、表头下方一行输入框做逐列筛选，
 * 单元格双击看完整值数据量按服务端上限（1000 行）在本地算，不引虚拟滚动
 */
export function ResultGrid({
  result,
  sourceName,
  editTarget,
  onSaved,
}: {
  result: SQLQueryResult
  sourceName: string
  editTarget?: EditTarget | null
  onSaved?: () => void
}) {
  const { t } = useI18n()
  const columns = result.columns ?? []
  const rows = useMemo(() => result.rows ?? [], [result.rows])

  const [search, setSearch] = useState('')
  const [filterOpen, setFilterOpen] = useState(false)
  const [filters, setFilters] = useState<Record<number, FilterState>>({})
  const [sort, setSort] = useState<SortState | null>(null)
  const [page, setPage] = useState(0)
  const [pageSize, setPageSize] = useState(100)
  const [widths, setWidths] = useState<Record<number, number>>({})
  const [detail, setDetail] = useState<{ row: number; col: number } | null>(null)
  const [editMode, setEditMode] = useState(false)
  const [editing, setEditing] = useState<{ row: number; col: number } | null>(null)
  const [draft, setDraft] = useState('')
  const [edits, setEdits] = useState<Record<string, EditEntry>>({})
  const [preview, setPreview] = useState<{ statements: string[]; entries: EditEntry[] } | null>(null)
  const [saving, setSaving] = useState(false)
  const resizing = useRef<{ index: number; startX: number; base: number } | null>(null)

  const filtered = useMemo(() => {
    const keyword = search.trim().toLowerCase()
    const active = Object.entries(filters).filter(([, filter]) => filter.value.trim() !== '')
    return rows.filter(row => {
      if (keyword && !row.some(cell => (cell ?? '').toLowerCase().includes(keyword))) return false
      return active.every(([index, filter]) => matchFilter(row[Number(index)] ?? null, filter))
    })
  }, [filters, rows, search])

  const sorted = useMemo(() => {
    if (!sort) return filtered
    return [...filtered].sort((left, right) =>
      compareCell(left[sort.index] ?? null, right[sort.index] ?? null, sort.dir),
    )
  }, [filtered, sort])

  const pageCount = Math.max(1, Math.ceil(sorted.length / pageSize))
  const current = Math.min(page, pageCount - 1)
  const view = sorted.slice(current * pageSize, current * pageSize + pageSize)
  const activeFilters = Object.values(filters).filter(filter => filter.value.trim() !== '').length

  const toggleSort = (index: number) => {
    setSort(previous => {
      if (!previous || previous.index !== index) return { index, dir: 'asc' }
      if (previous.dir === 'asc') return { index, dir: 'desc' }
      return null
    })
  }

  const startResize = (event: ReactMouseEvent, index: number) => {
    event.preventDefault()
    event.stopPropagation()
    const base = widths[index] ?? DEFAULT_COL_WIDTH
    resizing.current = { index, startX: event.clientX, base }
    const onMove = (moveEvent: MouseEvent) => {
      const state = resizing.current
      if (!state) return
      const next = Math.max(64, state.base + (moveEvent.clientX - state.startX))
      setWidths(previous => ({ ...previous, [state.index]: next }))
    }
    const onUp = () => {
      resizing.current = null
      window.removeEventListener('mousemove', onMove)
      window.removeEventListener('mouseup', onUp)
    }
    window.addEventListener('mousemove', onMove)
    window.addEventListener('mouseup', onUp)
  }

  const detailValue =
    detail && rows[detail.row] ? (rows[detail.row][detail.col] ?? null) : null

  // 内联编辑：只有结果来自单表、且主键列在结果里时才允许
  const pkIndex = editTarget ? columns.findIndex(column => column.name === editTarget.pkColumn) : -1
  const editable = Boolean(editTarget) && pkIndex >= 0
  const editEntries = Object.values(edits)

  const commitEdit = () => {
    if (!editing) return
    const original = rows[editing.row]?.[editing.col] ?? null
    const next = draft === '' ? null : draft
    setEdits(previous => {
      const copy = { ...previous }
      const key = `${editing.row}:${editing.col}`
      if (original === next) delete copy[key]
      else copy[key] = { row: editing.row, col: editing.col, value: next }
      return copy
    })
    setEditing(null)
  }

  const previewEdits = async () => {
    if (!editTarget || !editable || editEntries.length === 0) return
    try {
      const statements: string[] = []
      for (const entry of editEntries) {
        const pk = rows[entry.row]?.[pkIndex]
        if (pk === null || pk === undefined) {
          toast.error(t('datasource.grid.noPk'))
          return
        }
        const data = await api.sqlUpdateRow(sourceName, {
          table: editTarget.table,
          pk_column: editTarget.pkColumn,
          pk_value: pk,
          changes: { [columns[entry.col].name]: entry.value },
          dry_run: true,
        })
        statements.push(...(data.statements ?? []))
      }
      setPreview({ statements, entries: editEntries })
    } catch (error) {
      toast.error(t('datasource.grid.previewFailed', { error: errorText(error) }))
    }
  }

  const applyEdits = async () => {
    if (!editTarget || !preview) return
    setSaving(true)
    try {
      for (const entry of preview.entries) {
        const pk = rows[entry.row]?.[pkIndex]
        await api.sqlUpdateRow(sourceName, {
          table: editTarget.table,
          pk_column: editTarget.pkColumn,
          pk_value: pk ?? '',
          changes: { [columns[entry.col].name]: entry.value },
        })
      }
      toast.success(t('datasource.grid.saved', { count: preview.entries.length }))
      setEdits({})
      setPreview(null)
      setEditMode(false)
      onSaved?.()
    } catch (error) {
      toast.error(t('datasource.common.saveFailed', { error: errorText(error) }))
    } finally {
      setSaving(false)
    }
  }

  return (
    <div className="dbw__grid-panel">
      <div className="dbw__grid-toolbar">
        <div className="dbw__grid-search">
          <Search size={11} strokeWidth={2} />
          <input
            value={search}
            onChange={event => {
              setSearch(event.target.value)
              setPage(0)
            }}
            placeholder={t('datasource.grid.searchPlaceholder')}
          />
          {search ? (
            <button type="button" title={t('datasource.grid.clearSearch')} onClick={() => setSearch('')}>
              <X size={11} strokeWidth={2} />
            </button>
          ) : null}
        </div>
        <button
          type="button"
          className={filterOpen || activeFilters > 0 ? 'dbw__grid-btn is-active' : 'dbw__grid-btn'}
          onClick={() => setFilterOpen(value => !value)}
        >
          <Filter size={11} strokeWidth={2} />
          {activeFilters > 0 ? t('datasource.grid.filterCount', { count: activeFilters }) : t('datasource.grid.filter')}
        </button>
        {editable ? (
          <button
            type="button"
            className={editMode ? 'dbw__grid-btn is-active' : 'dbw__grid-btn'}
            onClick={() => {
              setEditMode(value => !value)
              setEdits({})
              setEditing(null)
            }}
            title={t('datasource.grid.editHint', { pk: editTarget?.pkColumn ?? '' })}
          >
            <Pencil size={11} strokeWidth={2} />
            {editMode ? t('datasource.grid.exitEdit') : t('datasource.grid.edit')}
          </button>
        ) : null}
        {editEntries.length > 0 ? (
          <button type="button" className="dbw__grid-btn is-active" onClick={() => void previewEdits()}>
            {t('datasource.grid.preview', { count: editEntries.length })}
          </button>
        ) : null}
        <span className="dbw__grid-count">
          {t('datasource.grid.count', { filtered: filtered.length, total: rows.length })}
        </span>
        <span className="dbw__grid-pager">
          <button type="button" disabled={current === 0} onClick={() => setPage(current - 1)}>
            {t('datasource.grid.prevPage')}
          </button>
          <span>
            {current + 1} / {pageCount}
          </span>
          <button type="button" disabled={current >= pageCount - 1} onClick={() => setPage(current + 1)}>
            {t('datasource.grid.nextPage')}
          </button>
          <Select value={pageSize} onChange={event => setPageSize(Number(event.target.value))}>
            {[50, 100, 200, 500].map(size => (
              <option key={size} value={size}>
                {t('datasource.grid.pageSize', { count: size })}
              </option>
            ))}
          </Select>
        </span>
      </div>

      <div className="dbw__grid-scroll">
        <table className="dbw__grid">
          <thead>
            <tr>
              <th className="dbw__grid-num">#</th>
              {columns.map((column, index) => (
                <th
                  key={column.name}
                  title={column.type}
                  style={{ width: widths[index] ?? DEFAULT_COL_WIDTH, minWidth: widths[index] ?? DEFAULT_COL_WIDTH }}
                  onClick={() => toggleSort(index)}
                >
                  <span className="dbw__grid-head">
                    <span className="dbw__grid-head-name">
                      {column.name}
                      {column.type ? <span className="dbw__grid-type">{column.type}</span> : null}
                    </span>
                    {sort?.index === index ? (
                      <span className="dbw__grid-sort">{sort.dir === 'asc' ? '↑' : '↓'}</span>
                    ) : null}
                  </span>
                  <span
                    className="dbw__col-resizer"
                    onMouseDown={event => startResize(event, index)}
                    onClick={event => event.stopPropagation()}
                  />
                </th>
              ))}
            </tr>
            {filterOpen ? (
              <tr className="dbw__filter-row">
                <th className="dbw__grid-num" />
                {columns.map((column, index) => (
                  <th key={column.name}>
                    <span className="dbw__filter-cell">
                      <Select
                        value={filters[index]?.op ?? 'contains'}
                        onChange={event => {
                          const op = event.target.value as FilterState['op']
                          setFilters(previous => ({
                            ...previous,
                            [index]: { op, value: previous[index]?.value ?? '' },
                          }))
                          setPage(0)
                        }}
                      >
                        <option value="contains">{t('datasource.grid.op.contains')}</option>
                        <option value="equals">=</option>
                        <option value="not">≠</option>
                      </Select>
                      <input
                        value={filters[index]?.value ?? ''}
                        onChange={event => {
                          const value = event.target.value
                          setFilters(previous => ({
                            ...previous,
                            [index]: { op: previous[index]?.op ?? 'contains', value },
                          }))
                          setPage(0)
                        }}
                        placeholder={t('datasource.grid.filterPlaceholder')}
                      />
                    </span>
                  </th>
                ))}
              </tr>
            ) : null}
          </thead>
          <tbody>
            {view.map((row, rowIndex) => {
              const absolute = current * pageSize + rowIndex
              return (
                <tr key={absolute}>
                  <td className="dbw__grid-num">{absolute + 1}</td>
                  {row.map((cell, cellIndex) => {
                    const editingThis = editing?.row === absolute && editing.col === cellIndex
                    const pending = edits[`${absolute}:${cellIndex}`]
                    const display = pending ? pending.value : cell
                    return (
                      <td
                        key={cellIndex}
                        className={pending ? 'is-edited' : undefined}
                        style={{
                          width: widths[cellIndex] ?? DEFAULT_COL_WIDTH,
                          minWidth: widths[cellIndex] ?? DEFAULT_COL_WIDTH,
                        }}
                        onDoubleClick={() => {
                          if (editMode && editable) {
                            setEditing({ row: absolute, col: cellIndex })
                            setDraft(display ?? '')
                            return
                          }
                          setDetail({ row: absolute, col: cellIndex })
                        }}
                        title={
                          cell === null
                            ? editMode && editable
                              ? t('datasource.grid.dblEdit')
                              : t('datasource.grid.nullDetail')
                            : editMode && editable
                              ? t('datasource.grid.dblEdit')
                              : t('datasource.grid.cellDetailHint', {
                                  text: cell.length > 200 ? cell.slice(0, 200) + '…' : cell,
                                })
                        }
                      >
                        {editingThis ? (
                          <input
                            autoFocus
                            className="dbw__cell-input"
                            value={draft}
                            onChange={event => setDraft(event.target.value)}
                            onBlur={commitEdit}
                            onKeyDown={event => {
                              if (event.key === 'Enter') {
                                event.preventDefault()
                                commitEdit()
                              }
                              if (event.key === 'Escape') {
                                event.preventDefault()
                                setEditing(null)
                              }
                            }}
                          />
                        ) : display === null || display === undefined ? (
                          <span className="dbw__null">NULL</span>
                        ) : (
                          <span className="dbw__cell">{display}</span>
                        )}
                      </td>
                    )
                  })}
                </tr>
              )
            })}
          </tbody>
        </table>
        {view.length === 0 ? <p className="dbw__grid-empty">{t('datasource.grid.empty')}</p> : null}
      </div>

      {detail ? (
        <div className="dbw__cell-detail" role="dialog" aria-label={t('datasource.grid.detailAria')}>
          <div className="dbw__cell-detail-head">
            <span>
              {t('datasource.grid.detailHead', {
                column: columns[detail.col]?.name ?? t('datasource.grid.column'),
                row: detail.row + 1,
              })}
              {columns[detail.col]?.type ? ` · ${columns[detail.col]?.type}` : ''}
            </span>
            <span className="dbw__cell-detail-actions">
              <button
                type="button"
                onClick={() => {
                  void navigator.clipboard
                    ?.writeText(detailValue ?? '')
                    .then(() => toast.success(t('datasource.grid.copied')))
                    .catch(() => toast.error(t('datasource.common.copyFailed')))
                }}
              >
                {t('datasource.common.copy')}
              </button>
              <button type="button" title={t('datasource.common.close')} onClick={() => setDetail(null)}>
                <X size={12} strokeWidth={2} />
              </button>
            </span>
          </div>
          <pre className="dbw__cell-detail-body">{detailValue === null ? 'NULL' : detailValue}</pre>
        </div>
      ) : null}

      {preview ? (
        <div className="dbw__write-preview" role="dialog" aria-label={t('datasource.grid.previewAria')}>
          <div className="dbw__write-preview-head">
            <span>{t('datasource.grid.previewHead', { count: preview.statements.length })}</span>
            <button type="button" title={t('datasource.common.close')} onClick={() => setPreview(null)}>
              <X size={12} strokeWidth={2} />
            </button>
          </div>
          <pre className="dbw__write-preview-body">{preview.statements.join('\n')}</pre>
          <div className="dbw__write-preview-foot">
            <button type="button" onClick={() => setPreview(null)}>
              {t('datasource.common.cancel')}
            </button>
            <button type="button" className="is-primary" disabled={saving} onClick={() => void applyEdits()}>
              {saving ? t('datasource.common.saving') : t('datasource.grid.confirmRun')}
            </button>
          </div>
        </div>
      ) : null}
    </div>
  )
}
