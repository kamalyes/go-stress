import type { ReactNode } from 'react'
import { IconChevronRight, type Icon } from '@tabler/icons-react'

/**
 * 录制链路节点：玻璃卡片、渐变图标、右上呼吸状态点、右下淡色序号
 *
 * 序号由父级 counter 自动递增，调用方不用自己算编号
 */
export function FlowNode({
  icon: Icon,
  label,
  value,
  hint,
  action,
}: {
  icon: Icon
  label: string
  value: string
  hint: ReactNode
  /** 行内动作（复制/下载等），跟在数值右侧 */
  action?: ReactNode
}) {
  return (
    <div className="flow-node group h-full">
      <span className="flow-icon">
        <Icon size={16} stroke={1.7} />
      </span>
      <span className="flex min-w-0 flex-1 flex-col gap-0.5">
        <span className="flow-label">{label}</span>
        <span className="flow-value-row">
          <span className="flow-value" title={value}>
            {value}
          </span>
          {action}
        </span>
        <span className="flow-hint">{hint}</span>
      </span>
      <span className="flow-step" aria-hidden />
      <span className="flow-status" aria-hidden />
    </div>
  )
}

/** 链路连接线：流光轨道 + 三颗粒子 + 轻推箭头 */
export function FlowArrow() {
  return (
    <span className="flow-connector" aria-hidden>
      <span className="flow-track" />
      <span className="flow-packet flow-packet-1" />
      <span className="flow-packet flow-packet-2" />
      <span className="flow-packet flow-packet-3" />
      <IconChevronRight className="flow-chevron" size={16} stroke={2} />
    </span>
  )
}

/**
 * 链路外壳：网格底板、双极光、扫描高光、流动描边
 *
 * live 传 true 时右上角「录制中」胶囊的圆点会呼吸，与录制状态联动
 */
export function FlowPreview({
  title,
  live,
  liveText,
  children,
}: {
  title: string
  live: boolean
  liveText: string
  children: ReactNode
}) {
  return (
    <section className="flow-preview relative overflow-hidden rounded-2xl border p-4">
      <span className="flow-aurora flow-aurora-a" aria-hidden />
      <span className="flow-aurora flow-aurora-b" aria-hidden />
      <span className="flow-grid" aria-hidden />
      <span className="flow-scan" aria-hidden />
      <div className="relative z-10 flex items-center justify-between gap-3">
        <span className="flow-title">{title}</span>
        <span className={live ? 'flow-live' : 'flow-live is-idle'}>
          <span className="flow-live-dot" aria-hidden />
          {liveText}
        </span>
      </div>
      <div className="flow-stage relative z-10 mt-3 grid grid-cols-1 items-stretch gap-2 md:grid-cols-[minmax(0,1fr)_auto_minmax(0,1fr)_auto_minmax(0,1fr)]">
        {children}
      </div>
    </section>
  )
}
