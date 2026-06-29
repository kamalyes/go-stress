import { useEffect, useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { toast } from 'sonner'
import { api, errorText, type DataSource } from '@/lib/api'
import type { V1FlowConnectionConfig } from '@/lib/api/business'
import { useI18n } from '@/lib/i18n'
import { Drawer } from '@/components/drawer'
import { EmptyState, SearchInput, TableSkeleton } from '@/components/ui'

/**
 * 公共数据源装配器：从 Master 侧维护的连接里挑几个，拷进本次任务
 *
 * 装配后任务配置仍然是内联的 connections，任务与数据源库之间不再有运行时依赖，
 * 数据源改名或删除都不会影响已经创建好的任务
 */

const TYPE_LABEL: Record<DataSource['type'], string> = {
  sql: 'SQL',
  redis: 'Redis',
  kafka: 'Kafka',
}

function targetOf(item: DataSource): string {
  if (item.type === 'sql') return item.dsn || '—'
  if (item.type === 'redis') return item.addr || '—'
  return (item.brokers ?? []).join(', ') || '—'
}

export function DataSourcePicker({
  open,
  usedNames,
  onClose,
  onConfirm,
}: {
  open: boolean
  usedNames: string[]
  onClose: () => void
  onConfirm: (items: DataSource[]) => void
}) {
  const { t } = useI18n()
  const [keyword, setKeyword] = useState('')
  const [checked, setChecked] = useState<string[]>([])

  const listQuery = useQuery({
    queryKey: ['datasources'],
    queryFn: api.listDataSources,
    enabled: open,
  })

  // 每次打开都从空开始：保留上次的勾选容易让人误装配一批无关连接
  useEffect(() => {
    if (open) {
      setChecked([])
      setKeyword('')
    }
  }, [open])

  const items = useMemo(() => {
    const list = listQuery.data?.items ?? []
    const key = keyword.trim().toLowerCase()
    return list
      .filter(item => !key || item.name.toLowerCase().includes(key) || item.type.includes(key))
      .slice()
      .sort((left, right) => left.name.localeCompare(right.name))
  }, [listQuery.data, keyword])

  if (!open) return null

  const toggle = (name: string) => {
    setChecked(prev => (prev.includes(name) ? prev.filter(item => item !== name) : [...prev, name]))
  }

  const confirm = () => {
    const selected = (listQuery.data?.items ?? []).filter(item => checked.includes(item.name))
    if (selected.length === 0) {
      toast.error(t('components.datasourcePicker.pickFirst'))
      return
    }
    onConfirm(selected)
    onClose()
  }

  return (
    <Drawer
      open={open}
      width={680}
      title={t('components.datasourcePicker.title')}
      subtitle={t('components.datasourcePicker.subtitle')}
      onClose={onClose}
      footer={
        <>
          <span className="mr-auto text-xs text-subtle">{t('components.datasourcePicker.overwriteHint')}</span>
          <button type="button" className="btn btn-sm" onClick={onClose}>
            {t('components.common.cancel')}
          </button>
          <button type="button" className="btn btn-sm btn-primary" onClick={confirm}>
            {t('components.datasourcePicker.assemble')}
            {checked.length > 0 ? `（${checked.length}）` : ''}
          </button>
        </>
      }
    >
      <SearchInput value={keyword} onChange={setKeyword} placeholder={t('components.datasourcePicker.searchPlaceholder')} />

      <div className="mt-3">
        {listQuery.isPending ? (
          <TableSkeleton rows={3} />
        ) : listQuery.isError ? (
          <EmptyState icon="!" title={t('components.datasourcePicker.loadFailed')} hint={errorText(listQuery.error)} />
        ) : items.length === 0 ? (
          <EmptyState
            icon="∅"
            title={t('components.datasourcePicker.emptyTitle')}
            hint={t('components.datasourcePicker.emptyHint')}
          />
        ) : (
          <div className="picker-list">
            {items.map(item => {
              const used = usedNames.includes(item.name)
              return (
                <label className="picker-row" key={item.name}>
                  <input
                    type="checkbox"
                    checked={checked.includes(item.name)}
                    onChange={() => toggle(item.name)}
                  />
                  <span className="picker-name mono">{item.name}</span>
                  <span className={`kind-chip is-${item.type}`}>{TYPE_LABEL[item.type]}</span>
                  <span className="picker-target" title={targetOf(item)}>
                    {targetOf(item)}
                  </span>
                  {used ? <span className="picker-used">{t('components.datasourcePicker.used')}</span> : null}
                </label>
              )
            })}
          </div>
        )}
      </div>
    </Drawer>
  )
}

/** 把数据源库里的一条连接拷成用例设置里的 connections 条目，键名沿用数据源名称 */
export function connectionFromDataSource(item: DataSource): V1FlowConnectionConfig {
  const conn: V1FlowConnectionConfig = { type: item.type }
  if (item.type === 'sql') {
    conn.driver = item.driver || 'mysql'
    conn.dsn = item.dsn
    if (item.max_open_conns) conn.max_open_conns = item.max_open_conns
    if (item.max_idle_conns) conn.max_idle_conns = item.max_idle_conns
    if (item.conn_max_lifetime) conn.conn_max_lifetime = `${item.conn_max_lifetime / 1e9}s`
  } else if (item.type === 'redis') {
    conn.addr = item.addr
    if (item.username) conn.username = item.username
    if (item.password) conn.password = item.password
    if (item.db) conn.db = item.db
    if (item.tls) conn.tls = true
  } else {
    conn.brokers = item.brokers ?? []
    if (item.client_id) conn.client_id = item.client_id
    if (item.sasl_mechanism) conn.sasl_mechanism = item.sasl_mechanism
    if (item.username) conn.username = item.username
    if (item.password) conn.password = item.password
    if (item.tls) conn.tls = true
  }
  return conn
}
