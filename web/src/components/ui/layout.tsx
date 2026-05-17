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
