import { IconCode, IconEye, IconRobot, IconShieldCheck, IconTool } from '@tabler/icons-react'
import { useI18n } from '@/lib/i18n'

/** 角色头像：团队看板与子 agent 卡片共用的图标 + 配色 */
const ROLE_STYLES: Record<string, { icon: typeof IconEye; tone: string; labelKey: string }> = {
  explore: { icon: IconEye, tone: 'border-sky-500/40 bg-sky-500/10 text-sky-600', labelKey: 'assistant.role.explore' },
  coder: { icon: IconCode, tone: 'border-emerald-500/40 bg-emerald-500/10 text-emerald-600', labelKey: 'assistant.role.coder' },
  reviewer: {
    icon: IconShieldCheck,
    tone: 'border-violet-500/40 bg-violet-500/10 text-violet-600',
    labelKey: 'assistant.role.reviewer',
  },
  ops: { icon: IconTool, tone: 'border-amber-500/40 bg-amber-500/10 text-amber-600', labelKey: 'assistant.role.ops' },
}

/** roleStyle 取角色的头像样式；未知角色用中性样式兜底 */
function roleStyle(role: string) {
  return (
    ROLE_STYLES[role] ?? {
      icon: IconRobot,
      tone: 'border-border bg-muted text-muted-fg',
      labelKey: 'assistant.role.member',
    }
  )
}

export function RoleAvatar({ role, size = 18 }: { role: string; size?: number }) {
  const { t } = useI18n()
  const style = roleStyle(role)
  const Icon = style.icon
  return (
    <span
      className={`grid shrink-0 place-items-center rounded-[6px] border ${style.tone}`}
      style={{ width: size, height: size }}
      title={t(style.labelKey)}
    >
      <Icon size={Math.round(size * 0.62)} stroke={1.9} />
    </span>
  )
}
