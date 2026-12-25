import { useEffect, useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  Copy,
  ExternalLink,
  History,
  MoreHorizontal,
  Network,
  Pencil,
  PlugZap,
  Plus,
  RefreshCw,
  Rows3,
  Search,
  Settings2,
  Sparkles,
  Table2,
  Trash2,
  X,
} from 'lucide-react'
import { toast } from 'sonner'
import { api, errorText, type DataSource, type DataSourceType, type DataSourceTestResult, type SQLTable } from '@/lib/api'
import { useI18n } from '@/lib/i18n'
import { useConfirm } from '@/components/confirm'
import { DragHandle, useDragWidth } from '@/components/drag-handle'
import { EmptyState, Kpi, Panel, PanelHead, TableSkeleton } from '@/components/ui'
import { formatDateTime } from '@/lib/format'
import { SchemaTree } from './schema-tree'
import { TableInfo } from './table-info'
import { TableList } from './table-list'
import { ERDiagramView } from './er-diagram'
import { RedisConsole } from './redis-console'
import { KafkaConsole } from './kafka-console'
import { DbIcon } from './db-icon'
import { ConnectionDialog } from './connection-dialog'
import { EMPTY_DRAFT, maskDSN, toDraft, toPayload, type Draft } from './connection-form'
import { SQLWorkbench, selectStatementOf } from './workbench'

/**
 * 公共数据源 + SQL 查询台
 *
 * 外壳与控制台统一：Panel + PanelHead 工具栏，空连接时展示标准空态；
 * 有连接后左侧连接树 + 右侧工作区（欢迎仪表盘 / 查询台 / 表清单 / ER 图）
 */

const TYPE_LABEL: Record<DataSourceType, string> = {
  sql: 'SQL',
  redis: 'Redis',
  kafka: 'Kafka',
}

function targetOf(item: DataSource): string {
  if (item.type === 'sql') return maskDSN(item.dsn || '') || '—'
  if (item.type === 'redis') return item.addr || '—'
  return (item.brokers ?? []).join(', ') || '—'
}

/** 复制文本：剪贴板 API 被拒时退到隐藏文本框，菜单里点一下就得有反馈 */
async function copyText(text: string): Promise<boolean> {
  try {
    await navigator.clipboard.writeText(text)
    return true
  } catch {
    try {
      const area = document.createElement('textarea')
      area.value = text
      area.style.position = 'fixed'
      area.style.opacity = '0'
      document.body.appendChild(area)
      area.select()
      const ok = document.execCommand('copy')
      document.body.removeChild(area)
      return ok
    } catch {
      return false
    }
  }
}

export function DataSourcePage() {
  const queryClient = useQueryClient()
  const confirm = useConfirm()
  const { t } = useI18n()

  const [editing, setEditing] = useState<Draft | null>(null)
  const [editingIsNew, setEditingIsNew] = useState(false)
  const [testResult, setTestResult] = useState<DataSourceTestResult | null>(null)
  const [testing, setTesting] = useState(false)
  const [activeName, setActiveName] = useState('')
  const [workbenchOpen, setWorkbenchOpen] = useState(false)
  const [tableKey, setTableKey] = useState('')
  const [erOpen, setErOpen] = useState(false)
  /** 历史查询：递增序号让 SQL 查询台展开历史抽屉 */
  const [historySeq, setHistorySeq] = useState(0)
  /** 表清单：dbx 的「表」页，按 schema 过滤 */
  const [listOpen, setListOpen] = useState(false)
  const [listSchema, setListSchema] = useState('')
  const [insert, setInsert] = useState<{ sql: string; seq: number }>()
  const [connKeyword, setConnKeyword] = useState('')
  /** 侧栏宽度可拖，宽度记在本地 */
  const sidebar = useDragWidth({
    storageKey: 'go-stress.ds.sidebar-width',
    initial: 240,
    min: 180,
    max: 480,
    edge: 'right',
  })
  /** 连接右键菜单：记下位置与目标连接 */
  const [connMenu, setConnMenu] = useState<{ item: DataSource; x: number; y: number } | null>(null)

  const listQuery = useQuery({ queryKey: ['datasources'], queryFn: api.listDataSources })

  const items = useMemo(() => {
    return (listQuery.data?.items ?? []).slice().sort((left, right) => left.name.localeCompare(right.name))
  }, [listQuery.data])

  const visibleItems = useMemo(() => {
    const query = connKeyword.trim().toLowerCase()
    if (!query) return items
    return items.filter(item => `${item.name} ${item.driver ?? ''} ${item.type}`.toLowerCase().includes(query))
  }, [connKeyword, items])

  // 菜单开着时点空白、按 Esc 或滚动都关掉，别让它挂在页面上
  useEffect(() => {
    if (!connMenu) return
    const close = () => setConnMenu(null)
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
  }, [connMenu])

  const openConnMenu = (item: DataSource, x: number, y: number) => {
    // 贴着右边/下边时往回让一让，别把菜单顶出视口
    setConnMenu({
      item,
      x: Math.min(x, window.innerWidth - 190),
      y: Math.min(y, window.innerHeight - 200),
    })
  }

  const active = items.find(item => item.name === activeName) ?? items[0]
  const sqlCount = items.filter(item => item.type === 'sql').length
  const recentCount = useMemo(() => {
    try {
      const raw = window.localStorage.getItem('go-stress.sql.history')
      const parsed = raw ? JSON.parse(raw) : []
      return Array.isArray(parsed) ? parsed.length : 0
    } catch {
      return 0
    }
  }, [workbenchOpen])

  const saveMutation = useMutation({
    mutationFn: (draft: Draft) => api.saveDataSource(toPayload(draft)),
    onSuccess: saved => {
      toast.success(t('datasource.conn.saved', { name: saved.name }))
      setEditing(null)
      setTestResult(null)
      setActiveName(saved.name)
      void queryClient.invalidateQueries({ queryKey: ['datasources'] })
    },
    onError: error => toast.error(t('datasource.common.saveFailed', { error: errorText(error) })),
  })

  const deleteMutation = useMutation({
    mutationFn: (name: string) => api.deleteDataSource(name),
    onSuccess: (_data, name) => {
      toast.success(t('datasource.conn.deleted', { name }))
      if (activeName === name) {
        setActiveName('')
        setWorkbenchOpen(false)
      }
      void queryClient.invalidateQueries({ queryKey: ['datasources'] })
    },
    onError: error => toast.error(t('datasource.common.deleteFailed', { error: errorText(error) })),
  })

  const openEditor = (item?: DataSource) => {
    setTestResult(null)
    setEditingIsNew(!item)
    setEditing(item ? toDraft(item) : { ...EMPTY_DRAFT })
  }

  const updateDraft = (patch: Partial<Draft>) => {
    setEditing(prev => (prev ? { ...prev, ...patch } : prev))
    setTestResult(null)
  }

  const runTest = async () => {
    if (!editing) return
    setTesting(true)
    try {
      const result = await api.testDataSource(toPayload(editing))
      setTestResult(result)
      if (!result.ok) toast.error(t('datasource.conn.connectFailedPlain', { message: result.message }))
    } catch (error) {
      toast.error(t('datasource.conn.testFailed', { error: errorText(error) }))
    } finally {
      setTesting(false)
    }
  }

  const testSaved = async (item: DataSource) => {
    try {
      const result = await api.testDataSource(item)
      if (result.ok) {
        toast.success(t('datasource.conn.connectOk', { name: item.name, latency: result.latency_ms.toFixed(1) }))
      } else {
        toast.error(t('datasource.conn.connectFailed', { name: item.name, message: result.message }))
      }
    } catch (error) {
      toast.error(t('datasource.conn.testFailed', { error: errorText(error) }))
    }
  }

  const remove = async (item: DataSource) => {
    const ok = await confirm({
      title: t('datasource.conn.delete.title'),
      message: t('datasource.conn.delete.message', { name: item.name }),
      confirmText: t('datasource.common.delete'),
      danger: true,
    })
    if (ok) deleteMutation.mutate(item.name)
  }

  /** 没有可用连接时给出明确反馈，而不是点了没反应 */
  const requireSQL = (): DataSource | undefined => {
    if (!active) {
      toast.info(t('datasource.conn.pickFirst'))
      return undefined
    }
    if (active.type !== 'sql') {
      toast.info(t('datasource.conn.notSql', { name: active.name }))
      return undefined
    }
    return active
  }

  const openQuery = (name?: string) => {
    const target = name ?? active?.name
    if (!target) {
      toast.info(t('datasource.conn.pickFirst'))
      return
    }
    setActiveName(target)
    setErOpen(false)
    setListOpen(false)
    setTableKey('')
    setHistorySeq(0)
    setWorkbenchOpen(true)
  }

  /** 打开表清单：同样收掉查询台 / ER / 表信息，主区只留一个视图 */
  const openList = (name?: string, schema = '') => {
    if (!requireSQL()) return
    if (name) setActiveName(name)
    setListSchema(schema)
    setWorkbenchOpen(false)
    setErOpen(false)
    setTableKey('')
    setListOpen(true)
  }

  /** 打开历史查询：进入查询台并展开历史抽屉 */
  const openHistory = () => {
    const target = requireSQL()
    if (!target) return
    setActiveName(target.name)
    setErOpen(false)
    setListOpen(false)
    setTableKey('')
    setWorkbenchOpen(true)
    setHistorySeq(prev => prev + 1)
  }

  /** 测试当前连接：没选连接时提示，避免按钮看起来失效 */
  const testCurrent = () => {
    if (!active) {
      toast.info(t('datasource.conn.pickFirst'))
      return
    }
    void testSaved(active)
  }

  return (
    <>
      <Panel className="ds-panel">
        <PanelHead
          title={t('datasource.panel.title')}
          subtitle={
            items.length > 0
              ? t('datasource.panel.subtitleCount', { count: items.length })
              : t('datasource.panel.subtitle')
          }
          actions={
            <>
              {active ? (
                <button
                  type="button"
                  className="btn btn-sm btn-ghost"
                  onClick={() => openQuery(active.name)}
                  title={
                    t(
                      active.type === 'sql'
                        ? 'datasource.conn.openQueryTitle'
                        : 'datasource.conn.openConsoleTitle',
                      { name: active.name },
                    )
                  }
                >
                  <Table2 size={15} strokeWidth={1.8} />
                  {active.type === 'sql' ? t('datasource.query.new') : t('datasource.console.open')}
                </button>
              ) : null}
              {active?.type === 'sql' ? (
                <button
                  type="button"
                  className="btn btn-sm btn-ghost"
                  onClick={() => {
                    setErOpen(true)
                    setWorkbenchOpen(false)
                    setListOpen(false)
                    setTableKey('')
                  }}
                  title={t('datasource.er.hint')}
                >
                  <Network size={15} strokeWidth={1.8} />
                  {t('datasource.er.title')}
                </button>
              ) : null}
              <button type="button" className="btn btn-sm btn-primary" onClick={() => openEditor()}>
                <Plus size={15} strokeWidth={1.8} />
                {t('datasource.conn.new')}
              </button>
              <button
                type="button"
                className="btn btn-sm btn-ghost"
                title={t('datasource.conn.refreshHint')}
                onClick={() => void listQuery.refetch()}
              >
                <RefreshCw size={15} strokeWidth={1.8} />
              </button>
            </>
          }
        />

        {listQuery.isPending ? (
          <div className="p-5">
            <TableSkeleton rows={3} />
          </div>
        ) : listQuery.isError ? (
          <div className="p-5">
            <EmptyState
              icon="!"
              title={t('datasource.loadFailed')}
              hint={errorText(listQuery.error)}
              action={
                <button
                  type="button"
                  className="btn btn-sm"
                  onClick={() => void listQuery.refetch()}
                >
                  {t('components.common.retry')}
                </button>
              }
            />
          </div>
        ) : items.length === 0 ? (
          <div className="p-5">
            <EmptyState
              icon="🔌"
              title={t('datasource.conn.emptyTitle')}
              hint={t('datasource.conn.emptyHint')}
              action={
                <button type="button" className="btn btn-sm btn-primary" onClick={() => openEditor()}>
                  {t('datasource.conn.new')}
                </button>
              }
            />
          </div>
        ) : (
          <div className="dbx">
            <div className="dbx__body">
              <aside className="dbx__sidebar" style={{ width: sidebar.width }}>
                <div className="dbx__side-tools">
                  <span>{t('datasource.conn.count', { count: items.length })}</span>
                  <button
                    type="button"
                    title={t('datasource.common.refresh')}
                    onClick={() => void listQuery.refetch()}
                  >
                    <RefreshCw size={12} strokeWidth={2} />
                  </button>
                  <button type="button" title={t('datasource.conn.new')} onClick={() => openEditor()}>
                    <Plus size={12} strokeWidth={2} />
                  </button>
                  {active ? (
                    <>
                      <button
                        type="button"
                        title={t('datasource.conn.testCurrentTitle')}
                        onClick={testCurrent}
                      >
                        <PlugZap size={12} strokeWidth={2} />
                      </button>
                      <button
                        type="button"
                        title={t('datasource.conn.editCurrent')}
                        onClick={() => openEditor(active)}
                      >
                        <Pencil size={12} strokeWidth={2} />
                      </button>
                      <button
                        type="button"
                        className="is-danger"
                        title={t('datasource.conn.deleteCurrent')}
                        onClick={() => void remove(active)}
                      >
                        <Trash2 size={12} strokeWidth={2} />
                      </button>
                    </>
                  ) : null}
                </div>

            <div className="dbx__search is-conn">
              <Search size={11} strokeWidth={2} />
              <input
                value={connKeyword}
                onChange={event => setConnKeyword(event.target.value)}
                placeholder={t('datasource.conn.searchPlaceholder')}
              />
              {connKeyword ? (
                <button type="button" title={t('datasource.common.clear')} onClick={() => setConnKeyword('')}>
                  <X size={11} strokeWidth={2} />
                </button>
              ) : null}
            </div>

            <div className="dbx__conn-list">
              {listQuery.isPending ? (
                <p className="dbx__hint">{t('datasource.common.loading')}</p>
              ) : items.length === 0 ? (
                <p className="dbx__hint">
                  {t('datasource.conn.emptyTitle')}
                  <br />
                  {t('datasource.conn.emptyHint')}
                </p>
              ) : visibleItems.length === 0 ? (
                <p className="dbx__hint">{t('datasource.conn.noMatch', { keyword: connKeyword.trim() })}</p>
              ) : (
                visibleItems.map(item => (
                  <div
                    key={item.name}
                    className={item.name === active?.name ? 'dbx__conn is-active' : 'dbx__conn'}
                    onContextMenu={event => {
                      event.preventDefault()
                      setActiveName(item.name)
                      openConnMenu(item, event.clientX, event.clientY)
                    }}
                  >
                    <button
                      type="button"
                      className="dbx__conn-main"
                      onClick={() => setActiveName(item.name)}
                      onDoubleClick={() => {
                        openQuery(item.name)
                      }}
                      title={t('datasource.conn.itemTitle', { name: item.name, target: targetOf(item) })}
                    >
                      <DbIcon item={item} size={13} />
                      <span className="dbx__conn-name">{item.name}</span>
                      <span className="dbx__conn-type">{TYPE_LABEL[item.type]}</span>
                    </button>
                    <button
                      type="button"
                      className="dbx__conn-more"
                      title={t('datasource.conn.more')}
                      onClick={event => {
                        event.stopPropagation()
                        setActiveName(item.name)
                        const rect = event.currentTarget.getBoundingClientRect()
                        openConnMenu(item, rect.right - 172, rect.bottom + 2)
                      }}
                    >
                      <MoreHorizontal size={13} strokeWidth={2} />
                    </button>
                  </div>
                ))
              )}
            </div>

            {active?.type === 'sql' ? (
              <SchemaTree
                key={active.name}
                source={active}
                onInsert={table => {
                  setInsert({ sql: selectStatementOf(table), seq: Date.now() })
                  setHistorySeq(0)
                  setWorkbenchOpen(true)
                  setTableKey('')
                }}
                onOpenTable={(table: SQLTable) => {
                  setTableKey(table.schema ? `${table.schema}.${table.name}` : table.name)
                  setWorkbenchOpen(false)
                  setListOpen(false)
                }}
                onBrowseTables={schema => openList(active.name, schema)}
              />
            ) : active ? (
              <p className="dbx__hint">{t('datasource.conn.sqlSchemaHint')}</p>
            ) : null}
          </aside>

          <DragHandle onPointerDown={sidebar.start} title={t('datasource.layout.dragSidebar')} />

          <main className="dbx__main">
            {workbenchOpen && active ? (
              <>
                <div className="dbw__bar">
                  <DbIcon item={active} size={13} />
                  <span className="dbw__bar-name">{active.name}</span>
                  <span className="dbw__chip">
                    {active.type === 'sql' ? active.driver || 'mysql' : TYPE_LABEL[active.type]}
                  </span>
                  <span className="dbw__dsn" title={targetOf(active)}>
                    {targetOf(active)}
                  </span>
                  <span className="dbw__bar-actions">
                    <button
                      type="button"
                      className="dbw__ghost"
                      onClick={() => {
                        setHistorySeq(0)
                        setWorkbenchOpen(false)
                      }}
                    >
                      <History size={12} strokeWidth={2} />
                      {t('datasource.welcome.title')}
                    </button>
                  </span>
                </div>
                {active.type === 'sql' ? (
                  <SQLWorkbench
                    key={active.name}
                    source={active}
                    insert={insert}
                    openHistorySeq={historySeq}
                  />
                ) : active.type === 'redis' ? (
                  <RedisConsole key={active.name} source={active} />
                ) : (
                  <KafkaConsole key={active.name} source={active} />
                )}
              </>
            ) : erOpen && active?.type === 'sql' ? (
              <ERDiagramView
                source={active}
                onBack={() => setErOpen(false)}
                onOpenTable={name => {
                  setTableKey(name)
                  setErOpen(false)
                }}
              />
            ) : listOpen && active?.type === 'sql' ? (
              <TableList
                source={active}
                schema={listSchema}
                onSchemaChange={setListSchema}
                onOpenTable={key => {
                  setTableKey(key)
                  setListOpen(false)
                }}
                onQuery={key => {
                  setInsert({ sql: `SELECT * FROM ${key} LIMIT 100;`, seq: Date.now() })
                  setListOpen(false)
                  setHistorySeq(0)
                  setWorkbenchOpen(true)
                }}
              />
            ) : tableKey && active ? (
              <TableInfo
                source={active}
                tableKey={tableKey}
                onBack={() => setTableKey('')}
                onQuery={() => {
                  const name = tableKey
                  setInsert({ sql: `SELECT * FROM ${name} LIMIT 100;`, seq: Date.now() })
                  setTableKey('')
                  setHistorySeq(0)
                  setWorkbenchOpen(true)
                }}
              />
            ) : (
              <div className="dbx__welcome">
                <div className="kpi-grid">
                  <Kpi label={t('datasource.stat.connections')} value={items.length} />
                  <Kpi label={t('datasource.stat.sqlQueryable')} value={sqlCount} />
                  <Kpi label={t('datasource.stat.recentQueries')} value={recentCount} />
                </div>

                <div className="dbx__grid2">
                  <div className="dbx__card">
                    <div className="dbx__card-head">
                      <Sparkles size={13} strokeWidth={2} />
                      {t('datasource.welcome.quickStart')}
                    </div>
                    {items.length === 0 ? (
                      <div className="dbx__card-empty">
                        <p className="dbx__card-hint">{t('datasource.welcome.emptyHint')}</p>
                        <button type="button" className="btn btn-sm" onClick={() => openEditor()}>
                          <Plus size={13} strokeWidth={2} />
                          {t('datasource.conn.new')}
                        </button>
                      </div>
                    ) : (
                      items.map(item => (
                        <button
                          key={item.name}
                          type="button"
                          className="dbx__quick"
                          onClick={() => openQuery(item.name)}
                        >
                          <DbIcon item={item} size={18} />
                          <span className="dbx__quick-main">
                            <span className="dbx__quick-name">{item.name}</span>
                            <span className="dbx__quick-meta">
                              {item.type === 'sql' ? item.driver || 'mysql' : TYPE_LABEL[item.type]}
                              {' · '}
                              {targetOf(item)}
                            </span>
                          </span>
                          <ExternalLink size={13} strokeWidth={1.8} className="dbx__quick-open" />
                        </button>
                      ))
                    )}
                  </div>

                  <div className="dbx__card">
                    <div className="dbx__card-head">
                      <Settings2 size={13} strokeWidth={2} />
                      {t('datasource.welcome.commonActions')}
                    </div>
                    <button type="button" className="dbx__action" onClick={() => openEditor()}>
                      <Plus size={13} strokeWidth={2} />
                      {t('datasource.conn.new')}
                    </button>
                    <button type="button" className="dbx__action" onClick={() => openQuery(active?.name)}>
                      <Table2 size={13} strokeWidth={2} />
                      {t('datasource.query.new')}
                    </button>
                    <button
                      type="button"
                      className="dbx__action"
                      onClick={() => openList(active?.name)}
                    >
                      <Rows3 size={13} strokeWidth={2} />
                      {t('datasource.tables.title')}
                    </button>
                    <button type="button" className="dbx__action" onClick={openHistory}>
                      <History size={13} strokeWidth={2} />
                      {t('datasource.history.open')}
                    </button>
                    <button type="button" className="dbx__action" onClick={testCurrent}>
                      <PlugZap size={13} strokeWidth={2} />
                      {t('datasource.conn.testCurrent')}
                    </button>
                  </div>
                </div>

                {active ? (
                  <p className="dbx__footer">
                    {t('datasource.welcome.footer', {
                      name: active.name,
                      time: active.updated_at ? formatDateTime(active.updated_at) : '—',
                    })}
                  </p>
                ) : null}
              </div>
            )}
          </main>
        </div>
          </div>
        )}

        <div className="border-t border-border px-5 py-3 text-xs leading-relaxed text-muted-fg">
          {t('datasource.panel.footnote')}
        </div>
      </Panel>

      {connMenu ? (
        <div
          className="dbx__ctx"
          style={{ left: connMenu.x, top: connMenu.y }}
          role="menu"
          onPointerDown={event => event.stopPropagation()}
        >
          <button
            type="button"
            className="dbx__ctx-item"
            onClick={() => {
              openQuery(connMenu.item.name)
              setConnMenu(null)
            }}
          >
            <Table2 size={12} strokeWidth={1.9} />
            {connMenu.item.type === 'sql' ? t('datasource.query.open') : t('datasource.console.open')}
          </button>
          <button
            type="button"
            className="dbx__ctx-item"
            disabled={connMenu.item.type !== 'sql'}
            onClick={() => {
              openList(connMenu.item.name)
              setConnMenu(null)
            }}
          >
            <Rows3 size={12} strokeWidth={1.9} />
            {t('datasource.tables.browse')}
          </button>
          <button
            type="button"
            className="dbx__ctx-item"
            onClick={() => {
              openEditor(connMenu.item)
              setConnMenu(null)
            }}
          >
            <Settings2 size={12} strokeWidth={1.9} />
            {t('datasource.conn.edit')}
          </button>
          <button
            type="button"
            className="dbx__ctx-item"
            onClick={() => {
              void testSaved(connMenu.item)
              setConnMenu(null)
            }}
          >
            <PlugZap size={12} strokeWidth={1.9} />
            {t('datasource.conn.testOnce')}
          </button>
          <button
            type="button"
            className="dbx__ctx-item"
            onClick={() => {
              const name = connMenu.item.name
              void copyText(name).then(ok => {
                if (ok) toast.success(t('datasource.common.copied', { name }))
                else toast.error(t('datasource.conn.copyFailedManual'))
              })
              setConnMenu(null)
            }}
          >
            <Copy size={12} strokeWidth={1.9} />
            {t('datasource.conn.copyName')}
          </button>
          <span className="dbx__ctx-sep" />
          <button
            type="button"
            className="dbx__ctx-item is-danger"
            onClick={() => {
              const target = connMenu.item
              setConnMenu(null)
              void remove(target)
            }}
          >
            <Trash2 size={12} strokeWidth={1.9} />
            {t('datasource.conn.delete')}
          </button>
        </div>
      ) : null}

      {editing ? (
        <ConnectionDialog
          value={editing}
          isNew={editingIsNew}
          saving={saveMutation.isPending}
          testing={testing}
          testResult={testResult}
          onChange={updateDraft}
          onTest={() => void runTest()}
          onSave={() => {
            if (!editing.name.trim()) {
              toast.error(t('datasource.conn.nameRequired'))
              return
            }
            saveMutation.mutate(editing)
          }}
          onClose={() => setEditing(null)}
        />
      ) : null}
    </>
  )
}
