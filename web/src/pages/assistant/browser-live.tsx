import { useCallback, useEffect, useRef, useState } from 'react'
import { IconArrowsMaximize, IconDeviceDesktop, IconHistory, IconX } from '@tabler/icons-react'
import { api, type AssistantBrowserLive } from '@/lib/api'

interface BrowserLivePanelProps {
  onClose: () => void
}

/** 状态轮询间隔：标题/时间线够用，画面走 SSE 推送 */
const POLL_INTERVAL = 1000
/** 历史帧数量：够回看刚才几步操作 */
const MAX_FRAMES = 6
/** 历史帧采样间隔：画面 10+ fps，全都留下没必要 */
const CAPTURE_INTERVAL = 2000

interface Frame {
  url: string
  at: number
}

/**
 * 浏览器实时画面
 *
 * 画面来自 CDP screencast 推流（SSE），有变化就推，是真·实时；
 * 页面里还会被注入光标/点击涟漪，所以能看清模型点在哪
 */
export function BrowserLivePanel({ onClose }: BrowserLivePanelProps) {
  const [live, setLive] = useState<AssistantBrowserLive | null>(null)
  const [frameUrl, setFrameUrl] = useState('')
  const [frames, setFrames] = useState<Frame[]>([])
  const [pinned, setPinned] = useState('')
  const [expanded, setExpanded] = useState(false)
  const [switching, setSwitching] = useState(false)
  const [error, setError] = useState('')
  const lastCaptureRef = useRef(0)

  const selectFrame = useCallback((url: string) => {
    setPinned(url)
  }, [])

  const backToLive = useCallback(() => {
    setPinned('')
  }, [])

  // 状态轮询：标题、地址、动作时间线
  useEffect(() => {
    let cancelled = false
    const tick = async () => {
      try {
        const data = await api.assistantBrowserLive()
        if (cancelled) return
        setLive(data)
        setError('')
        if (!data.running) {
          setFrameUrl('')
          setFrames([])
          setPinned('')
        }
      } catch (err) {
        if (!cancelled) setError(err instanceof Error ? err.message : '读取实时状态失败')
      }
    }
    void tick()
    const timer = window.setInterval(() => void tick(), POLL_INTERVAL)
    return () => {
      cancelled = true
      window.clearInterval(timer)
    }
  }, [])

  // 画面推流：只在浏览器运行且没在回看历史时订阅
  useEffect(() => {
    if (!live?.running || pinned) return

    const source = new EventSource('/api/v1/assistant/browser/stream')
    source.onmessage = event => {
      if (!event.data) return
      const url = `data:image/jpeg;base64,${event.data}`
      setFrameUrl(url)

      const now = Date.now()
      if (now - lastCaptureRef.current >= CAPTURE_INTERVAL) {
        lastCaptureRef.current = now
        setFrames(previous => [{ url, at: now }, ...previous].slice(0, MAX_FRAMES))
      }
    }
    source.onerror = () => {
      // 浏览器重启/暂时没有帧时浏览器会自动重连，这里不打断用户
    }
    return () => source.close()
    // headless 切换会重启浏览器，靠这一项立即重连而不是等 EventSource 自己重试
  }, [live?.running, live?.headless, pinned])

  const toggleWindow = useCallback(async () => {
    if (!live) return
    setSwitching(true)
    try {
      await api.setAssistantBrowserWindow(!live.headless)
    } catch (err) {
      setError(err instanceof Error ? err.message : '切换窗口失败')
    } finally {
      setSwitching(false)
    }
  }, [live])

  const hint = !live
    ? '读取中…'
    : live.enabled === false
      ? '浏览器工具未开启'
      : live.running
        ? '等待画面…'
        : '浏览器还没启动'

  const current = pinned || frameUrl || frames[0]?.url || ''
  const history = frames.filter(frame => frame.url !== current)

  return (
    <aside className="assistant-live">
      <header className="assistant-live-head">
        <span className="flex min-w-0 items-center gap-1.5">
          <span
            className={`h-1.5 w-1.5 shrink-0 rounded-full ${
              live?.running ? 'animate-pulse bg-[#28c840]' : 'bg-subtle'
            }`}
          />
          <span className="shrink-0">实时画面</span>
          {pinned ? <span className="assistant-live-badge">回看</span> : null}
          {live && !live.headless ? <span className="assistant-live-badge">真实窗口</span> : null}
        </span>
        <div className="assistant-live-actions">
          <button
            type="button"
            title={live?.headless === false ? '切回无头模式' : '在真实窗口中打开'}
            disabled={switching || !live?.enabled}
            onClick={() => void toggleWindow()}
          >
            <IconDeviceDesktop size={13} stroke={2} />
          </button>
          <button type="button" title="放大查看" onClick={() => setExpanded(true)}>
            <IconArrowsMaximize size={13} stroke={2} />
          </button>
          <button type="button" title="关闭实时画面" onClick={onClose}>
            <IconX size={13} stroke={2} />
          </button>
        </div>
      </header>

      <div className="assistant-live-frame">
        {current ? <img src={current} alt="浏览器实时画面" /> : <p>{hint}</p>}
      </div>

      <div className="assistant-live-meta">
        <p className="assistant-live-title">{live?.title || '—'}</p>
        <p className="assistant-live-url">{live?.url || '—'}</p>
      </div>

      {history.length > 0 ? (
        <div className="assistant-live-history">
          <span className="assistant-live-history-title">
            <IconHistory size={11} stroke={2} />
            历史帧
          </span>
          <div className="assistant-live-thumbs">
            {history.map(frame => (
              <button
                key={frame.url}
                type="button"
                title={new Date(frame.at).toLocaleTimeString('zh-CN')}
                onClick={() => selectFrame(frame.url)}
              >
                <img src={frame.url} alt="历史画面" />
              </button>
            ))}
          </div>
          {pinned ? (
            <button type="button" className="assistant-live-resume" onClick={backToLive}>
              回到实时
            </button>
          ) : null}
        </div>
      ) : null}

      <div className="assistant-live-steps">
        <div className="assistant-live-steps-head">
          <span>操作时间线</span>
          <span>{live?.actions?.length ? `${live.actions.length} 步` : '暂无动作'}</span>
        </div>
        <div className="assistant-live-step-list">
          {live?.actions?.length ? (
            live.actions.map((action, index) => (
              <div
                key={`${action.at}-${index}`}
                className={`assistant-live-step${action.allowed ? '' : ' is-denied'}`}
              >
                <span className="time">
                  {new Date(action.at).toLocaleTimeString('zh-CN', { hour12: false })}
                </span>
                <span className="tool">
                  {action.tool.replace(/^browser_/, '').replace(/:approval$/, ' 授权')}
                </span>
                <span className="target" title={action.target || action.detail}>
                  {action.target || action.detail || '—'}
                </span>
              </div>
            ))
          ) : (
            <p className="assistant-live-step-empty">模型还没操作浏览器</p>
          )}
        </div>
      </div>

      {error ? <p className="assistant-live-error">{error}</p> : null}

      {expanded ? (
        <div className="assistant-live-modal" onClick={() => setExpanded(false)}>
          <div className="assistant-live-modal-body" onClick={event => event.stopPropagation()}>
            <header>
              <span className="truncate">{live?.title || live?.url || '浏览器实时画面'}</span>
              <button type="button" onClick={() => setExpanded(false)} title="关闭">
                <IconX size={14} stroke={2} />
              </button>
            </header>
            <div className="assistant-live-modal-frame">
              {current ? <img src={current} alt="浏览器实时画面" /> : <p>{hint}</p>}
            </div>
            <footer>
              <p className="truncate">{live?.url || '—'}</p>
              <p className="truncate">
                {live?.tool ? `最近动作：${live.tool}${live.target ? ` · ${live.target}` : ''}` : '暂无动作'}
                {live?.detail ? ` · ${live.detail}` : ''}
              </p>
              {history.length > 0 ? (
                <div className="assistant-live-thumbs">
                  {history.map(frame => (
                    <button
                      key={frame.url}
                      type="button"
                      title={new Date(frame.at).toLocaleTimeString('zh-CN')}
                      onClick={() => selectFrame(frame.url)}
                    >
                      <img src={frame.url} alt="历史画面" />
                    </button>
                  ))}
                </div>
              ) : null}
              {pinned ? (
                <button type="button" className="assistant-live-resume" onClick={backToLive}>
                  回到实时
                </button>
              ) : null}
            </footer>
          </div>
        </div>
      ) : null}
    </aside>
  )
}
