import { useId } from 'react'
import { useI18n } from '@/lib/i18n'

export interface TrendPoint {
  /** 秒级时间戳 */
  t: number
  value: number
}

interface TrendChartProps {
  points: TrendPoint[]
  color?: string
  height?: number
  emptyText?: string
}

/**
 * 轻量面积趋势图：纯 SVG，不引图表库
 *
 * 点数不足 2 个时显示占位文案，避免画一条毫无意义的直线
 */
export function TrendChart({
  points,
  color = 'var(--chart-3)',
  height = 180,
  emptyText,
}: TrendChartProps) {
  const { t } = useI18n()
  const rawId = useId()
  const gradientId = `trend-${rawId.replace(/[^a-zA-Z0-9]/g, '')}`

  if (points.length < 2) {
    return (
      <div className="flex items-center justify-center text-xs text-subtle" style={{ height }}>
        {emptyText ?? t('components.trendChart.empty')}
      </div>
    )
  }

  const width = 640
  const pad = 12
  const peak = Math.max(...points.map(point => point.value), 1)
  const stepX = (width - pad * 2) / Math.max(points.length - 1, 1)
  const coords = points.map((point, index) => ({
    x: pad + index * stepX,
    y: height - pad - (Math.max(point.value, 0) / peak) * (height - pad * 2),
  }))

  const line = coords
    .map((item, index) => `${index === 0 ? 'M' : 'L'}${item.x.toFixed(1)},${item.y.toFixed(1)}`)
    .join(' ')
  const area = `${line} L${coords[coords.length - 1].x.toFixed(1)},${height - pad} L${coords[0].x.toFixed(1)},${height - pad} Z`
  const last = coords[coords.length - 1]

  return (
    <svg viewBox={`0 0 ${width} ${height}`} className="w-full" style={{ height }} aria-hidden>
      <defs>
        <linearGradient id={gradientId} x1="0" y1="0" x2="0" y2="1">
          <stop offset="0%" stopColor={color} stopOpacity="0.32" />
          <stop offset="100%" stopColor={color} stopOpacity="0.02" />
        </linearGradient>
      </defs>

      {[0.25, 0.5, 0.75].map(ratio => {
        const y = height - pad - (height - pad * 2) * ratio
        return (
          <line
            key={ratio}
            x1={pad}
            x2={width - pad}
            y1={y}
            y2={y}
            stroke="var(--border)"
            strokeDasharray="4 6"
            strokeWidth="1"
          />
        )
      })}

      <path d={area} fill={`url(#${gradientId})`} />
      <path
        d={line}
        fill="none"
        stroke={color}
        strokeWidth="2"
        strokeLinejoin="round"
        strokeLinecap="round"
        vectorEffect="non-scaling-stroke"
      />
      <circle cx={last.x} cy={last.y} r="4" fill={color} className="dash-spark-dot" />
    </svg>
  )
}
