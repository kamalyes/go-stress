/**
 * 左侧积木面板：按「请求 / 控制流 / 数据 / 脚本 / 故障 / 复用」分组
 *
 * 支持点击添加与拖入画布两种方式；带分组搜索与每块积木的一句说明。
 *
 * [EN] Left palette grouping every flow node type, supporting click-to-add and drag-to-canvas.
 */
import { useMemo, useState } from 'react'
import clsx from 'clsx'
import { SearchInput } from '@/components/ui'
import { useI18n } from '@/lib/i18n'
import type { V1FlowNodeType } from '@/lib/api/business'
import { groupedCatalog } from './node-catalog'

export function FlowPalette({
  disabled,
  onAdd,
}: {
  /** 单接口布局不允许再加节点 */
  disabled?: boolean
  onAdd: (type: V1FlowNodeType) => void
}) {
  const { t, locale } = useI18n()
  const [keyword, setKeyword] = useState('')
  const sections = useMemo(() => {
    const query = keyword.trim().toLowerCase()
    const groups = groupedCatalog()
    if (!query) return groups
    return groups
      .map(section => ({
        ...section,
        items: section.items.filter(item =>
          [item.label, item.short, item.description, t(`cases.palette.group.${section.group}`)]
            .join(' ')
            .toLowerCase()
            .includes(query),
        ),
      }))
      .filter(section => section.items.length > 0)
  }, [keyword, locale, t])

  return (
    <aside className="flow-palette flex min-w-0 shrink-0 flex-col border-r border-border">
      <div className="border-b border-border px-3 py-2.5">
        <div className="mb-2 flex items-center justify-between">
          <span className="text-[12px] font-semibold">{t('cases.palette.title')}</span>
          <span className="text-[10px] text-subtle">{t('cases.palette.hint')}</span>
        </div>
        <div className="flow-palette-search">
          <SearchInput value={keyword} onChange={setKeyword} placeholder={t('cases.palette.searchPlaceholder')} />
        </div>
      </div>
      <div className="min-h-0 flex-1 overflow-auto px-2 py-2">
        {disabled ? (
          <p className="mb-2 rounded-[8px] border border-dashed border-border px-2.5 py-2 text-[11px] text-subtle">
            {t('cases.palette.disabledHint')}
          </p>
        ) : null}
        {sections.length === 0 ? (
          <p className="px-2 py-3 text-[11px] text-subtle">{t('cases.palette.empty')}</p>
        ) : null}
        {sections.map(section => (
          <div key={section.group} className="mb-2.5">
            <div className="px-1.5 pb-1 text-[10px] font-semibold uppercase tracking-wide text-subtle">
              {t(`cases.palette.group.${section.group}`)}
            </div>
            <div className="flex flex-col gap-1">
              {section.items.map(item => {
                const Icon = item.icon
                const textTone = item.tone.split(' ').find(token => token.startsWith('text-')) ?? ''
                return (
                  <button
                    key={item.type}
                    type="button"
                    draggable={!disabled}
                    disabled={disabled}
                    title={item.description}
                    className={clsx(
                      'flow-palette-item group flex items-start gap-2 rounded-[8px] border border-transparent px-2 py-1.5 text-left transition-colors hover:border-border hover:bg-muted disabled:cursor-not-allowed disabled:opacity-50',
                      keyword.trim() && 'border-border bg-background',
                    )}
                    onClick={() => onAdd(item.type)}
                    onDragStart={event => {
                      event.dataTransfer.setData('application/x-go-stress-node-type', item.type)
                      event.dataTransfer.effectAllowed = 'copy'
                    }}
                  >
                    <span className={clsx('flow-node-icon mt-0.5 shrink-0', textTone)}>
                      <Icon size={14} stroke={1.9} />
                    </span>
                    <span className="min-w-0 flex-1">
                      <span className="block text-[12px] font-medium text-foreground">{item.label}</span>
                      <span className="block whitespace-normal break-words text-[10px] leading-[1.4] text-subtle">
                        {item.description}
                      </span>
                    </span>
                  </button>
                )
              })}
            </div>
          </div>
        ))}
      </div>
      <div className="border-t border-border px-3 py-2 text-[10px] leading-relaxed text-subtle">
        {t('cases.palette.footerHint')}
      </div>
    </aside>
  )
}
