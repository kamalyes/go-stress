import { Select } from '@/components/select'
import { useCallback, useEffect, useMemo, useRef, useState } from 'react'
import { useMutation, useQuery } from '@tanstack/react-query'
import { toast } from 'sonner'
import {
  Braces,
  ChevronDown,
  Copy,
  Download,
  FileCode2,
  Filter,
  History,
  Loader2,
  Palette,
  Play,
  RefreshCw,
  Rows3,
  Sparkles,
  Table2,
  Upload,
  X,
} from 'lucide-react'
import CodeMirror from '@uiw/react-codemirror'
import { MySQL, PostgreSQL, sql as sqlLanguage } from '@codemirror/lang-sql'
import type { EditorView } from '@codemirror/view'
import { api, errorText, type DataSource, type SQLQueryResult, type SQLTable } from '@/lib/api'
import { translate, useI18n } from '@/lib/i18n'
import { useTheme } from '@/lib/theme-provider'
import { AISqlPanel } from './ai-panel'
import { EDITOR_THEMES, resolveEditorTheme } from './editor-themes'
import { ResultGrid } from './result-grid'
import { SqlFilterBuilder } from './sql-builder'
import { singleTableOf } from './sql-target'
import { formatSQL } from './sql-format'

/** 结果标签最多留这么多个：再多也看不过来 */
const RESULT_TAB_LIMIT = 8
/** 最近查询只留这么多条：够回看昨天写的 SQL，又不会把 localStorage 写满 */
const HISTORY_LIMIT = 30
const HISTORY_KEY = 'go-stress.sql.history'

interface SQLHistoryItem {
  sql: string
  source: string
  at: string
  ok: boolean
  elapsedMs?: number
  rows?: number
}

/** 一次执行对应一个结果标签，便于对比两条 SQL 的结果 */
interface ResultTab {
  id: string
  sql: string
  at: string
  result?: SQLQueryResult
  error?: string
}

function loadHistory(): SQLHistoryItem[] {
  try {
    const raw = window.localStorage.getItem(HISTORY_KEY)
    if (!raw) return []
    const parsed = JSON.parse(raw)
    return Array.isArray(parsed) ? (parsed as SQLHistoryItem[]) : []
  } catch {
    return []
  }
}

function saveHistory(items: SQLHistoryItem[]): void {
  try {
    window.localStorage.setItem(HISTORY_KEY, JSON.stringify(items.slice(0, HISTORY_LIMIT)))
  } catch {
    // 隐私模式下写不了，忽略
  }
}

function cellText(value: string | null): string {
  return value === null ? 'NULL' : value
}

function csvCell(value: string | null): string {
  if (value === null) return ''
  if (/[",\n\r]/.test(value)) return `"${value.replace(/"/g, '""')}"`
  return value
}

function toCSV(result: SQLQueryResult): string {
  const columns = result.columns ?? []
  const lines = [columns.map(column => csvCell(column.name)).join(',')]
  for (const row of result.rows ?? []) lines.push(row.map(csvCell).join(','))
  return lines.join('\n')
}

function toJSON(result: SQLQueryResult): string {
  const columns = result.columns ?? []
  const payload = (result.rows ?? []).map(row => {
    const record: Record<string, string | null> = {}
    columns.forEach((column, index) => {
      record[column.name] = row[index] ?? null
    })
    return record
  })
  return JSON.stringify(payload, null, 2)
}

function toMarkdown(result: SQLQueryResult): string {
  const columns = result.columns ?? []
  const head = `| ${columns.map(column => column.name).join(' | ')} |`
  const divider = `| ${columns.map(() => '---').join(' | ')} |`
  const body = (result.rows ?? []).map(row => `| ${row.map(cellText).join(' | ')} |`)
  return [head, divider, ...body].join('\n')
}

function toInsert(result: SQLQueryResult): string {
  const columns = result.columns ?? []
  const values = (result.rows ?? []).map(row => {
    const cells = row.map(cell => {
      if (cell === null) return 'NULL'
      if (Number.isFinite(Number(cell)) && cell.trim() !== '') return cell
      return `'${cell.replace(/'/g, "''")}'`
    })
    return `(${cells.join(', ')})`
  })
  return [
    `-- ${translate('datasource.workbench.exportHeader')}`,
    `INSERT INTO your_table (${columns.map(column => column.name).join(', ')}) VALUES`,
    values.join(',\n') + ';',
  ].join('\n')
}

/** 导出 XLSX：表头 + 数据各一行，NULL 留空 */
async function toXLSX(result: SQLQueryResult): Promise<Blob> {
  const XLSX = await import('xlsx')
  const columns = result.columns ?? []
  const sheet = XLSX.utils.aoa_to_sheet([
    columns.map(column => column.name),
    ...(result.rows ?? []).map(row => row.map(cell => (cell === null ? '' : cell))),
  ])
  const book = XLSX.utils.book_new()
  XLSX.utils.book_append_sheet(book, sheet, 'result')
  const buffer = XLSX.write(book, { bookType: 'xlsx', type: 'array' }) as ArrayBuffer
  return new Blob([buffer], {
    type: 'application/vnd.openxmlformats-officedocument.spreadsheetml.sheet',
  })
}

/** 解析导入文件：第一行当表头，其余按字符串处理 */
async function parseSheet(file: File): Promise<{ columns: string[]; rows: (string | null)[][] }> {
  const [XLSX, buffer] = await Promise.all([import('xlsx'), file.arrayBuffer()])
  const book = XLSX.read(buffer)
  const first = book.SheetNames[0]
  if (!first) throw new Error(translate('datasource.import.noSheet'))
  const sheet = book.Sheets[first]
  const matrix = XLSX.utils.sheet_to_json<unknown[]>(sheet, { header: 1, raw: false, defval: '' })
  if (matrix.length === 0) throw new Error(translate('datasource.import.emptySheet'))
  const columns = (matrix[0] ?? []).map(cell => String(cell ?? '').trim()).filter(Boolean)
  const rows = matrix.slice(1).map(row =>
    columns.map((_, index) => {
      const value = (row as unknown[])[index]
      const text = value === null || value === undefined ? '' : String(value)
      return text === '' ? null : text
    }),
  )
  return { columns, rows }
}

async function copyText(text: string, hint: string): Promise<void> {
  try {
    await navigator.clipboard.writeText(text)
    toast.success(hint)
  } catch {
    toast.error(translate('datasource.common.copyFailedPermission'))
  }
}

function downloadText(text: string, filename: string, type: string): void {
  const blob = new Blob([text], { type })
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = filename
  link.click()
  URL.revokeObjectURL(url)
}

/** 表名转语句：保留 schema，避免同名表串库 */
export function selectStatementOf(table: SQLTable): string {
  const target = table.schema ? `${table.schema}.${table.name}` : table.name
  return `SELECT * FROM ${target} LIMIT 100;`
}

/**
 * SQL 查询台：编辑器 + 结果标签页 + 筛选排序 + AI SQL
 *
 * 对照 dbx 补齐：选中执行、格式化、按 schema 自动补全、多结果标签、
 * 结果筛选排序分页、单元格详情、列宽拖拽、导出 CSV/JSON/Markdown/INSERT
 */
export function SQLWorkbench({
  source,
  insert,
  openHistorySeq,
}: {
  source: DataSource
  /** 结构树点「查询」时传进来的语句，seq 变化才追加，避免重复插入 */
  insert?: { sql: string; seq: number }
  /** 欢迎页点「历史查询」时递增，变化即展开查询历史抽屉 */
  openHistorySeq?: number
}) {
  const { dark } = useTheme()
  const { t } = useI18n()
  const [draft, setDraft] = useState('')
  const [limit, setLimit] = useState(200)
  const [tabs, setTabs] = useState<ResultTab[]>([])
  const [activeId, setActiveId] = useState('')
  const [history, setHistory] = useState<SQLHistoryItem[]>(() => loadHistory())
  const [historyOpen, setHistoryOpen] = useState(Boolean(openHistorySeq))
  const [aiOpen, setAiOpen] = useState(false)
  const [builderOpen, setBuilderOpen] = useState(false)
  const [importData, setImportData] = useState<{
    columns: string[]
    rows: (string | null)[][]
    table: string
  } | null>(null)
  const [importing, setImporting] = useState(false)
  const fileRef = useRef<HTMLInputElement | null>(null)
  /** 导出下拉：合并原来一排文字按钮 */
  const [exportOpen, setExportOpen] = useState(false)
  const exportRef = useRef<HTMLDivElement | null>(null)
  const [themeKey, setThemeKey] = useState(() => {
    try {
      return window.localStorage.getItem('go-stress.sql.theme') ?? 'auto'
    } catch {
      return 'auto'
    }
  })
  const editorTheme = resolveEditorTheme(themeKey, dark)
  const tabSeq = useRef(0)
  const viewRef = useRef<EditorView | null>(null)

  // 欢迎页点「历史查询」：同一个查询台实例里递增序号也要立刻展开历史抽屉
  useEffect(() => {
    if (openHistorySeq) setHistoryOpen(true)
  }, [openHistorySeq])

  // 导出菜单：点空白或按 Esc 收起
  useEffect(() => {
    if (!exportOpen) return
    const onPointerDown = (event: PointerEvent) => {
      if (exportRef.current && !exportRef.current.contains(event.target as Node)) setExportOpen(false)
    }
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') setExportOpen(false)
    }
    window.addEventListener('pointerdown', onPointerDown)
    window.addEventListener('keydown', onKeyDown)
    return () => {
      window.removeEventListener('pointerdown', onPointerDown)
      window.removeEventListener('keydown', onKeyDown)
    }
  }, [exportOpen])

  // 表名给编辑器补全用：字段按需加载，这里先把表名列全
  const schemaQuery = useQuery({
    queryKey: ['sql-schema', source.name],
    queryFn: () => api.sqlSchema(source.name),
    staleTime: 30_000,
  })
  const tableNames = useMemo(
    () => (schemaQuery.data?.tables ?? []).map(table => (table.schema ? `${table.schema}.${table.name}` : table.name)),
    [schemaQuery.data],
  )
  const completions = useMemo(() => {
    const schema: Record<string, string[]> = {}
    for (const name of tableNames) schema[name] = []
    return schema
  }, [tableNames])

  // 切连接时恢复各自的草稿：换库不必重写 SQL
  useEffect(() => {
    try {
      setDraft(window.localStorage.getItem(`go-stress.sql.draft.${source.name}`) ?? '')
    } catch {
      setDraft('')
    }
    setTabs([])
    setActiveId('')
  }, [source.name])

  const rememberDraft = useCallback(
    (value: string) => {
      setDraft(value)
      try {
        window.localStorage.setItem(`go-stress.sql.draft.${source.name}`, value)
      } catch {
        // 存不下就只在本次会话里保留
      }
    },
    [source.name],
  )

  // 结构树插入的 SELECT：追加到末尾，保留手写内容
  useEffect(() => {
    if (!insert?.sql) return
    rememberDraft(draft.trim() ? `${draft.trim()}\n${insert.sql}` : insert.sql)
    // 只在 seq 变化时触发；draft 由当前闭包带入，避免覆盖正在编辑的内容
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [insert?.seq])

  const pushTab = useCallback((sql: string, result?: SQLQueryResult, error?: string) => {
    tabSeq.current += 1
    const tab: ResultTab = {
      id: `r-${tabSeq.current}`,
      sql,
      at: new Date().toISOString(),
      result,
      error,
    }
    setTabs(previous => {
      const next = [...previous, tab]
      return next.length > RESULT_TAB_LIMIT ? next.slice(next.length - RESULT_TAB_LIMIT) : next
    })
    setActiveId(tab.id)
  }, [])

  const runMutation = useMutation({
    mutationFn: (statement: string) => api.sqlQuery(source.name, statement, limit),
    onSuccess: (data, statement) => {
      pushTab(statement, data)
      const item: SQLHistoryItem = {
        sql: statement,
        source: source.name,
        at: new Date().toISOString(),
        ok: true,
        elapsedMs: Math.round(data.elapsed_ms),
        rows: data.statement === 'query' ? data.row_count : Number(data.affected_rows),
      }
      setHistory(previous => {
        const next = [item, ...previous].slice(0, HISTORY_LIMIT)
        saveHistory(next)
        return next
      })
    },
    onError: (error, statement) => {
      pushTab(statement, undefined, errorText(error))
      const item: SQLHistoryItem = {
        sql: statement,
        source: source.name,
        at: new Date().toISOString(),
        ok: false,
      }
      setHistory(previous => {
        const next = [item, ...previous].slice(0, HISTORY_LIMIT)
        saveHistory(next)
        return next
      })
    },
  })

  const execute = useCallback(
    (statement: string) => {
      const text = statement.trim()
      if (!text) {
        toast.error(t('datasource.workbench.emptySql'))
        return
      }
      rememberDraft(text)
      runMutation.mutate(text)
    },
    [rememberDraft, runMutation, t],
  )

  // 有选区只跑选中的一段：和 dbx 一样，长脚本里试一句不用整段跑
  const run = useCallback(() => {
    const view = viewRef.current
    const selection = view?.state.selection.main
    if (view && selection && !selection.empty) {
      execute(view.state.sliceDoc(selection.from, selection.to))
      return
    }
    execute(draft)
  }, [draft, execute])

  const activeTab = tabs.find(tab => tab.id === activeId) ?? tabs[tabs.length - 1]
  const result = activeTab?.result ?? null
  const failure = activeTab?.error ?? ''

  // 单表查询才允许内联编辑：从 SQL 认出表，再从表信息里取主键
  const editTable = useMemo(
    () => (activeTab?.result?.statement === 'query' ? singleTableOf(activeTab.sql) : null),
    [activeTab],
  )
  const tableInfoQuery = useQuery({
    queryKey: ['sql-table', source.name, editTable ?? ''],
    queryFn: () => api.sqlTable(source.name, editTable ?? ''),
    enabled: Boolean(editTable),
    staleTime: 60_000,
  })
  const editTarget = useMemo(() => {
    if (!editTable) return null
    const pkColumn = (tableInfoQuery.data?.columns ?? []).find(
      column => column.key === 'PK' || column.key === 'PRI',
    )?.name
    return pkColumn ? { table: editTable, pkColumn } : null
  }, [editTable, tableInfoQuery.data])

  // 保存后原地刷新当前结果标签，不另开一条
  const refreshTab = useCallback(
    async (tab: ResultTab) => {
      try {
        const data = await api.sqlQuery(source.name, tab.sql, limit)
        setTabs(previous =>
          previous.map(item =>
            item.id === tab.id ? { ...item, result: data, error: undefined } : item,
          ),
        )
      } catch (error) {
        toast.error(t('datasource.workbench.refreshFailed', { error: errorText(error) }))
      }
    },
    [limit, source.name, t],
  )

  const closeTab = (id: string) => {
    setTabs(previous => {
      const next = previous.filter(tab => tab.id !== id)
      if (activeId === id) setActiveId(next[next.length - 1]?.id ?? '')
      return next
    })
  }

  const exportResult = async (format: 'csv' | 'json' | 'markdown' | 'insert' | 'xlsx') => {
    if (!result) return
    const stamp = new Date().toISOString().replace(/[:.]/g, '-').slice(0, 19)
    if (format === 'xlsx') {
      try {
        const blob = await toXLSX(result)
        const url = URL.createObjectURL(blob)
        const link = document.createElement('a')
        link.href = url
        link.download = `${stamp}.xlsx`
        link.click()
        URL.revokeObjectURL(url)
      } catch (error) {
        toast.error(t('datasource.common.exportFailed', { error: errorText(error) }))
      }
      return
    }
    if (format === 'csv') downloadText(toCSV(result), `${stamp}.csv`, 'text/csv;charset=utf-8')
    if (format === 'json') downloadText(toJSON(result), `${stamp}.json`, 'application/json')
    if (format === 'markdown') downloadText(toMarkdown(result), `${stamp}.md`, 'text/markdown')
    if (format === 'insert') downloadText(toInsert(result), `${stamp}.sql`, 'text/plain;charset=utf-8')
  }

  const confirmImport = async () => {
    if (!importData || !importData.table.trim()) {
      toast.error(t('datasource.import.tableRequired'))
      return
    }
    setImporting(true)
    try {
      const data = await api.sqlInsertRows(source.name, {
        table: importData.table.trim(),
        columns: importData.columns,
        rows: importData.rows,
      })
      toast.success(t('datasource.import.done', { count: data.affected_rows }))
      setImportData(null)
      if (activeTab) void refreshTab(activeTab)
    } catch (error) {
      toast.error(t('datasource.import.failed', { error: errorText(error) }))
    } finally {
      setImporting(false)
    }
  }

  const summary = failure
    ? t('datasource.result.failed')
    : result
      ? result.statement === 'query'
        ? t('datasource.common.rows', { count: result.row_count })
        : t('datasource.result.affected', { count: result.affected_rows })
      : t('datasource.result.notRun')

  return (
    <div className="dbw__editor-area">
      <div className="dbw__editor-col">
        <input
          ref={fileRef}
          type="file"
          accept=".csv,.xlsx,.xls"
          className="hidden"
          onChange={event => {
            const file = event.target.files?.[0]
            event.target.value = ''
            if (!file) return
            void parseSheet(file)
              .then(parsed => setImportData({ ...parsed, table: editTable ?? '' }))
              .catch(error => toast.error(t('datasource.import.parseFailed', { error: errorText(error) })))
          }}
        />
        <div className="dbw__tabbar">
          <span className="dbw__tab is-active">
            <span className="dbw__tab-dot" />
            {t('datasource.workbench.query')}
          </span>
          <span className="dbw__tools">
            <button
              type="button"
              className="dbw__tool is-run"
              title={runMutation.isPending ? t('datasource.workbench.running') : t('datasource.workbench.runTitle')}
              aria-label={t('datasource.workbench.runAria')}
              disabled={runMutation.isPending}
              onClick={run}
            >
              {runMutation.isPending ? (
                <Loader2 size={14} strokeWidth={2} className="dbw__spin" />
              ) : (
                <Play size={13} strokeWidth={2.4} />
              )}
            </button>
            <span className="dbw__tool-sep" />
            <button
              type="button"
              className="dbw__tool"
              title={t('datasource.workbench.format')}
              aria-label={t('datasource.workbench.format')}
              onClick={() => rememberDraft(formatSQL(draft))}
            >
              <Braces size={13} strokeWidth={2} />
            </button>
            <button
              type="button"
              className={historyOpen ? 'dbw__tool is-active' : 'dbw__tool'}
              title={t('datasource.workbench.historyTitle')}
              aria-label={t('datasource.workbench.historyTitle')}
              onClick={() => setHistoryOpen(value => !value)}
            >
              <History size={13} strokeWidth={2} />
            </button>
            <button
              type="button"
              className={builderOpen ? 'dbw__tool is-active' : 'dbw__tool'}
              title={t('datasource.workbench.builder')}
              aria-label={t('datasource.workbench.builder')}
              disabled={!result?.columns?.length}
              onClick={() => setBuilderOpen(value => !value)}
            >
              <Filter size={13} strokeWidth={2} />
            </button>
            <button
              type="button"
              className="dbw__tool"
              title={t('datasource.workbench.importTitle')}
              aria-label={t('datasource.import.title')}
              onClick={() => fileRef.current?.click()}
            >
              <Upload size={13} strokeWidth={2} />
            </button>
            <span className="dbw__tool-sep" />
            <button
              type="button"
              className={aiOpen ? 'dbw__tool is-ai is-active' : 'dbw__tool is-ai'}
              title={t('datasource.workbench.aiTitle')}
              aria-label={t('datasource.ai.title')}
              onClick={() => setAiOpen(value => !value)}
            >
              <Sparkles size={13} strokeWidth={2} />
            </button>
          </span>
          <span className="dbw__tabbar-right">
            <span className="dbw__tab-hint">⌘ / Ctrl + Enter</span>
            <label className="dbw__picker" title={t('datasource.workbench.editorTheme')}>
              <Palette size={11} strokeWidth={2} />
              <Select
                value={themeKey}
                onChange={event => {
                  setThemeKey(event.target.value)
                  try {
                    window.localStorage.setItem('go-stress.sql.theme', event.target.value)
                  } catch {
                    // 存不下就只在本次会话生效
                  }
                }}
              >
                {EDITOR_THEMES.map(theme => (
                  <option key={theme.key} value={theme.key}>
                    {theme.key === 'auto' ? t('datasource.workbench.themeAuto') : theme.label}
                  </option>
                ))}
              </Select>
            </label>
            <label className="dbw__picker" title={t('datasource.workbench.limitHint')}>
              <Rows3 size={11} strokeWidth={2} />
              <Select value={limit} onChange={event => setLimit(Number(event.target.value))}>
                {[50, 200, 500, 1000].map(value => (
                  <option key={value} value={value}>
                    {t('datasource.common.rows', { count: value })}
                  </option>
                ))}
              </Select>
            </label>
          </span>
        </div>

        {historyOpen ? (
          <div className="dbw__history-drawer">
            <div className="dbw__history-drawer-head">
              <span>{t('datasource.history.recent', { count: history.length })}</span>
              <button
                type="button"
                onClick={() => {
                  setHistory([])
                  saveHistory([])
                }}
              >
                {t('datasource.common.clear')}
              </button>
            </div>
            <div className="dbw__history-drawer-list">
              {history.length === 0 ? (
                <p className="dbw__tree-empty">{t('datasource.history.empty')}</p>
              ) : (
                history.map((item, index) => (
                  <button
                    key={`${item.at}-${index}`}
                    type="button"
                    className="dbw__history-row"
                    onClick={() => rememberDraft(item.sql)}
                  >
                    <span className={item.ok ? 'dbw__history-dot' : 'dbw__history-dot is-bad'} />
                    <span className="dbw__history-sql">{item.sql.replace(/\s+/g, ' ')}</span>
                    <span className="dbw__history-meta">
                      {item.ok ? t('datasource.common.rows', { count: item.rows ?? 0 }) : t('datasource.common.failed')}
                      {item.elapsedMs !== undefined ? ` · ${item.elapsedMs}ms` : ''}
                    </span>
                  </button>
                ))
              )}
            </div>
          </div>
        ) : null}

        {builderOpen && result?.columns ? (
          <SqlFilterBuilder
            columns={result.columns}
            driver={source.driver || 'mysql'}
            baseSQL={activeTab?.sql ?? ''}
            onApply={sql => {
              execute(sql)
              setBuilderOpen(false)
            }}
            onClose={() => setBuilderOpen(false)}
          />
        ) : null}

        <div
          className={editorTheme.dark ? 'dbw__cmeditor is-dark' : 'dbw__cmeditor'}
          onKeyDown={event => {
            if ((event.metaKey || event.ctrlKey) && event.key === 'Enter') {
              event.preventDefault()
              run()
            }
          }}
        >
          <CodeMirror
            value={draft}
            height="188px"
            theme={editorTheme.extension ?? (editorTheme.dark ? 'dark' : 'light')}
            extensions={[
              sqlLanguage({
                dialect: source.driver === 'postgres' ? PostgreSQL : MySQL,
                schema: completions,
                upperCaseKeywords: true,
              }),
            ]}
            onCreateEditor={view => {
              viewRef.current = view
            }}
            onChange={rememberDraft}
            basicSetup={{
              lineNumbers: true,
              foldGutter: false,
              highlightActiveLine: true,
              highlightActiveLineGutter: false,
              autocompletion: true,
            }}
          />
        </div>

        <div className="dbw__result">
          <div className="dbw__result-head">
            <div className="dbw__result-tabs">
              {tabs.length === 0 ? (
                <span className="dbw__result-tab is-active">
                  <Table2 size={11} strokeWidth={2} />
                  {t('datasource.result.title')}
                </span>
              ) : (
                tabs.map(tab => (
                  <span
                    key={tab.id}
                    className={tab.id === activeTab?.id ? 'dbw__result-tab is-active' : 'dbw__result-tab'}
                  >
                    <button
                      type="button"
                      className="dbw__result-tab-main"
                      onClick={() => setActiveId(tab.id)}
                      title={t('datasource.result.tabTitleMeta', {
                        title: t('datasource.result.tabTitle', { index: tab.id.slice(2) }),
                        meta: tab.error
                          ? t('datasource.result.failed')
                          : t('datasource.common.rows', { count: tab.result?.row_count ?? 0 }),
                      })}
                    >
                      {tab.result?.statement === 'query' && !tab.error ? (
                        <Table2 size={11} strokeWidth={2} />
                      ) : (
                        <FileCode2 size={11} strokeWidth={2} />
                      )}
                      <span className="dbw__result-tab-name">
                        {t('datasource.result.tabTitle', { index: tab.id.slice(2) })}
                      </span>
                      <span className={tab.error ? 'dbw__result-tab-rows is-bad' : 'dbw__result-tab-rows'}>
                        {tab.error ? t('datasource.common.failed') : tab.result?.row_count ?? 0}
                      </span>
                    </button>
                    <button
                      type="button"
                      className="dbw__result-tab-close"
                      title={t('datasource.result.close')}
                      onClick={() => closeTab(tab.id)}
                    >
                      <X size={10} strokeWidth={2.4} />
                    </button>
                  </span>
                ))
              )}
            </div>
            <span className={failure ? 'dbw__badge is-danger' : 'dbw__badge'}>{summary}</span>
            {result ? <span className="dbw__badge">{Math.round(result.elapsed_ms)} ms</span> : null}
            {result?.truncated ? (
              <span className="dbw__badge is-warning">{t('datasource.result.truncated', { limit })}</span>
            ) : null}
            {result ? (
              <span className="dbw__result-actions">
                <button
                  type="button"
                  className="dbw__tool"
                  title={t('datasource.result.rerun')}
                  aria-label={t('datasource.result.refresh')}
                  onClick={() => {
                    if (activeTab) void refreshTab(activeTab)
                  }}
                >
                  <RefreshCw size={12} strokeWidth={2} />
                </button>
                <span className="dbw__export" ref={exportRef}>
                  <button
                    type="button"
                    className="dbw__export-main"
                    title={t('datasource.result.copyMarkdownTitle')}
                    onClick={() => void copyText(toMarkdown(result), t('datasource.result.copiedMarkdown'))}
                  >
                    <Copy size={11} strokeWidth={2} />
                    {t('datasource.common.copy')}
                  </button>
                  <button
                    type="button"
                    className="dbw__export-caret"
                    title={t('datasource.result.exportTitle')}
                    aria-label={t('datasource.result.exportAria')}
                    aria-expanded={exportOpen}
                    onClick={() => setExportOpen(value => !value)}
                  >
                    <ChevronDown size={11} strokeWidth={2.4} />
                  </button>
                  {exportOpen ? (
                    <div className="dbw__menu" role="menu">
                      <button
                        type="button"
                        className="dbw__menu-item"
                        onClick={() => {
                          exportResult('csv')
                          setExportOpen(false)
                        }}
                      >
                        <Download size={11} strokeWidth={2} />
                        {t('datasource.result.downloadCsv')}
                      </button>
                      <button
                        type="button"
                        className="dbw__menu-item"
                        onClick={() => {
                          exportResult('json')
                          setExportOpen(false)
                        }}
                      >
                        <Download size={11} strokeWidth={2} />
                        {t('datasource.result.downloadJson')}
                      </button>
                      <button
                        type="button"
                        className="dbw__menu-item"
                        onClick={() => {
                          exportResult('markdown')
                          setExportOpen(false)
                        }}
                      >
                        <Download size={11} strokeWidth={2} />
                        {t('datasource.result.downloadMarkdown')}
                      </button>
                      <button
                        type="button"
                        className="dbw__menu-item"
                        onClick={() => {
                          exportResult('insert')
                          setExportOpen(false)
                        }}
                      >
                        <FileCode2 size={11} strokeWidth={2} />
                        {t('datasource.result.downloadInsert')}
                      </button>
                      <button
                        type="button"
                        className="dbw__menu-item"
                        onClick={() => {
                          exportResult('xlsx')
                          setExportOpen(false)
                        }}
                      >
                        <Download size={11} strokeWidth={2} />
                        {t('datasource.result.downloadXlsx')}
                      </button>
                    </div>
                  ) : null}
                </span>
              </span>
            ) : null}
          </div>

          <div className={result && result.statement === 'query' && !failure ? 'dbw__grid-wrap is-panel' : 'dbw__grid-wrap'}>
            {failure ? (
              <pre className="dbw__error">{failure}</pre>
            ) : !result ? (
              <div className="dbw__empty">
                <Table2 size={18} strokeWidth={1.5} />
                <p>{t('datasource.workbench.emptyHint')}</p>
              </div>
            ) : result.statement !== 'query' ? (
              <div className="dbw__empty">
                <p>{t('datasource.workbench.affectedHint', { count: result.affected_rows })}</p>
              </div>
            ) : (
              <ResultGrid
                key={activeTab?.id}
                result={result}
                sourceName={source.name}
                editTarget={editTarget}
                onSaved={() => {
                  if (activeTab) void refreshTab(activeTab)
                }}
              />
            )}
          </div>

          <div className="dbw__statusbar">
            <span>{source.driver || 'mysql'}</span>
            <span>{source.name}</span>
            <span>{result ? `server · ${Math.round(result.elapsed_ms)} ms` : t('datasource.workbench.ready')}</span>
            <span className="dbw__statusbar-right">
              {result?.statement === 'query'
                ? t('datasource.workbench.rowsOfLimit', { rows: result.row_count, limit })
                : ''}
            </span>
          </div>
        </div>
      </div>

      {aiOpen ? (
        <AISqlPanel
          source={source}
          tables={tableNames}
          currentSQL={draft}
          onApply={sql => rememberDraft(draft.trim() ? `${draft.trim()}\n${sql}` : sql)}
          onReplace={sql => rememberDraft(sql)}
          onRun={sql => execute(sql)}
          onClose={() => setAiOpen(false)}
        />
      ) : null}

      {importData ? (
        <div className="dbw__import-mask">
          <div className="dbw__import" role="dialog" aria-label={t('datasource.import.title')}>
            <div className="dbw__import-head">
              <span>{t('datasource.import.title')}</span>
              <button type="button" title={t('datasource.common.close')} onClick={() => setImportData(null)}>
                <X size={13} strokeWidth={2} />
              </button>
            </div>
            <div className="dbw__import-body">
              <label className="dbw__import-field">
                {t('datasource.import.targetTable')}
                <input
                  value={importData.table}
                  onChange={event => setImportData({ ...importData, table: event.target.value })}
                  placeholder="schema.table"
                />
              </label>
              <p className="dbw__import-meta">
                {t('datasource.import.meta', {
                  rows: importData.rows.length,
                  columns: importData.columns.length,
                  list: importData.columns.join(', '),
                })}
              </p>
              <div className="dbw__import-preview">
                <table>
                  <thead>
                    <tr>
                      {importData.columns.map(column => (
                        <th key={column}>{column}</th>
                      ))}
                    </tr>
                  </thead>
                  <tbody>
                    {importData.rows.slice(0, 5).map((row, rowIndex) => (
                      <tr key={rowIndex}>
                        {row.map((cell, cellIndex) => (
                          <td key={cellIndex}>{cell === null ? 'NULL' : cell}</td>
                        ))}
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </div>
            <div className="dbw__import-foot">
              <button type="button" onClick={() => setImportData(null)}>
                {t('datasource.common.cancel')}
              </button>
              <button
                type="button"
                className="is-primary"
                disabled={importing || !importData.table.trim()}
                onClick={() => void confirmImport()}
              >
                {importing ? t('datasource.common.importing') : t('datasource.import.confirm')}
              </button>
            </div>
          </div>
        </div>
      ) : null}
    </div>
  )
}
