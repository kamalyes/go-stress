import { createContext, useCallback, useContext, useEffect, useMemo, useState, type ReactNode } from 'react'
import en from './en'
import zhCN from './zh-CN'
import zhTW from './zh-TW'

/** 支持的语言：简体中文 / 繁体中文 / 英文 */
export type Locale = 'zh-CN' | 'zh-TW' | 'en'

type MessageDict = Record<string, string>

/** 语言包集中管理：直接维护同目录 en.ts / zh-CN.ts / zh-TW.ts，key 为带模块前缀的语义化英文路径（如 cases.list.title） */
const MESSAGES: Record<Locale, MessageDict> = {
  'zh-CN': zhCN,
  'zh-TW': zhTW,
  en,
}

const STORAGE_KEY = 'go-stress.locale'

/** 规范化语言标识：兼容浏览器 navigator.language 与历史值 */
export function normalizeLocale(raw?: string | null): Locale {
  const value = (raw || '').trim().toLowerCase()
  if (value === 'zh-tw' || value === 'zh-hk' || value === 'zh-hant' || value.startsWith('zh-hant')) return 'zh-TW'
  if (value === 'en' || value.startsWith('en-')) return 'en'
  if (value === 'zh-cn' || value.startsWith('zh')) return 'zh-CN'
  return 'zh-CN'
}

function initialLocale(): Locale {
  if (typeof window === 'undefined') return 'zh-CN'
  const saved = window.localStorage.getItem(STORAGE_KEY)
  if (saved) return normalizeLocale(saved)
  return normalizeLocale(window.navigator.language)
}

/** 当前语言快照：供非组件函数（helper、常量表）调用 translate 时读取 */
let currentLocale: Locale = initialLocale()

function interpolate(template: string, vars?: Record<string, string | number>): string {
  if (!vars) return template
  return template.replace(/\{(\w+)\}/g, (_, name: string) => String(vars[name] ?? `{${name}}`))
}

/** 按指定语言翻译：当前语言缺失时回落简体中文，再缺失则直接展示 key */
function translateWith(locale: Locale, key: string, vars?: Record<string, string | number>): string {
  const template = MESSAGES[locale][key] ?? MESSAGES['zh-CN'][key] ?? key
  return interpolate(template, vars)
}

/** 非 Hook 翻译函数：在 helper/事件回调里使用；组件内仍推荐 useI18n().t 以获得响应式刷新 */
export function translate(key: string, vars?: Record<string, string | number>): string {
  return translateWith(currentLocale, key, vars)
}

interface I18nValue {
  locale: Locale
  setLocale: (locale: Locale) => void
  t: (key: string, vars?: Record<string, string | number>) => string
}

const I18nContext = createContext<I18nValue | null>(null)

/** 国际化 Provider：语言切换写入本地存储并即时重渲染，同时同步 html lang */
export function I18nProvider({ children }: { children: ReactNode }) {
  const [locale, setLocaleState] = useState<Locale>(initialLocale)
  // 保持模块级快照与 React 状态同步，避免非组件调用读到旧语言
  currentLocale = locale

  useEffect(() => {
    document.documentElement.lang = locale
    try {
      window.localStorage.setItem(STORAGE_KEY, locale)
    } catch {
      // 隐身模式等场景写不了存储时忽略，当前会话仍可切换
    }
  }, [locale])

  const setLocale = useCallback((next: Locale) => {
    const normalized = normalizeLocale(next)
    currentLocale = normalized
    setLocaleState(normalized)
  }, [])

  const t = useCallback(
    (key: string, vars?: Record<string, string | number>) => translateWith(locale, key, vars),
    [locale],
  )

  const value = useMemo<I18nValue>(() => ({ locale, setLocale, t }), [locale, setLocale, t])
  return <I18nContext.Provider value={value}>{children}</I18nContext.Provider>
}

/** 读取当前语言与翻译函数；未包 Provider 时回落简体中文避免崩溃 */
export function useI18n(): I18nValue {
  const ctx = useContext(I18nContext)
  if (ctx) return ctx
  return {
    locale: currentLocale,
    setLocale: () => undefined,
    t: (key, vars) => translateWith(currentLocale, key, vars),
  }
}
