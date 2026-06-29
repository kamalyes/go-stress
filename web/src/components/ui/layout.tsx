import type { ReactNode } from 'react'
import clsx from 'clsx'

export function Panel({ children, className }: { children: ReactNode; className?: string }) {
  return <section className={clsx('panel', className)}>{children}</section>
}

export function PanelHead({
  title,
  subtitle,
  actions,
}: {
  title: string
  subtitle?: ReactNode
  actions?: ReactNode
}) {
  return (
    <div className="panel-head">
      <div className="panel-title">
        <h2>{title}</h2>
        {subtitle ? <span className="panel-sub">{subtitle}</span> : null}
      </div>
      {actions ? <div className="flex flex-wrap items-center gap-2">{actions}</div> : null}
    </div>
  )
}

export function Kpi({
  label,
  value,
  foot,
  tone,
}: {
  label: string
  value: ReactNode
  foot?: ReactNode
  tone?: 'good' | 'bad' | 'info'
}) {
  return (
    <div className="kpi">
      <span className="kpi-label">{label}</span>
      <span className={clsx('kpi-value', tone && `is-${tone}`)}>{value}</span>
      {foot ? <span className="kpi-foot">{foot}</span> : null}
    </div>
  )
}

export function EmptyState({
  icon,
  title,
  hint,
  action,
}: {
  icon?: ReactNode
  title: string
  hint?: string
  action?: ReactNode
}) {
  return (
    <div className="empty-state">
      <div className="empty-icon">{icon ?? '∅'}</div>
      <p className="empty-title">{title}</p>
      {hint ? <span className="empty-hint">{hint}</span> : null}
      {action}
    </div>
  )
}

/** 起步卡片的一项 */
export interface StarterItem {
  key: string
  title: string
  description: string
  icon?: ReactNode
  /** 推荐项：视觉上更突出，一组里最多一个 */
  primary?: boolean
  onClick: () => void
}

/**
 * 起步卡片：空页面上给出「从哪开始」的几条路径
 *
 * 只在没有数据时出现，替代一句「点某某按钮开始」的空提示；有数据后入口仍在页面工具条里
 */
export function StarterCards({ items }: { items: StarterItem[] }) {
  return (
    <div className="starter-grid">
      {items.map(item => (
        <button
          key={item.key}
          type="button"
          className={item.primary ? 'starter-card is-primary' : 'starter-card'}
          onClick={item.onClick}
        >
          {item.icon ? <span className="starter-icon">{item.icon}</span> : null}
          <span className="starter-title">{item.title}</span>
          <span className="starter-desc">{item.description}</span>
        </button>
      ))}
    </div>
  )
}
