/**
 * 右侧检查器：按节点类型生成类型化表单 + 单步试跑 + 连线条件
 *
 * 节点通用字段（条件、超时、重试、思考时间）与类型专属配置分区展示；
 * 每个输入改动立即回写父级 Flow IR，保存时由 normalizeFlow 统一同步 edges/depends_on。
 *
 * [EN] Right-hand inspector with typed node forms, edge condition editor and node debug panel.
 */
import { Select } from '@/components/select'
import { useMemo, useState } from 'react'
import clsx from 'clsx'
import { toast } from 'sonner'
import {
  IconBraces,
  IconCode,
  IconCopy,
  IconEye,
  IconEyeOff,
  IconInfoCircle,
  IconTrash,
} from '@tabler/icons-react'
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
import { RendezvousEditor } from './rendezvous-editor'
import { buildCurlCommand } from './curl-import'
import { copyText } from '@/lib/clipboard'
import { useI18n } from '@/lib/i18n'
import { formatXml, isXmlLike } from '@/lib/xml'
import {
  AuthEditor,
  ChaosFields,
  EditorSection,
  ExtractorsEditor,
  ExtractorFields,
  ProcessorsEditor,
  QueryParamsEditor,
  RecordEditor,
  ScriptFields,
  StringListEditor,
  ThinkTimeEditor,
  VariablesEditor,
  VerifyEditor,
} from './flow-fields'
import { FlowDebugPanel } from './flow-debug-panel'
import { RequestCodegenDialog } from './request-codegen-dialog'
import { RequestPreviewDrawer } from './request-preview-drawer'
import { BodyToolsDialog } from './body-tools-dialog'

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
  const { t } = useI18n()
  const [codegenOpen, setCodegenOpen] = useState(false)
  const [previewOpen, setPreviewOpen] = useState(false)
  const [bodyToolsTab, setBodyToolsTab] = useState<'graphql' | 'form' | null>(null)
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
        const formatBody = (pretty: boolean) => {
          const raw = http.body ?? ''
          if (!raw.trim()) {
            toast.warning(t('cases.inspector.bodyEmpty'))
            return
          }
          try {
            const parsed = JSON.parse(raw) as unknown
            patchHttp({ body: pretty ? JSON.stringify(parsed, null, 2) : JSON.stringify(parsed) })
          } catch (error) {
            toast.warning(t('cases.inspector.bodyInvalidJson'), {
              description: error instanceof Error ? error.message : String(error),
            })
          }
        }
        const formatXmlBody = () => {
          const raw = http.body ?? ''
          if (!raw.trim()) {
            toast.warning(t('cases.inspector.bodyEmpty'))
            return
          }
          if (!isXmlLike(raw)) {
            toast.warning(t('cases.inspector.bodyNotXml'))
            return
          }
          patchHttp({ body: formatXml(raw) })
        }
        return (
          <>
            <EditorSection
              title={t('cases.inspector.httpSection')}
              hint={t('cases.inspector.httpHint')}
              extra={
                <div className="flex items-center gap-1">
                  <button
                    type="button"
                    className="btn btn-xs"
                    title={t('cases.inspector.previewTitle')}
                    onClick={() => setPreviewOpen(true)}
                  >
                    <IconEye size={12} stroke={1.8} /> {t('cases.inspector.preview')}
                  </button>
                  <button
                    type="button"
                    className="btn btn-xs"
                    title={t('cases.inspector.codegenTitle')}
                    onClick={() => setCodegenOpen(true)}
                  >
                    <IconCode size={12} stroke={1.8} /> {t('cases.inspector.codegen')}
                  </button>
                  <button
                    type="button"
                    className="btn btn-xs"
                    title={t('cases.inspector.copyCurlTitle')}
                    onClick={() => void copyText(buildCurlCommand(http), t('cases.inspector.curlCopied'))}
                  >
                    <IconCopy size={12} stroke={1.8} /> {t('cases.inspector.copyCurl')}
                  </button>
                </div>
              }
            >
              <div className="grid grid-cols-[92px_1fr] gap-2">
                <Field label={t('cases.inspector.method')}>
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
                    placeholder={t('cases.inspector.hostPlaceholder')}
                    variables={variables}
                    mono
                  />
                </Field>
                <Field label={t('cases.inspector.fullUrl')}>
                  <TemplateInput
                    value={http.url ?? ''}
                    onChange={next => patchHttp({ url: next })}
                    placeholder={t('cases.inspector.fullUrlPlaceholder')}
                    variables={variables}
                    mono
                  />
                </Field>
              </div>
              <Field
                label={t('cases.inspector.query')}
                hint={
                  (http.url ?? '').trim() || (http.path ?? '').trim()
                    ? t('cases.inspector.queryHintHave')
                    : t('cases.inspector.queryHintEmpty')
                }
              >
                {(http.url ?? '').trim() || (http.path ?? '').trim() ? (
                  <QueryParamsEditor
                    value={(http.url ?? '').trim() ? (http.url ?? '') : (http.path ?? '')}
                    onChange={next =>
                      (http.url ?? '').trim() ? patchHttp({ url: next }) : patchHttp({ path: next })
                    }
                    variables={variables}
                  />
                ) : (
                  <p className="text-[11px] text-subtle">{t('cases.inspector.queryNotSet')}</p>
                )}
              </Field>
              <Field label={t('cases.inspector.headers')}>
                <RecordEditor
                  value={http.headers}
                  onChange={headers => patchHttp({ headers })}
                  keyPlaceholder={t('cases.inspector.headerKeyPlaceholder')}
                  valuePlaceholder={t('cases.inspector.headerValuePlaceholder')}
                  emptyHint={t('cases.inspector.headersEmpty')}
                  bulkEdit
                  bulkSeparator=":"
                />
              </Field>
              <AuthEditor
                headers={http.headers}
                onChange={headers => patchHttp({ headers })}
                variables={variables}
              />
              <Field label={t('cases.inspector.body')}>
                <div className="flex flex-col gap-1.5">
                  <div className="flex flex-wrap items-center gap-1.5">
                    <button
                      type="button"
                      className="btn btn-xs"
                      title={t('cases.inspector.formatJsonTitle')}
                      onClick={() => formatBody(true)}
                    >
                      <IconBraces size={12} stroke={1.8} /> {t('cases.inspector.formatJson')}
                    </button>
                    <button
                      type="button"
                      className="btn btn-xs"
                      title={t('cases.inspector.minifyJsonTitle')}
                      onClick={() => formatBody(false)}
                    >
                      {t('cases.inspector.minifyJson')}
                    </button>
                    <button
                      type="button"
                      className="btn btn-xs"
                      title={t('cases.inspector.formatXmlTitle')}
                      onClick={formatXmlBody}
                    >
                      {t('cases.inspector.formatXml')}
                    </button>
                    <button
                      type="button"
                      className="btn btn-xs"
                      title={t('cases.inspector.graphqlTitle')}
                      onClick={() => setBodyToolsTab('graphql')}
                    >
                      GraphQL
                    </button>
                    <button
                      type="button"
                      className="btn btn-xs"
                      title={t('cases.inspector.formTitle')}
                      onClick={() => setBodyToolsTab('form')}
                    >
                      {t('cases.inspector.form')}
                    </button>
                  </div>
                  <TemplateTextarea
                    value={http.body ?? ''}
                    onChange={next => patchHttp({ body: next })}
                    placeholder='{"username":"demo"}'
                    variables={variables}
                    rows={4}
                    mono
                  />
                </div>
              </Field>
              <div className="grid grid-cols-3 gap-2">
                <Field label={t('cases.inspector.weight')}>
                  <input
                    className="input h-8"
                    type="number"
                    min={0}
                    value={http.weight ?? 0}
                    title={t('cases.inspector.weightTitle')}
                    onChange={event => patchHttp({ weight: Number(event.target.value) || 0 })}
                  />
                </Field>
                <Field label={t('cases.inspector.repeat')}>
                  <input
                    className="input h-8"
                    type="number"
                    min={0}
                    value={http.repeat ?? 0}
                    title={t('cases.inspector.repeatTitle')}
                    onChange={event => patchHttp({ repeat: Number(event.target.value) || 0 })}
                  />
                </Field>
                <Field label={t('cases.inspector.once')}>
                  <label className="flex h-8 items-center gap-2 text-xs text-muted-fg">
                    <input
                      type="checkbox"
                      className="size-3.5 accent-[var(--primary)]"
                      checked={http.once ?? false}
                      onChange={event => patchHttp({ once: event.target.checked })}
                    />
                    {t('cases.inspector.onceLabel')}
                  </label>
                </Field>
              </div>
              <RendezvousEditor value={http.rendezvous} onChange={next => patchHttp({ rendezvous: next })} />
              <div className="grid grid-cols-[1fr_96px] gap-2">
                <Field label={t('cases.inspector.ref')} hint={t('cases.inspector.refHint')}>
                  <TemplateInput
                    value={http.ref ?? ''}
                    onChange={next => patchHttp({ ref: next })}
                    placeholder={t('cases.inspector.refPlaceholder')}
                    variables={variables}
                    mono
                  />
                </Field>
                <Field label={t('cases.inspector.refVersion')}>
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

            <EditorSection title={t('cases.inspector.verifyTitle')} hint={t('cases.inspector.verifyHint')}>
              <VerifyEditor rules={http.verify} onChange={verify => patchHttp({ verify })} />
            </EditorSection>

            <EditorSection title={t('cases.inspector.extractorsTitle')} hint={t('cases.inspector.extractorsHint')}>
              <ExtractorsEditor
                extractors={http.extractors}
                onChange={extractors => patchHttp({ extractors })}
                variables={variables}
              />
            </EditorSection>

            <EditorSection title={t('cases.inspector.preProcessorTitle')} hint={t('cases.inspector.preProcessorHint')}>
              <ProcessorsEditor
                processors={http.pre_processors}
                onChange={pre_processors => patchHttp({ pre_processors })}
                variables={variables}
              />
            </EditorSection>

            <EditorSection title={t('cases.inspector.postProcessorTitle')} hint={t('cases.inspector.postProcessorHint')}>
              <ProcessorsEditor
                processors={http.post_processors}
                onChange={post_processors => patchHttp({ post_processors })}
                variables={variables}
              />
            </EditorSection>

            <EditorSection title={t('cases.inspector.scriptSection')} hint={t('cases.inspector.scriptSectionHint')}>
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
            <EditorSection title={t('cases.inspector.grpcSection')}>
              <Field label={t('cases.inspector.target')} hint={t('cases.inspector.targetHint')}>
                <TemplateInput
                  value={request.url ?? ''}
                  onChange={next => patchRequest({ url: next })}
                  placeholder="127.0.0.1:50051"
                  variables={variables}
                  mono
                />
              </Field>
              <div className="grid grid-cols-2 gap-2">
                <Field label={t('cases.inspector.serviceName')}>
                  <TemplateInput
                    value={grpc.service ?? ''}
                    onChange={next => patchGrpc({ service: next })}
                    placeholder="demo.OrderService"
                    variables={variables}
                    mono
                  />
                </Field>
                <Field label={t('cases.inspector.methodName')}>
                  <TemplateInput
                    value={grpc.method ?? ''}
                    onChange={next => patchGrpc({ method: next })}
                    placeholder="GetOrder"
                    variables={variables}
                    mono
                  />
                </Field>
                <Field label={t('cases.inspector.protoFile')}>
                  <input
                    className="input h-8 font-mono text-[11px]"
                    value={grpc.proto_file ?? ''}
                    placeholder={t('cases.inspector.protoFilePlaceholder')}
                    onChange={event => patchGrpc({ proto_file: event.target.value })}
                  />
                </Field>
                <Field label={t('cases.inspector.codec')}>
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
                {t('cases.inspector.reflection')}
              </label>
              <Field label={t('cases.inspector.metadata')}>
                <RecordEditor
                  value={grpc.metadata}
                  onChange={metadata => patchGrpc({ metadata })}
                  keyPlaceholder={t('cases.inspector.metadataKeyPlaceholder')}
                  valuePlaceholder={t('cases.inspector.valuePlaceholder')}
                  emptyHint={t('cases.inspector.metadataEmpty')}
                />
              </Field>
              <Field label={t('cases.inspector.messageBody')}>
                <TemplateTextarea
                  value={request.body ?? ''}
                  onChange={next => patchRequest({ body: next })}
                  placeholder='{"id":1}'
                  variables={variables}
                  rows={3}
                  mono
                />
              </Field>
              <Field label={t('cases.inspector.headersMetadata')}>
                <RecordEditor
                  value={request.headers}
                  onChange={headers => patchRequest({ headers })}
                  emptyHint={t('cases.inspector.headersEmptyShort')}
                />
              </Field>
            </EditorSection>
            <EditorSection title={t('cases.inspector.streamSection')}>
              <div className="grid grid-cols-2 gap-2">
                <Field label={t('cases.inspector.streamMessages')}>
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
                <Field label={t('cases.inspector.streamInterval')}>
                  <input
                    className="input h-8 font-mono text-[11px]"
                    value={stream.interval ?? ''}
                    placeholder={t('cases.inspector.streamIntervalPlaceholder')}
                    onChange={event => patchGrpc({ stream: { ...stream, interval: event.target.value } })}
                  />
                </Field>
              </div>
            </EditorSection>
            <EditorSection title={t('cases.inspector.tls')}>
              <label className="flex items-center gap-2 text-xs text-muted-fg">
                <input
                  type="checkbox"
                  className="size-3.5 accent-[var(--primary)]"
                  checked={tls.enabled ?? false}
                  onChange={event => patchGrpc({ tls: { ...tls, enabled: event.target.checked } })}
                />
                {t('cases.inspector.tlsEnable')}
              </label>
              <div className="grid grid-cols-2 gap-2">
                <Field label={t('cases.inspector.clientCert')}>
                  <input
                    className="input h-8 font-mono text-[11px]"
                    value={tls.cert_file ?? ''}
                    onChange={event => patchGrpc({ tls: { ...tls, cert_file: event.target.value } })}
                  />
                </Field>
                <Field label={t('cases.inspector.clientKey')}>
                  <input
                    className="input h-8 font-mono text-[11px]"
                    value={tls.key_file ?? ''}
                    onChange={event => patchGrpc({ tls: { ...tls, key_file: event.target.value } })}
                  />
                </Field>
                <Field label={t('cases.inspector.caCert')}>
                  <input
                    className="input h-8 font-mono text-[11px]"
                    value={tls.ca_file ?? ''}
                    onChange={event => patchGrpc({ tls: { ...tls, ca_file: event.target.value } })}
                  />
                </Field>
                <Field label={t('cases.inspector.skipVerify')}>
                  <label className="flex h-8 items-center gap-2 text-xs text-muted-fg">
                    <input
                      type="checkbox"
                      className="size-3.5 accent-[var(--primary)]"
                      checked={tls.insecure_skip_verify ?? false}
                      onChange={event =>
                        patchGrpc({ tls: { ...tls, insecure_skip_verify: event.target.checked } })
                      }
                    />
                    {t('cases.inspector.skipVerifyLabel')}
                  </label>
                </Field>
              </div>
            </EditorSection>
            <EditorSection title={t('cases.inspector.verifyExtractSection')}>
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
              title={t('cases.inspector.wsSection')}
              hint={t('cases.inspector.wsHint')}
            >
              <Field label={t('cases.inspector.wsUrl')}>
                <TemplateInput
                  value={request.url ?? ''}
                  onChange={next => patchRequest({ url: next })}
                  placeholder="wss://example.com/ws"
                  variables={variables}
                  mono
                />
              </Field>
              <Field label={t('cases.inspector.headers')}>
                <RecordEditor
                  value={request.headers}
                  onChange={headers => patchRequest({ headers })}
                  emptyHint={t('cases.inspector.headersEmptyShort')}
                />
              </Field>
              <Field label={t('cases.inspector.wsMessage')}>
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
            <EditorSection title={t('cases.inspector.verifyExtractSection')}>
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
            <EditorSection title={t('cases.inspector.kafkaSection')} hint={t('cases.inspector.kafkaHint')}>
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
                <Field label={t('cases.inspector.partitionKey')}>
                  <TemplateInput
                    value={kafka.key ?? ''}
                    onChange={next => patchKafka({ key: next })}
                    placeholder="acct-{{randomInt 1 100}}"
                    variables={variables}
                    mono
                  />
                </Field>
              </div>
              <Field label={t('cases.inspector.messageBodyValue')}>
                <TemplateTextarea
                  value={kafka.body ?? ''}
                  onChange={next => patchKafka({ body: next })}
                  placeholder='{"id":"{{randomUUID}}"}'
                  variables={variables}
                  rows={4}
                  mono
                />
              </Field>
              <Field label={t('cases.inspector.messageHeaders')}>
                <RecordEditor
                  value={kafka.headers}
                  onChange={headers => patchKafka({ headers })}
                  keyPlaceholder={t('cases.inspector.headerKeyPlaceholder')}
                  valuePlaceholder={t('cases.inspector.headerValuePlaceholder')}
                  emptyHint={t('cases.inspector.messageHeadersEmpty')}
                />
              </Field>
              <div className="grid grid-cols-3 gap-2">
                <Field label={t('cases.inspector.weight')}>
                  <input
                    className="input h-8"
                    type="number"
                    min={0}
                    value={kafka.weight ?? 0}
                    onChange={event => patchKafka({ weight: Number(event.target.value) || 0 })}
                  />
                </Field>
                <Field label={t('cases.inspector.repeat')}>
                  <input
                    className="input h-8"
                    type="number"
                    min={0}
                    value={kafka.repeat ?? 0}
                    onChange={event => patchKafka({ repeat: Number(event.target.value) || 0 })}
                  />
                </Field>
                <Field label={t('cases.inspector.once')}>
                  <label className="flex h-8 items-center gap-2 text-xs text-muted-fg">
                    <input
                      type="checkbox"
                      className="size-3.5 accent-[var(--primary)]"
                      checked={kafka.once ?? false}
                      onChange={event => patchKafka({ once: event.target.checked })}
                    />
                    {t('cases.inspector.onceLabel')}
                  </label>
                </Field>
              </div>
              <RendezvousEditor value={kafka.rendezvous} onChange={next => patchKafka({ rendezvous: next })} />
            </EditorSection>
            <EditorSection title={t('cases.inspector.verifyExtractSection')}>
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
            <EditorSection title={t('cases.inspector.redisSection')} hint={t('cases.inspector.redisHint')}>
              <Field label={t('cases.inspector.redisCommand')} required>
                <TemplateInput
                  value={redis.command ?? ''}
                  onChange={next => patchRedis({ command: next })}
                  placeholder="SET session:{{randomInt 1 1000}} value EX 60"
                  variables={variables}
                  mono
                />
              </Field>
              <Field label={t('cases.inspector.redisArgs')}>
                <StringListEditor
                  items={redis.args}
                  onChange={args => patchRedis({ args })}
                  placeholder={t('cases.inspector.redisArgsPlaceholder')}
                  addLabel={t('cases.inspector.redisAddArg')}
                />
              </Field>
              <div className="grid grid-cols-3 gap-2">
                <Field label={t('cases.inspector.weight')}>
                  <input
                    className="input h-8"
                    type="number"
                    min={0}
                    value={redis.weight ?? 0}
                    onChange={event => patchRedis({ weight: Number(event.target.value) || 0 })}
                  />
                </Field>
                <Field label={t('cases.inspector.repeat')}>
                  <input
                    className="input h-8"
                    type="number"
                    min={0}
                    value={redis.repeat ?? 0}
                    onChange={event => patchRedis({ repeat: Number(event.target.value) || 0 })}
                  />
                </Field>
                <Field label={t('cases.inspector.once')}>
                  <label className="flex h-8 items-center gap-2 text-xs text-muted-fg">
                    <input
                      type="checkbox"
                      className="size-3.5 accent-[var(--primary)]"
                      checked={redis.once ?? false}
                      onChange={event => patchRedis({ once: event.target.checked })}
                    />
                    {t('cases.inspector.onceLabel')}
                  </label>
                </Field>
              </div>
              <RendezvousEditor value={redis.rendezvous} onChange={next => patchRedis({ rendezvous: next })} />
            </EditorSection>
            <EditorSection title={t('cases.inspector.verifyExtractSection')}>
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
          <EditorSection title={t('cases.inspector.waitSection')} hint={t('cases.inspector.waitHint')}>
            <Field label={t('cases.inspector.waitDuration')} required>
              <input
                className="input h-8 font-mono text-[11px]"
                value={node.wait?.duration ?? ''}
                placeholder={t('cases.inspector.waitPlaceholder')}
                onChange={event => Patch({ wait: { duration: event.target.value } })}
              />
            </Field>
          </EditorSection>
        )
      case NODE_TYPE.SCRIPT:
        return (
          <EditorSection title={t('cases.inspector.scriptSection')} hint={t('cases.inspector.scriptNodeHint')}>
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
          <EditorSection title={t('cases.inspector.extractSection')} hint={t('cases.inspector.extractHint')}>
            <ExtractorFields value={extract} onChange={next => Patch({ extract: next })} variables={variables} />
          </EditorSection>
        )
      }
      case NODE_TYPE.ASSERT:
        return (
          <EditorSection title={t('cases.inspector.assertSection')} hint={t('cases.inspector.assertHint')}>
            <VerifyEditor
              rules={node.assert?.rules}
              onChange={rules => Patch({ assert: { rules } })}
            />
          </EditorSection>
        )
      case NODE_TYPE.SET_VARIABLE:
        return (
          <EditorSection title={t('cases.inspector.setVarSection')} hint={t('cases.inspector.setVarHint')}>
            <VariablesEditor
              variables={node.set_variable?.variables}
              onChange={vars => Patch({ set_variable: { variables: vars } })}
            />
          </EditorSection>
        )
      case NODE_TYPE.LOOP:
        return (
          <EditorSection title={t('cases.inspector.loopSection')} hint={t('cases.inspector.loopHint')}>
            <Field label={t('cases.inspector.loopTimes')} required>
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
          <EditorSection title={t('cases.inspector.branchSection')} hint={t('cases.inspector.branchHint')}>
            <Field label={t('cases.inspector.condition')} required>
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
          <EditorSection title={t('cases.inspector.parallelSection')} hint={t('cases.inspector.parallelHint')}>
            <Field label={t('cases.inspector.parallelConcurrency')}>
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
          <EditorSection title={t('cases.inspector.onceSection')}>
            <p className="rounded-[8px] border border-dashed border-border px-2.5 py-2 text-[11px] text-muted-fg">
              {t('cases.inspector.onceText')}
            </p>
          </EditorSection>
        )
      case NODE_TYPE.SUBFLOW:
        return (
          <EditorSection
            title={t('cases.inspector.subflowSection')}
            hint={t('cases.inspector.subflowHint')}
          >
            <Field label={t('cases.inspector.subflowId')}>
              <input
                className="input h-8 font-mono text-[11px]"
                value={node.subflow?.flow_id ?? ''}
                placeholder={t('cases.inspector.subflowIdPlaceholder')}
                onChange={event => Patch({ subflow: { ...node.subflow, flow_id: event.target.value } })}
              />
            </Field>
            {node.subflow?.flow ? (
              <p className="text-[11px] text-muted-fg">
                {t('cases.inspector.subflowEmbedded', { count: node.subflow.flow.nodes?.length ?? 0 })}
              </p>
            ) : null}
          </EditorSection>
        )
      case NODE_TYPE.CHAOS_INJECT:
        return (
          <EditorSection title={t('cases.inspector.chaosSection')} hint={t('cases.inspector.chaosHint')}>
            <ChaosFields value={node.chaos ?? {}} onChange={chaos => Patch({ chaos })} />
          </EditorSection>
        )
      default:
        return (
          <EditorSection title={t('cases.inspector.nodeConfig')}>
            <p className="text-[11px] text-danger">
              {t('cases.inspector.unsupportedNode', { type: node.type ?? '' })}
            </p>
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
            title={disabled ? t('cases.inspector.enableNode') : t('cases.inspector.disableNode')}
            onClick={() => onToggleNode(node.id as string)}
          >
            {disabled ? <IconEye size={13} stroke={1.8} /> : <IconEyeOff size={13} stroke={1.8} />}
          </button>
          <button
            type="button"
            className="btn btn-xs btn-ghost"
            title={t('cases.scenario.step.duplicateNode')}
            onClick={() => onDuplicateNode(node.id as string)}
          >
            <IconCopy size={13} stroke={1.8} />
          </button>
          <button
            type="button"
            className="btn btn-xs btn-ghost"
            title={t('cases.scenario.step.deleteNode')}
            onClick={() => onDeleteNode(node.id as string)}
          >
            <IconTrash size={13} stroke={1.8} />
          </button>
        </div>
      </div>

      <div className="min-h-0 flex-1 overflow-auto">
        {nodeIssues.length > 0 ? (
          <div className="border-b border-border bg-danger-soft/40 px-3 py-2">
            <p className="mb-1.5 text-[11px] font-medium text-danger">
              {t('cases.inspector.nodeIssues', { count: nodeIssues.length })}
            </p>
            <IssuesList issues={nodeIssues} onSelectNode={() => undefined} />
          </div>
        ) : null}

        <EditorSection title={t('cases.inspector.baseInfo')}>
          <Field
            label={meta.request ? t('cases.inspector.apiName') : t('cases.inspector.nodeName')}
            hint={meta.request ? t('cases.inspector.apiNameHint') : undefined}
          >
            <input
              className="input h-8"
              value={node.name ?? ''}
              placeholder={meta.label}
              onChange={event => Patch({ name: event.target.value })}
            />
          </Field>
          <div className="grid grid-cols-2 gap-2">
            <Field label={t('cases.inspector.timeout')}>
              <input
                className="input h-8 font-mono text-[11px]"
                value={node.timeout ?? ''}
                placeholder={t('cases.inspector.timeoutPlaceholder')}
                onChange={event => Patch({ timeout: event.target.value || undefined })}
              />
            </Field>
            <Field label={t('cases.inspector.retryCount')}>
              <input
                className="input h-8"
                type="number"
                min={0}
                value={node.retry ?? 0}
                onChange={event => Patch({ retry: Number(event.target.value) || 0 })}
              />
            </Field>
          </div>
          <Field label={t('cases.inspector.condition')} hint={t('cases.inspector.conditionHint')}>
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
            {t('cases.inspector.enableThisNode')}
          </label>
        </EditorSection>

        <EditorSection title={t('cases.inspector.thinkTimeSection')} hint={t('cases.inspector.thinkTimeHint')}>
          <ThinkTimeEditor
            value={node.think_time}
            onChange={next => Patch({ think_time: next })}
            variables={variables}
          />
        </EditorSection>

        {renderConfig()}

        <EditorSection title={t('cases.inspector.upstreamSection')} hint={t('cases.inspector.upstreamHint')}>
          {upstream.length === 0 ? (
            <p className="text-[11px] text-subtle">{t('cases.inspector.upstreamEmpty')}</p>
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
          title={t('cases.inspector.singleStepSection')}
          hint={
            meta.request && node.type === NODE_TYPE.HTTP_REQUEST
              ? t('cases.inspector.singleStepHttpHint')
              : t('cases.inspector.singleStepOtherHint')
          }
        >
          {node.type === NODE_TYPE.HTTP_REQUEST ? (
            <FlowDebugPanel
              key={node.id}
              caseId={caseId}
              flow={flow}
              node={node}
              onMergeVariables={onMergeVariables}
              onChangeNode={onChangeNode}
            />
          ) : (
            <p className="flex items-start gap-1.5 rounded-[8px] border border-dashed border-border px-2.5 py-2 text-[11px] text-subtle">
              <IconInfoCircle size={13} stroke={1.8} className="mt-0.5 shrink-0" />
              {t('cases.inspector.singleStepOtherNote')}
            </p>
          )}
        </EditorSection>
      </div>
      {codegenOpen ? (
        <RequestCodegenDialog
          http={node.http ?? {}}
          nodeName={node.name || node.id}
          onClose={() => setCodegenOpen(false)}
        />
      ) : null}
      {bodyToolsTab ? (
        <BodyToolsDialog
          http={node.http ?? {}}
          initialTab={bodyToolsTab}
          onApply={part => Patch({ http: { ...(node.http ?? {}), ...part } })}
          onClose={() => setBodyToolsTab(null)}
        />
      ) : null}
      {previewOpen ? (
        <RequestPreviewDrawer
          flow={flow}
          http={node.http ?? {}}
          nodeName={node.name || node.id}
          onClose={() => setPreviewOpen(false)}
        />
      ) : null}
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
  const { t } = useI18n()
  return (
    <div className="flex h-full flex-col">
      <div className="flex items-center gap-2 border-b border-border px-3 py-2.5">
        <div className="min-w-0 flex-1">
          <div className="text-[13px] font-semibold">{t('cases.inspector.edgeCondition')}</div>
          <div className="truncate font-mono text-[11px] text-subtle">
            {edge.from} → {edge.to}
          </div>
        </div>
        <button type="button" className="btn btn-xs btn-ghost" title={t('cases.inspector.deleteEdge')} onClick={onDelete}>
          <IconTrash size={13} stroke={1.8} />
        </button>
      </div>
      <div className="min-h-0 flex-1 overflow-auto">
        <EditorSection title={t('cases.inspector.condition')} hint={t('cases.inspector.edgeConditionHint')}>
          <TemplateInput
            value={edge.condition ?? ''}
            onChange={next => onChange({ ...edge, condition: next })}
            placeholder={t('cases.inspector.edgePlaceholder')}
            mono
          />
        </EditorSection>
        <EditorSection title={t('cases.inspector.edgeOrder')} hint={t('cases.inspector.edgeOrderHint')}>
          <p className="text-[11px] text-muted-fg">
            <code className="rounded bg-muted px-1 py-0.5 font-mono">{edge.from}</code>{' '}
            {t('cases.inspector.edgeOrderMiddle')}{' '}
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
  const { t } = useI18n()
  const nodes = flow.nodes ?? []
  const requestCount = nodes.filter(node => metaOf(node.type).request).length
  const controlCount = nodes.length - requestCount
  const edgeCount = flow.edges?.length ?? 0
  const variableCount = flow.variables?.length ?? 0
  return (
    <div className="flex h-full min-h-0 flex-col">
      <div className="border-b border-border px-3 py-2.5">
        <div className="text-[13px] font-semibold">{t('cases.inspector.overview')}</div>
        <div className="text-[11px] text-subtle">
          {flow.name || flow.id || t('cases.inspector.unnamedFlow')}
        </div>
      </div>
      <div className="min-h-0 flex-1 overflow-auto">
        <EditorSection title={t('cases.inspector.stats')}>
          <div className="grid grid-cols-2 gap-2">
            {[
              { label: t('cases.inspector.statRequestNodes'), value: requestCount },
              { label: t('cases.inspector.statControl'), value: controlCount },
              { label: t('cases.inspector.statEdges'), value: edgeCount },
              { label: t('cases.inspector.statVars'), value: variableCount },
            ].map(item => (
              <div key={item.label} className="rounded-[8px] border border-border bg-background px-2.5 py-2">
                <div className="text-[11px] text-subtle">{item.label}</div>
                <div className="text-[16px] font-semibold">{item.value}</div>
              </div>
            ))}
          </div>
        </EditorSection>
        {issues.length > 0 ? (
          <EditorSection title={t('cases.inspector.issuesSection')}>
            <IssuesList issues={issues} onSelectNode={onSelectNode} />
          </EditorSection>
        ) : null}
        <EditorSection title={t('cases.inspector.howTo')} collapsible>
          <ol className="flex list-decimal flex-col gap-1.5 pl-4 text-[11px] leading-relaxed text-muted-fg">
            <li>{t('cases.inspector.howTo1')}</li>
            <li>{t('cases.inspector.howTo2')}</li>
            <li>{t('cases.inspector.howTo3')}</li>
            <li>{t('cases.inspector.howTo4')}</li>
            <li>{t('cases.inspector.howTo5')}</li>
          </ol>
        </EditorSection>
        {flow.layout === 'single' ? (
          <EditorSection title={t('cases.inspector.singleLayoutSection')}>
            <p className="rounded-[8px] border border-dashed border-border px-2.5 py-2 text-[11px] text-muted-fg">
              {t('cases.inspector.singleLayoutBody')}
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
