import { Field } from '@/components/ui'
import { useI18n } from '@/lib/i18n'
import type { V1FlowRendezvousConfig } from '@/lib/api/business'

/** 集合点：攒齐一批虚拟用户再同时放行；不勾选即不集合 */
export function RendezvousEditor({
  value,
  onChange,
}: {
  value?: V1FlowRendezvousConfig
  onChange: (next: V1FlowRendezvousConfig | undefined) => void
}) {
  const { t } = useI18n()
  const enabled = !!value
  return (
    <Field label={t('cases.inspector.rendezvous')} hint={t('cases.inspector.rendezvousHint')}>
      <div className="grid grid-cols-[auto_1fr_1fr] items-center gap-2">
        <label className="flex h-8 w-fit items-center gap-2 text-xs text-muted-fg">
          <input
            type="checkbox"
            className="size-3.5 accent-[var(--primary)]"
            checked={enabled}
            onChange={event => onChange(event.target.checked ? { size: 10 } : undefined)}
          />
          {t('cases.inspector.rendezvousEnable')}
        </label>
        {enabled ? (
          <>
            <input
              className="input h-8"
              type="number"
              min={1}
              value={value?.size ?? ''}
              title={t('cases.inspector.rendezvousSize')}
              placeholder={t('cases.inspector.rendezvousSize')}
              onChange={event => onChange({ ...value, size: Math.max(1, Number(event.target.value) || 0) })}
            />
            <input
              className="input h-8 font-mono text-[11px]"
              value={value?.timeout ?? ''}
              title={t('cases.inspector.rendezvousTimeout')}
              placeholder="10s"
              onChange={event => onChange({ ...value, timeout: event.target.value.trim() || undefined })}
            />
          </>
        ) : null}
      </div>
    </Field>
  )
}
