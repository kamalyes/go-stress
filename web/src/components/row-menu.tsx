/**
 * 行内「更多」菜单
 *
 * 表格容器是 overflow-x-auto，绝对定位的下拉会被裁掉，
 * 所以用 fixed + portal 渲染，位置按触发按钮的 rect 计算；
 * 滚动、缩放、点击空白处或 Esc 都会关闭
 */
import { useEffect, useRef, useState, type ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { IconDots } from '@tabler/icons-react'
import clsx from 'clsx'
import { useI18n } from '@/lib/i18n'

export interface RowMenuItem {
  label: string
  icon?: ReactNode
  danger?: boolean
  disabled?: boolean
  onSelect: () => void
}

export function RowMenu({
  items,
  title,
  width = 168,
}: {
  items: RowMenuItem[]
  title?: string
  width?: number
}) {
  const { t } = useI18n()
  const buttonRef = useRef<HTMLButtonElement>(null)
  const [open, setOpen] = useState(false)
  const [pos, setPos] = useState({ top: 0, left: 0 })

  useEffect(() => {
    if (!open) return
    const close = () => setOpen(false)
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') close()
    }
    window.addEventListener('scroll', close, true)
    window.addEventListener('resize', close)
    document.addEventListener('keydown', onKeyDown)
    document.addEventListener('click', close)
    return () => {
      window.removeEventListener('scroll', close, true)
      window.removeEventListener('resize', close)
      document.removeEventListener('keydown', onKeyDown)
      document.removeEventListener('click', close)
    }
  }, [open])

  const toggle = (event: React.MouseEvent) => {
    event.stopPropagation()
    if (open) {
      setOpen(false)
      return
    }
    const rect = buttonRef.current?.getBoundingClientRect()
    if (!rect) return
    // 菜单向下展开；靠近视口底部时上翻，避免被截断
    const height = items.length * 34 + 16
    const top = rect.bottom + 6 + height > window.innerHeight ? rect.top - height - 6 : rect.bottom + 6
    setPos({ top, left: Math.max(8, rect.right - width) })
    setOpen(true)
  }

  return (
    <>
      <button
        ref={buttonRef}
        type="button"
        className="btn btn-xs btn-ghost"
        title={title ?? t('components.rowMenu.title')}
        onClick={toggle}
      >
        <IconDots size={14} stroke={2} />
      </button>
      {open
        ? createPortal(
            <div
              className="fixed z-[60] flex flex-col rounded-lg border border-border bg-card p-1 shadow-xl"
              style={{ top: pos.top, left: pos.left, width }}
              onClick={event => event.stopPropagation()}
            >
              {items.map(item => (
                <button
                  key={item.label}
                  type="button"
                  disabled={item.disabled}
                  className={clsx(
                    'flex items-center gap-2 rounded-md px-2.5 py-1.5 text-left text-xs transition',
                    item.disabled
                      ? 'cursor-not-allowed text-subtle opacity-60'
                      : item.danger
                        ? 'text-[color:var(--danger)] hover:bg-muted'
                        : 'text-muted-fg hover:bg-muted hover:text-foreground',
                  )}
                  onClick={() => {
                    setOpen(false)
                    item.onSelect()
                  }}
                >
                  {item.icon}
                  {item.label}
                </button>
              ))}
            </div>,
            document.body,
          )
        : null}
    </>
  )
}
