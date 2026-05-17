import type { HARStep } from '@/lib/api'

/** 第二步：把录制顺序排成真实业务流程，顺序决定变量能注入到哪一步 */
export function OrderStep({
  steps,
  pending,
  onPin,
  onMove,
  onReset,
  onNext,
}: {
  steps: HARStep[]
  pending: boolean
  onPin: (position: number) => void
  onMove: (position: number, delta: number) => void
  onReset: () => void
  onNext: () => void
}) {
  return (
    <div className="flex flex-col gap-4 px-5 py-4">
      <div className="rounded-lg border border-border bg-muted px-4 py-3 text-xs text-subtle">
        HAR 的文件顺序只是浏览器记录顺序，并发请求可能后发先记请按真实业务流程把步骤排好：
        登录要排在查列表前面，拿到的 token 才能注入到后面的请求里
      </div>

      <ol className="flex flex-col gap-2">
        {steps.map((step, position) => (
          <li
            key={step.index}
            className="flex flex-wrap items-center gap-3 rounded-lg border border-border px-3 py-2.5"
          >
            <span className="text-xs font-semibold" style={{ color: 'var(--primary)' }}>
              第 {position + 1} 步
            </span>
            <span className="font-semibold">{step.method}</span>
            <span className="mono min-w-0 flex-1 truncate text-sm" title={step.url}>
              {step.url}
            </span>
            <span className="text-xs text-subtle">
              录制 #{step.index} · 期望 {step.status}
            </span>
            <div className="flex gap-1">
              <button type="button" className="btn btn-xs" disabled={position === 0} onClick={() => onPin(position)}>
                置顶
              </button>
              <button
                type="button"
                className="btn btn-xs"
                disabled={position === 0}
                onClick={() => onMove(position, -1)}
              >
                上移
              </button>
              <button
                type="button"
                className="btn btn-xs"
                disabled={position === steps.length - 1}
                onClick={() => onMove(position, 1)}
              >
                下移
              </button>
            </div>
          </li>
        ))}
      </ol>

      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="hint">调整顺序会重新分析变量，已配置的内容需要重来</span>
        <div className="flex gap-2">
          <button type="button" className="btn btn-sm" onClick={onReset}>
            重新选择文件
          </button>
          <button type="button" className="btn btn-sm btn-primary" disabled={pending} onClick={onNext}>
            {pending ? '分析中…' : '下一步：分析变量'}
          </button>
        </div>
      </div>
    </div>
  )
}
