/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 10:40:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @FilePath: \go-stress\web\src\pages\datasource\table-list.tsx
 * @Description: 表清单：对齐 dbx 的「表」页，列出名称 / 类型 / 行数 / 注释 / 大小 / 更新时间
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
import { Select } from '@/components/select'
import { useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import {
  ArrowDown,
  ArrowUp,
  ChevronDown,
  Copy,
  LayoutGrid,
  Play,
  RefreshCw,
  Rows3,
  Search,
  Table2,
  X,
} from 'lucide-react'
import { toast } from 'sonner'
import { api, errorText, type DataSource, type SQLTable } from '@/lib/api'

/** 表清单：按 dbx 的「表」页排版，搜索、schema 过滤、排序、复制名称都在顶部 */
export function TableList({
  source,
  schema,
  onSchemaChange,
  onOpenTable,
  onQuery,
}: {
  source: DataSource
  /** 受控的 schema 过滤：空串表示全部 */
  schema: string
  onSchemaChange: (schema: string) => void
  onOpenTable: (tableKey: string) => void
  onQuery: (tableKey: string) => void
}) {
  const [keyword, setKeyword] = useState('')
  const [ascending, setAscending] = useState(true)
  const [mode, setMode] = useState<'list' | 'grid'>('list')
  const schemaQuery = useQuery({
    queryKey: ['sql-schema', source.name],
    queryFn: () => api.sqlSchema(source.name),
    staleTime: 30_000,
  })

  const tables = useMemo(() => schemaQuery.data?.tables ?? [], [schemaQuery.data])
  const schemas = useMemo(() => {
    const seen = new Set<string>()
    for (const table of tables) {
      if (table.schema) seen.add(table.schema)
    }
    return [...seen].sort((left, right) => left.localeCompare(right))
  }, [tables])

  const visible = useMemo(() => {
    const query = keyword.trim().toLowerCase()
    return tables
      .filter(table => (schema ? table.schema === schema : true))
      .filter(table =>
        query ? `${table.name} ${table.comment ?? ''} ${table.kind}`.toLowerCase().includes(query) : true,
      )
      .slice()
      .sort((left, right) => (ascending ? 1 : -1) * left.name.localeCompare(right.name))
  }, [tables, schema, keyword, ascending])

  const copyNames = () => {
    if (visible.length === 0) {
      toast.error('当前没有可复制的表')
      return
    }
    void navigator.clipboard
      ?.writeText(visible.map(item => item.name).join('\n'))
      .then(() => toast.success(`已复制 ${visible.length} 个表名`))
      .catch(() => toast.error('复制失败'))
  }

  return (
    <div className="dbt">
      <div className="dbt__bar">
        <div className="dbt__search">
          <Search size={11} strokeWidth={2} />
          <input
            value={keyword}
            onChange={event => setKeyword(event.target.value)}
            placeholder="搜索表、视图、函数、序列或存储过程…"
          />
          {keyword ? (
            <button type="button" title="清空" onClick={() => setKeyword('')}>
              <X size={11} strokeWidth={2} />
            </button>
          ) : null}
        </div>
        <span className="dbt__count">表 {visible.length}</span>
        <label className="dbt__schema" title="按 schema 过滤">
          <Select value={schema} onChange={event => onSchemaChange(event.target.value)}>
            <option value="">全部 schema</option>
            {schemas.map(item => (
              <option key={item} value={item}>
                {item}
              </option>
            ))}
          </Select>
          <ChevronDown size={11} strokeWidth={2} />
        </label>
        <button
          type="button"
          className="dbt__icon"
          title={ascending ? '名称升序' : '名称降序'}
          onClick={() => setAscending(value => !value)}
        >
          {ascending ? <ArrowUp size={12} strokeWidth={2} /> : <ArrowDown size={12} strokeWidth={2} />}
        </button>
        <button
          type="button"
          className={mode === 'list' ? 'dbt__icon is-active' : 'dbt__icon'}
          title="列表视图"
          onClick={() => setMode('list')}
        >
          <Rows3 size={13} strokeWidth={1.9} />
        </button>
        <button
          type="button"
          className={mode === 'grid' ? 'dbt__icon is-active' : 'dbt__icon'}
          title="卡片视图"
          onClick={() => setMode('grid')}
        >
          <LayoutGrid size={13} strokeWidth={1.9} />
        </button>
        <button
          type="button"
          className="dbt__icon"
          title="刷新"
          onClick={() => void schemaQuery.refetch()}
        >
          <RefreshCw size={12} strokeWidth={2} />
        </button>
        <button type="button" className="dbt__copy" onClick={copyNames}>
          <Copy size={12} strokeWidth={2} />
          复制名称
        </button>
      </div>

      {schemaQuery.isLoading ? (
        <p className="dbt__hint">读取表清单…</p>
      ) : schemaQuery.isError ? (
        <p className="dbt__hint is-danger">{errorText(schemaQuery.error)}</p>
      ) : visible.length === 0 ? (
        <p className="dbt__hint">{keyword.trim() ? `没有匹配「${keyword.trim()}」的表` : '这个库里还没有表'}</p>
      ) : mode === 'list' ? (
        <div className="dbt__table-wrap">
          <table className="dbt__table">
            <thead>
              <tr>
                <th className="is-name">名称</th>
                <th className="is-kind">类型</th>
                <th className="is-rows">行数</th>
                <th className="is-comment">注释</th>
                <th className="is-size">大小</th>
                <th className="is-updated">更新时间</th>
              </tr>
            </thead>
            <tbody>
              {visible.map(table => {
                const key = table.schema ? `${table.schema}.${table.name}` : table.name
                return (
                  <tr
                    key={key}
                    title={`${key} · 双击查询数据`}
                    onDoubleClick={() => onQuery(key)}
                  >
                    <td className="is-name">
                      <button type="button" className="dbt__name" onClick={() => onOpenTable(key)}>
                        <Table2 size={12} strokeWidth={1.8} />
                        {table.name}
                      </button>
                      <button
                        type="button"
                        className="dbt__row-query"
                        title={`查询 ${table.name}`}
                        onClick={() => onQuery(key)}
                      >
                        <Play size={9} strokeWidth={2.6} />
                        查询
                      </button>
                    </td>
                    <td className="is-kind">{table.kind === 'view' ? '视图' : '表'}</td>
                    <td className="is-num">{formatRows(table)}</td>
                    <td className="is-comment">{table.comment || ''}</td>
                    <td className="is-num">{formatSize(table.size_bytes)}</td>
                    <td className="is-updated">{table.updated_at || '—'}</td>
                  </tr>
                )
              })}
            </tbody>
          </table>
        </div>
      ) : (
        <div className="dbt__grid">
          {visible.map(table => {
            const key = table.schema ? `${table.schema}.${table.name}` : table.name
            return (
              <button
                key={key}
                type="button"
                className="dbt__card"
                onClick={() => onOpenTable(key)}
                title={`${key} · 查看表信息`}
              >
                <span className="dbt__card-head">
                  <Table2 size={13} strokeWidth={1.8} />
                  <span className="dbt__card-name">{table.name}</span>
                  <span className="dbt__card-kind">{table.kind === 'view' ? '视图' : '表'}</span>
                </span>
                {table.comment ? <span className="dbt__card-comment">{table.comment}</span> : null}
                <span className="dbt__card-meta">
                  <span>{formatRows(table)} 行</span>
                  <span>{formatSize(table.size_bytes)}</span>
                  <span>{table.updated_at || '—'}</span>
                </span>
              </button>
            )
          })}
        </div>
      )}
    </div>
  )
}

/** 行数：没有统计值时显示 0 而不是空白，和 dbx 一致 */
function formatRows(table: SQLTable): string {
  const count = table.row_count ?? 0
  return count.toLocaleString('en-US')
}

/** 大小：对齐 dbx 的 40.0 KB / 112 KB 写法 */
function formatSize(bytes?: number): string {
  if (!bytes || bytes <= 0) return '0 B'
  const units = ['B', 'KB', 'MB', 'GB', 'TB']
  let value = bytes
  let unit = 0
  while (value >= 1024 && unit < units.length - 1) {
    value /= 1024
    unit += 1
  }
  return unit === 0 || value >= 10 ? `${Math.round(value)} ${units[unit]}` : `${value.toFixed(1)} ${units[unit]}`
}
