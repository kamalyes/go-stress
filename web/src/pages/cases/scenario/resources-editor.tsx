import { Field } from '@/components/ui'
import { useI18n } from '@/lib/i18n'
import type { V1FlowEmbeddedResourcesConfig } from '@/lib/api/business'

/** 页面内嵌资源：像浏览器一样拉取 HTML 里的图片、样式与脚本；不勾选即只请求页面本身 */
export function ResourcesEditor({
  value,
  onChange,
}: {
  value?: V1FlowEmbeddedResourcesConfig
  onChange: (next: V1FlowEmbeddedResourcesConfig | undefined) => void
}) {
  const { t } = useI18n()
  const enabled = !!value
  const patch = (part: Partial<V1FlowEmbeddedResourcesConfig>) => onChange({ ...value, ...part })
  return (
    <Field label={t('cases.inspector.resources')} hint={t('cases.inspector.resourcesHint')}>
      <div className="flex flex-col gap-2">
        <div className="flex flex-wrap items-center gap-4">
          <label className="flex h-8 w-fit items-center gap-2 text-xs text-muted-fg">
            <input
              type="checkbox"
              className="size-3.5 accent-[var(--primary)]"
              checked={enabled}
              onChange={event => onChange(event.target.checked ? {} : undefined)}
            />
            {t('cases.inspector.resourcesEnable')}
          </label>
          {enabled ? (
            <label className="flex h-8 w-fit items-center gap-2 text-xs text-muted-fg">
              <input
                type="checkbox"
                className="size-3.5 accent-[var(--primary)]"
                checked={value?.all_hosts ?? false}
                onChange={event => patch({ all_hosts: event.target.checked })}
              />
              {t('cases.inspector.resourcesAllHosts')}
            </label>
          ) : null}
        </div>
        {enabled ? (
          <div className="grid grid-cols-2 gap-2">
            <input
              className="input h-8"
              type="number"
              min={0}
              value={value?.concurrency || ''}
              title={t('cases.inspector.resourcesConcurrency')}
              placeholder={t('cases.inspector.resourcesConcurrency')}
              onChange={event => patch({ concurrency: Math.max(0, Number(event.target.value) || 0) || undefined })}
            />
            <input
              className="input h-8"
              type="number"
              min={0}
              value={value?.max || ''}
              title={t('cases.inspector.resourcesMax')}
              placeholder={t('cases.inspector.resourcesMax')}
              onChange={event => patch({ max: Math.max(0, Number(event.target.value) || 0) || undefined })}
            />
            <input
              className="input h-8 font-mono text-[11px]"
              value={value?.include ?? ''}
              title={t('cases.inspector.resourcesInclude')}
              placeholder={t('cases.inspector.resourcesInclude')}
              onChange={event => patch({ include: event.target.value || undefined })}
            />
            <input
              className="input h-8 font-mono text-[11px]"
              value={value?.exclude ?? ''}
              title={t('cases.inspector.resourcesExclude')}
              placeholder={t('cases.inspector.resourcesExclude')}
              onChange={event => patch({ exclude: event.target.value || undefined })}
            />
          </div>
        ) : null}
      </div>
    </Field>
  )
}
