/**
 * 接口调试整页
 *
 * 对齐 MeterSphere v3 的调试页：左侧是接口清单，右侧上半是请求参数（基础信息/请求头/
 * 请求体/Query/REST/认证），下半是响应结果（响应体/响应头/实际请求/控制台/提取/断言），
 * 且支持上下与左右两种排布；执行方式可选服务端（Master 直连）或本地（浏览器直连），
 * 调通后可以把当前请求「保存为新用例」
 */
import { Select } from '@/components/select'
import { useEffect, useMemo, useState, type ReactNode } from 'react'
import { useNavigate, useParams, useSearchParams } from 'react-router'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  IconAlertTriangle,
  IconArrowLeft,
  IconBraces,
  IconChevronDown,
  IconChevronRight,
  IconClipboard,
  IconCode,
  IconDeviceFloppy,
  IconLayoutColumns,
  IconLayoutRows,
  IconPlayerPlay,
  IconPlus,
  IconPlugConnected,
  IconSend,
  IconTrash,
} from '@tabler/icons-react'
import clsx from 'clsx'
import { toast } from 'sonner'
import { api, errorText, flowApi, type CaseDebugInput, type CaseDebugResult, type CaseExtractorResult, type CasePreviewAPI, type CasePreviewExtractor, type CasePreviewProcessor, type Folder } from '@/lib/api'
import { EmptyState, Panel, PanelHead, TableSkeleton } from '@/components/ui'
import { useI18n } from '@/lib/i18n'
import { ConfigEditor } from '@/components/code-editor'
import { JsonTree } from '@/components/json-tree'
import { CaseModal } from './case-modal'
import { RunCaseDialog } from './case-dialogs'
import { FlowChain } from './scenario/flow-chain'
import { metaOf } from './scenario/node-catalog'

/** 请求体类型：与 v3 的 body 类型对齐，非 raw 类型也按文本收发 */
import {
  BODY_TYPES,
  EMPTY_FORM_ROW,
  EMPTY_ROW,
  REQUEST_TABS,
  RESULT_TABS,
  basicHeader,
  buildURL,
  composeFormBody,
  parseCurl,
  prettyBody,
  restPlaceholders,
  splitUrlQuery,
  statusClass,
  type AuthType,
  type BodyType,
  type FormRow,
  type KVRow,
  type Layout,
  type RequestTab,
  type ResultTab,
} from './hooks/debug-request'
import { useCasePreview, useFolders } from './hooks/use-case-debug'
import {
  CodeSnippetDrawer,
  CookieList,
  ExtractorList,
  FieldLabel,
  FormTable,
  HeaderTable,
  Hint,
  JsonTreeBody,
  KVEditor,
  ProcessorPanel,
  ResponseBodyView,
  SaveCaseDialog,
} from './components/debug-panels'

export function CaseDebugPage() {
  const { caseId = '' } = useParams()
  const [searchParams, setSearchParams] = useSearchParams()
  const navigate = useNavigate()
  const { t } = useI18n()

  const previewQuery = useCasePreview(caseId)
  // 与场景编排共用同一份 Flow IR：左侧按积木链展示请求与控制块
  const flowQuery = useQuery({
    queryKey: ['case-flow', caseId],
    queryFn: () => flowApi.getFlow(caseId),
    enabled: Boolean(caseId),
  })

  // 选中的接口：地址栏 ?api= 决定，方便刷新与分享后落到同一个接口
  const apis = previewQuery.data?.apis ?? []
  const activeName = searchParams.get('api') ?? ''
  const activeApi = useMemo(() => {
    if (apis.length === 0) return null
    return apis.find(item => item.name === activeName) ?? apis[0]
  }, [apis, activeName])

  const [method, setMethod] = useState('GET')
  const [url, setUrl] = useState('')
  const [timeoutSeconds, setTimeoutSeconds] = useState('15')
  const [environment, setEnvironment] = useState('')
  const [headerRows, setHeaderRows] = useState<KVRow[]>([{ ...EMPTY_ROW }])
  const [bodyType, setBodyType] = useState<BodyType>('json')
  const [bodyText, setBodyText] = useState('')
  const [queryRows, setQueryRows] = useState<KVRow[]>([{ ...EMPTY_ROW }])
  const [restValues, setRestValues] = useState<Record<string, string>>({})
  const [authType, setAuthType] = useState<AuthType>('none')
  const [authToken, setAuthToken] = useState('')
  const [basicUser, setBasicUser] = useState('')
  const [basicPass, setBasicPass] = useState('')
  const [apiKeyName, setAPIKeyName] = useState('X-API-Key')
  const [apiKeyValue, setAPIKeyValue] = useState('')
  // form-data / urlencoded 用表格编辑，与请求体的文本编辑分开存
  const [formRows, setFormRows] = useState<FormRow[]>([{ ...EMPTY_FORM_ROW }])
  // 设置页签：跟随重定向与证书校验，只影响本次调试
  const [followRedirects, setFollowRedirects] = useState(true)
  const [insecureSkipVerify, setInsecureSkipVerify] = useState(false)
  // cURL 导入面板
  const [curlOpen, setCurlOpen] = useState(false)
  const [curlText, setCurlText] = useState('')
  // 代码片段抽屉
  const [codeOpen, setCodeOpen] = useState(false)
  // 前置/后置处理器：默认不执行，打开后按压测同口径真实连库/发消息
  const [runProcessors, setRunProcessors] = useState(false)
  // 脚本钩子：lua / js / go / exec，同样默认关闭
  const [runScripts, setRunScripts] = useState(false)

  const [requestTab, setRequestTab] = useState<RequestTab>('basic')
  const [resultTab, setResultTab] = useState<ResultTab>('body')
  const [layout, setLayout] = useState<Layout>('vertical')
  const [result, setResult] = useState<CaseDebugResult | null>(null)
  const [runOpen, setRunOpen] = useState(false)
  const [saveOpen, setSaveOpen] = useState(false)
  const queryClient = useQueryClient()
  const foldersQuery = useFolders()
  const folders: Folder[] = foldersQuery.data?.folders ?? []

  // 换接口（或首次载入）时用用例里的值回填，改过的临时参数不跨接口保留
  useEffect(() => {
    if (!activeApi) {
      if (apis.length === 0 && previewQuery.isSuccess) {
        // 单接口用例没有 apis 段：预检拿到的 target 就是顶层地址，直接填进地址栏
        const { base, rows } = splitUrlQuery(previewQuery.data.validation.target ?? '')
        setMethod('GET')
        setUrl(base)
        setQueryRows(rows.length > 0 ? rows : [{ ...EMPTY_ROW }])
        setHeaderRows([{ ...EMPTY_ROW }])
        setBodyType('json')
        setBodyText('')
      }
      setRestValues({})
      setResult(null)
      return
    }
    const headers = Object.entries(activeApi.headers ?? {}).map(([key, value]) => ({ key, value }))
    setMethod((activeApi.method || 'GET').toUpperCase())
    // 地址里的 ?a=b 拆到 Query 表格，符合 Postman / Apifox 的使用习惯，编辑参数更直观
    const { base, rows } = splitUrlQuery(activeApi.url)
    setUrl(base)
    setQueryRows(rows.length > 0 ? rows : [{ ...EMPTY_ROW }])
    setHeaderRows(headers.length > 0 ? headers : [{ ...EMPTY_ROW }])
    const contentType = Object.entries(activeApi.headers ?? {}).find(
      ([key]) => key.toLowerCase() === 'content-type',
    )?.[1]
    if (!activeApi.body) {
      setBodyType('none')
    } else if (contentType?.includes('json')) {
      setBodyType('json')
    } else if (contentType?.includes('xml')) {
      setBodyType('xml')
    } else {
      setBodyType('raw')
    }
    setBodyText(activeApi.body ?? '')
    setRestValues({})
    setResult(null)
  }, [activeApi, apis.length, previewQuery.isSuccess])

  /** 地址栏粘贴带 ? 的完整 URL 后，失焦时自动拆成基础地址 + Query 行 */
  const normalizeUrlQuery = () => {
    if (!url.includes('?')) return
    const { base, rows } = splitUrlQuery(url)
    setUrl(base)
    if (rows.length > 0) setQueryRows(rows)
  }

  const restNames = useMemo(() => restPlaceholders(url), [url])

  /** 请求头 = 手工行 + 认证头；手写同名头优先，避免认证覆盖调试者显式设置的值 */
  const composeHeaders = (): Record<string, string> => {
    const headers: Record<string, string> = {}
    for (const row of headerRows) {
      if (row.key.trim()) headers[row.key.trim()] = row.value
    }
    if (authType === 'bearer' && authToken.trim()) {
      headers.Authorization = headers.Authorization || `Bearer ${authToken.trim()}`
    } else if (authType === 'basic' && (basicUser || basicPass)) {
      headers.Authorization = headers.Authorization || basicHeader(basicUser, basicPass)
    } else if (authType === 'apikey' && apiKeyName.trim() && apiKeyValue) {
      headers[apiKeyName.trim()] = headers[apiKeyName.trim()] || apiKeyValue
    }
    return headers
  }

  const composeTimeout = () => {
    const value = Number(timeoutSeconds)
    return Number.isFinite(value) && value > 0 ? value : 15
  }

  /** 本次要发的请求：调试与服务端保存共用同一份，避免「调试的」和「存下来的」不一致 */
  const composeRequest = (): CaseDebugInput => ({
    api_name: activeApi?.name || undefined,
    method,
    url: buildURL(url, restValues, queryRows),
    headers: composeHeaders(),
    body:
      bodyType === 'none'
        ? undefined
        : bodyType === 'form-data' || bodyType === 'x-www-form-urlencoded'
          ? composeFormBody(formRows)
          : bodyText,
    timeout_seconds: composeTimeout(),
    environment: environment || undefined,
    follow_redirects: followRedirects,
    insecure_skip_verify: insecureSkipVerify,
    run_processors: runProcessors,
    run_scripts: runScripts,
  })

  const debug = useMutation({
    // 调试一律交给 Master 直连：环境变量、脚本、前后置处理器都在服务端生效。
    // 以前那个「浏览器本地执行」只是绕 CORS 的权宜手段，换环境才是正解
    mutationFn: () => api.debugCase(caseId, composeRequest()),
    onSuccess: value => {
      setResult(value)
      setResultTab('body')
    },
    onError: error => toast.error(t('cases.debug.debugFailed'), { description: errorText(error) }),
  })

  const saveCase = useMutation({
    mutationFn: (options: { name: string; folderId: string; concurrency: number; requests: number }) => {
      const request = composeRequest()
      return api.saveCaseFromDebug(caseId, {
        name: options.name,
        folder_id: options.folderId || undefined,
        api_name: request.api_name,
        method: request.method,
        url: request.url || '',
        headers: request.headers,
        body: request.body,
        concurrency: options.concurrency,
        requests: options.requests,
        timeout_seconds: request.timeout_seconds,
      })
    },
    onSuccess: ({ case: created }) => {
      toast.success(t('cases.debug.savedAsNewCase'), { description: `${created.name} · ${created.entry}` })
      setSaveOpen(false)
      void queryClient.invalidateQueries({ queryKey: ['cases'] })
    },
    onError: error => toast.error(t('cases.debug.saveFailed'), { description: errorText(error) }),
  })

  const run = useMutation({
    mutationFn: (options: {
      concurrency?: number
      duration_seconds?: number
      requests?: number
      start?: boolean
    }) =>
      api.runCase(caseId, {
        ...options,
        api_name: activeApi?.name || undefined,
      }),
    onSuccess: value => {
      setRunOpen(false)
      if (value.warning) toast.warning(t('cases.lib.createdNotStarted'), { description: value.warning })
      navigate(`/tasks/${value.task_id}`)
    },
    onError: error => toast.error(t('cases.debug.runFailed'), { description: errorText(error) }),
  })

  if (previewQuery.isPending) {
    return (
      <Panel className="flex h-[calc(100dvh-13rem)] min-h-[560px] flex-col">
        <PanelHead title={t('cases.debug.title')} subtitle={t('cases.debug.loadingSubtitle')} />
        <div className="p-4">
          <TableSkeleton rows={4} />
        </div>
      </Panel>
    )
  }

  if (previewQuery.isError) {
    return (
      <Panel className="flex h-[calc(100dvh-13rem)] min-h-[560px] flex-col">
        <PanelHead title={t('cases.debug.title')} subtitle={t('cases.debug.loadFailed')} />
        <div className="grid flex-1 place-items-center p-6">
          <EmptyState
            icon="!"
            title={t('cases.debug.loadFailed')}
            hint={errorText(previewQuery.error)}
            action={
              <div className="mt-3 flex items-center gap-2">
                <button type="button" className="btn btn-sm" onClick={() => navigate('/cases')}>
                  {t('cases.editor.backToLibrary')}
                </button>
                <button type="button" className="btn btn-sm" onClick={() => void previewQuery.refetch()}>
                  {t('cases.common.retry')}
                </button>
              </div>
            }
          />
        </div>
      </Panel>
    )
  }

  const caseName = previewQuery.data.name || caseId
  const flow = flowQuery.data
  const flowNodes = flow?.nodes ?? []
  // 左侧积木链选中的请求节点：多接口按名称匹配，单接口落到唯一的请求积木
  const activeFlowNodeId =
    flowNodes.find(
      node => metaOf(node.type).request && (node.name ?? '') === (activeApi?.name ?? ''),
    )?.id ??
    (apis.length === 0 ? flowNodes.find(node => metaOf(node.type).request)?.id : undefined)
  // 断言规则：接口级优先，其次公共 verify；仅在配置了规则时展示表格
  const verifyRules = activeApi?.verify ?? []

  /** 把 cURL 命令回填到请求行与参数区，等同 v3 的「导入请求」 */
  const applyCurl = () => {
    const parsed = parseCurl(curlText)
    if (!parsed) {
      toast.error(t('cases.debug.curlNoUrl'), { description: t('cases.debug.curlNoUrlDesc') })
      return
    }
    setMethod(parsed.method)
    const { base, rows } = splitUrlQuery(parsed.url)
    setUrl(base)
    setQueryRows(rows.length > 0 ? rows : [{ ...EMPTY_ROW }])
    if (parsed.headers.length > 0) setHeaderRows(parsed.headers)
    if (parsed.body) {
      const trimmed = parsed.body.trim()
      setBodyType(trimmed.startsWith('{') || trimmed.startsWith('[') ? 'json' : 'raw')
      setBodyText(parsed.body)
    }
    setCurlOpen(false)
    setCurlText('')
    toast.success(t('cases.debug.curlImported'), { description: `${parsed.method} ${parsed.url}` })
  }

  return (
    <Panel className="flex h-[calc(100dvh-13rem)] min-h-[600px] flex-col">
      <PanelHead
        title={t('cases.debug.title')}
        subtitle={t('cases.debug.subtitle', { name: caseName, apis: apis.length || 1, nodes: flowNodes.length })}
        actions={
          <>
            <button type="button" className="btn btn-sm btn-ghost"
              onClick={() => navigate(`/cases?caseId=${encodeURIComponent(caseId)}&tab=apis`, { replace: true })}
            >
              <IconArrowLeft size={15} stroke={1.8} /> {t('cases.debug.backToCase')}
            </button>
            <button
              type="button"
              className="btn btn-sm"
              disabled={!url.trim()}
              title={url.trim() ? t('cases.debug.saveTitle') : t('cases.debug.fillUrlFirst')}
              onClick={() => setSaveOpen(true)}
            >
              <IconDeviceFloppy size={14} stroke={1.8} /> {t('cases.debug.saveAsNewCase')}
            </button>
            <button
              type="button"
              className="btn btn-sm btn-primary"
              disabled={!activeApi?.name}
              title={activeApi?.name ? t('cases.debug.runApiTitle') : t('cases.debug.runSingleTitle')}
              onClick={() => setRunOpen(true)}
            >
              <IconPlayerPlay size={14} stroke={1.8} /> {t('cases.debug.runApi')}
            </button>
          </>
        }
      />

      <div className="flex min-h-0 flex-1 max-lg:flex-col">
        {/* 左侧流程积木链：请求与控制块按依赖顺序排列，点请求积木回填右侧表单 */}
        <aside className="flex w-72 shrink-0 flex-col border-r border-border max-lg:w-full max-lg:border-b max-lg:border-r-0">
          <div className="flex items-center justify-between gap-1.5 border-b border-border px-3 py-2 text-xs font-medium text-muted-fg">
            <span className="flex items-center gap-1.5">
              <IconPlugConnected size={14} stroke={1.7} /> {t('cases.debug.flowBlocks', { count: flowNodes.length })}
            </span>
            <button
              type="button"
              className="btn btn-xs btn-ghost"
              title={t('cases.debug.openCanvasTitle')}
              onClick={() => navigate(`/cases?caseId=${encodeURIComponent(caseId)}`)}
            >
              {t('cases.debug.openCanvas')}
            </button>
          </div>
          <div className="min-h-0 flex-1 overflow-auto p-2">
            {flowQuery.isPending ? (
              <p className="px-1 py-2 text-[11px] text-subtle">{t('cases.debug.flowLoading')}</p>
            ) : flowQuery.isError ? (
              <div className="flex flex-col gap-1.5 px-1 py-2 text-[11px] text-subtle">
                <span>{t('cases.debug.flowLoadFailed', { error: errorText(flowQuery.error) })}</span>
                <button type="button" className="btn btn-xs w-fit" onClick={() => void flowQuery.refetch()}>
                  {t('cases.common.retry')}
                </button>
              </div>
            ) : (
              <FlowChain
                flow={flow}
                selectedId={activeFlowNodeId ?? null}
                selectable={node => metaOf(node.type).request}
                onSelect={node => {
                  if (!metaOf(node.type).request) return
                  const name = node.name ?? ''
                  if (name) setSearchParams({ api: name })
                  else setSearchParams({})
                }}
                emptyHint={t('cases.chain.empty')}
              />
            )}
          </div>
        </aside>

        <div className={clsx('flex min-h-0 min-w-0 flex-1', layout === 'vertical' ? 'flex-col' : 'flex-row')}>
          {/* 请求参数区 */}
          <div
            className={clsx(
              'flex min-h-0 flex-col',
              layout === 'vertical' ? 'flex-1 border-b border-border' : 'flex-1 border-r border-border',
            )}
          >
            {/* 一行放下：方法 / 地址 / 导入 cURL / 执行方式 / 发送。
                地址栏给最小宽度，窄屏时它自己换到第二行，不会被压成几十像素 */}
            <div className="flex flex-wrap items-center gap-2 border-b border-border px-3 py-2">
              <Select
                className="input h-8 w-[88px] shrink-0 font-mono text-xs"
                value={method}
                onChange={event => setMethod(event.target.value)}
              >
                {['GET', 'POST', 'PUT', 'PATCH', 'DELETE', 'HEAD', 'OPTIONS'].map(item => (
                  <option key={item} value={item}>
                    {item}
                  </option>
                ))}
              </Select>
              <input
                className="input h-8 min-w-[220px] flex-1 font-mono text-xs"
                value={url}
                onChange={event => setUrl(event.target.value)}
                onBlur={normalizeUrlQuery}
                placeholder="https://example.com/api/users"
              />
              <button
                type="button"
                className={clsx('btn btn-sm shrink-0', curlOpen && 'btn-primary')}
                title={t('cases.debug.curlTitle')}
                onClick={() => setCurlOpen(open => !open)}
              >
                <IconClipboard size={14} stroke={1.8} /> {t('cases.debug.importCurl')}
              </button>
              <button
                type="button"
                className="btn btn-sm shrink-0"
                title={t('cases.debug.codegenTitle')}
                disabled={!url.trim()}
                onClick={() => setCodeOpen(true)}
              >
                <IconCode size={14} stroke={1.8} /> {t('cases.codegen.title')}
              </button>
              <Select
                className="input h-8 w-[132px] shrink-0"
                value={environment}
                title={t('cases.debug.envTitle')}
                onChange={event => setEnvironment(event.target.value)}
              >
                <option value="">{t('cases.debug.defaultEnv')}</option>
                {(previewQuery.data?.environments ?? []).map(name => (
                  <option key={name} value={name}>
                    {name}
                  </option>
                ))}
              </Select>
              <button
                type="button"
                className="btn btn-sm btn-primary shrink-0"
                disabled={debug.isPending || !url.trim()}
                onClick={() => debug.mutate()}
              >
                <IconSend size={14} stroke={1.8} /> {debug.isPending ? t('cases.debug.sending') : t('cases.debug.send')}
              </button>
            </div>

            {curlOpen ? (
              <div className="border-b border-border px-3 py-2">
                <textarea
                  className="input min-h-[96px] w-full font-mono text-[11px]"
                  value={curlText}
                  onChange={event => setCurlText(event.target.value)}
                  placeholder={"curl 'https://api.example.com/users?page=1' \\\n  -H 'Content-Type: application/json' \\\n  -d '{\"name\":\"demo\"}'"}
                />
                <div className="mt-1.5 flex flex-wrap items-center gap-2">
                  <button type="button" className="btn btn-xs btn-primary" onClick={applyCurl}>
                    {t('cases.debug.import')}
                  </button>
                  <button type="button" className="btn btn-xs btn-ghost" onClick={() => setCurlOpen(false)}>
                    {t('cases.common.cancel')}
                  </button>
                  <span className="text-[11px] text-subtle">
                    {t('cases.debug.curlHint')}
                  </span>
                </div>
              </div>
            ) : null}

            <div className="flex items-center gap-2 overflow-x-auto border-b border-border px-3 py-1.5">
              <div className="segmented">
                {REQUEST_TABS.map(item => (
                  <button
                    key={item.value}
                    type="button"
                    className={clsx(item.value === requestTab && 'is-active')}
                    onClick={() => setRequestTab(item.value)}
                  >
                    {t(item.labelKey)}
                  </button>
                ))}
              </div>
              <span className="ml-auto shrink-0 text-[11px] text-subtle">
                {environment
                  ? t('cases.debug.envStatus', { name: environment, timeout: timeoutSeconds || 15 })
                  : t('cases.debug.defaultEnvStatus', { timeout: timeoutSeconds || 15 })}
              </span>
            </div>

            <div className="min-h-0 flex-1 overflow-auto p-3">
              {requestTab === 'basic' ? (
                <div className="grid max-w-3xl gap-3 sm:grid-cols-2">
                  <FieldLabel label={t('cases.debug.field.env')}>
                    <Select
                      className="input h-8"
                      value={environment}
                      onChange={event => setEnvironment(event.target.value)}
                    >
                      <option value="">{t('cases.debug.defaultEnv')}</option>
                      {(previewQuery.data.environments ?? []).map(name => (
                        <option key={name} value={name}>
                          {name}
                        </option>
                      ))}
                    </Select>
                  </FieldLabel>
                  <FieldLabel label={t('cases.debug.field.api')}>
                    <input className="input h-8" value={activeApi?.name || t('cases.debug.topRequest')} readOnly />
                  </FieldLabel>
                  <FieldLabel label={t('cases.debug.field.depends')}>
                    <input
                      className="input h-8"
                      value={activeApi?.depends_on?.join(', ') || '—'}
                      readOnly
                    />
                  </FieldLabel>
                  <FieldLabel label={t('cases.debug.field.weightRepeat')}>
                    <input
                      className="input h-8"
                      value={`${activeApi?.weight || 1} / ${activeApi?.repeat || 1}`}
                      readOnly
                    />
                  </FieldLabel>
                  <FieldLabel label={t('cases.debug.field.caseId')}>
                    <input className="input h-8 font-mono text-xs" value={caseId} readOnly />
                  </FieldLabel>
                </div>
              ) : requestTab === 'headers' ? (
                <KVEditor
                  rows={headerRows}
                  onChange={setHeaderRows}
                  keyPlaceholder="Header"
                  valuePlaceholder={t('cases.debug.headerValuePlaceholder')}
                />
              ) : requestTab === 'body' ? (
                <div className="flex min-h-0 flex-col gap-2">
                  <div className="flex flex-wrap items-center gap-1.5">
                    {BODY_TYPES.map(item => (
                      <button
                        key={item.value}
                        type="button"
                        className={clsx('btn btn-xs', bodyType === item.value && 'btn-primary')}
                        onClick={() => setBodyType(item.value)}
                      >
                        {item.label}
                      </button>
                    ))}
                    {bodyType === 'json' ? (
                      <button
                        type="button"
                        className="btn btn-xs ml-auto"
                        onClick={() => {
                          try {
                            setBodyText(JSON.stringify(JSON.parse(bodyText), null, 2))
                          } catch {
                            toast.error(t('cases.debug.invalidJsonBody'))
                          }
                        }}
                      >
                        {t('cases.debug.format')}
                      </button>
                    ) : null}
                  </div>
                  {bodyType === 'none' ? (
                    <p className="text-xs text-subtle">{t('cases.debug.noBodyHint')}</p>
                  ) : bodyType === 'form-data' || bodyType === 'x-www-form-urlencoded' ? (
                    <div className="flex flex-col gap-2">
                      <FormTable rows={formRows} onChange={setFormRows} />
                      <p className="text-[11px] text-subtle">
                        {bodyType === 'form-data'
                          ? t('cases.debug.formDataHint')
                          : t('cases.debug.encodeHint')}
                      </p>
                    </div>
                  ) : (
                    <div className="flex min-h-0 flex-1 flex-col gap-2">
                      <ConfigEditor
                        value={bodyText}
                        language={
                          bodyType === 'json' ? 'json' : bodyType === 'xml' ? 'xml' : 'text'
                        }
                        onChange={setBodyText}
                        height="260px"
                      />
                      {bodyType === 'json' ? <JsonTreeBody value={bodyText} /> : null}
                    </div>
                  )}
                </div>
              ) : requestTab === 'query' ? (
                <div className="flex flex-col gap-2">
                  <KVEditor
                    rows={queryRows}
                    onChange={setQueryRows}
                    keyPlaceholder={t('cases.debug.queryKeyPlaceholder')}
                    valuePlaceholder={t('cases.debug.queryValuePlaceholder')}
                    showEncode
                  />
                  <p className="text-[11px] text-subtle">
                    {t('cases.debug.queryEncodeHint')}
                  </p>
                  <p className="break-all rounded-[6px] border border-dashed border-border px-2 py-1.5 font-mono text-[11px] text-muted-fg">
                    {t('cases.debug.finalUrl', { url: buildURL(url, restValues, queryRows) || '—' })}
                  </p>
                </div>
              ) : requestTab === 'rest' ? (
                restNames.length === 0 ? (
                  <p className="text-xs text-subtle">{t('cases.debug.noRestHint')}</p>
                ) : (
                  <div className="grid max-w-xl gap-2">
                    {restNames.map(name => (
                      <FieldLabel key={name} label={name}>
                        <input
                          className="input h-8 font-mono text-xs"
                          value={restValues[name] ?? ''}
                          onChange={event =>
                            setRestValues(previous => ({ ...previous, [name]: event.target.value }))
                          }
                          placeholder={t('cases.debug.restPlaceholder', { name })}
                        />
                      </FieldLabel>
                    ))}
                  </div>
                )
              ) : requestTab === 'pre' ? (
                <ProcessorPanel
                  phase="pre"
                  processors={activeApi?.processors?.pre ?? []}
                  runProcessors={runProcessors}
                  onToggle={setRunProcessors}
                  result={result}
                  runScripts={runScripts}
                  onToggleScripts={setRunScripts}
                  scriptEngine={previewQuery.data.script_engine}
                  scriptSource={previewQuery.data.script_request ?? previewQuery.data.script_file}
                />
              ) : requestTab === 'post' ? (
                <ProcessorPanel
                  phase="post"
                  processors={activeApi?.processors?.post ?? []}
                  runProcessors={runProcessors}
                  onToggle={setRunProcessors}
                  result={result}
                  runScripts={runScripts}
                  onToggleScripts={setRunScripts}
                  scriptEngine={previewQuery.data.script_engine}
                  scriptSource={previewQuery.data.script_response ?? previewQuery.data.script_response_file}
                />
              ) : requestTab === 'assert' ? (
                <div className="flex max-w-3xl flex-col gap-2">
                  <p className="text-xs text-muted-fg">
                    {t('cases.debug.assertHint')}
                  </p>
                  {verifyRules.length === 0 ? (
                    <Hint text={t('cases.debug.noAssertHint')} />
                  ) : (
                    <div className="overflow-hidden rounded-[8px] border border-border">
                      <table className="gs-table">
                        <thead>
                          <tr>
                            <th>{t('cases.debug.col.type')}</th>
                            <th>{t('cases.debug.col.expression')}</th>
                            <th>{t('cases.debug.col.condition')}</th>
                            <th>{t('cases.debug.col.expect')}</th>
                            <th>{t('cases.debug.col.description')}</th>
                            <th style={{ width: 72 }}>{t('cases.debug.col.continueOnFailure')}</th>
                          </tr>
                        </thead>
                        <tbody>
                          {verifyRules.map((rule, index) => (
                            <tr key={`${rule.type}-${index}`}>
                              <td className="font-mono text-[11px]">{rule.type}</td>
                              <td className="font-mono text-[11px]">{rule.jsonpath || '—'}</td>
                              <td className="text-[11px] text-muted-fg">{rule.operator || 'eq'}</td>
                              <td className="font-mono text-[11px]">{rule.expect || '—'}</td>
                              <td className="text-[11px] text-subtle">{rule.description || '—'}</td>
                              <td className="cell-muted">{rule.continue_on_failure ? t('cases.debug.yes') : t('cases.debug.no')}</td>
                            </tr>
                          ))}
                        </tbody>
                      </table>
                    </div>
                  )}
                  {result?.assertions?.length ? (
                    <div className="flex flex-col gap-1">
                      <p className="text-xs font-medium">{t('cases.debug.runResultNow')}</p>
                      {result.assertions.map((item, index) => (
                        <div
                          key={`${item.type}-${index}`}
                          className="flex flex-wrap items-center gap-2 rounded-[6px] border border-border px-2 py-1 text-[11px]"
                        >
                          <span className={item.ok ? 'badge badge-good' : 'badge badge-bad'}>
                            {item.ok ? t('cases.debug.passed') : t('cases.debug.failed')}
                          </span>
                          <span className="font-mono">
                            {item.type}
                            {item.jsonpath ? ` · ${item.jsonpath}` : ''}
                          </span>
                          <span className="text-muted-fg">
                            {t('cases.debug.expectActual', { expect: item.expect || '—', actual: item.actual || '—' })}
                          </span>
                          {item.error ? <span className="text-danger">{item.error}</span> : null}
                          {item.message ? <span className="ml-auto text-subtle">{item.message}</span> : null}
                        </div>
                      ))}
                    </div>
                  ) : null}
                </div>
              ) : requestTab === 'settings' ? (
                <div className="flex max-w-xl flex-col gap-3">
                  <FieldLabel label={t('cases.debug.timeoutSeconds')}>
                    <input
                      className="input h-8"
                      value={timeoutSeconds}
                      onChange={event => setTimeoutSeconds(event.target.value)}
                      inputMode="numeric"
                    />
                  </FieldLabel>
                  <label className="flex items-center gap-2 text-xs text-muted-fg">
                    <input
                      type="checkbox"
                      checked={followRedirects}
                      onChange={event => setFollowRedirects(event.target.checked)}
                    />
                    {t('cases.debug.followRedirects')}
                  </label>
                  <label className="flex items-center gap-2 text-xs text-muted-fg">
                    <input
                      type="checkbox"
                      checked={insecureSkipVerify}
                      onChange={event => setInsecureSkipVerify(event.target.checked)}
                    />
                    {t('cases.debug.skipTls')}
                  </label>
                  <p className="text-[11px] text-subtle">
                    {t('cases.debug.settingsHint')}
                  </p>
                </div>
              ) : (
                <div className="flex max-w-xl flex-col gap-3">
                  <FieldLabel label={t('cases.debug.authType')}>
                    <Select
                      className="input h-8"
                      value={authType}
                      onChange={event => setAuthType(event.target.value as AuthType)}
                    >
                      <option value="none">none</option>
                      <option value="bearer">Bearer Token</option>
                      <option value="basic">Basic Auth</option>
                      <option value="apikey">API Key</option>
                    </Select>
                  </FieldLabel>
                  {authType === 'bearer' ? (
                    <FieldLabel label="Token">
                      <input
                        className="input h-8 font-mono text-xs"
                        value={authToken}
                        onChange={event => setAuthToken(event.target.value)}
                        placeholder={t('cases.debug.tokenPlaceholder')}
                      />
                    </FieldLabel>
                  ) : null}
                  {authType === 'basic' ? (
                    <div className="grid gap-2 sm:grid-cols-2">
                      <FieldLabel label={t('cases.debug.username')}>
                        <input
                          className="input h-8"
                          value={basicUser}
                          onChange={event => setBasicUser(event.target.value)}
                        />
                      </FieldLabel>
                      <FieldLabel label={t('cases.debug.password')}>
                        <input
                          className="input h-8"
                          type="password"
                          value={basicPass}
                          onChange={event => setBasicPass(event.target.value)}
                        />
                      </FieldLabel>
                    </div>
                  ) : null}
                  {authType === 'apikey' ? (
                    <div className="grid gap-2 sm:grid-cols-2">
                      <FieldLabel label={t('cases.debug.headerName')}>
                        <input
                          className="input h-8 font-mono text-xs"
                          value={apiKeyName}
                          onChange={event => setAPIKeyName(event.target.value)}
                        />
                      </FieldLabel>
                      <FieldLabel label={t('cases.debug.value')}>
                        <input
                          className="input h-8 font-mono text-xs"
                          value={apiKeyValue}
                          onChange={event => setAPIKeyValue(event.target.value)}
                        />
                      </FieldLabel>
                    </div>
                  ) : null}
                  <p className="text-[11px] text-subtle">{t('cases.debug.authHint')}</p>
                </div>
              )}
            </div>
          </div>

          {/* 响应结果区 */}
          <div className={clsx('flex min-h-0 flex-col', layout === 'vertical' ? 'h-[42%] min-h-[220px]' : 'flex-1')}>
            <div className="flex items-center gap-2 overflow-x-auto border-b border-border px-3 py-1.5">
              {/* 标一行「响应」：上下两条 segmented 长得一样，不标容易分不清谁管请求谁管响应 */}
              <span className="shrink-0 text-[11px] font-medium text-subtle">{t('cases.debug.response')}</span>
              <div className="segmented shrink-0">
                {RESULT_TABS.map(item => (
                  <button
                    key={item.value}
                    type="button"
                    className={clsx(item.value === resultTab && 'is-active')}
                    onClick={() => setResultTab(item.value)}
                  >
                    {t(item.labelKey)}
                  </button>
                ))}
              </div>
              <div className="ml-auto flex items-center gap-2">
                {result && !result.error ? (
                  <>
                    <span className={statusClass(result.status)}>{result.status}</span>
                    <span className="text-[11px] text-muted-fg">{result.elapsed_ms} ms</span>
                    {result.body_bytes ? (
                      <span className="text-[11px] text-subtle">{result.body_bytes} B</span>
                    ) : null}
                    {result.body_truncated ? <span className="text-[11px] text-warning">{t('cases.debug.truncated')}</span> : null}
                  </>
                ) : null}
                <div className="flex items-center gap-1">
                  <button
                    type="button"
                    className={clsx('btn btn-xs btn-ghost', layout === 'vertical' && 'btn-primary')}
                    title={t('cases.debug.layoutVertical')}
                    onClick={() => setLayout('vertical')}
                  >
                    <IconLayoutRows size={13} stroke={1.8} />
                  </button>
                  <button
                    type="button"
                    className={clsx('btn btn-xs btn-ghost', layout === 'horizontal' && 'btn-primary')}
                    title={t('cases.debug.layoutHorizontal')}
                    onClick={() => setLayout('horizontal')}
                  >
                    <IconLayoutColumns size={13} stroke={1.8} />
                  </button>
                </div>
              </div>
            </div>

            <div className="min-h-0 flex-1 overflow-auto p-3">
              {!result ? (
                <div className="grid h-full min-h-[140px] place-items-center rounded-[8px] border border-dashed border-border text-xs text-subtle">
                  {t('cases.debug.emptyResultHint')}
                </div>
              ) : result.error ? (
                <div
                  className="rounded-[8px] border border-border p-3 text-xs text-danger"
                  style={{ background: 'var(--danger-soft)' }}
                >
                  <p className="mb-1 flex items-center gap-1.5 font-medium">
                    <IconAlertTriangle size={13} stroke={1.8} /> {t('cases.debug.requestIncomplete')}
                  </p>
                  <pre className="whitespace-pre-wrap break-all">{result.error}</pre>
                </div>
              ) : resultTab === 'body' ? (
                <ResponseBodyView
                  body={result.body}
                  contentType={Object.entries(result.headers ?? {}).find(
                    ([key]) => key.toLowerCase() === 'content-type',
                  )?.[1]}
                />
              ) : resultTab === 'headers' ? (
                <HeaderTable headers={result.headers} />
              ) : resultTab === 'cookies' ? (
                <CookieList
                  cookies={result.set_cookies}
                  onUseCookie={header => {
                    setHeaderRows(rows => {
                      const next = rows.filter(row => row.key.trim().toLowerCase() !== 'cookie')
                      return [...next, { key: 'Cookie', value: header, encode: true }]
                    })
                    setRequestTab('headers')
                    toast.success(t('cases.debug.cookieWritten'), { description: t('cases.debug.cookieWrittenDesc') })
                  }}
                />
              ) : resultTab === 'request' ? (
                <div className="flex flex-col gap-2">
                  <p className="font-mono text-[11px] text-muted-fg">
                    {result.method} {result.url}
                    {result.environment ? t('cases.debug.envSuffix', { name: result.environment }) : ''}
                  </p>
                  <HeaderTable headers={result.request_headers} empty={t('cases.debug.noRequestHeaders')} />
                  <pre className="whitespace-pre-wrap break-all rounded-[8px] border border-border bg-background p-2.5 font-mono text-[11px]">
                    {result.request_body || t('cases.debug.noRequestBody')}
                  </pre>
                </div>
              ) : resultTab === 'console' ? (
                <Hint
                  text={t('cases.debug.consoleHint')}
                />
              ) : resultTab === 'extract' ? (
                <ExtractorList
                  extractors={activeApi?.extractors ?? []}
                  results={result.extractors ?? []}
                />
              ) : result.assertions?.length ? (
                <div className="flex flex-col gap-1">
                  <p className="mb-0.5 text-xs text-muted-fg">
                    {t('cases.debug.assertionsSummary', {
                      total: result.assertions.length,
                      passed: result.assertions.filter(item => item.ok).length,
                    })}
                  </p>
                  {result.assertions.map((item, index) => (
                    <div
                      key={`${item.type}-${index}`}
                      className="flex flex-wrap items-center gap-2 rounded-[6px] border border-border px-2 py-1 text-[11px]"
                    >
                      <span className={item.ok ? 'badge badge-good' : 'badge badge-bad'}>
                        {item.ok ? t('cases.debug.passed') : t('cases.debug.failed')}
                      </span>
                      <span className="font-mono">
                        {item.type}
                        {item.jsonpath ? ` · ${item.jsonpath}` : ''}
                      </span>
                      <span className="text-muted-fg">
                        {t('cases.debug.expectActual', { expect: item.expect || '—', actual: item.actual || '—' })}
                      </span>
                      {item.error ? <span className="text-danger">{item.error}</span> : null}
                      {item.message ? <span className="ml-auto text-subtle">{item.message}</span> : null}
                    </div>
                  ))}
                </div>
              ) : (
                <Hint
                  text={
                    verifyRules.length > 0
                      ? t('cases.debug.assertionsPendingHint')
                      : t('cases.debug.assertionsNoneHint')
                  }
                />
              )}
            </div>
          </div>
        </div>
      </div>

      <RunCaseDialog
        open={runOpen}
        caseName={activeApi?.name || t('cases.debug.topRequest')}
        apiName={activeApi?.name || undefined}
        pending={run.isPending}
        onClose={() => setRunOpen(false)}
        onSubmit={options => run.mutate(options)}
      />

      <SaveCaseDialog
        open={saveOpen}
        defaultName={`${previewQuery.data.name || t('cases.debug.defaultDebugCaseName')} · ${activeApi?.name || t('cases.debug.topRequest')}`}
        folders={folders}
        pending={saveCase.isPending}
        onClose={() => setSaveOpen(false)}
        onSubmit={options => saveCase.mutate(options)}
      />

      <CodeSnippetDrawer
        open={codeOpen}
        request={
          codeOpen
            ? {
                method,
                url: buildURL(url, restValues, queryRows),
                headers: composeHeaders(),
                body:
                  bodyType === 'none'
                    ? undefined
                    : bodyType === 'form-data' || bodyType === 'x-www-form-urlencoded'
                      ? composeFormBody(formRows)
                      : bodyText,
              }
            : null
        }
        onClose={() => setCodeOpen(false)}
      />
    </Panel>
  )
}

