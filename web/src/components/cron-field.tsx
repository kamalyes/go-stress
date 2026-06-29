/**
 * Cron 表达式输入与快捷配置
 *
 * 输入框旁给「快捷配置」入口：点击后在表单内向下展开配置面板，
 * 按频率与时间组合生成表达式，并实时预览接下来 5 次触发时间；
 * 输入框下方保留常用模板与下次触发提示
 */
import { useEffect, useMemo, useRef, useState } from 'react'
import { IconClock } from '@tabler/icons-react'
import clsx from 'clsx'
import { Select } from '@/components/select'
import { Field } from '@/components/ui'
import { useI18n } from '@/lib/i18n'
import {
  CRON_PRESETS,
  describeCron,
  formatCronDateTime,
  isValidCron,
  nextCronTimes,
  parseCronFieldValues,
  relativeCronDay,
} from '@/lib/cron'

const HOURS = Array.from({ length: 24 }, (_, index) => index)
const MINUTES = Array.from({ length: 60 }, (_, index) => index)
const MONTH_DAYS = Array.from({ length: 31 }, (_, index) => index + 1)
const WEEK_ORDER = [1, 2, 3, 4, 5, 6, 0]
const WEEK_LABEL = [
  'lib.cron.weekday.sun',
  'lib.cron.weekday.mon',
  'lib.cron.weekday.tue',
  'lib.cron.weekday.wed',
  'lib.cron.weekday.thu',
  'lib.cron.weekday.fri',
  'lib.cron.weekday.sat',
]

type BuilderMode = 'interval' | 'hourly' | 'daily' | 'weekly' | 'monthly' | 'custom'

interface CronBuilder {
  mode: BuilderMode
  /** 按间隔模式的单位 */
  unit: 'minutes' | 'hours'
  /** 按间隔模式的步长 */
  step: number
  minute: number
  hour: number
  /** 每周模式选中的星期（0=周日） */
  days: number[]
  /** 每月模式选中的日期 */
  monthDay: number
}

const DEFAULT_BUILDER: CronBuilder = {
  mode: 'daily',
  unit: 'minutes',
  step: 5,
  minute: 0,
  hour: 2,
  days: [1],
  monthDay: 1,
}

const MODES: Array<{ value: BuilderMode; label: string }> = [
  { value: 'interval', label: 'components.cronField.mode.interval' },
  { value: 'hourly', label: 'components.cronField.mode.hourly' },
  { value: 'daily', label: 'components.cronField.mode.daily' },
  { value: 'weekly', label: 'components.cronField.mode.weekly' },
  { value: 'monthly', label: 'components.cronField.mode.monthly' },
  { value: 'custom', label: 'components.cronField.mode.custom' },
]

function two(value: number): string {
  return String(value).padStart(2, '0')
}

function singleValue(field: string, min: number, max: number): number | null {
  if (!/^\d+$/.test(field)) return null
  const value = Number(field)
  return value >= min && value <= max ? value : null
}

/** 把连续星期压缩成 1-5 这样的写法 */
function formatDays(days: number[]): string {
  const values = [...new Set(days)].sort((a, b) => a - b)
  if (values.length === 0) return ''
  const chunks: string[] = []
  let start = values[0]
  let prev = values[0]
  const flush = () => {
    chunks.push(start === prev ? `${start}` : `${start}-${prev}`)
  }
  for (let index = 1; index < values.length; index += 1) {
    const value = values[index]
    if (value === prev + 1) {
      prev = value
    } else {
      flush()
      start = value
      prev = value
    }
  }
  flush()
  return chunks.join(',')
}

function buildCron(builder: CronBuilder): string {
  switch (builder.mode) {
    case 'interval':
      if (builder.unit === 'minutes') {
        return builder.step === 1 ? '* * * * *' : `*/${builder.step} * * * *`
      }
      return `0 */${builder.step} * * *`
    case 'hourly':
      return `${builder.minute} * * * *`
    case 'daily':
      return `${builder.minute} ${builder.hour} * * *`
    case 'weekly': {
      const dow = formatDays(builder.days)
      return dow ? `${builder.minute} ${builder.hour} * * ${dow}` : ''
    }
    case 'monthly':
      return `${builder.minute} ${builder.hour} ${builder.monthDay} * *`
    default:
      return ''
  }
}

/** 尽量把已有表达式还原成可视化配置；还原不了就落到「自定义」 */
function decodeCron(expr: string): CronBuilder | null {
  const fields = expr.trim().split(/\s+/)
  if (fields.length !== 5) return null
  const [minuteField, hourField, domField, monthField, dowField] = fields
  if (monthField !== '*') return null

  if (minuteField === '*' && hourField === '*' && domField === '*' && dowField === '*') {
    return { ...DEFAULT_BUILDER, mode: 'interval', unit: 'minutes', step: 1 }
  }
  const minuteStep = /^\*\/(\d+)$/.exec(minuteField)
  if (minuteStep && hourField === '*' && domField === '*' && dowField === '*') {
    const step = singleValue(minuteStep[1], 1, 59)
    return step === null ? null : { ...DEFAULT_BUILDER, mode: 'interval', unit: 'minutes', step }
  }
  const hourStep = /^\*\/(\d+)$/.exec(hourField)
  if (minuteField === '0' && hourStep && domField === '*' && dowField === '*') {
    const step = singleValue(hourStep[1], 1, 23)
    return step === null ? null : { ...DEFAULT_BUILDER, mode: 'interval', unit: 'hours', step }
  }

  const minute = singleValue(minuteField, 0, 59)
  const hour = singleValue(hourField, 0, 23)
  if (minute !== null && hourField === '*' && domField === '*' && dowField === '*') {
    return { ...DEFAULT_BUILDER, mode: 'hourly', minute }
  }
  if (minute !== null && hour !== null) {
    if (domField === '*' && dowField === '*') {
      return { ...DEFAULT_BUILDER, mode: 'daily', minute, hour }
    }
    if (domField === '*' && dowField !== '*') {
      const values = parseCronFieldValues(dowField, 0, 7)
      if (!values) return null
      const days = [...new Set(values.map(value => (value === 7 ? 0 : value)))].sort(
        (a, b) => a - b,
      )
      return { ...DEFAULT_BUILDER, mode: 'weekly', minute, hour, days }
    }
    if (dowField === '*' && /^\d+$/.test(domField)) {
      const monthDay = singleValue(domField, 1, 31)
      if (monthDay !== null) {
        return { ...DEFAULT_BUILDER, mode: 'monthly', minute, hour, monthDay }
      }
    }
  }
  return null
}

/** 向下展开的快捷配置面板：表达式变化实时同步给外层表单 */
function CronQuickConfig({
  value,
  onChange,
}: {
  value: string
  onChange: (value: string) => void
}) {
  const { t } = useI18n()
  const [builder, setBuilder] = useState<CronBuilder>(
    () => decodeCron(value) ?? { ...DEFAULT_BUILDER, mode: 'custom' },
  )
  // 记录由面板自己写入的表达式，用于区分外部（模板/手输）变更
  const selfValueRef = useRef(value)

  const syncBuilder = (nextValue: string) => {
    const decoded = decodeCron(nextValue)
    if (decoded) setBuilder(decoded)
    else setBuilder(previous => ({ ...previous, mode: 'custom' }))
  }

  useEffect(() => {
    if (value === selfValueRef.current) return
    selfValueRef.current = value
    syncBuilder(value)
  }, [value])

  const valid = isValidCron(value)
  const occurrences = useMemo(
    () => (valid ? nextCronTimes(value, 5) : []),
    [value, valid],
  )
  const summary = valid ? describeCron(value.trim()) : ''
  const summaryText =
    summary && summary !== value.trim() ? summary : t('components.cronField.customRule')
  const timeZone = useMemo(() => {
    try {
      return Intl.DateTimeFormat().resolvedOptions().timeZone || t('components.cronField.localTimezone')
    } catch {
      return t('components.cronField.localTimezone')
    }
  }, [t])

  const emit = (nextExpr: string) => {
    selfValueRef.current = nextExpr
    onChange(nextExpr)
  }

  const updateBuilder = (patch: Partial<CronBuilder>) => {
    const next = { ...builder, ...patch }
    setBuilder(next)
    emit(buildCron(next))
  }

  const switchMode = (mode: BuilderMode) => {
    if (mode === builder.mode) return
    const next = { ...builder, mode }
    setBuilder(next)
    if (mode === 'custom') {
      selfValueRef.current = value
    } else {
      emit(buildCron(next))
    }
  }

  const toggleDay = (day: number) => {
    const days = builder.days.includes(day)
      ? builder.days.filter(item => item !== day)
      : [...builder.days, day].sort((a, b) => a - b)
    updateBuilder({ days })
  }

  const updateStep = (raw: string) => {
    const max = builder.unit === 'hours' ? 23 : 59
    const parsed = Number(raw)
    const next = Number.isFinite(parsed) ? Math.min(max, Math.max(1, Math.trunc(parsed))) : 1
    updateBuilder({ step: next })
  }

  const timeSelects = (gridClass = 'grid grid-cols-2 gap-2') => (
    <div className={gridClass}>
      <Field label={t('components.cronField.hour')}>
        <Select
          className="select"
          value={String(builder.hour)}
          onChange={event => updateBuilder({ hour: Number(event.target.value) })}
        >
          {HOURS.map(hour => (
            <option key={hour} value={hour}>
              {two(hour)}
            </option>
          ))}
        </Select>
      </Field>
      <Field label={t('components.cronField.minute')}>
        <Select
          className="select"
          value={String(builder.minute)}
          onChange={event => updateBuilder({ minute: Number(event.target.value) })}
        >
          {MINUTES.map(minute => (
            <option key={minute} value={minute}>
              {two(minute)}
            </option>
          ))}
        </Select>
      </Field>
    </div>
  )

  const modeFields = (() => {
    switch (builder.mode) {
      case 'interval':
        return (
          <div className="flex flex-col gap-2">
            <div className="grid grid-cols-2 gap-2">
              <Field label={t('components.cronField.every')}>
                <input
                  type="number"
                  min={1}
                  max={builder.unit === 'hours' ? 23 : 59}
                  className="input"
                  value={builder.step}
                  onChange={event => updateStep(event.target.value)}
                />
              </Field>
              <Field label={t('components.cronField.unit')}>
                <Select
                  className="select"
                  value={builder.unit}
                  onChange={event =>
                    updateBuilder({ unit: event.target.value as CronBuilder['unit'] })
                  }
                >
                  <option value="minutes">{t('components.cronField.unitMinutes')}</option>
                  <option value="hours">{t('components.cronField.unitHours')}</option>
                </Select>
              </Field>
            </div>
            <span className="hint">
              {builder.unit === 'hours'
                ? t('components.cronField.intervalHoursHint')
                : t('components.cronField.intervalMinutesHint')}
            </span>
          </div>
        )
      case 'hourly':
        return (
          <div className="flex flex-col gap-2">
            <Field label={t('components.cronField.minuteOfHour')}>
              <Select
                className="select"
                value={String(builder.minute)}
                onChange={event => updateBuilder({ minute: Number(event.target.value) })}
              >
                {MINUTES.map(minute => (
                  <option key={minute} value={minute}>
                    :{two(minute)}
                  </option>
                ))}
              </Select>
            </Field>
            <span className="hint">
              {t('components.cronField.hourlyHint', { minute: two(builder.minute) })}
            </span>
          </div>
        )
      case 'daily':
        return timeSelects()
      case 'weekly':
        return (
          <div className="flex flex-col gap-3">
            <Field
              label={t('components.cronField.weekday')}
              hint={builder.days.length === 0 ? t('components.cronField.weekdayRequired') : undefined}
            >
              <div className="flex flex-wrap gap-1.5">
                {WEEK_ORDER.map(day => {
                  const active = builder.days.includes(day)
                  return (
                    <button
                      key={day}
                      type="button"
                      className={clsx(
                        'rounded-md border px-2 py-1 text-xs transition',
                        active
                          ? 'border-primary bg-primary-soft font-medium text-primary'
                          : 'border-border text-muted-fg hover:bg-muted',
                      )}
                      onClick={() => toggleDay(day)}
                    >
                      {t(WEEK_LABEL[day])}
                    </button>
                  )
                })}
              </div>
            </Field>
            <div className="flex flex-wrap gap-1.5">
              <button
                type="button"
                className="btn btn-xs"
                onClick={() => updateBuilder({ days: [1, 2, 3, 4, 5] })}
              >
                {t('components.cronField.workdays')}
              </button>
              <button
                type="button"
                className="btn btn-xs"
                onClick={() => updateBuilder({ days: [0, 6] })}
              >
                {t('components.cronField.weekend')}
              </button>
              <button
                type="button"
                className="btn btn-xs"
                onClick={() => updateBuilder({ days: [0, 1, 2, 3, 4, 5, 6] })}
              >
                {t('components.cronField.mode.daily')}
              </button>
            </div>
            {timeSelects()}
          </div>
        )
      case 'monthly':
        return (
          <div className="flex flex-col gap-2">
            <div className="grid grid-cols-3 gap-2">
              <Field label={t('components.cronField.dayOfMonth')}>
                <Select
                  className="select"
                  value={String(builder.monthDay)}
                  onChange={event => updateBuilder({ monthDay: Number(event.target.value) })}
                >
                  {MONTH_DAYS.map(day => (
                    <option key={day} value={day}>
                      {t('components.cronField.dayOfMonthOption', { day })}
                    </option>
                  ))}
                </Select>
              </Field>
              <Field label={t('components.cronField.hour')}>
                <Select
                  className="select"
                  value={String(builder.hour)}
                  onChange={event => updateBuilder({ hour: Number(event.target.value) })}
                >
                  {HOURS.map(hour => (
                    <option key={hour} value={hour}>
                      {two(hour)}
                    </option>
                  ))}
                </Select>
              </Field>
              <Field label={t('components.cronField.minute')}>
                <Select
                  className="select"
                  value={String(builder.minute)}
                  onChange={event => updateBuilder({ minute: Number(event.target.value) })}
                >
                  {MINUTES.map(minute => (
                    <option key={minute} value={minute}>
                      {two(minute)}
                    </option>
                  ))}
                </Select>
              </Field>
            </div>
            <span className="hint">{t('components.cronField.monthlyHint')}</span>
          </div>
        )
      default:
        return (
          <Field
            label={t('components.cronField.cronExpr')}
            required
            hint={t('components.cronField.cronHint')}
          >
            <input
              className="input mono"
              value={value}
              placeholder="0 2 * * *"
              spellCheck={false}
              onChange={event => emit(event.target.value)}
            />
          </Field>
        )
    }
  })()

  return (
    <div className="mt-2 flex flex-col gap-3 rounded-[10px] border border-border bg-muted/30 p-3">
      <div className="flex flex-col gap-2">
        <span className="text-[11px] font-semibold uppercase tracking-wide text-subtle">
          {t('components.cronField.frequency')}
        </span>
        <div className="grid grid-cols-3 gap-1 rounded-[10px] border border-border p-1 sm:grid-cols-6">
          {MODES.map(mode => (
            <button
              key={mode.value}
              type="button"
              className={clsx(
                'rounded-md px-2 py-1.5 text-xs transition',
                builder.mode === mode.value
                  ? 'bg-primary font-medium text-primary-fg shadow-sm'
                  : 'text-muted-fg hover:bg-muted',
              )}
              onClick={() => switchMode(mode.value)}
            >
              {t(mode.label)}
            </button>
          ))}
        </div>
        {modeFields}
      </div>

      {builder.mode === 'custom' ? null : (
        <div className="flex items-center justify-between gap-3 rounded-[8px] border border-border bg-card px-3 py-2">
          <span className="text-xs text-muted-fg">{t('components.cronField.generatedExpr')}</span>
          <code className="font-mono text-xs">{value || '—'}</code>
        </div>
      )}

      <div className="flex flex-col gap-2 rounded-[10px] border border-border bg-card p-3">
        <div className="flex items-center justify-between gap-2">
          <span className="text-xs font-semibold">{t('components.cronField.nextPreview')}</span>
          <span className="text-[11px] text-subtle">
            {t('components.cronField.timezone', { timeZone })}
          </span>
        </div>
        {!value.trim() ? (
          <span className="text-xs text-[color:var(--danger)]">{t('components.cronField.emptyConfig')}</span>
        ) : !valid ? (
          <span className="text-xs text-[color:var(--danger)]">{t('components.cronField.invalidFormat')}</span>
        ) : occurrences.length === 0 ? (
          <span className="text-xs text-[color:var(--danger)]">{t('components.cronField.noOccurrences')}</span>
        ) : (
          <>
            <p className="text-xs text-muted-fg">{summaryText}</p>
            <ol className="flex flex-col gap-1.5">
              {occurrences.map((date, index) => (
                <li
                  key={date.getTime()}
                  className="flex items-center gap-2.5 rounded-[8px] border border-border/70 bg-muted/40 px-2.5 py-1.5"
                >
                  <span className="grid h-5 w-5 shrink-0 place-items-center rounded-full bg-primary-soft text-[11px] font-medium text-primary">
                    {index + 1}
                  </span>
                  <span className="font-mono text-xs">{formatCronDateTime(date)}</span>
                  <span className="ml-auto text-[11px] text-subtle">{relativeCronDay(date)}</span>
                </li>
              ))}
            </ol>
            <span className="text-[11px] text-subtle">{t('components.cronField.previewHint')}</span>
          </>
        )}
      </div>
    </div>
  )
}

/** 计划/任务表单里的 Cron 输入：快捷配置向下展开 + 常用模板 + 下次触发提示 */
export function CronField({
  value,
  onChange,
  label,
}: {
  value: string
  onChange: (value: string) => void
  label?: string
}) {
  const { t } = useI18n()
  const [open, setOpen] = useState(false)
  const valid = isValidCron(value)
  const next = useMemo(() => (valid ? nextCronTimes(value, 1)[0] : undefined), [value, valid])
  const summary = valid ? describeCron(value.trim()) : ''
  const summaryText =
    summary && summary !== value.trim() ? summary : t('components.cronField.customRuleShort')
  const hint = valid
    ? next
      ? t('components.cronField.nextTriggerHint', {
          summary: summaryText,
          time: formatCronDateTime(next),
          relative: relativeCronDay(next),
        })
      : t('components.cronField.noOccurrencesShort', { summary: summaryText })
    : t('components.cronField.requiredFormat')

  return (
    <Field label={label ?? t('components.cronField.cronExpr')} required hint={hint}>
      <div className="flex items-center gap-2">
        <input
          className="input mono min-w-0 flex-1"
          value={value}
          placeholder="0 2 * * *"
          spellCheck={false}
          onChange={event => onChange(event.target.value)}
        />
        <button
          type="button"
          className={clsx('btn btn-sm shrink-0', open && 'btn-primary')}
          aria-expanded={open}
          title={t('components.cronField.quickConfigTitle')}
          onClick={() => setOpen(previous => !previous)}
        >
          <IconClock size={14} stroke={1.8} />{' '}
          {open ? t('components.cronField.collapseConfig') : t('components.cronField.quickConfig')}
        </button>
      </div>
      <div className="flex flex-wrap items-center gap-1 pt-1">
        {CRON_PRESETS.map(preset => (
          <button
            key={preset.expr}
            type="button"
            className={clsx('btn btn-xs', value.trim() === preset.expr && 'btn-primary')}
            onClick={() => onChange(preset.expr)}
          >
            {t(preset.label)}
          </button>
        ))}
      </div>
      {open ? <CronQuickConfig value={value} onChange={onChange} /> : null}
    </Field>
  )
}
