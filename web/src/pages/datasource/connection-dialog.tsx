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
  return (
    <div className="dbc__preview">
      <input className="dbc__input is-mono" readOnly value={revealed ? value : hideSecret(value)} />
      <button
        type="button"
        className="dbc__icon"
        title={revealed ? '隐藏密码' : '显示密码'}
        onClick={() => setRevealed(current => !current)}
      >
        {revealed ? <EyeOff size={12} strokeWidth={2} /> : <Eye size={12} strokeWidth={2} />}
      </button>
      <button
        type="button"
        className="dbc__icon"
        title="复制连接串"
        disabled={!value}
        onClick={() => {
          void navigator.clipboard
            ?.writeText(value)
            .then(() => toast.success('连接串已复制'))
            .catch(() => toast.error('复制失败'))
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
      return `${item.label} ${item.desc} ${item.keywords}`.toLowerCase().includes(text)
    })
  }, [category, keyword])

  const parseURL = () => {
    const text = urlInput.trim()
    if (!text) {
      toast.error('先粘贴一条连接串')
      return
    }
    if (isSQL) {
      const fields = parseSQLDSN(text)
      if (!fields) {
        toast.error('这条连接串认不出结构，可以用下面的字段手填')
        return
      }
      applySQL({ ...fields, port: fields.port || meta.defaultPort })
      setDsnMode('fields')
      toast.success('已解析到表单')
      return
    }
    if (engine === 'redis') {
      const fields = parseRedisURL(text)
      if (!fields) {
        toast.error('redis 连接串解析失败')
        return
      }
      applyRedis(fields)
      toast.success('已解析到表单')
      return
    }
    setBrokers(text)
    onChange({ type: 'kafka', brokers: text })
    toast.success('已填入 Broker 列表')
  }

  return (
    <Drawer
      open
      width={760}
      title={isNew ? '新建连接' : `编辑连接 · ${value.name}`}
      subtitle={
        isNew
          ? step === 'pick'
            ? '选一个引擎，下一步填连接参数'
            : '连接串可以粘贴自动解析，试连通过再保存'
          : '改完保存即可生效'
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
                  placeholder="搜索数据库类型"
                />
              </div>
            </div>

            <div className="dbc__pick-body">
              <nav className="dbc__cats" aria-label="数据库分类">
                {ENGINE_CATEGORIES.map(item => (
                  <button
                    key={item.key}
                    type="button"
                    className={category === item.key ? 'dbc__cat is-active' : 'dbc__cat'}
                    onClick={() => setCategory(item.key)}
                  >
                    {item.label}
                  </button>
                ))}
              </nav>

              <div className="dbc__cards">
                {visibleEngines.length === 0 ? (
                  <p className="dbc__empty">没有匹配的引擎，换个关键词试试</p>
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
                      <span className="dbc__card-desc">{item.desc}</span>
                    </button>
                  ))
                )}
              </div>
            </div>
          </div>
        ) : (
          <div className="dbc__step" key="config">
            <div className="dbc__form">
              <Row label="类型">
                <button
                  type="button"
                  className="dbc__engine-row"
                  onClick={() => {
                    setPicked(engine)
                    setStep('pick')
                  }}
                  title="重新选择引擎"
                >
                  <EngineIcon engine={engine} size={15} />
                  <span className="dbc__engine-name">{meta.label}</span>
                  <span className="dbc__engine-desc">{meta.desc}</span>
                  <Pencil size={11} strokeWidth={2} className="dbc__engine-pencil" />
                </button>
              </Row>

              <Row label="名称" hint="任务配置里按这个名字引用">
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
                  <Row label="连接串" hint="可以粘贴现成的 URL 让下面自动解析">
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
                      <button type="button" className="dbc__icon" title="解析连接串" onClick={parseURL}>
                        <Link2 size={12} strokeWidth={2} />
                      </button>
                    </div>
                  </Row>

                  {dsnMode === 'fields' ? (
                    <>
                      <Row label="主机">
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
                      <Row label="用户名">
                        <input
                          className="dbc__input is-mono"
                          value={sqlFields.user}
                          placeholder={engine === 'mysql' ? 'root' : 'postgres'}
                          onChange={event => applySQL({ ...sqlFields, user: event.target.value })}
                        />
                      </Row>
                      <Row label="密码" hint="支持 ${ENV} 占位符，保存后由服务端替换">
                        <input
                          className="dbc__input is-mono"
                          type="password"
                          autoComplete="new-password"
                          value={sqlFields.password}
                          placeholder="${MYSQL_PASSWORD}"
                          onChange={event => applySQL({ ...sqlFields, password: event.target.value })}
                        />
                      </Row>
                      <Row label="库名">
                        <input
                          className="dbc__input is-mono"
                          value={sqlFields.database}
                          placeholder={engine === 'mysql' ? 'shop' : 'app'}
                          onChange={event => applySQL({ ...sqlFields, database: event.target.value })}
                        />
                      </Row>
                      <Row label="额外参数">
                        <input
                          className="dbc__input is-mono"
                          value={sqlFields.params}
                          placeholder="sslmode=disable"
                          onChange={event => applySQL({ ...sqlFields, params: event.target.value })}
                        />
                      </Row>
                      <Row label="生成连接串">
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
                          直接编辑 DSN
                        </button>
                      </Row>
                    </>
                  ) : (
                    <>
                      <Row label="DSN" hint="按驱动原始写法填，保存时不会做任何改写">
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
                              toast.error('这条 DSN 拆不成字段，继续用原始写法吧')
                              return
                            }
                            setSqlFields(fields)
                            setDsnMode('fields')
                            applySQL(fields)
                          }}
                        >
                          拆成表单字段
                        </button>
                      </Row>
                    </>
                  )}
                </>
              ) : null}

              {engine === 'redis' ? (
                <>
                  <Row label="连接串" hint="粘贴 redis:// 串可直接解析">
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
                      <button type="button" className="dbc__icon" title="解析连接串" onClick={parseURL}>
                        <Link2 size={12} strokeWidth={2} />
                      </button>
                    </div>
                  </Row>
                  <Row label="地址">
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
                  <Row label="库序号">
                    <input
                      className="dbc__input is-mono"
                      value={redisFields.db}
                      placeholder="0"
                      onChange={event => applyRedis({ ...redisFields, db: event.target.value })}
                    />
                  </Row>
                  <Row label="ACL 用户名" hint="Redis 6+ 可选">
                    <input
                      className="dbc__input is-mono"
                      value={redisFields.user}
                      placeholder="default"
                      onChange={event => applyRedis({ ...redisFields, user: event.target.value })}
                    />
                  </Row>
                  <Row label="密码" hint="留空表示无密码，支持 ${ENV}">
                    <input
                      className="dbc__input is-mono"
                      type="password"
                      autoComplete="new-password"
                      value={redisFields.password}
                      placeholder="${REDIS_PASSWORD}"
                      onChange={event => applyRedis({ ...redisFields, password: event.target.value })}
                    />
                  </Row>
                  <Row label="连接串预览">
                    <DsnPreview value={buildRedisURL(redisFields)} />
                  </Row>
                </>
              ) : null}

              {engine === 'kafka' ? (
                <>
                  <Row label="Broker 列表" hint="多个地址用逗号分隔，保存时按顺序尝试">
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
                  <Row label="连接串">
                    <div className="dbc__inline">
                      <input
                        className="dbc__input is-mono"
                        value={urlInput}
                        placeholder="粘贴 broker 列表快速填入"
                        onChange={event => setUrlInput(event.target.value)}
                      />
                      <button type="button" className="dbc__icon" title="填入 Broker 列表" onClick={parseURL}>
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
                  已选择: <b>{pickedMeta.label}</b>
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
                上一步
              </button>
            ) : null}

            {step === 'config' ? (
              testing ? (
                <span className="dbc__status is-busy">
                  <Loader2 size={11} className="dbc__spin" />
                  正在试连…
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
                    {testResult.ok ? `连接成功 · ${testResult.latency_ms.toFixed(1)} ms` : testResult.message}
                  </span>
                </span>
              ) : (
                <span className="dbc__status is-idle">保存前建议先试连一次</span>
              )
            ) : null}
          </div>

          <div className="dbc__foot-right">
            {step === 'pick' ? (
              <button type="button" className="dbc__btn is-primary" onClick={() => chooseEngine(picked)}>
                下一步
                <ArrowRight size={12} strokeWidth={2.2} />
              </button>
            ) : (
              <>
                <button type="button" className="dbc__btn is-ghost" onClick={onClose}>
                  取消
                </button>
                <button
                  type="button"
                  className="dbc__btn"
                  disabled={testing || saving}
                  onClick={onTest}
                  title="真实建连并做一次读操作，不用先起名字"
                >
                  {testing ? '试连中…' : '试连'}
                </button>
                <button
                  type="button"
                  className="dbc__btn is-primary"
                  disabled={saving || testing}
                  onClick={onSave}
                >
                  {saving ? '保存中…' : isNew ? '保存并连接' : '保存'}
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
