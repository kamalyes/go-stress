import { type Dispatch, type SetStateAction, useEffect, useMemo, useRef, useState } from 'react'
import { useNavigate } from 'react-router'
import { IconCommand, IconSearch } from '@tabler/icons-react'
import { useI18n } from '@/lib/i18n'

interface PalettePage {
  label: string
  to?: string
  href?: string
}

interface PaletteGroup {
  label: string
  items: PalettePage[]
}

interface Command {
  key: string
  label: string
  group: string
  to?: string
  href?: string
  keywords: string
}

/**
 * 命令面板：⌘K / Ctrl+K 唤起，按名字跳页面
 *
 * 控制台页面多起来以后，靠侧边栏找入口不如直接打两个字；
 * 这里只做「去某页」一类动作，不掺业务操作，免得变成第二个设置面板
 */
export function CommandPalette({ groups, open, setOpen }: {
  groups: PaletteGroup[]
  open: boolean
  setOpen: Dispatch<SetStateAction<boolean>>
}) {
  const { t } = useI18n()
  const navigate = useNavigate()
  const [keyword, setKeyword] = useState('')
  const [index, setIndex] = useState(0)
  const inputRef = useRef<HTMLInputElement | null>(null)

  const commands = useMemo<Command[]>(
    () =>
      groups.flatMap(group =>
        group.items.map(item => ({
          key: `${group.label}:${item.to ?? item.href ?? item.label}`,
          label: item.label,
          group: group.label,
          to: item.to,
          href: item.href,
          keywords: `${group.label} ${item.label}`.toLowerCase(),
        })),
      ),
    [groups],
  )

  const visible = useMemo(() => {
    const query = keyword.trim().toLowerCase()
    if (!query) return commands
    return commands.filter(command => command.keywords.includes(query))
  }, [commands, keyword])

  // ⌘K 全局唤起；输入框里也生效，避免用户先点走焦点
  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === 'k') {
        event.preventDefault()
        setOpen(value => !value)
        return
      }
      if (!open) return
      if (event.key === 'Escape') {
        event.preventDefault()
        setOpen(false)
      }
    }
    document.addEventListener('keydown', onKeyDown)
    return () => document.removeEventListener('keydown', onKeyDown)
  }, [open, setOpen])

  useEffect(() => {
    if (!open) {
      setKeyword('')
      setIndex(0)
      return
    }
    const previous = document.activeElement
    const timer = window.setTimeout(() => inputRef.current?.focus(), 30)
    return () => {
      window.clearTimeout(timer)
      if (previous instanceof HTMLElement) previous.focus({ preventScroll: true })
    }
  }, [open])

  const run = (command: Command | undefined) => {
    if (!command) return
    setOpen(false)
    if (command.href) {
      window.open(command.href, '_blank', 'noreferrer')
      return
    }
    if (command.to) navigate(command.to)
  }

  const selected = useRef<HTMLButtonElement>(null)
  useEffect(() => {
    selected.current?.scrollIntoView({ block: 'nearest' })
  }, [index, keyword, open])

  if (!open) return null

  return (
    <div
      className="palette-mask"
      role="presentation"
      onMouseDown={event => {
        if (event.target === event.currentTarget) setOpen(false)
      }}
    >
      <div
        className="palette-panel"
        role="dialog"
        aria-modal="true"
        aria-label={t('components.commandPalette.aria')}
      >
        <div className="flex items-center gap-2 border-b border-border px-3.5 py-3">
          <IconSearch size={15} stroke={1.8} className="text-subtle" />
          <input
            ref={inputRef}
            value={keyword}
            aria-label={t('components.commandPalette.searchAria')}
            onChange={event => {
              setKeyword(event.target.value)
              setIndex(0)
            }}
            onKeyDown={event => {
              if (event.nativeEvent.isComposing) return
              if (event.key === 'ArrowDown') {
                event.preventDefault()
                setIndex(current => (visible.length === 0 ? 0 : (current + 1) % visible.length))
                return
              }
              if (event.key === 'ArrowUp') {
                event.preventDefault()
                setIndex(current =>
                  visible.length === 0 ? 0 : (current - 1 + visible.length) % visible.length,
                )
                return
              }
              if (event.key === 'Enter') {
                event.preventDefault()
                run(visible[index])
              }
            }}
            placeholder={t('components.commandPalette.placeholder')}
            className="h-8 min-w-0 flex-1 bg-transparent text-[13.5px] text-foreground outline-none placeholder:text-subtle"
          />
          <kbd className="kbd">Esc</kbd>
        </div>

        <div className="max-h-[46vh] overflow-y-auto p-1.5">
          {visible.length === 0 ? (
            <p className="px-3 py-8 text-center text-[12.5px] text-subtle">{t('components.commandPalette.empty')}</p>
          ) : (
            visible.map((command, position) => (
              <button
                key={command.key}
                ref={position === index ? selected : undefined}
                type="button"
                onMouseMove={() => setIndex(position)}
                onClick={() => run(command)}
                className={`palette-item${position === index ? ' is-active' : ''}`}
              >
                <span className="min-w-0 flex-1 truncate text-[13px] text-foreground">
                  {command.label}
                </span>
                <span className="palette-item-group">{command.group}</span>
              </button>
            ))
          )}
        </div>

        <div className="flex items-center gap-3 border-t border-border px-3.5 py-2 text-subtle">
          <span className="flex items-center gap-1.5">
            <kbd className="kbd">
              <IconCommand size={11} stroke={1.8} />
              K
            </kbd>
            {t('components.commandPalette.open')}
          </span>
          <span className="flex items-center gap-1.5">
            <kbd className="kbd">↑↓</kbd>
            {t('components.commandPalette.select')}
          </span>
          <span className="flex items-center gap-1.5">
            <kbd className="kbd">Enter</kbd>
            {t('components.commandPalette.go')}
          </span>
        </div>
      </div>
    </div>
  )
}
