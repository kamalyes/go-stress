/**
 * 用例库弹窗集合：提交、zip / Git 导入、试跑、从运行记录导入
 *
 * 每个弹窗自己管理表单状态，页面只传「是否打开 + 提交回调」，
 * 这样页面组件不会因为多一个导入入口就膨胀一圈 state
 */
import { Select } from '@/components/select'
import { useEffect, useRef, useState } from 'react'
import { useQuery, useQueryClient } from '@tanstack/react-query'
import { IconFileCode, IconHistory, IconRefresh, IconTrash, IconUpload, IconX } from '@tabler/icons-react'
import clsx from 'clsx'
import { toast } from 'sonner'
import { api, errorText, type CaseItem, type Folder, type PostmanAnalysis, type SwaggerAnalysis } from '@/lib/api'
import { Drawer } from '@/components/drawer'
import { formatTimeAgo } from '@/lib/format'
import { useI18n } from '@/lib/i18n'
import type { CaseRunOptions } from './case-shared'
import { CaseModal } from './case-modal'

/** 提交说明：像 git commit 一样为这次修改留一句话 */
export function CommitDialog({
  open,
  caseName,
  pending,
  onClose,
  onSubmit,
}: {
  open: boolean
  caseName: string
  pending: boolean
  onClose: () => void
  onSubmit: (message: string) => void
}) {
  const { t } = useI18n()
  const [message, setMessage] = useState('')

  useEffect(() => {
    if (open) setMessage(t('cases.dialogs.commit.defaultMessage', { name: caseName }))
  }, [open, caseName, t])

  return (
    <CaseModal
      open={open}
      title={t('cases.dialogs.commit.title')}
      onClose={onClose}
      footer={
        <>
          <button type="button" className="btn btn-sm" onClick={onClose}>
            {t('cases.common.cancel')}
          </button>
          <button
            type="button"
            className="btn btn-sm btn-primary"
            disabled={pending || !message.trim()}
            onClick={() => onSubmit(message.trim())}
          >
            {pending ? t('cases.dialogs.commit.submitting') : t('cases.dialogs.commit.submit')}
          </button>
        </>
      }
    >
      <div className="flex flex-col gap-3">
        <p className="text-sm text-muted-fg">{t('cases.dialogs.commit.hint')}</p>
        <input
          className="input"
          value={message}
          onChange={event => setMessage(event.target.value)}
          placeholder={t('cases.dialogs.commit.placeholder')}
          autoFocus
        />
      </div>
    </CaseModal>
  )
}

/** zip 包导入 */
export function ZipImportDialog({
  open,
  pending,
  onClose,
  onSubmit,
}: {
  open: boolean
  pending: boolean
  onClose: () => void
  onSubmit: (input: { file: File; folder: string; tags: string }) => void
}) {
  const [file, setFile] = useState<File | null>(null)
  const [folder, setFolder] = useState('')
  const [tags, setTags] = useState('')
  const inputRef = useRef<HTMLInputElement>(null)
  const { t } = useI18n()

  useEffect(() => {
    if (!open) return
    setFile(null)
    setFolder('')
    setTags('')
  }, [open])

  return (
    <Drawer
      open={open}
      width={620}
      title={t('cases.dialogs.zip.title')}
      subtitle={t('cases.dialogs.zip.subtitle')}
      onClose={onClose}
      footer={
        <div className="ml-auto flex gap-2">
          <button type="button" className="btn btn-sm" onClick={onClose}>
            {t('cases.common.cancel')}
          </button>
          <button
            type="button"
            className="btn btn-sm btn-primary"
            disabled={!file || pending}
            onClick={() => file && onSubmit({ file, folder, tags })}
          >
            {pending ? t('cases.dialogs.swagger.importing') : t('cases.dialogs.zip.start')}
          </button>
        </div>
      }
    >
      <div className="flex flex-col gap-3">
        <p className="text-sm text-muted-fg">
          {t('cases.dialogs.zip.hint')}
        </p>
        <input
          ref={inputRef}
          type="file"
          accept=".zip"
          className="hidden"
          onChange={event => setFile(event.target.files?.[0] ?? null)}
        />
        <button type="button" className="btn btn-sm" onClick={() => inputRef.current?.click()}>
          <IconUpload size={15} stroke={1.8} /> {file ? file.name : t('cases.dialogs.zip.choose')}
        </button>
        <input
          className="input"
          value={folder}
          onChange={event => setFolder(event.target.value)}
          placeholder={t('cases.dialogs.zip.folderPlaceholder')}
        />
        <input
          className="input"
          value={tags}
          onChange={event => setTags(event.target.value)}
          placeholder={t('cases.dialogs.zip.tagsPlaceholder')}
        />
      </div>
    </Drawer>
  )
}

/** Git 仓库导入 */
export function GitImportDialog({
  open,
  pending,
  onClose,
  onSubmit,
}: {
  open: boolean
  pending: boolean
  onClose: () => void
  onSubmit: (input: { url: string; ref: string; folder: string }) => void
}) {
  const [url, setUrl] = useState('')
  const [ref, setRef] = useState('')
  const [folder, setFolder] = useState('')
  const { t } = useI18n()

  useEffect(() => {
    if (!open) return
    setUrl('')
    setRef('')
    setFolder('')
  }, [open])

  return (
    <Drawer
      open={open}
      width={620}
      title={t('cases.dialogs.git.title')}
      subtitle={t('cases.dialogs.git.subtitle')}
      onClose={onClose}
      footer={
        <div className="ml-auto flex gap-2">
          <button type="button" className="btn btn-sm" onClick={onClose}>
            {t('cases.common.cancel')}
          </button>
          <button
            type="button"
            className="btn btn-sm btn-primary"
            disabled={!url.trim() || pending}
            onClick={() => onSubmit({ url: url.trim(), ref: ref.trim(), folder: folder.trim() })}
          >
            {pending ? t('cases.dialogs.git.cloning') : t('cases.dialogs.git.clone')}
          </button>
        </div>
      }
    >
      <div className="flex flex-col gap-3">
        <input
          className="input"
          value={url}
          onChange={event => setUrl(event.target.value)}
          placeholder="https://github.com/org/repo.git"
        />
        <input
          className="input"
          value={ref}
          onChange={event => setRef(event.target.value)}
          placeholder={t('cases.dialogs.git.refPlaceholder')}
        />
        <input
          className="input"
          value={folder}
          onChange={event => setFolder(event.target.value)}
          placeholder={t('cases.dialogs.git.folderPlaceholder')}
        />
        <p className="text-xs text-muted-fg">
          {t('cases.dialogs.git.hint')}
        </p>
      </div>
    </Drawer>
  )
}

/** 试跑：可用临时并发 / 时长覆盖用例里的值 */
export function RunCaseDialog({
  open,
  caseName,
  apiName,
  pending,
  onClose,
  onSubmit,
}: {
  open: boolean
  caseName: string
  /** 只压某个接口时传入接口名，弹窗里明确提示范围 */
  apiName?: string
  pending: boolean
  onClose: () => void
  onSubmit: (options: CaseRunOptions) => void
}) {
  const [concurrency, setConcurrency] = useState('')
  const [duration, setDuration] = useState('')
  const [start, setStart] = useState(true)
  const { t } = useI18n()

  useEffect(() => {
    if (!open) return
    setConcurrency('')
    setDuration('')
    setStart(true)
  }, [open])

  const submit = () => {
    const concurrencyValue = Number(concurrency)
    const durationValue = Number(duration)
    onSubmit({
      concurrency: Number.isFinite(concurrencyValue) && concurrencyValue > 0 ? concurrencyValue : undefined,
      duration_seconds: Number.isFinite(durationValue) && durationValue > 0 ? durationValue : undefined,
      start,
    })
  }

  return (
    <Drawer
      open={open}
      width={560}
      title={
        apiName
          ? t('cases.dialogs.run.titleApi', { name: apiName })
          : t('cases.dialogs.run.titleCase', { name: caseName })
      }
      subtitle={t('cases.dialogs.run.subtitle')}
      onClose={onClose}
      footer={
        <div className="ml-auto flex gap-2">
          <button type="button" className="btn btn-sm" onClick={onClose}>
            {t('cases.common.cancel')}
          </button>
          <button type="button" className="btn btn-sm btn-primary" disabled={pending} onClick={submit}>
            {start ? t('cases.dialogs.run.createAndStart') : t('cases.dialogs.run.createOnly')}
          </button>
        </div>
      }
    >
      <div className="flex flex-col gap-3">
        <p className="text-sm text-muted-fg">
          {apiName
            ? t('cases.dialogs.run.apiHint', { name: apiName })
            : t('cases.dialogs.run.caseHint')}
        </p>
        <input
          className="input"
          value={concurrency}
          onChange={event => setConcurrency(event.target.value)}
          placeholder={t('cases.dialogs.run.concurrencyPlaceholder')}
          inputMode="numeric"
        />
        <input
          className="input"
          value={duration}
          onChange={event => setDuration(event.target.value)}
          placeholder={t('cases.dialogs.run.durationPlaceholder')}
          inputMode="numeric"
        />
        <label className="flex items-center gap-2 text-sm">
          <input type="checkbox" checked={start} onChange={event => setStart(event.target.checked)} />
          {t('cases.dialogs.run.startNow')}
        </label>
      </div>
    </Drawer>
  )
}

/** 预检缺失变量时就地配置凭证：保存后自动重新预检 */
export function SecretPromptDialog({
  open,
  keys,
  pending,
  onClose,
  onSubmit,
}: {
  open: boolean
  keys: string[]
  pending: boolean
  onClose: () => void
  onSubmit: (values: Record<string, string>) => void
}) {
  const [values, setValues] = useState<Record<string, string>>({})
  const { t } = useI18n()

  useEffect(() => {
    if (!open) return
    const next: Record<string, string> = {}
    for (const key of keys) next[key] = ''
    setValues(next)
  }, [open, keys])

  const filled = Object.entries(values).filter(([, value]) => value.trim())

  return (
    <Drawer
      open={open}
      width={560}
      title={t('cases.dialogs.secret.title')}
      subtitle={t('cases.dialogs.secret.subtitle')}
      onClose={onClose}
      footer={
        <div className="ml-auto flex gap-2">
          <button type="button" className="btn btn-sm" onClick={onClose}>
            {t('cases.common.cancel')}
          </button>
          <button
            type="button"
            className="btn btn-sm btn-primary"
            disabled={pending || filled.length === 0}
            onClick={() => onSubmit(Object.fromEntries(filled.map(([key, value]) => [key, value.trim()])))}
          >
            {pending ? t('cases.dialogs.secret.saving') : t('cases.dialogs.secret.save')}
          </button>
        </div>
      }
    >
      <div className="flex flex-col gap-3">
        <p className="text-sm text-muted-fg">
          {t('cases.dialogs.secret.hint')}
        </p>
        {keys.map(key => (
          <label key={key} className="flex flex-col gap-1">
            <span className="font-mono text-xs text-muted-fg">{key}</span>
            <input
              className="input"
              type="password"
              value={values[key] ?? ''}
              onChange={event =>
                setValues(previous => ({ ...previous, [key]: event.target.value }))
              }
              placeholder={t('cases.dialogs.secret.valuePlaceholder')}
              spellCheck={false}
              autoFocus={keys[0] === key}
            />
          </label>
        ))}
      </div>
    </Drawer>
  )
}

/** 从运行记录转用例 */
export function FromRunDialog({
  open,
  pending,
  onClose,
  onSubmit,
}: {
  open: boolean
  pending: boolean
  onClose: () => void
  onSubmit: (taskId: string) => void
}) {
  const [taskId, setTaskId] = useState('')
  const { t } = useI18n()

  useEffect(() => {
    if (open) setTaskId('')
  }, [open])

  // 弹窗打开时才拉运行记录，避免每进一次用例库就多打一次接口
  const runsQuery = useQuery({
    queryKey: ['runs'],
    queryFn: api.listRuns,
    enabled: open,
  })

  return (
    <Drawer
      open={open}
      width={720}
      title={t('cases.dialogs.fromRun.title')}
      subtitle={t('cases.dialogs.fromRun.subtitle')}
      onClose={onClose}
      footer={
        <div className="ml-auto flex gap-2">
          <button type="button" className="btn btn-sm" onClick={onClose}>
            {t('cases.common.cancel')}
          </button>
          <button
            type="button"
            className="btn btn-sm btn-primary"
            disabled={!taskId || pending}
            onClick={() => onSubmit(taskId)}
          >
            {t('cases.dialogs.fromRun.generate')}
          </button>
        </div>
      }
    >
      <div className="flex max-h-[320px] flex-col gap-1 overflow-y-auto">
        {runsQuery.isPending ? (
          <span className="text-sm text-muted-fg">{t('cases.dialogs.fromRun.loading')}</span>
        ) : (runsQuery.data?.runs ?? []).length === 0 ? (
          <span className="text-sm text-muted-fg">{t('cases.dialogs.fromRun.empty')}</span>
        ) : (
          (runsQuery.data?.runs ?? []).map(run => (
            <button
              type="button"
              key={run.task_id}
              className={clsx('nav-item w-full justify-start gap-2', run.task_id === taskId && 'is-active')}
              onClick={() => setTaskId(run.task_id)}
            >
              <IconHistory size={15} stroke={1.7} className="shrink-0" />
              <span className="flex min-w-0 flex-col items-start">
                <span className="w-full truncate text-left text-xs">{run.task_id}</span>
                <span className="w-full truncate text-left text-[11px] text-subtle">
                  {run.protocol} · {run.target || '—'} · {formatTimeAgo(run.started_at || run.created_at)}
                </span>
              </span>
            </button>
          ))
        )}
      </div>
    </Drawer>
  )
}

export type SwaggerImportInput = {
  file?: File
  source?: string
  base_url?: string
  filter?: string
  name?: string
  folder_id?: string
  interval_minutes?: number
  order?: number[]
  variables?: Record<string, string>
  target?: 'case' | 'definition'
  mode?: 'overwrite' | 'skip'
}

/**
 * Swagger / OpenAPI 导入弹窗
 *
 * 接口定义与用例是两个入口、两套文案：调用方通过 purpose 固定落点，
 * 弹窗内只保留来源选择、基础设置、同名处理或定时同步，不再混着「导入到 用例 / 接口定义」。
 */
export function SwaggerImportDialog({
  open,
  purpose,
  folders,
  pending,
  onClose,
  onSubmit,
}: {
  open: boolean
  purpose: 'case' | 'definition'
  folders: Folder[]
  pending: boolean
  onClose: () => void
  onSubmit: (input: SwaggerImportInput) => void
}) {
  const [mode, setMode] = useState<'file' | 'url'>('file')
  const [defMode, setDefMode] = useState<'overwrite' | 'skip'>('overwrite')
  const [file, setFile] = useState<File | null>(null)
  const [dragging, setDragging] = useState(false)
  const [source, setSource] = useState('')
  const [name, setName] = useState('')
  const [folderId, setFolderId] = useState('')
  const [baseUrl, setBaseUrl] = useState('')
  const [filter, setFilter] = useState('')
  const [scheduled, setScheduled] = useState(false)
  const [intervalMinutes, setIntervalMinutes] = useState('60')
  const [analysis, setAnalysis] = useState<SwaggerAnalysis | null>(null)
  const [order, setOrder] = useState<number[]>([])
  const [variables, setVariables] = useState<Record<string, string>>({})
  const [analyzing, setAnalyzing] = useState(false)
  const inputRef = useRef<HTMLInputElement>(null)
  const { t } = useI18n()

  const isDefinition = purpose === 'definition'

  useEffect(() => {
    if (!open) return
    setMode('file')
    setDefMode('overwrite')
    setFile(null)
    setDragging(false)
    setSource('')
    setName('')
    setFolderId('')
    setBaseUrl('')
    setFilter('')
    setScheduled(false)
    setIntervalMinutes('60')
    setAnalysis(null)
    setOrder([])
    setVariables({})
    setAnalyzing(false)
  }, [open])

  const pickFile = (picked: File | null) => {
    setFile(picked)
    if (picked && !name) {
      setName(picked.name.replace(/\.(json|ya?ml)$/i, ''))
    }
    setAnalysis(null)
    setOrder([])
  }

  const operations = analysis?.operations ?? []
  const selectedSet = new Set(order)

  /** 解析文档：拉取接口清单，允许像向导一样勾选并排序要导入的接口 */
  const analyzeDocument = async () => {
    setAnalyzing(true)
    try {
      let content = source.trim()
      if (mode === 'file') {
        if (!file) {
          toast.error(t('cases.dialogs.swagger.chooseFile'))
          return
        }
        content = await file.text()
      }
      if (!content) {
        toast.error(t('cases.dialogs.swagger.needSource'))
        return
      }
      const result = await api.analyzeSwagger({ source: content, base_url: baseUrl.trim() || undefined, filter: filter.trim() || undefined })
      const ops = result.operations ?? []
      if (ops.length === 0) {
        toast.error(t('cases.dialogs.swagger.noApis'))
        return
      }
      setAnalysis(result)
      setOrder(ops.map(item => item.index))
      setVariables(
        Object.fromEntries(Object.entries(result.variables ?? {}).map(([key, value]) => [key, String(value ?? '')])),
      )
      if (!baseUrl.trim() && result.base_url) setBaseUrl(result.base_url)
      toast.success(t('cases.dialogs.swagger.parsed', { count: ops.length }))
    } catch (error) {
      toast.error(t('cases.dialogs.swagger.analyzeFailed'), { description: errorText(error) })
    } finally {
      setAnalyzing(false)
    }
  }

  const toggleOperation = (index: number) => {
    setOrder(prev => (prev.includes(index) ? prev.filter(item => item !== index) : [...prev, index]))
  }

  const moveOperation = (position: number, delta: number) => {
    setOrder(prev => {
      const target = position + delta
      if (target < 0 || target >= prev.length) return prev
      const next = [...prev]
      ;[next[position], next[target]] = [next[target], next[position]]
      return next
    })
  }

  const intervalValue = Number(intervalMinutes)
  const ready = mode === 'file' ? Boolean(file) : Boolean(source.trim())

  return (
    <Drawer
      open={open}
      width={760}
      title={
        isDefinition
          ? t('cases.dialogs.swagger.titleDefinition')
          : t('cases.dialogs.swagger.titleCase')
      }
      subtitle={t('cases.dialogs.swagger.subtitle')}
      onClose={onClose}
      footer={
        <div className="ml-auto flex gap-2">
          <button type="button" className="btn btn-sm" onClick={onClose}>
            {t('cases.common.cancel')}
          </button>
          <button
            type="button"
            className="btn btn-sm btn-primary"
            disabled={!ready || pending || (analysis ? order.length === 0 : false)}
            onClick={() =>
              onSubmit({
                file: mode === 'file' ? (file ?? undefined) : undefined,
                source: mode === 'url' ? source.trim() : undefined,
                base_url: baseUrl.trim() || undefined,
                filter: filter.trim() || undefined,
                name: name.trim() || undefined,
                folder_id: folderId || undefined,
                interval_minutes:
                  !isDefinition && mode === 'url' && scheduled && intervalValue >= 5
                    ? intervalValue
                    : undefined,
                order: analysis ? order : undefined,
                variables: analysis ? variables : undefined,
                target: purpose,
                mode: isDefinition ? defMode : undefined,
              })
            }
          >
            {pending
              ? t('cases.dialogs.swagger.importing')
              : isDefinition
                ? t('cases.dialogs.swagger.startDefinition')
                : t('cases.dialogs.swagger.startCase')}
          </button>
        </div>
      }
    >
      <div className="swagger-dialog">
        <p className="swagger-dialog-lead">
          {isDefinition
            ? t('cases.dialogs.swagger.leadDefinition')
            : t('cases.dialogs.swagger.leadCase')}
        </p>

        <section className="swagger-dialog-section">
          <div className="swagger-dialog-section-head">
            <span className="swagger-dialog-section-title">{t('cases.dialogs.swagger.source')}</span>
            <div className="segmented">
              <button
                type="button"
                className={clsx(mode === 'file' && 'is-active')}
                onClick={() => setMode('file')}
              >
                {t('cases.dialogs.swagger.upload')}
              </button>
              <button
                type="button"
                className={clsx(mode === 'url' && 'is-active')}
                onClick={() => setMode('url')}
              >
                {t('cases.dialogs.swagger.sourceUrl')}
              </button>
            </div>
          </div>

          {mode === 'file' ? (
            <>
              <input
                ref={inputRef}
                type="file"
                accept=".json,.yaml,.yml"
                className="hidden"
                onChange={event => pickFile(event.target.files?.[0] ?? null)}
              />
              {file ? (
                <div className="swagger-file-chip">
                  <span className="swagger-file-chip-icon">
                    <IconFileCode size={18} stroke={1.8} />
                  </span>
                  <span className="min-w-0 flex-1">
                    <span className="block truncate text-xs font-medium text-foreground">{file.name}</span>
                    <span className="block text-[11px] text-subtle">
                      {t('cases.dialogs.swagger.kbReplace', { size: (file.size / 1024).toFixed(1) })}
                    </span>
                  </span>
                  <button type="button" className="btn btn-xs" onClick={() => inputRef.current?.click()}>
                    {t('cases.dialogs.swagger.replace')}
                  </button>
                  <button
                    type="button"
                    className="btn btn-xs btn-ghost"
                    title={t('cases.dialogs.swagger.removeFile')}
                    onClick={() => pickFile(null)}
                  >
                    <IconX size={13} stroke={1.8} />
                  </button>
                </div>
              ) : (
                <button
                  type="button"
                  className={clsx('swagger-dropzone', dragging && 'is-dragging')}
                  onClick={() => inputRef.current?.click()}
                  onDragOver={event => {
                    event.preventDefault()
                    setDragging(true)
                  }}
                  onDragLeave={() => setDragging(false)}
                  onDrop={event => {
                    event.preventDefault()
                    setDragging(false)
                    pickFile(event.dataTransfer.files?.[0] ?? null)
                  }}
                >
                  <span className="swagger-dropzone-icon">
                    <IconUpload size={20} stroke={1.7} />
                  </span>
                  <span className="text-xs font-medium text-foreground">
                    {t('cases.dialogs.swagger.dropText')}
                  </span>
                  <span className="text-[11px] text-subtle">
                    {t('cases.dialogs.swagger.supportedFile')}
                  </span>
                </button>
              )}
            </>
          ) : (
            <div className="flex flex-col gap-1.5">
              <textarea
                className="input min-h-[108px] font-mono text-[11px]"
                value={source}
                onChange={event => setSource(event.target.value)}
                placeholder={t('cases.dialogs.swagger.sourcePlaceholder')}
              />
              <span className="text-[11px] text-subtle">
                {t('cases.dialogs.swagger.sourceHint')}
              </span>
            </div>
          )}
        </section>

        <section className="swagger-dialog-section">
          <div className="swagger-dialog-section-head">
            <span className="swagger-dialog-section-title">
              {t('cases.dialogs.swagger.baseSettings')}
            </span>
          </div>
          <div className="swagger-field-grid">
            <label className="swagger-field">
              <span>
                {isDefinition
                  ? t('cases.dialogs.swagger.nameOptional')
                  : t('cases.dialogs.swagger.caseNameOptional')}
              </span>
              <input
                className="input h-9"
                value={name}
                onChange={event => setName(event.target.value)}
                placeholder={t('cases.dialogs.swagger.namePlaceholder')}
              />
            </label>
            <label className="swagger-field">
              <span>
                {isDefinition
                  ? t('cases.dialogs.swagger.folderDefinition')
                  : t('cases.dialogs.swagger.folderCase')}
              </span>
              <Select
                className="input h-9"
                value={folderId}
                onChange={event => setFolderId(event.target.value)}
              >
                <option value="">
                  {isDefinition
                    ? t('cases.dialogs.swagger.folderRootDefinition')
                    : t('cases.dialogs.swagger.folderRootCase')}
                </option>
                {folders.map(folder => (
                  <option key={folder.id} value={folder.id}>
                    {folder.path || folder.name}
                  </option>
                ))}
              </Select>
            </label>
            <label className="swagger-field">
              <span>{t('cases.dialogs.swagger.baseUrl')}</span>
              <input
                className="input h-9"
                value={baseUrl}
                onChange={event => setBaseUrl(event.target.value)}
                placeholder={t('cases.dialogs.swagger.baseUrlPlaceholder')}
              />
            </label>
            <label className="swagger-field">
              <span>{t('cases.dialogs.swagger.filter')}</span>
              <input
                className="input h-9"
                value={filter}
                onChange={event => setFilter(event.target.value)}
                placeholder={t('cases.dialogs.swagger.filterPlaceholder')}
              />
            </label>
          </div>
          <div className="mt-3 flex flex-wrap items-center gap-2">
            <button
              type="button"
              className="btn btn-sm"
              disabled={!ready || analyzing}
              onClick={() => void analyzeDocument()}
            >
              {analyzing
                ? t('cases.dialogs.swagger.analyzing')
                : analysis
                  ? t('cases.dialogs.swagger.reanalyze')
                  : t('cases.dialogs.swagger.analyze')}
            </button>
            <span className="hint">
              {analysis
                ? t('cases.dialogs.swagger.analyzedSelected', {
                    total: operations.length,
                    selected: order.length,
                  })
                : t('cases.dialogs.swagger.analyzeHint')}
            </span>
          </div>
        </section>

        {analysis ? (
          <section className="swagger-dialog-section">
            <div className="swagger-dialog-section-head">
              <span className="swagger-dialog-section-title">
                {t('cases.dialogs.swagger.operationSelect', {
                  selected: order.length,
                  total: operations.length,
                })}
              </span>
              <div className="flex gap-1.5">
                <button
                  type="button"
                  className="btn btn-xs"
                  onClick={() => setOrder(operations.map(item => item.index))}
                >
                  {t('cases.dialogs.swagger.selectAll')}
                </button>
                <button type="button" className="btn btn-xs" onClick={() => setOrder([])}>
                  {t('cases.dialogs.swagger.clear')}
                </button>
              </div>
            </div>
            <ol className="flex max-h-56 flex-col gap-1 overflow-auto">
              {order.map((index, position) => {
                const operation = operations.find(item => item.index === index)
                if (!operation) return null
                return (
                  <li key={index} className="flex items-center gap-2 rounded-md border border-border px-2 py-1 text-xs">
                    <input
                      type="checkbox"
                      checked
                      onChange={() => toggleOperation(index)}
                    />
                    <span className="mono shrink-0 rounded bg-muted px-1.5 py-0.5 text-[11px]">
                      {operation.method}
                    </span>
                    <span className="min-w-0 flex-1 truncate" title={operation.path}>
                      {operation.path}
                    </span>
                    <button
                      type="button"
                      className="btn btn-xs btn-ghost"
                      disabled={position === 0}
                      onClick={() => moveOperation(position, -1)}
                    >
                      ↑
                    </button>
                    <button
                      type="button"
                      className="btn btn-xs btn-ghost"
                      disabled={position === order.length - 1}
                      onClick={() => moveOperation(position, 1)}
                    >
                      ↓
                    </button>
                  </li>
                )
              })}
              {operations
                .filter(item => !selectedSet.has(item.index))
                .map(operation => (
                  <li
                    key={operation.index}
                    className="flex items-center gap-2 rounded-md border border-dashed border-border px-2 py-1 text-xs text-subtle"
                  >
                    <input type="checkbox" checked={false} onChange={() => toggleOperation(operation.index)} />
                    <span className="mono shrink-0 rounded bg-muted px-1.5 py-0.5 text-[11px]">
                      {operation.method}
                    </span>
                    <span className="min-w-0 flex-1 truncate" title={operation.path}>
                      {operation.path}
                    </span>
                  </li>
                ))}
            </ol>
            {Object.keys(variables).length > 0 ? (
              <div className="mt-3 flex flex-col gap-1.5">
                <span className="text-xs font-medium text-foreground">
                  {t('cases.dialogs.swagger.variableDefaults')}
                </span>
                <div className="grid max-h-40 grid-cols-2 gap-1.5 overflow-auto">
                  {Object.entries(variables).map(([key, value]) => (
                    <label key={key} className="flex items-center gap-1.5 text-xs">
                      <span className="mono w-28 shrink-0 truncate" title={key}>
                        {key}
                      </span>
                      <input
                        className="input h-8"
                        value={value}
                        placeholder={t('cases.dialogs.swagger.variableValue')}
                        onChange={event =>
                          setVariables(prev => ({ ...prev, [key]: event.target.value }))
                        }
                      />
                    </label>
                  ))}
                </div>
              </div>
            ) : null}
          </section>
        ) : null}

        {isDefinition ? (
          <section className="swagger-dialog-section">
            <div className="swagger-dialog-section-head">
              <span className="swagger-dialog-section-title">
                {t('cases.dialogs.swagger.sameName')}
              </span>
            </div>
            <div className="swagger-choice-grid">
              {[
                {
                  value: 'overwrite' as const,
                  title: t('cases.dialogs.swagger.overwriteTitle'),
                  description: t('cases.dialogs.swagger.overwriteDesc'),
                },
                {
                  value: 'skip' as const,
                  title: t('cases.dialogs.swagger.skipTitle'),
                  description: t('cases.dialogs.swagger.skipDesc'),
                },
              ].map(option => (
                <button
                  key={option.value}
                  type="button"
                  className={clsx(
                    'swagger-choice',
                    defMode === option.value && 'is-active',
                  )}
                  onClick={() => setDefMode(option.value)}
                >
                  <span className="swagger-choice-title">{option.title}</span>
                  <span className="swagger-choice-desc">{option.description}</span>
                </button>
              ))}
            </div>
          </section>
        ) : null}

        {!isDefinition && mode === 'url' ? (
          <section className="swagger-dialog-section">
            <div className="swagger-dialog-section-head">
              <span className="swagger-dialog-section-title">
                {t('cases.dialogs.swagger.schedule')}
              </span>
            </div>
            <div className="swagger-schedule-box">
              <label className="flex items-start gap-2 text-xs text-foreground">
                <input
                  type="checkbox"
                  className="mt-0.5"
                  checked={scheduled}
                  onChange={event => setScheduled(event.target.checked)}
                />
                <span>
                  {t('cases.dialogs.swagger.scheduleLabel')}
                  <span className="mt-0.5 block text-[11px] font-normal text-subtle">
                    {t('cases.dialogs.swagger.scheduleHint')}
                  </span>
                </span>
              </label>
              {scheduled ? (
                <label className="flex items-center gap-2 text-xs text-muted-fg">
                  {t('cases.dialogs.swagger.every')}
                  <input
                    className="input h-8 w-24"
                    value={intervalMinutes}
                    onChange={event => setIntervalMinutes(event.target.value)}
                    inputMode="numeric"
                  />
                  {t('cases.dialogs.swagger.minutesSync')}
                </label>
              ) : null}
            </div>
          </section>
        ) : null}
      </div>
    </Drawer>
  )
}

export type PostmanImportInput = {
  file?: File
  source?: string
  base_url?: string
  filter?: string
  name?: string
  folder_id?: string
  order?: number[]
  variables?: Record<string, string>
  target?: 'case' | 'definition'
  mode?: 'overwrite' | 'skip'
}

/**
 * Postman Collection 导入弹窗
 *
 * 与 Swagger 导入保持同一套交互：文件 / 地址两种来源，用例与接口定义复用同一个组件，
 * 只是把「文档」文案换成「Collection」，并按 Postman 文件夹自动归类。
 */
export function PostmanImportDialog({
  open,
  purpose,
  folders,
  pending,
  onClose,
  onSubmit,
}: {
  open: boolean
  purpose: 'case' | 'definition'
  folders: Folder[]
  pending: boolean
  onClose: () => void
  onSubmit: (input: PostmanImportInput) => void
}) {
  const [mode, setMode] = useState<'file' | 'url'>('file')
  const [defMode, setDefMode] = useState<'overwrite' | 'skip'>('overwrite')
  const [file, setFile] = useState<File | null>(null)
  const [dragging, setDragging] = useState(false)
  const [source, setSource] = useState('')
  const [name, setName] = useState('')
  const [folderId, setFolderId] = useState('')
  const [baseUrl, setBaseUrl] = useState('')
  const [filter, setFilter] = useState('')
  const [analysis, setAnalysis] = useState<PostmanAnalysis | null>(null)
  const [order, setOrder] = useState<number[]>([])
  const [variables, setVariables] = useState<Record<string, string>>({})
  const [analyzing, setAnalyzing] = useState(false)
  const inputRef = useRef<HTMLInputElement>(null)
  const { t } = useI18n()

  const isDefinition = purpose === 'definition'
  const requests = analysis?.requests ?? []
  const selectedSet = new Set(order)

  useEffect(() => {
    if (!open) return
    setMode('file')
    setDefMode('overwrite')
    setFile(null)
    setDragging(false)
    setSource('')
    setName('')
    setFolderId('')
    setBaseUrl('')
    setFilter('')
    setAnalysis(null)
    setOrder([])
    setVariables({})
    setAnalyzing(false)
  }, [open])

  const pickFile = (picked: File | null) => {
    setFile(picked)
    if (picked && !name) {
      setName(picked.name.replace(/\.(json)$/i, ''))
    }
    setAnalysis(null)
    setOrder([])
  }

  const analyzeCollection = async () => {
    setAnalyzing(true)
    try {
      let content = source.trim()
      if (mode === 'file') {
        if (!file) {
          toast.error(t('cases.dialogs.postman.chooseFile'))
          return
        }
        content = await file.text()
      }
      if (!content) {
        toast.error(t('cases.dialogs.postman.needSource'))
        return
      }
      const result = await api.analyzePostman({
        source: content,
        base_url: baseUrl.trim() || undefined,
        filter: filter.trim() || undefined,
      })
      const list = result.requests ?? []
      if (list.length === 0) {
        toast.error(t('cases.dialogs.postman.noRequests'))
        return
      }
      setAnalysis(result)
      setOrder(list.map(item => item.index ?? 0))
      setVariables(
        Object.fromEntries(Object.entries(result.variables ?? {}).map(([key, value]) => [key, String(value ?? '')])),
      )
      if (!baseUrl.trim() && result.base_url) setBaseUrl(result.base_url)
      toast.success(t('cases.dialogs.postman.parsed', { count: list.length }))
    } catch (error) {
      toast.error(t('cases.dialogs.postman.analyzeFailed'), { description: errorText(error) })
    } finally {
      setAnalyzing(false)
    }
  }

  const toggleRequest = (index: number) => {
    setOrder(prev => (prev.includes(index) ? prev.filter(item => item !== index) : [...prev, index]))
  }

  const moveRequest = (position: number, delta: number) => {
    setOrder(prev => {
      const target = position + delta
      if (target < 0 || target >= prev.length) return prev
      const next = [...prev]
      ;[next[position], next[target]] = [next[target], next[position]]
      return next
    })
  }

  const ready = mode === 'file' ? Boolean(file) : Boolean(source.trim())

  return (
    <Drawer
      open={open}
      width={760}
      title={
        isDefinition
          ? t('cases.dialogs.postman.titleDefinition')
          : t('cases.dialogs.postman.titleCase')
      }
      subtitle={t('cases.dialogs.postman.subtitle')}
      onClose={onClose}
      footer={
        <div className="ml-auto flex gap-2">
          <button type="button" className="btn btn-sm" onClick={onClose}>
            {t('cases.common.cancel')}
          </button>
          <button
            type="button"
            className="btn btn-sm btn-primary"
            disabled={!ready || pending || (analysis ? order.length === 0 : false)}
            onClick={() =>
              onSubmit({
                file: mode === 'file' ? (file ?? undefined) : undefined,
                source: mode === 'url' ? source.trim() : undefined,
                base_url: baseUrl.trim() || undefined,
                filter: filter.trim() || undefined,
                name: name.trim() || undefined,
                folder_id: folderId || undefined,
                order: analysis ? order : undefined,
                variables: analysis ? variables : undefined,
                target: purpose,
                mode: isDefinition ? defMode : undefined,
              })
            }
          >
            {pending
              ? t('cases.dialogs.swagger.importing')
              : isDefinition
                ? t('cases.dialogs.swagger.startDefinition')
                : t('cases.dialogs.swagger.startCase')}
          </button>
        </div>
      }
    >
      <div className="swagger-dialog">
        <p className="swagger-dialog-lead">
          {isDefinition
            ? t('cases.dialogs.postman.leadDefinition')
            : t('cases.dialogs.postman.leadCase')}
        </p>

        <section className="swagger-dialog-section">
          <div className="swagger-dialog-section-head">
            <span className="swagger-dialog-section-title">{t('cases.dialogs.postman.source')}</span>
            <div className="segmented">
              <button
                type="button"
                className={clsx(mode === 'file' && 'is-active')}
                onClick={() => setMode('file')}
              >
                {t('cases.dialogs.swagger.upload')}
              </button>
              <button
                type="button"
                className={clsx(mode === 'url' && 'is-active')}
                onClick={() => setMode('url')}
              >
                {t('cases.dialogs.postman.sourceUrl')}
              </button>
            </div>
          </div>

          {mode === 'file' ? (
            <>
              <input
                ref={inputRef}
                type="file"
                accept=".json"
                className="hidden"
                onChange={event => pickFile(event.target.files?.[0] ?? null)}
              />
              {file ? (
                <div className="swagger-file-chip">
                  <span className="swagger-file-chip-icon">
                    <IconFileCode size={18} stroke={1.8} />
                  </span>
                  <span className="min-w-0 flex-1">
                    <span className="block truncate text-xs font-medium text-foreground">{file.name}</span>
                    <span className="block text-[11px] text-subtle">
                      {t('cases.dialogs.swagger.kbReplace', { size: (file.size / 1024).toFixed(1) })}
                    </span>
                  </span>
                  <button type="button" className="btn btn-xs" onClick={() => inputRef.current?.click()}>
                    {t('cases.dialogs.swagger.replace')}
                  </button>
                  <button
                    type="button"
                    className="btn btn-xs btn-ghost"
                    title={t('cases.dialogs.swagger.removeFile')}
                    onClick={() => pickFile(null)}
                  >
                    <IconX size={13} stroke={1.8} />
                  </button>
                </div>
              ) : (
                <button
                  type="button"
                  className={clsx('swagger-dropzone', dragging && 'is-dragging')}
                  onClick={() => inputRef.current?.click()}
                  onDragOver={event => {
                    event.preventDefault()
                    setDragging(true)
                  }}
                  onDragLeave={() => setDragging(false)}
                  onDrop={event => {
                    event.preventDefault()
                    setDragging(false)
                    pickFile(event.dataTransfer.files?.[0] ?? null)
                  }}
                >
                  <span className="swagger-dropzone-icon">
                    <IconUpload size={20} stroke={1.7} />
                  </span>
                  <span className="text-xs font-medium text-foreground">
                    {t('cases.dialogs.postman.dropText')}
                  </span>
                  <span className="text-[11px] text-subtle">
                    {t('cases.dialogs.postman.supportedFile')}
                  </span>
                </button>
              )}
            </>
          ) : (
            <div className="flex flex-col gap-1.5">
              <textarea
                className="input min-h-[108px] font-mono text-[11px]"
                value={source}
                onChange={event => setSource(event.target.value)}
                placeholder={t('cases.dialogs.postman.sourcePlaceholder')}
              />
              <span className="text-[11px] text-subtle">
                {t('cases.dialogs.postman.sourceHint')}
              </span>
            </div>
          )}
        </section>

        <section className="swagger-dialog-section">
          <div className="swagger-dialog-section-head">
            <span className="swagger-dialog-section-title">
              {t('cases.dialogs.swagger.baseSettings')}
            </span>
          </div>
          <div className="swagger-field-grid">
            <label className="swagger-field">
              <span>
                {isDefinition
                  ? t('cases.dialogs.swagger.nameOptional')
                  : t('cases.dialogs.swagger.caseNameOptional')}
              </span>
              <input
                className="input h-9"
                value={name}
                onChange={event => setName(event.target.value)}
                placeholder={t('cases.dialogs.postman.namePlaceholder')}
              />
            </label>
            <label className="swagger-field">
              <span>
                {isDefinition
                  ? t('cases.dialogs.swagger.folderDefinition')
                  : t('cases.dialogs.swagger.folderCase')}
              </span>
              <Select
                className="input h-9"
                value={folderId}
                onChange={event => setFolderId(event.target.value)}
              >
                <option value="">
                  {isDefinition
                    ? t('cases.dialogs.postman.folderRootDefinition')
                    : t('cases.dialogs.postman.folderRootCase')}
                </option>
                {folders.map(folder => (
                  <option key={folder.id} value={folder.id}>
                    {folder.path || folder.name}
                  </option>
                ))}
              </Select>
            </label>
            <label className="swagger-field">
              <span>{t('cases.dialogs.swagger.baseUrl')}</span>
              <input
                className="input h-9"
                value={baseUrl}
                onChange={event => setBaseUrl(event.target.value)}
                placeholder={t('cases.dialogs.postman.baseUrlPlaceholder')}
              />
            </label>
            <label className="swagger-field">
              <span>{t('cases.dialogs.postman.filter')}</span>
              <input
                className="input h-9"
                value={filter}
                onChange={event => setFilter(event.target.value)}
                placeholder={t('cases.dialogs.postman.filterPlaceholder')}
              />
            </label>
          </div>
          <div className="mt-3 flex flex-wrap items-center gap-2">
            <button
              type="button"
              className="btn btn-sm"
              disabled={!ready || analyzing}
              onClick={() => void analyzeCollection()}
            >
              {analyzing
                ? t('cases.dialogs.swagger.analyzing')
                : analysis
                  ? t('cases.dialogs.postman.reanalyze')
                  : t('cases.dialogs.postman.analyze')}
            </button>
            <span className="hint">
              {analysis
                ? t('cases.dialogs.postman.analyzedSelected', {
                    total: requests.length,
                    selected: order.length,
                  })
                : t('cases.dialogs.postman.analyzeHint')}
            </span>
          </div>
        </section>

        {analysis ? (
          <section className="swagger-dialog-section">
            <div className="swagger-dialog-section-head">
              <span className="swagger-dialog-section-title">
                {t('cases.dialogs.postman.requestSelect', {
                  selected: order.length,
                  total: requests.length,
                })}
              </span>
              <div className="flex gap-1.5">
                <button
                  type="button"
                  className="btn btn-xs"
                  onClick={() => setOrder(requests.map(item => item.index ?? 0))}
                >
                  {t('cases.dialogs.swagger.selectAll')}
                </button>
                <button type="button" className="btn btn-xs" onClick={() => setOrder([])}>
                  {t('cases.dialogs.swagger.clear')}
                </button>
              </div>
            </div>
            <ol className="flex max-h-56 flex-col gap-1 overflow-auto">
              {order.map((index, position) => {
                const request = requests.find(item => item.index === index)
                if (!request) return null
                return (
                  <li key={index} className="flex items-center gap-2 rounded-md border border-border px-2 py-1 text-xs">
                    <input type="checkbox" checked onChange={() => toggleRequest(index)} />
                    <span className="mono shrink-0 rounded bg-muted px-1.5 py-0.5 text-[11px]">
                      {request.method}
                    </span>
                    <span className="min-w-0 flex-1 truncate" title={request.path || request.url}>
                      {request.name || request.path || request.url}
                    </span>
                    {request.folder ? (
                      <span className="shrink-0 text-[11px] text-subtle">{request.folder}</span>
                    ) : null}
                    <button
                      type="button"
                      className="btn btn-xs btn-ghost"
                      disabled={position === 0}
                      onClick={() => moveRequest(position, -1)}
                    >
                      ↑
                    </button>
                    <button
                      type="button"
                      className="btn btn-xs btn-ghost"
                      disabled={position === order.length - 1}
                      onClick={() => moveRequest(position, 1)}
                    >
                      ↓
                    </button>
                  </li>
                )
              })}
              {requests
                .filter(item => !selectedSet.has(item.index ?? 0))
                .map(request => (
                  <li
                    key={request.index}
                    className="flex items-center gap-2 rounded-md border border-dashed border-border px-2 py-1 text-xs text-subtle"
                  >
                    <input
                      type="checkbox"
                      checked={false}
                      onChange={() => toggleRequest(request.index ?? 0)}
                    />
                    <span className="mono shrink-0 rounded bg-muted px-1.5 py-0.5 text-[11px]">
                      {request.method}
                    </span>
                    <span className="min-w-0 flex-1 truncate" title={request.path || request.url}>
                      {request.name || request.path || request.url}
                    </span>
                  </li>
                ))}
            </ol>
            {Object.keys(variables).length > 0 ? (
              <div className="mt-3 flex flex-col gap-1.5">
                <span className="text-xs font-medium text-foreground">
                  {t('cases.dialogs.swagger.variableDefaults')}
                </span>
                <div className="grid max-h-40 grid-cols-2 gap-1.5 overflow-auto">
                  {Object.entries(variables).map(([key, value]) => (
                    <label key={key} className="flex items-center gap-1.5 text-xs">
                      <span className="mono w-28 shrink-0 truncate" title={key}>
                        {key}
                      </span>
                      <input
                        className="input h-8"
                        value={value}
                        placeholder={t('cases.dialogs.swagger.variableValue')}
                        onChange={event =>
                          setVariables(prev => ({ ...prev, [key]: event.target.value }))
                        }
                      />
                    </label>
                  ))}
                </div>
              </div>
            ) : null}
          </section>
        ) : null}

        {isDefinition ? (
          <section className="swagger-dialog-section">
            <div className="swagger-dialog-section-head">
              <span className="swagger-dialog-section-title">
                {t('cases.dialogs.swagger.sameName')}
              </span>
            </div>
            <div className="swagger-choice-grid">
              {[
                {
                  value: 'overwrite' as const,
                  title: t('cases.dialogs.swagger.overwriteTitle'),
                  description: t('cases.dialogs.swagger.overwriteDesc'),
                },
                {
                  value: 'skip' as const,
                  title: t('cases.dialogs.swagger.skipTitle'),
                  description: t('cases.dialogs.swagger.skipDescCollection'),
                },
              ].map(option => (
                <button
                  key={option.value}
                  type="button"
                  className={clsx('swagger-choice', defMode === option.value && 'is-active')}
                  onClick={() => setDefMode(option.value)}
                >
                  <span className="swagger-choice-title">{option.title}</span>
                  <span className="swagger-choice-desc">{option.description}</span>
                </button>
              ))}
            </div>
          </section>
        ) : null}
      </div>
    </Drawer>
  )
}

/** Swagger 定时同步管理：查看已有任务、立即同步、删除，以及直接新建定时拉取任务 */
export function SwaggerScheduleDialog({
  open,
  cases,
  onClose,
}: {
  open: boolean
  cases: CaseItem[]
  onClose: () => void
}) {
  const queryClient = useQueryClient()
  const { t } = useI18n()
  const [saving, setSaving] = useState(false)
  const [form, setForm] = useState({
    caseId: '',
    sourceUrl: '',
    name: '',
    baseUrl: '',
    filter: '',
    interval: '60',
  })

  const schedulesQuery = useQuery({
    queryKey: ['swagger-schedules'],
    queryFn: api.listSwaggerSchedules,
    enabled: open,
  })
  const schedules = schedulesQuery.data?.schedules ?? []

  useEffect(() => {
    if (!open) return
    setForm({
      caseId: cases[0]?.id ?? '',
      sourceUrl: '',
      name: '',
      baseUrl: '',
      filter: '',
      interval: '60',
    })
    // 只在打开弹窗时重置一次，避免用例列表后台刷新把正在填的表单冲掉
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open])

  const caseName = (caseId?: string) => cases.find(item => item.id === caseId)?.name ?? caseId ?? '—'

  const refreshAll = () => {
    void schedulesQuery.refetch()
    void queryClient.invalidateQueries({ queryKey: ['cases'] })
    void queryClient.invalidateQueries({ queryKey: ['case'] })
    void queryClient.invalidateQueries({ queryKey: ['case-flow'] })
  }

  const createSchedule = async () => {
    const sourceUrl = form.sourceUrl.trim()
    const caseId = form.caseId.trim()
    const interval = Number(form.interval)
    if (!caseId) {
      toast.error(t('cases.dialogs.sched.needCase'))
      return
    }
    if (!sourceUrl) {
      toast.error(t('cases.dialogs.sched.needUrl'))
      return
    }
    if (!Number.isFinite(interval) || interval < 5) {
      toast.error(t('cases.dialogs.sched.minInterval'))
      return
    }
    setSaving(true)
    try {
      const result = await api.createSwaggerSchedule({
        name: form.name.trim() || undefined,
        source_url: sourceUrl,
        base_url: form.baseUrl.trim() || undefined,
        filter: form.filter.trim() || undefined,
        case_id: caseId,
        interval_minutes: Math.trunc(interval),
      })
      toast.success(t('cases.dialogs.sched.created'), {
        description: t('cases.dialogs.sched.createdDesc', {
          interval: result.schedule.interval_minutes,
          case: caseName(caseId),
        }),
      })
      setForm(previous => ({ ...previous, name: '', sourceUrl: '', baseUrl: '', filter: '' }))
      refreshAll()
    } catch (error) {
      toast.error(t('cases.dialogs.sched.createFailed'), { description: errorText(error) })
    } finally {
      setSaving(false)
    }
  }

  const syncSchedule = async (id: string) => {
    try {
      await api.syncSwaggerSchedule(id)
      toast.success(t('cases.dialogs.sched.synced'))
      refreshAll()
    } catch (error) {
      toast.error(t('cases.dialogs.sched.syncFailed'), { description: errorText(error) })
    }
  }

  const deleteSchedule = async (id: string) => {
    try {
      await api.deleteSwaggerSchedule(id)
      toast.success(t('cases.dialogs.sched.deleted'))
      refreshAll()
    } catch (error) {
      toast.error(t('cases.dialogs.sched.deleteFailed'), { description: errorText(error) })
    }
  }

  return (
    <Drawer
      open={open}
      width={860}
      title={t('cases.dialogs.sched.title')}
      subtitle={t('cases.dialogs.sched.subtitle')}
      onClose={onClose}
    >
      <div className="flex flex-col gap-4">
        <div className="rounded-[10px] border border-border bg-background p-3">
          <div className="mb-2 flex items-center justify-between gap-2">
            <h4 className="text-sm font-semibold">{t('cases.dialogs.sched.newTask')}</h4>
            <span className="text-[11px] text-subtle">{t('cases.dialogs.sched.subtitle')}</span>
          </div>
          <div className="flex flex-col gap-2.5">
            <div className="grid gap-2 sm:grid-cols-2">
              <label className="flex flex-col gap-1 text-xs text-muted-fg">
                <span>{t('cases.dialogs.sched.targetCase')}</span>
                <Select
                  className="input h-8"
                  value={form.caseId}
                  onChange={event => setForm(previous => ({ ...previous, caseId: event.target.value }))}
                >
                  <option value="">{t('cases.dialogs.sched.chooseCase')}</option>
                  {cases.map(item => (
                    <option key={item.id} value={item.id}>
                      {item.name}
                    </option>
                  ))}
                </Select>
              </label>
              <label className="flex flex-col gap-1 text-xs text-muted-fg">
                <span>{t('cases.dialogs.sched.intervalLabel')}</span>
                <input
                  className="input h-8"
                  value={form.interval}
                  inputMode="numeric"
                  onChange={event => setForm(previous => ({ ...previous, interval: event.target.value }))}
                />
              </label>
            </div>
            <label className="flex flex-col gap-1 text-xs text-muted-fg">
              <span>{t('cases.dialogs.sched.docUrl')}</span>
              <input
                className="input h-8 font-mono text-[11px]"
                value={form.sourceUrl}
                placeholder="https://api.example.com/openapi.json"
                onChange={event => setForm(previous => ({ ...previous, sourceUrl: event.target.value }))}
              />
            </label>
            <div className="grid gap-2 sm:grid-cols-3">
              <input
                className="input h-8"
                value={form.name}
                placeholder={t('cases.dialogs.sched.namePlaceholder')}
                onChange={event => setForm(previous => ({ ...previous, name: event.target.value }))}
              />
              <input
                className="input h-8"
                value={form.baseUrl}
                placeholder={t('cases.dialogs.sched.baseUrlPlaceholder')}
                onChange={event => setForm(previous => ({ ...previous, baseUrl: event.target.value }))}
              />
              <input
                className="input h-8"
                value={form.filter}
                placeholder={t('cases.dialogs.sched.filterPlaceholder')}
                onChange={event => setForm(previous => ({ ...previous, filter: event.target.value }))}
              />
            </div>
            <div className="flex items-center justify-end gap-2">
              <button type="button" className="btn btn-sm" onClick={onClose}>
                {t('cases.dialogs.sched.close')}
              </button>
              <button
                type="button"
                className="btn btn-sm btn-primary"
                disabled={saving}
                onClick={() => void createSchedule()}
              >
                {saving ? t('cases.dialogs.sched.creating') : t('cases.dialogs.sched.create')}
              </button>
            </div>
          </div>
        </div>

        <div className="flex flex-col gap-2">
          <div className="flex items-center justify-between">
            <h4 className="text-sm font-semibold">
              {t('cases.dialogs.sched.existing', { count: schedules.length })}
            </h4>
            <button
              type="button"
              className="btn btn-xs btn-ghost"
              onClick={() => void schedulesQuery.refetch()}
            >
              <IconRefresh size={12} stroke={1.8} /> {t('cases.dialogs.sched.refresh')}
            </button>
          </div>
          {schedulesQuery.isPending ? (
            <p className="text-xs text-subtle">{t('cases.dialogs.sched.loading')}</p>
          ) : schedules.length === 0 ? (
            <p className="rounded-[8px] border border-dashed border-border px-3 py-4 text-center text-xs text-subtle">
              {t('cases.dialogs.sched.empty')}
            </p>
          ) : (
            <div className="flex flex-col gap-1.5">
              {schedules.map(item => (
                <div
                  key={item.id}
                  className="flex flex-wrap items-center gap-2 rounded-[8px] border border-border px-2.5 py-2 text-[11px]"
                >
                  <span className="font-medium">{item.name || t('cases.dialogs.sched.unnamed')}</span>
                  <span className="badge badge-muted">
                    {t('cases.dialogs.sched.targetBadge', { name: caseName(item.case_id) })}
                  </span>
                  <span className="truncate font-mono text-subtle" title={item.source_url}>
                    {item.source_url}
                  </span>
                  <span className="text-muted-fg">
                    {t('cases.dialogs.sched.everyMinutes', { count: item.interval_minutes })}
                  </span>
                  {item.last_error ? (
                    <span className="text-danger" title={item.last_error}>
                      {t('cases.dialogs.sched.lastError', { error: item.last_error })}
                    </span>
                  ) : (
                    <span className="text-subtle">
                      {item.last_run_at
                        ? t('cases.dialogs.sched.lastSync', { time: formatTimeAgo(item.last_run_at) })
                        : t('cases.dialogs.sched.notSynced')}
                    </span>
                  )}
                  <span className="ml-auto flex items-center gap-1">
                    <button
                      type="button"
                      className="btn btn-xs"
                      title={t('cases.dialogs.sched.syncTitle')}
                      onClick={() => void syncSchedule(item.id)}
                    >
                      <IconRefresh size={12} stroke={1.8} /> {t('cases.dialogs.sched.sync')}
                    </button>
                    <button
                      type="button"
                      className="btn btn-xs btn-ghost text-danger"
                      title={t('cases.dialogs.sched.deleteTitle')}
                      onClick={() => void deleteSchedule(item.id)}
                    >
                      <IconTrash size={12} stroke={1.8} />
                    </button>
                  </span>
                </div>
              ))}
            </div>
          )}
        </div>
      </div>
    </Drawer>
  )
}
