import { IconCode, IconEye, IconRobot, IconShieldCheck, IconTool } from '@tabler/icons-react'

/** 角色头像：团队看板与子 agent 卡片共用的图标 + 配色 */
const ROLE_STYLES: Record<string, { icon: typeof IconEye; tone: string; label: string }> = {
  explore: { icon: IconEye, tone: 'border-sky-500/40 bg-sky-500/10 text-sky-600', label: '探路' },
  coder: { icon: IconCode, tone: 'border-emerald-500/40 bg-emerald-500/10 text-emerald-600', label: '编码' },
  reviewer: {
    icon: IconShieldCheck,
    tone: 'border-violet-500/40 bg-violet-500/10 text-violet-600',
    label: '审阅',
  },
  ops: { icon: IconTool, tone: 'border-amber-500/40 bg-amber-500/10 text-amber-600', label: '运维' },
}

/** roleStyle 取角色的头像样式；未知角色用中性样式兜底 */
function roleStyle(role: string) {
  return ROLE_STYLES[role] ?? { icon: IconRobot, tone: 'border-border bg-muted text-muted-fg', label: '成员' }
}

export function RoleAvatar({ role, size = 18 }: { role: string; size?: number }) {
  const style = roleStyle(role)
  const Icon = style.icon
  return (
    <span
      className={`grid shrink-0 place-items-center rounded-[6px] border ${style.tone}`}
      style={{ width: size, height: size }}
      title={style.label}
    >
      <Icon size={Math.round(size * 0.62)} stroke={1.9} />
    </span>
  )
}
