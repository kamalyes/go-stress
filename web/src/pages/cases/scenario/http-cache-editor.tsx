import { useI18n } from '@/lib/i18n'
import type { V1FlowHTTPCacheConfig } from '@/lib/api/business'

/** HTTP 缓存：每个虚拟用户像浏览器一样缓存，新鲜期内复用、过期后发条件请求；不勾选即不缓存 */
export function HttpCacheEditor({
  value,
  onChange,
}: {
  value?: V1FlowHTTPCacheConfig
  onChange: (next: V1FlowHTTPCacheConfig | undefined) => void
}) {
  const { t } = useI18n()
  const enabled = !!value
  const patch = (part: Partial<V1FlowHTTPCacheConfig>) => onChange({ ...value, ...part })
  const check = (key: 'always_revalidate' | 'clear_each_iteration', label: string) => (
    <label className="flex h-8 w-fit items-center gap-2 text-xs text-muted-fg">
      <input
        type="checkbox"
        className="size-3.5 accent-[var(--primary)]"
        checked={value?.[key] ?? false}
        onChange={event => patch({ [key]: event.target.checked })}
      />
      {label}
    </label>
  )
  return (
    <div className="flex flex-wrap items-center gap-4">
      <label className="flex h-8 w-fit items-center gap-2 text-xs text-muted-fg">
        <input
          type="checkbox"
          className="size-3.5 accent-[var(--primary)]"
          checked={enabled}
          onChange={event => onChange(event.target.checked ? {} : undefined)}
        />
        {t('cases.settings.cache.enable')}
      </label>
      {enabled ? (
        <>
          {check('always_revalidate', t('cases.settings.cache.alwaysRevalidate'))}
          {check('clear_each_iteration', t('cases.settings.cache.clearEachIteration'))}
          <input
            className="input h-8 w-64"
            type="number"
            min={0}
            value={value?.max_entries || ''}
            title={t('cases.settings.cache.maxEntries')}
            placeholder={t('cases.settings.cache.maxEntries')}
            onChange={event => patch({ max_entries: Math.max(0, Number(event.target.value) || 0) || undefined })}
          />
        </>
      ) : null}
    </div>
  )
}
