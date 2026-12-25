import { Select } from '@/components/select'
import { Field } from '@/components/ui'
import { useI18n } from '@/lib/i18n'
import type { V1FlowNetworkConfig } from '@/lib/api/business'

/** 预设档位，与后端 config.NetworkProfileNames 一致，按带宽从低到高 */
const PROFILES = ['2g', '3g-slow', '3g', '4g', 'lte'] as const
const CUSTOM = 'custom'

/** 空配置折叠成 undefined，避免保存出一个什么都不做的 network 块 */
function compact(next: V1FlowNetworkConfig): V1FlowNetworkConfig | undefined {
  const ips = (next.source_ips ?? []).filter(Boolean)
  const shaped = next.profile || next.download_kbps || next.upload_kbps || next.latency
  return ips.length > 0 || shaped ? { ...next, source_ips: ips } : undefined
}

/** HTTP 出口 IP 轮转与弱网模拟：选档位或自填带宽与往返时延 */
export function NetworkEditor({
  value,
  onChange,
}: {
  value?: V1FlowNetworkConfig
  onChange: (next: V1FlowNetworkConfig | undefined) => void
}) {
  const { t } = useI18n()
  const current = value ?? {}
  const custom = !current.profile && !!(current.download_kbps || current.upload_kbps || current.latency)
  const mode = current.profile || (custom ? CUSTOM : '')
  const patch = (part: Partial<V1FlowNetworkConfig>) => onChange(compact({ ...current, ...part }))

  return (
    <div className="grid gap-2 md:grid-cols-2">
      <Field label={t('cases.settings.network.sourceIps')} hint={t('cases.settings.network.sourceIpsHint')}>
        <textarea
          className="input min-h-[64px] font-mono text-[11px]"
          value={(current.source_ips ?? []).join('\n')}
          placeholder={'10.0.0.11\n10.0.0.12'}
          onChange={event =>
            patch({
              source_ips: event.target.value
                .split(/[\n,，\s]+/)
                .map(item => item.trim())
                .filter(Boolean),
            })
          }
        />
      </Field>
      <Field label={t('cases.settings.network.profile')} hint={t('cases.settings.network.profileHint')}>
        <Select
          className="input h-8"
          value={mode}
          onChange={event => {
            const next = event.target.value
            if (next === CUSTOM) {
              patch({ profile: '', download_kbps: current.download_kbps || 1000, upload_kbps: current.upload_kbps || 500, latency: current.latency || '100ms' })
            } else {
              // 选档位时清掉手填值：手填项优先于档位，留着会让档位看起来不生效
              patch({ profile: next, download_kbps: 0, upload_kbps: 0, latency: undefined })
            }
          }}
        >
          <option value="">{t('cases.settings.network.none')}</option>
          {PROFILES.map(name => (
            <option key={name} value={name}>
              {t(`cases.settings.network.profile.${name}`)}
            </option>
          ))}
          <option value={CUSTOM}>{t('cases.settings.network.custom')}</option>
        </Select>
        {mode === CUSTOM ? (
          <div className="mt-2 grid grid-cols-3 gap-2">
            <input
              className="input h-8"
              type="number"
              min={0}
              value={current.download_kbps ?? 0}
              title={t('cases.settings.network.download')}
              placeholder={t('cases.settings.network.download')}
              onChange={event => patch({ download_kbps: Math.max(0, Number(event.target.value) || 0) })}
            />
            <input
              className="input h-8"
              type="number"
              min={0}
              value={current.upload_kbps ?? 0}
              title={t('cases.settings.network.upload')}
              placeholder={t('cases.settings.network.upload')}
              onChange={event => patch({ upload_kbps: Math.max(0, Number(event.target.value) || 0) })}
            />
            <input
              className="input h-8 font-mono text-[11px]"
              value={current.latency ?? ''}
              title={t('cases.settings.network.latency')}
              placeholder="100ms"
              onChange={event => patch({ latency: event.target.value.trim() || undefined })}
            />
          </div>
        ) : null}
      </Field>
    </div>
  )
}
