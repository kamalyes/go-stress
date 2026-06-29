/**
 * 浮层面板：按钮触发、portal 渲染、自动避开视口边缘并处理点击外部 / Esc 关闭
 *
 * 供列设置、场景工具条「更多」等轻量弹出菜单复用，避免被抽屉/面板的 overflow 裁切。
 *
 * [EN] Portal-based floating panel anchored to a trigger button with viewport clamping.
 */
import {
  useCallback,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
  type ReactNode,
  type RefObject,
} from 'react'
import { createPortal } from 'react-dom'
import clsx from 'clsx'

export function FloatingPanel({
  anchorRef,
  open,
  onClose,
  width = 256,
  align = 'start',
  offset = 6,
  className,
  children,
}: {
  anchorRef: RefObject<HTMLElement | null>
  open: boolean
  onClose: () => void
  width?: number
  align?: 'start' | 'end'
  offset?: number
  className?: string
  children: ReactNode
}) {
  const panelRef = useRef<HTMLDivElement>(null)
  const [position, setPosition] = useState<{ left: number; top: number; width: number } | null>(null)

  const place = useCallback(() => {
    const anchor = anchorRef.current
    if (!anchor) return
    const rect = anchor.getBoundingClientRect()
    const panelWidth = Math.min(width, window.innerWidth - 16)
    let left = align === 'end' ? rect.right - panelWidth : rect.left
    left = Math.min(Math.max(8, left), window.innerWidth - panelWidth - 8)
    const height = panelRef.current?.offsetHeight ?? 0
    let top = rect.bottom + offset
    if (height > 0 && top + height > window.innerHeight - 8) {
      top = Math.max(8, rect.top - height - offset)
    }
    setPosition({ left, top, width: panelWidth })
  }, [align, anchorRef, offset, width])

  useLayoutEffect(() => {
    if (!open) {
      setPosition(null)
      return
    }
    place()
    // 面板内容高度变化后（首次测量、异步内容）再校正一次位置
    const frame = window.requestAnimationFrame(place)
    return () => window.cancelAnimationFrame(frame)
  }, [open, place])

  useEffect(() => {
    if (!open) return
    const onPointerDown = (event: MouseEvent | TouchEvent) => {
      const target = event.target as Node | null
      if (!target) return
      if (anchorRef.current?.contains(target) || panelRef.current?.contains(target)) return
      onClose()
    }
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') {
        onClose()
        anchorRef.current?.focus?.()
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
  }, [anchorRef, onClose, open, place])

  if (!open || !position) return null

  return createPortal(
    <div
      ref={panelRef}
      className={clsx('floating-panel', className)}
      style={{ position: 'fixed', left: position.left, top: position.top, width: position.width }}
    >
      {children}
    </div>,
    document.body,
  )
}
