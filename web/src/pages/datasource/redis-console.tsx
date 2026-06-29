import { useState } from 'react'
import { Play } from 'lucide-react'
import { api, errorText, type DataSource } from '@/lib/api'
import { useI18n } from '@/lib/i18n'

interface RedisEntry {
  command: string
  ok: boolean
  type?: string
  value?: unknown
  elapsedMs?: number
  error?: string
}

const SUGGESTIONS = ['PING', 'DBSIZE', 'INFO server', 'KEYS *', 'GET ', 'HGETALL ']

function renderValue(entry: RedisEntry): string {
  if (entry.error) return entry.error
  if (entry.type === 'nil') return '(nil)'
  if (typeof entry.value === 'string') return entry.value
  if (typeof entry.value === 'number') return String(entry.value)
  if (Array.isArray(entry.value)) {
    return entry.value.map((item, index) => `${index + 1}) ${item === null ? '(nil)' : String(item)}`).join('\n')
  }
  return JSON.stringify(entry.value, null, 2)
}

/** Redis 命令台：写命令、看返回，历史留一屏 */
export function RedisConsole({ source }: { source: DataSource }) {
  const { t } = useI18n()
  const [command, setCommand] = useState('PING')
  const [entries, setEntries] = useState<RedisEntry[]>([])
  const [pending, setPending] = useState(false)

  const run = async (input: string) => {
    const text = input.trim()
    if (!text || pending) return
    setPending(true)
    try {
      const data = await api.redisCommand(source.name, text)
      setEntries(previous => [
        { command: text, ok: true, type: data.type, value: data.value, elapsedMs: data.elapsed_ms },
        ...previous,
      ])
    } catch (error) {
      setEntries(previous => [{ command: text, ok: false, error: errorText(error) }, ...previous])
    } finally {
      setPending(false)
    }
  }

  return (
    <div className="dbx__console">
      <div className="dbx__console-bar">
        <span className="dbw__bar-name">{source.name}</span>
        <span className="dbw__chip">redis</span>
        <span className="dbw__dsn">{source.addr}</span>
        <span className="dbw__bar-actions">
          {SUGGESTIONS.map(item => (
            <button key={item} type="button" className="dbw__ghost" onClick={() => setCommand(item)}>
              {item.trim() || 'GET'}
            </button>
          ))}
        </span>
      </div>
      <div className="dbx__console-input">
        <input
          value={command}
          onChange={event => setCommand(event.target.value)}
          onKeyDown={event => {
            if (event.key === 'Enter') {
              event.preventDefault()
              void run(command)
            }
          }}
          placeholder={t('datasource.redis.placeholder')}
          spellCheck={false}
        />
        <button type="button" className="dbw__run" disabled={pending} onClick={() => void run(command)}>
          <Play size={11} strokeWidth={2.4} />
          {pending ? t('datasource.console.running') : t('datasource.console.run')}
        </button>
      </div>
      <div className="dbx__console-list">
        {entries.length === 0 ? (
          <p className="dbx__hint">{t('datasource.redis.empty')}</p>
        ) : (
          entries.map((entry, index) => (
            <div key={`${entry.command}-${index}`} className="dbx__console-entry">
              <div className="dbx__console-cmd">
                <span className={entry.ok ? 'dbx__console-dot' : 'dbx__console-dot is-bad'} />
                {entry.command}
                {entry.elapsedMs !== undefined ? (
                  <em>{entry.elapsedMs.toFixed(1)} ms</em>
                ) : null}
              </div>
              <pre className={entry.ok ? 'dbx__console-out' : 'dbx__console-out is-bad'}>{renderValue(entry)}</pre>
            </div>
          ))
        )}
      </div>
    </div>
  )
}
