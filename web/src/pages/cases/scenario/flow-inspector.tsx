/**
 * 右侧检查器：按节点类型生成类型化表单 + 单步试跑 + 连线条件
 *
 * 节点通用字段（条件、超时、重试、思考时间）与类型专属配置分区展示；
 * 每个输入改动立即回写父级 Flow IR，保存时由 normalizeFlow 统一同步 edges/depends_on。
 *
 * [EN] Right-hand inspector with typed node forms, edge condition editor and node debug panel.
 */
import { Select } from '@/components/select'
import { useMemo } from 'react'
import clsx from 'clsx'
import { IconCopy, IconEye, IconEyeOff, IconInfoCircle, IconTrash } from '@tabler/icons-react'
import { Field } from '@/components/ui'
import { TemplateInput, TemplateTextarea } from '@/components/template-input'
import type {
  V1Flow,
  V1FlowEdge,
  V1FlowExtractorConfig,
  V1FlowGRPCRequestConfig,
  V1FlowIssue,
  V1FlowNode,
  V1FlowRequestConfig,
  V1FlowWSSessionConfig,
} from '@/lib/api/business'
import { NODE_TYPE, metaOf } from './node-catalog'
import {
  ChaosFields,
  EditorSection,
  ExtractorsEditor,
  ExtractorFields,
  ProcessorsEditor,
  RecordEditor,
  ScriptFields,
  StringListEditor,
  ThinkTimeEditor,
  VariablesEditor,
  VerifyEditor,
} from './flow-fields'
import { FlowDebugPanel } from './flow-debug-panel'

export interface FlowInspectorProps {
  caseId: string
  flow: V1Flow
  node: V1FlowNode | null
  edge: V1FlowEdge | null
  issues: V1FlowIssue[]
  onChangeNode: (next: V1FlowNode) => void
  onDeleteNode: (id: string) => void
  onDuplicateNode: (id: string) => void
  onToggleNode: (id: string) => void
  onChangeEdge: (edge: V1FlowEdge) => void
  onDeleteEdge: (edge: V1FlowEdge) => void
  onMergeVariables: (record: Record<string, string>) => void
  onSelectNode: (id: string | null) => void
}

/** 可插入的变量候选：流程变量 + 所有提取器产出的变量名 */
function collectVariableNames(flow: V1Flow): string[] {
  const names = new Set<string>()
  for (const variable of flow.variables ?? []) {
    if (variable?.name) names.add(variable.name)
  }
  for (const node of flow.nodes ?? []) {
    for (const request of [node?.http, node?.grpc?.request, node?.ws?.request, node?.kafka, node?.redis]) {
      for (const extractor of request?.extractors ?? []) {
        if (extractor?.name) names.add(extractor.name)
      }
      for (const processor of [...(request?.pre_processors ?? []), ...(request?.post_processors ?? [])]) {
        if (processor?.output) names.add(processor.output)
      }
    }
    if (node?.extract?.name) names.add(node.extract.name)
  }
  return [...names]
}

function IssuesList({
  issues,
  onSelectNode,
}: {
  issues: V1FlowIssue[]
  onSelectNode: (id: string | null) => void
}) {
  if (issues.length === 0) return null
  return (
    <div className="flex flex-col gap-1.5">
      {issues.map((issue, index) => (
        <button
          key={index}
          type="button"
          className={clsx(
            'flex items-start gap-1.5 rounded-[8px] border border-border px-2.5 py-2 text-left text-[11px]',
            issue.node_id ? 'hover:bg-muted' : 'cursor-default',
          )}
          onClick={() => issue.node_id && onSelectNode(issue.node_id)}
        >
          <span className="text-danger">!</span>
          <span className="min-w-0 flex-1">
            {issue.node_id ? (
              <code className="mr-1 rounded bg-muted px-1 font-mono text-[10px]">{issue.node_id}</code>
            ) : null}
            {issue.message}
          </span>
        </button>
      ))}
    </div>
  )
}

function NodeInspector({
  caseId,
  flow,
  node,
  issues,
  onChangeNode,
  onDeleteNode,
  onDuplicateNode,
  onToggleNode,
  onMergeVariables,
}: {
  caseId: string
  flow: V1Flow
  node: V1FlowNode
  issues: V1FlowIssue[]
  onChangeNode: (next: V1FlowNode) => void
  onDeleteNode: (id: string) => void
  onDuplicateNode: (id: string) => void
  onToggleNode: (id: string) => void
  onMergeVariables: (record: Record<string, string>) => void
}) {
  const meta = metaOf(node.type)
  const Icon = meta.icon
  const Patch = (part: Partial<V1FlowNode>) => onChangeNode({ ...node, ...part })
  const variables = useMemo(() => collectVariableNames(flow), [flow])
  const disabled = node.enabled === false
  const nodeIssues = issues.filter(
    issue => issue.node_id === node.id || issue.node_id?.endsWith(`/${node.id}`),
  )
  const upstream = (flow.edges ?? [])
    .filter(edge => edge?.to === node.id)
    .map(edge => edge.from)
    .filter((id): id is string => Boolean(id))

  const renderConfig = () => {
    switch (node.type) {
      case NODE_TYPE.HTTP_REQUEST: {
        const http: V1FlowRequestConfig = node.http ?? {}
        const patchHttp = (part: Partial<V1FlowRequestConfig>) => Patch({ http: { ...http, ...part } })
        return (
          <>
            <EditorSection title="请求" hint="host + path 或完整 url 二选一；变量用 {{.name}} 引用">
              <div className="grid grid-cols-[92px_1fr] gap-2">
                <Field label="方法">
                  <Select
                    className="input h-8"
                    value={http.method || 'GET'}
                    onChange={event => patchHttp({ method: event.target.value })}
                  >
                    {['GET', 'POST', 'PUT', 'PATCH', 'DELETE', 'HEAD', 'OPTIONS'].map(method => (
                      <option key={method} value={method}>
                        {method}
                      </option>
                    ))}
                  </Select>
                </Field>
                <Field label="Path">
                  <TemplateInput
                    value={http.path ?? ''}
                    onChange={next => patchHttp({ path: next })}
                    placeholder="/api/login"
                    variables={variables}
                    mono
                  />
                </Field>
              </div>
              <div className="grid grid-cols-2 gap-2">
                <Field label="Host">
                  <TemplateInput
                    value={http.host ?? ''}
                    onChange={next => patchHttp({ host: next })}
                    placeholder="留空沿用全局 host"
                    variables={variables}
                    mono
                  />
                </Field>
                <Field label="完整 URL">
                  <TemplateInput
                    value={http.url ?? ''}
                    onChange={next => patchHttp({ url: next })}
                    placeholder="填了则忽略 host/path"
                    variables={variables}
                    mono
                  />
                </Field>
              </div>
              <Field label="请求头">
                <RecordEditor
                  value={http.headers}
                  onChange={headers => patchHttp({ headers })}
                  keyPlaceholder="Header 名"
                  valuePlaceholder="值，支持 {{.token}}"
                  emptyHint="无自定义请求头"
                />
              </Field>
              <Field label="请求体">
                <TemplateTextarea
                  value={http.body ?? ''}
                  onChange={next => patchHttp({ body: next })}
                  placeholder='{"username":"demo"}'
                  variables={variables}
                  rows={4}
                  mono
                />
              </Field>
              <div className="grid grid-cols-3 gap-2">
                <Field label="权重">
                  <input
                    className="input h-8"
                    type="number"
                    min={0}
                    value={http.weight ?? 0}
                    title="按权重随机选择该接口"
                    onChange={event => patchHttp({ weight: Number(event.target.value) || 0 })}
                  />
                </Field>
                <Field label="重复次数">
                  <input
                    className="input h-8"
                    type="number"
                    min={0}
                    value={http.repeat ?? 0}
                    title="单节点自身重复次数（与循环块相乘）"
                    onChange={event => patchHttp({ repeat: Number(event.target.value) || 0 })}
                  />
                </Field>
                <Field label="仅一次">
                  <label className="flex h-8 items-center gap-2 text-xs text-muted-fg">
                    <input
                      type="checkbox"
                      className="size-3.5 accent-[var(--primary)]"
                      checked={http.once ?? false}
                      onChange={event => patchHttp({ once: event.target.checked })}
                    />
                    每 VU 只跑一次
                  </label>
                </Field>
              </div>
              <div className="grid grid-cols-[1fr_96px] gap-2">
                <Field label="引用接口定义" hint="填写定义名后，定义更新可在用例里同步">
                  <TemplateInput
                    value={http.ref ?? ''}
                    onChange={next => patchHttp({ ref: next })}
                    placeholder="留空表示自定义接口"
                    variables={variables}
                    mono
                  />
                </Field>
                <Field label="定义版本">
                  <input
                    className="input h-8"
                    type="number"
                    min={0}
                    value={http.ref_version ?? 0}
                    onChange={event => patchHttp({ ref_version: Number(event.target.value) || 0 })}
                  />
                </Field>
              </div>
            </EditorSection>

            <EditorSection title="断言" hint="响应状态码、JSONPath、响应头、耗时、大小等逐条校验">
              <VerifyEditor rules={http.verify} onChange={verify => patchHttp({ verify })} />
            </EditorSection>

            <EditorSection title="提取器" hint="从本次响应提取变量，供后续节点引用">
              <ExtractorsEditor
                extractors={http.extractors}
                onChange={extractors => patchHttp({ extractors })}
                variables={variables}
              />
            </EditorSection>

            <EditorSection title="前置处理器" hint="发请求前从 SQL / Redis / Kafka 读取数据">
              <ProcessorsEditor
                processors={http.pre_processors}
                onChange={pre_processors => patchHttp({ pre_processors })}
                variables={variables}
              />
            </EditorSection>

            <EditorSection title="后置处理器" hint="收到响应后写入数据库 / 缓存 / 消息队列">
              <ProcessorsEditor
                processors={http.post_processors}
                onChange={post_processors => patchHttp({ post_processors })}
                variables={variables}
              />
            </EditorSection>

            <EditorSection title="脚本钩子" hint="请求前 / 响应后执行脚本；也可以挂独立 SCRIPT 节点">
              <ScriptFields
                value={http.script ?? {}}
                onChange={script => patchHttp({ script })}
                variables={variables}
              />
            </EditorSection>
          </>
        )
      }
      case NODE_TYPE.GRPC_REQUEST: {
        const grpc: V1FlowGRPCRequestConfig = node.grpc ?? {}
        const patchGrpc = (part: Partial<V1FlowGRPCRequestConfig>) =>
          Patch({ grpc: { ...grpc, ...part } })
        const request = grpc.request ?? {}
        const patchRequest = (part: Partial<V1FlowRequestConfig>) =>
          patchGrpc({ request: { ...request, ...part } })
        const tls = grpc.tls ?? {}
        const stream = grpc.stream ?? {}
        return (
          <>
            <EditorSection title="gRPC 调用">
              <Field label="目标地址" hint="host:port 或 grpc://host:port；留空沿用全局 Host">
                <TemplateInput
                  value={request.url ?? ''}
                  onChange={next => patchRequest({ url: next })}
                  placeholder="127.0.0.1:50051"
                  variables={variables}
                  mono
                />
              </Field>
              <div className="grid grid-cols-2 gap-2">
                <Field label="服务名">
                  <TemplateInput
                    value={grpc.service ?? ''}
                    onChange={next => patchGrpc({ service: next })}
                    placeholder="demo.OrderService"
                    variables={variables}
                    mono
                  />
                </Field>
                <Field label="方法名">
                  <TemplateInput
                    value={grpc.method ?? ''}
                    onChange={next => patchGrpc({ method: next })}
                    placeholder="GetOrder"
                    variables={variables}
                    mono
                  />
                </Field>
                <Field label="Proto 文件">
                  <input
                    className="input h-8 font-mono text-[11px]"
                    value={grpc.proto_file ?? ''}
                    placeholder="相对路径，可留空用反射"
                    onChange={event => patchGrpc({ proto_file: event.target.value })}
                  />
                </Field>
                <Field label="编解码">
                  <Select
                    className="input h-8"
                    value={grpc.codec || 'json'}
                    onChange={event => patchGrpc({ codec: event.target.value })}
                  >
                    <option value="json">json</option>
                    <option value="binary">binary</option>
                  </Select>
                </Field>
              </div>
              <label className="flex items-center gap-2 text-xs text-muted-fg">
                <input
                  type="checkbox"
                  className="size-3.5 accent-[var(--primary)]"
                  checked={grpc.use_reflection ?? false}
                  onChange={event => patchGrpc({ use_reflection: event.target.checked })}
                />
                使用服务端反射（无需 proto 文件）
              </label>
              <Field label="Metadata">
                <RecordEditor
                  value={grpc.metadata}
                  onChange={metadata => patchGrpc({ metadata })}
                  keyPlaceholder="metadata key"
                  valuePlaceholder="值"
                  emptyHint="无 metadata"
                />
              </Field>
              <Field label="消息体">
                <TemplateTextarea
                  value={request.body ?? ''}
                  onChange={next => patchRequest({ body: next })}
                  placeholder='{"id":1}'
                  variables={variables}
                  rows={3}
                  mono
                />
              </Field>
              <Field label="请求头 / 元数据">
                <RecordEditor
                  value={request.headers}
                  onChange={headers => patchRequest({ headers })}
                  emptyHint="无请求头"
                />
              </Field>
            </EditorSection>
            <EditorSection title="流式调用">
              <div className="grid grid-cols-2 gap-2">
                <Field label="消息条数">
                  <input
                    className="input h-8"
                    type="number"
                    min={0}
                    value={stream.messages ?? 0}
                    onChange={event =>
                      patchGrpc({ stream: { ...stream, messages: Number(event.target.value) || 0 } })
                    }
                  />
                </Field>
                <Field label="消息间隔">
                  <input
                    className="input h-8 font-mono text-[11px]"
                    value={stream.interval ?? ''}
                    placeholder="例如 100ms"
                    onChange={event => patchGrpc({ stream: { ...stream, interval: event.target.value } })}
                  />
                </Field>
              </div>
            </EditorSection>
            <EditorSection title="TLS">
              <label className="flex items-center gap-2 text-xs text-muted-fg">
                <input
                  type="checkbox"
                  className="size-3.5 accent-[var(--primary)]"
                  checked={tls.enabled ?? false}
                  onChange={event => patchGrpc({ tls: { ...tls, enabled: event.target.checked } })}
                />
                启用 TLS
              </label>
              <div className="grid grid-cols-2 gap-2">
                <Field label="客户端证书">
                  <input
                    className="input h-8 font-mono text-[11px]"
                    value={tls.cert_file ?? ''}
                    onChange={event => patchGrpc({ tls: { ...tls, cert_file: event.target.value } })}
                  />
                </Field>
                <Field label="客户端私钥">
                  <input
                    className="input h-8 font-mono text-[11px]"
                    value={tls.key_file ?? ''}
                    onChange={event => patchGrpc({ tls: { ...tls, key_file: event.target.value } })}
                  />
                </Field>
                <Field label="CA 证书">
                  <input
                    className="input h-8 font-mono text-[11px]"
                    value={tls.ca_file ?? ''}
                    onChange={event => patchGrpc({ tls: { ...tls, ca_file: event.target.value } })}
                  />
                </Field>
                <Field label="跳过校验">
                  <label className="flex h-8 items-center gap-2 text-xs text-muted-fg">
                    <input
                      type="checkbox"
                      className="size-3.5 accent-[var(--primary)]"
                      checked={tls.insecure_skip_verify ?? false}
                      onChange={event =>
                        patchGrpc({ tls: { ...tls, insecure_skip_verify: event.target.checked } })
                      }
                    />
                    不校验证书
                  </label>
                </Field>
              </div>
            </EditorSection>
            <EditorSection title="断言与提取器">
              <ExtractorsEditor
                extractors={request.extractors}
                onChange={extractors => patchRequest({ extractors })}
                variables={variables}
              />
              <VerifyEditor rules={request.verify} onChange={verify => patchRequest({ verify })} />
            </EditorSection>
          </>
        )
      }
      case NODE_TYPE.WS_SESSION: {
        const ws: V1FlowWSSessionConfig = node.ws ?? {}
        const request: V1FlowRequestConfig = ws.request ?? {}
        const patchWs = (part: Partial<V1FlowWSSessionConfig>) => Patch({ ws: { ...ws, ...part } })
        const patchRequest = (part: Partial<V1FlowRequestConfig>) =>
          patchWs({ request: { ...request, ...part } })
        return (
          <>
            <EditorSection
              title="WebSocket 会话"
              hint="每条请求复用连接发送一帧文本消息并读取一帧响应；握手与读超时取节点超时或全局超时"
            >
              <Field label="连接地址">
                <TemplateInput
                  value={request.url ?? ''}
                  onChange={next => patchRequest({ url: next })}
                  placeholder="wss://example.com/ws"
                  variables={variables}
                  mono
                />
              </Field>
              <Field label="请求头">
                <RecordEditor
                  value={request.headers}
                  onChange={headers => patchRequest({ headers })}
                  emptyHint="无请求头"
                />
              </Field>
              <Field label="发送消息（文本帧）">
                <TemplateTextarea
                  value={request.body ?? ''}
                  onChange={next => patchRequest({ body: next })}
                  placeholder='{"action":"subscribe","channel":"orders"}'
                  variables={variables}
                  rows={3}
                  mono
                />
              </Field>
            </EditorSection>
            <EditorSection title="断言与提取器">
              <ExtractorsEditor
                extractors={request.extractors}
                onChange={extractors => patchRequest({ extractors })}
                variables={variables}
              />
              <VerifyEditor rules={request.verify} onChange={verify => patchRequest({ verify })} />
            </EditorSection>
          </>
        )
      }
      case NODE_TYPE.KAFKA_REQUEST: {
        const kafka: V1FlowRequestConfig = node.kafka ?? {}
        const patchKafka = (part: Partial<V1FlowRequestConfig>) =>
          Patch({ kafka: { ...kafka, ...part } })
        return (
          <>
            <EditorSection title="Kafka 消息" hint="topic / key 留空时沿用全局 kafka.topic / kafka.key">
              <div className="grid grid-cols-2 gap-2">
                <Field label="Topic">
                  <TemplateInput
                    value={kafka.topic ?? ''}
                    onChange={next => patchKafka({ topic: next })}
                    placeholder="stream.facts.direct"
                    variables={variables}
                    mono
                  />
                </Field>
                <Field label="分区键">
                  <TemplateInput
                    value={kafka.key ?? ''}
                    onChange={next => patchKafka({ key: next })}
                    placeholder="acct-{{randomInt 1 100}}"
                    variables={variables}
                    mono
                  />
                </Field>
              </div>
              <Field label="消息体（消息值）">
                <TemplateTextarea
                  value={kafka.body ?? ''}
                  onChange={next => patchKafka({ body: next })}
                  placeholder='{"id":"{{randomUUID}}"}'
                  variables={variables}
                  rows={4}
                  mono
                />
              </Field>
              <Field label="消息头">
                <RecordEditor
                  value={kafka.headers}
                  onChange={headers => patchKafka({ headers })}
                  keyPlaceholder="Header 名"
                  valuePlaceholder="值，支持 {{.token}}"
                  emptyHint="无消息头"
                />
              </Field>
              <div className="grid grid-cols-3 gap-2">
                <Field label="权重">
                  <input
                    className="input h-8"
                    type="number"
                    min={0}
                    value={kafka.weight ?? 0}
                    onChange={event => patchKafka({ weight: Number(event.target.value) || 0 })}
                  />
                </Field>
                <Field label="重复次数">
                  <input
                    className="input h-8"
                    type="number"
                    min={0}
                    value={kafka.repeat ?? 0}
                    onChange={event => patchKafka({ repeat: Number(event.target.value) || 0 })}
                  />
                </Field>
                <Field label="仅一次">
                  <label className="flex h-8 items-center gap-2 text-xs text-muted-fg">
                    <input
                      type="checkbox"
                      className="size-3.5 accent-[var(--primary)]"
                      checked={kafka.once ?? false}
                      onChange={event => patchKafka({ once: event.target.checked })}
                    />
                    每 VU 只跑一次
                  </label>
                </Field>
              </div>
            </EditorSection>
            <EditorSection title="断言与提取器">
              <ExtractorsEditor
                extractors={kafka.extractors}
                onChange={extractors => patchKafka({ extractors })}
                variables={variables}
              />
              <VerifyEditor rules={kafka.verify} onChange={verify => patchKafka({ verify })} />
            </EditorSection>
          </>
        )
      }
      case NODE_TYPE.REDIS_COMMAND: {
        const redis: V1FlowRequestConfig = node.redis ?? {}
        const patchRedis = (part: Partial<V1FlowRequestConfig>) =>
          Patch({ redis: { ...redis, ...part } })
        return (
          <>
            <EditorSection title="Redis 命令" hint="command 留空时沿用全局 command；args 逐项渲染，参数内空格不会被拆开">
              <Field label="命令" required>
                <TemplateInput
                  value={redis.command ?? ''}
                  onChange={next => patchRedis({ command: next })}
                  placeholder="SET session:{{randomInt 1 1000}} value EX 60"
                  variables={variables}
                  mono
                />
              </Field>
              <Field label="追加参数">
                <StringListEditor
                  items={redis.args}
                  onChange={args => patchRedis({ args })}
                  placeholder="参数值，支持 {{.变量}}"
                  addLabel="添加参数"
                />
              </Field>
              <div className="grid grid-cols-3 gap-2">
                <Field label="权重">
                  <input
                    className="input h-8"
                    type="number"
                    min={0}
                    value={redis.weight ?? 0}
                    onChange={event => patchRedis({ weight: Number(event.target.value) || 0 })}
                  />
                </Field>
                <Field label="重复次数">
                  <input
                    className="input h-8"
                    type="number"
                    min={0}
                    value={redis.repeat ?? 0}
                    onChange={event => patchRedis({ repeat: Number(event.target.value) || 0 })}
                  />
                </Field>
                <Field label="仅一次">
                  <label className="flex h-8 items-center gap-2 text-xs text-muted-fg">
                    <input
                      type="checkbox"
                      className="size-3.5 accent-[var(--primary)]"
                      checked={redis.once ?? false}
                      onChange={event => patchRedis({ once: event.target.checked })}
                    />
                    每 VU 只跑一次
                  </label>
                </Field>
              </div>
            </EditorSection>
            <EditorSection title="断言与提取器">
              <ExtractorsEditor
                extractors={redis.extractors}
                onChange={extractors => patchRedis({ extractors })}
                variables={variables}
              />
              <VerifyEditor rules={redis.verify} onChange={verify => patchRedis({ verify })} />
            </EditorSection>
          </>
        )
      }
      case NODE_TYPE.WAIT:
        return (
          <EditorSection title="等待" hint="编译为上游请求的思考时间；没有上游时落到全局 think_time">
            <Field label="等待时长" required>
              <input
                className="input h-8 font-mono text-[11px]"
                value={node.wait?.duration ?? ''}
                placeholder="例如 500ms / 1s"
                onChange={event => Patch({ wait: { duration: event.target.value } })}
              />
            </Field>
          </EditorSection>
        )
      case NODE_TYPE.SCRIPT:
        return (
          <EditorSection title="脚本钩子" hint="有上游请求时挂到该请求；没有则作为全局脚本">
            <ScriptFields
              value={node.script ?? {}}
              onChange={script => Patch({ script })}
              variables={variables}
            />
          </EditorSection>
        )
      case NODE_TYPE.EXTRACT: {
        const extract: V1FlowExtractorConfig = node.extract ?? { name: '' }
        return (
          <EditorSection title="变量提取" hint="关闭到最近的上游请求节点，提取成功后写入变量">
            <ExtractorFields value={extract} onChange={next => Patch({ extract: next })} variables={variables} />
          </EditorSection>
        )
      }
      case NODE_TYPE.ASSERT:
        return (
          <EditorSection title="断言规则" hint="给最近的上游请求追加断言；至少保留一条">
            <VerifyEditor
              rules={node.assert?.rules}
              onChange={rules => Patch({ assert: { rules } })}
            />
          </EditorSection>
        )
      case NODE_TYPE.SET_VARIABLE:
        return (
          <EditorSection title="设置变量" hint="编译时写入流程 variables，同名覆盖">
            <VariablesEditor
              variables={node.set_variable?.variables}
              onChange={vars => Patch({ set_variable: { variables: vars } })}
            />
          </EditorSection>
        )
      case NODE_TYPE.LOOP:
        return (
          <EditorSection title="循环块" hint="下游请求 repeat 乘以 times；上游循环次数不一致会编译失败">
            <Field label="循环次数" required>
              <input
                className="input h-8"
                type="number"
                min={1}
                value={node.loop?.times ?? 1}
                onChange={event => Patch({ loop: { times: Number(event.target.value) || 0 } })}
              />
            </Field>
          </EditorSection>
        )
      case NODE_TYPE.BRANCH:
        return (
          <EditorSection title="分支条件" hint="渲染后为真才执行下游；空串 / false / 0 / no / off 视为不执行">
            <Field label="条件表达式" required>
              <TemplateInput
                value={node.branch?.condition ?? ''}
                onChange={next => Patch({ branch: { condition: next } })}
                placeholder="{{.need_check}}"
                variables={variables}
                mono
              />
            </Field>
          </EditorSection>
        )
      case NODE_TYPE.PARALLEL:
        return (
          <EditorSection title="并行块" hint="下游分支互不依赖时并行执行；0 表示不限并发">
            <Field label="并行度">
              <input
                className="input h-8"
                type="number"
                min={0}
                value={node.parallel?.concurrency ?? 0}
                onChange={event => Patch({ parallel: { concurrency: Number(event.target.value) || 0 } })}
              />
            </Field>
          </EditorSection>
        )
      case NODE_TYPE.ONCE:
        return (
          <EditorSection title="仅一次块">
            <p className="rounded-[8px] border border-dashed border-border px-2.5 py-2 text-[11px] text-muted-fg">
              下游请求每个虚拟用户整个生命周期只执行一次，无需额外配置。
            </p>
          </EditorSection>
        )
      case NODE_TYPE.SUBFLOW:
        return (
          <EditorSection
            title="子流程"
            hint="编译时内联展开子流程；YAML 视图只支持 flow_id 引用，内嵌子流程请用画布/接口传入"
          >
            <Field label="子流程 ID">
              <input
                className="input h-8 font-mono text-[11px]"
                value={node.subflow?.flow_id ?? ''}
                placeholder="被复用流程的标识"
                onChange={event => Patch({ subflow: { ...node.subflow, flow_id: event.target.value } })}
              />
            </Field>
            {node.subflow?.flow ? (
              <p className="text-[11px] text-muted-fg">
                已内嵌子流程：{node.subflow.flow.nodes?.length ?? 0} 个节点（在源码视图或 API 里维护内嵌定义）
              </p>
            ) : null}
          </EditorSection>
        )
      case NODE_TYPE.CHAOS_INJECT:
        return (
          <EditorSection title="混沌注入" hint="整个流程只允许一个混沌来源（全局 chaos 或本节点）">
            <ChaosFields value={node.chaos ?? {}} onChange={chaos => Patch({ chaos })} />
          </EditorSection>
        )
      default:
        return (
          <EditorSection title="节点配置">
            <p className="text-[11px] text-danger">不支持的节点类型：{node.type}</p>
          </EditorSection>
        )
    }
  }

  return (
    <div className="flex h-full min-h-0 flex-col">
      <div className="flex items-center gap-2 border-b border-border px-3 py-2.5">
        <span className={clsx('flow-node-icon', meta.tone.split(' ').find(t => t.startsWith('text-')))}>
          <Icon size={15} stroke={1.9} />
        </span>
        <div className="min-w-0 flex-1">
          <div className="truncate text-[13px] font-semibold">{node.name || meta.label}</div>
          <div className="truncate text-[11px] text-subtle">
            {meta.label} · <code className="font-mono">{node.id}</code>
          </div>
        </div>
        <div className="flex shrink-0 items-center gap-0.5">
          <button
            type="button"
            className="btn btn-xs btn-ghost"
            title={disabled ? '启用节点' : '禁用节点'}
            onClick={() => onToggleNode(node.id as string)}
          >
            {disabled ? <IconEye size={13} stroke={1.8} /> : <IconEyeOff size={13} stroke={1.8} />}
          </button>
          <button
            type="button"
            className="btn btn-xs btn-ghost"
            title="复制节点"
            onClick={() => onDuplicateNode(node.id as string)}
          >
            <IconCopy size={13} stroke={1.8} />
          </button>
          <button
            type="button"
            className="btn btn-xs btn-ghost"
            title="删除节点"
            onClick={() => onDeleteNode(node.id as string)}
          >
            <IconTrash size={13} stroke={1.8} />
          </button>
        </div>
      </div>

      <div className="min-h-0 flex-1 overflow-auto">
        {nodeIssues.length > 0 ? (
          <div className="border-b border-border bg-danger-soft/40 px-3 py-2">
            <p className="mb-1.5 text-[11px] font-medium text-danger">该节点有 {nodeIssues.length} 个校验问题</p>
            <IssuesList issues={nodeIssues} onSelectNode={() => undefined} />
          </div>
        ) : null}

        <EditorSection title="基础信息">
          <Field
            label={meta.request ? '接口名称' : '节点名称'}
            hint={meta.request ? '保存后写入 apis[].name，同一流程内不能重复' : undefined}
          >
            <input
              className="input h-8"
              value={node.name ?? ''}
              placeholder={meta.label}
              onChange={event => Patch({ name: event.target.value })}
            />
          </Field>
          <div className="grid grid-cols-2 gap-2">
            <Field label="超时">
              <input
                className="input h-8 font-mono text-[11px]"
                value={node.timeout ?? ''}
                placeholder="留空沿用全局"
                onChange={event => Patch({ timeout: event.target.value || undefined })}
              />
            </Field>
            <Field label="失败重试次数">
              <input
                className="input h-8"
                type="number"
                min={0}
                value={node.retry ?? 0}
                onChange={event => Patch({ retry: Number(event.target.value) || 0 })}
              />
            </Field>
          </div>
          <Field label="条件表达式" hint="渲染后为真才执行；空串 / false / 0 / no / off 跳过">
            <TemplateInput
              value={node.condition ?? ''}
              onChange={next => Patch({ condition: next })}
              placeholder="{{.need_check}}"
              variables={variables}
              mono
            />
          </Field>
          <label className="flex items-center gap-2 text-xs text-muted-fg">
            <input
              type="checkbox"
              className="size-3.5 accent-[var(--primary)]"
              checked={!disabled}
              onChange={event => Patch({ enabled: event.target.checked ? undefined : false })}
            />
            启用该节点
          </label>
        </EditorSection>

        <EditorSection title="思考时间" hint="本节点执行后的等待；留空沿用全局 think_time">
          <ThinkTimeEditor
            value={node.think_time}
            onChange={next => Patch({ think_time: next })}
            variables={variables}
          />
        </EditorSection>

        {renderConfig()}

        <EditorSection title="上游依赖" hint="在画布上从上游节点右侧圆点拖到本节点左侧圆点即可建立依赖">
          {upstream.length === 0 ? (
            <p className="text-[11px] text-subtle">没有上游依赖：可作为流程入口</p>
          ) : (
            <div className="flex flex-wrap gap-1.5">
              {upstream.map(id => (
                <code key={id} className="rounded bg-muted px-1.5 py-0.5 font-mono text-[11px]">
                  {id}
                </code>
              ))}
            </div>
          )}
        </EditorSection>

        <EditorSection
          title="单步试跑"
          hint={
            meta.request && node.type === NODE_TYPE.HTTP_REQUEST
              ? '发一次真实请求验证配置，不产生压测负载'
              : '只有 HTTP 请求节点支持单步试跑；gRPC / WebSocket / Kafka / Redis 请保存后整份用例试跑'
          }
        >
          {node.type === NODE_TYPE.HTTP_REQUEST ? (
            <FlowDebugPanel
              key={node.id}
              caseId={caseId}
              flow={flow}
              node={node}
              onMergeVariables={onMergeVariables}
            />
          ) : (
            <p className="flex items-start gap-1.5 rounded-[8px] border border-dashed border-border px-2.5 py-2 text-[11px] text-subtle">
              <IconInfoCircle size={13} stroke={1.8} className="mt-0.5 shrink-0" />
              该类型节点由流程运行时调度，保存后可在用例试跑里验证。
            </p>
          )}
        </EditorSection>
      </div>
    </div>
  )
}

function EdgeInspector({
  edge,
  onChange,
  onDelete,
}: {
  edge: V1FlowEdge
  onChange: (edge: V1FlowEdge) => void
  onDelete: () => void
}) {
  return (
    <div className="flex h-full flex-col">
      <div className="flex items-center gap-2 border-b border-border px-3 py-2.5">
        <div className="min-w-0 flex-1">
          <div className="text-[13px] font-semibold">连线条件</div>
          <div className="truncate font-mono text-[11px] text-subtle">
            {edge.from} → {edge.to}
          </div>
        </div>
        <button type="button" className="btn btn-xs btn-ghost" title="删除连线" onClick={onDelete}>
          <IconTrash size={13} stroke={1.8} />
        </button>
      </div>
      <div className="min-h-0 flex-1 overflow-auto">
        <EditorSection title="条件表达式" hint="留空表示上游完成后无条件执行下游；填写后条件为真才执行下游">
          <TemplateInput
            value={edge.condition ?? ''}
            onChange={next => onChange({ ...edge, condition: next })}
            placeholder="例如 {{.has_more}}"
            mono
          />
        </EditorSection>
        <EditorSection title="执行顺序" hint="方向：左侧是上游节点，右侧是下游节点；下游依赖上游">
          <p className="text-[11px] text-muted-fg">
            <code className="rounded bg-muted px-1 py-0.5 font-mono">{edge.from}</code> 执行完成后才会执行{' '}
            <code className="rounded bg-muted px-1 py-0.5 font-mono">{edge.to}</code>
          </p>
        </EditorSection>
      </div>
    </div>
  )
}

function EmptyInspector({
  flow,
  issues,
  onSelectNode,
}: {
  flow: V1Flow
  issues: V1FlowIssue[]
  onSelectNode: (id: string | null) => void
}) {
  const nodes = flow.nodes ?? []
  const requestCount = nodes.filter(node => metaOf(node.type).request).length
  const controlCount = nodes.length - requestCount
  const edgeCount = flow.edges?.length ?? 0
  const variableCount = flow.variables?.length ?? 0
  return (
    <div className="flex h-full min-h-0 flex-col">
      <div className="border-b border-border px-3 py-2.5">
        <div className="text-[13px] font-semibold">流程概览</div>
        <div className="text-[11px] text-subtle">{flow.name || flow.id || '未命名流程'}</div>
      </div>
      <div className="min-h-0 flex-1 overflow-auto">
        <EditorSection title="结构统计">
          <div className="grid grid-cols-2 gap-2">
            {[
              { label: '请求节点', value: requestCount },
              { label: '控制 / 动作', value: controlCount },
              { label: '依赖连线', value: edgeCount },
              { label: '流程变量', value: variableCount },
            ].map(item => (
              <div key={item.label} className="rounded-[8px] border border-border bg-background px-2.5 py-2">
                <div className="text-[11px] text-subtle">{item.label}</div>
                <div className="text-[16px] font-semibold">{item.value}</div>
              </div>
            ))}
          </div>
        </EditorSection>
        {issues.length > 0 ? (
          <EditorSection title="校验问题">
            <IssuesList issues={issues} onSelectNode={onSelectNode} />
          </EditorSection>
        ) : null}
        <EditorSection title="怎么用">
          <ol className="flex list-decimal flex-col gap-1.5 pl-4 text-[11px] leading-relaxed text-muted-fg">
            <li>从左侧积木面板点击或拖入节点，请求类节点放在流程里，控制块插在链路中间。</li>
            <li>从节点右侧圆点拖到下游节点左侧圆点建立依赖；点击连线可设置边条件。</li>
            <li>点击任一节点，在右侧填写类型化配置、断言、提取器与脚本钩子，并可单步试跑。</li>
            <li>顶部「全局设置」维护并发、压测时长、环境、CSV 数据、故障注入与高级参数。</li>
            <li>「校验」查结构问题，「编译预览」查看控制块编译后的可执行配置，「保存版本」提交到历史。</li>
          </ol>
        </EditorSection>
        {flow.layout === 'single' ? (
          <EditorSection title="单接口布局">
            <p className="rounded-[8px] border border-dashed border-border px-2.5 py-2 text-[11px] text-muted-fg">
              当前用例是单接口布局（顶层 host/url）：只允许一个请求节点，不支持控制块。
              需要多步骤编排时，请在 YAML 视图里改为 apis 段结构。
            </p>
          </EditorSection>
        ) : null}
      </div>
    </div>
  )
}

export function FlowInspector(props: FlowInspectorProps) {
  const { flow, node, edge, issues } = props
  if (node) {
    return (
      <NodeInspector
        key={node.id}
        caseId={props.caseId}
        flow={flow}
        node={node}
        issues={issues}
        onChangeNode={props.onChangeNode}
        onDeleteNode={props.onDeleteNode}
        onDuplicateNode={props.onDuplicateNode}
        onToggleNode={props.onToggleNode}
        onMergeVariables={props.onMergeVariables}
      />
    )
  }
  if (edge?.from && edge?.to) {
    return (
      <EdgeInspector
        key={`${edge.from}->${edge.to}`}
        edge={edge}
        onChange={props.onChangeEdge}
        onDelete={() => props.onDeleteEdge(edge)}
      />
    )
  }
  return <EmptyInspector flow={flow} issues={issues} onSelectNode={props.onSelectNode} />
}
