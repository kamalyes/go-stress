import { Database } from 'lucide-react'
import type { DataSource } from '@/lib/api'

/**
 * 数据库引擎图标：直接复用 dbx 仓库里的 SVG 资源
 *
 * 和 dbx 一样按驱动认图标，认不出来就退回中性的数据库图标，
 * 不为了好看硬套一个错的牌子
 */
const ICON_FILES: Record<string, string> = {
  postgres: 'postgres.svg',
  postgresql: 'postgres.svg',
  mysql: 'mysql.svg',
  mariadb: 'mariadb.svg',
  sqlite: 'sqlite.svg',
  sqlserver: 'sqlserver.svg',
  mssql: 'sqlserver.svg',
  oracle: 'oracle.svg',
  redis: 'redis.svg',
  kafka: 'kafka.svg',
}

function driverOf(item: DataSource): string {
  if (item.type === 'redis') return 'redis'
  if (item.type === 'kafka') return 'kafka'
  if (item.driver) return item.driver.toLowerCase()
  const dsn = (item.dsn || '').toLowerCase()
  if (dsn.startsWith('postgres')) return 'postgres'
  return 'mysql'
}

export function EngineIcon({ engine, size = 14 }: { engine: string; size?: number }) {
  const file = ICON_FILES[engine]
  if (!file) {
    return <Database size={size} strokeWidth={1.8} className="dbx__engine-icon is-fallback" />
  }
  return (
    <img
      src={`${import.meta.env.BASE_URL}icons/database/${file}`}
      width={size}
      height={size}
      alt=""
      aria-hidden="true"
      className="dbx__engine-icon"
    />
  )
}

export function DbIcon({ item, size = 14 }: { item: DataSource; size?: number }) {
  return <EngineIcon engine={driverOf(item)} size={size} />
}
