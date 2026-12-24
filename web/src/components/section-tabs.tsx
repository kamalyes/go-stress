import { NavLink, useLocation } from 'react-router'
import { IconExternalLink } from '@tabler/icons-react'
import clsx from 'clsx'
import { useI18n } from '@/lib/i18n'
import { findSection, pageActive } from '@/lib/navigation'

/** 当前功能区的分段标签；单页功能区不渲染 */
export function SectionTabs({ className }: { className?: string }) {
  const { pathname } = useLocation()
  const { t } = useI18n()
  const section = findSection(pathname)
  const pages = section?.pages.filter(page => !page.hideInTabs) ?? []
  if (!section || pages.length < 2) return null
  return (
    <nav className={clsx('section-tabs', className)} aria-label={t(section.labelKey)}>
      {pages.map(page =>
        page.external ? (
          <a key={page.path} href={page.path} target="_blank" rel="noopener" className="section-tab">
            {t(page.labelKey)}
            <IconExternalLink size={12} stroke={1.8} className="text-subtle" />
          </a>
        ) : (
          <NavLink
            key={page.path}
            to={page.path}
            className={clsx('section-tab', pageActive(page, pathname) && 'is-active')}
          >
            {t(page.labelKey)}
          </NavLink>
        ),
      )}
    </nav>
  )
}
