/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 10:20:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 10:20:00
 * @FilePath: \go-stress\web\src\pages\assistant\pet-clock.ts
 * @Description: 宠物作息提醒：按服务端下发的上班/饭点/下班/加班时间，一天各提醒一次
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
import type { PetReminder } from '@/lib/api'
import type { PetClock, PetMood } from './pet'

// clockRules 时间点与情绪的对应关系
//
// windowMinutes 是补提醒窗口：错过时间点太久就不打扰了，
// 比如 12:00 午饭，12:30 之后刷新页面不会再喊一次
const clockRules: { field: keyof PetClock; mood: PetMood; windowMinutes: number }[] = [
  { field: 'work_start', mood: 'work_start', windowMinutes: 15 },
  { field: 'lunch', mood: 'lunch', windowMinutes: 30 },
  { field: 'break', mood: 'break', windowMinutes: 15 },
  { field: 'work_end', mood: 'work_end', windowMinutes: 20 },
  { field: 'dinner', mood: 'dinner', windowMinutes: 25 },
  { field: 'overtime', mood: 'overtime', windowMinutes: 30 },
]

const FIRED_KEY = 'go-stress-pet-fired'

// duePetMoment 判断此刻该不该提醒；命中就记为今天已提醒，避免重复
export function duePetMoment(clock: PetClock | null | undefined, now = new Date()): PetMood | null {
  if (!clock) return null
  const day = `${now.getFullYear()}-${now.getMonth() + 1}-${now.getDate()}`
  const fired = loadFired(day)
  const current = now.getHours() * 60 + now.getMinutes()

  for (const rule of clockRules) {
    const target = parseClock(clock[rule.field])
    if (target == null) continue
    const delta = current - target
    if (delta < 0 || delta > rule.windowMinutes) continue
    if (fired.includes(rule.mood)) continue
    saveFired(day, [...fired, rule.mood])
    return rule.mood
  }
  return null
}

// ACTIVITY_INTERVAL_MINUTES 久坐提醒间隔：坐满 45 分钟喊一次
export const ACTIVITY_INTERVAL_MINUTES = 45

const ACTIVITY_KEY = 'go-stress-pet-activity-at'

// dueActivity 上班时段每 45 分钟提醒一次起身活动
//
// 只记上次提醒的时间戳，不按「今天已提醒过哪些」存：久坐提醒是周期性的，
// 一天要响很多次；首次进入页面只记基准，45 分钟后才开始第一轮，别一打开就催
export function dueActivity(clock: PetClock | null | undefined, now = new Date()): boolean {
	if (!withinWorkHours(clock, now)) return false
	const last = loadActivityAt()
	if (last == null) {
		saveActivityAt(now.getTime())
		return false
	}
	if (now.getTime() - last < ACTIVITY_INTERVAL_MINUTES * 60_000) return false
	saveActivityAt(now.getTime())
	return true
}

// withinWorkHours 是否处于上班时段；下班时间早于上班时间时按跨夜班次算
function withinWorkHours(clock: PetClock | null | undefined, now: Date): boolean {
	const start = parseClock(clock?.work_start) ?? 9 * 60
	const end = parseClock(clock?.work_end) ?? 18 * 60
	if (start === end) return false
	const current = now.getHours() * 60 + now.getMinutes()
	if (start < end) return current >= start && current < end
	return current >= start || current < end
}

// loadActivityAt 上次活动提醒的时间戳；没有记录或存储不可用时返回 null
function loadActivityAt(): number | null {
	try {
		const raw = window.localStorage.getItem(ACTIVITY_KEY)
		if (!raw) return null
		const at = Number(raw)
		return Number.isFinite(at) && at > 0 ? at : null
	} catch {
		return null
	}
}

// saveActivityAt 记住本次提醒时间；存不下就当没提醒过，最多重复一次
function saveActivityAt(at: number) {
	try {
		window.localStorage.setItem(ACTIVITY_KEY, String(at))
	} catch {
		// 隐私模式下写不了存储，提醒照常弹
	}
}

// dueCustomReminder 用户自己记的提醒：默认 10 分钟补提醒窗口，一次性/每天两种
export function dueCustomReminder(reminders: PetReminder[] | null | undefined, now = new Date()): PetReminder | null {
	if (!reminders || reminders.length === 0) return null
	const day = `${now.getFullYear()}-${now.getMonth() + 1}-${now.getDate()}`
	const fired = loadFired(day)
	const current = now.getHours() * 60 + now.getMinutes()

	for (const reminder of reminders) {
		const target = parseClock(reminder.time)
		if (target == null) continue
		if (reminder.once && reminder.date && reminder.date !== formatDay(now)) continue
		const delta = current - target
		if (delta < 0 || delta > 10) continue
		const key = `custom:${reminder.id}`
		if (fired.includes(key)) continue
		saveFired(day, [...fired, key])
		return reminder
	}
	return null
}

// formatDay 统一成 YYYY-MM-DD，和服务端 reminder.date 对齐
function formatDay(date: Date): string {
	const month = `${date.getMonth() + 1}`.padStart(2, '0')
	const day = `${date.getDate()}`.padStart(2, '0')
	return `${date.getFullYear()}-${month}-${day}`
}

// parseClock 解析 HH:MM；格式不对返回 null，不抛错
function parseClock(value?: string): number | null {
  if (!value) return null
  const match = /^(\d{1,2}):(\d{2})$/.exec(value.trim())
  if (!match) return null
  const hour = Number(match[1])
  const minute = Number(match[2])
  if (hour > 23 || minute > 59) return null
  return hour * 60 + minute
}

// loadFired 读取当天已提醒过的情绪
function loadFired(day: string): string[] {
  try {
    const raw = window.localStorage.getItem(`${FIRED_KEY}-${day}`)
    if (!raw) return []
    return JSON.parse(raw) as string[]
  } catch {
    return []
  }
}

// saveFired 记住当天已提醒过的情绪
function saveFired(day: string, moods: string[]) {
  try {
    window.localStorage.setItem(`${FIRED_KEY}-${day}`, JSON.stringify(moods))
  } catch {
    // 隐私模式下存不了就算了，最多重复提醒一次
  }
}
