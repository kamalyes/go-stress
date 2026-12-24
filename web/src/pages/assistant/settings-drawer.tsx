import { useEffect, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { IconX } from '@tabler/icons-react'
import { toast } from 'sonner'
import {
  api,
  errorText,
  type AssistantSettingsResult,
  type AssistantStatus,
} from '@/lib/api'
import { Field } from '@/components/ui'
import { useI18n } from '@/lib/i18n'
import { ChannelSettingsPanel } from './channel-settings'

/**
 * 模型设置抽屉
 *
 * 配置存在 Master 侧文件里（默认 ~/.go-stress/llm.json），保存后热生效，
 * 密钥只写不回显；保存时会顺手验证一次连通性，失效能立刻看到原因
 */
export function AssistantSettingsDrawer({
  open,
  onClose,
  onSaved,
}: {
  open: boolean
  onClose: () => void
  onSaved: (status: AssistantStatus) => void
}) {
  const { t } = useI18n()
  const settingsQuery = useQuery({
    queryKey: ['assistant-settings'],
    queryFn: api.assistantSettings,
    enabled: open,
  })
  const queryClient = useQueryClient()

  const [baseURL, setBaseURL] = useState('')
  const [model, setModel] = useState('')
  const [modelsText, setModelsText] = useState('')
  const [apiKey, setAPIKey] = useState('')
  const [clearKey, setClearKey] = useState(false)
  const [maxSteps, setMaxSteps] = useState(6)
  const [timeoutSeconds, setTimeoutSeconds] = useState(120)
  const [language, setLanguage] = useState('zh-CN')

  const data = settingsQuery.data

  useEffect(() => {
    if (!open || !data) return
    setBaseURL(data.base_url)
    setModel(data.model)
    setModelsText((data.models ?? []).join('\n'))
    setAPIKey('')
    setClearKey(false)
    setMaxSteps(data.max_steps || 6)
    setTimeoutSeconds(data.timeout_seconds || 120)
    setLanguage(data.language || 'zh-CN')
  }, [open, data])

  const saveMutation = useMutation({
    mutationFn: () =>
      api.saveAssistantSettings({
        base_url: baseURL.trim(),
        model: model.trim(),
        api_key: apiKey.trim() || undefined,
        clear_api_key: clearKey,
        max_steps: maxSteps,
        timeout_seconds: timeoutSeconds,
        language,
        models: modelsText
          .split('\n')
          .map(item => item.trim())
          .filter(Boolean),
      }),
    onSuccess: (result: AssistantSettingsResult) => {
      onSaved(result.status)
      // 模型列表可能变了，胶囊要立刻用新清单
      void queryClient.invalidateQueries({ queryKey: ['assistant-models'] })
      void queryClient.invalidateQueries({ queryKey: ['assistant-settings'] })
      if (result.verified) {
        toast.success(t('assistant.settings.toast.saved'))
      } else {
        toast.warning(
          t('assistant.settings.toast.savedUnverified', {
            error: result.verify_error ?? t('assistant.settings.toast.unknownError'),
          }),
        )
      }
      onClose()
    },
    onError: error => toast.error(t('assistant.settings.toast.saveFailed', { error: errorText(error) })),
  })

  if (!open) return null

  return (
    <div
      className="drawer-mask"
      onClick={event => {
        if (event.target === event.currentTarget) onClose()
      }}
    >
      <div className="drawer" role="dialog" aria-modal="true" aria-label={t('assistant.settings.title')}>
        <div className="drawer-head">
          <div>
            <h3>{t('assistant.settings.title')}</h3>
            <p className="text-xs text-muted-fg">{t('assistant.settings.subtitle')}</p>
          </div>
          <button
            type="button"
            className="btn-remove"
            onClick={onClose}
            aria-label={t('components.common.close')}
          >
            <IconX size={14} stroke={1.8} />
          </button>
        </div>

        <div className="drawer-body">
          {settingsQuery.isPending ? (
            <p className="text-sm text-subtle">{t('assistant.settings.loading')}</p>
          ) : settingsQuery.isError ? (
            <p className="text-sm text-[var(--danger)]">
              {t('assistant.settings.loadFailed', { error: errorText(settingsQuery.error) })}
            </p>
          ) : (
            <>
              <Field
                label={t('assistant.settings.field.baseUrl.label')}
                required
                hint={t('assistant.settings.field.baseUrl.hint')}
              >
                <input
                  className="input mono"
                  value={baseURL}
                  spellCheck={false}
                  placeholder="https://api.deepseek.com/v1"
                  onChange={event => setBaseURL(event.target.value)}
                />
              </Field>

              <Field
                label={t('assistant.settings.field.model.label')}
                required
                hint={t('assistant.settings.field.model.hint')}
              >
                <input
                  className="input mono"
                  value={model}
                  spellCheck={false}
                  placeholder="deepseek-v4.1-flash"
                  onChange={event => setModel(event.target.value)}
                />
              </Field>

              <Field
                label={t('assistant.settings.field.models.label')}
                hint={t('assistant.settings.field.models.hint')}
              >
                <textarea
                  className="textarea mono"
                  rows={5}
                  spellCheck={false}
                  value={modelsText}
                  placeholder={'deepseek-v4.1-flash\ndeepseek-v4-pro'}
                  onChange={event => setModelsText(event.target.value)}
                />
              </Field>

              <Field
                label="API Key"
                hint={t('assistant.settings.field.apiKey.hint')}
              >
                <input
                  className="input mono"
                  type="password"
                  autoComplete="off"
                  value={apiKey}
                  placeholder={
                    data?.api_key_set ? t('assistant.settings.field.apiKey.placeholderSet') : 'sk-…'
                  }
                  onChange={event => setAPIKey(event.target.value)}
                />
              </Field>

              {data?.api_key_set ? (
                <label className="flex items-center gap-2 text-sm text-muted-fg">
                  <input
                    type="checkbox"
                    checked={clearKey}
                    onChange={event => setClearKey(event.target.checked)}
                  />
                  {t('assistant.settings.field.clearKey')}
                </label>
              ) : null}

              <div className="grid grid-cols-2 gap-3">
                <Field label={t('assistant.settings.field.maxSteps.label')} hint="1-64">
                  <input
                    className="input"
                    type="number"
                    min={1}
                    max={64}
                    value={maxSteps}
                    onChange={event => setMaxSteps(Number(event.target.value))}
                  />
                </Field>
                <Field label={t('assistant.settings.field.timeout.label')} hint="10-600">
                  <input
                    className="input"
                    type="number"
                    min={10}
                    max={600}
                    value={timeoutSeconds}
                    onChange={event => setTimeoutSeconds(Number(event.target.value))}
                  />
                </Field>
                <Field
                  label={t('assistant.settings.field.language.label')}
                  hint={t('assistant.settings.field.language.hint')}
                >
                  <select
                    className="input"
                    value={language}
                    onChange={event => setLanguage(event.target.value)}
                  >
                    <option value="zh-CN">简体中文</option>
                    <option value="zh-TW">繁體中文</option>
                    <option value="en">English</option>
                  </select>
                </Field>
              </div>

              <div className="rounded-lg border border-border bg-muted px-3 py-2 text-xs text-subtle">
                <p>
                  {t('assistant.settings.info.source', {
                    source: t(sourceLabelKey(data?.source)),
                  })}
                </p>
                {data?.config_path ? <p className="mono mt-1 break-all">{data.config_path}</p> : null}
                <p className="mt-1">{t('assistant.settings.info.saveNote')}</p>
              </div>
            </>
          )}

          {open ? <ChannelSettingsPanel /> : null}

          {saveMutation.isError ? (
            <p className="text-sm text-[var(--danger)]">{errorText(saveMutation.error)}</p>
          ) : null}
        </div>

        <div className="flex items-center justify-end gap-2 border-t border-border px-4 py-3">
          <button type="button" className="btn btn-sm" onClick={onClose}>
            {t('components.common.cancel')}
          </button>
          <button
            type="button"
            className="btn btn-sm btn-primary"
            disabled={saveMutation.isPending || !baseURL.trim() || !model.trim()}
            onClick={() => saveMutation.mutate()}
          >
            {saveMutation.isPending
              ? t('assistant.settings.action.saving')
              : t('assistant.settings.action.save')}
          </button>
        </div>
      </div>
    </div>
  )
}

function sourceLabelKey(source?: string): string {
  switch (source) {
    case 'file':
      return 'assistant.settings.info.source.file'
    case 'env':
      return 'assistant.settings.info.source.env'
    default:
      return 'assistant.settings.info.source.unset'
  }
}
