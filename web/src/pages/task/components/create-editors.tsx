import { Select } from '@/components/select'
import { type Dispatch, type ReactNode, type SetStateAction } from 'react'
import { IconDatabase, IconFileImport, IconPlus } from '@tabler/icons-react'
import { DataSourcePicker } from '@/components/datasource-picker'
import { FunctionPalette } from '@/components/function-palette'
import { TemplateInput, TemplateTextarea } from '@/components/template-input'
import { Field } from '@/components/ui'
import type { DataSource, GRPCProbeResult } from '@/lib/api'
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
  const update = (id: string, patch: Partial<ConnectionDraft>) => {
    setConnections(prev => prev.map(item => (item.id === id ? { ...item, ...patch } : item)))
  }

  return (
    <>
      <div className="flex flex-wrap gap-2">
        <button type="button" className="btn btn-xs" onClick={onPickPublic}>
          <IconDatabase size={12} stroke={2} />
          从公共数据源装配
        </button>
        {(['sql', 'redis', 'kafka'] as ProcessorKind[]).map(kind => (
          <button
            type="button"
            key={kind}
            className="btn btn-xs"
            onClick={() => setConnections(prev => [...prev, newConnectionDraft(kind, prev)])}
          >
            <IconPlus size={12} stroke={2} />
            {PROCESSOR_KIND_HINT[kind]}
          </button>
        ))}
      </div>

      {connections.length === 0 ? (
        <p className="hint mt-2.5">
          还没有数据源连接可直接「从公共数据源装配」，也可以在这里临时新增；前置/后置处理器需要先有连接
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
                <Field label="连接名称" required hint="处理器按这个名字引用">
                  <input
                    className="input mono"
                    value={conn.name}
                    placeholder="main_cache"
                    onChange={event => update(conn.id, { name: event.target.value })}
                  />
                </Field>
                <Field label="类型">
                  <Select
                    className="select"
                    value={conn.kind}
                    onChange={event => update(conn.id, { kind: event.target.value as ProcessorKind })}
                  >
                    <option value="sql">SQL（MySQL / PostgreSQL）</option>
                    <option value="redis">Redis</option>
                    <option value="kafka">Kafka</option>
                  </Select>
                </Field>

                {conn.kind === 'sql' ? (
                  <>
                    <Field label="驱动">
                      <Select
                        className="select"
                        value={conn.driver}
                        onChange={event => update(conn.id, { driver: event.target.value })}
                      >
                        <option value="mysql">MySQL</option>
                        <option value="postgres">PostgreSQL</option>
                        <option value="auto">按 DSN 自动识别</option>
                      </Select>
                    </Field>
                    <Field label="DSN" required hint="mysql://user:pass@host:3306/db，密码建议写成 ${ENV}">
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
                    <Field label="地址" required hint="host:port">
                      <input
                        className="input mono"
                        value={conn.addr}
                        placeholder="127.0.0.1:6379"
                        onChange={event => update(conn.id, { addr: event.target.value })}
                      />
                    </Field>
                    <Field label="密码" hint="留空表示无密码，支持 ${ENV}">
                      <input
                        className="input mono"
                        value={conn.password}
                        placeholder="${REDIS_PASSWORD}"
                        onChange={event => update(conn.id, { password: event.target.value })}
                      />
                    </Field>
                    <Field label="库序号">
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
                  <Field label="Broker 列表" required className="md:col-span-2" hint="多个地址用逗号分隔">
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
            {PROCESSOR_KIND_LABEL[kind]}
          </button>
        ))}
      </div>

      {processors.length === 0 ? (
        <p className="hint mt-2.5">
          {'未配置处理器前置处理器在请求发出前取数（查库 / 查 Redis / 查 Kafka），结果直接变成变量供 '
            + '{{.变量}} 引用；后置处理器在响应回来后写回数据，可用内置变量 '
            + '{{.response_body}} 与 {{.response_status}}'}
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
                  <span className={`kind-chip is-${processor.kind}`}>{PROCESSOR_KIND_HINT[processor.kind]}</span>
                  <span className="text-xs text-subtle">
                    {processor.name.trim() || PROCESSOR_KIND_LABEL[processor.kind]}
                  </span>
                  <label className="switch ml-auto mr-6">
                    <input
                      type="checkbox"
                      checked={processor.enabled}
                      onChange={event => update(processor.id, { enabled: event.target.checked })}
                    />
                    <span className="track" />
                    <span>启用</span>
                  </label>
                </div>

                <div className="rule-grid mt-2.5">
                  <Field label="名称" hint="用于日志与报错定位">
                    <input
                      className="input"
                      value={processor.name}
                      placeholder="取用户资料"
                      onChange={event => update(processor.id, { name: event.target.value })}
                    />
                  </Field>
                  <Field
                    label="连接"
                    required
                    hint={matched.length === 0 ? '先在上方添加同类型的连接' : undefined}
                  >
                    <Select
                      className="select"
                      value={processor.connection}
                      onChange={event => update(processor.id, { connection: event.target.value })}
                    >
                      <option value="">选择连接</option>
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
                        label="SQL 语句"
                        required
                        className="md:col-span-2"
                        hint="支持 {{randomInt 1 100}} 与 {{.变量}}，只会执行一条语句"
                      >
                        <TemplateTextarea
                          rows={3}
                          value={processor.query}
                          variables={variables} customFunctions={customFunctions}
                          placeholder="SELECT id, name FROM users WHERE id = {{randomInt 1 1000}} LIMIT 1"
                          onChange={value => update(processor.id, { query: value })}
                        />
                      </Field>
                      <Field label="输出变量" hint="列名，逗号分隔，取第一行">
                        <input
                          className="input mono"
                          value={processor.outputVariables}
                          placeholder="id, name"
                          onChange={event => update(processor.id, { outputVariables: event.target.value })}
                        />
                      </Field>
                      <Field label="结果变量" hint="整行写成一个 JSON 变量">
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
                      <Field label="命令" required hint="GET / SET / SETEX / HGETALL / LPUSH ...">
                        <input
                          className="input mono"
                          value={processor.command}
                          placeholder="GET"
                          onChange={event => update(processor.id, { command: event.target.value })}
                        />
                      </Field>
                      <Field label="结果变量" hint="命令返回值的落点，取不到时为空串">
                        <input
                          className="input mono"
                          value={processor.output}
                          placeholder="cache_value"
                          onChange={event => update(processor.id, { output: event.target.value })}
                        />
                      </Field>
                      <Field label="参数" className="md:col-span-2" hint="每行一个参数，支持模板">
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
                      <Field label="模式">
                        <Select
                          className="select"
                          value={processor.mode}
                          onChange={event => update(processor.id, { mode: event.target.value as ProcessorMode })}
                        >
                          <option value="produce">发送消息</option>
                          <option value="consume">取回消息</option>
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
                          <Field label="消息 Key">
                            <TemplateInput
                              value={processor.key}
                              variables={variables} customFunctions={customFunctions}
                              placeholder="{{.order_id}}"
                              onChange={value => update(processor.id, { key: value })}
                            />
                          </Field>
                          <Field label="消息体" required className="md:col-span-2" hint="支持 {{.变量}} 与 {{.response_body}}">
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
                          <Field label="取消息条数">
                            <input
                              type="number"
                              min={1}
                              className="input"
                              value={processor.readCount}
                              onChange={event => update(processor.id, { readCount: Number(event.target.value) })}
                            />
                          </Field>
                          <Field label="结果变量" required hint="多条时写成 JSON 数组">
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

                  <Field label="超时（秒）">
                    <input
                      type="number"
                      min={1}
                      className="input"
                      value={processor.timeout}
                      onChange={event => update(processor.id, { timeout: Number(event.target.value) })}
                    />
                  </Field>
                  <Field label="失败策略" hint="continue 记告警继续发压；stop 终止本次请求">
                    <Select
                      className="select"
                      value={processor.onError}
                      onChange={event => update(processor.id, { onError: event.target.value as ErrorPolicy })}
                    >
                      <option value="continue">continue（继续）</option>
                      <option value="stop">stop（终止本次请求）</option>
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
          <span>启用脚本钩子</span>
        </label>
        <span className="hint">请求前按真实请求体算值，响应后改写变量；内置函数与模板函数同集</span>
      </div>

      {script.enabled ? (
        <div className="rule-grid mt-2.5">
          <Field label="引擎" required hint="Go 引擎启动时会拒绝 time.Sleep 与通道等阻塞原语">
            <Select
              className="select"
              value={script.engine}
              onChange={event => update({ engine: event.target.value as ScriptEngine })}
            >
              {SCRIPT_ENGINES.map(engine => (
                <option key={engine} value={engine}>
                  {SCRIPT_ENGINE_LABEL[engine]}
                </option>
              ))}
            </Select>
          </Field>
          <Field label="超时" hint="Go duration，如 50ms / 1s，留空默认 100ms">
            <input
              className="input mono"
              value={script.timeout}
              placeholder="50ms"
              onChange={event => update({ timeout: event.target.value })}
            />
          </Field>
          <Field
            label="请求钩子"
            className="md:col-span-2"
            hint="变量替换之后、请求发出之前执行，可改写 req.method / req.url / req.headers / req.body"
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
            label="响应钩子"
            className="md:col-span-2"
            hint="提取器之后、断言之前执行，可读写 vars，resp 只读"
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
                label="启动命令"
                required
                className="md:col-span-2"
                hint="每行一个参数，例如 python3 与 runner 路径"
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
              <Field label="环境变量" className="md:col-span-2" hint="每行 KEY=VALUE，支持 ${ENV}">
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

