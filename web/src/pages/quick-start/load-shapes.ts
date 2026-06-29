/** 负载曲线预设：尖峰、浸泡、阶梯容量、破坏点；都按目标速率发压并允许自动加并发 */

export type LoadShape = 'spike' | 'soak' | 'step' | 'breakpoint'

export const LOAD_SHAPES: { id: LoadShape; labelKey: string; descKey: string }[] = [
  { id: 'step', labelKey: 'quickStart.shape.step.label', descKey: 'quickStart.shape.step.desc' },
  { id: 'spike', labelKey: 'quickStart.shape.spike.label', descKey: 'quickStart.shape.spike.desc' },
  { id: 'soak', labelKey: 'quickStart.shape.soak.label', descKey: 'quickStart.shape.soak.desc' },
  { id: 'breakpoint', labelKey: 'quickStart.shape.breakpoint.label', descKey: 'quickStart.shape.breakpoint.desc' },
]

interface Stage {
  duration: string
  target_qps: number
  mode?: 'step'
}

export interface ShapePlan {
  durationSeconds: number
  advanced: { stages?: Stage[]; target_qps?: number; max_concurrency: number }
  thresholds?: Record<string, string[]>
  abortOnFail?: { enabled: boolean; delay: string; min_requests: number }
}

/** 自动加并发的上限：按每个请求 1 秒耗时估算峰值所需 worker，至少不低于起始并发 */
export function shapeMaxConcurrency(peak: number, concurrency: number) {
  return Math.min(5000, Math.max(concurrency, Math.ceil(peak)))
}

const stage = (seconds: number, qps: number, mode?: 'step'): Stage => ({
  duration: `${seconds}s`,
  target_qps: Math.max(1, Math.round(qps)),
  ...(mode ? { mode } : {}),
})

/** 按曲线与峰值 QPS 生成配置片段 */
export function planLoadShape(shape: LoadShape, peak: number, concurrency: number): ShapePlan {
  const max_concurrency = shapeMaxConcurrency(peak, concurrency)
  switch (shape) {
    case 'step': {
      // 峰值的 1/16 → 1/8 → 1/4 → 1/2 → 1，每档 1 分钟：报告的拐点检测会指出从哪档开始劣化
      const stages = [16, 8, 4, 2, 1].map(div => stage(60, peak / div, 'step'))
      return { durationSeconds: 300, advanced: { stages, max_concurrency } }
    }
    case 'spike': {
      // 平时 1/10，突然拉满 30 秒再回落：看扛不扛得住、回落后能否恢复
      const base = peak / 10
      const stages = [stage(60, base, 'step'), stage(30, peak, 'step'), stage(60, base, 'step')]
      return { durationSeconds: 150, advanced: { stages, max_concurrency } }
    }
    case 'soak':
      // 恒定速率持续 30 分钟：暴露内存泄漏、连接池耗尽、慢慢变慢这类时间相关问题
      return { durationSeconds: 1800, advanced: { target_qps: peak, max_concurrency } }
    case 'breakpoint':
      // 10 分钟从 0 线性爬到峰值；失败率或延迟失控即熔断停下，停下时的速率就是破坏点
      return {
        durationSeconds: 600,
        advanced: { stages: [stage(600, peak)], max_concurrency },
        thresholds: { http_req_failed: ['rate<0.05'], http_req_duration: ['p(95)<3000'] },
        abortOnFail: { enabled: true, delay: '30s', min_requests: 200 },
      }
  }
}
