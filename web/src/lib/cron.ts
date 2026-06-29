/**
 * cron 表达式的解析、文案与预览
 *
 * 语法与后端 internal/core/plan/cron.go 保持一致：标准 5 段（分 时 日 月 周），
 * 支持 * / 数值 / a-b / 步长 / 逗号列表；日与周同时限定时按标准 cron 语义取「或」。
 * 前端预览只用于配置时确认效果，是否无解以保存时 Master 的校验为准
 */
import { translate } from './i18n'

/** 常用 cron 模板：覆盖「每天 / 工作日 / 每小时 / 每周」这几类，少让人手写 */
export const CRON_PRESETS: Array<{ label: string; expr: string }> = [
  { label: 'lib.cron.preset.dailyAt2', expr: '0 2 * * *' },
  { label: 'lib.cron.preset.weekdays930', expr: '30 9 * * 1-5' },
  { label: 'lib.cron.preset.every6Hours', expr: '0 */6 * * *' },
  { label: 'lib.cron.preset.hourly', expr: '0 * * * *' },
  { label: 'lib.cron.preset.monday8', expr: '0 8 * * 1' },
]

export interface ParsedCron {
  minutes: number[]
  hours: number[]
  doms: number[]
  months: number[]
  dows: number[]
  domRestricted: boolean
  dowRestricted: boolean
}

/** 解析单段 cron 字段，语法与后端一致；非法返回 null */
export function parseCronFieldValues(field: string, min: number, max: number): number[] | null {
  if (!field) return null
  const values = new Set<number>()
  for (const rawPart of field.split(',')) {
    const part = rawPart.trim()
    if (!part) return null

    let step = 1
    let base = part
    const slash = part.indexOf('/')
    if (slash >= 0) {
      if (part.indexOf('/', slash + 1) >= 0) return null
      const stepText = part.slice(slash + 1).trim()
      if (!/^\d+$/.test(stepText) || Number(stepText) <= 0) return null
      step = Number(stepText)
      base = part.slice(0, slash).trim()
    }

    let from: number
    let to: number
    if (base === '*') {
      from = min
      to = max
    } else if (base.includes('-')) {
      const bounds = base.split('-')
      if (bounds.length !== 2) return null
      if (!/^\d+$/.test(bounds[0]) || !/^\d+$/.test(bounds[1])) return null
      from = Number(bounds[0])
      to = Number(bounds[1])
    } else {
      if (!/^\d+$/.test(base)) return null
      from = Number(base)
      to = from
    }
    if (from < min || to > max || from > to) return null
    for (let value = from; value <= to; value += step) values.add(value)
  }
  if (values.size === 0) return null
  return [...values].sort((a, b) => a - b)
}

/** 解析 5 段 cron；格式非法返回 null（不判断是否有解） */
export function parseCron(expr: string): ParsedCron | null {
  const fields = expr.trim().split(/\s+/)
  if (fields.length !== 5) return null
  const minutes = parseCronFieldValues(fields[0], 0, 59)
  const hours = parseCronFieldValues(fields[1], 0, 23)
  const doms = parseCronFieldValues(fields[2], 1, 31)
  const months = parseCronFieldValues(fields[3], 1, 12)
  const rawDows = parseCronFieldValues(fields[4], 0, 7)
  if (!minutes || !hours || !doms || !months || !rawDows) return null
  // 周日既能写 0 也能写 7，统一折成 0
  const dows = [...new Set(rawDows.map(value => (value === 7 ? 0 : value)))].sort((a, b) => a - b)
  return {
    minutes,
    hours,
    doms,
    months,
    dows,
    domRestricted: fields[2].trim() !== '*',
    dowRestricted: fields[4].trim() !== '*',
  }
}

/** 前端只做格式预检：真正是否无解（如 2 月 30 日）由 Master 保存时判定 */
export function isValidCron(expr: string): boolean {
  return parseCron(expr) !== null
}

const CRON_WEEK_LABEL = [
  'lib.cron.weekday.sun',
  'lib.cron.weekday.mon',
  'lib.cron.weekday.tue',
  'lib.cron.weekday.wed',
  'lib.cron.weekday.thu',
  'lib.cron.weekday.fri',
  'lib.cron.weekday.sat',
]

function pad(value: string): string {
  return value.padStart(2, '0')
}

/** 把常见表达式翻成人话；翻译不了就原样显示 */
export function describeCron(expr: string): string {
  const fields = expr.trim().split(/\s+/)
  if (fields.length !== 5) return expr
  const [minute, hour, dom, month, dow] = fields
  const time = /^\d+$/.test(minute) && /^\d+$/.test(hour) ? `${pad(hour)}:${pad(minute)}` : ''

  if (minute.startsWith('*/') && hour === '*' && dom === '*' && month === '*' && dow === '*') {
    return translate('lib.cron.everyNMinutes', { n: minute.slice(2) })
  }
  if (minute === '0' && hour.startsWith('*/') && dom === '*' && month === '*' && dow === '*') {
    return translate('lib.cron.everyNHours', { n: hour.slice(2) })
  }
  if (minute === '0' && hour === '*' && dom === '*' && month === '*' && dow === '*') {
    return translate('lib.cron.hourlyOnTheHour')
  }
  if (time && dom === '*' && month === '*' && dow === '*') {
    return translate('lib.cron.dailyAt', { time })
  }
  if (time && dom === '*' && month === '*' && /^\d+$/.test(dow)) {
    return translate('lib.cron.weeklyAt', { day: translate(CRON_WEEK_LABEL[Number(dow) % 7]), time })
  }
  if (time && dom === '*' && month === '*' && dow === '1-5') {
    return translate('lib.cron.weekdaysAt', { time })
  }
  if (time && /^\d+$/.test(dom) && month === '*' && dow === '*') {
    return translate('lib.cron.monthlyOnDay', { day: dom, time })
  }
  return expr
}

/**
 * 计算严格晚于 from 的接下来 count 次触发时间（本地时区）
 *
 * 与后端一致按分钟粒度匹配，最多向后扫 366 天；返回空数组表示格式非法或一年内无解
 */
export function nextCronTimes(expr: string, count = 5, from: Date = new Date()): Date[] {
  const schedule = parseCron(expr)
  if (!schedule || count <= 0) return []

  const results: Date[] = []
  // 严格晚于 from：先截断到分钟，再从下一分钟开始比较
  const threshold = new Date(from.getTime())
  threshold.setSeconds(0, 0)
  threshold.setMinutes(threshold.getMinutes() + 1)
  const startDay = new Date(threshold.getFullYear(), threshold.getMonth(), threshold.getDate())
  const maxDays = 366

  for (let offset = 0; offset <= maxDays && results.length < count; offset += 1) {
    const day = new Date(startDay.getFullYear(), startDay.getMonth(), startDay.getDate() + offset)
    if (!schedule.months.includes(day.getMonth() + 1)) continue

    const domHit = schedule.doms.includes(day.getDate())
    const dowHit = schedule.dows.includes(day.getDay())
    let dayMatches: boolean
    if (schedule.domRestricted && schedule.dowRestricted) dayMatches = domHit || dowHit
    else if (schedule.domRestricted) dayMatches = domHit
    else if (schedule.dowRestricted) dayMatches = dowHit
    else dayMatches = true
    if (!dayMatches) continue

    for (const hour of schedule.hours) {
      for (const minute of schedule.minutes) {
        const candidate = new Date(
          day.getFullYear(),
          day.getMonth(),
          day.getDate(),
          hour,
          minute,
          0,
          0,
        )
        if (candidate.getTime() < threshold.getTime()) continue
        results.push(candidate)
        if (results.length >= count) return results
      }
    }
  }
  return results
}

/** 2026-05-18 02:00 */
export function formatCronDateTime(date: Date): string {
  return `${date.getFullYear()}-${pad(String(date.getMonth() + 1))}-${pad(String(date.getDate()))} ${pad(String(date.getHours()))}:${pad(String(date.getMinutes()))}`
}

/** 今天 / 明天 / 后天 / 周X，让预览列表更容易扫 */
export function relativeCronDay(date: Date, now: Date = new Date()): string {
  const target = new Date(date.getFullYear(), date.getMonth(), date.getDate())
  const base = new Date(now.getFullYear(), now.getMonth(), now.getDate())
  const diff = Math.round((target.getTime() - base.getTime()) / 86400000)
  if (diff === 0) return translate('lib.cron.today')
  if (diff === 1) return translate('lib.cron.tomorrow')
  if (diff === 2) return translate('lib.cron.dayAfterTomorrow')
  return translate(CRON_WEEK_LABEL[date.getDay()])
}
