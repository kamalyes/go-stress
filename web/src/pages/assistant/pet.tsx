/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 00:20:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 05:10:00
 * @FilePath: \go-stress\web\src\pages\assistant\pet.tsx
 * @Description: 助手小宠物：复古 CRT 显示器 + 绿色笔记本，按会话状态切换表情、动作与台词
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
import { useEffect, useLayoutEffect, useId, useMemo, useRef, useState, type CSSProperties, type ReactNode } from 'react'
import { createPortal } from 'react-dom'
import { translate, useI18n } from '@/lib/i18n'

// PetMood 小宠物的状态：与助手会话状态一一对应
export type PetMood =
  | 'boot'
  | 'idle'
  | 'sleep'
  | 'thinking'
  | 'working'
  | 'happy'
  | 'error'
  | 'rage'
  | 'work_start'
  | 'lunch'
  | 'break'
  | 'dinner'
  | 'work_end'
  | 'overtime'
  // 久坐提醒：上班时段每 45 分钟喊一次，起来活动
  | 'activity'
  // 表演：点设置里的按钮触发，纯前端动画
  | 'dance'
  | 'sing'

interface PetProps {
  mood: PetMood
  // size 宽度（px），高度按比例自适应
  size?: number
  // label 展示在宠物下方的状态文案；为空时不占位
  label?: string
  // skin 皮肤：只换配色与光效，造型和动画保持一致
  skin?: PetSkin
}

/** 宠物皮肤：classic 跟随主题，其余几套是固定配色 */
export type PetSkin = 'classic' | 'midnight' | 'sakura' | 'matrix' | 'amber'

/** PET_SKINS 皮肤清单：菜单里按这个顺序展示色块 */
export const PET_SKINS: Array<{ key: PetSkin; labelKey: string; swatch: string }> = [
  { key: 'classic', labelKey: 'pet.skin.classic', swatch: 'linear-gradient(135deg,#f8fafc,#cbd5e1)' },
  { key: 'midnight', labelKey: 'pet.skin.midnight', swatch: 'linear-gradient(135deg,#1f2937,#818cf8)' },
  { key: 'sakura', labelKey: 'pet.skin.sakura', swatch: 'linear-gradient(135deg,#ffe4e6,#fb7185)' },
  { key: 'matrix', labelKey: 'pet.skin.matrix', swatch: 'linear-gradient(135deg,#0b1a10,#22c55e)' },
  { key: 'amber', labelKey: 'pet.skin.amber', swatch: 'linear-gradient(135deg,#2a2118,#f59e0b)' },
]

// PetLines 小宠物台词：由服务端 /assistant/status 下发，Web 与 CLI 共用
export interface PetLines {
  error?: string[] | null
  happy?: string[] | null
  thinking?: string[] | null
  working?: string[] | null
  sleep?: string[] | null
  /** 硬活提示语：前端同时会放全屏爆炸 */
  rage?: string[] | null
  /** 作息提醒：上班、午饭、摸鱼、晚饭、下班、加班 */
  work_start?: string[] | null
  lunch?: string[] | null
  break?: string[] | null
  dinner?: string[] | null
  work_end?: string[] | null
  overtime?: string[] | null
  /** 久坐提醒：上班时段每 45 分钟一句，都是起身活动的动作 */
  activity?: string[] | null
}

// Pet 助手吉祥物：纯 SVG + CSS 动画，不依赖图片资源
//
// 造型参考复古 CRT 显示器机器人：奶白外壳、黑色亮屏、菱形眼睛，
// 身前抱着一台贴满贴纸的绿色笔记本，整体用块面与渐变做出体积感
export function Pet({ mood, size = 120, label, skin = 'classic' }: PetProps) {
  const { t } = useI18n()
  const rawId = useId()
  const id = rawId.replace(/[^a-zA-Z0-9_-]/g, '')
  const screenId = `pet-screen-${id}`
  const beamId = `pet-beam-${id}`

  const thinking = mood === 'thinking'
  const working = mood === 'working'
  const happy = mood === 'happy'
  const error = mood === 'error'
  const rage = mood === 'rage'
  // 加班时也红眼，但不放全屏爆炸
  const overtime = mood === 'overtime'
  const angry = rage || overtime
  const feast = mood === 'lunch' || mood === 'dinner'
  const relaxed = mood === 'work_end' || mood === 'break'
  const tired = mood === 'work_start'
  const sleep = mood === 'sleep' || mood === 'boot'

  return (
    <figure
      className={`pet pet--${mood} pet--skin-${skin}`}
      style={{ width: size }}
      role="img"
      aria-label={t('pet.aria', { name: label ?? mood })}
    >
      <svg viewBox="0 0 140 152" width="100%" height="auto" aria-hidden="true">
        <defs>
          <linearGradient id={screenId} x1="0.1" y1="0" x2="0.9" y2="1">
            <stop offset="0%" stopColor="#05080d" />
            <stop offset="55%" stopColor="#101827" />
            <stop offset="100%" stopColor="#1c2b3f" />
          </linearGradient>
          <linearGradient id={beamId} x1="0" y1="0" x2="0" y2="1">
            <stop offset="0%" stopColor="#7dd3fc" stopOpacity="0.35" />
            <stop offset="100%" stopColor="#7dd3fc" stopOpacity="0" />
          </linearGradient>
        </defs>

        {/* 地面投影：让悬浮的宠物有落点 */}
        <ellipse cx="70" cy="147" rx="40" ry="5" fill="rgba(15, 23, 42, 0.16)" />

        {/* HUD 光环：待机慢转，思考/执行加速，出错变红 */}
        <g className="pet__ring">
          <circle cx="70" cy="62" r="56" fill="none" stroke="currentColor" strokeWidth="1.2" strokeDasharray="4 10" opacity="0.5" />
          <circle cx="70" cy="64" r="63" fill="none" stroke="currentColor" strokeWidth="1" strokeDasharray="2 16" opacity="0.28" />
        </g>

        {/* 漂浮数据微粒：暴怒时变成火星 */}
        {mood === 'idle' || working || rage ? (
          <g className={`pet__particles${rage ? ' pet__particles--rage' : ''}`}>
            <circle cx="30" cy="122" r="2" />
            <circle cx="110" cy="114" r="1.6" />
            <circle cx="22" cy="92" r="1.4" />
            <circle cx="118" cy="82" r="1.8" />
            <circle cx="62" cy="132" r="1.5" />
          </g>
        ) : null}

        <g className="pet__float">
          {/* 脚：方块底座 */}
          <rect className="pet__body" x="42" y="131" width="24" height="13" rx="3.5" />
          <rect className="pet__body" x="74" y="131" width="24" height="13" rx="3.5" />

          {/* 躯干与肩甲 */}
          <rect className="pet__body" x="57" y="98" width="26" height="36" rx="5" />
          <rect className="pet__body" x="51" y="106" width="38" height="14" rx="4" />

          {/* 手臂：从两侧扶住笔记本 */}
          <rect className="pet__body" x="31" y="101" width="19" height="11" rx="3" />
          <rect className="pet__body" x="90" y="101" width="19" height="11" rx="3" />

          {/* 笔记本：主题色外壳 + 贴纸，工作时跟着点头 */}
          <g className="pet__laptop">
            <rect className="pet__base" x="34" y="124" width="72" height="8" rx="3" />
            <g transform="rotate(-8 70 118)">
              <rect className="pet__lid" x="40" y="104" width="60" height="27" rx="4" />
              <rect x="43" y="107" width="54" height="4" rx="2" fill="#ffffff" opacity="0.18" />
              {/* 贴纸：橙色小脸、白色云朵、黑色闪电 */}
              <circle cx="55" cy="118" r="6" fill="#f97316" />
              <circle cx="53.4" cy="117" r="1.1" fill="#fff7ed" />
              <circle cx="56.8" cy="117" r="1.1" fill="#fff7ed" />
              <path d="M52.6 120 q2.4 2 4.8 0" stroke="#fff7ed" strokeWidth="1" fill="none" strokeLinecap="round" />
              <ellipse cx="72" cy="116" rx="7" ry="4.4" fill="#f8fafc" />
              <circle cx="69.4" cy="115.4" r="2.4" fill="#e2e8f0" />
              <path d="M86 112 l-4 7 h3 l-2 6 6 -8 h-3 z" fill="#0f172a" />
            </g>
          </g>

          {/* 显示器：背板 + 主题色外壳 */}
          <rect className="pet__back" x="16" y="27" width="106" height="70" rx="12" />
          <rect className="pet__shell" x="21" y="20" width="100" height="72" rx="12" />
          <rect x="26" y="25" width="90" height="4" rx="2" fill="#ffffff" opacity="0.5" />

          {/* 屏幕：黑色亮面 + 顶部反光 + 扫描线 */}
          <rect className="pet__screen" x="33" y="31" width="76" height="51" rx="7" fill={`url(#${screenId})`} stroke="#0f172a" strokeWidth="2" />
          <path d="M36 34 h30 l-30 24 z" fill="#ffffff" opacity="0.07" />
          <rect className="pet__beam" x="33" y="31" width="76" height="51" rx="7" fill={`url(#${beamId})`} />
          <rect className="pet__scanline" x="35" y="33" width="72" height="3" rx="1.5" />

          {/* 屏幕上滚动的代码行：执行工具时出现，像真的在跑东西 */}
          {working ? (
            <g className="pet__code">
              <rect x="40" y="38" width="24" height="2.6" rx="1.3" />
              <rect x="40" y="45" width="38" height="2.6" rx="1.3" />
              <rect x="40" y="52" width="16" height="2.6" rx="1.3" />
              <rect x="40" y="59" width="30" height="2.6" rx="1.3" />
            </g>
          ) : null}

          {/* 故障条纹：出错时屏幕横向撕裂 */}
          {error ? (
            <g className="pet__glitch">
              <rect x="33" y="43" width="76" height="4" fill="#f87171" opacity="0.5" />
              <rect x="33" y="62" width="76" height="3" fill="#22d3ee" opacity="0.45" />
            </g>
          ) : null}

          {/* 电源灯：状态出错时变红 */}
          <circle className="pet__antenna" cx="113" cy="86" r="2.6" />

          {/* 眼睛 */}
          {angry ? (
            <g className="pet__eyes pet__eyes--rage">
              <g stroke="#fca5a5" strokeWidth="2.8" strokeLinecap="round" opacity="0.95">
                <line x1="44" y1="45" x2="62" y2="50" />
                <line x1="96" y1="45" x2="78" y2="50" />
              </g>
              <rect x="48" y="52" width="13" height="13" rx="2" transform="rotate(45 54.5 58.5)" fill="#fb7185" />
              <rect x="79" y="52" width="13" height="13" rx="2" transform="rotate(45 85.5 58.5)" fill="#fb7185" />
            </g>
          ) : sleep || tired ? (
            <g className="pet__eyes pet__eyes--sleep" stroke="#cfe4f5" strokeWidth="3.4" strokeLinecap="round">
              <line x1="47" y1="58" x2="62" y2="58" />
              <line x1="76" y1="58" x2="91" y2="58" />
            </g>
          ) : error ? (
            <g className="pet__eyes pet__eyes--error" stroke="#fca5a5" strokeWidth="3.6" strokeLinecap="round">
              <line x1="47" y1="51" x2="61" y2="65" />
              <line x1="61" y1="51" x2="47" y2="65" />
              <line x1="76" y1="51" x2="90" y2="65" />
              <line x1="90" y1="51" x2="76" y2="65" />
            </g>
          ) : happy || feast || relaxed ? (
            <g className="pet__eyes pet__eyes--happy" stroke="#f1f5f9" strokeWidth="3.8" strokeLinecap="round" fill="none">
              <path d="M46 63 q8 -13 17 0" />
              <path d="M75 63 q8 -13 17 0" />
            </g>
          ) : (
            <g className="pet__eyes">
              <g className="pet__eye">
                <rect x="47" y="50" width="15" height="15" rx="2.5" transform="rotate(45 54.5 57.5)" />
              </g>
              <g className="pet__eye">
                <rect x="76" y="50" width="15" height="15" rx="2.5" transform="rotate(45 83.5 57.5)" />
              </g>
            </g>
          )}

          {/* 嘴：炫饭张大嘴、暴怒龇牙、下班放松，其余保持一点点表情 */}
          {angry ? (
            <path d="M58 72 l3.4 4 3.4 -4 3.4 4 3.4 -4 3.4 4" stroke="#fda4af" strokeWidth="2.4" fill="none" strokeLinecap="round" />
          ) : feast ? (
            <g>
              <ellipse cx="70" cy="75" rx="5" ry="6" fill="#fb7185" opacity="0.9" />
              <ellipse cx="70" cy="78" rx="3" ry="2.4" fill="#fecdd3" opacity="0.85" />
            </g>
          ) : tired ? (
            <ellipse cx="70" cy="75" rx="3.6" ry="4.4" fill="#0f172a" stroke="#38bdf8" strokeWidth="2" />
          ) : happy || relaxed ? (
            <path d="M63 73 q7 7 14 0" stroke="#7dd3fc" strokeWidth="2.6" fill="none" strokeLinecap="round" />
          ) : (
            <line x1="64" y1="74" x2="76" y2="74" stroke="#38bdf8" strokeWidth="2.4" strokeLinecap="round" opacity="0.7" />
          )}
        </g>

        {/* 出错冲击波：摔键盘落地时向外扩 */}
        {error ? <circle className="pet__shockwave" cx="70" cy="124" r="16" fill="none" stroke="#f87171" strokeWidth="2.5" /> : null}

        {/* 完成光环：从头顶荡开 */} 
        {happy ? <circle className="pet__halo" cx="70" cy="58" r="45" fill="none" stroke="#fbbf24" strokeWidth="2.5" /> : null}

        {/* 思考气泡 */}
        {thinking ? (
          <g className="pet__bubble" fill="#bae6fd">
            <circle className="pet__bubble-dot" cx="112" cy="22" r="3" />
            <circle className="pet__bubble-dot" cx="120" cy="14" r="3.8" />
            <circle className="pet__bubble-dot" cx="128" cy="6" r="4.6" />
          </g>
        ) : null}

        {/* 开心星星 */}
        {happy ? (
          <g className="pet__sparkles" fill="#fde68a">
            <path className="pet__sparkle" d="M16 8 l1.6 4.4 4.4 1.6 -4.4 1.6 -1.6 4.4 -1.6 -4.4 -4.4 -1.6 4.4 -1.6 z" />
            <path className="pet__sparkle" d="M120 40 l1.3 3.6 3.6 1.3 -3.6 1.3 -1.3 3.6 -1.3 -3.6 -3.6 -1.3 3.6 -1.3 z" />
            <path className="pet__sparkle" d="M24 108 l1.3 3.6 3.6 1.3 -3.6 1.3 -1.3 3.6 -1.3 -3.6 -3.6 -1.3 3.6 -1.3 z" />
          </g>
        ) : null}

        {/* 睡觉 Zzz */}
        {sleep ? (
          <g className="pet__zzz" fill="var(--subtle-foreground)" fontSize="13" fontWeight="700">
            <text className="pet__z pet__z--1" x="111" y="26">z</text>
            <text className="pet__z pet__z--2" x="119" y="17">z</text>
            <text className="pet__z pet__z--3" x="126" y="9">Z</text>
          </g>
        ) : null}

        {/* 出错感叹号 */}
        {error ? (
          <g className="pet__alert">
            <circle cx="119" cy="16" r="9" fill="#f87171" />
            <rect x="117.6" y="10.6" width="2.8" height="6.4" rx="1.4" fill="#fff" />
            <circle cx="119" cy="20.4" r="1.6" fill="#fff" />
          </g>
        ) : null}

        {/* 工作状态下的按键火花 */}
        {working ? (
          <g className="pet__keys" stroke="#67e8f9" strokeWidth="2" strokeLinecap="round">
            <line className="pet__key pet__key--1" x1="54" y1="123" x2="54" y2="117" />
            <line className="pet__key pet__key--2" x1="66" y1="123" x2="66" y2="117" />
            <line className="pet__key pet__key--3" x1="78" y1="123" x2="78" y2="117" />
          </g>
        ) : null}
        {/* 名场面 · 摔键盘：冲击线 + 屏幕裂纹（出错时一起出现） */}
        {error ? (
          <g className="pet__impact">
            <g stroke="#fbbf24" strokeWidth="2.4" strokeLinecap="round">
              <line x1="30" y1="118" x2="19" y2="111" />
              <line x1="34" y1="111" x2="26" y2="101" />
              <line x1="41" y1="107" x2="37" y2="96" />
              <line x1="105" y1="116" x2="117" y2="109" />
              <line x1="103" y1="109" x2="113" y2="99" />
            </g>
            <rect x="46" y="120" width="5" height="5" rx="1" fill="#fca5a5" transform="rotate(18 48 122)" />
            <rect x="84" y="122" width="4" height="4" rx="1" fill="#fca5a5" transform="rotate(-14 86 124)" />
          </g>
        ) : null}
        {error ? (
          <g className="pet__crack" stroke="#fca5a5" strokeWidth="1.6" strokeLinecap="round" fill="none">
            <path d="M52 36 l8 10 -5 6 9 8" />
            <path d="M92 60 l-7 -8 4 -6 -6 -7" />
          </g>
        ) : null}

        {/* 名场面 · 收工撒彩纸 */}
        {happy ? (
          <g className="pet__confetti">
            <rect x="34" y="14" width="5" height="8" rx="1" fill="#f472b6" />
            <rect x="56" y="8" width="5" height="8" rx="1" fill="#fbbf24" />
            <rect x="86" y="12" width="5" height="8" rx="1" fill="#34d399" />
            <rect x="104" y="50" width="5" height="8" rx="1" fill="#60a5fa" />
            <rect x="22" y="70" width="5" height="8" rx="1" fill="#a78bfa" />
            <rect x="96" y="96" width="5" height="8" rx="1" fill="#f87171" />
          </g>
        ) : null}

        {/* 名场面 · 手速拉满的残影线 */}
        {working ? (
          <g className="pet__speed" stroke="#67e8f9" strokeWidth="2" strokeLinecap="round">
            <line x1="26" y1="96" x2="34" y2="96" />
            <line x1="24" y1="105" x2="33" y2="105" />
            <line x1="106" y1="96" x2="114" y2="96" />
            <line x1="107" y1="105" x2="116" y2="105" />
          </g>
        ) : null}
      </svg>

      {/* 唱歌时飘出来的音符；跳舞用整只宠物的位移动画，不额外画元素 */}
      {mood === 'sing' ? (
        <div className="pet__notes" aria-hidden="true">
          <span>♪</span>
          <span>♫</span>
          <span>♩</span>
          <span>♬</span>
        </div>
      ) : null}

      {label ? <figcaption className="pet__label">{label}</figcaption> : null}
    </figure>
  )
}

// 台词只在服务端维护：这里不做任何兜底文案，拿不到就安静，避免两端各写一套
const PET_POS_KEY = 'go-stress-pet-pos'
const PET_CONFIG_KEY = 'go-stress-pet-config'
// PET_SIZE 默认宽度；尺寸滑杆允许 64–160，默认 96
const PET_SIZE = 96

// PetConfig 宠物常规配置：只存本地，不动服务端
export interface PetConfig {
  size: number
  remind: boolean
  hidden: boolean
  skin: PetSkin
}

export const DEFAULT_PET_CONFIG: PetConfig = {
  size: PET_SIZE,
  remind: true,
  hidden: false,
  skin: 'classic',
}

// loadPetConfig 读本地配置；存储不可用时回落到默认值
export function loadPetConfig(): PetConfig {
  try {
    const raw = window.localStorage.getItem(PET_CONFIG_KEY)
    if (!raw) return DEFAULT_PET_CONFIG
    const parsed = JSON.parse(raw) as Partial<PetConfig>
    const skin = PET_SKINS.some(item => item.key === parsed.skin)
      ? (parsed.skin as PetSkin)
      : DEFAULT_PET_CONFIG.skin
    return {
      size: normalizePetSize(parsed.size),
      remind: parsed.remind !== false,
      hidden: parsed.hidden === true,
      skin,
    }
  } catch {
    return DEFAULT_PET_CONFIG
  }
}

/** 尺寸收敛到 64–160 之间、8 的倍数，滑杆拖出来的值才不会越界 */
function normalizePetSize(value: unknown): number {
  const size = Number(value)
  if (!Number.isFinite(size)) return DEFAULT_PET_CONFIG.size
  return Math.min(160, Math.max(64, Math.round(size / 8) * 8))
}

// savePetConfig 存配置；存不下不影响使用
export function savePetConfig(config: PetConfig) {
  try {
    window.localStorage.setItem(PET_CONFIG_KEY, JSON.stringify(config))
  } catch {
    // 忽略隐私模式下的写入失败
  }
}

/** 挑一句某情绪下的台词：页面提醒与宠物气泡共用，保证念出来的和看到的一致 */
export function pickPetLine(
  lines: PetLines | null | undefined,
  mood: PetMood,
  workingTool = translate('pet.defaultTool'),
): string {  const pick = (list: string[] | null | undefined) => {
    if (!list || list.length === 0) return ''
    return list[Math.floor(Math.random() * list.length)]
  }
  switch (mood) {
    case 'error':
      return pick(lines?.error)
    case 'happy':
      return pick(lines?.happy)
    case 'thinking':
      return pick(lines?.thinking)
    case 'sleep':
      return pick(lines?.sleep)
    case 'rage':
      return pick(lines?.rage)
    case 'work_start':
      return pick(lines?.work_start)
    case 'lunch':
      return pick(lines?.lunch)
    case 'break':
      return pick(lines?.break)
    case 'dinner':
      return pick(lines?.dinner)
    case 'work_end':
      return pick(lines?.work_end)
    case 'overtime':
      return pick(lines?.overtime)
    case 'activity':
      return pick(lines?.activity)
    case 'working':
      return pick(lines?.working).replace('%s', workingTool)
    default:
      return ''
  }
}

/**
 * 合并台词库：人设里写了的情绪用人设的，没写的回落到全局台词
 *
 * 人设通常只覆盖两三种情绪，不合并的话午饭、下班这些提醒会没话可说
 */
export function mergePetLines(
  primary?: PetLines | null,
  fallback?: PetLines | null,
): PetLines | undefined {
  if (!primary && !fallback) return undefined
  const keys: (keyof PetLines)[] = [
    'error',
    'happy',
    'thinking',
    'working',
    'sleep',
    'rage',
    'work_start',
    'lunch',
    'break',
    'dinner',
    'work_end',
    'overtime',
    'activity',
  ]
  const merged: PetLines = {}
  for (const key of keys) {
    const list = primary?.[key]?.length ? primary[key] : fallback?.[key]
    if (list?.length) merged[key] = list
  }
  return merged
}

// PetClock 与服务端下发的作息时间对齐
export interface PetClock {
  work_start?: string
  lunch?: string
  break?: string
  dinner?: string
  work_end?: string
  overtime?: string
}

// MOOD_EMOJIS 作息提醒时从宠物身边飘出来的小图标
const MOOD_EMOJIS: Partial<Record<PetMood, string[]>> = {
  work_start: ['☕', '🌅', '💻'],
  lunch: ['🍚', '🍜', '🍗', '🥤'],
  break: ['🍵', '🧘', '🚶'],
  dinner: ['🍲', '🍱', '🍜'],
  work_end: ['🎉', '🏠', '🍺'],
  overtime: ['🌙', '💢', '☕'],
  activity: ['🧘', '🚶', '💧', '🙆'],
  happy: ['✨', '🎉'],
}

interface PetDockProps {
  mood: PetMood
  // workingTool 当前正在执行的工具名，气泡里直接点名
  workingTool?: string
  // lines 服务端下发的话术库；缺省时用兜底句
  lines?: PetLines | null
  // config 宠物常规配置：大小、提醒开关、是否隐藏
  config: PetConfig
  onConfigChange: (config: PetConfig) => void
  // clock 服务端下发的作息时间，菜单里展示
  clock?: PetClock | null
  // noticeText 用户随口记的提醒文案；有值时优先展示
  noticeText?: string
  // decoration 挂在宠物身边的装饰层：全局宠物用它做「每页不同特效」
  decoration?: ReactNode
  // personaName 当前页面的人设名，设置弹窗里展示
  personaName?: string
  // onOpenAssistant 双击宠物时进入 AI 助手（仅全局宠物传入）
  onOpenAssistant?: () => void
  // reserveRight 右侧被停靠面板占用的宽度：宠物默认位置与自动避让都不进入该区域
  reserveRight?: number
  // suppressed 右侧任务面板停靠时隐藏悬浮宠物，避免挡住聊天内容
  suppressed?: boolean
}

// PetDock 悬浮小宠物：任意位置可拖拽、位置记忆，点一下还能改大小/提醒
export function PetDock({ mood, workingTool, lines, config, onConfigChange, clock, noticeText, decoration, personaName, onOpenAssistant, reserveRight = 0, suppressed = false }: PetDockProps) {
  const { t } = useI18n()
  const dragRef = useRef<{ dx: number; dy: number; moved: boolean; startX: number; startY: number } | null>(null)
  /** 单击延迟计时器：延迟打开设置，以便识别双击进入 AI 助手 */
  const clickTimerRef = useRef<number | null>(null)
  const [dragging, setDragging] = useState(false)
  const [menuOpen, setMenuOpen] = useState(false)
  /** 临时表演：跳舞 / 唱歌 / 起身活动，放完自动回到原来的情绪 */
  const [perform, setPerform] = useState<'dance' | 'sing' | 'activity' | null>(null)
  /** 活动表演的台词：选一次就固定下来，气泡和语音念同一句 */
  const [performLine, setPerformLine] = useState('')

  useEffect(() => {
    if (!perform) return
    const timer = window.setTimeout(() => setPerform(null), 7000)
    return () => window.clearTimeout(timer)
  }, [perform])

  useEffect(() => () => {
    if (clickTimerRef.current) window.clearTimeout(clickTimerRef.current)
  }, [])

  // 起身活动时把台词定下来，气泡在整个表演期间保持同一句
  useEffect(() => {
    if (perform !== 'activity') return
    setPerformLine(pickPetLine(lines, 'activity') || t('pet.bubble.activity'))
  }, [perform, lines, t])
  const [pos, setPos] = useState<{ x: number; y: number } | null>(() => {
    try {
      const raw = window.localStorage.getItem(PET_POS_KEY)
      if (!raw) return null
      const parsed = JSON.parse(raw) as { x?: number; y?: number }
      if (typeof parsed.x === 'number' && typeof parsed.y === 'number') return { x: parsed.x, y: parsed.y }
    } catch {
      // 本地存储被禁用时用默认位置，不影响使用
    }
    return null
  })

  // 窗口缩放后把宠物拉回可视区域，避免拖到屏幕外找不回来
  useEffect(() => {
    if (!pos) return
    const onResize = () => setPos(current => (current ? clampPetPos(current.x, current.y, config.size) : current))
    window.addEventListener('resize', onResize)
    return () => window.removeEventListener('resize', onResize)
  }, [pos, config.size])

  // 自动避让：布局、滚动或列表刷新后重新探测按钮位置，宠物不盖住操作按钮
  const [avoidPos, setAvoidPos] = useState<{ x: number; y: number } | null>(null)
  useLayoutEffect(() => {
    if (dragging) return
    let frame = 0
    const recompute = () => {
      const base = pos ?? defaultPetPos(config.size)
      const next = avoidButtonOverlap(base.x, base.y, config.size, reserveRight, !pos)
      setAvoidPos(prev => (prev && prev.x === next.x && prev.y === next.y ? prev : next))
    }
    const schedule = () => {
      if (frame) window.cancelAnimationFrame(frame)
      frame = window.requestAnimationFrame(recompute)
    }
    recompute()
    window.addEventListener('resize', schedule)
    window.addEventListener('scroll', schedule, true)
    const observer = new MutationObserver(schedule)
    observer.observe(document.body, {
      childList: true,
      subtree: true,
      attributes: true,
      attributeFilter: ['class', 'style', 'hidden', 'disabled'],
    })
    return () => {
      if (frame) window.cancelAnimationFrame(frame)
      window.removeEventListener('resize', schedule)
      window.removeEventListener('scroll', schedule, true)
      observer.disconnect()
    }
  }, [pos, config.size, dragging, reserveRight])

  const restingPos = avoidPos ?? pos ?? defaultPetPos(config.size)
  const displayPos = dragging && pos ? pos : restingPos

  // 台词全部来自服务端：同一状态只抽一次，拿不到就不显示
  const bubble = useMemo(() => {
    // 表演时用自己的台词，别被服务端的常规情绪台词盖掉
    if (perform === 'dance') return t('pet.bubble.dance')
    if (perform === 'sing') return t('pet.bubble.sing')
    if (perform === 'activity') return performLine || t('pet.bubble.activity')
    const custom = noticeText?.trim()
    if (custom) return custom
    return pickPetLine(lines, mood, workingTool ?? t('pet.defaultTool'))
  }, [lines, mood, workingTool, noticeText, perform, performLine, t])

  // 表演期间用 dance/sing 覆盖当前情绪，动画走 CSS，不打断业务状态
  const activeMood: PetMood = perform ?? mood

  // 右侧任务面板停靠时让出内容区，宠物直接收起
  if (suppressed) return null

  // 藏起来时只留一个小爪印，点一下就能叫回来
  if (config.hidden) {
    return (
      <button
        type="button"
        className="pet-restore"
        style={{ left: restingPos.x, top: restingPos.y, right: 'auto', bottom: 'auto' }}
        title={t('pet.restore')}
        onClick={() => onConfigChange({ ...config, hidden: false })}
      >
        🐾
      </button>
    )
  }

  return (
    <div
      className={`pet-dock pet-dock--${activeMood}${dragging ? ' is-dragging' : ''}`}
      style={{
        left: displayPos.x,
        top: displayPos.y,
        right: 'auto',
        bottom: 'auto',
      }}
      title={t('pet.tip')}
      onPointerDown={event => {
        // 只响应主键/触摸，避免右键菜单也被当成拖拽
        if (event.button !== 0 || !event.isPrimary) return
        dragRef.current = {
          dx: event.clientX - restingPos.x,
          dy: event.clientY - restingPos.y,
          moved: false,
          startX: event.clientX,
          startY: event.clientY,
        }
        event.currentTarget.setPointerCapture(event.pointerId)
      }}
      onPointerMove={event => {
        const drag = dragRef.current
        if (!drag || !event.isPrimary) return
        // 小于 4px 的抖动不算拖拽，避免双击时误判为拖动
        if (!drag.moved && Math.hypot(event.clientX - drag.startX, event.clientY - drag.startY) < 4) return
        if (!drag.moved) {
          drag.moved = true
          setDragging(true)
          if (clickTimerRef.current) window.clearTimeout(clickTimerRef.current)
          clickTimerRef.current = null
        }
        setPos(clampPetPos(event.clientX - drag.dx, event.clientY - drag.dy, config.size))
      }}
      onPointerUp={event => {
        if (!event.isPrimary || !dragRef.current) return
        const drag = dragRef.current
        dragRef.current = null
        setDragging(false)
        if (event.currentTarget.hasPointerCapture(event.pointerId)) {
          event.currentTarget.releasePointerCapture(event.pointerId)
        }
        if (drag.moved) {
          setPos(current => {
            if (current) {
              try {
                window.localStorage.setItem(PET_POS_KEY, JSON.stringify(current))
              } catch {
                // 存不下就只在本次会话里记住位置
              }
            }
            return current
          })
        } else if (onOpenAssistant && clickTimerRef.current) {
          // 延迟打开的等待期内再次点击：判定为双击，直接进入 AI 助手
          window.clearTimeout(clickTimerRef.current)
          clickTimerRef.current = null
          setMenuOpen(false)
          onOpenAssistant()
        } else if (onOpenAssistant && !menuOpen) {
          // 全局宠物：单击稍等片刻再打开设置，给双击留出判定时间
          clickTimerRef.current = window.setTimeout(() => {
            clickTimerRef.current = null
            setMenuOpen(true)
          }, 240)
        } else {
          // 没拖动就是点了一下：打开/收起配置
          setMenuOpen(open => !open)
        }
      }}
      onPointerCancel={() => {
        dragRef.current = null
        setDragging(false)
      }}
    >
      {decoration}

      {MOOD_EMOJIS[mood] ? (
        <div className="pet-emoji" aria-hidden="true">
          {MOOD_EMOJIS[mood]?.map((emoji, index) => (
            <span key={`${emoji}-${index}`} style={{ '--i': index } as CSSProperties}>
              {emoji}
            </span>
          ))}
        </div>
      ) : null}

      <PetSettingsDialog
        open={menuOpen}
        config={config}
        onChange={onConfigChange}
        onClose={() => setMenuOpen(false)}
        clock={clock}
        personaName={personaName}
        onPerform={next => {
          setPerform(next)
          setMenuOpen(false)
        }}
        onOpenAssistant={onOpenAssistant}
      />

      {bubble ? <div className={`pet-dock__bubble pet-dock__bubble--${activeMood}`}>{bubble}</div> : null}
      <Pet mood={activeMood} size={config.size} skin={config.skin} />
    </div>
  )
}

/**
 * 小宠物设置弹窗
 *
 * 原来是一小块浮层菜单，参数一多就挤；改成弹窗后有大预览、
 * 皮肤能看清名字，作息和隐藏也有地方放
 */
export function PetSettingsDialog({
  open,
  config,
  onChange,
  onClose,
  clock,
  personaName,
  onPerform,
  onOpenAssistant,
}: {
  open: boolean
  config: PetConfig
  onChange: (config: PetConfig) => void
  onClose: () => void
  clock?: PetClock | null
  personaName?: string
  /** 表演：跳舞 / 唱歌 / 起身活动，由 PetDock 接管动画 */
  onPerform?: (mood: 'dance' | 'sing' | 'activity') => void
  /** 菜单内直接进入 AI 助手（全局宠物场景） */
  onOpenAssistant?: () => void
}) {
  const { t } = useI18n()
  useEffect(() => {
    if (!open) return
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') onClose()
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [open, onClose])

  if (!open) return null

  const setSize = (size: number) => onChange({ ...config, size: Math.min(160, Math.max(64, Math.round(size / 8) * 8)) })

  // 弹窗挂到 body：宠物固定层带 filter，会把 fixed 定位收进 48px 的容器里
  //
  // 另外要掐断指针事件的冒泡：portal 的 React 事件仍沿组件树向上冒泡，
  // 不拦住就会落到宠物身上触发拖拽，pointerup 再把弹窗关掉，看起来就是「点不动」
  return createPortal(
    <div
      className="pet-settings-mask"
      onPointerDown={event => event.stopPropagation()}
      onPointerUp={event => event.stopPropagation()}
      onPointerCancel={event => event.stopPropagation()}
      onClick={event => {
        if (event.target === event.currentTarget) onClose()
      }}
    >
      <div className="pet-settings" role="dialog" aria-modal="true" aria-label={t('pet.settings.aria')}>
        <header className="pet-settings__head">
          <div>
            <h3>{t('pet.settings.title')}</h3>
            <p>{t('pet.settings.subtitle')}</p>
          </div>
          <button
            type="button"
            className="pet-settings__close"
            onClick={onClose}
            aria-label={t('components.common.close')}
          >
            ×
          </button>
        </header>

        <div className="pet-settings__body">
          {onOpenAssistant ? (
            <>
              <p className="pet-settings__group">{t('pet.settings.assistant.title')}</p>
              <div className="pet-settings__card">
                <div className="pet-settings__row">
                  <div className="pet-settings__text">
                    <b>{t('pet.settings.assistant.title')}</b>
                    <span>{t('pet.settings.assistant.hint')}</span>
                  </div>
                  <button
                    type="button"
                    className="pet-settings__btn is-primary"
                    onClick={() => {
                      onClose()
                      onOpenAssistant()
                    }}
                  >
                    {t('pet.settings.assistant.action')}
                  </button>
                </div>
              </div>
            </>
          ) : null}

          <p className="pet-settings__group">{t('pet.settings.group.features')}</p>
          <div className="pet-settings__card">
            <div className="pet-settings__row">
              <div className="pet-settings__text">
                <b>{t('pet.settings.enable.title')}</b>
                <span>{t('pet.settings.enable.hint')}</span>
              </div>
              <button
                type="button"
                className={config.hidden ? 'pet-settings__switch' : 'pet-settings__switch is-on'}
                aria-pressed={!config.hidden}
                onClick={() => onChange({ ...config, hidden: !config.hidden })}
              >
                <span />
              </button>
            </div>
          </div>

          <p className="pet-settings__group">{t('pet.settings.group.display')}</p>
          <div className="pet-settings__card">
            <div className="pet-settings__row is-top">
              <div className="pet-settings__text">
                <b>{t('pet.settings.skin.title')}</b>
                <span>{t('pet.settings.skin.hint')}</span>
              </div>
              <div className="pet-settings__skins">
                {PET_SKINS.map(item => (
                  <button
                    key={item.key}
                    type="button"
                    className={config.skin === item.key ? 'pet-settings__skin is-active' : 'pet-settings__skin'}
                    onClick={() => onChange({ ...config, skin: item.key })}
                  >
                    <span className="pet-settings__swatch" style={{ background: item.swatch }} />
                    {t(item.labelKey)}
                  </button>
                ))}
              </div>
            </div>
            <div className="pet-settings__divider" />
            <div className="pet-settings__row">
              <div className="pet-settings__text">
                <b>{t('pet.settings.size.title')}</b>
                <span>{t('pet.settings.size.hint')}</span>
              </div>
              <div className="pet-settings__slider">
                <button type="button" className="pet-settings__reset" onClick={() => setSize(PET_SIZE)}>
                  {t('pet.settings.size.reset')}
                </button>
                <span>64</span>
                <input
                  type="range"
                  min={64}
                  max={160}
                  step={8}
                  value={config.size}
                  onChange={event => setSize(Number(event.target.value))}
                  aria-label={t('pet.settings.size.aria')}
                />
                <span>160</span>
                <b>{config.size}px</b>
              </div>
            </div>
          </div>

          <p className="pet-settings__group">{t('pet.settings.group.perform')}</p>
          <div className="pet-settings__card">
            <div className="pet-settings__row is-top">
              <div className="pet-settings__text">
                <b>{t('pet.settings.perform.title')}</b>
                <span>{t('pet.settings.perform.hint')}</span>
              </div>
              <div className="pet-settings__perform">
                <button
                  type="button"
                  className="pet-settings__perform-btn is-dance"
                  onClick={() => onPerform?.('dance')}
                  disabled={!onPerform}
                >
                  <span aria-hidden="true">💃</span>
                  {t('pet.settings.perform.dance')}
                </button>
                <button
                  type="button"
                  className="pet-settings__perform-btn is-sing"
                  onClick={() => onPerform?.('sing')}
                  disabled={!onPerform}
                >
                  <span aria-hidden="true">🎤</span>
                  {t('pet.settings.perform.sing')}
                </button>
                <button
                  type="button"
                  className="pet-settings__perform-btn is-activity"
                  onClick={() => onPerform?.('activity')}
                  disabled={!onPerform}
                >
                  <span aria-hidden="true">🧘</span>
                  {t('pet.settings.perform.activity')}
                </button>
              </div>
            </div>
          </div>

          <p className="pet-settings__group">{t('pet.settings.group.usage')}</p>
          <div className="pet-settings__card">
            <div className="pet-settings__row">
              <div className="pet-settings__text">
                <b>{t('pet.settings.remind.title')}</b>
                <span>{t('pet.settings.remind.hint')}</span>
              </div>
              <button
                type="button"
                className={config.remind ? 'pet-settings__switch is-on' : 'pet-settings__switch'}
                aria-pressed={config.remind}
                onClick={() => onChange({ ...config, remind: !config.remind })}
              >
                <span />
              </button>
            </div>
            <div className="pet-settings__divider" />
            <div className="pet-settings__row">
              <div className="pet-settings__text">
                <b>{t('pet.settings.persona.title')}</b>
                <span>{clockSummary(clock)}</span>
              </div>
              <span className="pet-settings__badge">
                {personaName || t('pet.settings.persona.default')}
              </span>
            </div>
          </div>
        </div>

        <footer className="pet-settings__foot">
          <button
            type="button"
            className="pet-settings__btn"
            onClick={() => {
              onChange({ ...config, hidden: true })
              onClose()
            }}
          >
            {t('pet.settings.hide')}
          </button>
          <button type="button" className="pet-settings__btn is-primary" onClick={onClose}>
            {t('pet.settings.done')}
          </button>
        </footer>
      </div>
    </div>,
    document.body,
  )
}

// clockSummary 菜单里展示当前作息，让用户知道几点会提醒
function clockSummary(clock?: PetClock | null): string {
  if (!clock) return translate('pet.clock.unset')
  return translate('pet.clock.summary', {
    workStart: clock.work_start ?? '--',
    lunch: clock.lunch ?? '--',
    breakTime: clock.break ?? '--',
    workEnd: clock.work_end ?? '--',
    overtime: clock.overtime ?? '--',
  })
}

// PET_BUBBLE_SPACE 气泡在宠物本体上方占的高度
const PET_BUBBLE_SPACE = 72

// petMinY 宠物本体的最高停靠位置：顶栏以下，再给头顶气泡留出空间
//
// 顶栏是同步状态、实时推送、语言等常用控件，宠物与气泡都不能压上去；气泡也不能被视口顶边裁掉
function petMinY(): number {
  const header = document.querySelector('header')?.getBoundingClientRect()
  return Math.max(0, header?.bottom ?? 0) + 8 + PET_BUBBLE_SPACE
}

// clampPetPos 把坐标限制在视口内顶栏以下的区域，四周留 8px 边距
function clampPetPos(x: number, y: number, size = PET_SIZE): { x: number; y: number } {
  const minY = petMinY()
  const maxX = Math.max(8, window.innerWidth - size - 8)
  const maxY = Math.max(minY, window.innerHeight - size - 8)
  return { x: Math.min(Math.max(8, x), maxX), y: Math.min(Math.max(minY, y), maxY) }
}

// defaultPetPos 未拖拽过时的默认停靠位置：右上角，与 CSS 默认值保持一致
function defaultPetPos(size = PET_SIZE): { x: number; y: number } {
  const narrow = window.innerWidth <= 640
  const scaled = narrow ? size * 0.8 : size
  const gap = narrow ? 10 : 20
  // 给顶部气泡留出空间：宠物本体在顶栏下方，气泡顶边不压住顶栏与页头标题
  const header = document.querySelector('header')?.getBoundingClientRect()
  const top = (header?.height ? header.bottom : 64) + (narrow ? 72 : 96)
  return clampPetPos(window.innerWidth - scaled - gap, top, scaled)
}

// avoidButtonOverlap 探测视口内可见按钮，若宠物压住按钮则就近上移/侧移找空位
function avoidButtonOverlap(x: number, y: number, size = PET_SIZE, reserveRight = 0, preferSidebar = false): { x: number; y: number } {
  // 右侧停靠面板区域不让宠物停留：默认位置与搜索上界都向左收
  const maxXForViewport = Math.max(8, window.innerWidth - size - 8 - Math.max(0, reserveRight))
  const clamped = clampPetPos(x, y, size)
  const start = { x: Math.min(clamped.x, maxXForViewport), y: clamped.y }
  const pad = 6
  const targets: DOMRect[] = []
  const elements = document.querySelectorAll<HTMLElement>(
    'button, a[href], [role="button"], [role="switch"], input, select, textarea, label, [data-pet-avoid]',
  )
  for (const element of elements) {
    if (element.closest('.pet-dock, .pet-restore, .rage-burst, .modal-mask')) continue
    const rect = element.getBoundingClientRect()
    if (rect.width < 2 || rect.height < 2) continue
    if (rect.bottom <= 0 || rect.top >= window.innerHeight || rect.right <= 0 || rect.left >= window.innerWidth) continue
    const style = window.getComputedStyle(element)
    if (style.visibility === 'hidden' || style.display === 'none' || style.pointerEvents === 'none') continue
    targets.push(rect)
  }
  if (targets.length === 0) return start

  // 气泡在宠物上方，碰撞盒向上多留一段，避免宠物没压按钮但气泡盖住了
  const bubbleSpace = PET_BUBBLE_SPACE
  const minY = petMinY()
  const collides = (candidate: { x: number; y: number }) => {
    const left = candidate.x - pad
    const top = candidate.y - pad - bubbleSpace
    const right = candidate.x + size + pad
    const bottom = candidate.y + size + pad + 22 // 宠物下方的人设标签
    return targets.some(
      rect => !(right <= rect.left || left >= rect.right || bottom <= rect.top || top >= rect.bottom),
    )
  }
  // 未拖动时固定在侧栏空位。手动定位优先，避免页面按钮变化时来回跳动。
  if (!preferSidebar && !collides(start)) return start
  const nav = document.querySelector('.console-sidebar nav')
  const sidebar = nav?.getBoundingClientRect()
  if (sidebar && sidebar.width >= size + 2 * pad) {
    const candidate = {
      x: sidebar.left + (sidebar.width - size) / 2,
      y: sidebar.bottom - size - 40,
    }
    if (candidate.y >= minY && !collides(candidate)) return candidate
  }

  if (!collides(start)) return start

  // 优先沿着右边缘向上让，找不到再按网格向左/向上扩大搜索范围
  const maxX = maxXForViewport
  const maxY = Math.max(minY, window.innerHeight - size - 8)
  for (let candidateY = start.y; candidateY >= minY; candidateY -= 12) {
    const candidate = { x: start.x, y: candidateY }
    if (!collides(candidate)) return candidate
  }
  for (let gap = 16; gap <= maxX; gap += 16) {
    const candidateX = Math.max(8, start.x - gap)
    for (let candidateY = start.y; candidateY >= minY; candidateY -= 16) {
      const candidate = { x: candidateX, y: candidateY }
      if (!collides(candidate)) return candidate
    }
    if (candidateX === 8) break
  }
  for (let candidateY = Math.min(maxY, start.y + 16); candidateY <= maxY; candidateY += 16) {
    const candidate = { x: start.x, y: candidateY }
    if (!collides(candidate)) return candidate
  }
  return start
}

// RageBurst 全屏爆炸：任务被判定为 hard 时给一记狠的，纯 CSS 合成，不引库
export function RageBurst({ active }: { active: boolean }) {
  if (!active) return null
  return (
    <div className="rage-burst" aria-hidden="true">
      <div className="rage-burst__flash" />
      <span className="rage-burst__core" />
      <span className="rage-burst__ring" />
      <span className="rage-burst__ring rage-burst__ring--slow" />
      {Array.from({ length: 18 }).map((_, index) => (
        <span key={index} className="rage-burst__spark" style={{ '--i': index } as CSSProperties} />
      ))}
    </div>
  )
}

// NoticeGlow 轻量提示光：等授权泛暖光、派发子 agent 冒火花、出错扫红光，不挡操作
export function NoticeGlow({ tone }: { tone: 'alert' | 'sparkle' | 'danger' }) {
  return (
    <div className={`notice-glow notice-glow--${tone}`} aria-hidden="true">
      <span className="notice-glow__ring" />
    </div>
  )
}

// ReminderBurst 到点提醒的全屏庆祝：旋转光带 + 双环 + 彩纸，不挡操作
export function ReminderBurst({ active }: { active: boolean }) {
  if (!active) return null
  return (
    <div className="reminder-burst" aria-hidden="true">
      <div className="reminder-burst__rays" />
      <span className="reminder-burst__ring" />
      <span className="reminder-burst__ring reminder-burst__ring--slow" />
      <div className="reminder-burst__confetti">
        {Array.from({ length: 14 }).map((_, index) => (
          <span key={index} style={{ '--i': index } as CSSProperties} />
        ))}
      </div>
    </div>
  )
}
