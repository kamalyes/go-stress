import { useEffect, useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  Copy,
  Database,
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
import { useConfirm } from '@/components/confirm'
import { DragHandle, useDragWidth } from '@/components/drag-handle'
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
 * 版面照 dbx 来：顶部一条应用工具条，左侧 200px 连接树，
 * 主区未开查询时是欢迎仪表盘，点连接/新建查询才进入编辑器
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
      toast.success(`数据源 ${saved.name} 已保存`)
      setEditing(null)
      setTestResult(null)
      setActiveName(saved.name)
      void queryClient.invalidateQueries({ queryKey: ['datasources'] })
    },
    onError: error => toast.error(`保存失败：${errorText(error)}`),
  })

  const deleteMutation = useMutation({
    mutationFn: (name: string) => api.deleteDataSource(name),
    onSuccess: (_data, name) => {
      toast.success(`数据源 ${name} 已删除`)
      if (activeName === name) {
        setActiveName('')
        setWorkbenchOpen(false)
      }
      void queryClient.invalidateQueries({ queryKey: ['datasources'] })
    },
    onError: error => toast.error(`删除失败：${errorText(error)}`),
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
      if (!result.ok) toast.error(`连接失败：${result.message}`)
    } catch (error) {
      toast.error(`试连失败：${errorText(error)}`)
    } finally {
      setTesting(false)
    }
  }

  const testSaved = async (item: DataSource) => {
    try {
      const result = await api.testDataSource(item)
      if (result.ok) {
        toast.success(`${item.name} 连接成功（${result.latency_ms.toFixed(1)} ms）`)
      } else {
        toast.error(`${item.name} 连接失败：${result.message}`)
      }
    } catch (error) {
      toast.error(`试连失败：${errorText(error)}`)
    }
  }

  const remove = async (item: DataSource) => {
    const ok = await confirm({
      title: '删除数据源',
      message: `删除后已装配好的任务不受影响，但新建任务将无法再选择「${item.name}」`,
      confirmText: '删除',
      danger: true,
    })
    if (ok) deleteMutation.mutate(item.name)
  }

  /** 没有可用连接时给出明确反馈，而不是点了没反应 */
  const requireSQL = (): DataSource | undefined => {
    if (!active) {
      toast.info('还没有连接，先新建或选择一个连接')
      return undefined
    }
    if (active.type !== 'sql') {
      toast.info(`${active.name} 不是 SQL 连接，请选择一个 SQL 连接`)
      return undefined
    }
    return active
  }

  const openQuery = (name?: string) => {
    const target = name ?? active?.name
    if (!target) {
      toast.info('还没有连接，先新建或选择一个连接')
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
      toast.info('还没有连接，先新建或选择一个连接')
      return
    }
    void testSaved(active)
  }

  return (
    <>
      <div className="dbx">
        <div className="dbx__appbar">
          <span className="dbx__brand">
            <Database size={14} strokeWidth={2} />
            数据源
          </span>
          <button type="button" className="dbx__menu-item" onClick={() => openEditor()}>
            <Plus size={13} strokeWidth={1.9} />
            新建连接
          </button>
          <button
            type="button"
            className="dbx__menu-item"
            onClick={() => openQuery(active?.name)}
            title={active ? `打开 ${active.name} 的${active.type === 'sql' ? '查询台' : '控制台'}` : '先新建或选择一个连接'}
          >
            <Table2 size={13} strokeWidth={1.9} />
            {active?.type === 'sql' ? '新建查询' : '打开控制台'}
          </button>
          <button
            type="button"
            className={listOpen ? 'dbx__menu-item is-active' : 'dbx__menu-item'}
            onClick={() => openList(active?.name)}
            title="按 dbx 的表页浏览表、行数、大小与更新时间"
          >
            <Rows3 size={13} strokeWidth={1.9} />
            表清单
          </button>
          <button
            type="button"
            className="dbx__menu-item"
            onClick={() => {
              if (!requireSQL()) return
              setErOpen(true)
              setWorkbenchOpen(false)
              setListOpen(false)
              setTableKey('')
            }}
            title="按外键关系画 ER 图"
          >
            <Network size={13} strokeWidth={1.9} />
            ER 图
          </button>
          <button
            type="button"
            className="dbx__menu-item"
            onClick={() => void listQuery.refetch()}
            title="刷新连接与结构"
          >
            <RefreshCw size={13} strokeWidth={1.9} />
            刷新
          </button>
          <button
            type="button"
            className="dbx__menu-item"
            onClick={() => {
              if (!active) {
                toast.info('还没有连接，先新建或选择一个连接')
                return
              }
              openEditor(active)
            }}
          >
            <Settings2 size={13} strokeWidth={1.9} />
            连接设置
          </button>
          <span className="dbx__appbar-right">
            <button
              type="button"
              className="dbx__icon-btn"
              title="试连当前连接"
              onClick={testCurrent}
            >
              <PlugZap size={14} strokeWidth={1.8} />
            </button>
            <button
              type="button"
              className="dbx__icon-btn"
              title="编辑当前连接"
              onClick={() => {
                if (!active) {
                  toast.info('还没有连接，先新建或选择一个连接')
                  return
                }
                openEditor(active)
              }}
            >
              <Pencil size={14} strokeWidth={1.8} />
            </button>
            <button
              type="button"
              className="dbx__icon-btn is-danger"
              title="删除当前连接"
              onClick={() => {
                if (!active) {
                  toast.info('还没有连接，先新建或选择一个连接')
                  return
                }
                void remove(active)
              }}
            >
              <Trash2 size={14} strokeWidth={1.8} />
            </button>
          </span>
        </div>

        <div className="dbx__body">
          <aside className="dbx__sidebar" style={{ width: sidebar.width }}>
            <div className="dbx__side-tools">
              <span>连接 {items.length}</span>
              <button type="button" title="刷新" onClick={() => void listQuery.refetch()}>
                <RefreshCw size={12} strokeWidth={2} />
              </button>
              <button type="button" title="新增连接" onClick={() => openEditor()}>
                <Plus size={12} strokeWidth={2} />
              </button>
            </div>

            <div className="dbx__search is-conn">
              <Search size={11} strokeWidth={2} />
              <input
                value={connKeyword}
                onChange={event => setConnKeyword(event.target.value)}
                placeholder="搜索连接"
              />
              {connKeyword ? (
                <button type="button" title="清空" onClick={() => setConnKeyword('')}>
                  <X size={11} strokeWidth={2} />
                </button>
              ) : null}
            </div>

            <div className="dbx__conn-list">
              {listQuery.isPending ? (
                <p className="dbx__hint">加载中…</p>
              ) : items.length === 0 ? (
                <p className="dbx__hint">
                  还没有连接
                  <br />
                  新建一个 SQL / Redis / Kafka 连接，压测任务也能直接复用
                </p>
              ) : visibleItems.length === 0 ? (
                <p className="dbx__hint">没有叫「{connKeyword.trim()}」的连接</p>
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
                      title={`${item.name} · ${targetOf(item)}（双击打开查询，右键更多操作）`}
                    >
                      <DbIcon item={item} size={13} />
                      <span className="dbx__conn-name">{item.name}</span>
                      <span className="dbx__conn-type">{TYPE_LABEL[item.type]}</span>
                    </button>
                    <button
                      type="button"
                      className="dbx__conn-more"
                      title="更多操作"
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
              <p className="dbx__hint">选中 SQL 连接后，这里会列出库表结构</p>
            ) : null}
          </aside>

          <DragHandle onPointerDown={sidebar.start} title="拖动调整侧栏宽度" />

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
                      欢迎页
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
                <div className="dbx__stats">
                  <div className="dbx__stat">
                    <span className="dbx__stat-label">
                      <Database size={12} strokeWidth={2} />
                      连接
                    </span>
                    <span className="dbx__stat-value">{items.length}</span>
                  </div>
                  <div className="dbx__stat">
                    <span className="dbx__stat-label">
                      <Table2 size={12} strokeWidth={2} />
                      可查询 SQL
                    </span>
                    <span className="dbx__stat-value">{sqlCount}</span>
                  </div>
                  <div className="dbx__stat">
                    <span className="dbx__stat-label">
                      <History size={12} strokeWidth={2} />
                      最近查询
                    </span>
                    <span className="dbx__stat-value">{recentCount}</span>
                  </div>
                </div>

                <div className="dbx__grid2">
                  <div className="dbx__card">
                    <div className="dbx__card-head">
                      <Sparkles size={13} strokeWidth={2} />
                      快速开始
                    </div>
                    {items.length === 0 ? (
                      <div className="dbx__card-empty">
                        <p className="dbx__card-hint">还没有连接，先新建一个再开始查询</p>
                        <button type="button" className="btn btn-sm" onClick={() => openEditor()}>
                          <Plus size={13} strokeWidth={2} />
                          新建连接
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
                      常用操作
                    </div>
                    <button type="button" className="dbx__action" onClick={() => openEditor()}>
                      <Plus size={13} strokeWidth={2} />
                      新建连接
                    </button>
                    <button type="button" className="dbx__action" onClick={() => openQuery(active?.name)}>
                      <Table2 size={13} strokeWidth={2} />
                      新建查询
                    </button>
                    <button
                      type="button"
                      className="dbx__action"
                      onClick={() => openList(active?.name)}
                    >
                      <Rows3 size={13} strokeWidth={2} />
                      表清单
                    </button>
                    <button type="button" className="dbx__action" onClick={openHistory}>
                      <History size={13} strokeWidth={2} />
                      历史查询
                    </button>
                    <button type="button" className="dbx__action" onClick={testCurrent}>
                      <PlugZap size={13} strokeWidth={2} />
                      测试当前连接
                    </button>
                  </div>
                </div>

                {active ? (
                  <p className="dbx__footer">
                    {active.name} · 最后更新 {active.updated_at ? formatDateTime(active.updated_at) : '—'}
                  </p>
                ) : null}
              </div>
            )}
          </main>
        </div>
      </div>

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
            {connMenu.item.type === 'sql' ? '打开查询' : '打开控制台'}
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
            浏览表清单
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
            编辑连接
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
            试连一次
          </button>
          <button
            type="button"
            className="dbx__ctx-item"
            onClick={() => {
              const name = connMenu.item.name
              void copyText(name).then(ok => {
                if (ok) toast.success(`已复制 ${name}`)
                else toast.error('复制失败，手动选中连接名吧')
              })
              setConnMenu(null)
            }}
          >
            <Copy size={12} strokeWidth={1.9} />
            复制名称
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
            删除连接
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
              toast.error('请先填写连接名称')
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
