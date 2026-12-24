import { useEffect, useRef, type ReactNode } from 'react'
import { IconCommand, IconSparkles, IconTerminal2 } from '@tabler/icons-react'
import type { AssistantAgentRole } from '@/lib/api'
import { useI18n } from '@/lib/i18n'
import type { PaletteItem } from './slash'

/**
 * 输入框左侧「+」菜单：把命令、技能、子 agent 与可用工具摊开给用户点
 *
 * 命令与技能走和斜杠补全同一套数据，点了就执行或选中；子 agent 点了是「点名派发」，
 * 工具列表只做展示——它们由模型调用，人手点不了
 */
export function ComposerMenu({
  commands,
  skills,
  agents,
  tools,
  onPick,
  onPickAgent,
  onOpenSlash,
  onClose,
}: {
  commands: PaletteItem[]
  skills: PaletteItem[]
  agents: AssistantAgentRole[]
  tools: string[]
  onPick: (item: PaletteItem) => void
  onPickAgent: (name: string) => void
  onOpenSlash: () => void
  onClose: () => void
}) {
  const { t } = useI18n()
  const menuRef = useRef<HTMLDivElement | null>(null)

  // 点外面就关：用文档级监听而不是全屏遮罩，
  // 否则遮罩会把输入框整排按钮一起盖住，点哪个都只是先关掉菜单
  useEffect(() => {
    const onPointerDown = (event: PointerEvent) => {
      const target = event.target as Element | null
      if (!target) return
      if (menuRef.current?.contains(target)) return
      // 触发器自己负责开合，这里再关一次会变成「关掉又立刻打开」；
      // 点别的胶囊则先关掉自己，让那个胶囊的弹层接管
      const trigger = target.closest('[data-composer-trigger]')
      if (trigger && trigger.getAttribute('data-composer-trigger') === 'menu') return
      onClose()
    }
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') onClose()
    }
    document.addEventListener('pointerdown', onPointerDown, true)
    document.addEventListener('keydown', onKeyDown)
    return () => {
      document.removeEventListener('pointerdown', onPointerDown, true)
      document.removeEventListener('keydown', onKeyDown)
    }
  }, [onClose])

  return (
    <div
      ref={menuRef}
      className="absolute bottom-[calc(100%+8px)] left-0 z-30 flex max-h-[420px] w-[320px] flex-col overflow-y-auto rounded-[10px] border border-border-strong bg-background shadow-lg"
    >
      <div className="p-1.5">
        <MenuItem
          icon={<IconCommand size={14} stroke={1.7} />}
          title={t('assistant.menu.slash.title')}
          hint={t('assistant.menu.slash.hint')}
          onClick={onOpenSlash}
        />
      </div>

      {commands.length > 0 ? (
        <Section label={t('assistant.menu.section.commands')}>
          {commands.map(item => (
            <MenuItem
              key={item.name}
              icon={<IconTerminal2 size={14} stroke={1.7} />}
              title={item.title}
              hint={item.description}
              mono={`/${item.name}`}
              onClick={() => onPick(item)}
            />
          ))}
        </Section>
      ) : null}

      {skills.length > 0 ? (
        <Section label={t('assistant.menu.section.skills')}>
          {skills.map(item => (
            <MenuItem
              key={item.name}
              icon={<IconSparkles size={14} stroke={1.7} />}
              title={item.title}
              hint={item.description}
              mono={`/${item.name}`}
              onClick={() => onPick(item)}
            />
          ))}
        </Section>
      ) : null}

      {agents.length > 0 ? (
        <Section label={t('assistant.menu.section.agents')}>
          {agents.map(agent => (
            <MenuItem
              key={agent.name}
              icon={<IconSparkles size={14} stroke={1.7} />}
              title={agent.title}
              hint={agent.description}
              mono={agent.name}
              onClick={() => onPickAgent(agent.name)}
            />
          ))}
          <p className="px-2 pb-1.5 text-[11px] text-subtle">{t('assistant.menu.agentsHint')}</p>
        </Section>
      ) : null}

      <Section label={t('assistant.menu.section.tools', { count: tools.length })}>
        <div className="flex flex-wrap gap-1 px-2 pb-1.5">
          {tools.map(name => (
            <span
              key={name}
              className="rounded-[5px] bg-muted px-1.5 py-0.5 font-mono text-[11px] text-muted-fg"
            >
              {name}
            </span>
          ))}
        </div>
        <p className="px-2 pb-1.5 text-[11px] text-subtle">{t('assistant.menu.toolsHint')}</p>
      </Section>
    </div>
  )
}

function Section({ label, children }: { label: string; children: ReactNode }) {
  return (
    <div className="border-t border-border py-1.5">
      <div className="px-2.5 py-1 text-[10.5px] uppercase tracking-wider text-subtle">{label}</div>
      {children}
    </div>
  )
}

function MenuItem({
  icon,
  title,
  hint,
  mono,
  onClick,
}: {
  icon: ReactNode
  title: string
  hint?: string
  mono?: string
  onClick: () => void
}) {
  return (
    <button
      type="button"
      onClick={onClick}
      className="flex w-full items-start gap-2 rounded-[7px] px-2 py-1.5 text-left transition hover:bg-muted"
    >
      <span className="mt-[2px] shrink-0 text-subtle">{icon}</span>
      <span className="min-w-0 flex-1">
        <span className="flex items-center gap-1.5">
          <span className="truncate text-[12.5px] text-foreground">{title}</span>
          {mono ? <span className="shrink-0 font-mono text-[11px] text-subtle">{mono}</span> : null}
        </span>
        {hint ? <span className="mt-0.5 block truncate text-[11px] text-subtle">{hint}</span> : null}
      </span>
    </button>
  )
}
