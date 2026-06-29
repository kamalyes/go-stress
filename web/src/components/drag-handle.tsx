import { useCallback, useEffect, useRef, useState, type PointerEvent as ReactPointerEvent } from 'react'
import { useI18n } from '@/lib/i18n'

/**
 * 可拖拽的分栏宽度
 *
 * 宽度存 localStorage，刷新后保持；拖动时给 body 加个类，
 * 让整页光标变成 col-resize 并禁掉选中，避免拖到别处选中文字
 */
export function useDragWidth({
  storageKey,
  initial,
  min,
  max,
  edge,
}: {
  storageKey: string
  initial: number
  min: number
  max: number
  /** right：把手在面板右边（拖右变宽）；left：把手在左边（拖左变宽） */
  edge: 'left' | 'right'
}) {
  const [width, setWidth] = useState(() => {
    try {
      const raw = window.localStorage.getItem(storageKey)
      const parsed = raw ? Number(raw) : Number.NaN
      if (Number.isFinite(parsed)) return Math.min(max, Math.max(min, parsed))
    } catch {
      // 隐私模式下读不到就用默认值
    }
    return initial
  })
  const dragging = useRef(false)

  useEffect(() => {
    try {
      window.localStorage.setItem(storageKey, String(Math.round(width)))
    } catch {
      // 存不下就只在本次会话生效
    }
  }, [storageKey, width])

  const start = useCallback(
    (event: ReactPointerEvent) => {
      if (event.button !== 0) return
      event.preventDefault()
      const startX = event.clientX
      const base = width
      dragging.current = true
      document.body.classList.add('is-col-resizing')
      const onMove = (move: PointerEvent) => {
        const delta = edge === 'right' ? move.clientX - startX : startX - move.clientX
        setWidth(Math.min(max, Math.max(min, base + delta)))
      }
      const onUp = () => {
        dragging.current = false
        document.body.classList.remove('is-col-resizing')
        window.removeEventListener('pointermove', onMove)
        window.removeEventListener('pointerup', onUp)
      }
      window.addEventListener('pointermove', onMove)
      window.addEventListener('pointerup', onUp)
    },
    [edge, max, min, width],
  )

  return { width, start, dragging: dragging.current }
}

/** 竖直分隔条：平时一条细线，hover / 拖动时亮成主色 */
export function DragHandle({
  onPointerDown,
  title,
}: {
  onPointerDown: (event: ReactPointerEvent) => void
  title?: string
}) {
  const { t } = useI18n()
  return (
    <div
      className="gs-split-handle"
      role="separator"
      aria-orientation="vertical"
      title={title ?? t('components.dragHandle.title')}
      onPointerDown={onPointerDown}
    />
  )
}
