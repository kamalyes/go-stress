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
import { api, errorText, type CaseItem, type Folder } from '@/lib/api'
import { Drawer } from '@/components/drawer'
import { formatTimeAgo } from '@/lib/format'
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
  const [message, setMessage] = useState('')

  useEffect(() => {
    if (open) setMessage(`更新 ${caseName}`)
  }, [open, caseName])

  return (
    <CaseModal
      open={open}
      title="提交用例"
      onClose={onClose}
      footer={
        <>
          <button type="button" className="btn btn-sm" onClick={onClose}>
            取消
          </button>
          <button
            type="button"
            className="btn btn-sm btn-primary"
            disabled={pending || !message.trim()}
            onClick={() => onSubmit(message.trim())}
          >
            {pending ? '提交中…' : '提交'}
          </button>
        </>
      }
    >
      <div className="flex flex-col gap-3">
        <p className="text-sm text-muted-fg">提交会保存内容与元数据，并在「历史」里生成一个可回滚的版本</p>
        <input
          className="input"
          value={message}
          onChange={event => setMessage(event.target.value)}
          placeholder="这次改了什么，例如：调高并发到 50"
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
      title="上传 zip 导入用例"
      subtitle="包内多份配置与公共脚本会一并导入"
      onClose={onClose}
      footer={
        <div className="ml-auto flex gap-2">
          <button type="button" className="btn btn-sm" onClick={onClose}>
            取消
          </button>
          <button
            type="button"
            className="btn btn-sm btn-primary"
            disabled={!file || pending}
            onClick={() => file && onSubmit({ file, folder, tags })}
          >
            {pending ? '导入中…' : '开始导入'}
          </button>
        </div>
      }
    >
      <div className="flex flex-col gap-3">
        <p className="text-sm text-muted-fg">
          包内可同时包含多份配置与公共脚本，脚本的相对路径会被保留；
          只有含 protocol / apis / host / url 等字段的文件才会被识别为用例
        </p>
        <input
          ref={inputRef}
          type="file"
          accept=".zip"
          className="hidden"
          onChange={event => setFile(event.target.files?.[0] ?? null)}
        />
        <button type="button" className="btn btn-sm" onClick={() => inputRef.current?.click()}>
          <IconUpload size={15} stroke={1.8} /> {file ? file.name : '选择 zip 文件'}
        </button>
        <input
          className="input"
          value={folder}
          onChange={event => setFolder(event.target.value)}
          placeholder="统一父目录（可选），如 对话服务"
        />
        <input
          className="input"
          value={tags}
          onChange={event => setTags(event.target.value)}
          placeholder="附加标签（可选），逗号分隔"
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
      title="从 Git 仓库导入"
      subtitle="浅克隆仓库，识别其中的压测配置文件"
      onClose={onClose}
      footer={
        <div className="ml-auto flex gap-2">
          <button type="button" className="btn btn-sm" onClick={onClose}>
            取消
          </button>
          <button
            type="button"
            className="btn btn-sm btn-primary"
            disabled={!url.trim() || pending}
            onClick={() => onSubmit({ url: url.trim(), ref: ref.trim(), folder: folder.trim() })}
          >
            {pending ? '克隆中…' : '克隆并导入'}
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
          placeholder="分支 / 标签（可选，默认仓库默认分支）"
        />
        <input
          className="input"
          value={folder}
          onChange={event => setFolder(event.target.value)}
          placeholder="统一父目录（可选）"
        />
        <p className="text-xs text-muted-fg">
          使用浅克隆（--depth 1），仅支持 https / http / ssh / git@ 地址；私有仓库请确认 Master 已配置凭据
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
      title={apiName ? `压测接口：${apiName}` : `试跑：${caseName}`}
      subtitle="覆盖只影响本次任务，不改动用例文件"
      onClose={onClose}
      footer={
        <div className="ml-auto flex gap-2">
          <button type="button" className="btn btn-sm" onClick={onClose}>
            取消
          </button>
          <button type="button" className="btn btn-sm btn-primary" disabled={pending} onClick={submit}>
            {start ? '创建并启动' : '仅创建任务'}
          </button>
        </div>
      }
    >
      <div className="flex flex-col gap-3">
        <p className="text-sm text-muted-fg">
          {apiName
            ? `只压接口「${apiName}」及其 depends_on 依赖链，其余接口不参与本轮负载`
            : '留空则使用用例里的并发与时长；覆盖只影响本次任务，不改动用例文件'}
        </p>
        <input
          className="input"
          value={concurrency}
          onChange={event => setConcurrency(event.target.value)}
          placeholder="并发（留空沿用用例）"
          inputMode="numeric"
        />
        <input
          className="input"
          value={duration}
          onChange={event => setDuration(event.target.value)}
          placeholder="时长（秒，留空沿用用例）"
          inputMode="numeric"
        />
        <label className="flex items-center gap-2 text-sm">
          <input type="checkbox" checked={start} onChange={event => setStart(event.target.checked)} />
          创建后立即启动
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
      title="配置凭证"
      subtitle="缺失的凭证值加密保存在 Master，试跑时自动替换"
      onClose={onClose}
      footer={
        <div className="ml-auto flex gap-2">
          <button type="button" className="btn btn-sm" onClick={onClose}>
            取消
          </button>
          <button
            type="button"
            className="btn btn-sm btn-primary"
            disabled={pending || filled.length === 0}
            onClick={() => onSubmit(Object.fromEntries(filled.map(([key, value]) => [key, value.trim()])))}
          >
            {pending ? '保存中…' : '保存并重新预检'}
          </button>
        </div>
      }
    >
      <div className="flex flex-col gap-3">
        <p className="text-sm text-muted-fg">
          值会加密保存在 Master，试跑时自动替换配置里的引用；Slave 不需要环境变量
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
              placeholder="输入凭证值"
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
      title="从运行记录转用例"
      subtitle="选择一条已完成任务，按它的配置生成可复用的用例"
      onClose={onClose}
      footer={
        <div className="ml-auto flex gap-2">
          <button type="button" className="btn btn-sm" onClick={onClose}>
            取消
          </button>
          <button
            type="button"
            className="btn btn-sm btn-primary"
            disabled={!taskId || pending}
            onClick={() => onSubmit(taskId)}
          >
            生成用例
          </button>
        </div>
      }
    >
      <div className="flex max-h-[320px] flex-col gap-1 overflow-y-auto">
        {runsQuery.isPending ? (
          <span className="text-sm text-muted-fg">载入运行记录…</span>
        ) : (runsQuery.data?.runs ?? []).length === 0 ? (
          <span className="text-sm text-muted-fg">暂无运行记录（Master 重启后内存任务会清空）</span>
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
  const inputRef = useRef<HTMLInputElement>(null)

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
  }, [open])

  const pickFile = (picked: File | null) => {
    setFile(picked)
    if (picked && !name) {
      setName(picked.name.replace(/\.(json|ya?ml)$/i, ''))
    }
  }

  const intervalValue = Number(intervalMinutes)
  const ready = mode === 'file' ? Boolean(file) : Boolean(source.trim())

  return (
    <Drawer
      open={open}
      width={760}
      title={isDefinition ? '导入 Swagger / OpenAPI 接口定义' : '导入 Swagger / OpenAPI 用例'}
      subtitle="按文档名称与 Swagger 标签自动创建并合并目录"
      onClose={onClose}
      footer={
        <div className="ml-auto flex gap-2">
          <button type="button" className="btn btn-sm" onClick={onClose}>
            取消
          </button>
          <button
            type="button"
            className="btn btn-sm btn-primary"
            disabled={!ready || pending}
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
                target: purpose,
                mode: isDefinition ? defMode : undefined,
              })
            }
          >
            {pending ? '导入中…' : isDefinition ? '开始导入定义' : '开始导入用例'}
          </button>
        </div>
      }
    >
      <div className="swagger-dialog">
        <p className="swagger-dialog-lead">
          {isDefinition
            ? '每个 path + method 生成一条接口定义；按文档名称与 Swagger 标签自动创建并合并目录，同名定义按下方策略更新或跳过。'
            : '每个 path + method 生成一个接口并按文档顺序组成一份用例；未选目录时会按文档名称自动创建并合并目录。'}
        </p>

        <section className="swagger-dialog-section">
          <div className="swagger-dialog-section-head">
            <span className="swagger-dialog-section-title">文档来源</span>
            <div className="segmented">
              <button
                type="button"
                className={clsx(mode === 'file' && 'is-active')}
                onClick={() => setMode('file')}
              >
                上传文件
              </button>
              <button
                type="button"
                className={clsx(mode === 'url' && 'is-active')}
                onClick={() => setMode('url')}
              >
                文档地址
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
                      {(file.size / 1024).toFixed(1)} KB · 点击右侧更换
                    </span>
                  </span>
                  <button type="button" className="btn btn-xs" onClick={() => inputRef.current?.click()}>
                    更换
                  </button>
                  <button
                    type="button"
                    className="btn btn-xs btn-ghost"
                    title="移除文件"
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
                  <span className="text-xs font-medium text-foreground">点击选择，或将文档拖到此处</span>
                  <span className="text-[11px] text-subtle">支持 OpenAPI / Swagger 的 JSON、YAML 文件</span>
                </button>
              )}
            </>
          ) : (
            <div className="flex flex-col gap-1.5">
              <textarea
                className="input min-h-[108px] font-mono text-[11px]"
                value={source}
                onChange={event => setSource(event.target.value)}
                placeholder={'https://api.example.com/openapi.json\n也可以直接粘贴 OpenAPI / Swagger 的 JSON / YAML 原文'}
              />
              <span className="text-[11px] text-subtle">填写文档 URL 或粘贴原文；内网地址需要 Master 能访问</span>
            </div>
          )}
        </section>

        <section className="swagger-dialog-section">
          <div className="swagger-dialog-section-head">
            <span className="swagger-dialog-section-title">基础设置</span>
          </div>
          <div className="swagger-field-grid">
            <label className="swagger-field">
              <span>{isDefinition ? '名称（可选）' : '用例名称（可选）'}</span>
              <input
                className="input h-9"
                value={name}
                onChange={event => setName(event.target.value)}
                placeholder="默认取文档标题"
              />
            </label>
            <label className="swagger-field">
              <span>{isDefinition ? '导入目录（可选）' : '归属目录'}</span>
              <Select
                className="input h-9"
                value={folderId}
                onChange={event => setFolderId(event.target.value)}
              >
                <option value="">
                  {isDefinition ? '根目录（自动创建文档/标签目录）' : '自动创建文档目录'}
                </option>
                {folders.map(folder => (
                  <option key={folder.id} value={folder.id}>
                    {folder.path || folder.name}
                  </option>
                ))}
              </Select>
            </label>
            <label className="swagger-field">
              <span>基础地址（可选）</span>
              <input
                className="input h-9"
                value={baseUrl}
                onChange={event => setBaseUrl(event.target.value)}
                placeholder="覆盖文档里的 servers / host"
              />
            </label>
            <label className="swagger-field">
              <span>路径过滤（可选）</span>
              <input
                className="input h-9"
                value={filter}
                onChange={event => setFilter(event.target.value)}
                placeholder="只导入包含该关键字的接口"
              />
            </label>
          </div>
        </section>

        {isDefinition ? (
          <section className="swagger-dialog-section">
            <div className="swagger-dialog-section-head">
              <span className="swagger-dialog-section-title">同名定义处理</span>
            </div>
            <div className="swagger-choice-grid">
              {[
                {
                  value: 'overwrite' as const,
                  title: '覆盖已有定义',
                  description: '同名定义版本号 +1，引用旧版本的用例会提示同步更新',
                },
                {
                  value: 'skip' as const,
                  title: '跳过已存在',
                  description: '只新增文档里新增的接口，不改动已有定义',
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
              <span className="swagger-dialog-section-title">定时同步（可选）</span>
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
                  按固定间隔重新拉取文档并覆盖这份用例
                  <span className="mt-0.5 block text-[11px] font-normal text-subtle">
                    定时任务可在顶部「导入 › Swagger 定时同步」里统一查看、立即同步或删除
                  </span>
                </span>
              </label>
              {scheduled ? (
                <label className="flex items-center gap-2 text-xs text-muted-fg">
                  每
                  <input
                    className="input h-8 w-24"
                    value={intervalMinutes}
                    onChange={event => setIntervalMinutes(event.target.value)}
                    inputMode="numeric"
                  />
                  分钟同步一次（最小 5 分钟）
                </label>
              ) : null}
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
      toast.error('先选择要同步的目标用例')
      return
    }
    if (!sourceUrl) {
      toast.error('填 Swagger / OpenAPI 文档地址')
      return
    }
    if (!Number.isFinite(interval) || interval < 5) {
      toast.error('同步间隔最小 5 分钟')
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
      toast.success('定时同步任务已创建', {
        description: `每 ${result.schedule.interval_minutes} 分钟同步到「${caseName(caseId)}」`,
      })
      setForm(previous => ({ ...previous, name: '', sourceUrl: '', baseUrl: '', filter: '' }))
      refreshAll()
    } catch (error) {
      toast.error('创建定时同步失败', { description: errorText(error) })
    } finally {
      setSaving(false)
    }
  }

  const syncSchedule = async (id: string) => {
    try {
      await api.syncSwaggerSchedule(id)
      toast.success('已立即同步一次')
      refreshAll()
    } catch (error) {
      toast.error('同步失败', { description: errorText(error) })
    }
  }

  const deleteSchedule = async (id: string) => {
    try {
      await api.deleteSwaggerSchedule(id)
      toast.success('定时同步任务已删除')
      refreshAll()
    } catch (error) {
      toast.error('删除失败', { description: errorText(error) })
    }
  }

  return (
    <Drawer
      open={open}
      width={860}
      title="Swagger 定时同步"
      subtitle="按固定间隔重新拉取文档并覆盖目标用例内容"
      onClose={onClose}
    >
      <div className="flex flex-col gap-4">
        <div className="rounded-[10px] border border-border bg-background p-3">
          <div className="mb-2 flex items-center justify-between gap-2">
            <h4 className="text-sm font-semibold">新建定时任务</h4>
            <span className="text-[11px] text-subtle">按固定间隔重新拉取文档并覆盖目标用例内容</span>
          </div>
          <div className="flex flex-col gap-2.5">
            <div className="grid gap-2 sm:grid-cols-2">
              <label className="flex flex-col gap-1 text-xs text-muted-fg">
                <span>目标用例</span>
                <Select
                  className="input h-8"
                  value={form.caseId}
                  onChange={event => setForm(previous => ({ ...previous, caseId: event.target.value }))}
                >
                  <option value="">选择用例…</option>
                  {cases.map(item => (
                    <option key={item.id} value={item.id}>
                      {item.name}
                    </option>
                  ))}
                </Select>
              </label>
              <label className="flex flex-col gap-1 text-xs text-muted-fg">
                <span>同步间隔（分钟，最小 5）</span>
                <input
                  className="input h-8"
                  value={form.interval}
                  inputMode="numeric"
                  onChange={event => setForm(previous => ({ ...previous, interval: event.target.value }))}
                />
              </label>
            </div>
            <label className="flex flex-col gap-1 text-xs text-muted-fg">
              <span>文档地址</span>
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
                placeholder="任务名称（可选）"
                onChange={event => setForm(previous => ({ ...previous, name: event.target.value }))}
              />
              <input
                className="input h-8"
                value={form.baseUrl}
                placeholder="基础地址（可选）"
                onChange={event => setForm(previous => ({ ...previous, baseUrl: event.target.value }))}
              />
              <input
                className="input h-8"
                value={form.filter}
                placeholder="路径过滤（可选）"
                onChange={event => setForm(previous => ({ ...previous, filter: event.target.value }))}
              />
            </div>
            <div className="flex items-center justify-end gap-2">
              <button type="button" className="btn btn-sm" onClick={onClose}>
                关闭
              </button>
              <button
                type="button"
                className="btn btn-sm btn-primary"
                disabled={saving}
                onClick={() => void createSchedule()}
              >
                {saving ? '创建中…' : '创建定时任务'}
              </button>
            </div>
          </div>
        </div>

        <div className="flex flex-col gap-2">
          <div className="flex items-center justify-between">
            <h4 className="text-sm font-semibold">已有定时任务（{schedules.length}）</h4>
            <button
              type="button"
              className="btn btn-xs btn-ghost"
              onClick={() => void schedulesQuery.refetch()}
            >
              <IconRefresh size={12} stroke={1.8} /> 刷新
            </button>
          </div>
          {schedulesQuery.isPending ? (
            <p className="text-xs text-subtle">加载中…</p>
          ) : schedules.length === 0 ? (
            <p className="rounded-[8px] border border-dashed border-border px-3 py-4 text-center text-xs text-subtle">
              还没有定时同步任务：填写上方表单，或在上方「Swagger / OpenAPI」导入并勾选定时同步
            </p>
          ) : (
            <div className="flex flex-col gap-1.5">
              {schedules.map(item => (
                <div
                  key={item.id}
                  className="flex flex-wrap items-center gap-2 rounded-[8px] border border-border px-2.5 py-2 text-[11px]"
                >
                  <span className="font-medium">{item.name || '未命名任务'}</span>
                  <span className="badge badge-muted">目标：{caseName(item.case_id)}</span>
                  <span className="truncate font-mono text-subtle" title={item.source_url}>
                    {item.source_url}
                  </span>
                  <span className="text-muted-fg">每 {item.interval_minutes} 分钟</span>
                  {item.last_error ? (
                    <span className="text-danger" title={item.last_error}>
                      最近失败：{item.last_error}
                    </span>
                  ) : (
                    <span className="text-subtle">
                      {item.last_run_at ? `上次同步 ${formatTimeAgo(item.last_run_at)}` : '尚未同步'}
                    </span>
                  )}
                  <span className="ml-auto flex items-center gap-1">
                    <button
                      type="button"
                      className="btn btn-xs"
                      title="立即同步一次"
                      onClick={() => void syncSchedule(item.id)}
                    >
                      <IconRefresh size={12} stroke={1.8} /> 同步
                    </button>
                    <button
                      type="button"
                      className="btn btn-xs btn-ghost text-danger"
                      title="删除定时任务"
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
