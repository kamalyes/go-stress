import { Select } from '@/components/select'
import { useMemo, useRef, useState, type MouseEvent as ReactMouseEvent } from 'react'
import { Filter, Pencil, Search, X } from 'lucide-react'
import { toast } from 'sonner'
import { api, errorText, type SQLQueryResult } from '@/lib/api'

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
          toast.error('这一行没有主键值，不能按行更新')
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
      toast.error(`生成预览失败：${errorText(error)}`)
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
      toast.success(`已保存 ${preview.entries.length} 处修改`)
      setEdits({})
      setPreview(null)
      setEditMode(false)
      onSaved?.()
    } catch (error) {
      toast.error(`保存失败：${errorText(error)}`)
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
            placeholder="在当前结果里搜索"
          />
          {search ? (
            <button type="button" title="清空搜索" onClick={() => setSearch('')}>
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
          筛选{activeFilters > 0 ? ` · ${activeFilters}` : ''}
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
            title={`按主键 ${editTarget?.pkColumn} 更新单行`}
          >
            <Pencil size={11} strokeWidth={2} />
            {editMode ? '退出编辑' : '编辑'}
          </button>
        ) : null}
        {editEntries.length > 0 ? (
          <button type="button" className="dbw__grid-btn is-active" onClick={() => void previewEdits()}>
            预览保存 · {editEntries.length}
          </button>
        ) : null}
        <span className="dbw__grid-count">
          {filtered.length} / {rows.length} 行
        </span>
        <span className="dbw__grid-pager">
          <button type="button" disabled={current === 0} onClick={() => setPage(current - 1)}>
            上一页
          </button>
          <span>
            {current + 1} / {pageCount}
          </span>
          <button type="button" disabled={current >= pageCount - 1} onClick={() => setPage(current + 1)}>
            下一页
          </button>
          <Select value={pageSize} onChange={event => setPageSize(Number(event.target.value))}>
            {[50, 100, 200, 500].map(size => (
              <option key={size} value={size}>
                {size} 行/页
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
                        <option value="contains">含</option>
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
                        placeholder="筛选…"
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
                              ? '双击修改'
                              : 'NULL（双击看详情）'
                            : editMode && editable
                              ? '双击修改'
                              : `${cell.length > 200 ? cell.slice(0, 200) + '…' : cell}（双击看详情）`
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
        {view.length === 0 ? <p className="dbw__grid-empty">没有匹配的行，换个筛选条件试试</p> : null}
      </div>

      {detail ? (
        <div className="dbw__cell-detail" role="dialog" aria-label="单元格详情">
          <div className="dbw__cell-detail-head">
            <span>
              {columns[detail.col]?.name ?? '列'} · 第 {detail.row + 1} 行
              {columns[detail.col]?.type ? ` · ${columns[detail.col]?.type}` : ''}
            </span>
            <span className="dbw__cell-detail-actions">
              <button
                type="button"
                onClick={() => {
                  void navigator.clipboard
                    ?.writeText(detailValue ?? '')
                    .then(() => toast.success('已复制单元格内容'))
                    .catch(() => toast.error('复制失败'))
                }}
              >
                复制
              </button>
              <button type="button" title="关闭" onClick={() => setDetail(null)}>
                <X size={12} strokeWidth={2} />
              </button>
            </span>
          </div>
          <pre className="dbw__cell-detail-body">{detailValue === null ? 'NULL' : detailValue}</pre>
        </div>
      ) : null}

      {preview ? (
        <div className="dbw__write-preview" role="dialog" aria-label="保存前的 SQL 预览">
          <div className="dbw__write-preview-head">
            <span>将要执行的 SQL（{preview.statements.length} 条）</span>
            <button type="button" title="关闭" onClick={() => setPreview(null)}>
              <X size={12} strokeWidth={2} />
            </button>
          </div>
          <pre className="dbw__write-preview-body">{preview.statements.join('\n')}</pre>
          <div className="dbw__write-preview-foot">
            <button type="button" onClick={() => setPreview(null)}>
              取消
            </button>
            <button type="button" className="is-primary" disabled={saving} onClick={() => void applyEdits()}>
              {saving ? '保存中…' : '确认执行'}
            </button>
          </div>
        </div>
      ) : null}
    </div>
  )
}
