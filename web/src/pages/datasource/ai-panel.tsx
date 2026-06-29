import { Select } from '@/components/select'
import { useEffect, useRef, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import {
  ArrowUp,
  BrainCircuit,
  Check,
  ChevronDown,
  Copy,
  Database,
  Loader2,
  Play,
  Sparkles,
  Trash2,
  X,
} from 'lucide-react'
import { toast } from 'sonner'
import { api, errorText, type DataSource } from '@/lib/api'
import { useI18n } from '@/lib/i18n'
import { useConfirm } from '@/components/confirm'
import { DragHandle, useDragWidth } from '@/components/drag-handle'
import { SQLDiffView } from './sql-diff-view'

interface AIMessage {
  id: string
  role: 'user' | 'assistant'
  text?: string
  sql?: string
  explanation?: string
  error?: string
  /** 本轮模式：优化结果要拿优化前的 SQL 做差异对比 */
  mode?: 'generate' | 'explain' | 'optimize'
  before?: string
  /** 本轮写入的会话标题，用来提示「已记入会话」 */
  sessionTitle?: string
}

/** 空状态给几句现成问题：比让人对着空框发呆友好 */
const SAMPLE_KEYS = [
  'datasource.ai.sample.recentFailures',
  'datasource.ai.sample.countByStatus',
  'datasource.ai.sample.largestTables',
]

/** 默认组会话的标题：和后台保持一致，列表里过滤掉避免与「默认组」重复 */
const DEFAULT_SQL_SESSION_TITLE = 'SQL 工作台 · 默认'

/** 模型爱在说明里用反引号包字段名，渲染成行内代码更好读 */
function renderNote(text: string) {
  return text.split(/`([^`]+)`/g).map((part, index) =>
    index % 2 === 1 ? <code key={index}>{part}</code> : <span key={index}>{part}</span>,
  )
}

/** 记忆选择按连接分开存：不同库的上下文不要串 */
function sessionStoreKey(source: string): string {
  return `go-stress.sql.ai-session:${source}`
}

function loadSessionId(source: string): string {
  try {
    return window.localStorage.getItem(sessionStoreKey(source)) ?? ''
  } catch {
    return ''
  }
}

const MODES = [
  ['generate', 'datasource.ai.mode.generate'],
  ['explain', 'datasource.ai.mode.explain'],
  ['optimize', 'datasource.ai.mode.optimize'],
] as const

/**
 * AI SQL 面板：右侧常驻一栏，描述需求直接产出 SQL
 *
 * 版面参考 omp-studio 的 composer：白底圆角卡片，顶部放上下文胶囊
 * （方言 / 技能 / 记忆），底部左侧模式、右侧圆形发送键
 * 生成结果不自动执行，必须由人点「插入」或「运行」
 */
export function AISqlPanel({
  source,
  tables,
  currentSQL,
  onApply,
  onReplace,
  onRun,
  onClose,
}: {
  source: DataSource
  tables: string[]
  currentSQL: string
  onApply: (sql: string) => void
  onReplace: (sql: string) => void
  onRun: (sql: string) => void
  onClose: () => void
}) {
  const { t } = useI18n()
  const samples = SAMPLE_KEYS.map(key => t(key))
  const [messages, setMessages] = useState<AIMessage[]>([])
  const [input, setInput] = useState('')
  const [pending, setPending] = useState(false)
  const [mode, setMode] = useState<'generate' | 'explain' | 'optimize'>('generate')
  /** 选中的内置 SQL 技能：只影响提示词，不改变业务模式 */
  const [skill, setSkill] = useState('')
  /** 技能切换弹层：点技能胶囊打开，选完自动收起 */
  const [skillMenuOpen, setSkillMenuOpen] = useState(false)
  const skillMenuRef = useRef<HTMLDivElement | null>(null)
  /** 关联的助手会话：读历史，也把这轮 SQL 问答写回去 */
  const [sessionId, setSessionId] = useState(() => loadSessionId(source.name))
  const listRef = useRef<HTMLDivElement | null>(null)

  const sessionsQuery = useQuery({
    queryKey: ['assistant-sessions'],
    queryFn: api.listAssistantSessions,
    staleTime: 15_000,
  })
  const skillsQuery = useQuery({
    queryKey: ['assistant-skills'],
    queryFn: api.listAssistantSkills,
    staleTime: 60_000,
  })
  const sessions = (sessionsQuery.data?.sessions ?? []).filter(
    item => item.title !== DEFAULT_SQL_SESSION_TITLE,
  )
  const sqlSkills = (skillsQuery.data?.skills ?? []).filter(item => item.kind === 'sql')
  const currentSession = sessions.find(item => item.id === sessionId)
  const activeSkill = sqlSkills.find(item => item.name === skill)
  const confirm = useConfirm()
  const queryClient = useQueryClient()
  /** 清除会话记忆进行中：按钮置灰，避免重复提交 */
  const [clearing, setClearing] = useState(false)

  /** 面板宽度可拖，拖左边那条分隔线 */
  const panel = useDragWidth({
    storageKey: 'go-stress.ai.panel-width',
    initial: 360,
    min: 300,
    max: 640,
    edge: 'left',
  })

  const pickSession = (id: string) => {
    setSessionId(id)
    try {
      if (id) window.localStorage.setItem(sessionStoreKey(source.name), id)
      else window.localStorage.removeItem(sessionStoreKey(source.name))
    } catch {
      // 存不下只影响下次打开
    }
  }

  /** 点外面或 Esc 收起技能弹层 */
  useEffect(() => {
    if (!skillMenuOpen) return
    const onPointerDown = (event: PointerEvent) => {
      if (skillMenuRef.current?.contains(event.target as Node)) return
      setSkillMenuOpen(false)
    }
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') setSkillMenuOpen(false)
    }
    document.addEventListener('pointerdown', onPointerDown, true)
    document.addEventListener('keydown', onKeyDown)
    return () => {
      document.removeEventListener('pointerdown', onPointerDown, true)
      document.removeEventListener('keydown', onKeyDown)
    }
  }, [skillMenuOpen])

  /** 弹层里直接切换：选同一项等于关闭技能 */
  const chooseSkill = (name: string) => {
    setSkillMenuOpen(false)
    if (!name) {
      setSkill('')
      return
    }
    const item = sqlSkills.find(skillItem => skillItem.name === name)
    setSkill(name)
    if (item && (item.mode === 'explain' || item.mode === 'optimize' || item.mode === 'generate')) {
      setMode(item.mode)
    }
  }

  /** 一键清除：删掉该会话里 SQL 工作台写入的轮次；默认组也能一键清 */
  const clearMemory = async () => {
    if (clearing) return
    const targetId = sessionId || 'default'
    const targetTitle = sessionId ? (currentSession?.title ?? sessionId) : DEFAULT_SQL_SESSION_TITLE
    const ok = await confirm({
      title: t('datasource.ai.clear.title'),
      message: t('datasource.ai.clear.message', { title: targetTitle }),
      confirmText: t('datasource.ai.clear.confirm'),
      danger: true,
    })
    if (!ok) return
    setClearing(true)
    try {
      const result = await api.clearSQLSessionMemory(targetId)
      if (result.removed > 0) toast.success(t('datasource.ai.clear.done', { count: result.removed }))
      else toast.info(t('datasource.ai.clear.none'))
      setMessages([])
      pickSession('')
      void queryClient.invalidateQueries({ queryKey: ['assistant-sessions'] })
    } catch (error) {
      toast.error(t('datasource.ai.clear.failed', { error: errorText(error) }))
    } finally {
      setClearing(false)
    }
  }

  const send = async (question: string) => {
    const text = question.trim()
    if (pending) return
    const baseSQL = currentSQL
    const hasSQL = baseSQL.trim() !== ''
    if (!text && (mode === 'generate' || !hasSQL)) {
      toast.error(mode === 'generate' ? t('datasource.ai.needQuestion') : t('datasource.ai.needSql'))
      return
    }
    setInput('')
    setMessages(previous => [
      ...previous,
      {
        id: `u-${Date.now()}`,
        role: 'user',
        text: text || (mode === 'explain' ? t('datasource.ai.autoExplain') : t('datasource.ai.autoOptimize')),
      },
    ])
    setPending(true)
    try {
      const result = await api.sqlAssist(source.name, {
        question: text,
        dialect: source.driver || 'mysql',
        tables,
        current_sql: baseSQL,
        mode,
        skill: skill || undefined,
        // 没选会话就走默认组：每次问答都留档，助手页随时能翻到
        session_id: sessionId || 'default',
      })
      setMessages(previous => [
        ...previous,
        {
          id: `a-${Date.now()}`,
          role: 'assistant',
          sql: result.sql,
          explanation: result.explanation,
          mode,
          before: mode === 'optimize' ? baseSQL : undefined,
          sessionTitle:
            result.session_id && (sessionId ? currentSession?.title : DEFAULT_SQL_SESSION_TITLE),
        },
      ])
      // 默认组可能是刚创建的：刷新列表，让选择器里能直接看到
      if (!sessionId) void queryClient.invalidateQueries({ queryKey: ['assistant-sessions'] })
    } catch (error) {
      setMessages(previous => [
        ...previous,
        { id: `e-${Date.now()}`, role: 'assistant', error: errorText(error) },
      ])
    } finally {
      setPending(false)
      window.setTimeout(() => {
        listRef.current?.scrollTo({ top: listRef.current.scrollHeight, behavior: 'smooth' })
      }, 30)
    }
  }

  const canSend = !pending && (mode !== 'generate' || input.trim() !== '')

  return (
    <>
      <DragHandle onPointerDown={panel.start} title={t('datasource.ai.dragWidth')} />
      <aside className="dbw__ai" style={{ width: panel.width }}>
      <div className="dbw__ai-head">
        <Sparkles size={13} strokeWidth={1.9} />
        <span>{t('datasource.ai.title')}</span>
        <button type="button" className="dbw__icon-btn" title={t('datasource.ai.collapse')} onClick={onClose}>
          <X size={13} strokeWidth={2} />
        </button>
      </div>

      <div className="dbw__ai-list" ref={listRef}>
        {messages.length === 0 ? (
          <div className="dbw__ai-empty">
            <p>{t('datasource.ai.emptyTitle')}</p>
            <p className="dbw__ai-empty-hint">
              {t('datasource.ai.emptyHint')}
              {sessionId ? t('datasource.ai.emptyHintSession') : t('datasource.ai.emptyHintDefault')}
            </p>
            <div className="dbw__ai-samples">
              {samples.map((sample, index) => (
                <button key={SAMPLE_KEYS[index]} type="button" onClick={() => void send(sample)}>
                  {sample}
                </button>
              ))}
            </div>
          </div>
        ) : (
          messages.map(message =>
            message.role === 'user' ? (
              <div key={message.id} className="dbw__ai-item is-user">
                {message.text}
              </div>
            ) : (
              <div key={message.id} className="dbw__ai-item is-assistant">
                {message.error ? (
                  <p className="dbw__ai-error">{message.error}</p>
                ) : (
                  <>
                    {message.sql ? (
                      message.before ? (
                        <SQLDiffView before={message.before} after={message.sql} />
                      ) : (
                        <pre className="dbw__ai-sql">{message.sql}</pre>
                      )
                    ) : null}
                    {message.explanation ? (
                      <p className={message.sql ? 'dbw__ai-note' : 'dbw__ai-text'}>
                        {renderNote(message.explanation)}
                      </p>
                    ) : null}
                    {message.sessionTitle ? (
                      <p className="dbw__ai-remember">
                        {t('datasource.ai.recorded', { title: message.sessionTitle })}
                      </p>
                    ) : null}
                    {message.sql ? (
                      <div className="dbw__ai-actions">
                        <button
                          type="button"
                          title={
                            message.mode === 'optimize' ? t('datasource.ai.replaceHint') : t('datasource.ai.applyHint')
                          }
                          onClick={() => {
                            if (!message.sql) return
                            if (message.mode === 'optimize') onReplace(message.sql)
                            else onApply(message.sql)
                          }}
                        >
                          {message.mode === 'optimize' ? t('datasource.ai.replace') : t('datasource.ai.insert')}
                        </button>
                        <button
                          type="button"
                          className="is-primary"
                          onClick={() => {
                            if (message.sql) onRun(message.sql)
                          }}
                        >
                          <Play size={10} strokeWidth={2.4} />
                          {t('datasource.ai.run')}
                        </button>
                        <button
                          type="button"
                          title={t('datasource.ai.copySqlTitle')}
                          onClick={() => {
                            void navigator.clipboard
                              ?.writeText(message.sql ?? '')
                              .then(() => toast.success(t('datasource.ai.copied')))
                              .catch(() => toast.error(t('datasource.common.copyFailed')))
                          }}
                        >
                          <Copy size={10} strokeWidth={2} />
                        </button>
                      </div>
                    ) : null}
                  </>
                )}
              </div>
            ),
          )
        )}
        {pending ? (
          <div className="dbw__ai-pending">
            {mode === 'explain'
              ? t('datasource.ai.thinkingExplain')
              : mode === 'optimize'
                ? t('datasource.ai.thinkingOptimize')
                : t('datasource.ai.thinkingGenerate')}
          </div>
        ) : null}
      </div>

      {/* 输入卡片：对齐 omp-studio 的 composer */}
      <div className="dbw__ai-input">
        <div className="dbw__ai-ctx">
          <span className="dbw__ai-chip" title={t('datasource.ai.dialectTitle', { driver: source.driver || 'mysql' })}>
            <Database size={11} strokeWidth={1.9} />
            {source.driver || 'mysql'}
          </span>
          <div className="dbw__ai-skill-wrap" ref={skillMenuRef}>
            <button
              type="button"
              className={activeSkill ? 'dbw__ai-chip is-skill' : 'dbw__ai-chip'}
              title={t('datasource.ai.skillSwitch')}
              aria-haspopup="menu"
              aria-expanded={skillMenuOpen}
              onClick={() => setSkillMenuOpen(value => !value)}
            >
              <Sparkles size={11} strokeWidth={1.9} />
              {activeSkill ? activeSkill.title : t('datasource.ai.skill')}
              <ChevronDown size={10} strokeWidth={2.2} className="dbw__ai-chip-caret" />
            </button>
            {skillMenuOpen ? (
              <div className="dbw__ai-skill-menu" role="menu">
                <div className="dbw__ai-skill-menu-head">{t('datasource.ai.skillMenuHead')}</div>
                <div className="dbw__ai-skill-menu-list">
                  <button
                    type="button"
                    role="menuitemradio"
                    aria-checked={!skill}
                    className={!skill ? 'dbw__ai-skill-opt is-active' : 'dbw__ai-skill-opt'}
                    onClick={() => chooseSkill('')}
                  >
                    <span className="dbw__ai-skill-opt-main">
                      <span className="dbw__ai-skill-opt-title">{t('datasource.ai.noSkill')}</span>
                      <span className="dbw__ai-skill-opt-desc">{t('datasource.ai.noSkillDesc')}</span>
                    </span>
                    {!skill ? <Check size={12} strokeWidth={2.4} /> : null}
                  </button>
                  {sqlSkills.map(item => (
                    <button
                      key={item.name}
                      type="button"
                      role="menuitemradio"
                      aria-checked={skill === item.name}
                      className={skill === item.name ? 'dbw__ai-skill-opt is-active' : 'dbw__ai-skill-opt'}
                      onClick={() => chooseSkill(item.name)}
                      title={item.description}
                    >
                      <span className="dbw__ai-skill-opt-main">
                        <span className="dbw__ai-skill-opt-title">{item.title}</span>
                        <span className="dbw__ai-skill-opt-desc">{item.description}</span>
                      </span>
                      {skill === item.name ? <Check size={12} strokeWidth={2.4} /> : null}
                    </button>
                  ))}
                </div>
              </div>
            ) : null}
          </div>
          <label
            className="dbw__ai-chip is-memory"
            title={
              sessionId
                ? t('datasource.ai.sessionTitle', { title: currentSession?.title ?? sessionId })
                : t('datasource.ai.defaultSessionTitle')
            }
          >
            <BrainCircuit size={11} strokeWidth={1.9} />
            <Select
              value={sessionId || 'default'}
              onChange={event => pickSession(event.target.value === 'default' ? '' : event.target.value)}
            >
              <option value="default">{t('datasource.ai.defaultGroup')}</option>
              {sessions.map(item => (
                <option key={item.id} value={item.id}>
                  {item.title}
                  {item.turns ? t('datasource.ai.turns', { count: item.turns }) : ''}
                </option>
              ))}
            </Select>
            <ChevronDown size={10} strokeWidth={2.2} className="dbw__ai-chip-caret" />
          </label>
        </div>

        <textarea
          value={input}
          rows={2}
          onChange={event => setInput(event.target.value)}
          onKeyDown={event => {
            if (event.key === 'Enter' && !event.shiftKey) {
              event.preventDefault()
              void send(input)
            }
          }}
          placeholder={
            mode === 'generate'
              ? t('datasource.ai.placeholderGenerate')
              : mode === 'explain'
                ? t('datasource.ai.placeholderExplain')
                : t('datasource.ai.placeholderOptimize')
          }
        />

        <div className="dbw__ai-bar">
          <div className="dbw__ai-modes">
            {MODES.map(([key, labelKey]) => (
              <button
                key={key}
                type="button"
                className={mode === key ? 'dbw__ai-mode is-active' : 'dbw__ai-mode'}
                onClick={() => setMode(key)}
                title={
                  key === 'generate'
                    ? t('datasource.ai.modeGenerateTitle')
                    : key === 'explain'
                      ? t('datasource.ai.modeExplainTitle')
                      : t('datasource.ai.modeOptimizeTitle')
                }
              >
                {t(labelKey)}
              </button>
            ))}
          </div>
          <div className="dbw__ai-bar-right">
            {activeSkill ? <span className="dbw__ai-bar-hint">{t('datasource.ai.skillEnabled')}</span> : null}
            <button
              type="button"
              className="dbw__ai-memory-clear"
              title={t('datasource.ai.clearMemTitle')}
              disabled={clearing}
              onClick={() => void clearMemory()}
            >
              <Trash2 size={11} strokeWidth={2} />
            </button>
            <button
              type="button"
              className="dbw__ai-send"
              disabled={!canSend}
              title={pending ? t('datasource.ai.processing') : t('datasource.ai.sendHint')}
              onClick={() => void send(input)}
            >
              {pending ? (
                <Loader2 size={13} strokeWidth={2.2} className="dbw__ai-spin" />
              ) : (
                <ArrowUp size={15} strokeWidth={2.6} />
              )}
            </button>
          </div>
        </div>
      </div>
      </aside>
    </>
  )
}
