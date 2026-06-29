import { Select } from '@/components/select'
import { useMemo, useState, type Dispatch, type ReactNode, type SetStateAction } from 'react'
import { IconPlus } from '@tabler/icons-react'
import { toast } from 'sonner'
import { api, errorText, type DataSource, type GRPCProbeResult } from '@/lib/api'
import { useI18n } from '@/lib/i18n'
import { ConfigEditor, type ConfigLanguage } from '@/components/code-editor'
import { FunctionPalette } from '@/components/function-palette'
import { TemplateInput, TemplateTextarea } from '@/components/template-input'
import { Field, Segmented } from '@/components/ui'
import { SocketFields } from '@/components/socket-fields'
import { CustomFunctionEditor } from '@/components/custom-function-editor'
import { Mode, VerifyType, ExtractorType, ProcessorKind, ProcessorMode, ErrorPolicy, FormState, HeaderRow, VariableRow, CustomFunctionRow, VerifyRule, Extractor, ConnectionDraft, ProcessorDraft, PROCESSOR_KIND_LABEL, PROCESSOR_KIND_HINT, ScriptEngine, ScriptDraft, SCRIPT_ENGINES, SCRIPT_ENGINE_LABEL, DEFAULT_SCRIPT, PROTOCOLS, METHODS, DEFAULT_FORM, YAML_DUMP_OPTIONS, splitList, draftId, newConnectionDraft, draftFromDataSource, newProcessorDraft, buildConnections, buildProcessors, checkProcessors, buildConfig, buildScript, parseEnvLines, checkScript } from '../hooks/create-task-config'
import type { CustomFunctionDoc } from '@/lib/template-functions'
import { Section, ConnectionEditor, ProcessorEditor, ScriptEditor } from './create-editors'
export interface TaskFormFieldsProps {
  form: FormState
  setForm: Dispatch<SetStateAction<FormState>>
  headers: HeaderRow[]
  setHeaders: Dispatch<SetStateAction<HeaderRow[]>>
  /** 静态变量（常量）草稿 */
  variables: VariableRow[]
  setVariables: Dispatch<SetStateAction<VariableRow[]>>
  /** 自定义函数草稿 */
  customFunctions: CustomFunctionRow[]
  setCustomFunctions: Dispatch<SetStateAction<CustomFunctionRow[]>>
  customFunctionDocs: CustomFunctionDoc[]
  verify: VerifyRule[]
  setVerify: Dispatch<SetStateAction<VerifyRule[]>>
  extractors: Extractor[]
  setExtractors: Dispatch<SetStateAction<Extractor[]>>
  connections: ConnectionDraft[]
  setConnections: Dispatch<SetStateAction<ConnectionDraft[]>>
  /** 打开公共数据源装配器 */
  onPickPublic: () => void
  preProcessors: ProcessorDraft[]
  setPreProcessors: Dispatch<SetStateAction<ProcessorDraft[]>>
  postProcessors: ProcessorDraft[]
  setPostProcessors: Dispatch<SetStateAction<ProcessorDraft[]>>
  script: ScriptDraft
  setScript: Dispatch<SetStateAction<ScriptDraft>>
  /** 可补全的变量名（静态变量、提取器、处理器输出、响应内置变量） */
  variableNames: string[]
}

/** 表单模式的字段区：请求目标、负载参数、请求内容、数据源、前后置处理器、断言与提取 */
export function TaskFormFields({
  form,
  setForm,
  headers,
  setHeaders,
  variables,
  setVariables,
  customFunctions,
  setCustomFunctions,
  customFunctionDocs,
  verify,
  setVerify,
  extractors,
  setExtractors,
  connections,
  setConnections,
  onPickPublic,
  preProcessors,
  setPreProcessors,
  postProcessors,
  setPostProcessors,
  script,
  setScript,
  variableNames,
}: TaskFormFieldsProps) {
  const { t } = useI18n()
  const updateForm = <K extends keyof FormState>(key: K, value: FormState[K]) => {
    setForm(prev => ({ ...prev, [key]: value }))
  }

  const isGRPC = form.protocol === 'grpc'
  const isKafka = form.protocol === 'kafka'
  const isRedis = form.protocol === 'redis'
  const isMQTT = form.protocol === 'mqtt'
  const isWebSocket = form.protocol === 'websocket'
  const isSocket = form.protocol === 'socket'
  const [probe, setProbe] = useState<GRPCProbeResult | null>(null)
  const [probing, setProbing] = useState(false)
  /** 探测成功后默认用下拉；需要填探测结果以外的服务时切回手输 */
  const [grpcManual, setGrpcManual] = useState(false)
  const grpcServices = probe?.services ?? []
  const grpcMethods = grpcServices.find(item => item.name === form.grpcService)?.methods ?? []
  // 探测结果自带流式标记：用来判断要不要展开消息数与发送间隔
  const grpcMethodInfo = grpcMethods.find(item => item.name === form.grpcMethod)
  const grpcStreamKind = !grpcMethodInfo
    ? ''
    : grpcMethodInfo.client_streaming && grpcMethodInfo.server_streaming
      ? t('task.form.grpc.stream.bidi')
      : grpcMethodInfo.client_streaming
        ? t('task.form.grpc.stream.client')
        : grpcMethodInfo.server_streaming
          ? t('task.form.grpc.stream.server')
          : t('task.form.grpc.stream.unary')
  const grpcStreaming = Boolean(
    grpcMethodInfo && (grpcMethodInfo.client_streaming || grpcMethodInfo.server_streaming),
  )

  /** 连通性测试：确认端口、反射与可选 service/method */
  const runProbe = async () => {
    if (!form.url.trim()) {
      toast.error(t('task.form.toast.grpcAddrRequired'))
      return
    }
    const metadata: Record<string, string> = {}
    for (const row of headers) {
      if (row.key.trim()) metadata[row.key.trim()] = row.value.trim()
    }
    setProbing(true)
    try {
      const result = await api.grpcProbe({
        target: form.url.trim(),
        tls: form.grpcTLS,
        insecure_skip_verify: form.grpcInsecure,
        metadata,
        timeout: 5,
      })
      setProbe(result)
      if (!result.reachable) {
        toast.error(result.error || t('task.form.toast.unreachable'))
        return
      }
      if (!result.reflection) {
        toast.warning(t('task.form.toast.reflectionOff'))
        return
      }
      toast.success(t('task.form.toast.probeOk', { count: result.services.length }))
      // 首次探测直接带上第一个服务与方法，少两次手填
      if (!form.grpcService && result.services.length > 0) {
        const service = result.services[0]
        updateForm('grpcService', service.name)
        if (!form.grpcMethod && service.methods.length > 0) {
          updateForm('grpcMethod', service.methods[0].name)
        }
      }
    } catch (error) {
      toast.error(t('task.form.toast.probeFailed', { error: errorText(error) }))
    } finally {
      setProbing(false)
    }
  }

  /** 快捷追加示例变量：重名时跳过，避免重复定义 */
  const addVariableExample = (name: string, value: string) => {
    addVariableExamples([{ key: name, value }])
  }

  const addVariableExamples = (rows: VariableRow[]) => {
    setVariables(prev => {
      const existing = new Set(prev.map(row => row.key.trim()))
      return [...prev, ...rows.filter(row => !existing.has(row.key))]
    })
  }

  return (
    <>
      <Section
        title={
          isGRPC
            ? t('task.form.target.grpc')
            : isKafka
              ? t('task.form.target.kafka')
              : isRedis
                ? t('task.form.target.redis')
                : isMQTT
                  ? t('task.form.target.mqtt')
                  : isSocket
                  ? t('task.form.target.socket')
                  : isWebSocket
                  ? t('task.form.target.websocket')
                  : t('task.form.target.http')
        }
        note={
          isGRPC
            ? t('task.form.target.noteGrpc')
            : isKafka
              ? t('task.form.target.noteKafka')
              : isRedis
                ? t('task.form.target.noteRedis')
                : isMQTT
                  ? t('task.form.target.noteMqtt')
                  : isSocket
                  ? t('task.form.target.noteSocket')
                  : isWebSocket
                  ? t('task.form.target.noteWebsocket')
                  : t('task.form.target.noteHttp')
        }
        actions={
          isGRPC ? (
            <button type="button" className="btn btn-xs" disabled={probing} onClick={runProbe}>
              {probing ? t('task.form.probe.running') : t('task.form.probe.button')}
            </button>
          ) : undefined
        }
      >
        <div className="grid grid-cols-1 gap-3.5 md:grid-cols-2">
          <Field label={t('run.col.protocol')} required>
            <Select
              className="select"
              value={form.protocol}
              onChange={event => {
                const next = event.target.value
                updateForm('protocol', next)
                // 切到 WebSocket 时同步 URL scheme，避免把 https:// 地址直接拿去拨号
                if (next === 'websocket' && /^https?:\/\//i.test(form.url.trim())) {
                  updateForm('url', form.url.trim().replace(/^https:/i, 'wss:').replace(/^http:/i, 'ws:'))
                } else if (next === 'socket' && !/^(tcp|tls|udp):\/\//i.test(form.url.trim())) {
                  updateForm('url', 'tcp://127.0.0.1:9000')
                } else if (next === 'http' && /^wss?:\/\//i.test(form.url.trim())) {
                  updateForm('url', form.url.trim().replace(/^wss:/i, 'https:').replace(/^ws:/i, 'http:'))
                }
              }}
            >
              <option value="http">HTTP / HTTPS</option>
              <option value="grpc">gRPC</option>
              <option value="websocket">WebSocket</option>
              <option value="kafka">Kafka</option>
              <option value="redis">Redis</option>
              <option value="mqtt">MQTT</option>
              <option value="socket">TCP / UDP</option>
            </Select>
          </Field>

          {isGRPC ? (
            <>
              <Field label={t('task.form.field.grpcAddr')} required className="md:col-span-2" hint={t('task.form.field.grpcAddrHint')}>
                <TemplateInput
                  value={form.url}
                  variables={variableNames} customFunctions={customFunctionDocs}
                  placeholder="127.0.0.1:50051"
                  onChange={value => updateForm('url', value)}
                />
              </Field>
              <Field
                label={t('task.form.field.grpcService')}
                required
                hint={
                  grpcServices.length > 0
                    ? t('task.form.field.grpcServiceHintProbed')
                    : t('task.form.field.grpcServiceHint')
                }
              >
                {grpcServices.length > 0 && !grpcManual ? (
                  <Select
                    className="select mono"
                    value={form.grpcService}
                    onChange={event => {
                      const value = event.target.value
                      updateForm('grpcService', value)
                      const methods = grpcServices.find(item => item.name === value)?.methods ?? []
                      // 换服务后方法列表随之改变，旧方法名不再有效
                      updateForm('grpcMethod', methods[0]?.name ?? '')
                    }}
                  >
                    <option value="">{t('task.form.field.grpcServicePlaceholder')}</option>
                    {grpcServices.map(service => (
                      <option key={service.name} value={service.name}>
                        {service.name}
                      </option>
                    ))}
                  </Select>
                ) : (
                  <input
                    className="input mono"
                    value={form.grpcService}
                    placeholder="demo.Greeter"
                    onChange={event => updateForm('grpcService', event.target.value)}
                  />
                )}
                {grpcServices.length > 0 ? (
                  <button
                    type="button"
                    className="mt-1 self-start text-[11px] text-primary hover:underline"
                    onClick={() => setGrpcManual(value => !value)}
                  >
                    {grpcManual ? t('task.form.field.useProbe') : t('task.form.field.manualInput')}
                  </button>
                ) : null}
              </Field>
              <Field label={t('task.form.field.grpcMethod')} required hint={t('task.form.field.grpcMethodHint')}>
                {grpcMethods.length > 0 && !grpcManual ? (
                  <Select
                    className="select mono"
                    value={form.grpcMethod}
                    onChange={event => updateForm('grpcMethod', event.target.value)}
                  >
                    <option value="">{t('task.form.field.grpcMethodPlaceholder')}</option>
                    {grpcMethods.map(method => (
                      <option key={method.name} value={method.name}>
                        {method.name}（{method.input} → {method.output}）
                      </option>
                    ))}
                  </Select>
                ) : (
                  <input
                    className="input mono"
                    value={form.grpcMethod}
                    placeholder="SayHello"
                    onChange={event => updateForm('grpcMethod', event.target.value)}
                  />
                )}
              </Field>
              <Field label={t('task.form.field.grpcReflection')} hint={t('task.form.field.grpcReflectionHint')}>
                <Select
                  className="select"
                  value={form.grpcReflection ? 'on' : 'off'}
                  onChange={event => updateForm('grpcReflection', event.target.value === 'on')}
                >
                  <option value="on">{t('task.form.option.onRecommended')}</option>
                  <option value="off">{t('task.form.option.off')}</option>
                </Select>
              </Field>
              <Field label={t('task.form.field.protoFile')} hint={t('task.form.field.protoFileHint')}>
                <input
                  className="input mono"
                  value={form.grpcProtoFile}
                  placeholder="proto/demo.proto"
                  disabled={form.grpcReflection}
                  onChange={event => updateForm('grpcProtoFile', event.target.value)}
                />
              </Field>
              <Field label="TLS">
                <Select
                  className="select"
                  value={form.grpcTLS ? 'on' : 'off'}
                  onChange={event => updateForm('grpcTLS', event.target.value === 'on')}
                >
                  <option value="off">{t('task.form.option.offPlain')}</option>
                  <option value="on">{t('task.form.option.on')}</option>
                </Select>
              </Field>
              <Field label={t('task.form.field.certVerify')}>
                <Select
                  className="select"
                  value={form.grpcInsecure ? 'insecure' : 'strict'}
                  disabled={!form.grpcTLS}
                  onChange={event => updateForm('grpcInsecure', event.target.value === 'insecure')}
                >
                  <option value="strict">{t('task.form.option.strictVerify')}</option>
                  <option value="insecure">{t('task.form.option.skipVerify')}</option>
                </Select>
              </Field>
              <Field
                label={t('task.form.field.codec')}
                hint={
                  form.grpcCodec === 'binary'
                    ? t('task.form.field.codecBinaryHint')
                    : t('task.form.field.codecJsonHint')
                }
              >
                <Select
                  className="select"
                  value={form.grpcCodec}
                  onChange={event =>
                    updateForm('grpcCodec', event.target.value === 'binary' ? 'binary' : 'json')
                  }
                >
                  <option value="json">{t('task.form.option.codecJson')}</option>
                  <option value="binary">{t('task.form.option.codecBinary')}</option>
                </Select>
              </Field>
              <Field
                label={t('task.form.field.streamMessages')}
                hint={
                  grpcStreaming
                    ? t('task.form.field.streamMessagesHintStreaming', { kind: grpcStreamKind })
                    : t('task.form.field.streamMessagesHint')
                }
              >
                <input
                  type="number"
                  min={1}
                  className="input"
                  value={form.grpcStreamMessages}
                  disabled={!grpcStreaming}
                  onChange={event => updateForm('grpcStreamMessages', Number(event.target.value))}
                />
              </Field>
              <Field label={t('task.form.field.streamInterval')} hint={t('task.form.field.streamIntervalHint')}>
                <input
                  type="number"
                  min={0}
                  className="input"
                  value={form.grpcStreamInterval}
                  disabled={!grpcStreaming}
                  onChange={event => updateForm('grpcStreamInterval', Number(event.target.value))}
                />
              </Field>

              {probe ? (
                <div className="rounded-lg border border-border bg-muted px-3 py-2.5 text-xs md:col-span-2">
                  <div className="flex flex-wrap items-center gap-x-4 gap-y-1">
                    <span>
                      {t('task.form.probe.tcp', {
                        latency: probe.tcp_latency_ms,
                        status: probe.reachable ? t('task.form.probe.reachable') : t('task.form.probe.unreachable'),
                      })}
                    </span>
                    <span>
                      {t('task.form.probe.reflection', {
                        status: probe.reflection
                          ? t('task.form.probe.reflectionAvailable', { latency: probe.reflection_latency_ms })
                          : t('task.form.probe.reflectionUnavailable'),
                      })}
                    </span>
                    {probe.reflection ? (
                      <span>{t('task.form.probe.services', { count: probe.services.length })}</span>
                    ) : null}
                  </div>
                  {probe.error ? (
                    <p className="mt-1" style={{ color: 'var(--danger)' }}>
                      {probe.error}
                    </p>
                  ) : null}
                  {probe.hint ? <p className="mt-1 text-subtle">{probe.hint}</p> : null}
                </div>
              ) : null}
            </>
          ) : isKafka ? (
            <>
              <Field
                label={t('task.form.field.kafkaBrokers')}
                required
                className="md:col-span-2"
                hint={t('task.form.field.kafkaBrokersHint')}
              >
                <input
                  className="input mono"
                  value={form.kafkaBrokers}
                  placeholder="127.0.0.1:9092"
                  onChange={event => updateForm('kafkaBrokers', event.target.value)}
                />
              </Field>
              <Field label={t('task.form.field.kafkaTopic')} required hint={t('task.form.field.kafkaTopicHint')}>
                <TemplateInput
                  value={form.kafkaTopic}
                  variables={variableNames} customFunctions={customFunctionDocs}
                  placeholder="stream.facts.direct"
                  onChange={value => updateForm('kafkaTopic', value)}
                />
              </Field>
              <Field label={t('task.form.field.kafkaKey')} hint={t('task.form.field.kafkaKeyHint')}>
                <TemplateInput
                  value={form.kafkaKey}
                  variables={variableNames} customFunctions={customFunctionDocs}
                  placeholder="{{.account_id}}|{{.chat_ref}}"
                  onChange={value => updateForm('kafkaKey', value)}
                />
              </Field>
              <Field
                label={t('task.form.field.kafkaCodec')}
                hint={
                  form.kafkaCodec === 'protobuf'
                    ? t('task.form.field.kafkaCodecProtoHint')
                    : t('task.form.field.kafkaCodecRawHint')
                }
              >
                <Select
                  className="select"
                  value={form.kafkaCodec}
                  onChange={event =>
                    updateForm('kafkaCodec', event.target.value === 'protobuf' ? 'protobuf' : 'raw')
                  }
                >
                  <option value="raw">{t('task.form.option.kafkaRaw')}</option>
                  <option value="protobuf">{t('task.form.option.kafkaProtobuf')}</option>
                </Select>
              </Field>
              <Field label={t('task.form.field.kafkaCompression')}>
                <Select
                  className="select"
                  value={form.kafkaCompression}
                  onChange={event => updateForm('kafkaCompression', event.target.value)}
                >
                  <option value="none">none</option>
                  <option value="gzip">gzip</option>
                  <option value="snappy">snappy</option>
                  <option value="lz4">lz4</option>
                  <option value="zstd">zstd</option>
                </Select>
              </Field>
              <Field label={t('task.form.field.kafkaAcks')} hint={t('task.form.field.kafkaAcksHint')}>
                <Select
                  className="select"
                  value={form.kafkaAcks}
                  onChange={event => updateForm('kafkaAcks', event.target.value)}
                >
                  <option value="all">{t('task.form.option.kafkaAcksAll')}</option>
                  <option value="leader">leader</option>
                  <option value="none">none</option>
                </Select>
              </Field>
              {form.kafkaCodec === 'protobuf' ? (
                <>
                  <Field label={t('task.form.field.protoFile')} required hint={t('task.form.field.protoFileRelativeHint')}>
                    <input
                      className="input mono"
                      value={form.kafkaProtoFile}
                      placeholder="proto/demo.proto"
                      onChange={event => updateForm('kafkaProtoFile', event.target.value)}
                    />
                  </Field>
                  <Field label={t('task.form.field.kafkaMessageType')} required hint={t('task.form.field.kafkaMessageTypeHint')}>
                    <input
                      className="input mono"
                      value={form.kafkaMessageType}
                      placeholder="demo.Event"
                      onChange={event => updateForm('kafkaMessageType', event.target.value)}
                    />
                  </Field>
                </>
              ) : null}
              <Field label={t('task.form.field.kafkaHotKeyRatio')} hint={t('task.form.field.kafkaHotKeyRatioHint')}>
                <input
                  type="number"
                  min={0}
                  max={1}
                  step={0.05}
                  className="input"
                  value={form.kafkaHotKeyRatio}
                  onChange={event => updateForm('kafkaHotKeyRatio', Number(event.target.value))}
                />
              </Field>
              <Field label={t('task.form.field.kafkaHotKeys')} hint={t('task.form.field.kafkaHotKeysHint')}>
                <input
                  className="input mono"
                  value={form.kafkaHotKeys}
                  placeholder="hot-1,hot-2,hot-3"
                  onChange={event => updateForm('kafkaHotKeys', event.target.value)}
                />
              </Field>
              <Field
                label={t('task.form.field.kafkaAllowedTopics')}
                className="md:col-span-2"
                hint={t('task.form.field.kafkaAllowedTopicsHint')}
              >
                <input
                  className="input mono"
                  value={form.kafkaAllowedTopics}
                  placeholder="stream.facts.direct,stream.facts.group"
                  onChange={event => updateForm('kafkaAllowedTopics', event.target.value)}
                />
              </Field>
            </>
          ) : isRedis ? (
            <>
              <Field label={t('task.form.field.redisAddr')} required hint={t('task.form.field.redisAddrHint')}>
                <input
                  className="input mono"
                  value={form.redisAddr}
                  placeholder="127.0.0.1:6379"
                  onChange={event => updateForm('redisAddr', event.target.value)}
                />
              </Field>
              <Field label={t('task.form.field.redisDB')}>
                <input
                  type="number"
                  min={0}
                  className="input"
                  value={form.redisDB}
                  onChange={event => updateForm('redisDB', Number(event.target.value))}
                />
              </Field>
              <Field label={t('task.form.field.redisUsername')} hint={t('task.form.field.redisUsernameHint')}>
                <input
                  className="input mono"
                  value={form.redisUsername}
                  onChange={event => updateForm('redisUsername', event.target.value)}
                />
              </Field>
              <Field label={t('task.form.field.redisPassword')} hint={t('task.form.field.redisPasswordHint')}>
                <input
                  type="password"
                  className="input mono"
                  value={form.redisPassword}
                  onChange={event => updateForm('redisPassword', event.target.value)}
                />
              </Field>
              <Field label={t('task.form.field.redisPoolSize')} hint={t('task.form.field.redisPoolSizeHint')}>
                <input
                  type="number"
                  min={0}
                  className="input"
                  value={form.redisPoolSize}
                  onChange={event => updateForm('redisPoolSize', Number(event.target.value))}
                />
              </Field>
              <Field
                label={t('task.form.field.redisCommand')}
                required
                className="md:col-span-2"
                hint={t('task.form.field.redisCommandHint')}
              >
                <TemplateInput
                  value={form.redisCommand}
                  variables={variableNames} customFunctions={customFunctionDocs}
                  placeholder="SET session:{{randomInt 1 100000}} {{randomUUID}} EX 60"
                  onChange={value => updateForm('redisCommand', value)}
                />
              </Field>
              <Field
                label={t('task.form.field.redisArgs')}
                className="md:col-span-2"
                hint={t('task.form.field.redisArgsHint')}
              >
                <TemplateTextarea
                  rows={2}
                  value={form.redisArgs}
                  variables={variableNames} customFunctions={customFunctionDocs}
                  placeholder="counter:{{randomInt 1 100}}"
                  onChange={value => updateForm('redisArgs', value)}
                />
              </Field>
            </>
          ) : isMQTT ? (
            <>
              <Field label={t('task.form.field.mqttBroker')} required hint={t('task.form.field.mqttBrokerHint')}>
                <input
                  className="input mono"
                  value={form.mqttBroker}
                  placeholder="tcp://127.0.0.1:1883"
                  onChange={event => updateForm('mqttBroker', event.target.value)}
                />
              </Field>
              <Field label="QoS" hint={t('task.form.field.mqttQosHint')}>
                <Select
                  className="select"
                  value={String(form.mqttQos)}
                  onChange={event => updateForm('mqttQos', Number(event.target.value))}
                >
                  <option value="0">{t('cases.settings.mqttQos0')}</option>
                  <option value="1">{t('cases.settings.mqttQos1')}</option>
                  <option value="2">{t('cases.settings.mqttQos2')}</option>
                </Select>
              </Field>
              <Field label={t('task.form.field.mqttUsername')}>
                <input
                  className="input mono"
                  value={form.mqttUsername}
                  onChange={event => updateForm('mqttUsername', event.target.value)}
                />
              </Field>
              <Field label={t('task.form.field.mqttPassword')} hint={t('task.form.field.mqttPasswordHint')}>
                <input
                  type="password"
                  className="input mono"
                  value={form.mqttPassword}
                  onChange={event => updateForm('mqttPassword', event.target.value)}
                />
              </Field>
              <Field
                label={t('task.form.field.mqttTopic')}
                required
                className="md:col-span-2"
                hint={t('task.form.field.mqttTopicHint')}
              >
                <TemplateInput
                  value={form.mqttTopic}
                  variables={variableNames} customFunctions={customFunctionDocs}
                  placeholder="devices/{{randomInt 1 10000}}/telemetry"
                  onChange={value => updateForm('mqttTopic', value)}
                />
              </Field>
              <Field label={t('task.form.field.mqttPayload')} className="md:col-span-2">
                <TemplateTextarea
                  rows={3}
                  value={form.body}
                  variables={variableNames} customFunctions={customFunctionDocs}
                  placeholder='{"temp":{{randomInt 18 30}},"ts":{{timestamp}}}'
                  onChange={value => updateForm('body', value)}
                />
              </Field>
            </>
          ) : isSocket ? (
            <>
              <Field
                label={t('task.form.field.socketAddr')}
                required
                className="md:col-span-2"
                hint={t('cases.inspector.socketUrlHint')}
              >
                <TemplateInput
                  value={form.url}
                  variables={variableNames} customFunctions={customFunctionDocs}
                  placeholder="tcp://127.0.0.1:9000"
                  onChange={value => updateForm('url', value)}
                />
              </Field>
              <Field label={t('cases.inspector.socketPayload')} className="md:col-span-2" hint={t('cases.inspector.socketPayloadHint')}>
                <TemplateTextarea
                  rows={3}
                  value={form.body}
                  variables={variableNames} customFunctions={customFunctionDocs}
                  placeholder="PING {{randomInt 1 1000}}"
                  onChange={value => updateForm('body', value)}
                />
              </Field>
              <div className="md:col-span-2">
                <SocketFields value={form.socket} onChange={socket => updateForm('socket', socket)} />
              </div>
            </>
          ) : isWebSocket ? (
            <>
              <Field
                label={t('task.form.field.wsAddr')}
                required
                className="md:col-span-2"
                hint={t('task.form.field.wsAddrHint')}
              >
                <TemplateInput
                  value={form.url}
                  variables={variableNames} customFunctions={customFunctionDocs}
                  placeholder="ws://127.0.0.1:8080/ws"
                  onChange={value => updateForm('url', value)}
                />
              </Field>
            </>
          ) : (
            <>
              <Field label={t('task.form.field.method')} required>
                <Select
                  className="select"
                  value={form.method}
                  onChange={event => updateForm('method', event.target.value)}
                >
                  {METHODS.map(method => (
                    <option key={method} value={method}>
                      {method}
                    </option>
                  ))}
                </Select>
              </Field>
              <Field label={t('task.form.field.url')} required className="md:col-span-2" hint={t('task.form.field.urlHint')}>
                <TemplateInput
                  value={form.url}
                  variables={variableNames} customFunctions={customFunctionDocs}
                  placeholder="https://api.example.com"
                  onChange={value => updateForm('url', value)}
                />
              </Field>
              <Field label={t('task.form.field.path')} className="md:col-span-2">
                <TemplateInput
                  value={form.path}
                  variables={variableNames} customFunctions={customFunctionDocs}
                  placeholder="/api/v1/users/{{.user_id}}"
                  onChange={value => updateForm('path', value)}
                />
              </Field>
            </>
          )}
        </div>
      </Section>

      <Section title={t('task.form.load.title')} note={t('task.form.load.note')}>
        <div className="grid grid-cols-1 gap-3.5 md:grid-cols-3">
          <Field label={t('task.create.pressure.concurrency')} required>
            <input
              type="number"
              min={1}
              className="input"
              value={form.concurrency}
              onChange={event => updateForm('concurrency', Number(event.target.value))}
            />
          </Field>
          {/* 结束方式：跑完固定请求数，或到点停止；只露出当前方式需要填的那一项 */}
          <Field
            className="md:col-span-2"
            label={t('task.form.load.stopBy')}
            hint={
              form.duration > 0
                ? t('task.form.load.byDurationHint', { seconds: form.duration })
                : t('task.form.load.byRequestsHint', { total: form.concurrency * form.requests })
            }
          >
            <div className="flex items-center gap-2">
              <Segmented
                options={[
                  { value: 'requests', label: t('task.form.load.byRequests') },
                  { value: 'duration', label: t('task.form.load.byDuration') },
                ]}
                value={form.duration > 0 ? 'duration' : 'requests'}
                onChange={mode => updateForm('duration', mode === 'duration' ? Math.max(form.duration, 60) : 0)}
              />
              {form.duration > 0 ? (
                <input
                  type="number"
                  min={1}
                  className="input min-w-0 flex-1"
                  aria-label={t('task.form.field.duration')}
                  value={form.duration}
                  onChange={event => updateForm('duration', Math.max(1, Number(event.target.value)))}
                />
              ) : (
                <input
                  type="number"
                  min={1}
                  className="input min-w-0 flex-1"
                  aria-label={t('task.create.pressure.requests')}
                  value={form.requests}
                  onChange={event => updateForm('requests', Number(event.target.value))}
                />
              )}
            </div>
          </Field>
          <Field label={t('task.form.field.timeout')}>
            <input
              type="number"
              min={1}
              className="input"
              value={form.timeout}
              onChange={event => updateForm('timeout', Number(event.target.value))}
            />
          </Field>
          <Field label={t('task.form.field.rampUp')} hint={t('task.form.field.rampUpHint')}>
            <input
              type="number"
              min={0}
              className="input"
              value={form.rampUp}
              onChange={event => updateForm('rampUp', Number(event.target.value))}
            />
          </Field>
        </div>
      </Section>

      <Section
        title={t('task.form.variables.title')}
        note={t('task.form.variables.note')}
        actions={
          <div className="flex flex-wrap gap-2">
            <button
              type="button"
              className="btn btn-xs"
              onClick={() => addVariableExample('token', '{{randomUUID}}')}
            >
              {t('task.form.variables.exampleToken')}
            </button>
            <button
              type="button"
              className="btn btn-xs"
              onClick={() =>
                addVariableExamples([
                  { key: 'phone', value: '{{randomPhone}}' },
                  { key: 'email', value: '{{randomEmail}}' },
                  { key: 'name', value: '{{randomName}}' },
                  { key: 'idCard', value: '{{randomIDCard}}' },
                  { key: 'userAgent', value: '{{randomUserAgent}}' },
                ])
              }
            >
              {t('task.form.variables.generateData')}
            </button>
            <button
              type="button"
              className="btn btn-xs"
              onClick={() => setVariables(prev => [...prev, { key: '', value: '' }])}
            >
              <IconPlus size={12} stroke={2} />
              {t('task.form.variables.add')}
            </button>
          </div>
        }
      >
        {variables.length === 0 ? (
          <p className="text-xs text-subtle">
            {t('task.form.variables.emptyPrefix')}{' '}
            <code className="mono">{t('task.form.variables.example')}</code> {t('task.form.variables.emptySuffix')}
          </p>
        ) : (
          <div className="flex flex-col gap-2">
            {variables.map((row, index) => (
              <div className="key-value-item" key={index}>
                <input
                  className="input mono"
                  placeholder={t('task.form.variables.keyPlaceholder')}
                  value={row.key}
                  onChange={event =>
                    setVariables(prev =>
                      prev.map((item, itemIndex) =>
                        itemIndex === index ? { ...item, key: event.target.value } : item,
                      ),
                    )
                  }
                />
                <TemplateInput
                  value={row.value}
                  variables={variableNames} customFunctions={customFunctionDocs}
                  mono
                  placeholder={t('task.form.variables.valuePlaceholder')}
                  onChange={value =>
                    setVariables(prev =>
                      prev.map((item, itemIndex) =>
                        itemIndex === index ? { ...item, value } : item,
                      ),
                    )
                  }
                />
                <button
                  type="button"
                  className="btn-remove"
                  onClick={() => setVariables(prev => prev.filter((_, itemIndex) => itemIndex !== index))}
                >
                  ×
                </button>
              </div>
            ))}
          </div>
        )}
      </Section>

      <Section
        title={t('task.form.functions.title')}
        note={t('task.form.functions.note')}
      >
        <CustomFunctionEditor
          functions={customFunctions}
          setFunctions={setCustomFunctions}
          variables={variableNames}
          customFunctionDocs={customFunctionDocs}
          debugVariables={Object.fromEntries(
            variables.filter(row => row.key.trim()).map(row => [row.key.trim(), row.value]),
          )}
        />
      </Section>

      {isRedis || isMQTT || isSocket ? null : (
      <Section
        title={
          isGRPC
            ? t('task.form.content.titleGrpc')
            : isKafka
              ? t('task.form.content.titleKafka')
              : isWebSocket
                ? t('task.form.content.titleWebsocket')
                : t('task.form.content.titleHttp')
        }
        actions={
          <button
            type="button"
            className="btn btn-xs"
            onClick={() => setHeaders(prev => [...prev, { key: '', value: '' }])}
          >
            <IconPlus size={12} stroke={2} />
            {isGRPC
              ? t('task.form.content.addMetadata')
              : isKafka
                ? t('task.form.content.addKafkaHeader')
                : t('task.form.content.addHeader')}
          </button>
        }
      >
        <div className="flex flex-col gap-2">
          {headers.map((header, index) => (
            <div className="key-value-item" key={index}>
              <input
                className="input mono"
                placeholder={
                  isGRPC
                    ? t('task.form.content.keyPlaceholderGrpc')
                    : isKafka
                      ? t('task.form.content.keyPlaceholderKafka')
                      : t('task.form.content.keyPlaceholderHttp')
                }
                value={header.key}
                onChange={event =>
                  setHeaders(prev =>
                    prev.map((item, itemIndex) =>
                      itemIndex === index ? { ...item, key: event.target.value } : item,
                    ),
                  )
                }
              />
              <TemplateInput
                value={header.value}
                variables={variableNames} customFunctions={customFunctionDocs}
                mono
                placeholder={
                  isGRPC
                    ? t('task.form.content.valuePlaceholderGrpc')
                    : isKafka
                      ? t('task.form.content.valuePlaceholderKafka')
                      : t('task.form.content.valuePlaceholderHttp')
                }
                onChange={value =>
                  setHeaders(prev =>
                    prev.map((item, itemIndex) =>
                      itemIndex === index ? { ...item, value } : item,
                    ),
                  )
                }
              />
              <button
                type="button"
                className="btn-remove"
                onClick={() => setHeaders(prev => prev.filter((_, itemIndex) => itemIndex !== index))}
              >
                ×
              </button>
            </div>
          ))}
        </div>

        <Field
          label={
            isGRPC
              ? form.grpcCodec === 'binary'
                ? t('task.form.content.bodyLabelGrpcBinary')
                : t('task.form.content.bodyLabelGrpcJson')
              : isKafka
                ? form.kafkaCodec === 'protobuf'
                  ? t('task.form.content.bodyLabelKafkaProtobuf')
                  : t('task.form.content.bodyLabelKafka')
                : isWebSocket
                  ? t('task.form.content.bodyLabelWebsocket')
                  : t('task.form.content.bodyLabelHttp')
          }
          className="mt-3"
          hint={
            isGRPC
              ? form.grpcCodec === 'binary'
                ? t('task.form.content.bodyHintGrpcBinary')
                : grpcStreaming
                  ? t('task.form.content.bodyHintGrpcStream')
                  : t('task.form.content.bodyHintGrpcJson')
              : isKafka
                ? form.kafkaCodec === 'protobuf'
                  ? t('task.form.content.bodyHintKafkaProtobuf')
                  : t('task.form.content.bodyHintKafka')
                : isWebSocket
                  ? t('task.form.content.bodyHintWebsocket')
                  : t('task.form.content.bodyHintHttp')
          }
        >
          <TemplateTextarea
            rows={5}
            value={form.body}
            variables={variableNames} customFunctions={customFunctionDocs}
            quickInsert
            placeholder='{"key": "{{.token}}"}'
            onChange={value => updateForm('body', value)}
          />
        </Field>
      </Section>
      )}

      <Section
        title={t('task.form.chaos.title')}
        note={t('task.form.chaos.note')}
        actions={
          <label className="flex items-center gap-2 text-xs text-subtle">
            <input
              type="checkbox"
              checked={form.chaosEnabled}
              onChange={event => updateForm('chaosEnabled', event.target.checked)}
            />
            {t('task.form.chaos.enable')}
          </label>
        }
      >
        <div className="grid grid-cols-1 gap-3.5 md:grid-cols-3">
          <Field label={t('task.form.chaos.latency')} hint={t('task.form.chaos.latencyHint')}>
            <input
              type="number"
              min={0}
              className="input"
              disabled={!form.chaosEnabled}
              value={form.chaosLatency}
              onChange={event => updateForm('chaosLatency', Number(event.target.value))}
            />
          </Field>
          <Field label={t('task.form.chaos.jitter')} hint={t('task.form.chaos.jitterHint')}>
            <input
              type="number"
              min={0}
              className="input"
              disabled={!form.chaosEnabled}
              value={form.chaosJitter}
              onChange={event => updateForm('chaosJitter', Number(event.target.value))}
            />
          </Field>
          <Field label={t('task.form.chaos.errorRate')} hint={t('task.form.chaos.errorRateHint')}>
            <input
              type="number"
              min={0}
              max={100}
              className="input"
              disabled={!form.chaosEnabled}
              value={form.chaosErrorRate}
              onChange={event => updateForm('chaosErrorRate', Number(event.target.value))}
            />
          </Field>
          <Field label={t('task.form.chaos.dropRate')} hint={t('task.form.chaos.dropRateHint')}>
            <input
              type="number"
              min={0}
              max={100}
              className="input"
              disabled={!form.chaosEnabled}
              value={form.chaosDropRate}
              onChange={event => updateForm('chaosDropRate', Number(event.target.value))}
            />
          </Field>
          <Field label={t('task.form.chaos.message')} className="md:col-span-2" hint={t('task.form.chaos.messageHint')}>
            <input
              className="input mono"
              disabled={!form.chaosEnabled}
              placeholder={t('task.form.chaosPlaceholder')}
              value={form.chaosMessage}
              onChange={event => updateForm('chaosMessage', event.target.value)}
            />
          </Field>
        </div>
      </Section>

      <Section title={t('task.form.connections.title')} note={t('task.form.connections.note')}>
        <ConnectionEditor
          connections={connections}
          setConnections={setConnections}
          onPickPublic={onPickPublic}
        />
      </Section>

      <Section title={t('task.form.preProcessors.title')} note={t('task.form.preProcessors.note')}>
        <ProcessorEditor
          processors={preProcessors}
          setProcessors={setPreProcessors}
          connections={connections}
          variables={variableNames} customFunctions={customFunctionDocs}
        />
      </Section>

      <Section title={t('task.form.postProcessors.title')} note={t('task.form.postProcessors.note')}>
        <ProcessorEditor
          processors={postProcessors}
          setProcessors={setPostProcessors}
          connections={connections}
          variables={variableNames} customFunctions={customFunctionDocs}
        />
      </Section>

      <Section title={t('task.form.script.title')} note={t('task.form.script.note')}>
        <ScriptEditor script={script} setScript={setScript} />
      </Section>

      <Section
        title={t('task.form.verify.title')}
        note={t('task.form.verify.note')}
        actions={
          <div className="flex gap-2">
            <button
              type="button"
              className="btn btn-xs"
              onClick={() =>
                setVerify(prev => [
                  ...prev,
                  isGRPC
                    ? { type: 'CONTAINS', expect: '', jsonpath: '' }
                    : { type: 'STATUS_CODE', expect: '200', jsonpath: '' },
                ])
              }
            >
              <IconPlus size={12} stroke={2} />
              {t('task.form.verify.addRule')}
            </button>
            <button
              type="button"
              className="btn btn-xs"
              onClick={() => setExtractors(prev => [...prev, { name: '', type: 'jsonpath', value: '' }])}
            >
              <IconPlus size={12} stroke={2} />
              {t('task.form.verify.addExtractor')}
            </button>
          </div>
        }
      >
        {verify.length === 0 && extractors.length === 0 ? (
          <p className="text-xs text-subtle">{t('task.form.verify.emptyHint')}</p>
        ) : null}

        <div className="flex flex-col gap-2">
          {verify.map((rule, index) => (
            <div className="rule-item" key={`verify-${index}`}>
              <button
                type="button"
                className="btn-remove"
                onClick={() => setVerify(prev => prev.filter((_, itemIndex) => itemIndex !== index))}
              >
                ×
              </button>
              <div className="rule-grid pr-8">
                <Field label={t('task.form.verify.type')}>
                  <Select
                    className="select"
                    value={rule.type}
                    onChange={event =>
                      setVerify(prev =>
                        prev.map((item, itemIndex) =>
                          itemIndex === index ? { ...item, type: event.target.value as VerifyType } : item,
                        ),
                      )
                    }
                  >
                    <option value="STATUS_CODE" disabled={isGRPC}>
                      {isGRPC ? t('task.form.verify.typeStatusGrpc') : t('task.form.verify.typeStatus')}
                    </option>
                    <option value="JSONPATH">{t('task.form.verify.typeJsonPath')}</option>
                    <option value="CONTAINS">{t('task.form.verify.typeContains')}</option>
                  </Select>
                </Field>
                {rule.type === 'JSONPATH' ? (
                  <Field label={t('task.form.verify.typeJsonPath')}>
                    <input
                      className="input mono"
                      placeholder="$.data.status"
                      value={rule.jsonpath}
                      onChange={event =>
                        setVerify(prev =>
                          prev.map((item, itemIndex) =>
                            itemIndex === index ? { ...item, jsonpath: event.target.value } : item,
                          ),
                        )
                      }
                    />
                  </Field>
                ) : null}
                <Field
                  label={
                    rule.type === 'STATUS_CODE'
                      ? t('task.form.verify.expectStatus')
                      : rule.type === 'JSONPATH'
                        ? t('task.form.verify.expectValue')
                        : t('task.form.verify.typeContains')
                  }
                >
                  <input
                    className="input mono"
                    placeholder={
                      rule.type === 'STATUS_CODE'
                        ? '200'
                        : rule.type === 'CONTAINS'
                          ? 'success'
                          : t('task.form.verify.expectValue')
                    }
                    value={rule.expect}
                    onChange={event =>
                      setVerify(prev =>
                        prev.map((item, itemIndex) =>
                          itemIndex === index ? { ...item, expect: event.target.value } : item,
                        ),
                      )
                    }
                  />
                </Field>
              </div>
            </div>
          ))}

          {extractors.map((extractor, index) => (
            <div className="rule-item" key={`extractor-${index}`}>
              <button
                type="button"
                className="btn-remove"
                onClick={() => setExtractors(prev => prev.filter((_, itemIndex) => itemIndex !== index))}
              >
                ×
              </button>
              <div className="rule-grid pr-8">
                <Field label={t('task.form.verify.varName')}>
                  <input
                    className="input mono"
                    placeholder="user_id"
                    value={extractor.name}
                    onChange={event =>
                      setExtractors(prev =>
                        prev.map((item, itemIndex) =>
                          itemIndex === index ? { ...item, name: event.target.value } : item,
                        ),
                      )
                    }
                  />
                </Field>
                <Field label={t('task.form.verify.extractorType')}>
                  <Select
                    className="select"
                    value={extractor.type}
                    onChange={event =>
                      setExtractors(prev =>
                        prev.map((item, itemIndex) =>
                          itemIndex === index
                            ? { ...item, type: event.target.value as ExtractorType }
                            : item,
                        ),
                      )
                    }
                  >
                    <option value="jsonpath">{t('task.form.verify.typeJsonPath')}</option>
                    <option value="regex">{t('task.form.verify.typeRegex')}</option>
                    <option value="header">{t('task.form.verify.typeHeader')}</option>
                  </Select>
                </Field>
                <Field
                  label={
                    extractor.type === 'jsonpath'
                      ? t('task.form.verify.typeJsonPath')
                      : extractor.type === 'regex'
                        ? t('task.form.verify.typeRegex')
                        : t('task.form.verify.headerName')
                  }
                  className="md:col-span-2"
                >
                  <input
                    className="input mono"
                    placeholder={
                      extractor.type === 'jsonpath'
                        ? '$.data.user_id'
                        : extractor.type === 'regex'
                          ? 'user_id=(\\d+)'
                          : 'X-Request-ID'
                    }
                    value={extractor.value}
                    onChange={event =>
                      setExtractors(prev =>
                        prev.map((item, itemIndex) =>
                          itemIndex === index ? { ...item, value: event.target.value } : item,
                        ),
                      )
                    }
                  />
                </Field>
              </div>
            </div>
          ))}
        </div>
      </Section>
    </>
  )
}

/** 新建压测模块：表单模式与配置模式共用一个提交入口 */
