import { useEffect, useRef, useState } from 'react'
import { IconArrowDown, IconChevronRight } from '@tabler/icons-react'
import { useI18n } from '@/lib/i18n'

/**
 * 思考过程面板
 *
 * 推理类模型（如 deepseek-v4.1-flash）先流式输出 reasoning_content，再输出正文
 * 若只渲染正文，思考那几秒界面完全空白，答案一出现就像「整段蹦出来」
 * 这里把思考增量实时铺开：生成中自动滚到底部，正文开始后自动收起，可手动展开回看
 */
export function ReasoningPanel({ text, live }: { text: string; live: boolean }) {
  const { t } = useI18n()
  const [open, setOpen] = useState(live)
  const bodyRef = useRef<HTMLDivElement>(null)
  // 贴着底部才跟随：用户往上翻着看时，新增的思考内容不能把视线拽回底部
  const stickRef = useRef(true)
  const [showBottom, setShowBottom] = useState(false)

  // 正文开始时自动收起；用户想回看可点开
  useEffect(() => {
    if (!live) setOpen(false)
  }, [live])

  // 生成中保持贴底，避免思考内容越写越多却看不到最新几行
  useEffect(() => {
    const node = bodyRef.current
    if (!node || !open) return
    if (live && stickRef.current) node.scrollTop = node.scrollHeight
    setShowBottom(node.scrollHeight - node.scrollTop - node.clientHeight > 24)
  }, [text, live, open])

  const toBottom = () => {
    const node = bodyRef.current
    if (!node) return
    stickRef.current = true
    setShowBottom(false)
    node.scrollTo({ top: node.scrollHeight, behavior: 'smooth' })
  }

  return (
    <div className={`reasoning${open ? ' is-open' : ''}${live ? ' is-live' : ''}`}>
      <button type="button" className="reasoning-head" onClick={() => setOpen(value => !value)}>
        <span>{live ? t('assistant.reasoning.thinking') : t('assistant.reasoning.title')}</span>
        {live ? <span className="reasoning-dot" aria-hidden /> : null}
        <IconChevronRight size={12} stroke={2} className="reasoning-caret" />
      </button>
      {open ? (
        <div className="reasoning-frame">
          <div
            className="reasoning-body"
            ref={bodyRef}
            tabIndex={0}
            onScroll={event => {
              const node = event.currentTarget
              const distance = node.scrollHeight - node.scrollTop - node.clientHeight
              stickRef.current = distance < 24
              setShowBottom(distance > 24)
            }}
          >
            {text}
          </div>
          {showBottom ? (
            <button type="button" className="reasoning-bottom" onClick={toBottom}>
              <IconArrowDown size={12} stroke={2} />
              {t('assistant.chat.action.jumpBottom')}
            </button>
          ) : null}
        </div>
      ) : null}
    </div>
  )
}
