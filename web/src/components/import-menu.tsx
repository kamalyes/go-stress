/**
 * 导入菜单：分组卡片式弹出菜单
 *
 * 把后端所有导入能力按「入库 / 录制转换 / 持续同步」摊开：
 * 每项都有图标、标题、能力说明与可选标签，点击外部或 Esc 关闭；用 portal 渲染避免被面板裁切。
 *
 * [EN] Grouped popover menu surfacing every backend import capability with icons and descriptions.
 */
import { useCallback, useEffect, useLayoutEffect, useRef, useState } from 'react'
import { createPortal } from 'react-dom'
import clsx from 'clsx'
import { IconChevronDown, IconUpload } from '@tabler/icons-react'
import { useI18n } from '@/lib/i18n'

export interface ImportMenuItem {
  key: string
  label: string
  description: string
  icon: typeof IconUpload
  badge?: string
  tone?: 'primary' | 'info' | 'good' | 'warn'
  action: () => void
}

export interface ImportMenuGroup {
  label: string
  items: ImportMenuItem[]
}

export function ImportMenu({
  groups,
  label,
  icon: TriggerIcon = IconUpload,
  disabled,
}: {
  groups: ImportMenuGroup[]
  label?: string
  /** 触发按钮图标：导出菜单换成下载图标，其余沿用上传 */
  icon?: typeof IconUpload
  disabled?: boolean
}) {
  const { t } = useI18n()
  const [open, setOpen] = useState(false)
  const [position, setPosition] = useState<{ left: number; top: number; width: number } | null>(null)
  const triggerRef = useRef<HTMLButtonElement>(null)
  const panelRef = useRef<HTMLDivElement>(null)

  const place = useCallback(() => {
    const trigger = triggerRef.current
    if (!trigger) return
    const rect = trigger.getBoundingClientRect()
    const panelWidth = Math.min(392, window.innerWidth - 16)
    const left = Math.min(Math.max(8, rect.left), window.innerWidth - panelWidth - 8)
    // 预估高度：按分组与服务项数量估算，空间不够时往上弹
    const itemCount = groups.reduce((total, group) => total + group.items.length, 0)
    const estimated = 70 + groups.length * 28 + itemCount * 54
    const spaceBelow = window.innerHeight - rect.bottom - 12
    const top = spaceBelow >= Math.min(estimated, 320) ? rect.bottom + 8 : Math.max(8, rect.top - Math.min(estimated, 420) - 8)
    setPosition({ left, top, width: panelWidth })
  }, [groups])

  useEffect(() => {
    if (!open) return
    place()
  }, [open, place])

  useEffect(() => {
    if (!open) return
    const onPointerDown = (event: MouseEvent | TouchEvent) => {
      const target = event.target as Node | null
      if (!target) return
      if (triggerRef.current?.contains(target) || panelRef.current?.contains(target)) return
      setOpen(false)
    }
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        setOpen(false)
        triggerRef.current?.focus()
      }
    }
    const onViewportChange = () => place()
    document.addEventListener('mousedown', onPointerDown)
    document.addEventListener('touchstart', onPointerDown)
    document.addEventListener('keydown', onKeyDown)
    window.addEventListener('resize', onViewportChange)
    window.addEventListener('scroll', onViewportChange, true)
    return () => {
      document.removeEventListener('mousedown', onPointerDown)
      document.removeEventListener('touchstart', onPointerDown)
      document.removeEventListener('keydown', onKeyDown)
      window.removeEventListener('resize', onViewportChange)
      window.removeEventListener('scroll', onViewportChange, true)
    }
  }, [open, place])

  // 弹出后把焦点移到第一项，键盘可以直接上下选
  useLayoutEffect(() => {
    if (!open || !position) return
    const first = panelRef.current?.querySelector<HTMLButtonElement>('[data-import-item]')
    first?.focus({ preventScroll: true })
  }, [open, position])

  const panel =
    open && position ? (
      <div
        ref={panelRef}
        className="import-menu-panel"
        style={{ position: 'fixed', left: position.left, top: position.top, width: position.width }}
        role="menu"
        aria-label={t('components.importMenu.aria')}
      >
        {groups.map(group => (
          <div key={group.label} className="import-menu-group">
            <div className="import-menu-group-label">{group.label}</div>
            <div className="import-menu-items">
              {group.items.map(item => {
                const Icon = item.icon
                return (
                  <button
                    key={item.key}
                    type="button"
                    role="menuitem"
                    data-import-item
                    className="import-menu-item"
                    onClick={() => {
                      setOpen(false)
                      item.action()
                    }}
                  >
                    <span className={clsx('import-menu-icon', item.tone && `is-${item.tone}`)}>
                      <Icon size={17} stroke={1.8} />
                    </span>
                    <span className="min-w-0 flex-1 text-left">
                      <span className="import-menu-item-head">
                        <span className="import-menu-item-title">{item.label}</span>
                        {item.badge ? <span className="import-menu-badge">{item.badge}</span> : null}
                      </span>
                      <span className="import-menu-item-desc">{item.description}</span>
                    </span>
                  </button>
                )
              })}
            </div>
          </div>
        ))}
        <div className="import-menu-foot">{t('components.importMenu.foot')}</div>
      </div>
    ) : null

  return (
    <>
      <button
        ref={triggerRef}
        type="button"
        className={clsx('btn btn-sm import-menu-trigger', open && 'is-open')}
        aria-haspopup="menu"
        aria-expanded={open}
        disabled={disabled}
        onClick={() => setOpen(previous => !previous)}
      >
        <TriggerIcon size={15} stroke={1.8} />
        {label ?? t('components.importMenu.label')}
        <IconChevronDown size={13} stroke={2} className="import-menu-chevron" />
      </button>
      {panel ? createPortal(panel, document.body) : null}
    </>
  )
}
