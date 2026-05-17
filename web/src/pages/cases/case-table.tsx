/**
 * 用例表格
 *
 * 列顺序对齐 MeterSphere 的用例列表，但只留接口用例关心的信息：
 * 名称、目录、来源/标签、最近执行、更新时间；整行可点开抽屉，操作收在行尾。
 * 支持勾选后批量移动目录 / 批量删除，列出栏可按需隐藏并记住选择
 */
import { Select } from '@/components/select'
import { useEffect, useMemo, useRef, useState } from 'react'
import { IconFileCode, IconLayoutGrid, IconSettings, IconTrash } from '@tabler/icons-react'
import clsx from 'clsx'
import { FloatingPanel } from '@/components/floating-panel'
import { EmptyState, TableSkeleton } from '@/components/ui'
import type { CaseItem, Folder } from '@/lib/api'
import { formatTimeAgo } from '@/lib/format'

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
  updatedAt: true,
}

const COLUMN_LABELS: Array<{ key: keyof ColumnState; label: string }> = [
  { key: 'protocol', label: '协议' },
  { key: 'method', label: '方法' },
  { key: 'path', label: '路径' },
  { key: 'apiCount', label: '接口数' },
  { key: 'folder', label: '目录' },
  { key: 'tags', label: '标签' },
  { key: 'lastRun', label: '最近执行' },
  { key: 'updatedAt', label: '更新时间' },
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
  onOpen,
  onDelete,
  onBatchDelete,
  onBatchMove,
}: CaseTableProps) {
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
    return item.folder || '未分组'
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
        <EmptyState icon="⌘" title="这里还没有用例" hint={emptyHint} />
      </div>
    )
  }

  return (
    <>
      {/* 批量操作与列设置：不选中时只留列设置，避免工具条被禁用按钮占满 */}
      <div className="flex flex-wrap items-center gap-2 border-b border-border px-4 py-1.5 text-xs">
        {checked.size > 0 ? (
          <>
            <span className="text-muted-fg">已选 {checked.size} 项</span>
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
              <option value="">移动到目录…</option>
              <option value="__none__">未分组</option>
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
              <IconTrash size={12} stroke={1.8} /> 批量删除
            </button>
            <button type="button" className="btn btn-xs btn-ghost" onClick={() => setChecked(new Set())}>
              取消选择
            </button>
          </>
        ) : (
          <span className="text-subtle">点击任意行进入积木工作台；勾选后支持批量移动或删除</span>
        )}

        <button
          ref={columnTriggerRef}
          type="button"
          className={clsx('btn btn-xs ml-auto', columnOpen && 'btn-primary')}
          aria-haspopup="menu"
          aria-expanded={columnOpen}
          onClick={() => setColumnOpen(previous => !previous)}
        >
          <IconSettings size={12} stroke={1.8} /> 列设置（{visibleColumnCount}/{COLUMN_LABELS.length}）
        </button>
        <FloatingPanel
          anchorRef={columnTriggerRef}
          open={columnOpen}
          onClose={() => setColumnOpen(false)}
          align="end"
          width={252}
        >
          <div className="column-menu-head">
            <span>显示列</span>
            <button type="button" onClick={() => setColumns(DEFAULT_COLUMNS)}>
              恢复默认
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
                {item.label}
              </label>
            ))}
          </div>
          <div className="column-menu-divider" />
          <div className="column-menu-row">
            <span>行高密度</span>
            <div className="segmented">
              {(['comfortable', 'compact'] as Density[]).map(value => (
                <button
                  key={value}
                  type="button"
                  className={clsx(density === value && 'is-active')}
                  onClick={() => setDensity(value)}
                >
                  {value === 'comfortable' ? '舒适' : '紧凑'}
                </button>
              ))}
            </div>
          </div>
        </FloatingPanel>
      </div>

      <div className="min-h-0 flex-1 overflow-auto">
        <table className={clsx('gs-table', density === 'compact' && 'is-compact')}>
          <thead>
            <tr>
              <th style={{ width: '3%' }}>
                <input type="checkbox" checked={allChecked} onChange={togglePage} title="选中本页" />
              </th>
              <th style={{ width: columns.folder || columns.tags ? '22%' : '32%' }}>用例名称</th>
              {columns.protocol ? <th style={{ width: '6%' }}>协议</th> : null}
              {columns.method ? <th style={{ width: '7%' }}>方法</th> : null}
              {columns.path ? <th style={{ width: '16%' }}>路径</th> : null}
              {columns.apiCount ? <th style={{ width: '6%' }} className="cell-num">接口数</th> : null}
              {columns.folder ? <th style={{ width: '14%' }}>目录</th> : null}
              {columns.tags ? <th style={{ width: '12%' }}>标签</th> : null}
              {columns.lastRun ? <th style={{ width: '10%' }}>最近执行</th> : null}
              {columns.updatedAt ? (
                <th style={{ width: '11%' }}>
                  <button
                    type="button"
                    className="inline-flex items-center gap-1"
                    title="按更新时间排序"
                    onClick={() => setSortDesc(previous => !previous)}
                  >
                    更新时间 {sortDesc ? '↓' : '↑'}
                  </button>
                </th>
              ) : null}
              <th style={{ width: '6%' }} className="cell-actions">
                操作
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
                title="打开积木工作台"
                onClick={() => onOpen(item)}
              >
                <td onClick={event => event.stopPropagation()}>
                  <input
                    type="checkbox"
                    checked={checked.has(item.id)}
                    onChange={() => toggleOne(item.id)}
                    title="选择该用例"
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
                    {item.last_run_at ? ` · 最近运行 ${formatTimeAgo(item.last_run_at)}` : ''}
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
                      {item.last_execute_result || '未执行'}
                    </span>
                  </td>
                ) : null}
                {columns.updatedAt ? <td className="cell-muted">{formatTimeAgo(item.updated_at)}</td> : null}
                <td className="cell-actions">
                  <span className="cell-actions-inner">
                    <button
                      type="button"
                      className="btn btn-xs"
                      title="打开积木工作台编排流程"
                      onClick={event => {
                        event.stopPropagation()
                        onOpen(item)
                      }}
                    >
                      <IconLayoutGrid size={13} stroke={1.8} /> 编排
                    </button>
                    <button
                      type="button"
                      className="btn btn-xs btn-danger"
                      title="删除用例"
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
          共 {cases.length} 个用例
          {pageCount > 1 ? ` · 第 ${currentPage}/${pageCount} 页` : ''}
          {checked.size > 0 ? ` · 已选 ${checked.size}` : ''}
        </span>
        <span className="flex flex-wrap items-center gap-2">
          <label className="flex items-center gap-1">
            每页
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
            条
          </label>
          {pageCount > 1 ? (
            <>
              <button
                type="button"
                className="btn btn-xs"
                disabled={currentPage <= 1}
                onClick={() => setPage(currentPage - 1)}
              >
                上一页
              </button>
              <span className="flex items-center gap-1">
                跳到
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
                页
              </span>
              <button
                type="button"
                className="btn btn-xs"
                disabled={currentPage >= pageCount}
                onClick={() => setPage(currentPage + 1)}
              >
                下一页
              </button>
            </>
          ) : null}
        </span>
      </div>
    </>
  )
}
