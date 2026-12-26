/**
 * 用例表格
 *
 * 列顺序对齐 MeterSphere 的用例列表，但只留接口用例关心的信息：
 * 名称、目录、来源/标签、最近执行、更新时间；整行可点开抽屉，操作收在行尾。
 * 支持勾选后批量移动目录 / 批量删除，列出栏可按需隐藏并记住选择
 */
import { Select } from '@/components/select'
import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import { IconFileCode, IconLayoutGrid, IconSettings, IconTrash } from '@tabler/icons-react'
import clsx from 'clsx'
import { FloatingPanel } from '@/components/floating-panel'
import { EmptyState, TableSkeleton } from '@/components/ui'
import type { CaseItem, Folder } from '@/lib/api'
import { formatTimeAgo } from '@/lib/format'
import { useI18n } from '@/lib/i18n'

const PAGE_SIZE_OPTIONS = [12, 20, 50, 100]
const PAGE_SIZE_STORAGE_KEY = 'go-stress.case-page-size'
const COLUMN_STORAGE_KEY = 'go-stress.case-columns'
const DENSITY_STORAGE_KEY = 'go-stress.case-density'

type Density = 'comfortable' | 'compact'

function loadDensity(): Density {
  try {
    return localStorage.getItem(DENSITY_STORAGE_KEY) === 'compact' ? 'compact' : 'comfortable'
  } catch {
    return 'comfortable'
  }
}

/** 最近执行结果配色 */
/** 后端以中文枚举存执行结论，展示时按当前语言翻译 */
function execLabel(result: string | undefined, t: (key: string) => string): string {
  switch (result) {
    case '通过':
      return t('cases.table.exec.pass')
    case '失败':
      return t('cases.table.exec.fail')
    case '阻塞':
      return t('cases.table.exec.blocked')
    default:
      return t('cases.table.notExecuted')
  }
}

function execClass(result?: string): string {
  switch (result) {
    case '通过':
      return 'badge badge-good'
    case '失败':
      return 'badge badge-bad'
    case '阻塞':
      return 'badge badge-warn'
    default:
      return 'badge badge-muted'
  }
}

/** 可隐藏的列：名称与操作始终保留 */
interface ColumnState {
  protocol: boolean
  method: boolean
  path: boolean
  apiCount: boolean
  folder: boolean
  tags: boolean
  lastRun: boolean
  updatedAt: boolean
}

const DEFAULT_COLUMNS: ColumnState = {
  protocol: true,
  method: true,
  path: true,
  apiCount: true,
  folder: false,
  tags: true,
  lastRun: true,
  // 默认隐藏：已有「最近执行」，再多一列会把表格挤出横向滚动、被操作列盖住
  updatedAt: false,
}

const COLUMN_LABELS: Array<{ key: keyof ColumnState; labelKey: string }> = [
  { key: 'protocol', labelKey: 'cases.table.col.protocol' },
  { key: 'method', labelKey: 'cases.table.col.method' },
  { key: 'path', labelKey: 'cases.table.col.path' },
  { key: 'apiCount', labelKey: 'cases.table.col.apiCount' },
  { key: 'folder', labelKey: 'cases.table.col.folder' },
  { key: 'tags', labelKey: 'cases.table.col.tags' },
  { key: 'lastRun', labelKey: 'cases.table.col.lastRun' },
  { key: 'updatedAt', labelKey: 'cases.table.col.updatedAt' },
]

/** 列设置存本地：换页回来仍保持上次的浏览习惯 */
function loadColumns(): ColumnState {
  try {
    const raw = localStorage.getItem(COLUMN_STORAGE_KEY)
    if (!raw) return DEFAULT_COLUMNS
    return { ...DEFAULT_COLUMNS, ...(JSON.parse(raw) as Partial<ColumnState>) }
  } catch {
    return DEFAULT_COLUMNS
  }
}

/** 页大小同样记住：常翻长列表的人不必每次重设 */
function loadPageSize(): number {
  try {
    const raw = Number(localStorage.getItem(PAGE_SIZE_STORAGE_KEY))
    return PAGE_SIZE_OPTIONS.includes(raw) ? raw : PAGE_SIZE_OPTIONS[0]
  } catch {
    return PAGE_SIZE_OPTIONS[0]
  }
}

interface CaseTableProps {
  cases: CaseItem[]
  folders: Folder[]
  selectedId: string | null
  loading: boolean
  /** 当前目录范围为空时的提示语 */
  emptyHint: string
  /** 用例库完全为空时的起步路径（有用例但筛选为空时不显示） */
  emptyActions?: ReactNode
  onOpen: (item: CaseItem) => void
  onDelete: (item: CaseItem) => void
  onBatchDelete: (ids: string[]) => void
  onBatchMove: (ids: string[], folderId: string) => void
}

export function CaseTable({
  cases,
  folders,
  selectedId,
  loading,
  emptyHint,
  emptyActions,
  onOpen,
  onDelete,
  onBatchDelete,
  onBatchMove,
}: CaseTableProps) {
  const { t } = useI18n()
  const [page, setPage] = useState(1)
  const [checked, setChecked] = useState<Set<string>>(new Set())
  const [columns, setColumns] = useState<ColumnState>(loadColumns)
  const [pageSize, setPageSize] = useState<number>(loadPageSize)
  // 更新时间排序：默认最新在前，点表头切换
  const [sortDesc, setSortDesc] = useState(true)
  const [jumpText, setJumpText] = useState('')
  const [columnOpen, setColumnOpen] = useState(false)
  const columnTriggerRef = useRef<HTMLButtonElement>(null)
  const [density, setDensity] = useState<Density>(loadDensity)

  useEffect(() => {
    try {
      localStorage.setItem(DENSITY_STORAGE_KEY, density)
    } catch {
      // 隐私模式下不可写：本次会话内仍然生效
    }
  }, [density])

  const visibleColumnCount = COLUMN_LABELS.filter(item => columns[item.key]).length

  const folderById = useMemo(() => new Map(folders.map(folder => [folder.id, folder])), [folders])

  const sorted = useMemo(() => {
    const list = [...cases]
    list.sort((left, right) => {
      const leftAt = new Date(left.updated_at || left.created_at).getTime()
      const rightAt = new Date(right.updated_at || right.created_at).getTime()
      return sortDesc ? rightAt - leftAt : leftAt - rightAt
    })
    return list
  }, [cases, sortDesc])

  const pageCount = Math.max(1, Math.ceil(sorted.length / pageSize))
  const currentPage = Math.min(page, pageCount)
  const paged = sorted.slice((currentPage - 1) * pageSize, currentPage * pageSize)

  // 页大小存本地，与列设置一致
  useEffect(() => {
    try {
      localStorage.setItem(PAGE_SIZE_STORAGE_KEY, String(pageSize))
    } catch {
      // 隐私模式下不可写：本次会话内仍然生效
    }
  }, [pageSize])

  // 用例被删或被搜索条件过滤掉后，把选中项同步裁掉，避免批量操作打到看不见的行
  useEffect(() => {
    const visible = new Set(cases.map(item => item.id))
    setChecked(previous => {
      const next = new Set([...previous].filter(id => visible.has(id)))
      return next.size === previous.size ? previous : next
    })
  }, [cases])

  useEffect(() => {
    try {
      localStorage.setItem(COLUMN_STORAGE_KEY, JSON.stringify(columns))
    } catch {
      // 隐私模式下 localStorage 不可写：列设置退化为本次会话有效
    }
  }, [columns])

  const folderLabel = (item: CaseItem) => {
    if (item.folder_id) {
      const folder = folderById.get(item.folder_id)
      if (folder) return folder.path
    }
    return item.folder || t('cases.table.ungrouped')
  }

  const pageIds = paged.map(item => item.id)
  const allChecked = pageIds.length > 0 && pageIds.every(id => checked.has(id))

  const togglePage = () => {
    setChecked(previous => {
      const next = new Set(previous)
      if (allChecked) {
        pageIds.forEach(id => next.delete(id))
      } else {
        pageIds.forEach(id => next.add(id))
      }
      return next
    })
  }

  const toggleOne = (id: string) => {
    setChecked(previous => {
      const next = new Set(previous)
      if (next.has(id)) next.delete(id)
      else next.add(id)
      return next
    })
  }

  if (loading && cases.length === 0) {
    return (
      <div className="min-h-0 flex-1 overflow-auto">
        <TableSkeleton rows={6} />
      </div>
    )
  }

  if (cases.length === 0) {
    return (
      <div className="grid min-h-0 flex-1 place-items-center p-6">
        <EmptyState icon="⌘" title={t('cases.table.emptyTitle')} hint={emptyHint} action={emptyActions} />
      </div>
    )
  }

  return (
    <>
      {/* 批量操作：只在勾选后出现 */}
      {checked.size > 0 ? (
        <div className="flex flex-wrap items-center gap-2 border-b border-border bg-primary-soft/40 px-4 py-1.5 text-xs">
            <span className="text-muted-fg">{t('cases.table.selectedCount', { count: checked.size })}</span>
            <Select
              className="input h-7 w-40"
              value=""
              onChange={event => {
                const value = event.target.value
                if (!value) return
                onBatchMove([...checked], value === '__none__' ? '' : value)
                setChecked(new Set())
                event.target.value = ''
              }}
            >
              <option value="">{t('cases.table.moveToFolder')}</option>
              <option value="__none__">{t('cases.table.ungrouped')}</option>
              {folders.map(folder => (
                <option key={folder.id} value={folder.id}>
                  {folder.path}
                </option>
              ))}
            </Select>
            <button
              type="button"
              className="btn btn-xs btn-danger"
              onClick={() => onBatchDelete([...checked])}
            >
              <IconTrash size={12} stroke={1.8} /> {t('cases.table.batchDelete')}
            </button>
            <button type="button" className="btn btn-xs btn-ghost" onClick={() => setChecked(new Set())}>
              {t('cases.table.clearSelection')}
            </button>
        </div>
      ) : null}

      <div className="min-h-0 flex-1 overflow-auto">
        <table className={clsx('gs-table', density === 'compact' && 'is-compact')}>
          <thead>
            <tr>
              <th style={{ width: '3%' }}>
                <input type="checkbox" checked={allChecked} onChange={togglePage} title={t('cases.table.selectPage')} />
              </th>
              <th style={{ width: columns.folder || columns.tags ? '20%' : '30%' }}>{t('cases.table.col.name')}</th>
              {columns.protocol ? <th style={{ width: '6%' }}>{t('cases.table.col.protocol')}</th> : null}
              {columns.method ? <th style={{ width: '7%' }}>{t('cases.table.col.method')}</th> : null}
              {columns.path ? <th style={{ width: '13%' }}>{t('cases.table.col.path')}</th> : null}
              {columns.apiCount ? <th style={{ width: '6%' }} className="cell-num">{t('cases.table.col.apiCount')}</th> : null}
              {columns.folder ? <th style={{ width: '14%' }}>{t('cases.table.col.folder')}</th> : null}
              {columns.tags ? <th style={{ width: '12%' }}>{t('cases.table.col.tags')}</th> : null}
              {columns.lastRun ? <th style={{ width: '10%' }}>{t('cases.table.col.lastRun')}</th> : null}
              {columns.updatedAt ? (
                <th style={{ width: '11%' }}>
                  <button
                    type="button"
                    className="inline-flex items-center gap-1"
                    title={t('cases.table.sortByUpdated')}
                    onClick={() => setSortDesc(previous => !previous)}
                  >
                    {t('cases.table.col.updatedAt')} {sortDesc ? '↓' : '↑'}
                  </button>
                </th>
              ) : null}
              <th style={{ width: '12%' }} className="cell-actions">
                <span className="inline-flex items-center gap-1">
                  {t('cases.table.col.actions')}
                  <button
                    ref={columnTriggerRef}
                    type="button"
                    className={clsx('btn btn-xs btn-ghost px-1', columnOpen && 'btn-primary')}
                    aria-haspopup="menu"
                    aria-expanded={columnOpen}
                    title={t('cases.table.columnSettings', { visible: visibleColumnCount, total: COLUMN_LABELS.length })}
                    onClick={() => setColumnOpen(previous => !previous)}
                  >
                    <IconSettings size={12} stroke={1.8} />
                  </button>
                </span>
                <FloatingPanel
                  anchorRef={columnTriggerRef}
                  open={columnOpen}
                  onClose={() => setColumnOpen(false)}
                  align="end"
                  width={252}
                >
                  <div className="column-menu-head">
                    <span>{t('cases.table.showColumns')}</span>
                    <button type="button" onClick={() => setColumns(DEFAULT_COLUMNS)}>
                      {t('cases.table.restoreDefaults')}
                    </button>
                  </div>
                  <div className="column-menu-grid">
                    {COLUMN_LABELS.map(item => (
                      <label key={item.key} className="column-menu-check">
                        <input
                          type="checkbox"
                          checked={columns[item.key]}
                          onChange={event =>
                            setColumns(previous => ({ ...previous, [item.key]: event.target.checked }))
                          }
                        />
                        {t(item.labelKey)}
                      </label>
                    ))}
                  </div>
                  <div className="column-menu-divider" />
                  <div className="column-menu-row">
                    <span>{t('cases.table.density')}</span>
                    <div className="segmented">
                      {(['comfortable', 'compact'] as Density[]).map(value => (
                        <button
                          key={value}
                          type="button"
                          className={clsx(density === value && 'is-active')}
                          onClick={() => setDensity(value)}
                        >
                          {value === 'comfortable' ? t('cases.table.densityComfortable') : t('cases.table.densityCompact')}
                        </button>
                      ))}
                    </div>
                  </div>
                </FloatingPanel>
              </th>
            </tr>
          </thead>
          <tbody>
            {paged.map(item => (
              <tr
                key={item.id}
                className={clsx(
                  'is-clickable',
                  item.id === selectedId && 'bg-muted',
                  checked.has(item.id) && 'bg-muted',
                )}
                title={t('cases.table.openWorkbench')}
                onClick={() => onOpen(item)}
              >
                <td onClick={event => event.stopPropagation()}>
                  <input
                    type="checkbox"
                    checked={checked.has(item.id)}
                    onChange={() => toggleOne(item.id)}
                    title={t('cases.table.selectCase')}
                  />
                </td>
                <td>
                  <div className="flex min-w-0 items-center gap-2">
                    <IconFileCode size={15} stroke={1.7} className="shrink-0 text-subtle" />
                    <span className="truncate font-medium">{item.name}</span>
                    <span className="badge badge-muted shrink-0">{item.format}</span>
                  </div>
                  <div className="mt-0.5 truncate text-[11px] text-subtle">
                    {item.entry}
                    {item.last_run_at ? t('cases.table.lastRunAgo', { time: formatTimeAgo(item.last_run_at) }) : ''}
                  </div>
                </td>
                {columns.protocol ? (
                  <td className="cell-muted">
                    <span className="badge badge-muted">{item.protocol || 'http'}</span>
                  </td>
                ) : null}
                {columns.method ? (
                  <td className="font-mono text-[11px] text-muted-fg">{item.method || '—'}</td>
                ) : null}
                {columns.path ? (
                  <td className="max-w-[220px] truncate font-mono text-[11px] text-muted-fg" title={item.path}>
                    {item.path || '—'}
                    {(item.api_count ?? 0) > 1 ? (
                      <span className="ml-1 text-subtle" title={t('cases.table.moreApis')}>
                        +{(item.api_count ?? 0) - 1}
                      </span>
                    ) : null}
                  </td>
                ) : null}
                {columns.apiCount ? (
                  <td className="cell-num text-[11px] text-muted-fg">{item.api_count ?? '—'}</td>
                ) : null}
                {columns.folder ? (
                  <td className="cell-muted">
                    <span className="truncate">{folderLabel(item)}</span>
                  </td>
                ) : null}
                {columns.tags ? (
                  <td>
                    <div className="flex flex-wrap items-center gap-1">
                      <span className="badge badge-muted">{item.source}</span>
                      {(item.tags ?? []).slice(0, 1).map(tag => (
                        <span key={tag} className="badge badge-info">
                          {tag}
                        </span>
                      ))}
                      {(item.tags?.length ?? 0) > 1 ? (
                        <span className="text-[11px] text-subtle">+{(item.tags?.length ?? 0) - 1}</span>
                      ) : null}
                    </div>
                  </td>
                ) : null}
                {columns.lastRun ? (
                  <td>
                    <span className={execClass(item.last_execute_result)}>
                      {execLabel(item.last_execute_result, t)}
                    </span>
                  </td>
                ) : null}
                {columns.updatedAt ? <td className="cell-muted whitespace-nowrap">{formatTimeAgo(item.updated_at)}</td> : null}
                <td className="cell-actions">
                  <span className="cell-actions-inner">
                    <button
                      type="button"
                      className="btn btn-xs"
                      title={t('cases.table.openWorkbenchHint')}
                      onClick={event => {
                        event.stopPropagation()
                        onOpen(item)
                      }}
                    >
                      <IconLayoutGrid size={13} stroke={1.8} /> {t('cases.table.compose')}
                    </button>
                    <button
                      type="button"
                      className="btn btn-xs btn-danger"
                      title={t('cases.table.deleteCase')}
                      onClick={event => {
                        event.stopPropagation()
                        onDelete(item)
                      }}
                    >
                      <IconTrash size={13} stroke={1.8} />
                    </button>
                  </span>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>

      <div className="flex flex-wrap items-center justify-between gap-2 border-t border-border px-4 py-2 text-xs text-muted-fg">
        <span>
          {t('cases.table.total', { count: cases.length })}
          {pageCount > 1 ? t('cases.table.pageInfo', { page: currentPage, pages: pageCount }) : ''}
          {checked.size > 0 ? t('cases.table.selectedSuffix', { count: checked.size }) : ''}
        </span>
        <span className="flex flex-wrap items-center gap-2">
          <label className="flex items-center gap-1">
            {t('cases.table.perPage')}
            <Select
              className="input h-7 w-[92px]"
              value={pageSize}
              onChange={event => {
                setPageSize(Number(event.target.value))
                setPage(1)
              }}
            >
              {PAGE_SIZE_OPTIONS.map(size => (
                <option key={size} value={size}>
                  {size}
                </option>
              ))}
            </Select>
            {t('cases.table.perPageUnit')}
          </label>
          {pageCount > 1 ? (
            <>
              <button
                type="button"
                className="btn btn-xs"
                disabled={currentPage <= 1}
                onClick={() => setPage(currentPage - 1)}
              >
                {t('cases.table.prevPage')}
              </button>
              <span className="flex items-center gap-1">
                {t('cases.table.jumpTo')}
                <input
                  className="input h-7 w-14 text-center"
                  value={jumpText}
                  inputMode="numeric"
                  placeholder={String(currentPage)}
                  onChange={event => setJumpText(event.target.value)}
                  onKeyDown={event => {
                    if (event.key !== 'Enter') return
                    const target = Number(jumpText)
                    if (Number.isFinite(target) && target >= 1) {
                      setPage(Math.min(pageCount, Math.max(1, Math.trunc(target))))
                      setJumpText('')
                    }
                  }}
                />
                {t('cases.table.pageUnit')}
              </span>
              <button
                type="button"
                className="btn btn-xs"
                disabled={currentPage >= pageCount}
                onClick={() => setPage(currentPage + 1)}
              >
                {t('cases.table.nextPage')}
              </button>
            </>
          ) : null}
        </span>
      </div>
    </>
  )
}
