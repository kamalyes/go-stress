import type { AssistantSkill } from '@/lib/api'
import { translate, useI18n } from '@/lib/i18n'

/** 面板条目：技能来自后端，动作是纯前端命令 */
export interface PaletteItem {
  kind: 'skill' | 'action'
  name: string
  title: string
  description: string
}

/** 本地命令：不进后端技能表，直接触发界面动作 */
export function localCommands(): PaletteItem[] {
  return [
    {
      kind: 'action',
      name: 'remember',
      title: translate('assistant.slash.cmd.remember.title'),
      description: translate('assistant.slash.cmd.remember.desc'),
    },
    {
      kind: 'action',
      name: 'memory',
      title: translate('assistant.slash.cmd.memory.title'),
      description: translate('assistant.slash.cmd.memory.desc'),
    },
    {
      kind: 'action',
      name: 'new',
      title: translate('assistant.slash.cmd.new.title'),
      description: translate('assistant.slash.cmd.new.desc'),
    },
    {
      kind: 'action',
      name: 'clear',
      title: translate('assistant.slash.cmd.clear.title'),
      description: translate('assistant.slash.cmd.clear.desc'),
    },
    {
      kind: 'action',
      name: 'settings',
      title: translate('assistant.slash.cmd.settings.title'),
      description: translate('assistant.slash.cmd.settings.desc'),
    },
    {
      kind: 'action',
      name: 'stop',
      title: translate('assistant.slash.cmd.stop.title'),
      description: translate('assistant.slash.cmd.stop.desc'),
    },
  ]
}

/** 技能转成面板条目 */
export function skillItems(skills: AssistantSkill[]): PaletteItem[] {
  return skills.map(skill => ({
    kind: 'skill' as const,
    name: skill.name,
    title: skill.title,
    description: skill.description,
  }))
}

/**
 * 判断输入是否处于「斜杠命令」状态
 *
 * 只在开头是 / 且还没打空格时触发；一旦开始写正文就收起面板，
 * 否则用户输入「/ 路径」这类正文也会被误判成命令
 */
export function slashQuery(draft: string): string | null {
  if (!draft.startsWith('/')) return null
  const body = draft.slice(1)
  if (/\s/.test(body)) return null
  return body
}

/** 按命令名与标题做模糊过滤 */
export function filterItems(items: PaletteItem[], query: string): PaletteItem[] {
  const keyword = query.trim().toLowerCase()
  if (!keyword) return items
  return items.filter(
    item =>
      item.name.toLowerCase().includes(keyword) || item.title.toLowerCase().includes(keyword),
  )
}

/** 斜杠补全面板：键盘事件由输入框统一处理，这里只负责渲染 */
export function SlashPanel({
  items,
  activeIndex,
  onPick,
}: {
  items: PaletteItem[]
  activeIndex: number
  onPick: (item: PaletteItem) => void
}) {
  const { t } = useI18n()
  if (items.length === 0) {
    return (
      <div className="slash-panel">
        <p className="slash-empty">{t('assistant.slash.empty')}</p>
      </div>
    )
  }

  return (
    <div className="slash-panel">
      {items.map((item, index) => (
        <button
          key={`${item.kind}-${item.name}`}
          type="button"
          className={`slash-item${index === activeIndex ? ' is-active' : ''}`}
          // mousedown 阻止默认行为，避免输入框先失焦导致点击丢失
          onMouseDown={event => {
            event.preventDefault()
            onPick(item)
          }}
        >
          <span className="slash-name">/{item.name}</span>
          <span className="slash-meta">
            <span className="slash-title">{item.title}</span>
            <span className="slash-desc">{item.description}</span>
          </span>
          <span className={`slash-kind${item.kind === 'skill' ? ' is-skill' : ''}`}>
            {item.kind === 'skill'
              ? t('assistant.context.kind.skill')
              : t('assistant.menu.section.commands')}
          </span>
        </button>
      ))}
    </div>
  )
}
