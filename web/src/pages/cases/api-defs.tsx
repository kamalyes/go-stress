/**
 * 接口定义（独立菜单页，对齐 MeterSphere 的「接口定义」）
 *
 * 定义是「一个接口长什么样」：方法、路径、请求头 / Query / REST、请求体与认证。
 * 用例通过 apis[].ref 引用定义；定义更新后版本号自增，引用旧版本的用例在
 * 列表与接口清单里提示「定义有更新」，可一键差异对比并同步。
 */
import { Select } from '@/components/select'
import { useEffect, useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import {
  IconArrowRight,
  IconCheck,
  IconChevronDown,
  IconDownload,
  IconLink,
  IconPlus,
  IconRefresh,
  IconSend,
  IconTrash,
} from '@tabler/icons-react'
import clsx from 'clsx'
import { toast } from 'sonner'
import { api, errorText, type APIDefInput, type APIDefinition, type Folder } from '@/lib/api'
import type {
  V1FlowExtractorConfig,
  V1FlowProcessorConfig,
  V1FlowScriptConfig,
  V1FlowThinkTimeConfig,
} from '@/lib/api/business'
import { EmptyState, Field, SearchInput, StarterCards, TableSkeleton } from '@/components/ui'
import { ImportMenu } from '@/components/import-menu'
import { ConfigEditor } from '@/components/code-editor'
import { Drawer } from '@/components/drawer'
import { useConfirm } from '@/components/confirm'
import { KVTable } from '@/components/kv-table'
import { DiffView } from '@/components/diff-view'
import { VerifyRulesEditor } from '@/components/verify-rules'
import { folderScopeIds } from '@/lib/folder-tree'
import { downloadTextFile } from '@/lib/download'
import { useI18n } from '@/lib/i18n'
import {
  ExtractorsEditor,
  ProcessorsEditor,
  ScriptFields,
  ThinkTimeEditor,
} from './scenario/flow-fields'
import { CaseModal } from './case-modal'
import { CaseTree } from './case-tree'
import {
  PostmanImportDialog,
  SwaggerImportDialog,
  type PostmanImportInput,
  type SwaggerImportInput,
} from './case-dialogs'

const HTTP_METHODS = ['GET', 'POST', 'PUT', 'DELETE', 'PATCH', 'HEAD', 'OPTIONS']

const DEF_STATUS: Record<string, string> = {
  underway: 'cases.apidefs.status.underway',
  completed: 'cases.apidefs.status.completed',
  deprecated: 'cases.apidefs.status.deprecated',
}

/** 请求体类型：与调试页 / v3 的 body 类型一致 */
const BODY_TYPES: Array<{ value: string; label: string }> = [
  { value: 'none', label: 'none' },
  { value: 'json', label: 'JSON' },
  { value: 'xml', label: 'XML' },
  { value: 'raw', label: 'raw' },
  { value: 'form-data', label: 'form-data' },
  { value: 'x-www-form-urlencoded', label: 'urlencoded' },
]

const AUTH_TYPES: Array<{ value: string; labelKey: string }> = [
  { value: 'none', labelKey: 'cases.apidefs.auth.none' },
  { value: 'bearer', labelKey: 'cases.apidefs.auth.bearer' },
  { value: 'basic', labelKey: 'cases.apidefs.auth.basic' },
  { value: 'apikey', labelKey: 'cases.apidefs.auth.apikey' },
]

type DefTab =
  | 'headers'
  | 'query'
  | 'rest'
  | 'body'
  | 'assert'
  | 'extractors'
  | 'auth'
  | 'processors'
  | 'script'
  | 'think'

/** 新建 / 编辑定义时的表单状态：结构与 APIDefInput 对齐，提取器复用积木编辑器的 typed 结构 */
type DefForm = Omit<APIDefInput, 'extractors'> & {
  extractors?: V1FlowExtractorConfig[]
}

const EMPTY_FORM: DefForm = {
  name: '',
  folder_id: '',
  module: '',
  status: 'underway',
  method: 'GET',
  host: '',
  path: '',
  description: '',
  headers: [],
  query: [],
  rest: [],
  body_type: 'none',
  body: '',
  auth_type: 'none',
  auth: {},
  verify: [],
  extractors: [],
  think_time: undefined,
  pre_processors: [],
  post_processors: [],
  script: undefined,
  response_status: 200,
  response_body: '',
}

/** 定义表单 → 提交入参：去掉空行，认证零值不提交 */
function formToInput(form: DefForm): APIDefInput {
  const clean = (rows?: APIDefInput['headers']) =>
    (rows ?? []).filter(row => row.key.trim() !== '')
  return {
    ...form,
    name: form.name.trim(),
    folder_id: (form.folder_id ?? '').trim(),
    module: (form.module ?? '').trim(),
    host: (form.host ?? '').trim().replace(/\/+$/, ''),
    path: form.path.trim(),
    description: (form.description ?? '').trim(),
    headers: clean(form.headers),
    query: clean(form.query),
    rest: clean(form.rest),
    extractors: (form.extractors ?? []).filter(item => (item.name ?? '').trim() !== ''),
    body: form.body_type === 'none' ? '' : form.body,
  }
}

/** 编辑弹窗用：定义回填表单 */
function defToForm(def: APIDefinition): DefForm {
  return {
    name: def.name,
    folder_id: def.folder_id ?? '',
    module: def.module ?? '',
    status: def.status ?? 'underway',
    method: (def.method || 'GET').toUpperCase(),
    host: def.host ?? '',
    path: def.path || '',
    description: def.description ?? '',
    tags: def.tags ?? [],
    headers: def.headers ?? [],
    query: def.query ?? [],
    rest: def.rest ?? [],
    body_type: def.body_type || 'none',
    body: def.body ?? '',
    auth_type: def.auth_type || 'none',
    auth: def.auth ?? {},
    verify: def.verify ?? [],
    extractors: (def.extractors as V1FlowExtractorConfig[] | null) ?? [],
    think_time: (def.think_time as V1FlowThinkTimeConfig | undefined) ?? undefined,
    pre_processors: (def.pre_processors as V1FlowProcessorConfig[] | null) ?? [],
    post_processors: (def.post_processors as V1FlowProcessorConfig[] | null) ?? [],
    script: (def.script as V1FlowScriptConfig | undefined) ?? undefined,
    response_status: def.response_status || 200,
    response_body: def.response_body ?? '',
  }
}

/**
 * 定义视图整块：列表 + 新建 / 编辑 / 引用 / 生成用例 / 删除 / Swagger 导入定义
 *
 * 独立挂在「接口定义」菜单页，用例库不再承载定义页签
 */
export function APIDefsView({
  onCaseCreated,
}: {
  /** 生成用例后跳转：直接把用户带到新用例的场景编排页 */
  onCaseCreated?: (caseId: string) => void
}) {
  const queryClient = useQueryClient()
  const confirm = useConfirm()
  const { t } = useI18n()
  const [keyword, setKeyword] = useState('')
  const [methodFilter, setMethodFilter] = useState('ALL')
  const [folderKeyword, setFolderKeyword] = useState('')
  /** 目录选择：null 全部接口、空串未分组、其余为目录 ID */
  const [folderSelection, setFolderSelection] = useState<string | null>(null)
  const [editDef, setEditDef] = useState<APIDefinition | null>(null)
  const [createOpen, setCreateOpen] = useState(false)
  const [refsDef, setRefsDef] = useState<APIDefinition | null>(null)
  const [caseDef, setCaseDef] = useState<APIDefinition | null>(null)
  const [deleteDef, setDeleteDef] = useState<APIDefinition | null>(null)
  const [importOpen, setImportOpen] = useState(false)
  const [postmanOpen, setPostmanOpen] = useState(false)
  const [exporting, setExporting] = useState(false)
  // 多选：勾一批定义一次生成一份用例，省得一行一行点「生成用例」
  const [selected, setSelected] = useState<string[]>([])

  const defsQuery = useQuery({ queryKey: ['api-defs'], queryFn: api.listAPIDefs, retry: 1 })
  const defs = useMemo(() => defsQuery.data?.definitions ?? [], [defsQuery.data])
  const foldersQuery = useQuery({ queryKey: ['folders'], queryFn: api.listFolders, retry: 1 })
  const folders = useMemo(() => foldersQuery.data?.folders ?? [], [foldersQuery.data])

  // 列表里出现过的请求方法：按固定语义顺序展示筛选 chip，避免方法多时堆成一片
  const methods = useMemo(() => {
    const order = ['GET', 'POST', 'PUT', 'PATCH', 'DELETE', 'HEAD', 'OPTIONS']
    const present = new Set(defs.map(item => (item.method || '').toUpperCase()).filter(Boolean))
    return [
      ...order.filter(method => present.has(method)),
      ...Array.from(present).filter(method => !order.includes(method)).sort(),
    ]
  }, [defs])

  const filtered = useMemo(() => {
    const scope =
      folderSelection === null
        ? null
        : folderSelection === ''
          ? ''
          : folderScopeIds(folders, folderSelection)
    const query = keyword.trim().toLowerCase()
    return defs.filter(item => {
      if (methodFilter !== 'ALL' && (item.method || '').toUpperCase() !== methodFilter) return false
      if (scope === '') {
        if (item.folder_id) return false
      } else if (scope instanceof Set) {
        if (!item.folder_id || !scope.has(item.folder_id)) return false
      }
      if (!query) return true
      return [
        item.name,
        item.method,
        item.path,
        item.module ?? '',
        DEF_STATUS[item.status] ? t(DEF_STATUS[item.status]) : '',
      ]
        .join(' ')
        .toLowerCase()
        .includes(query)
    })
  }, [defs, folders, folderSelection, keyword, methodFilter, t])

  const invalidate = () => {
    void queryClient.invalidateQueries({ queryKey: ['api-defs'] })
    void queryClient.invalidateQueries({ queryKey: ['cases'] })
  }

  const createFolder = useMutation({
    mutationFn: (input: { parentId: string; name: string }) =>
      api.createFolder({ name: input.name, parent_id: input.parentId }),
    onSuccess: ({ folder }) => {
      toast.success(t('cases.apidefs.folder.created', { path: folder.path }))
      void queryClient.invalidateQueries({ queryKey: ['folders'] })
    },
    onError: error => toast.error(t('cases.apidefs.folder.createFailed', { error: errorText(error) })),
  })

  const renameFolder = useMutation({
    mutationFn: (input: { id: string; name: string }) => api.updateFolder(input.id, { name: input.name }),
    onSuccess: ({ folder }) => {
      toast.success(t('cases.apidefs.folder.renamed', { path: folder.path }))
      void queryClient.invalidateQueries({ queryKey: ['folders'] })
    },
    onError: error => toast.error(t('cases.apidefs.folder.renameFailed', { error: errorText(error) })),
  })

  const removeFolder = useMutation({
    mutationFn: (id: string) => api.deleteFolder(id),
    onSuccess: () => {
      toast.success(t('cases.apidefs.folder.deleted'))
      void queryClient.invalidateQueries({ queryKey: ['folders'] })
    },
    onError: error => toast.error(t('cases.apidefs.folder.deleteFailed', { error: errorText(error) })),
  })

  const createCase = useMutation({
    mutationFn: (input: { def: APIDefinition; name: string; folderId: string }) =>
      api.createCaseFromDef(input.def.id, {
        name: input.name || undefined,
        folder_id: input.folderId || undefined,
      }),
    onSuccess: ({ case: created }) => {
      toast.success(t('cases.apidefs.case.created', { name: created.name }), {
        description: t('cases.apidefs.case.createdDesc'),
      })
      invalidate()
      setCaseDef(null)
      onCaseCreated?.(created.id)
    },
    onError: error => toast.error(t('cases.apidefs.case.createFailed'), { description: errorText(error) }),
  })

  const importSwagger = useMutation({
    mutationFn: (input: SwaggerImportInput) =>
      api.importCaseSwagger({ ...input, target: 'definition' }),
    onSuccess: result => {
      toast.success(t('cases.apidefs.import.swaggerSuccess', { count: result.api_count }), {
        description: t('cases.apidefs.import.swaggerDesc', {
          created: result.created ?? 0,
          updated: result.updated ?? 0,
        }),
      })
      if (result.folder_id) setFolderSelection(result.folder_id)
      setImportOpen(false)
      invalidate()
      void queryClient.invalidateQueries({ queryKey: ['folders'] })
      void queryClient.invalidateQueries({ queryKey: ['swagger-schedules'] })
    },
    onError: error => toast.error(t('cases.apidefs.import.swaggerFailed'), { description: errorText(error) }),
  })

  const importPostman = useMutation({
    mutationFn: (input: PostmanImportInput) =>
      api.importCasePostman({ ...input, target: 'definition' }),
    onSuccess: result => {
      toast.success(t('cases.apidefs.import.swaggerSuccess', { count: result.api_count }), {
        description: t('cases.apidefs.import.postmanDesc', {
          created: result.created ?? 0,
          updated: result.updated ?? 0,
        }),
      })
      if (result.folder_id) setFolderSelection(result.folder_id)
      setPostmanOpen(false)
      invalidate()
      void queryClient.invalidateQueries({ queryKey: ['folders'] })
    },
    onError: error => toast.error(t('cases.apidefs.import.postmanFailed'), { description: errorText(error) }),
  })

  const handleExport = async (format: 'postman' | 'openapi') => {
    setExporting(true)
    try {
      const input = {
        definition_ids: selected.length > 0 ? selected : undefined,
      }
      const result =
        format === 'postman'
          ? await api.exportPostman(input)
          : await api.exportOpenAPI({ ...input, format: 'yaml' })
      downloadTextFile(
        result.filename || `api-definitions.${format === 'postman' ? 'postman_collection.json' : 'openapi.yaml'}`,
        result.content ?? '',
        format === 'postman' ? 'application/json' : 'application/yaml',
      )
      toast.success(t('cases.apidefs.export.success', { count: result.api_count ?? 0 }), {
        description: format === 'postman' ? 'Postman Collection v2.1' : 'OpenAPI 3 YAML',
      })
    } catch (error) {
      toast.error(t('cases.apidefs.export.failed'), { description: errorText(error) })
    } finally {
      setExporting(false)
    }
  }

  const removeDef = useMutation({
    mutationFn: (id: string) => api.deleteAPIDef(id),
    onSuccess: () => {
      toast.success(t('cases.apidefs.deleted'))
      invalidate()
      setDeleteDef(null)
    },
    onError: error => toast.error(t('cases.apidefs.deleteFailed'), { description: errorText(error) }),
  })

  // 多选生成用例：接口按勾选顺序串成依赖链，生成后直接能跑
  const createBulkCase = useMutation({
    mutationFn: (ids: string[]) => api.createCaseFromDefs({ def_ids: ids }),
    onSuccess: result => {
      toast.success(t('cases.apidefs.case.created', { name: result.case.name }), {
        description: t('cases.apidefs.bulkCreatedDesc', { count: result.apis }),
      })
      setSelected([])
      invalidate()
      onCaseCreated?.(result.case.id)
    },
    onError: error => toast.error(t('cases.apidefs.case.createFailed'), { description: errorText(error) }),
  })

  const folderDatabase = foldersQuery.data?.database ?? false
  const folderUnavailable =
    foldersQuery.isError || (foldersQuery.isSuccess && !folderDatabase)
      ? t('cases.apidefs.folderUnavailable')
      : undefined

  const openCreate = () => {
    setCreateOpen(true)
  }

  return (
    <div className="flex min-h-0 flex-1">
      <CaseTree
        folders={folders}
        cases={defs}
        itemLabel={t('cases.apidefs.treeItemLabel')}
        keyword={folderKeyword}
        onKeywordChange={setFolderKeyword}
        selectedFolder={folderSelection}
        onSelectFolder={setFolderSelection}
        loading={foldersQuery.isPending}
        error={foldersQuery.isError ? errorText(foldersQuery.error) : ''}
        onRetry={() => void foldersQuery.refetch()}
        unavailable={folderUnavailable}
        onCreateFolder={(parentId, name) => createFolder.mutateAsync({ parentId, name })}
        onRenameFolder={(id, name) => renameFolder.mutateAsync({ id, name })}
        onDeleteFolder={folder => {
          void (async () => {
            const ok = await confirm({
              title: t('cases.apidefs.deleteFolder.title'),
              message: t('cases.apidefs.deleteFolder.message', { name: folder.path || folder.name }),
              confirmText: t('cases.apidefs.delete'),
              danger: true,
            })
            if (ok) removeFolder.mutate(folder.id)
          })()
        }}
      />
      <div className="flex min-w-0 flex-1 flex-col">
      {/* 工具条：与用例列表同一套布局 */}
      <div className="flex flex-wrap items-center gap-2 border-b border-border px-4 py-2.5">
        <button type="button" className="btn btn-sm btn-primary" onClick={openCreate}>
          <IconPlus size={15} stroke={1.8} /> {t('cases.apidefs.newApi')}
        </button>
        {/* 导入、导出各收进一个菜单：与用例库同一套入口，工具条一行放得下 */}
        <ImportMenu
          groups={[
            {
              label: t('cases.apidefs.importGroup'),
              items: [
                {
                  key: 'swagger',
                  label: t('cases.apidefs.importSwagger'),
                  description: t('cases.apidefs.importSwaggerDesc'),
                  icon: IconSend,
                  badge: 'OpenAPI',
                  tone: 'info',
                  action: () => setImportOpen(true),
                },
                {
                  key: 'postman',
                  label: t('cases.apidefs.importPostman'),
                  description: t('cases.apidefs.importPostmanDesc'),
                  icon: IconSend,
                  badge: 'Postman',
                  tone: 'info',
                  action: () => setPostmanOpen(true),
                },
              ],
            },
          ]}
        />
        <ImportMenu
          icon={IconDownload}
          label={t('cases.apidefs.export')}
          disabled={exporting || defs.length === 0}
          groups={[
            {
              label:
                selected.length > 0
                  ? t('cases.apidefs.exportSelectedTitle', { count: selected.length })
                  : t('cases.apidefs.exportAllTitle'),
              items: [
                {
                  key: 'openapi',
                  label: t('cases.apidefs.exportOpenapi'),
                  description: t('cases.apidefs.exportOpenapiDesc'),
                  icon: IconDownload,
                  badge: 'YAML',
                  action: () => void handleExport('openapi'),
                },
                {
                  key: 'postman',
                  label: t('cases.apidefs.exportPostman'),
                  description: t('cases.apidefs.exportPostmanDesc'),
                  icon: IconDownload,
                  badge: 'JSON',
                  action: () => void handleExport('postman'),
                },
              ],
            },
          ]}
        />
        {selected.length > 0 ? (
          <button
            type="button"
            className="btn btn-sm btn-primary"
            disabled={createBulkCase.isPending}
            title={t('cases.apidefs.bulkCreateTitle')}
            onClick={() => createBulkCase.mutate(selected)}
          >
            {t('cases.apidefs.bulkCreate', { count: selected.length })}
          </button>
        ) : null}
        <button
          type="button"
          className="btn btn-sm btn-ghost"
          title={t('cases.apidefs.refresh')}
          onClick={() => void defsQuery.refetch()}
        >
          <IconRefresh size={15} stroke={1.8} />
        </button>
        <div className="ml-auto flex flex-wrap items-center gap-2 max-sm:w-full">
          <span className="text-xs text-subtle">{t('cases.apidefs.count', { count: filtered.length })}</span>
          {methods.length > 1 ? (
            <div
              className="flex items-center gap-0.5 rounded-lg border border-border bg-muted/50 p-0.5"
              role="group"
              aria-label={t('cases.apidefs.filterMethods')}
            >
              {['ALL', ...methods].map(method => (
                <button
                  key={method}
                  type="button"
                  className={clsx(
                    'rounded-md px-2 py-1 text-[11.5px] font-medium transition-colors',
                    methodFilter === method
                      ? 'bg-card text-foreground shadow-sm'
                      : 'text-muted-fg hover:text-foreground',
                  )}
                  onClick={() => setMethodFilter(method)}
                >
                  {method === 'ALL' ? t('cases.apidefs.all') : method}
                </button>
              ))}
            </div>
          ) : null}
          <div className="w-56 max-sm:w-full">
            <SearchInput value={keyword} onChange={setKeyword} placeholder={t('cases.apidefs.searchPlaceholder')} />
          </div>
        </div>
      </div>

      {defsQuery.isPending ? (
        <TableSkeleton rows={6} />
      ) : defsQuery.isError ? (
        <EmptyState
          icon="!"
          title={t('cases.apidefs.loadFailed')}
          hint={errorText(defsQuery.error)}
          action={
            <button type="button" className="btn btn-sm" onClick={() => void defsQuery.refetch()}>
              {t('cases.apidefs.retry')}
            </button>
          }
        />
      ) : filtered.length === 0 ? (
        <EmptyState
          icon="∅"
          title={defs.length === 0 ? t('cases.apidefs.empty') : t('cases.apidefs.noMatch')}
          hint={
            defs.length === 0
              ? t('cases.apidefs.emptyHint')
              : t('cases.apidefs.noMatchHint')
          }
          action={
            defs.length === 0 ? (
              <StarterCards
                items={[
                  {
                    key: 'new',
                    primary: true,
                    title: t('cases.apidefs.newApi'),
                    description: t('cases.apidefs.starterNewDesc'),
                    icon: <IconPlus size={16} stroke={1.8} />,
                    onClick: openCreate,
                  },
                  {
                    key: 'swagger',
                    title: t('cases.apidefs.importSwagger'),
                    description: t('cases.apidefs.importSwaggerDesc'),
                    icon: <IconSend size={16} stroke={1.8} />,
                    onClick: () => setImportOpen(true),
                  },
                  {
                    key: 'postman',
                    title: t('cases.apidefs.importPostman'),
                    description: t('cases.apidefs.importPostmanDesc'),
                    icon: <IconSend size={16} stroke={1.8} />,
                    onClick: () => setPostmanOpen(true),
                  },
                ]}
              />
            ) : defs.length > 0 && (keyword || methodFilter !== 'ALL' || folderSelection !== null) ? (
              <button
                type="button"
                className="btn btn-sm"
                onClick={() => {
                  setKeyword('')
                  setMethodFilter('ALL')
                  setFolderSelection(null)
                  setFolderKeyword('')
                }}
              >
                {t('cases.apidefs.clearFilters')}
              </button>
            ) : null
          }
        />
      ) : (
        <div className="min-h-0 flex-1 overflow-auto">
          <table className="gs-table">
            <thead>
              <tr>
                <th style={{ width: 40 }}>
                  <input
                    type="checkbox"
                    className="size-3.5 accent-[var(--primary)]"
                    title={t('cases.apidefs.selectAllTitle')}
                    checked={filtered.length > 0 && filtered.every(item => selected.includes(item.id))}
                    onChange={event => {
                      const ids = filtered.map(item => item.id)
                      setSelected(current =>
                        event.target.checked
                          ? Array.from(new Set([...current, ...ids]))
                          : current.filter(id => !ids.includes(id)),
                      )
                    }}
                  />
                </th>
                <th style={{ width: '22%' }}>{t('cases.apidefs.col.name')}</th>
                <th style={{ width: '8%' }}>{t('cases.apidefs.col.method')}</th>
                <th>{t('cases.apidefs.col.path')}</th>
                <th style={{ width: '9%' }}>{t('cases.apidefs.col.module')}</th>
                <th style={{ width: '10%' }}>{t('cases.apidefs.col.status')}</th>
                <th style={{ width: '18%' }} className="cell-actions">
                  {t('cases.apidefs.col.actions')}
                </th>
              </tr>
            </thead>
            <tbody>
              {filtered.map(item => (
                <tr
                  key={item.id}
                  className="is-clickable"
                  title={t('cases.apidefs.rowTitle')}
                  onClick={() => setEditDef(item)}
                >
                  <td onClick={event => event.stopPropagation()}>
                    <input
                      type="checkbox"
                      className="size-3.5 accent-[var(--primary)]"
                      checked={selected.includes(item.id)}
                      onChange={() =>
                        setSelected(current =>
                          current.includes(item.id)
                            ? current.filter(id => id !== item.id)
                            : [...current, item.id],
                        )
                      }
                    />
                  </td>
                  <td>
                    <span className="font-medium">{item.name}</span>
                    <span
                      className="block max-w-[260px] truncate text-[11px] text-subtle"
                      title={item.description || undefined}
                    >
                      v{item.version} · {formatDate(item.updated_at)}
                      {item.description ? ` · ${item.description}` : ''}
                    </span>
                  </td>
                  <td>
                    <span className="badge badge-muted">{item.method}</span>
                  </td>
                  <td className="cell-muted">
                    <span className="block max-w-[220px] truncate font-mono" title={item.path}>
                      {item.path}
                    </span>
                  </td>
                  <td className="cell-muted">{item.module || '—'}</td>
                  <td>
                    <span
                      className={clsx(
                        'badge',
                        item.status === 'completed' && 'badge-good',
                        item.status === 'deprecated' && 'badge-muted',
                        item.status === 'underway' && 'badge-warn',
                      )}
                    >
                      <span className="dot" />
                      {DEF_STATUS[item.status] ? t(DEF_STATUS[item.status]) : item.status}
                    </span>
                  </td>
                  <td className="cell-actions" onClick={event => event.stopPropagation()}>
                    <span className="cell-actions-inner">
                      <button
                        type="button"
                        className="btn btn-xs"
                        title={t('cases.apidefs.generateCaseTitle')}
                        onClick={() => setCaseDef(item)}
                      >
                        <IconPlus size={12} stroke={1.8} /> {t('cases.apidefs.generateCase')}
                      </button>
                      <button
                        type="button"
                        className="btn btn-xs btn-ghost"
                        title={t('cases.apidefs.refs')}
                        onClick={() => setRefsDef(item)}
                      >
                        <IconLink size={12} stroke={1.8} />
                      </button>
                      <button
                        type="button"
                        className="btn btn-xs btn-ghost"
                        title={t('cases.apidefs.deleteDefTitle')}
                        onClick={() => setDeleteDef(item)}
                      >
                        <IconTrash size={12} stroke={1.8} />
                      </button>
                    </span>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      <APIDefDialog
        open={createOpen || editDef !== null}
        def={editDef}
        folders={folders}
        defaultFolderId={folderSelection && folderSelection !== '' ? folderSelection : undefined}
        onClose={() => {
          setCreateOpen(false)
          setEditDef(null)
        }}
        onSaved={invalidate}
      />

      <SwaggerImportDialog
        open={importOpen}
        purpose="definition"
        folders={folders}
        pending={importSwagger.isPending}
        onClose={() => setImportOpen(false)}
        onSubmit={input => importSwagger.mutate(input)}
      />

      <PostmanImportDialog
        open={postmanOpen}
        purpose="definition"
        folders={folders}
        pending={importPostman.isPending}
        onClose={() => setPostmanOpen(false)}
        onSubmit={input => importPostman.mutate(input)}
      />

      <DefReferencesDialog def={refsDef} onClose={() => setRefsDef(null)} />

      {caseDef ? (
        <CreateCaseFromDefDialog
          def={caseDef}
          folders={folders}
          pending={createCase.isPending}
          onClose={() => setCaseDef(null)}
          onSubmit={(name, folderId) => createCase.mutate({ def: caseDef, name, folderId })}
        />
      ) : null}

      {deleteDef ? (
        <CaseModal
          open
          title={t('cases.apidefs.deleteDefDialogTitle')}
          onClose={() => setDeleteDef(null)}
          footer={
            <>
              <button type="button" className="btn btn-sm" onClick={() => setDeleteDef(null)}>
                {t('cases.common.cancel')}
              </button>
              <button
                type="button"
                className="btn btn-sm btn-danger"
                disabled={removeDef.isPending}
                onClick={() => removeDef.mutate(deleteDef.id)}
              >
                {removeDef.isPending ? t('cases.apidefs.deleting') : t('cases.apidefs.delete')}
              </button>
            </>
          }
        >
          <p className="text-sm text-muted-fg">
            {t('cases.apidefs.deleteDefMessage', { name: deleteDef.name })}
          </p>
        </CaseModal>
      ) : null}
      </div>
    </div>
  )
}

/** 新建 / 编辑定义弹窗：基础信息 + 请求参数页签 */
export function APIDefDialog({
  open,
  def,
  folders = [],
  defaultFolderId,
  onClose,
  onSaved,
}: {
  open: boolean
  def: APIDefinition | null
  folders?: Folder[]
  defaultFolderId?: string
  onClose: () => void
  onSaved: () => void
}) {
  const [form, setForm] = useState<DefForm>(EMPTY_FORM)
  const [tab, setTab] = useState<DefTab>('headers')
  const [processorSide, setProcessorSide] = useState<'pre' | 'post'>('pre')
  const { t } = useI18n()

  useEffect(() => {
    if (!open) return
    setForm(def ? defToForm(def) : { ...EMPTY_FORM, folder_id: defaultFolderId ?? '' })
    setTab('headers')
    setProcessorSide('pre')
    // 只在打开时按当前目录初始化，避免目录刷新重置正在编辑的表单
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [open, def])

  const patch = (part: Partial<DefForm>) => setForm(prev => ({ ...prev, ...part }))

  const save = useMutation({
    mutationFn: (input: APIDefInput) =>
      def ? api.updateAPIDef(def.id, input) : api.createAPIDef(input),
    onSuccess: ({ definition }) => {
      toast.success(
        def
          ? t('cases.apidefs.dlg.updatedToast', { version: definition.version })
          : t('cases.apidefs.dlg.createdToast', { name: definition.name }),
        {
          description: def ? t('cases.apidefs.dlg.updatedDesc') : t('cases.apidefs.dlg.createdDesc'),
        },
      )
      onSaved()
      onClose()
    },
    onError: error => toast.error(t('cases.apidefs.dlg.saveFailed'), { description: errorText(error) }),
  })

  const variables = useMemo(() => {
    const names = new Set(['response_body', 'response_status'])
    for (const item of form.extractors ?? []) {
      const name = (item.name ?? '').trim()
      if (name) names.add(name)
    }
    return Array.from(names)
  }, [form.extractors])

  const hostInput = (form.host ?? '').trim().replace(/\/+$/, '')
  const pathInput = form.path.trim()
  const previewURL = !pathInput
    ? ''
    : /^https?:\/\//i.test(pathInput)
      ? pathInput
      : hostInput
        ? `${hostInput}/${pathInput.replace(/^\/+/, '')}`
        : pathInput

  const scriptValue = form.script
  const scriptConfigured = Boolean(
    scriptValue &&
      (scriptValue.engine ||
        scriptValue.request ||
        scriptValue.response ||
        scriptValue.file ||
        scriptValue.response_file ||
        scriptValue.tick ||
        scriptValue.on_tick ||
        scriptValue.on_tick_file ||
        (scriptValue.exec?.command?.length ?? 0) > 0),
  )
  const thinkConfigured = Boolean(
    form.think_time &&
      (form.think_time.delay || form.think_time.range || form.think_time.deviation),
  )
  const processorCount = (form.pre_processors?.length ?? 0) + (form.post_processors?.length ?? 0)

  const ready = form.name.trim() !== '' && form.path.trim() !== '' && form.method !== ''
  const missingHint = !form.name.trim()
    ? t('cases.apidefs.dlg.missingName')
    : !form.path.trim()
      ? t('cases.apidefs.dlg.missingPath')
      : ''

  const TABS: Array<{ value: DefTab; labelKey: string; badge?: number; dot?: boolean }> = [
    { value: 'headers', labelKey: 'cases.apidefs.dlg.tab.headers', badge: form.headers?.length ?? 0 },
    { value: 'query', labelKey: 'cases.apidefs.dlg.tab.query', badge: form.query?.length ?? 0 },
    { value: 'rest', labelKey: 'cases.apidefs.dlg.tab.rest', badge: form.rest?.length ?? 0 },
    { value: 'body', labelKey: 'cases.apidefs.dlg.tab.body', dot: form.body_type !== 'none' },
    { value: 'assert', labelKey: 'cases.apidefs.dlg.tab.assert', badge: form.verify?.length ?? 0 },
    {
      value: 'extractors',
      labelKey: 'cases.apidefs.dlg.tab.extractors',
      badge: form.extractors?.length ?? 0,
    },
    { value: 'auth', labelKey: 'cases.apidefs.dlg.tab.auth', dot: form.auth_type !== 'none' },
    { value: 'processors', labelKey: 'cases.apidefs.dlg.tab.processors', badge: processorCount },
    { value: 'script', labelKey: 'cases.apidefs.dlg.tab.script', dot: scriptConfigured },
    { value: 'think', labelKey: 'cases.apidefs.dlg.tab.think', dot: thinkConfigured },
  ]

  return (
    <Drawer
      open={open}
      width={960}
      title={def ? t('cases.apidefs.dlg.editTitle') : t('cases.apidefs.dlg.createTitle')}
      subtitle={
        def
          ? t('cases.apidefs.dlg.editSubtitle', { name: def.name, version: def.version })
          : t('cases.apidefs.dlg.createSubtitle')
      }
      onClose={onClose}
      footer={
        <div className="def-dialog-foot">
          <span className={clsx('def-dialog-hint', ready && 'is-ready')}>
            {ready ? (
              <>
                <IconCheck size={13} stroke={2} /> {t('cases.apidefs.dlg.ready')}
              </>
            ) : (
              missingHint
            )}
          </span>
          <div className="flex gap-2">
            <button type="button" className="btn btn-sm" onClick={onClose}>
              {t('cases.common.cancel')}
            </button>
            <button
              type="button"
              className="btn btn-sm btn-primary"
              disabled={!ready || save.isPending}
              onClick={() => save.mutate(formToInput(form))}
            >
              {save.isPending
                ? t('cases.apidefs.dlg.saving')
                : def
                  ? t('cases.apidefs.dlg.saveVersion')
                  : t('cases.apidefs.dlg.create')}
            </button>
          </div>
        </div>
      }
    >
      <div className="def-dialog">
        {/* 请求行：方法 + 地址放在最显眼的位置，下方补基础地址与最终地址预览 */}
        <section className="def-request-card">
          <div className="def-request-line">
            <Select
              aria-label={t('cases.apidefs.dlg.requestMethod')}
              className="def-method-select"
              data-method={form.method}
              value={form.method}
              onChange={event => patch({ method: event.target.value })}
            >
              {HTTP_METHODS.map(method => (
                <option key={method} value={method}>
                  {method}
                </option>
              ))}
            </Select>
            <input
              aria-label={t('cases.apidefs.dlg.apiPath')}
              className="input def-path-input"
              value={form.path}
              onChange={event => patch({ path: event.target.value })}
              placeholder={t('cases.apidefs.dlg.pathPlaceholder')}
            />
          </div>
          <div className="grid gap-3 sm:grid-cols-2">
            <Field
              label={t('cases.apidefs.dlg.hostLabel')}
              hint={t('cases.apidefs.dlg.hostHint')}
            >
              <input
                className="input font-mono text-[12px]"
                value={form.host ?? ''}
                onChange={event => patch({ host: event.target.value })}
                placeholder="https://api.example.com"
              />
            </Field>
            <Field label={t('cases.apidefs.dlg.previewLabel')} hint={t('cases.apidefs.dlg.previewHint')}>
              <div
                className={clsx('def-url-preview', !previewURL && 'is-empty')}
                title={previewURL || t('cases.apidefs.dlg.previewEmpty')}
              >
                {previewURL ? (
                  <>
                    <IconLink size={13} stroke={1.8} />
                    <span className="truncate">{previewURL}</span>
                  </>
                ) : (
                  <span>{t('cases.apidefs.dlg.previewEmptyInput')}</span>
                )}
              </div>
            </Field>
          </div>
        </section>

        <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
          <Field label={t('cases.apidefs.dlg.name')} required>
            <input
              className="input"
              value={form.name}
              onChange={event => patch({ name: event.target.value })}
              placeholder={t('cases.apidefs.dlg.namePlaceholder')}
            />
          </Field>
          <Field label={t('cases.apidefs.dlg.folder')} hint={t('cases.apidefs.dlg.folderHint')}>
            <Select
              className="select"
              value={form.folder_id ?? ''}
              onChange={event => patch({ folder_id: event.target.value })}
            >
              <option value="">{t('cases.apidefs.dlg.ungrouped')}</option>
              {folders.map(folder => (
                <option key={folder.id} value={folder.id}>
                  {folder.path || folder.name}
                </option>
              ))}
            </Select>
          </Field>
          <Field label={t('cases.apidefs.dlg.module')}>
            <input
              className="input"
              value={form.module}
              onChange={event => patch({ module: event.target.value })}
              placeholder={t('cases.apidefs.dlg.modulePlaceholder')}
            />
          </Field>
          <Field label={t('cases.apidefs.col.status')}>
            <Select
              className="select"
              value={form.status}
              onChange={event => patch({ status: event.target.value })}
            >
              <option value="underway">{t('cases.apidefs.status.underway')}</option>
              <option value="completed">{t('cases.apidefs.status.completed')}</option>
              <option value="deprecated">{t('cases.apidefs.status.deprecated')}</option>
            </Select>
          </Field>
          <Field label={t('cases.apidefs.dlg.description')}>
            <input
              className="input"
              value={form.description}
              onChange={event => patch({ description: event.target.value })}
              placeholder={t('cases.apidefs.dlg.descriptionPlaceholder')}
            />
          </Field>
        </div>

        {/* 能力页签：与新建压测任务保持同一套请求级能力 */}
        <div className="def-tabs-wrap">
          <div className="def-tabs" role="tablist" aria-label={t('cases.apidefs.dlg.tabsAria')}>
            {TABS.map(item => (
              <button
                key={item.value}
                type="button"
                role="tab"
                aria-selected={tab === item.value}
                className={clsx('def-tab', tab === item.value && 'is-active')}
                onClick={() => setTab(item.value)}
              >
                <span>{t(item.labelKey)}</span>
                {item.badge ? <span className="def-tab-badge">{item.badge}</span> : null}
                {item.dot ? <span className="def-tab-dot" aria-hidden="true" /> : null}
              </button>
            ))}
          </div>

          <div className="def-tab-panel">
            {tab === 'headers' || tab === 'query' || tab === 'rest' ? (
              <div className="flex flex-col gap-2.5">
                <p className="def-tab-hint">
                  {tab === 'headers'
                    ? t('cases.apidefs.dlg.headersHint')
                    : tab === 'query'
                      ? t('cases.apidefs.dlg.queryHint')
                      : t('cases.apidefs.dlg.restHint')}
                </p>
                <KVTable
                  rows={form[tab] ?? []}
                  withDescription={tab !== 'query'}
                  onChange={rows => patch({ [tab]: rows } as Partial<DefForm>)}
                />
              </div>
            ) : null}

            {tab === 'body' ? (
              <div className="flex flex-col gap-2.5">
                <div className="segmented w-fit max-w-full overflow-x-auto">
                  {BODY_TYPES.map(item => (
                    <button
                      key={item.value}
                      type="button"
                      className={clsx(form.body_type === item.value && 'is-active')}
                      onClick={() => patch({ body_type: item.value })}
                    >
                      {item.label}
                    </button>
                  ))}
                </div>
                {form.body_type === 'none' ? (
                  <div className="def-empty-hint">
                    {t('cases.apidefs.dlg.bodyNone')}
                  </div>
                ) : form.body_type === 'form-data' || form.body_type === 'x-www-form-urlencoded' ? (
                  <textarea
                    className="input min-h-[130px] font-mono text-[11px]"
                    value={form.body ?? ''}
                    onChange={event => patch({ body: event.target.value })}
                    placeholder={t('cases.apidefs.dlg.bodyFormPlaceholder')}
                  />
                ) : (
                  <ConfigEditor
                    value={form.body ?? ''}
                    language={
                      form.body_type === 'json'
                        ? 'json'
                        : form.body_type === 'xml'
                          ? 'xml'
                          : 'text'
                    }
                    onChange={value => patch({ body: value })}
                    height="230px"
                  />
                )}
              </div>
            ) : null}

            {tab === 'assert' ? (
              <div className="flex flex-col gap-3">
                <p className="def-tab-hint">
                  {t('cases.apidefs.dlg.assertHint')}
                </p>
                <VerifyRulesEditor
                  rules={form.verify ?? []}
                  onChange={rules => patch({ verify: rules })}
                  jsonSample={form.response_body}
                />
                <div className="grid gap-3 sm:grid-cols-2">
                  <Field label={t('cases.apidefs.dlg.expectedStatus')}>
                    <input
                      type="number"
                      min={100}
                      max={599}
                      className="input"
                      value={form.response_status ?? 200}
                      onChange={event =>
                        patch({ response_status: Number(event.target.value) || 200 })
                      }
                    />
                  </Field>
                  <Field label={t('cases.apidefs.dlg.responseNote')}>
                    <input
                      className="input"
                      value={form.response_body ? t('cases.apidefs.dlg.responseFilled') : ''}
                      readOnly
                      placeholder={t('cases.apidefs.dlg.responsePlaceholder')}
                    />
                  </Field>
                </div>
                {/* 响应示例：贴一次真实响应，断言里就能直接点节点取 JSONPath */}
                <details className="def-details">
                  <summary>
                    <span>{t('cases.apidefs.dlg.responseSample')}</span>
                    <IconChevronDown size={14} stroke={1.8} />
                  </summary>
                  <div className="def-details-body">
                    <textarea
                      className="input min-h-[120px] w-full font-mono text-[11px]"
                      value={form.response_body ?? ''}
                      onChange={event => patch({ response_body: event.target.value })}
                      placeholder='{"code": 0, "data": {"token": "..."} }'
                    />
                  </div>
                </details>
              </div>
            ) : null}

            {tab === 'extractors' ? (
              <div className="flex flex-col gap-2.5">
                <p className="def-tab-hint">
                  {t('cases.apidefs.dlg.extractorsHint')}
                </p>
                <ExtractorsEditor
                  extractors={form.extractors}
                  onChange={next => patch({ extractors: next })}
                  variables={variables}
                />
              </div>
            ) : null}

            {tab === 'auth' ? (
              <div className="flex flex-col gap-3">
                <div className="segmented w-fit">
                  {AUTH_TYPES.map(item => (
                    <button
                      key={item.value}
                      type="button"
                      className={clsx(form.auth_type === item.value && 'is-active')}
                      onClick={() => patch({ auth_type: item.value })}
                    >
                      {t(item.labelKey)}
                    </button>
                  ))}
                </div>
                {form.auth_type === 'bearer' ? (
                  <Field label="Bearer Token" hint={t('cases.apidefs.dlg.bearerHint')}>
                    <input
                      className="input font-mono text-[12px]"
                      value={form.auth?.bearer_token ?? ''}
                      onChange={event =>
                        patch({ auth: { ...form.auth, bearer_token: event.target.value } })
                      }
                      placeholder={t('cases.apidefs.dlg.bearerPlaceholder')}
                    />
                  </Field>
                ) : null}
                {form.auth_type === 'basic' ? (
                  <div className="grid gap-3 sm:grid-cols-2">
                    <Field label={t('cases.apidefs.dlg.username')}>
                      <input
                        className="input"
                        value={form.auth?.username ?? ''}
                        onChange={event =>
                          patch({ auth: { ...form.auth, username: event.target.value } })
                        }
                        placeholder={t('cases.apidefs.dlg.username')}
                      />
                    </Field>
                    <Field label={t('cases.apidefs.dlg.password')}>
                      <input
                        className="input"
                        value={form.auth?.password ?? ''}
                        onChange={event =>
                          patch({ auth: { ...form.auth, password: event.target.value } })
                        }
                        placeholder={t('cases.apidefs.dlg.password')}
                      />
                    </Field>
                  </div>
                ) : null}
                {form.auth_type === 'apikey' ? (
                  <div className="grid gap-3 sm:grid-cols-2">
                    <Field label={t('cases.apidefs.dlg.headerName')}>
                      <input
                        className="input font-mono text-[12px]"
                        value={form.auth?.api_key_name ?? ''}
                        onChange={event =>
                          patch({ auth: { ...form.auth, api_key_name: event.target.value } })
                        }
                        placeholder={t('cases.apidefs.dlg.apiKeyPlaceholder')}
                      />
                    </Field>
                    <Field label={t('cases.apidefs.dlg.secretValue')}>
                      <input
                        className="input font-mono text-[12px]"
                        value={form.auth?.api_key_value ?? ''}
                        onChange={event =>
                          patch({ auth: { ...form.auth, api_key_value: event.target.value } })
                        }
                        placeholder={t('cases.apidefs.dlg.secretValue')}
                      />
                    </Field>
                  </div>
                ) : null}
                {form.auth_type === 'none' ? (
                  <div className="def-empty-hint">
                    {t('cases.apidefs.dlg.authNone')}
                  </div>
                ) : null}
              </div>
            ) : null}

            {tab === 'processors' ? (
              <div className="flex flex-col gap-2.5">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div className="segmented w-fit">
                    <button
                      type="button"
                      className={clsx(processorSide === 'pre' && 'is-active')}
                      onClick={() => setProcessorSide('pre')}
                    >
                      {t('cases.apidefs.dlg.preProcessors', { count: form.pre_processors?.length ?? 0 })}
                    </button>
                    <button
                      type="button"
                      className={clsx(processorSide === 'post' && 'is-active')}
                      onClick={() => setProcessorSide('post')}
                    >
                      {t('cases.apidefs.dlg.postProcessors', { count: form.post_processors?.length ?? 0 })}
                    </button>
                  </div>
                  <span className="text-[11px] text-subtle">{t('cases.apidefs.dlg.processorsNote')}</span>
                </div>
                {processorSide === 'pre' ? (
                  <ProcessorsEditor
                    processors={form.pre_processors}
                    onChange={next => patch({ pre_processors: next })}
                    variables={variables}
                  />
                ) : (
                  <ProcessorsEditor
                    processors={form.post_processors}
                    onChange={next => patch({ post_processors: next })}
                    variables={variables}
                  />
                )}
              </div>
            ) : null}

            {tab === 'script' ? (
              <div className="flex flex-col gap-2.5">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <p className="def-tab-hint">
                    {t('cases.apidefs.dlg.scriptHint')}
                  </p>
                  {form.script ? (
                    <button
                      type="button"
                      className="btn btn-xs btn-ghost"
                      onClick={() => patch({ script: undefined })}
                    >
                      {t('cases.apidefs.dlg.clearScript')}
                    </button>
                  ) : null}
                </div>
                <ScriptFields
                  value={form.script ?? {}}
                  onChange={next => patch({ script: next })}
                  variables={variables}
                />
              </div>
            ) : null}

            {tab === 'think' ? (
              <div className="flex flex-col gap-2.5">
                <p className="def-tab-hint">
                  {t('cases.apidefs.dlg.thinkHint')}
                </p>
                <ThinkTimeEditor
                  value={form.think_time}
                  onChange={next => patch({ think_time: next })}
                  variables={variables}
                />
              </div>
            ) : null}
          </div>
        </div>
      </div>
    </Drawer>
  )
}

/** 键值行编辑表格已抽到通用组件 @/components/kv-table：请求头 / Query / REST 共用 */

/** 引用关系弹窗：这条定义被哪些用例的哪个接口引用 */
function DefReferencesDialog({ def, onClose }: { def: APIDefinition | null; onClose: () => void }) {
  const { t } = useI18n()
  const query = useQuery({
    queryKey: ['def-references', def?.id],
    queryFn: () => api.defReferences(def!.id),
    enabled: def !== null,
  })

  const references = query.data?.references ?? []

  return (
    <Drawer
      open={def !== null}
      width={760}
      title={t('cases.apidefs.refs.title', { name: def?.name ?? '' })}
      subtitle={t('cases.apidefs.refs.subtitle')}
      onClose={onClose}
      footer={
        <button type="button" className="btn btn-sm ml-auto" onClick={onClose}>
          {t('cases.apidefs.refs.close')}
        </button>
      }
    >
      <div className="flex flex-col gap-3">
        <p className="text-sm text-muted-fg">
          {t('cases.apidefs.refs.versionHint', { version: def?.version ?? '' })}
        </p>
        {query.isPending ? (
          <TableSkeleton rows={3} />
        ) : references.length === 0 ? (
          <p className="text-xs text-subtle">{t('cases.apidefs.refs.empty')}</p>
        ) : (
          <table className="gs-table">
            <thead>
              <tr>
                <th>{t('cases.apidefs.refs.col.case')}</th>
                <th style={{ width: '22%' }}>{t('cases.apidefs.refs.col.api')}</th>
                <th style={{ width: '18%' }}>{t('cases.apidefs.refs.col.refVersion')}</th>
                <th style={{ width: '14%' }}>{t('cases.apidefs.refs.col.status')}</th>
              </tr>
            </thead>
            <tbody>
              {references.map(item => (
                <tr key={`${item.case_id}-${item.api_name}`}>
                  <td>
                    <span className="font-medium">{item.case_name}</span>
                    <span className="block text-[11px] text-subtle font-mono">{item.case_id}</span>
                  </td>
                  <td className="cell-muted">{item.api_name}</td>
                  <td className="cell-num">
                    v{item.ref_version} <IconArrowRight size={11} className="inline" /> v{item.def_version}
                  </td>
                  <td>
                    {item.stale ? (
                      <span className="badge badge-warn">
                        <span className="dot" /> {t('cases.apidefs.refs.stale')}
                      </span>
                    ) : (
                      <span className="badge badge-good">
                        <span className="dot" /> {t('cases.apidefs.refs.synced')}
                      </span>
                    )}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        )}
      </div>
    </Drawer>
  )
}

/** 从定义生成用例：名称 + 目录 */
function CreateCaseFromDefDialog({
  def,
  folders,
  pending,
  onClose,
  onSubmit,
}: {
  def: APIDefinition
  folders: Folder[]
  pending: boolean
  onClose: () => void
  onSubmit: (name: string, folderId: string) => void
}) {
  const [name, setName] = useState('')
  const [folderId, setFolderId] = useState('')
  const { t } = useI18n()

  useEffect(() => {
    if (name === '') setName(def.name)
  }, [def])

  return (
    <Drawer
      open
      width={540}
      title={t('cases.apidefs.fromDef.title', { name: def.name })}
      subtitle={t('cases.apidefs.fromDef.subtitle')}
      onClose={onClose}
      footer={
        <div className="ml-auto flex gap-2">
          <button type="button" className="btn btn-sm" onClick={onClose}>
            {t('cases.common.cancel')}
          </button>
          <button
            type="button"
            className="btn btn-sm btn-primary"
            disabled={pending || name.trim() === ''}
            onClick={() => onSubmit(name.trim(), folderId)}
          >
            {pending ? t('cases.apidefs.fromDef.generating') : t('cases.apidefs.generateCase')}
          </button>
        </div>
      }
    >
      <div className="flex flex-col gap-3">
        <p className="text-sm text-muted-fg">
          {t('cases.apidefs.fromDef.hint')}
        </p>
        <input
          className="input"
          value={name}
          onChange={event => setName(event.target.value)}
          placeholder={t('cases.apidefs.fromDef.namePlaceholder')}
        />
        <Select className="input" value={folderId} onChange={event => setFolderId(event.target.value)}>
          <option value="">{t('cases.apidefs.dlg.ungrouped')}</option>
          {folders.map(folder => (
            <option key={folder.id} value={folder.id}>
              {folder.name}
            </option>
          ))}
        </Select>
      </div>
    </Drawer>
  )
}

/** 用例内单个接口与定义的同步弹窗：先看差异，确认后同步 */
export function DefSyncDialog({
  open,
  caseId,
  apiName,
  defName,
  onClose,
  onSynced,
}: {
  open: boolean
  caseId: string
  apiName: string
  defName: string
  onClose: () => void
  onSynced: () => void
}) {
  const { t } = useI18n()
  const query = useQuery({
    queryKey: ['case-sync-preview', caseId, apiName],
    queryFn: () => api.caseSyncPreview(caseId, apiName),
    enabled: open,
  })
  const apply = useMutation({
    mutationFn: () => api.caseSyncApply(caseId, apiName),
    onSuccess: () => {
      toast.success(t('cases.apidefs.sync.success'), {
        description: t('cases.apidefs.sync.successDesc'),
      })
      onSynced()
      onClose()
    },
    onError: error => toast.error(t('cases.apidefs.sync.failed'), { description: errorText(error) }),
  })

  return (
    <Drawer
      open={open}
      width={880}
      title={t('cases.apidefs.sync.title', { name: apiName })}
      subtitle={t('cases.apidefs.sync.subtitle', { name: defName })}
      onClose={onClose}
      footer={
        <div className="ml-auto flex gap-2">
          <button type="button" className="btn btn-sm" onClick={onClose}>
            {t('cases.common.cancel')}
          </button>
          <button
            type="button"
            className="btn btn-sm btn-primary"
            disabled={query.isPending || apply.isPending}
            onClick={() => apply.mutate()}
          >
            {apply.isPending ? t('cases.apidefs.sync.syncing') : t('cases.apidefs.sync.apply')}
          </button>
        </div>
      }
    >
      <div className="flex flex-col gap-3">
        <p className="text-sm text-muted-fg">
          {t('cases.apidefs.sync.hint', { name: defName })}
        </p>
        {query.isPending ? (
          <TableSkeleton rows={4} />
        ) : query.isError ? (
          <p className="text-xs text-danger">{errorText(query.error)}</p>
        ) : (
          <DiffView
            diff={query.data?.diff ?? ''}
            emptyText={t('cases.apidefs.sync.noDiff')}
            maxHeight="50vh"
            className="text-[11px] leading-relaxed"
          />
        )}
      </div>
    </Drawer>
  )
}

/** 日期展示：只到天 */
function formatDate(raw: string): string {
  if (!raw) return '—'
  const date = new Date(raw)
  if (Number.isNaN(date.getTime())) return raw
  return `${date.getFullYear()}-${String(date.getMonth() + 1).padStart(2, '0')}-${String(date.getDate()).padStart(2, '0')}`
}
