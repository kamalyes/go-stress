import { Field } from '@/components/ui'
import { useI18n } from '@/lib/i18n'
import type { V1FlowRequestConfig } from '@/lib/api/business'
import { RendezvousEditor } from './rendezvous-editor'

/** 请求节点的运行控制：权重、重复次数、仅一次与集合点，所有协议的请求节点共用 */
export function RequestRunControls({
  request,
  onPatch,
}: {
  request: V1FlowRequestConfig
  onPatch: (part: Partial<V1FlowRequestConfig>) => void
}) {
  const { t } = useI18n()
  return (
    <>
      <div className="grid grid-cols-3 gap-2">
        <Field label={t('cases.inspector.weight')}>
          <input
            className="input h-8"
            type="number"
            min={0}
            value={request.weight ?? 0}
            title={t('cases.inspector.weightTitle')}
            onChange={event => onPatch({ weight: Number(event.target.value) || 0 })}
          />
        </Field>
        <Field label={t('cases.inspector.repeat')}>
          <input
            className="input h-8"
            type="number"
            min={0}
            value={request.repeat ?? 0}
            title={t('cases.inspector.repeatTitle')}
            onChange={event => onPatch({ repeat: Number(event.target.value) || 0 })}
          />
        </Field>
        <Field label={t('cases.inspector.once')}>
          <label className="flex h-8 items-center gap-2 text-xs text-muted-fg">
            <input
              type="checkbox"
              className="size-3.5 accent-[var(--primary)]"
              checked={request.once ?? false}
              onChange={event => onPatch({ once: event.target.checked })}
            />
            {t('cases.inspector.onceLabel')}
          </label>
        </Field>
      </div>
      <RendezvousEditor value={request.rendezvous} onChange={next => onPatch({ rendezvous: next })} />
    </>
  )
}
