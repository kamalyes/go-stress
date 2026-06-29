import { useEffect, useState } from 'react'
import { IconGridDots } from '@tabler/icons-react'
import { useI18n } from '@/lib/i18n'

const HIDE_KEY = 'go-stress.assistant.tips'
const ROTATE_MS = 12000

/**
 * 底部推荐词轮播
 *
 * 文案不写在前端：由服务端 /assistant/status 与会话 meta 事件下发，
 * 后端加词、改词之后刷新页面或开新一轮对话就能看到，不用重新发版
 */
export function TipCarousel({ tips }: { tips: string[] }) {
  const { t } = useI18n()
  const [hidden, setHidden] = useState(loadHidden)
  const [index, setIndex] = useState(0)

  useEffect(() => {
    if (hidden || tips.length <= 1) return
    const timer = window.setInterval(() => {
      setIndex(current => (current + 1) % tips.length)
    }, ROTATE_MS)
    return () => window.clearInterval(timer)
  }, [hidden, tips.length])

  if (hidden || tips.length === 0) return null

  const text = tips[index % tips.length]

  return (
    <div className="flex items-center gap-2 px-1 pb-1.5 text-[12px] text-subtle">
      <IconGridDots size={13} className="shrink-0 opacity-60" stroke={1.6} />
      <span key={text} className="tip-fade min-w-0 flex-1 truncate" title={text}>
        {text}
      </span>
      <button
        type="button"
        className="shrink-0 text-[11px] text-subtle underline-offset-2 transition hover:text-foreground hover:underline"
        onClick={() => {
          setHidden(true)
          try {
            window.localStorage.setItem(HIDE_KEY, 'off')
          } catch {
            // 隐私模式下写不了 localStorage，忽略即可
          }
        }}
      >
        {t('assistant.tip.hide')}
      </button>
    </div>
  )
}

function loadHidden(): boolean {
  try {
    return window.localStorage.getItem(HIDE_KEY) === 'off'
  } catch {
    return false
  }
}
