import { Select } from '@/components/select'
import { useMemo, useState, type Dispatch, type ReactNode, type SetStateAction } from 'react'
import { IconPlus } from '@tabler/icons-react'
import { toast } from 'sonner'
import { api, errorText, type DataSource, type GRPCProbeResult } from '@/lib/api'
import { ConfigEditor, type ConfigLanguage } from '@/components/code-editor'
import { FunctionPalette } from '@/components/function-palette'
import { TemplateInput, TemplateTextarea } from '@/components/template-input'
import { Field } from '@/components/ui'
import { CustomFunctionEditor } from '@/components/custom-function-editor'
import { Mode, VerifyType, ExtractorType, ProcessorKind, ProcessorMode, ErrorPolicy, FormState, HeaderRow, VariableRow, CustomFunctionRow, VerifyRule, Extractor, ConnectionDraft, ProcessorDraft, PROCESSOR_KIND_LABEL, PROCESSOR_KIND_HINT, ScriptEngine, ScriptDraft, SCRIPT_ENGINES, SCRIPT_ENGINE_LABEL, DEFAULT_SCRIPT, PROTOCOLS, METHODS, DEFAULT_FORM, DEFAULT_CONFIG, YAML_DUMP_OPTIONS, splitList, draftId, newConnectionDraft, draftFromDataSource, newProcessorDraft, buildConnections, buildProcessors, checkProcessors, buildConfig, buildScript, parseEnvLines, checkScript } from '../hooks/create-task-config'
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
  const updateForm = <K extends keyof FormState>(key: K, value: FormState[K]) => {
    setForm(prev => ({ ...prev, [key]: value }))
  }

  const isGRPC = form.protocol === 'grpc'
  const isKafka = form.protocol === 'kafka'
  const isRedis = form.protocol === 'redis'
  const isWebSocket = form.protocol === 'websocket'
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
      ? '双向流'
      : grpcMethodInfo.client_streaming
        ? '客户端流'
        : grpcMethodInfo.server_streaming
          ? '服务端流'
          : '一元调用'
  const grpcStreaming = Boolean(
    grpcMethodInfo && (grpcMethodInfo.client_streaming || grpcMethodInfo.server_streaming),
  )

  /** 连通性测试：确认端口、反射与可选 service/method */
  const runProbe = async () => {
    if (!form.url.trim()) {
      toast.error('请先填写 gRPC 地址')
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
        toast.error(result.error || '目标不可达')
        return
      }
      if (!result.reflection) {
        toast.warning('端口可达，但服务未开启反射')
        return
      }
      toast.success(`连通正常：${result.services.length} 个服务`)
      // 首次探测直接带上第一个服务与方法，少两次手填
      if (!form.grpcService && result.services.length > 0) {
        const service = result.services[0]
        updateForm('grpcService', service.name)
        if (!form.grpcMethod && service.methods.length > 0) {
          updateForm('grpcMethod', service.methods[0].name)
        }
      }
    } catch (error) {
      toast.error(`探测失败：${errorText(error)}`)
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
            ? 'gRPC 目标'
            : isKafka
              ? 'Kafka 目标'
              : isRedis
                ? 'Redis 目标'
                : isWebSocket
                  ? 'WebSocket 目标'
                  : '请求目标'
        }
        note={
          isGRPC
            ? '填 host:port；先连通性测试可直接选服务与方法'
            : isKafka
              ? '每条请求发一条 Kafka 消息：body 是消息值，key 是分区键'
              : isRedis
                ? '每条请求执行一条 Redis 命令：command 为整行命令，args 为追加参数'
                : isWebSocket
                  ? '每条请求复用连接发送一条文本消息并读取一条响应；握手与读超时取下方「超时时间」'
                  : 'URL 与路径会拼接为最终请求地址；HTTPS 直接使用 https:// 地址即可'
        }
        actions={
          isGRPC ? (
            <button type="button" className="btn btn-xs" disabled={probing} onClick={runProbe}>
              {probing ? '探测中…' : '连通性测试'}
            </button>
          ) : undefined
        }
      >
        <div className="grid grid-cols-1 gap-3.5 md:grid-cols-2">
          <Field label="协议" required>
            <Select
              className="select"
              value={form.protocol}
              onChange={event => {
                const next = event.target.value
                updateForm('protocol', next)
                // 切到 WebSocket 时同步 URL scheme，避免把 https:// 地址直接拿去拨号
                if (next === 'websocket' && /^https?:\/\//i.test(form.url.trim())) {
                  updateForm('url', form.url.trim().replace(/^https:/i, 'wss:').replace(/^http:/i, 'ws:'))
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
            </Select>
          </Field>

          {isGRPC ? (
            <>
              <Field label="gRPC 地址" required className="md:col-span-2" hint="host:port，如 127.0.0.1:50051">
                <TemplateInput
                  value={form.url}
                  variables={variableNames} customFunctions={customFunctionDocs}
                  placeholder="127.0.0.1:50051"
                  onChange={value => updateForm('url', value)}
                />
              </Field>
              <Field
                label="服务名"
                required
                hint={
                  grpcServices.length > 0
                    ? '来自反射探测结果；也可手动输入'
                    : '开启反射时点「连通性测试」可直接下拉选择'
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
                    <option value="">请选择服务</option>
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
                    {grpcManual ? '使用探测结果' : '手动输入'}
                  </button>
                ) : null}
              </Field>
              <Field label="方法名" required hint="不含服务名，如 SayHello">
                {grpcMethods.length > 0 && !grpcManual ? (
                  <Select
                    className="select mono"
                    value={form.grpcMethod}
                    onChange={event => updateForm('grpcMethod', event.target.value)}
                  >
                    <option value="">请选择方法</option>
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
              <Field label="反射模式" hint="服务注册 reflection 时可免 proto 文件">
                <Select
                  className="select"
                  value={form.grpcReflection ? 'on' : 'off'}
                  onChange={event => updateForm('grpcReflection', event.target.value === 'on')}
                >
                  <option value="on">开启（推荐）</option>
                  <option value="off">关闭</option>
                </Select>
              </Field>
              <Field label="proto 文件" hint="关闭反射时必填；相对路径按配置所在目录解析">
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
                  <option value="off">关闭（明文）</option>
                  <option value="on">开启</option>
                </Select>
              </Field>
              <Field label="证书校验">
                <Select
                  className="select"
                  value={form.grpcInsecure ? 'insecure' : 'strict'}
                  disabled={!form.grpcTLS}
                  onChange={event => updateForm('grpcInsecure', event.target.value === 'insecure')}
                >
                  <option value="strict">严格校验</option>
                  <option value="insecure">跳过校验（测试环境）</option>
                </Select>
              </Field>
              <Field
                label="编解码"
                hint={
                  form.grpcCodec === 'binary'
                    ? '请求体填 base64 的 protobuf 字节；响应按 base64 展示'
                    : '按 proto 消息结构收发 JSON（protojson）'
                }
              >
                <Select
                  className="select"
                  value={form.grpcCodec}
                  onChange={event =>
                    updateForm('grpcCodec', event.target.value === 'binary' ? 'binary' : 'json')
                  }
                >
                  <option value="json">JSON（protojson）</option>
                  <option value="binary">Binary（base64 线格式）</option>
                </Select>
              </Field>
              <Field
                label="流式消息数"
                hint={
                  grpcStreaming
                    ? `${grpcStreamKind}：客户端流为发送条数，服务端流为最多保留的响应数`
                    : '方法的调用类型由探测结果决定；一元调用填了也不会生效'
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
              <Field label="发送间隔（毫秒）" hint="客户端流连发时的间隔，0 表示不等待">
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
                    <span>TCP {probe.tcp_latency_ms}ms · {probe.reachable ? '可达' : '不可达'}</span>
                    <span>
                      反射 {probe.reflection ? `可用 · ${probe.reflection_latency_ms}ms` : '不可用'}
                    </span>
                    {probe.reflection ? <span>{probe.services.length} 个服务</span> : null}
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
                label="Broker 地址"
                required
                className="md:col-span-2"
                hint="多个用逗号分隔，如 127.0.0.1:9092,127.0.0.1:9093"
              >
                <input
                  className="input mono"
                  value={form.kafkaBrokers}
                  placeholder="127.0.0.1:9092"
                  onChange={event => updateForm('kafkaBrokers', event.target.value)}
                />
              </Field>
              <Field label="Topic" required hint="apis[].topic 可覆盖">
                <TemplateInput
                  value={form.kafkaTopic}
                  variables={variableNames} customFunctions={customFunctionDocs}
                  placeholder="stream.facts.direct"
                  onChange={value => updateForm('kafkaTopic', value)}
                />
              </Field>
              <Field label="分区键（Key）" hint="同 key 稳定落同一分区；支持 {{.变量}} 与 {{函数}}">
                <TemplateInput
                  value={form.kafkaKey}
                  variables={variableNames} customFunctions={customFunctionDocs}
                  placeholder="{{.account_id}}|{{.chat_ref}}"
                  onChange={value => updateForm('kafkaKey', value)}
                />
              </Field>
              <Field
                label="消息编码"
                hint={
                  form.kafkaCodec === 'protobuf'
                    ? '请求体按 protojson 写 JSON，客户端序列化为 protobuf 二进制'
                    : '请求体原样作为消息值（JSON / 文本）'
                }
              >
                <Select
                  className="select"
                  value={form.kafkaCodec}
                  onChange={event =>
                    updateForm('kafkaCodec', event.target.value === 'protobuf' ? 'protobuf' : 'raw')
                  }
                >
                  <option value="raw">raw（原样字节）</option>
                  <option value="protobuf">protobuf（JSON → 二进制）</option>
                </Select>
              </Field>
              <Field label="压缩算法">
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
              <Field label="写入确认（Acks）" hint="leader / none 会自动关闭幂等生产者">
                <Select
                  className="select"
                  value={form.kafkaAcks}
                  onChange={event => updateForm('kafkaAcks', event.target.value)}
                >
                  <option value="all">all（全部 ISR）</option>
                  <option value="leader">leader</option>
                  <option value="none">none</option>
                </Select>
              </Field>
              {form.kafkaCodec === 'protobuf' ? (
                <>
                  <Field label="proto 文件" required hint="相对路径按配置所在目录解析">
                    <input
                      className="input mono"
                      value={form.kafkaProtoFile}
                      placeholder="proto/demo.proto"
                      onChange={event => updateForm('kafkaProtoFile', event.target.value)}
                    />
                  </Field>
                  <Field label="消息类型" required hint="支持全名或短名，如 demo.Event">
                    <input
                      className="input mono"
                      value={form.kafkaMessageType}
                      placeholder="demo.Event"
                      onChange={event => updateForm('kafkaMessageType', event.target.value)}
                    />
                  </Field>
                </>
              ) : null}
              <Field label="热点倾斜比例" hint="0-1，如 0.2 表示 20% 流量打热点键">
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
              <Field label="热点分区键" hint="多个用逗号分隔，按轮转均匀命中">
                <input
                  className="input mono"
                  value={form.kafkaHotKeys}
                  placeholder="hot-1,hot-2,hot-3"
                  onChange={event => updateForm('kafkaHotKeys', event.target.value)}
                />
              </Field>
              <Field
                label="Topic 白名单"
                className="md:col-span-2"
                hint="非空时只允许发往这些 topic，防止误灌生产 topic"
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
              <Field label="Redis 地址" required hint="host:port，如 127.0.0.1:6379">
                <input
                  className="input mono"
                  value={form.redisAddr}
                  placeholder="127.0.0.1:6379"
                  onChange={event => updateForm('redisAddr', event.target.value)}
                />
              </Field>
              <Field label="库序号（DB）">
                <input
                  type="number"
                  min={0}
                  className="input"
                  value={form.redisDB}
                  onChange={event => updateForm('redisDB', Number(event.target.value))}
                />
              </Field>
              <Field label="用户名" hint="ACL 用户名，可选">
                <input
                  className="input mono"
                  value={form.redisUsername}
                  onChange={event => updateForm('redisUsername', event.target.value)}
                />
              </Field>
              <Field label="密码" hint="支持 ${ENV} 引用环境变量">
                <input
                  type="password"
                  className="input mono"
                  value={form.redisPassword}
                  onChange={event => updateForm('redisPassword', event.target.value)}
                />
              </Field>
              <Field label="连接池上限" hint="并发高时连接池要跟上，避免每请求新建连接">
                <input
                  type="number"
                  min={0}
                  className="input"
                  value={form.redisPoolSize}
                  onChange={event => updateForm('redisPoolSize', Number(event.target.value))}
                />
              </Field>
              <Field
                label="命令（Command）"
                required
                className="md:col-span-2"
                hint="整行命令，支持引号包裹；支持 {{.变量}} 与 {{函数}}"
              >
                <TemplateInput
                  value={form.redisCommand}
                  variables={variableNames} customFunctions={customFunctionDocs}
                  placeholder="SET session:{{randomInt 1 100000}} {{randomUUID}} EX 60"
                  onChange={value => updateForm('redisCommand', value)}
                />
              </Field>
              <Field
                label="追加参数（Args）"
                className="md:col-span-2"
                hint="每行一个参数，逐项渲染并拼在命令后，参数内空格不会被拆开"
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
          ) : isWebSocket ? (
            <>
              <Field
                label="WebSocket 地址"
                required
                className="md:col-span-2"
                hint="需以 ws:// 或 wss:// 开头；填 http:// / https:// 会自动转换"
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
              <Field label="请求方法" required>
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
              <Field label="目标 URL" required className="md:col-span-2" hint="输入 {{ 可补全变量与函数">
                <TemplateInput
                  value={form.url}
                  variables={variableNames} customFunctions={customFunctionDocs}
                  placeholder="https://api.example.com"
                  onChange={value => updateForm('url', value)}
                />
              </Field>
              <Field label="请求路径" className="md:col-span-2">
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

      <Section title="负载参数" note="并发与请求数决定压测强度">
        <div className="grid grid-cols-1 gap-3.5 md:grid-cols-3">
          <Field label="并发数" required>
            <input
              type="number"
              min={1}
              className="input"
              value={form.concurrency}
              onChange={event => updateForm('concurrency', Number(event.target.value))}
            />
          </Field>
          <Field label="每并发请求数" required hint="持续时长 > 0 时本项不生效">
            <input
              type="number"
              min={1}
              className="input"
              value={form.requests}
              onChange={event => updateForm('requests', Number(event.target.value))}
            />
          </Field>
          <Field label="持续时间（秒）" hint="填 0 按每并发请求数执行；> 0 时按时长压测">
            <input
              type="number"
              min={0}
              className="input"
              value={form.duration}
              onChange={event => updateForm('duration', Number(event.target.value))}
            />
          </Field>
          <Field label="超时时间（秒）">
            <input
              type="number"
              min={1}
              className="input"
              value={form.timeout}
              onChange={event => updateForm('timeout', Number(event.target.value))}
            />
          </Field>
          <Field label="渐进启动（秒）" hint="逐步增加并发，避免瞬时冲击">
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
        title="静态变量（常量）"
        note="定义一次到处复用：在任意输入框写 {{.变量名}} 引用；值支持 {{randomInt 1 100}} 等函数，加载配置时求值"
        actions={
          <div className="flex flex-wrap gap-2">
            <button
              type="button"
              className="btn btn-xs"
              onClick={() => addVariableExample('token', '{{randomUUID}}')}
            >
              + 示例 token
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
              一键生成测试数据
            </button>
            <button
              type="button"
              className="btn btn-xs"
              onClick={() => setVariables(prev => [...prev, { key: '', value: '' }])}
            >
              <IconPlus size={12} stroke={2} />
              添加变量
            </button>
          </div>
        }
      >
        {variables.length === 0 ? (
          <p className="text-xs text-subtle">
            还没有静态变量。常量和随机数据可以先在这里定义，再在 URL / Header / Body 里用{' '}
            <code className="mono">{'{{.名称}}'}</code> 引用
          </p>
        ) : (
          <div className="flex flex-col gap-2">
            {variables.map((row, index) => (
              <div className="key-value-item" key={index}>
                <input
                  className="input mono"
                  placeholder="变量名，如 token"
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
                  placeholder="值，如 {{randomUUID}} 或固定值"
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
        title="自定义函数"
        note="支持模板表达式与 JS / Lua / Go / Python 脚本，写好后在任意输入框直接调用：{{函数名 参数}}"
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

      {isRedis ? null : (
      <Section
        title={
          isGRPC
            ? 'Metadata 与请求体'
            : isKafka
              ? '消息头与消息体'
              : isWebSocket
                ? '请求头与消息体'
                : '请求内容'
        }
        actions={
          <button
            type="button"
            className="btn btn-xs"
            onClick={() => setHeaders(prev => [...prev, { key: '', value: '' }])}
          >
            <IconPlus size={12} stroke={2} />
            {isGRPC ? '添加 Metadata' : isKafka ? '添加消息头' : '添加请求头'}
          </button>
        }
      >
        <div className="flex flex-col gap-2">
          {headers.map((header, index) => (
            <div className="key-value-item" key={index}>
              <input
                className="input mono"
                placeholder={
                  isGRPC ? 'Metadata 键，如 authorization' : isKafka ? '消息头键，如 X-Trace' : 'Header 名称'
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
                    ? 'Metadata 值，如 Bearer {{.token}}'
                    : isKafka
                      ? '消息头值，如 {{randomUUID}}'
                      : 'Header 值，支持 {{.token}}'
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
                ? '请求消息（base64 protobuf）'
                : '请求消息（JSON）'
              : isKafka
                ? form.kafkaCodec === 'protobuf'
                  ? '消息体（JSON，转 protobuf）'
                  : '消息体（消息值）'
                : isWebSocket
                  ? '发送消息（文本帧）'
                  : '请求体（Body）'
          }
          className="mt-3"
          hint={
            isGRPC
              ? form.grpcCodec === 'binary'
                ? '填 base64 编码后的 protobuf 字节；留空表示空消息'
                : grpcStreaming
                  ? '可填 JSON 数组，每个元素一帧；填单个对象时按「流式消息数」重复发送'
                  : '按 proto 消息结构填 JSON，如 {"name":"demo"}'
              : isKafka
                ? form.kafkaCodec === 'protobuf'
                  ? '按 proto 消息结构填 JSON，客户端序列化为 protobuf 二进制'
                  : '作为 Kafka 消息值原样发送，支持 {{.变量}} 与 {{函数}}'
                : isWebSocket
                  ? '每条请求发送一帧文本消息，随后读取一帧响应；支持 {{.变量}} 与 {{函数}}'
                  : '支持 {{.变量}} 与 {{函数}}，例如 {{randomUUID}}'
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
        title="混沌注入"
        note="在压测侧模拟延迟与故障，验证下游容错；概率按每条请求独立计算"
        actions={
          <label className="flex items-center gap-2 text-xs text-subtle">
            <input
              type="checkbox"
              checked={form.chaosEnabled}
              onChange={event => updateForm('chaosEnabled', event.target.checked)}
            />
            启用
          </label>
        }
      >
        <div className="grid grid-cols-1 gap-3.5 md:grid-cols-3">
          <Field label="注入延迟（ms）" hint="每条请求发出前等待">
            <input
              type="number"
              min={0}
              className="input"
              disabled={!form.chaosEnabled}
              value={form.chaosLatency}
              onChange={event => updateForm('chaosLatency', Number(event.target.value))}
            />
          </Field>
          <Field label="延迟抖动（ms）" hint="在 ±抖动范围内随机">
            <input
              type="number"
              min={0}
              className="input"
              disabled={!form.chaosEnabled}
              value={form.chaosJitter}
              onChange={event => updateForm('chaosJitter', Number(event.target.value))}
            />
          </Field>
          <Field label="错误率（%）" hint="按概率返回 500 并记为失败">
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
          <Field label="断连率（%）" hint="按概率直接断开，模拟网络故障">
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
          <Field label="错误文案" className="md:col-span-2" hint="留空使用内置文案">
            <input
              className="input mono"
              disabled={!form.chaosEnabled}
              placeholder="chaos: 注入错误响应"
              value={form.chaosMessage}
              onChange={event => updateForm('chaosMessage', event.target.value)}
            />
          </Field>
        </div>
      </Section>

      <Section title="数据源连接" note="处理器按名字引用，密码支持 ${ENV} 环境变量">
        <ConnectionEditor
          connections={connections}
          setConnections={setConnections}
          onPickPublic={onPickPublic}
        />
      </Section>

      <Section title="前置处理器" note="请求发出前执行：查表 / 查 Redis / 查 Kafka，结果直接变成变量">
        <ProcessorEditor
          processors={preProcessors}
          setProcessors={setPreProcessors}
          connections={connections}
          variables={variableNames} customFunctions={customFunctionDocs}
        />
      </Section>

      <Section title="后置处理器" note="响应返回后执行：写库 / 回写缓存 / 发消息，可用 {{.response_body}}">
        <ProcessorEditor
          processors={postProcessors}
          setProcessors={setPostProcessors}
          connections={connections}
          variables={variableNames} customFunctions={customFunctionDocs}
        />
      </Section>

      <Section title="脚本钩子" note="请求前按真实请求体算值，响应后改写变量；内置函数与模板函数同集">
        <ScriptEditor script={script} setScript={setScript} />
      </Section>

      <Section
        title="断言与变量提取"
        note="断言失败计入失败请求；提取结果可作为后续请求变量"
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
              添加断言
            </button>
            <button
              type="button"
              className="btn btn-xs"
              onClick={() => setExtractors(prev => [...prev, { name: '', type: 'jsonpath', value: '' }])}
            >
              <IconPlus size={12} stroke={2} />
              添加提取器
            </button>
          </div>
        }
      >
        {verify.length === 0 && extractors.length === 0 ? (
          <p className="text-xs text-subtle">未配置断言与提取器，默认按响应状态码判定请求成功</p>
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
                <Field label="断言类型">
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
                      {isGRPC ? '状态码（gRPC 无状态码）' : '状态码'}
                    </option>
                    <option value="JSONPATH">JSON 路径</option>
                    <option value="CONTAINS">包含文本</option>
                  </Select>
                </Field>
                {rule.type === 'JSONPATH' ? (
                  <Field label="JSON 路径">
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
                <Field label={rule.type === 'STATUS_CODE' ? '期望状态码' : rule.type === 'JSONPATH' ? '期望值' : '包含文本'}>
                  <input
                    className="input mono"
                    placeholder={rule.type === 'STATUS_CODE' ? '200' : rule.type === 'CONTAINS' ? 'success' : '期望值'}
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
                <Field label="变量名称">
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
                <Field label="提取方式">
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
                    <option value="jsonpath">JSON 路径</option>
                    <option value="regex">正则表达式</option>
                    <option value="header">响应头</option>
                  </Select>
                </Field>
                <Field
                  label={
                    extractor.type === 'jsonpath'
                      ? 'JSON 路径'
                      : extractor.type === 'regex'
                        ? '正则表达式'
                        : '响应头名称'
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
