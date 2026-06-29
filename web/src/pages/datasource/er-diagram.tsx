import { useMemo, useRef, useState, type PointerEvent as ReactPointerEvent } from 'react'
import { useQuery } from '@tanstack/react-query'
import { KeyRound, Link2, RefreshCw, ZoomIn, ZoomOut } from 'lucide-react'
import { api, errorText, type DataSource, type ERTable } from '@/lib/api'
import { useI18n } from '@/lib/i18n'

const CARD_W = 230
const HEADER_H = 30
const ROW_H = 19
const GAP_X = 110
const GAP_Y = 44
const PER_COLUMN = 4

interface Position {
  x: number
  y: number
}

function tableKey(table: ERTable): string {
  return table.schema ? `${table.schema}.${table.name}` : table.name
}

function cardHeight(table: ERTable): number {
  return HEADER_H + Math.min(table.columns?.length ?? 0, 14) * ROW_H + 6
}

/**
 * ER 图：表盒子可拖动，外键连成曲线
 *
 * 布局先按列排好（每列 4 张），用户拖过之后按拖的位置画线；
 * 表头点一下直接进「表信息」，看字段、索引与 DDL
 */
export function ERDiagramView({
  source,
  onOpenTable,
  onBack,
}: {
  source: DataSource
  onOpenTable: (table: string) => void
  onBack: () => void
}) {
  const { t } = useI18n()
  const query = useQuery({
    queryKey: ['sql-er', source.name],
    queryFn: () => api.sqlER(source.name),
    staleTime: 60_000,
  })
  const tables = useMemo(() => query.data?.tables ?? [], [query.data])
  const relations = query.data?.relations ?? []

  const [positions, setPositions] = useState<Record<string, Position>>({})
  const [zoom, setZoom] = useState(1)
  const dragRef = useRef<{ key: string; startX: number; startY: number; origin: Position } | null>(null)

  const layout = useMemo(() => {
    const result: Record<string, Position> = {}
    const columnHeights: number[] = []
    tables.forEach((table, index) => {
      const column = Math.floor(index / PER_COLUMN)
      const y = columnHeights[column] ?? 0
      result[tableKey(table)] = { x: column * (CARD_W + GAP_X), y }
      columnHeights[column] = y + cardHeight(table) + GAP_Y
    })
    return result
  }, [tables])

  const positionOf = (key: string): Position => positions[key] ?? layout[key] ?? { x: 0, y: 0 }

  const bounds = useMemo(() => {
    let width = 0
    let height = 0
    for (const table of tables) {
      const position = positionOf(tableKey(table))
      width = Math.max(width, position.x + CARD_W)
      height = Math.max(height, position.y + cardHeight(table))
    }
    return { width: width + 40, height: height + 40 }
    // positionOf 依赖 positions/layout，两者都在依赖里
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [tables, positions, layout])

  const startDrag = (event: ReactPointerEvent, table: ERTable) => {
    event.preventDefault()
    const key = tableKey(table)
    const origin = positionOf(key)
    dragRef.current = { key, startX: event.clientX, startY: event.clientY, origin }
    const onMove = (moveEvent: PointerEvent) => {
      const drag = dragRef.current
      if (!drag) return
      const next = {
        x: Math.max(0, drag.origin.x + (moveEvent.clientX - drag.startX) / zoom),
        y: Math.max(0, drag.origin.y + (moveEvent.clientY - drag.startY) / zoom),
      }
      setPositions(previous => ({ ...previous, [drag.key]: next }))
    }
    const onUp = () => {
      dragRef.current = null
      window.removeEventListener('pointermove', onMove)
      window.removeEventListener('pointerup', onUp)
    }
    window.addEventListener('pointermove', onMove)
    window.addEventListener('pointerup', onUp)
  }

  const edges = useMemo(() => {
    const boxes = new Map<string, Position>()
    for (const table of tables) boxes.set(tableKey(table), positionOf(tableKey(table)))
    return relations
      .map((relation, index) => {
        const fromKey = relation.from_schema
          ? `${relation.from_schema}.${relation.from_table}`
          : relation.from_table
        const toKey = relation.to_schema
          ? `${relation.to_schema}.${relation.to_table}`
          : relation.to_table
        const from = boxes.get(fromKey)
        const to = boxes.get(toKey)
        if (!from || !to) return null
        const startX = from.x + CARD_W
        const startY = from.y + HEADER_H / 2
        const endX = to.x
        const endY = to.y + HEADER_H / 2
        const curve = Math.max(40, Math.abs(endX - startX) / 2)
        return {
          id: `${fromKey}-${toKey}-${index}`,
          path: `M ${startX} ${startY} C ${startX + curve} ${startY}, ${endX - curve} ${endY}, ${endX} ${endY}`,
        }
      })
      .filter((item): item is { id: string; path: string } => Boolean(item))
    // positionOf 依赖 positions/layout
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [relations, tables, positions, layout])

  return (
    <div className="dbx__er">
      <div className="dbx__er-bar">
        <span className="dbw__bar-name">{source.name}</span>
        <span className="dbw__chip">{t('datasource.er.title')}</span>
        <span className="dbw__dsn">
          {t('datasource.er.summary', { tables: tables.length, relations: relations.length })}
          {query.data?.truncated ? t('datasource.er.truncated') : ''}
        </span>
        <span className="dbw__bar-actions">
          <button type="button" className="dbw__ghost" onClick={() => setZoom(value => Math.max(0.5, value - 0.1))}>
            <ZoomOut size={11} strokeWidth={2} />
          </button>
          <span className="dbx__er-zoom">{Math.round(zoom * 100)}%</span>
          <button type="button" className="dbw__ghost" onClick={() => setZoom(value => Math.min(1.6, value + 0.1))}>
            <ZoomIn size={11} strokeWidth={2} />
          </button>
          <button
            type="button"
            className="dbw__ghost"
            onClick={() => {
              setPositions({})
              setZoom(1)
            }}
          >
            {t('datasource.er.relayout')}
          </button>
          <button type="button" className="dbw__ghost" onClick={() => void query.refetch()}>
            <RefreshCw size={11} strokeWidth={2} />
            {t('datasource.common.refresh')}
          </button>
          <button type="button" className="dbw__ghost" onClick={onBack}>
            {t('datasource.welcome.title')}
          </button>
        </span>
      </div>

      {query.isLoading ? (
        <p className="dbx__hint">{t('datasource.er.loading')}</p>
      ) : query.isError ? (
        <p className="dbx__hint is-danger">{errorText(query.error)}</p>
      ) : tables.length === 0 ? (
        <p className="dbx__hint">{t('datasource.er.empty')}</p>
      ) : (
        <div className="dbx__er-canvas">
          <div
            className="dbx__er-inner"
            style={{
              width: bounds.width,
              height: bounds.height,
              transform: `scale(${zoom})`,
              transformOrigin: '0 0',
            }}
          >
            <svg className="dbx__er-edges" width={bounds.width} height={bounds.height}>
              <defs>
                <marker id="er-arrow" markerWidth="8" markerHeight="8" refX="7" refY="4" orient="auto">
                  <path d="M0,0 L8,4 L0,8 z" fill="currentColor" />
                </marker>
              </defs>
              {edges.map(edge => (
                <path key={edge.id} d={edge.path} markerEnd="url(#er-arrow)" />
              ))}
            </svg>

            {tables.map(table => {
              const key = tableKey(table)
              const position = positionOf(key)
              const columns = table.columns ?? []
              return (
                <div
                  key={key}
                  className="dbx__er-table"
                  style={{ left: position.x, top: position.y, width: CARD_W }}
                >
                  <div
                    className="dbx__er-table-head"
                    onPointerDown={event => startDrag(event, table)}
                    onDoubleClick={() => onOpenTable(key)}
                    title={t('datasource.er.tableTitle', { key })}
                  >
                    <span className="dbx__er-table-name">{table.name}</span>
                    <span className="dbx__er-table-schema">{table.schema || ''}</span>
                  </div>
                  <div className="dbx__er-table-body">
                    {columns.slice(0, 14).map(column => (
                      <div key={column.name} className="dbx__er-column">
                        {column.primary ? (
                          <KeyRound size={9} strokeWidth={2.2} className="dbx__er-pk" />
                        ) : column.foreign ? (
                          <Link2 size={9} strokeWidth={2.2} className="dbx__er-fk" />
                        ) : (
                          <span className="dbx__er-dot" />
                        )}
                        <span className="dbx__er-column-name">{column.name}</span>
                        <span className="dbx__er-column-type">{column.type}</span>
                      </div>
                    ))}
                    {columns.length > 14 ? (
                      <div className="dbx__er-more">{t('datasource.er.moreColumns', { count: columns.length - 14 })}</div>
                    ) : null}
                  </div>
                </div>
              )
            })}
          </div>
        </div>
      )}
    </div>
  )
}
