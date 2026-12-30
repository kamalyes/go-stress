import { IconLanguage } from '@tabler/icons-react'
import { useI18n, type Locale } from '@/lib/i18n'

const OPTIONS: Locale[] = ['zh-CN', 'zh-TW', 'en']

/** 语言切换：集中语言包 + 本地存储，切换即时生效，无需刷新页面 */
export function LanguageSwitcher() {
  const { locale, loading, setLocale, t } = useI18n()
  return (
    <label className="flex items-center gap-1 rounded-lg border border-border bg-card px-1.5 py-1 text-[11.5px]" title={t('shell.language')}>
      <IconLanguage size={14} stroke={1.7} className="text-muted-fg" />
      <select
        aria-label={t('shell.language')}
        className="bg-transparent text-foreground outline-none"
        disabled={loading}
        aria-busy={loading}
        value={locale}
        onChange={event => setLocale(event.target.value as Locale)}
      >
        {OPTIONS.map(option => (
          <option key={option} value={option}>
            {t(`locale.${option}`)}
          </option>
        ))}
      </select>
    </label>
  )
}
