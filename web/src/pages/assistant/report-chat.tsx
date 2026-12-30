import { useLayoutEffect, useRef, useState } from 'react'
import { IconArrowDown } from '@tabler/icons-react'
import { createRoot } from 'react-dom/client'
import { readEventStream } from '@/lib/api/assistant'
import { I18nProvider, useI18n } from '@/lib/i18n'
import { MessageList } from './components/message-list'
import { applyEvent } from './events'
import type { ChatMessage } from './types'
import '@/styles.css'

// 仅渲染本次复盘。请求、取消和编辑由同源报告弹窗管理，不创建或更改聊天记录。
const root = createRoot(document.getElementById('root')!)
const prompt: ChatMessage = {
  id: 'question', role: 'user', state: 'done', tools: [],
  text: '分析本次压测结果，核对验收标准，给出瓶颈线索和复测建议。',
}
const empty: ChatMessage = { id: 'report', role: 'assistant', state: 'streaming', tools: [], text: '' }
const noop = () => {}
let answer = empty

function ReportThread({ message }: { message: ChatMessage }) {
  const { t } = useI18n()
  const pane = useRef<HTMLElement>(null)
  const follow = useRef(true)
  const [jump, setJump] = useState(false)

  function syncPosition() {
    const node = pane.current!
    if (!node.clientHeight) return
    const gap = node.scrollHeight - node.clientHeight - node.scrollTop
    follow.current = gap <= 32
    setJump(gap > 120)
  }

  useLayoutEffect(() => {
    const node = pane.current!
    if (follow.current) node.scrollTop = node.scrollHeight
    syncPosition()
  }, [message])

  useLayoutEffect(() => {
    const observer = new ResizeObserver(syncPosition)
    observer.observe(pane.current!)
    return () => observer.disconnect()
  }, [])

  return (
    <>
      <main ref={pane} onScroll={syncPosition} tabIndex={0}
        style={{ height: '100dvh', overflowY: 'auto', overscrollBehavior: 'contain' }}
        className="assistant-stream p-4 text-sm">
        <MessageList embedded messages={[prompt, message]} booting={false} configured
          busy={message.state === 'streaming'} lastAssistantId={message.id} tools={[]}
          onSend={noop} onUseConfig={noop} onCancelTool={noop} onAskTool={noop}
          onRetry={noop} onEdit={noop} />
      </main>
      {jump && (
        <button type="button" className="assistant-jump-bottom" onClick={() => {
          follow.current = true
          pane.current!.scrollTop = pane.current!.scrollHeight
          setJump(false)
        }}>
          <IconArrowDown size={13} stroke={2} />
          {t('assistant.chat.action.jumpBottom')}
        </button>
      )}
    </>
  )
}

function render(message: ChatMessage) {
  root.render(
    <I18nProvider>
      <ReportThread key={message.startedAt} message={message} />
    </I18nProvider>,
  )
}

const reportChat = {
  start(dark: boolean) {
    document.documentElement.classList.toggle('dark', dark)
    answer = { ...empty, startedAt: Date.now() }
    render(answer)
  },
  preview(text: string, dark: boolean) {
    document.documentElement.classList.toggle('dark', dark)
    render({ ...answer, state: 'done', text })
  },
  async consume(body: ReadableStream<Uint8Array>, signal: AbortSignal) {
    let frame = 0
    try {
      await readEventStream(body, event => {
        if (signal.aborted) return
        answer = applyEvent(answer, event)
        if (event.type === 'done' && event.answer) answer = { ...answer, text: event.answer }
        if (!frame) frame = requestAnimationFrame(() => {
          frame = 0
          if (signal.aborted) return
          render(answer)
        })
      })
      if (signal.aborted || answer.state !== 'done') return { error: answer.error || '分析流中断' }
      return { text: answer.text }
    } finally {
      cancelAnimationFrame(frame)
    }
  },
}
Object.assign(window, { reportChat })
