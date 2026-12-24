import { IconUsers } from '@tabler/icons-react'
import { useI18n } from '@/lib/i18n'
import { RoleAvatar } from './avatars'
import type { AgentTrace } from './types'

/**
 * 团队看板：把本轮所有子 agent 汇总成一条成员带
 *
 * 数据来自每一轮的工具卡片（name=task 时带 agent 过程），因此刷新后从历史
 * 还原的轮次也能显示；没有子 agent 时整条不渲染
 */
export function TeamBoard({ members }: { members: AgentTrace[] }) {
  const { t } = useI18n()
  if (members.length === 0) return null
  const running = members.filter(member => member.state === 'running').length
  return (
    <div className="flex flex-wrap items-center gap-1.5 border-b border-border bg-surface px-4 py-2 max-lg:px-3">
      <span className="flex items-center gap-1.5 font-mono text-[11px] text-subtle">
        <IconUsers size={12} stroke={1.8} />
        {t('assistant.team.members', { count: members.length })}
        {running > 0 ? t('assistant.team.running', { count: running }) : ''}
      </span>
      {members.map(member => (
        <span
          key={member.id}
          title={member.task}
          className={
            member.state === 'error'
              ? 'flex items-center gap-1 rounded-full border border-danger/40 bg-danger/10 py-0.5 pl-0.5 pr-2 font-mono text-[10.5px] text-danger'
              : member.state === 'running'
                ? 'flex items-center gap-1 rounded-full border border-primary/40 bg-primary/10 py-0.5 pl-0.5 pr-2 font-mono text-[10.5px] text-primary'
                : 'flex items-center gap-1 rounded-full border border-border bg-muted py-0.5 pl-0.5 pr-2 font-mono text-[10.5px] text-muted-fg'
          }
        >
          <RoleAvatar role={member.role} />
          {member.role}
          {member.stepCount ? (
            <span className="opacity-60">{t('assistant.team.steps', { count: member.stepCount })}</span>
          ) : null}
        </span>
      ))}
    </div>
  )
}
