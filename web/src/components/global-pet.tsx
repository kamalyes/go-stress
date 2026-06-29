/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 02:30:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @FilePath: \go-stress\web\src\components\global-pet.tsx
 * @Description: 全局小宠物：任意页面都在，按页面换人设、台词与特效
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
import { useCallback, useEffect, useMemo, useRef, useState, type CSSProperties } from 'react'
import { useLocation, useNavigate } from 'react-router'
import { useQuery } from '@tanstack/react-query'
import { api, type PetPersona } from '@/lib/api'
import { translate, useI18n } from '@/lib/i18n'
import {
  loadPetConfig,
  mergePetLines,
  NoticeGlow,
  PetDock,
  pickPetLine,
  savePetConfig,
  type PetConfig,
  type PetLines,
  type PetMood,
} from '@/pages/assistant/pet'
import { dueActivity, duePetMoment } from '@/pages/assistant/pet-clock'

/** 页面人设：台词、默认情绪、身边飘的小字 */
interface Persona {
  path: string
  key: string
  /** 人设名，显示在宠物左上角 */
  name: string
  mood: PetMood
  /** 进入页面时说一句 */
  greet: string[]
  /** 闲着时偶尔自言自语 */
  idle: string[]
  /** 特效种类，决定飘字的动效与配色 */
  fx: 'tokens' | 'chart' | 'gear' | 'spark' | 'pen'
  glyphs: string[]
  lines?: PetLines
}

const MOODS: PetMood[] = [
  'boot',
  'idle',
  'sleep',
  'thinking',
  'working',
  'happy',
  'error',
  'rage',
  'work_start',
  'lunch',
  'break',
  'dinner',
  'work_end',
  'overtime',
  'activity',
]

const FX_KINDS: Persona['fx'][] = ['tokens', 'chart', 'gear', 'spark', 'pen']

function normalizeMood(value?: string | null): PetMood {
  const mood = (value ?? '').trim() as PetMood
  return MOODS.includes(mood) ? mood : 'idle'
}

function normalizeFx(value?: string | null): Persona['fx'] {
  const fx = (value ?? '').trim() as Persona['fx']
  return FX_KINDS.includes(fx) ? fx : 'spark'
}

/** 后台人设转成前端可直接渲染的结构 */
function toPersona(item: PetPersona): Persona {
  return {
    path: item.path,
    key: item.key || item.path,
    name: item.name || translate('pet.defaultName'),
    mood: normalizeMood(item.mood),
    greet: (item.greet ?? []).filter(Boolean),
    idle: (item.idle ?? []).filter(Boolean),
    fx: normalizeFx(item.fx),
    glyphs: (item.glyphs ?? []).filter(Boolean),
    lines: (item.lines ?? undefined) as PetLines | undefined,
  }
}

/** 后端不可用时的兜底人设：至少宠物还在，别因为一个接口空白；渲染时取文案，跟随语言切换 */
function fallbackPersonas(): Persona[] {
  return [
    {
      path: '/datasource',
      key: 'datasource',
      name: translate('pet.fallback.datasource.name'),
      mood: 'thinking',
      greet: [translate('pet.fallback.datasource.greet')],
      idle: [translate('pet.fallback.datasource.idle')],
      fx: 'tokens',
      glyphs: ['SELECT', '{}', ';'],
    },
    {
      path: '/',
      key: 'default',
      name: translate('pet.fallback.default.name'),
      mood: 'idle',
      greet: [translate('pet.fallback.default.greet')],
      idle: [translate('pet.fallback.default.idle')],
      fx: 'spark',
      glyphs: ['✦', '·'],
    },
  ]
}

export const PET_EVENT = 'go-stress:pet'

export interface PetCueDetail {
  mood?: PetMood
  line?: string
  effect?: 'sparkle' | 'alert' | 'danger'
}

export function cuePet(detail: PetCueDetail) {
  if (typeof window === 'undefined') return
  window.dispatchEvent(new CustomEvent<PetCueDetail>(PET_EVENT, { detail }))
}

function pick(list: string[]): string {
  return list[Math.floor(Math.random() * list.length)] ?? ''
}

/** 每一帧页面只挑一个装饰层，特效跟着宠物一起被拖走 */
function PageFx({ persona, version }: { persona: Persona; version: number }) {
  return (
    <div className={`pet-fx pet-fx--${persona.fx}`} key={`${persona.key}-${version}`} aria-hidden="true">
      <span className="pet-fx__badge">{persona.name}</span>
      {persona.glyphs.map((glyph, index) => (
        <span key={`${glyph}-${index}`} className="pet-fx__glyph" style={{ '--i': index } as CSSProperties}>
          {glyph}
        </span>
      ))}
    </div>
  )
}

/**
 * 全局宠物
 *
 * 挂在 AppShell 里，所以切页面不会消失；每个路径一套人设与特效
 * AI 助手页有自己的 PetDock（要跟会话状态联动），这里让位不重复渲染
 */
export function GlobalPet() {
  const location = useLocation()
  const { locale } = useI18n()
  const navigate = useNavigate()
  // 人设由后台下发：和助手页共用同一份 status 缓存，不额外打接口
  const statusQuery = useQuery({
    queryKey: ['assistant-status'],
    queryFn: api.assistantStatus,
    staleTime: 60_000,
    retry: false,
  })

  const personas = useMemo(() => {
    const remote = (statusQuery.data?.pet_personas ?? []).map(toPersona).filter(item => item.path)
    // 前缀匹配取最长的那条，"/" 自然就成了兜底
    return (remote.length > 0 ? remote : fallbackPersonas())
      .slice()
      .sort((left, right) => right.path.length - left.path.length)
  }, [statusQuery.data, locale])

  const persona = useMemo(() => {
    if (/^\/assistant/.test(location.pathname)) return null
    return personas.find(item => location.pathname.startsWith(item.path)) ?? null
  }, [location.pathname, personas])

  // 人设台词先覆盖，缺的情绪回落到全局台词库：否则午饭/下班提醒会没话可说
  const petLines = useMemo(
    () => mergePetLines(persona?.lines, (statusQuery.data?.pet_lines ?? null) as PetLines | null),
    [persona, statusQuery.data?.pet_lines],
  )

  const [config, setConfig] = useState<PetConfig>(() => loadPetConfig())
  const [notice, setNotice] = useState('')
  const [cueMood, setCueMood] = useState<{ mood: PetMood; at: number } | null>(null)
  const [effect, setEffect] = useState<{ tone: 'sparkle' | 'alert' | 'danger'; at: number } | null>(null)
  const noticeTimer = useRef<number | null>(null)
  const moodTimer = useRef<number | null>(null)

  const updateConfig = useCallback((next: PetConfig) => {
    setConfig(next)
    savePetConfig(next)
  }, [])

  const say = useCallback((text: string, hold = 7000) => {
    if (!text) return
    setNotice(text)
    if (noticeTimer.current) window.clearTimeout(noticeTimer.current)
    noticeTimer.current = window.setTimeout(() => setNotice(''), hold)
  }, [])

  // 换页面：先自我介绍一下
  useEffect(() => {
    if (!persona) return
    say(pick(persona.greet))
  }, [persona, say])

  // 任意页面发来的宠物信号
  useEffect(() => {
    const onCue = (event: Event) => {
      const detail = (event as CustomEvent<PetCueDetail>).detail
      if (!detail) return
      if (detail.mood) {
        setCueMood({ mood: detail.mood, at: Date.now() })
        if (moodTimer.current) window.clearTimeout(moodTimer.current)
        moodTimer.current = window.setTimeout(() => setCueMood(null), 9000)
      }
      if (detail.effect) setEffect({ tone: detail.effect, at: Date.now() })
      if (detail.line) say(detail.line)
    }
    window.addEventListener(PET_EVENT, onCue)
    return () => window.removeEventListener(PET_EVENT, onCue)
  }, [say])

  // 闲着的时候自言自语，别太频繁
  useEffect(() => {
    if (!persona) return
    const timer = window.setInterval(() => say(pick(persona.idle), 6000), 42000)
    return () => window.clearInterval(timer)
  }, [persona, say])

  // 到点提醒：全站都生效；吃饭与久坐都只弹气泡，不出声
  useEffect(() => {
    if (!persona) return
    const clock = statusQuery.data?.pet_clock
    if (!clock) return
    const showMood = (mood: PetMood) => {
      setCueMood({ mood, at: Date.now() })
      if (moodTimer.current) window.clearTimeout(moodTimer.current)
      moodTimer.current = window.setTimeout(() => setCueMood(null), 10_000)
    }
    const tick = () => {
      const due = duePetMoment(clock)
      if (due) {
        const line = pickPetLine(petLines, due)
        if (line) say(line, 10_000)
        showMood(due)
        return
      }
      if (!dueActivity(clock)) return
      const line = pickPetLine(petLines, 'activity')
      if (line) say(line, 10_000)
      showMood('activity')
    }
    tick()
    const timer = window.setInterval(tick, 30_000)
    return () => window.clearInterval(timer)
  }, [persona, petLines, statusQuery.data?.pet_clock, say])

  useEffect(
    () => () => {
      if (noticeTimer.current) window.clearTimeout(noticeTimer.current)
      if (moodTimer.current) window.clearTimeout(moodTimer.current)
    },
    [],
  )

  if (!persona) return null

  const mood = cueMood ? cueMood.mood : persona.mood

  return (
    <>
      <PetDock
        mood={mood}
        lines={petLines}
        config={config}
        onConfigChange={updateConfig}
        noticeText={notice}
        personaName={persona.name}
        decoration={<PageFx persona={persona} version={location.pathname.length} />}
        onOpenAssistant={() => navigate('/assistant')}
      />
      {effect ? <NoticeGlow key={`${effect.tone}-${effect.at}`} tone={effect.tone} /> : null}
    </>
  )
}
