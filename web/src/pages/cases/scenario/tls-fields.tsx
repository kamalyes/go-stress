import { Field } from '@/components/ui'
import { useI18n } from '@/lib/i18n'
import type { V1FlowTLSConfig } from '@/lib/api/business'

/** 证书相关的四个字段：客户端证书、私钥、CA 与跳过校验；gRPC 与 HTTPS 共用 */
export function TlsFields({
  value,
  onChange,
}: {
  value?: V1FlowTLSConfig
  onChange: (next: V1FlowTLSConfig) => void
}) {
  const { t } = useI18n()
  const tls = value ?? {}
  return (
    <div className="grid grid-cols-2 gap-2">
      <Field label={t('cases.inspector.clientCert')}>
        <input
          className="input h-8 font-mono text-[11px]"
          value={tls.cert_file ?? ''}
          onChange={event => onChange({ ...tls, cert_file: event.target.value })}
        />
      </Field>
      <Field label={t('cases.inspector.clientKey')}>
        <input
          className="input h-8 font-mono text-[11px]"
          value={tls.key_file ?? ''}
          onChange={event => onChange({ ...tls, key_file: event.target.value })}
        />
      </Field>
      <Field label={t('cases.inspector.caCert')}>
        <input
          className="input h-8 font-mono text-[11px]"
          value={tls.ca_file ?? ''}
          onChange={event => onChange({ ...tls, ca_file: event.target.value })}
        />
      </Field>
      <Field label={t('cases.inspector.skipVerify')}>
        <label className="flex h-8 items-center gap-2 text-xs text-muted-fg">
          <input
            type="checkbox"
            className="size-3.5 accent-[var(--primary)]"
            checked={tls.insecure_skip_verify ?? false}
            onChange={event => onChange({ ...tls, insecure_skip_verify: event.target.checked })}
          />
          {t('cases.inspector.skipVerifyLabel')}
        </label>
      </Field>
    </div>
  )
}
