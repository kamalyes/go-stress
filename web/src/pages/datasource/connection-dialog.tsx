import { useEffect, useMemo, useRef, useState, type ReactNode } from 'react'
import {
  ArrowLeft,
  ArrowRight,
  Check,
  ChevronRight,
  Copy,
  Eye,
  EyeOff,
  Link2,
  Loader2,
  Pencil,
  Search,
  X,
} from 'lucide-react'
import { toast } from 'sonner'
import type { DataSourceTestResult } from '@/lib/api'
import { Drawer } from '@/components/drawer'
import { useI18n } from '@/lib/i18n'
import { EngineIcon } from './db-icon'
import {
  ENGINES,
  ENGINE_CATEGORIES,
  buildRedisURL,
  buildSQLDSN,
  emptyRedisFields,
  emptySQLFields,
  engineMeta,
  engineOf,
  hideSecret,
  parseRedisURL,
  parseSQLDSN,
  splitAddr,
  type Draft,
  type Engine,
  type EngineCategory,
  type RedisFields,
  type SQLFields,
} from './connection-form'

interface ConnectionDialogProps {
  value: Draft
  /** 新建走「先选引擎再填参数」两步，编辑直接进表单 */
  isNew: boolean
  saving: boolean
  testing: boolean
  testResult: DataSourceTestResult | null
  onChange: (patch: Partial<Draft>) => void
  onTest: () => void
  onSave: () => void
  onClose: () => void
}

function Row({ label, hint, children }: { label: string; hint?: string; children: ReactNode }) {
  return (
    <div className="dbc__row">
      <span className="dbc__label">{label}</span>
      <div className="dbc__control">
        {children}
        {hint ? <span className="dbc__hint">{hint}</span> : null}
      </div>
    </div>
  )
}

/** 连接串预览：默认把密码打点，点眼睛再看全量，复制始终是完整值 */
function DsnPreview({ value }: { value: string }) {
  const [revealed, setRevealed] = useState(false)
  const { t } = useI18n()
  return (
    <div className="dbc__preview">
      <input className="dbc__input is-mono" readOnly value={revealed ? value : hideSecret(value)} />
      <button
        type="button"
        className="dbc__icon"
        title={revealed ? t('datasource.conn.hidePassword') : t('datasource.conn.showPassword')}
        onClick={() => setRevealed(current => !current)}
      >
        {revealed ? <EyeOff size={12} strokeWidth={2} /> : <Eye size={12} strokeWidth={2} />}
      </button>
      <button
        type="button"
        className="dbc__icon"
        title={t('datasource.conn.copyDsn')}
        disabled={!value}
        onClick={() => {
          void navigator.clipboard
            ?.writeText(value)
            .then(() => toast.success(t('datasource.conn.dsnCopied')))
            .catch(() => toast.error(t('datasource.common.copyFailed')))
        }}
      >
        <Copy size={12} strokeWidth={2} />
      </button>
    </div>
  )
}

/**
 * 新建 / 编辑连接
 *
 * 交互照 dbx 的 ConnectionDialog：先选数据库卡片，再进表单；
 * 表单是「左侧标签 + 右侧控件」的四列栅格，连接串可以由字段生成，也可以粘 URL 解析回来
 */
export function ConnectionDialog({
  value,
  isNew,
  saving,
  testing,
  testResult,
  onChange,
  onTest,
  onSave,
  onClose,
}: ConnectionDialogProps) {
  const { t, locale } = useI18n()
  const [initial] = useState(() => {
    const engine = engineOf(value)
    const parsed = engine === 'mysql' || engine === 'postgres' ? parseSQLDSN(value.dsn || '') : null
    return { engine, parsed }
  })

  const [engine, setEngine] = useState<Engine>(initial.engine)
  /** 选择器里高亮的引擎：点「下一步」才真正切过去，避免半路改表单 */
  const [picked, setPicked] = useState<Engine>(initial.engine)
  const [step, setStep] = useState<'pick' | 'config'>(isNew ? 'pick' : 'config')
  const [keyword, setKeyword] = useState('')
  const [category, setCategory] = useState<EngineCategory | 'all'>('all')
  const [sqlFields, setSqlFields] = useState<SQLFields>(
    initial.engine === 'mysql' || initial.engine === 'postgres'
      ? (initial.parsed ?? emptySQLFields(initial.engine))
      : emptySQLFields('mysql'),
  )
  const [dsnMode, setDsnMode] = useState<'fields' | 'raw'>(
    (value.dsn || '').trim() !== '' && !initial.parsed ? 'raw' : 'fields',
  )
  const [rawDSN, setRawDSN] = useState(value.dsn || '')
  const [redisFields, setRedisFields] = useState<RedisFields>(() => {
    if (initial.engine !== 'redis') return emptyRedisFields()
    const { host, port } = splitAddr(value.addr || '')
    return {
      host: host || '127.0.0.1',
      port: port || '6379',
      user: value.username || '',
      password: value.password || '',
      db: value.db || '0',
    }
  })
  const [brokers, setBrokers] = useState(value.brokers || '127.0.0.1:9092')
  const [urlInput, setUrlInput] = useState('')
  const nameRef = useRef<HTMLInputElement | null>(null)

  const meta = engineMeta(engine)
  const pickedMeta = engineMeta(picked)
  const isSQL = engine === 'mysql' || engine === 'postgres'

  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') onClose()
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [onClose])

  useEffect(() => {
    if (step === 'config') {
      const timer = window.setTimeout(() => nameRef.current?.focus(), 60)
      return () => window.clearTimeout(timer)
    }
  }, [step])

  const applySQL = (next: SQLFields) => {
    setSqlFields(next)
    onChange({ type: 'sql', driver: engine, dsn: buildSQLDSN(engine, next) })
  }

  const applyRedis = (next: RedisFields) => {
    setRedisFields(next)
    onChange({
      type: 'redis',
      addr: next.port.trim() ? `${next.host.trim()}:${next.port.trim()}` : next.host.trim(),
      username: next.user,
      password: next.password,
      db: next.db || '0',
    })
  }

  /** 换引擎：把草稿切到对应类型，并把表单恢复成该引擎的默认值 */
  const chooseEngine = (next: Engine) => {
    const changed = next !== engine
    setEngine(next)
    setPicked(next)
    setStep('config')
    if (changed) setUrlInput('')

    if (next === 'redis') {
      const fields = changed ? emptyRedisFields() : redisFields
      setRedisFields(fields)
      onChange({
        type: 'redis',
        addr: fields.port.trim() ? `${fields.host.trim()}:${fields.port.trim()}` : fields.host.trim(),
        username: fields.user,
        password: fields.password,
        db: fields.db || '0',
      })
      return
    }
    if (next === 'kafka') {
      const list = changed ? '127.0.0.1:9092' : brokers
      setBrokers(list)
      onChange({ type: 'kafka', brokers: list })
      return
    }
    const fields = changed ? emptySQLFields(next) : sqlFields
    setSqlFields(fields)
    setDsnMode('fields')
    setRawDSN('')
    onChange({ type: 'sql', driver: next, dsn: buildSQLDSN(next, fields) })
  }

  const visibleEngines = useMemo(() => {
    const text = keyword.trim().toLowerCase()
    return ENGINES.filter(item => {
      if (category !== 'all' && item.category !== category) return false
      if (!text) return true
      return `${item.label} ${t(item.descKey)} ${item.keywords}`.toLowerCase().includes(text)
    })
  }, [category, keyword, locale, t])

  const parseURL = () => {
    const text = urlInput.trim()
    if (!text) {
      toast.error(t('datasource.conn.pasteDsnFirst'))
      return
    }
    if (isSQL) {
      const fields = parseSQLDSN(text)
      if (!fields) {
        toast.error(t('datasource.conn.unrecognizedDsn'))
        return
      }
      applySQL({ ...fields, port: fields.port || meta.defaultPort })
      setDsnMode('fields')
      toast.success(t('datasource.conn.parsed'))
      return
    }
    if (engine === 'redis') {
      const fields = parseRedisURL(text)
      if (!fields) {
        toast.error(t('datasource.conn.redisParseFailed'))
        return
      }
      applyRedis(fields)
      toast.success(t('datasource.conn.parsed'))
      return
    }
    setBrokers(text)
    onChange({ type: 'kafka', brokers: text })
    toast.success(t('datasource.conn.brokersFilled'))
  }

  return (
    <Drawer
      open
      width={760}
      title={isNew ? t('datasource.conn.new') : t('datasource.conn.editTitle', { name: value.name })}
      subtitle={
        isNew
          ? step === 'pick'
            ? t('datasource.conn.pickSubtitle')
            : t('datasource.conn.configSubtitle')
          : t('datasource.conn.editSubtitle')
      }
      onClose={onClose}
    >
      <div className="dbc dbc--drawer">

        {step === 'pick' ? (
          <div className="dbc__step" key="pick">
            <div className="dbc__pick-toolbar">
              <div className="dbc__search">
                <Search size={12} strokeWidth={2} />
                <input
                  value={keyword}
                  onChange={event => setKeyword(event.target.value)}
                  placeholder={t('datasource.conn.searchEngine')}
                />
              </div>
            </div>

            <div className="dbc__pick-body">
              <nav className="dbc__cats" aria-label={t('datasource.conn.categoriesAria')}>
                {ENGINE_CATEGORIES.map(item => (
                  <button
                    key={item.key}
                    type="button"
                    className={category === item.key ? 'dbc__cat is-active' : 'dbc__cat'}
                    onClick={() => setCategory(item.key)}
                  >
                    {t(item.labelKey)}
                  </button>
                ))}
              </nav>

              <div className="dbc__cards">
                {visibleEngines.length === 0 ? (
                  <p className="dbc__empty">{t('datasource.conn.noEngineMatch')}</p>
                ) : (
                  visibleEngines.map(item => (
                    <button
                      key={item.key}
                      type="button"
                      className={picked === item.key ? 'dbc__card is-selected' : 'dbc__card'}
                      onClick={() => setPicked(item.key)}
                      onDoubleClick={() => chooseEngine(item.key)}
                    >
                      <span className="dbc__card-icon">
                        <EngineIcon engine={item.key} size={26} />
                      </span>
                      <span className="dbc__card-label">{item.label}</span>
                      <span className="dbc__card-desc">{t(item.descKey)}</span>
                    </button>
                  ))
                )}
              </div>
            </div>
          </div>
        ) : (
          <div className="dbc__step" key="config">
            <div className="dbc__form">
              <Row label={t('datasource.conn.field.type')}>
                <button
                  type="button"
                  className="dbc__engine-row"
                  onClick={() => {
                    setPicked(engine)
                    setStep('pick')
                  }}
                  title={t('datasource.conn.reselectEngine')}
                >
                  <EngineIcon engine={engine} size={15} />
                  <span className="dbc__engine-name">{meta.label}</span>
                  <span className="dbc__engine-desc">{t(meta.descKey)}</span>
                  <Pencil size={11} strokeWidth={2} className="dbc__engine-pencil" />
                </button>
              </Row>

              <Row label={t('datasource.conn.field.name')} hint={t('datasource.conn.nameHint')}>
                <input
                  ref={nameRef}
                  className="dbc__input is-mono"
                  value={value.name}
                  placeholder={isSQL ? 'prod_orders' : engine === 'redis' ? 'prod_cache' : 'prod_events'}
                  onChange={event => onChange({ name: event.target.value })}
                />
              </Row>

              {isSQL ? (
                <>
                  <Row label={t('datasource.conn.field.dsn')} hint={t('datasource.conn.dsnHint')}>
                    <div className="dbc__inline">
                      <input
                        className="dbc__input is-mono"
                        value={urlInput}
                        placeholder={meta.sample}
                        onChange={event => setUrlInput(event.target.value)}
                        onKeyDown={event => {
                          if (event.key === 'Enter') {
                            event.preventDefault()
                            parseURL()
                          }
                        }}
                      />
                      <button type="button" className="dbc__icon" title={t('datasource.conn.parseDsn')} onClick={parseURL}>
                        <Link2 size={12} strokeWidth={2} />
                      </button>
                    </div>
                  </Row>

                  {dsnMode === 'fields' ? (
                    <>
                      <Row label={t('datasource.conn.field.host')}>
                        <div className="dbc__inline">
                          <input
                            className="dbc__input is-mono"
                            value={sqlFields.host}
                            placeholder="127.0.0.1"
                            onChange={event => applySQL({ ...sqlFields, host: event.target.value })}
                          />
                          <span className="dbc__port">
                            <input
                              className="dbc__input is-mono"
                              value={sqlFields.port}
                              placeholder={meta.defaultPort}
                              onChange={event => applySQL({ ...sqlFields, port: event.target.value })}
                            />
                          </span>
                        </div>
                      </Row>
                      <Row label={t('datasource.conn.field.user')}>
                        <input
                          className="dbc__input is-mono"
                          value={sqlFields.user}
                          placeholder={engine === 'mysql' ? 'root' : 'postgres'}
                          onChange={event => applySQL({ ...sqlFields, user: event.target.value })}
                        />
                      </Row>
                      <Row label={t('datasource.conn.field.password')} hint={t('datasource.conn.passwordHint')}>
                        <input
                          className="dbc__input is-mono"
                          type="password"
                          autoComplete="new-password"
                          value={sqlFields.password}
                          placeholder="${MYSQL_PASSWORD}"
                          onChange={event => applySQL({ ...sqlFields, password: event.target.value })}
                        />
                      </Row>
                      <Row label={t('datasource.conn.field.database')}>
                        <input
                          className="dbc__input is-mono"
                          value={sqlFields.database}
                          placeholder={engine === 'mysql' ? 'shop' : 'app'}
                          onChange={event => applySQL({ ...sqlFields, database: event.target.value })}
                        />
                      </Row>
                      <Row label={t('datasource.conn.field.params')}>
                        <input
                          className="dbc__input is-mono"
                          value={sqlFields.params}
                          placeholder="sslmode=disable"
                          onChange={event => applySQL({ ...sqlFields, params: event.target.value })}
                        />
                      </Row>
                      <Row label={t('datasource.conn.field.generatedDsn')}>
                        <DsnPreview value={buildSQLDSN(engine, sqlFields)} />
                      </Row>
                      <Row label="">
                        <button
                          type="button"
                          className="dbc__link"
                          onClick={() => {
                            setDsnMode('raw')
                            setRawDSN(buildSQLDSN(engine, sqlFields))
                          }}
                        >
                          {t('datasource.conn.editDsnRaw')}
                        </button>
                      </Row>
                    </>
                  ) : (
                    <>
                      <Row label="DSN" hint={t('datasource.conn.rawDsnHint')}>
                        <textarea
                          className="dbc__input is-mono is-area"
                          rows={3}
                          value={rawDSN}
                          placeholder={meta.sample}
                          onChange={event => {
                            setRawDSN(event.target.value)
                            onChange({ type: 'sql', driver: engine, dsn: event.target.value })
                          }}
                        />
                      </Row>
                      <Row label="">
                        <button
                          type="button"
                          className="dbc__link"
                          onClick={() => {
                            const fields = parseSQLDSN(rawDSN)
                            if (!fields) {
                              toast.error(t('datasource.conn.dsnSplitFailed'))
                              return
                            }
                            setSqlFields(fields)
                            setDsnMode('fields')
                            applySQL(fields)
                          }}
                        >
                          {t('datasource.conn.splitToFields')}
                        </button>
                      </Row>
                    </>
                  )}
                </>
              ) : null}

              {engine === 'redis' ? (
                <>
                  <Row label={t('datasource.conn.field.dsn')} hint={t('datasource.conn.redisDsnHint')}>
                    <div className="dbc__inline">
                      <input
                        className="dbc__input is-mono"
                        value={urlInput}
                        placeholder={meta.sample}
                        onChange={event => setUrlInput(event.target.value)}
                        onKeyDown={event => {
                          if (event.key === 'Enter') {
                            event.preventDefault()
                            parseURL()
                          }
                        }}
                      />
                      <button type="button" className="dbc__icon" title={t('datasource.conn.parseDsn')} onClick={parseURL}>
                        <Link2 size={12} strokeWidth={2} />
                      </button>
                    </div>
                  </Row>
                  <Row label={t('datasource.conn.field.addr')}>
                    <div className="dbc__inline">
                      <input
                        className="dbc__input is-mono"
                        value={redisFields.host}
                        placeholder="127.0.0.1"
                        onChange={event => applyRedis({ ...redisFields, host: event.target.value })}
                      />
                      <span className="dbc__port">
                        <input
                          className="dbc__input is-mono"
                          value={redisFields.port}
                          placeholder="6379"
                          onChange={event => applyRedis({ ...redisFields, port: event.target.value })}
                        />
                      </span>
                    </div>
                  </Row>
                  <Row label={t('datasource.conn.field.dbIndex')}>
                    <input
                      className="dbc__input is-mono"
                      value={redisFields.db}
                      placeholder="0"
                      onChange={event => applyRedis({ ...redisFields, db: event.target.value })}
                    />
                  </Row>
                  <Row label={t('datasource.conn.field.aclUser')} hint={t('datasource.conn.aclUserHint')}>
                    <input
                      className="dbc__input is-mono"
                      value={redisFields.user}
                      placeholder="default"
                      onChange={event => applyRedis({ ...redisFields, user: event.target.value })}
                    />
                  </Row>
                  <Row label={t('datasource.conn.field.password')} hint={t('datasource.conn.redisPasswordHint')}>
                    <input
                      className="dbc__input is-mono"
                      type="password"
                      autoComplete="new-password"
                      value={redisFields.password}
                      placeholder="${REDIS_PASSWORD}"
                      onChange={event => applyRedis({ ...redisFields, password: event.target.value })}
                    />
                  </Row>
                  <Row label={t('datasource.conn.field.dsnPreview')}>
                    <DsnPreview value={buildRedisURL(redisFields)} />
                  </Row>
                </>
              ) : null}

              {engine === 'kafka' ? (
                <>
                  <Row label={t('datasource.conn.field.brokers')} hint={t('datasource.conn.brokersHint')}>
                    <textarea
                      className="dbc__input is-mono is-area"
                      rows={3}
                      value={brokers}
                      placeholder="127.0.0.1:9092,127.0.0.1:9093"
                      onChange={event => {
                        setBrokers(event.target.value)
                        onChange({ type: 'kafka', brokers: event.target.value })
                      }}
                    />
                  </Row>
                  <Row label={t('datasource.conn.field.dsn')}>
                    <div className="dbc__inline">
                      <input
                        className="dbc__input is-mono"
                        value={urlInput}
                        placeholder={t('datasource.conn.pasteBrokers')}
                        onChange={event => setUrlInput(event.target.value)}
                      />
                      <button type="button" className="dbc__icon" title={t('datasource.conn.fillBrokers')} onClick={parseURL}>
                        <Link2 size={12} strokeWidth={2} />
                      </button>
                    </div>
                  </Row>
                </>
              ) : null}
            </div>
          </div>
        )}

        <footer className="dbc__foot">
          <div className="dbc__foot-left">
            {step === 'pick' ? (
              <>
                <EngineIcon engine={picked} size={14} />
                <span className="dbc__picked">
                  {t('datasource.conn.picked')} <b>{pickedMeta.label}</b>
                </span>
              </>
            ) : isNew ? (
              <button
                type="button"
                className="dbc__btn is-ghost"
                onClick={() => {
                  setPicked(engine)
                  setStep('pick')
                }}
              >
                <ArrowLeft size={12} strokeWidth={2} />
                {t('datasource.conn.prev')}
              </button>
            ) : null}

            {step === 'config' ? (
              testing ? (
                <span className="dbc__status is-busy">
                  <Loader2 size={11} className="dbc__spin" />
                  {t('datasource.conn.testing')}
                </span>
              ) : testResult ? (
                <span
                  className={testResult.ok ? 'dbc__status is-ok' : 'dbc__status is-bad'}
                  title={testResult.message}
                >
                  {testResult.ok ? (
                    <Check size={11} strokeWidth={2.6} />
                  ) : (
                    <X size={11} strokeWidth={2.6} />
                  )}
                  <span className="dbc__status-text">
                    {testResult.ok
                      ? t('datasource.conn.testOk', { latency: testResult.latency_ms.toFixed(1) })
                      : testResult.message}
                  </span>
                </span>
              ) : (
                <span className="dbc__status is-idle">{t('datasource.conn.testSuggest')}</span>
              )
            ) : null}
          </div>

          <div className="dbc__foot-right">
            {step === 'pick' ? (
              <button type="button" className="dbc__btn is-primary" onClick={() => chooseEngine(picked)}>
                {t('datasource.conn.next')}
                <ArrowRight size={12} strokeWidth={2.2} />
              </button>
            ) : (
              <>
                <button type="button" className="dbc__btn is-ghost" onClick={onClose}>
                  {t('datasource.common.cancel')}
                </button>
                <button
                  type="button"
                  className="dbc__btn"
                  disabled={testing || saving}
                  onClick={onTest}
                  title={t('datasource.conn.testHint')}
                >
                  {testing ? t('datasource.conn.testBusy') : t('datasource.conn.test')}
                </button>
                <button
                  type="button"
                  className="dbc__btn is-primary"
                  disabled={saving || testing}
                  onClick={onSave}
                >
                  {saving
                    ? t('datasource.common.saving')
                    : isNew
                      ? t('datasource.conn.saveAndConnect')
                      : t('datasource.common.save')}
                  <ChevronRight size={12} strokeWidth={2.4} />
                </button>
              </>
            )}
          </div>
        </footer>
      </div>
    </Drawer>
  )
}
