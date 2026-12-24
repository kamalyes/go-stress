import type { HARStep } from '@/lib/api'
import { useI18n } from '@/lib/i18n'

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
  const { t } = useI18n()
  return (
    <div className="flex flex-col gap-4 px-5 py-4">
      <div className="rounded-lg border border-border bg-muted px-4 py-3 text-xs text-subtle">
        {t('task.har.order.banner')}
      </div>

      <ol className="flex flex-col gap-2">
        {steps.map((step, position) => (
          <li
            key={step.index}
            className="flex flex-wrap items-center gap-3 rounded-lg border border-border px-3 py-2.5"
          >
            <span className="text-xs font-semibold" style={{ color: 'var(--primary)' }}>
              {t('task.har.order.step', { step: position + 1 })}
            </span>
            <span className="font-semibold">{step.method}</span>
            <span className="mono min-w-0 flex-1 truncate text-sm" title={step.url}>
              {step.url}
            </span>
            <span className="text-xs text-subtle">
              {t('task.har.order.meta', { index: step.index, status: step.status })}
            </span>
            <div className="flex gap-1">
              <button type="button" className="btn btn-xs" disabled={position === 0} onClick={() => onPin(position)}>
                {t('task.har.order.pinTop')}
              </button>
              <button
                type="button"
                className="btn btn-xs"
                disabled={position === 0}
                onClick={() => onMove(position, -1)}
              >
                {t('task.har.order.moveUp')}
              </button>
              <button
                type="button"
                className="btn btn-xs"
                disabled={position === steps.length - 1}
                onClick={() => onMove(position, 1)}
              >
                {t('task.har.order.moveDown')}
              </button>
            </div>
          </li>
        ))}
      </ol>

      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="hint">{t('task.har.order.hint')}</span>
        <div className="flex gap-2">
          <button type="button" className="btn btn-sm" onClick={onReset}>
            {t('task.har.order.reselect')}
          </button>
          <button type="button" className="btn btn-sm btn-primary" disabled={pending} onClick={onNext}>
            {pending ? t('task.har.order.analyzing') : t('task.har.order.next')}
          </button>
        </div>
      </div>
    </div>
  )
}
