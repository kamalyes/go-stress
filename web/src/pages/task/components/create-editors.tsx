import { Select } from '@/components/select'
import { type Dispatch, type ReactNode, type SetStateAction } from 'react'
import { IconDatabase, IconFileImport, IconPlus } from '@tabler/icons-react'
import { DataSourcePicker } from '@/components/datasource-picker'
import { FunctionPalette } from '@/components/function-palette'
import { TemplateInput, TemplateTextarea } from '@/components/template-input'
import { Field } from '@/components/ui'
import type { DataSource, GRPCProbeResult } from '@/lib/api'
import { translate, useI18n } from '@/lib/i18n'
import type { CustomFunctionDoc } from '@/lib/template-functions'
import { Mode, VerifyType, ExtractorType, ProcessorKind, ProcessorMode, ErrorPolicy, FormState, HeaderRow, VerifyRule, Extractor, ConnectionDraft, ProcessorDraft, PROCESSOR_KIND_LABEL, PROCESSOR_KIND_HINT, ScriptEngine, ScriptDraft, SCRIPT_ENGINES, SCRIPT_ENGINE_LABEL, DEFAULT_SCRIPT, PROTOCOLS, METHODS, DEFAULT_FORM, DEFAULT_CONFIG, YAML_DUMP_OPTIONS, splitList, draftId, newConnectionDraft, draftFromDataSource, newProcessorDraft, buildConnections, buildProcessors, checkProcessors, buildConfig, buildScript, parseEnvLines, checkScript } from '../hooks/create-task-config'
export function Section({
  title,
  note,
  actions,
  children,
}: {
  title: string
  note?: string
  actions?: ReactNode
  children: ReactNode
}) {
  return (
    <div className="border-t border-border px-5 py-4 first:border-t-0">
      <div className="mb-3 flex flex-wrap items-center justify-between gap-2">
        <h3 className="text-sm font-semibold">{title}</h3>
        {actions ?? (note ? <span className="text-xs text-subtle">{note}</span> : null)}
      </div>
      {children}
    </div>
  )
}

/** 数据源连接：处理器按名引用，密码等敏感项支持 ${ENV} */
export function ConnectionEditor({
  connections,
  setConnections,
  onPickPublic,
}: {
  connections: ConnectionDraft[]
  setConnections: Dispatch<SetStateAction<ConnectionDraft[]>>
  onPickPublic: () => void
}) {
  const { t } = useI18n()
  const update = (id: string, patch: Partial<ConnectionDraft>) => {
    setConnections(prev => prev.map(item => (item.id === id ? { ...item, ...patch } : item)))
  }

  return (
    <>
      <div className="flex flex-wrap gap-2">
        <button type="button" className="btn btn-xs" onClick={onPickPublic}>
          <IconDatabase size={12} stroke={2} />
          {t('task.editors.connections.pickPublic')}
        </button>
        {(['sql', 'redis', 'kafka'] as ProcessorKind[]).map(kind => (
          <button
            type="button"
            key={kind}
            className="btn btn-xs"
            onClick={() => setConnections(prev => [...prev, newConnectionDraft(kind, prev)])}
          >
            <IconPlus size={12} stroke={2} />
            {t(PROCESSOR_KIND_HINT[kind])}
          </button>
        ))}
      </div>

      {connections.length === 0 ? (
        <p className="hint mt-2.5">
          {t('task.editors.connections.emptyHint')}
        </p>
      ) : (
        <div className="mt-2.5 flex flex-col gap-2">
          {connections.map(conn => (
            <div className="rule-item" key={conn.id}>
              <button
                type="button"
                className="btn-remove"
                onClick={() => setConnections(prev => prev.filter(item => item.id !== conn.id))}
              >
                ×
              </button>
              <div className="rule-grid pr-8">
                <Field label={t('task.editors.field.connectionName')} required hint={t('task.editors.field.connectionNameHint')}>
                  <input
                    className="input mono"
                    value={conn.name}
                    placeholder="main_cache"
                    onChange={event => update(conn.id, { name: event.target.value })}
                  />
                </Field>
                <Field label={t('task.editors.field.type')}>
                  <Select
                    className="select"
                    value={conn.kind}
                    onChange={event => update(conn.id, { kind: event.target.value as ProcessorKind })}
                  >
                    <option value="sql">{t('task.editors.option.sql')}</option>
                    <option value="redis">Redis</option>
                    <option value="kafka">Kafka</option>
                  </Select>
                </Field>

                {conn.kind === 'sql' ? (
                  <>
                    <Field label={t('task.editors.field.driver')}>
                      <Select
                        className="select"
                        value={conn.driver}
                        onChange={event => update(conn.id, { driver: event.target.value })}
                      >
                        <option value="mysql">MySQL</option>
                        <option value="postgres">PostgreSQL</option>
                        <option value="auto">{t('task.editors.option.autoDsn')}</option>
                      </Select>
                    </Field>
                    <Field label="DSN" required hint={t('task.editors.field.dsnHint')}>
                      <input
                        className="input mono"
                        value={conn.dsn}
                        placeholder="mysql://root:${MYSQL_PASSWORD}@127.0.0.1:3306/shop"
                        onChange={event => update(conn.id, { dsn: event.target.value })}
                      />
                    </Field>
                  </>
                ) : null}

                {conn.kind === 'redis' ? (
                  <>
                    <Field label={t('task.editors.field.addr')} required hint="host:port">
                      <input
                        className="input mono"
                        value={conn.addr}
                        placeholder="127.0.0.1:6379"
                        onChange={event => update(conn.id, { addr: event.target.value })}
                      />
                    </Field>
                    <Field label={t('task.form.field.redisPassword')} hint={t('task.editors.field.passwordHint')}>
                      <input
                        className="input mono"
                        value={conn.password}
                        placeholder="${REDIS_PASSWORD}"
                        onChange={event => update(conn.id, { password: event.target.value })}
                      />
                    </Field>
                    <Field label={t('task.editors.field.db')}>
                      <input
                        className="input"
                        value={conn.db}
                        placeholder="0"
                        onChange={event => update(conn.id, { db: event.target.value })}
                      />
                    </Field>
                  </>
                ) : null}

                {conn.kind === 'kafka' ? (
                  <Field label={t('task.editors.field.brokers')} required className="md:col-span-2" hint={t('task.editors.field.brokersHint')}>
                    <input
                      className="input mono"
                      value={conn.brokers}
                      placeholder="127.0.0.1:9092,127.0.0.1:9093"
                      onChange={event => update(conn.id, { brokers: event.target.value })}
                    />
                  </Field>
                ) : null}
              </div>
            </div>
          ))}
        </div>
      )}
    </>
  )
}

/** 前置/后置处理器：类型 + 连接 + 语句 + 结果变量，语义对齐 JMeter 的前后置处理器 */
export function ProcessorEditor({
  processors,
  setProcessors,
  connections,
  variables,
  customFunctions = [],
}: {
  processors: ProcessorDraft[]
  setProcessors: Dispatch<SetStateAction<ProcessorDraft[]>>
  connections: ConnectionDraft[]
  variables: string[]
  customFunctions?: CustomFunctionDoc[]
}) {
  const { t } = useI18n()
  const update = (id: string, patch: Partial<ProcessorDraft>) => {
    setProcessors(prev => prev.map(item => (item.id === id ? { ...item, ...patch } : item)))
  }

  return (
    <>
      <div className="flex flex-wrap gap-2">
        {(['sql', 'redis', 'kafka'] as ProcessorKind[]).map(kind => (
          <button
            type="button"
            key={kind}
            className="btn btn-xs"
            onClick={() => setProcessors(prev => [...prev, newProcessorDraft(kind, connections)])}
          >
            <IconPlus size={12} stroke={2} />
            {t(PROCESSOR_KIND_LABEL[kind])}
          </button>
        ))}
      </div>

      {processors.length === 0 ? (
        <p className="hint mt-2.5">
          {t('task.editors.processors.emptyHint')}
        </p>
      ) : (
        <div className="flex flex-col gap-2">
          {processors.map(processor => {
            const matched = connections.filter(item => item.kind === processor.kind && item.name.trim())
            return (
              <div className="rule-item" key={processor.id}>
                <button
                  type="button"
                  className="btn-remove"
                  onClick={() => setProcessors(prev => prev.filter(item => item.id !== processor.id))}
                >
                  ×
                </button>

                <div className="processor-head">
                  <span className={`kind-chip is-${processor.kind}`}>{t(PROCESSOR_KIND_HINT[processor.kind])}</span>
                  <span className="text-xs text-subtle">
                    {processor.name.trim() || t(PROCESSOR_KIND_LABEL[processor.kind])}
                  </span>
                  <label className="switch ml-auto mr-6">
                    <input
                      type="checkbox"
                      checked={processor.enabled}
                      onChange={event => update(processor.id, { enabled: event.target.checked })}
                    />
                    <span className="track" />
                    <span>{t('task.editors.enable')}</span>
                  </label>
                </div>

                <div className="rule-grid mt-2.5">
                  <Field label={t('task.editors.field.name')} hint={t('task.editors.field.nameHint')}>
                    <input
                      className="input"
                      value={processor.name}
                      placeholder={t('task.editors.placeholder.name')}
                      onChange={event => update(processor.id, { name: event.target.value })}
                    />
                  </Field>
                  <Field
                    label={t('task.editors.field.connection')}
                    required
                    hint={matched.length === 0 ? t('task.editors.field.connectionHint') : undefined}
                  >
                    <Select
                      className="select"
                      value={processor.connection}
                      onChange={event => update(processor.id, { connection: event.target.value })}
                    >
                      <option value="">{t('task.editors.option.selectConnection')}</option>
                      {matched.map(conn => (
                        <option key={conn.id} value={conn.name}>
                          {conn.name}
                        </option>
                      ))}
                    </Select>
                  </Field>

                  {processor.kind === 'sql' ? (
                    <>
                      <Field
                        label={t('task.editors.field.sql')}
                        required
                        className="md:col-span-2"
                        hint={t('task.editors.field.sqlHint')}
                      >
                        <TemplateTextarea
                          rows={3}
                          value={processor.query}
                          variables={variables} customFunctions={customFunctions}
                          placeholder="SELECT id, name FROM users WHERE id = {{randomInt 1 1000}} LIMIT 1"
                          onChange={value => update(processor.id, { query: value })}
                        />
                      </Field>
                      <Field label={t('task.editors.field.outputVariables')} hint={t('task.editors.field.outputVariablesHint')}>
                        <input
                          className="input mono"
                          value={processor.outputVariables}
                          placeholder="id, name"
                          onChange={event => update(processor.id, { outputVariables: event.target.value })}
                        />
                      </Field>
                      <Field label={t('task.editors.field.resultVar')} hint={t('task.editors.field.resultVarRowHint')}>
                        <input
                          className="input mono"
                          value={processor.output}
                          placeholder="user"
                          onChange={event => update(processor.id, { output: event.target.value })}
                        />
                      </Field>
                    </>
                  ) : null}

                  {processor.kind === 'redis' ? (
                    <>
                      <Field label={t('task.editors.field.command')} required hint="GET / SET / SETEX / HGETALL / LPUSH ...">
                        <input
                          className="input mono"
                          value={processor.command}
                          placeholder="GET"
                          onChange={event => update(processor.id, { command: event.target.value })}
                        />
                      </Field>
                      <Field label={t('task.editors.field.resultVar')} hint={t('task.editors.field.resultVarRedisHint')}>
                        <input
                          className="input mono"
                          value={processor.output}
                          placeholder="cache_value"
                          onChange={event => update(processor.id, { output: event.target.value })}
                        />
                      </Field>
                      <Field label={t('task.editors.field.args')} className="md:col-span-2" hint={t('task.editors.field.argsHint')}>
                        <TemplateTextarea
                          rows={3}
                          value={processor.args}
                          variables={variables} customFunctions={customFunctions}
                          placeholder={'user:{{.user_id}}\n60\n{{.response_body}}'}
                          onChange={value => update(processor.id, { args: value })}
                        />
                      </Field>
                    </>
                  ) : null}

                  {processor.kind === 'kafka' ? (
                    <>
                      <Field label={t('task.editors.field.mode')}>
                        <Select
                          className="select"
                          value={processor.mode}
                          onChange={event => update(processor.id, { mode: event.target.value as ProcessorMode })}
                        >
                          <option value="produce">{t('task.editors.option.produce')}</option>
                          <option value="consume">{t('task.editors.option.consume')}</option>
                        </Select>
                      </Field>
                      <Field label="Topic" required>
                        <TemplateInput
                          value={processor.topic}
                          variables={variables} customFunctions={customFunctions}
                          placeholder="order-events"
                          onChange={value => update(processor.id, { topic: value })}
                        />
                      </Field>
                      {processor.mode === 'produce' ? (
                        <>
                          <Field label={t('task.editors.field.messageKey')}>
                            <TemplateInput
                              value={processor.key}
                              variables={variables} customFunctions={customFunctions}
                              placeholder="{{.order_id}}"
                              onChange={value => update(processor.id, { key: value })}
                            />
                          </Field>
                          <Field label={t('task.editors.field.messageBody')} required className="md:col-span-2" hint={t('task.editors.field.messageBodyHint')}>
                            <TemplateTextarea
                              rows={3}
                              value={processor.value}
                              variables={variables} customFunctions={customFunctions}
                              placeholder='{"id":"{{.order_id}}","body":"{{.response_body}}"}'
                              onChange={value => update(processor.id, { value })}
                            />
                          </Field>
                        </>
                      ) : (
                        <>
                          <Field label={t('task.editors.field.readCount')}>
                            <input
                              type="number"
                              min={1}
                              className="input"
                              value={processor.readCount}
                              onChange={event => update(processor.id, { readCount: Number(event.target.value) })}
                            />
                          </Field>
                          <Field label={t('task.editors.field.resultVar')} required hint={t('task.editors.field.resultVarKafkaHint')}>
                            <input
                              className="input mono"
                              value={processor.output}
                              placeholder="mq_message"
                              onChange={event => update(processor.id, { output: event.target.value })}
                            />
                          </Field>
                        </>
                      )}
                    </>
                  ) : null}

                  <Field label={t('task.editors.field.timeout')}>
                    <input
                      type="number"
                      min={1}
                      className="input"
                      value={processor.timeout}
                      onChange={event => update(processor.id, { timeout: Number(event.target.value) })}
                    />
                  </Field>
                  <Field label={t('task.editors.field.onError')} hint={t('task.editors.field.onErrorHint')}>
                    <Select
                      className="select"
                      value={processor.onError}
                      onChange={event => update(processor.id, { onError: event.target.value as ErrorPolicy })}
                    >
                      <option value="continue">{t('task.editors.option.onErrorContinue')}</option>
                      <option value="stop">{t('task.editors.option.onErrorStop')}</option>
                    </Select>
                  </Field>
                </div>
              </div>
            )
          })}
        </div>
      )}
    </>
  )
}

/** 脚本钩子编辑器：引擎、超时、请求与响应源码、exec 启动命令 */
export function ScriptEditor({
  script,
  setScript,
}: {
  script: ScriptDraft
  setScript: Dispatch<SetStateAction<ScriptDraft>>
}) {
  const { t } = useI18n()
  const update = (patch: Partial<ScriptDraft>) => setScript(prev => ({ ...prev, ...patch }))
  const isExec = script.engine === 'exec'

  return (
    <>
      <div className="flex flex-wrap items-center gap-3">
        <label className="switch">
          <input
            type="checkbox"
            checked={script.enabled}
            onChange={event => update({ enabled: event.target.checked })}
          />
          <span className="track" />
          <span>{t('task.editors.script.enable')}</span>
        </label>
        <span className="hint">{t('task.form.script.note')}</span>
      </div>

      {script.enabled ? (
        <div className="rule-grid mt-2.5">
          <Field label={t('task.editors.field.engine')} required hint={t('task.editors.field.engineHint')}>
            <Select
              className="select"
              value={script.engine}
              onChange={event => update({ engine: event.target.value as ScriptEngine })}
            >
              {SCRIPT_ENGINES.map(engine => (
                <option key={engine} value={engine}>
                  {translate(SCRIPT_ENGINE_LABEL[engine])}
                </option>
              ))}
            </Select>
          </Field>
          <Field label={t('task.editors.field.timeoutDuration')} hint={t('task.editors.field.timeoutHint')}>
            <input
              className="input mono"
              value={script.timeout}
              placeholder="50ms"
              onChange={event => update({ timeout: event.target.value })}
            />
          </Field>
          <Field
            label={t('task.editors.field.requestHook')}
            className="md:col-span-2"
            hint={t('task.editors.field.requestHookHint')}
          >
            <textarea
              className="input mono"
              rows={6}
              spellCheck={false}
              value={script.request}
              placeholder={'req.headers["X-Sign"] = hmacSHA256(vars.app_secret, req.body)'}
              onChange={event => update({ request: event.target.value })}
            />
          </Field>
          <Field
            label={t('task.editors.field.responseHook')}
            className="md:col-span-2"
            hint={t('task.editors.field.responseHookHint')}
          >
            <textarea
              className="input mono"
              rows={4}
              spellCheck={false}
              value={script.response}
              placeholder={'vars.code = tostring(resp.status)'}
              onChange={event => update({ response: event.target.value })}
            />
          </Field>
          {isExec ? (
            <>
              <Field
                label={t('task.editors.field.execCommand')}
                required
                className="md:col-span-2"
                hint={t('task.editors.field.execCommandHint')}
              >
                <textarea
                  className="input mono"
                  rows={2}
                  spellCheck={false}
                  value={script.command}
                  placeholder={'python3\nscripting/execscript/python/runner.py'}
                  onChange={event => update({ command: event.target.value })}
                />
              </Field>
              <Field label={t('task.editors.field.env')} className="md:col-span-2" hint={t('task.editors.field.envHint')}>
                <textarea
                  className="input mono"
                  rows={2}
                  spellCheck={false}
                  value={script.env}
                  placeholder={'APP_SECRET=${APP_SECRET}'}
                  onChange={event => update({ env: event.target.value })}
                />
              </Field>
            </>
          ) : null}
        </div>
      ) : null}
    </>
  )
}

