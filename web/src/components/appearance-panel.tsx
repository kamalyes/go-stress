import { useEffect, useMemo, useState, type ReactNode } from 'react'
import { IconCheck, IconRefresh, IconX } from '@tabler/icons-react'
import clsx from 'clsx'
import { useI18n } from '@/lib/i18n'
import { useTheme } from '@/lib/theme-provider'
import {
  COLOR_PRESETS,
  DEFAULT_APPEARANCE,
  FONT_SIZE_MAX_PX,
  FONT_SIZE_MIN_PX,
  normalizeHex,
  type LayoutMode,
  type SidebarVariant,
  type ThemeMode,
} from '@/lib/theme'

const MODES: Array<{ value: ThemeMode; label: string }> = [
  { value: 'light', label: 'components.appearance.mode.light' },
  { value: 'dark', label: 'components.appearance.mode.dark' },
  { value: 'system', label: 'components.appearance.mode.system' },
]

const SIDEBAR_VARIANTS: Array<{ value: SidebarVariant; label: string }> = [
  { value: 'inset', label: 'components.appearance.sidebar.inset' },
  { value: 'floating', label: 'components.appearance.sidebar.floating' },
  { value: 'attached', label: 'components.appearance.sidebar.attached' },
]

const LAYOUT_MODES: Array<{ value: LayoutMode; label: string }> = [
  { value: 'default', label: 'components.appearance.layout.default' },
  { value: 'compact', label: 'components.appearance.layout.compact' },
  { value: 'full', label: 'components.appearance.layout.full' },
]

function PanelSection({
  title,
  hint,
  side,
  children,
}: {
  title: string
  hint?: string
  side?: ReactNode
  children: ReactNode
}) {
  return (
    <section className="panel-section">
      <div className="panel-section-head">
        <h4>{title}</h4>
        {side ? <span className="panel-section-side">{side}</span> : null}
      </div>
      {children}
      {hint ? <p className="panel-section-hint">{hint}</p> : null}
    </section>
  )
}

/** 外观设置抽屉：明暗模式、侧边栏样式、布局、主题色与全局字号 */
export function AppearancePanel({ open, onClose }: { open: boolean; onClose: () => void }) {
  const { t } = useI18n()
  const {
    mode,
    dark,
    primaryColor,
    fontSizePx,
    sidebarVariant,
    layoutMode,
    setMode,
    setPrimaryColor,
    setFontSize,
    setSidebarVariant,
    setLayoutMode,
    reset,
  } = useTheme()

  const [hexDraft, setHexDraft] = useState(primaryColor)

  useEffect(() => {
    setHexDraft(primaryColor)
  }, [primaryColor])

  const normalized = useMemo(() => normalizeHex(hexDraft), [hexDraft])

  if (!open) return null

  const unchanged =
    mode === DEFAULT_APPEARANCE.mode &&
    primaryColor === DEFAULT_APPEARANCE.primaryColor &&
    fontSizePx === DEFAULT_APPEARANCE.fontSizePx &&
    sidebarVariant === DEFAULT_APPEARANCE.sidebarVariant &&
    layoutMode === DEFAULT_APPEARANCE.layoutMode

  return (
    <div
      className="drawer-mask"
      onClick={event => {
        if (event.target === event.currentTarget) onClose()
      }}
    >
      <div className="drawer" role="dialog" aria-modal="true" aria-label={t('components.appearance.title')}>
        <div className="drawer-head">
          <div>
            <h3>{t('components.appearance.title')}</h3>
            <p className="text-xs text-muted-fg">{t('components.appearance.subtitle')}</p>
          </div>
          <button type="button" className="btn-remove" onClick={onClose} aria-label={t('components.common.close')}>
            <IconX size={14} stroke={1.8} />
          </button>
        </div>

        <div className="drawer-body">
          <PanelSection
            title={t('components.appearance.themeMode')}
            hint={
              mode === 'system'
                ? t('components.appearance.followSystem', {
                    mode: dark ? t('components.appearance.mode.dark') : t('components.appearance.mode.light'),
                  })
                : undefined
            }
          >
            <div className="option-grid grid-cols-3">
              {MODES.map(item => (
                <button
                  type="button"
                  key={item.value}
                  className={clsx('option-card', mode === item.value && 'is-active')}
                  onClick={() => setMode(item.value)}
                >
                  <span className={clsx('thumb', `thumb-mode-${item.value}`)}>
                    <i />
                    <i />
                    <i />
                  </span>
                  <span className="option-label">{t(item.label)}</span>
                </button>
              ))}
            </div>
          </PanelSection>

          <PanelSection title={t('components.appearance.sidebarStyle')}>
            <div className="option-grid grid-cols-3">
              {SIDEBAR_VARIANTS.map(item => (
                <button
                  type="button"
                  key={item.value}
                  className={clsx('option-card', sidebarVariant === item.value && 'is-active')}
                  onClick={() => setSidebarVariant(item.value)}
                >
                  <span className={clsx('thumb', 'thumb-layout', `thumb-sidebar-${item.value}`)}>
                    <b />
                    <i />
                    <i />
                  </span>
                  <span className="option-label">{t(item.label)}</span>
                </button>
              ))}
            </div>
          </PanelSection>

          <PanelSection title={t('components.appearance.layout')}>
            <div className="option-grid grid-cols-3">
              {LAYOUT_MODES.map(item => (
                <button
                  type="button"
                  key={item.value}
                  className={clsx('option-card', layoutMode === item.value && 'is-active')}
                  onClick={() => setLayoutMode(item.value)}
                >
                  <span className={clsx('thumb', 'thumb-layout', `thumb-mode-layout-${item.value}`)}>
                    <b />
                    <i />
                    <i />
                  </span>
                  <span className="option-label">{t(item.label)}</span>
                </button>
              ))}
            </div>
          </PanelSection>

          <PanelSection
            title={t('components.appearance.primaryColor')}
            side={<span className="font-mono text-xs uppercase text-muted-fg">{normalized ?? primaryColor}</span>}
            hint={t('components.appearance.primaryColorHint')}
          >
            <div className="color-grid">
              {COLOR_PRESETS.map(item => {
                const active = normalized === item.color
                return (
                  <button
                    type="button"
                    key={item.id}
                    className={clsx('color-dot', active && 'is-active')}
                    style={{ backgroundColor: item.color }}
                    title={t(item.label)}
                    aria-label={t(item.label)}
                    aria-pressed={active}
                    onClick={() => setPrimaryColor(item.color)}
                  >
                    {active ? <IconCheck size={14} stroke={3} /> : null}
                  </button>
                )
              })}
            </div>
            <div className="color-custom">
              <input
                type="color"
                className="color-picker"
                value={normalized ?? primaryColor}
                onChange={event => setPrimaryColor(event.target.value.toUpperCase())}
                aria-label={t('components.appearance.customColor')}
              />
              <input
                className="input font-mono"
                value={hexDraft}
                spellCheck={false}
                placeholder="#2389FF"
                onChange={event => {
                  const next = event.target.value.toUpperCase()
                  setHexDraft(next)
                  const parsed = normalizeHex(next)
                  if (parsed) setPrimaryColor(parsed)
                }}
                onBlur={() => setHexDraft(normalized ?? primaryColor)}
              />
            </div>
          </PanelSection>

          <PanelSection
            title={t('components.appearance.fontSize')}
            side={<span className="font-mono text-xs text-muted-fg">{fontSizePx}px</span>}
            hint={t('components.appearance.fontSizeHint')}
          >
            <input
              type="range"
              className="range"
              min={FONT_SIZE_MIN_PX}
              max={FONT_SIZE_MAX_PX}
              step={1}
              value={fontSizePx}
              onChange={event => setFontSize(Number(event.target.value))}
            />
            <div className="flex justify-between text-xs text-subtle">
              <span>{FONT_SIZE_MIN_PX}px</span>
              <span>{FONT_SIZE_MAX_PX}px</span>
            </div>
          </PanelSection>
        </div>

        <div className="border-t border-border px-5 py-3.5">
          <button type="button" className="btn btn-sm w-full" onClick={reset} disabled={unchanged}>
            <IconRefresh size={14} stroke={1.8} />
            {t('components.appearance.reset')}
          </button>
        </div>
      </div>
    </div>
  )
}
