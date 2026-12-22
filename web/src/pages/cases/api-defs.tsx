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
import { EmptyState, Field, TableSkeleton } from '@/components/ui'
import { ConfigEditor } from '@/components/code-editor'
import { Drawer } from '@/components/drawer'
import { useConfirm } from '@/components/confirm'
import { KVTable } from '@/components/kv-table'
import { DiffView } from '@/components/diff-view'
import { VerifyRulesEditor } from '@/components/verify-rules'
import { folderScopeIds } from '@/lib/folder-tree'
import { downloadTextFile } from '@/lib/download'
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
  underway: '进行中',
  completed: '完成',
  deprecated: '废弃',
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

const AUTH_TYPES: Array<{ value: string; label: string }> = [
  { value: 'none', label: '无认证' },
  { value: 'bearer', label: 'Bearer Token' },
  { value: 'basic', label: 'Basic Auth' },
  { value: 'apikey', label: 'API Key' },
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
      return [item.name, item.method, item.path, item.module ?? '', DEF_STATUS[item.status] ?? '']
        .join(' ')
        .toLowerCase()
        .includes(query)
    })
  }, [defs, folders, folderSelection, keyword, methodFilter])

  const invalidate = () => {
    void queryClient.invalidateQueries({ queryKey: ['api-defs'] })
    void queryClient.invalidateQueries({ queryKey: ['cases'] })
  }

  const createFolder = useMutation({
    mutationFn: (input: { parentId: string; name: string }) =>
      api.createFolder({ name: input.name, parent_id: input.parentId }),
    onSuccess: ({ folder }) => {
      toast.success(`目录已创建：${folder.path}`)
      void queryClient.invalidateQueries({ queryKey: ['folders'] })
    },
    onError: error => toast.error(`新建目录失败：${errorText(error)}`),
  })

  const renameFolder = useMutation({
    mutationFn: (input: { id: string; name: string }) => api.updateFolder(input.id, { name: input.name }),
    onSuccess: ({ folder }) => {
      toast.success(`目录已改名：${folder.path}`)
      void queryClient.invalidateQueries({ queryKey: ['folders'] })
    },
    onError: error => toast.error(`改名失败：${errorText(error)}`),
  })

  const removeFolder = useMutation({
    mutationFn: (id: string) => api.deleteFolder(id),
    onSuccess: () => {
      toast.success('目录已删除')
      void queryClient.invalidateQueries({ queryKey: ['folders'] })
    },
    onError: error => toast.error(`删除目录失败：${errorText(error)}`),
  })

  const createCase = useMutation({
    mutationFn: (input: { def: APIDefinition; name: string; folderId: string }) =>
      api.createCaseFromDef(input.def.id, {
        name: input.name || undefined,
        folder_id: input.folderId || undefined,
      }),
    onSuccess: ({ case: created }) => {
      toast.success(`已生成用例「${created.name}」`, {
        description: '用例引用了这条定义，定义更新后可一键同步',
      })
      invalidate()
      setCaseDef(null)
      onCaseCreated?.(created.id)
    },
    onError: error => toast.error('生成用例失败', { description: errorText(error) }),
  })

  const importSwagger = useMutation({
    mutationFn: (input: SwaggerImportInput) =>
      api.importCaseSwagger({ ...input, target: 'definition' }),
    onSuccess: result => {
      toast.success(`已导入 ${result.api_count} 个接口定义`, {
        description: `新增 ${result.created ?? 0} 个，更新 ${result.updated ?? 0} 个 · 文档/标签目录已自动创建合并`,
      })
      if (result.folder_id) setFolderSelection(result.folder_id)
      setImportOpen(false)
      invalidate()
      void queryClient.invalidateQueries({ queryKey: ['folders'] })
      void queryClient.invalidateQueries({ queryKey: ['swagger-schedules'] })
    },
    onError: error => toast.error('导入接口定义失败', { description: errorText(error) }),
  })

  const importPostman = useMutation({
    mutationFn: (input: PostmanImportInput) =>
      api.importCasePostman({ ...input, target: 'definition' }),
    onSuccess: result => {
      toast.success(`已导入 ${result.api_count} 个接口定义`, {
        description: `新增 ${result.created ?? 0} 个，更新 ${result.updated ?? 0} 个 · 集合文件夹目录已自动创建合并`,
      })
      if (result.folder_id) setFolderSelection(result.folder_id)
      setPostmanOpen(false)
      invalidate()
      void queryClient.invalidateQueries({ queryKey: ['folders'] })
    },
    onError: error => toast.error('导入 Postman 接口定义失败', { description: errorText(error) }),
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
      toast.success(`已导出 ${result.api_count ?? 0} 个接口定义`, {
        description: format === 'postman' ? 'Postman Collection v2.1' : 'OpenAPI 3 YAML',
      })
    } catch (error) {
      toast.error('导出失败', { description: errorText(error) })
    } finally {
      setExporting(false)
    }
  }

  const removeDef = useMutation({
    mutationFn: (id: string) => api.deleteAPIDef(id),
    onSuccess: () => {
      toast.success('接口定义已删除')
      invalidate()
      setDeleteDef(null)
    },
    onError: error => toast.error('删除失败', { description: errorText(error) }),
  })

  // 多选生成用例：接口按勾选顺序串成依赖链，生成后直接能跑
  const createBulkCase = useMutation({
    mutationFn: (ids: string[]) => api.createCaseFromDefs({ def_ids: ids }),
    onSuccess: result => {
      toast.success(`已生成用例「${result.case.name}」`, {
        description: `${result.apis} 个接口已串成依赖链，正在打开场景编排`,
      })
      setSelected([])
      invalidate()
      onCaseCreated?.(result.case.id)
    },
    onError: error => toast.error('生成用例失败', { description: errorText(error) }),
  })

  const folderDatabase = foldersQuery.data?.database ?? false
  const folderUnavailable =
    foldersQuery.isError || (foldersQuery.isSuccess && !folderDatabase)
      ? '目录服务暂时不可用：请检查 Master 是否正常运行或存储目录是否可写'
      : undefined

  const openCreate = () => {
    setCreateOpen(true)
  }

  return (
    <div className="flex min-h-0 flex-1">
      <CaseTree
        folders={folders}
        cases={defs}
        itemLabel="接口"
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
              title: '删除目录',
              message: `确定删除目录「${folder.path || folder.name}」？目录下还有接口时需先移走`,
              confirmText: '删除',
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
          <IconPlus size={15} stroke={1.8} /> 新建接口
        </button>
        <button type="button" className="btn btn-sm" onClick={() => setImportOpen(true)}>
          <IconSend size={15} stroke={1.8} /> Swagger / OpenAPI 导入
        </button>
        <button type="button" className="btn btn-sm" onClick={() => setPostmanOpen(true)}>
          <IconSend size={15} stroke={1.8} /> Postman 导入
        </button>
        <button
          type="button"
          className="btn btn-sm"
          disabled={exporting}
          title={selected.length > 0 ? `导出选中的 ${selected.length} 条接口` : '导出全部接口定义'}
          onClick={() => void handleExport('postman')}
        >
          <IconDownload size={15} stroke={1.8} /> 导出 Postman
        </button>
        <button
          type="button"
          className="btn btn-sm"
          disabled={exporting}
          title={selected.length > 0 ? `导出选中的 ${selected.length} 条接口` : '导出全部接口定义'}
          onClick={() => void handleExport('openapi')}
        >
          <IconDownload size={15} stroke={1.8} /> 导出 OpenAPI 3
        </button>
        {selected.length > 0 ? (
          <button
            type="button"
            className="btn btn-sm btn-primary"
            disabled={createBulkCase.isPending}
            title="按勾选顺序生成一份含多个接口的用例"
            onClick={() => createBulkCase.mutate(selected)}
          >
            生成用例（{selected.length}）
          </button>
        ) : null}
        <button
          type="button"
          className="btn btn-sm btn-ghost"
          title="刷新"
          onClick={() => void defsQuery.refetch()}
        >
          <IconRefresh size={15} stroke={1.8} />
        </button>
        <div className="ml-auto flex flex-wrap items-center gap-2 max-sm:w-full">
          {methods.length > 1 ? (
            <div
              className="flex items-center gap-0.5 rounded-lg border border-border bg-muted/50 p-0.5"
              role="group"
              aria-label="按请求方法筛选"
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
                  {method === 'ALL' ? '全部' : method}
                </button>
              ))}
            </div>
          ) : null}
          <input
            className="input h-8 w-60 max-sm:w-full"
            value={keyword}
            onChange={event => setKeyword(event.target.value)}
            placeholder="搜索接口名 / 路径 / 模块"
          />
        </div>
      </div>

      {defsQuery.isPending ? (
        <TableSkeleton rows={6} />
      ) : defsQuery.isError ? (
        <EmptyState
          icon="!"
          title="接口定义加载失败"
          hint={errorText(defsQuery.error)}
          action={
            <button type="button" className="btn btn-sm" onClick={() => void defsQuery.refetch()}>
              重试
            </button>
          }
        />
      ) : filtered.length === 0 ? (
        <EmptyState
          icon="∅"
          title={defs.length === 0 ? '还没有接口定义' : '没有匹配的定义'}
          hint={
            defs.length === 0
              ? '点「新建接口」手写一条，或用 Swagger 导入：每个 path + method 生成一条定义'
              : '换个关键字、方法筛选或切换左侧目录试试'
          }
          action={
            defs.length > 0 && (keyword || methodFilter !== 'ALL' || folderSelection !== null) ? (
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
                清空筛选条件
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
                    title="全选当前筛选结果"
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
                <th style={{ width: '22%' }}>接口名称</th>
                <th style={{ width: '8%' }}>方法</th>
                <th>路径</th>
                <th style={{ width: '12%' }}>模块</th>
                <th style={{ width: '8%' }}>状态</th>
                <th style={{ width: '7%' }}>版本</th>
                <th style={{ width: '12%' }}>更新时间</th>
                <th style={{ width: '18%' }} className="cell-actions">
                  操作
                </th>
              </tr>
            </thead>
            <tbody>
              {filtered.map(item => (
                <tr
                  key={item.id}
                  className="is-clickable"
                  title="点击查看 / 编辑接口定义"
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
                    {item.description ? (
                      <span className="block max-w-[260px] truncate text-[11px] text-subtle" title={item.description}>
                        {item.description}
                      </span>
                    ) : null}
                  </td>
                  <td>
                    <span className="badge badge-muted">{item.method}</span>
                  </td>
                  <td className="cell-muted">
                    <span className="block max-w-[360px] truncate font-mono" title={item.path}>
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
                      {DEF_STATUS[item.status] ?? item.status}
                    </span>
                  </td>
                  <td className="cell-num">v{item.version}</td>
                  <td className="cell-muted">{formatDate(item.updated_at)}</td>
                  <td className="cell-actions" onClick={event => event.stopPropagation()}>
                    <span className="cell-actions-inner">
                      <button type="button" className="btn btn-xs" onClick={() => setEditDef(item)}>
                        编辑
                      </button>
                      <button type="button" className="btn btn-xs" onClick={() => setRefsDef(item)}>
                        引用
                      </button>
                      <button
                        type="button"
                        className="btn btn-xs btn-primary"
                        title="从定义生成一份新用例"
                        onClick={() => setCaseDef(item)}
                      >
                        生成用例
                      </button>
                      <button
                        type="button"
                        className="btn btn-xs btn-ghost"
                        title="删除定义"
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
          title="删除接口定义"
          onClose={() => setDeleteDef(null)}
          footer={
            <>
              <button type="button" className="btn btn-sm" onClick={() => setDeleteDef(null)}>
                取消
              </button>
              <button
                type="button"
                className="btn btn-sm btn-danger"
                disabled={removeDef.isPending}
                onClick={() => removeDef.mutate(deleteDef.id)}
              >
                {removeDef.isPending ? '删除中…' : '删除'}
              </button>
            </>
          }
        >
          <p className="text-sm text-muted-fg">
            确定删除定义「<strong>{deleteDef.name}</strong>」？引用它的用例不会被删，但「定义已删除」、无法再同步。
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
        def ? `定义已更新到 v${definition.version}` : `定义「${definition.name}」已创建`,
        {
          description: def ? '引用旧版本的用例会提示同步更新' : '可从定义生成用例，或被 Swagger 覆盖导入更新',
        },
      )
      onSaved()
      onClose()
    },
    onError: error => toast.error('保存定义失败', { description: errorText(error) }),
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
    ? '请填写接口名称'
    : !form.path.trim()
      ? '请填写接口地址'
      : ''

  const TABS: Array<{ value: DefTab; label: string; badge?: number; dot?: boolean }> = [
    { value: 'headers', label: '请求头', badge: form.headers?.length ?? 0 },
    { value: 'query', label: 'Query', badge: form.query?.length ?? 0 },
    { value: 'rest', label: 'REST', badge: form.rest?.length ?? 0 },
    { value: 'body', label: '请求体', dot: form.body_type !== 'none' },
    { value: 'assert', label: '断言', badge: form.verify?.length ?? 0 },
    { value: 'extractors', label: '提取器', badge: form.extractors?.length ?? 0 },
    { value: 'auth', label: '认证', dot: form.auth_type !== 'none' },
    { value: 'processors', label: '处理器', badge: processorCount },
    { value: 'script', label: '脚本', dot: scriptConfigured },
    { value: 'think', label: '思考时间', dot: thinkConfigured },
  ]

  return (
    <Drawer
      open={open}
      width={960}
      title={def ? '编辑接口定义' : '新建接口定义'}
      subtitle={
        def
          ? `${def.name} · 当前 v${def.version}，保存后版本号 +1 并提示引用它的用例同步`
          : '定义接口的方法、地址与请求/响应能力；生成用例时一并带入，后续可随定义版本同步'
      }
      onClose={onClose}
      footer={
        <div className="def-dialog-foot">
          <span className={clsx('def-dialog-hint', ready && 'is-ready')}>
            {ready ? (
              <>
                <IconCheck size={13} stroke={2} /> 信息完整，可以保存
              </>
            ) : (
              missingHint
            )}
          </span>
          <div className="flex gap-2">
            <button type="button" className="btn btn-sm" onClick={onClose}>
              取消
            </button>
            <button
              type="button"
              className="btn btn-sm btn-primary"
              disabled={!ready || save.isPending}
              onClick={() => save.mutate(formToInput(form))}
            >
              {save.isPending ? '保存中…' : def ? '保存（版本 +1）' : '创建定义'}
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
              aria-label="请求方法"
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
              aria-label="接口地址"
              className="input def-path-input"
              value={form.path}
              onChange={event => patch({ path: event.target.value })}
              placeholder="/api/v1/users/{id} 或 https://api.example.com/users"
            />
          </div>
          <div className="grid gap-3 sm:grid-cols-2">
            <Field
              label="基础地址（可选）"
              hint="相对路径会拼在它后面；留空可直接在接口地址里写完整 URL"
            >
              <input
                className="input font-mono text-[12px]"
                value={form.host ?? ''}
                onChange={event => patch({ host: event.target.value })}
                placeholder="https://api.example.com"
              />
            </Field>
            <Field label="最终请求地址预览" hint="按基础地址 + 接口地址实时拼接">
              <div
                className={clsx('def-url-preview', !previewURL && 'is-empty')}
                title={previewURL || '填写后在这里预览'}
              >
                {previewURL ? (
                  <>
                    <IconLink size={13} stroke={1.8} />
                    <span className="truncate">{previewURL}</span>
                  </>
                ) : (
                  <span>填写接口地址后在这里预览</span>
                )}
              </div>
            </Field>
          </div>
        </section>

        <div className="grid gap-3 sm:grid-cols-2 lg:grid-cols-3">
          <Field label="接口名称" required>
            <input
              className="input"
              value={form.name}
              onChange={event => patch({ name: event.target.value })}
              placeholder="如：查询用户详情"
            />
          </Field>
          <Field label="所属目录" hint="按目录归类接口定义，Swagger 导入会自动创建并合并目录">
            <Select
              className="select"
              value={form.folder_id ?? ''}
              onChange={event => patch({ folder_id: event.target.value })}
            >
              <option value="">未分组</option>
              {folders.map(folder => (
                <option key={folder.id} value={folder.id}>
                  {folder.path || folder.name}
                </option>
              ))}
            </Select>
          </Field>
          <Field label="所属模块">
            <input
              className="input"
              value={form.module}
              onChange={event => patch({ module: event.target.value })}
              placeholder="如：用户中心（可选）"
            />
          </Field>
          <Field label="状态">
            <Select
              className="select"
              value={form.status}
              onChange={event => patch({ status: event.target.value })}
            >
              <option value="underway">进行中</option>
              <option value="completed">完成</option>
              <option value="deprecated">废弃</option>
            </Select>
          </Field>
          <Field label="描述">
            <input
              className="input"
              value={form.description}
              onChange={event => patch({ description: event.target.value })}
              placeholder="补充接口用途或注意事项（可选）"
            />
          </Field>
        </div>

        {/* 能力页签：与新建压测任务保持同一套请求级能力 */}
        <div className="def-tabs-wrap">
          <div className="def-tabs" role="tablist" aria-label="接口定义能力">
            {TABS.map(item => (
              <button
                key={item.value}
                type="button"
                role="tab"
                aria-selected={tab === item.value}
                className={clsx('def-tab', tab === item.value && 'is-active')}
                onClick={() => setTab(item.value)}
              >
                <span>{item.label}</span>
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
                    ? '请求头随定义一起带到用例，同名请求头会覆盖公共请求头。'
                    : tab === 'query'
                      ? '查询参数会自动拼到请求地址后面，值为空的行会被忽略。'
                      : 'REST 变量用于替换地址里的 {id} / {{id}} 占位符，留空时保留占位符交给用例填写。'}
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
                    该接口没有请求体；GET / HEAD 请求一般保持 none，POST / PUT 按实际格式选择 JSON / 表单等。
                  </div>
                ) : form.body_type === 'form-data' || form.body_type === 'x-www-form-urlencoded' ? (
                  <textarea
                    className="input min-h-[130px] font-mono text-[11px]"
                    value={form.body ?? ''}
                    onChange={event => patch({ body: event.target.value })}
                    placeholder={'k1=v1\nk2=v2（每行一个字段，生成用例时按文本发送）'}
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
                  断言随定义一起带到用例：压测执行与调试都按这组规则校验，失败时任务里对应接口会标红。
                </p>
                <VerifyRulesEditor
                  rules={form.verify ?? []}
                  onChange={rules => patch({ verify: rules })}
                  jsonSample={form.response_body}
                />
                <div className="grid gap-3 sm:grid-cols-2">
                  <Field label="期望响应状态码">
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
                  <Field label="响应说明">
                    <input
                      className="input"
                      value={form.response_body ? '已填写响应示例' : ''}
                      readOnly
                      placeholder="可展开下方填写响应示例"
                    />
                  </Field>
                </div>
                {/* 响应示例：贴一次真实响应，断言里就能直接点节点取 JSONPath */}
                <details className="def-details">
                  <summary>
                    <span>响应示例（可选）：贴一段真实响应，用来点选 JSONPath</span>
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
                  从响应里提取变量（如 token / user_id），后续请求用 {'{{.变量名}}'} 引用；生成用例时一并带过去。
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
                      {item.label}
                    </button>
                  ))}
                </div>
                {form.auth_type === 'bearer' ? (
                  <Field label="Bearer Token" hint="可填 {{凭证名}} 引用凭证库">
                    <input
                      className="input font-mono text-[12px]"
                      value={form.auth?.bearer_token ?? ''}
                      onChange={event =>
                        patch({ auth: { ...form.auth, bearer_token: event.target.value } })
                      }
                      placeholder="Bearer Token 或 {{凭证名}}"
                    />
                  </Field>
                ) : null}
                {form.auth_type === 'basic' ? (
                  <div className="grid gap-3 sm:grid-cols-2">
                    <Field label="用户名">
                      <input
                        className="input"
                        value={form.auth?.username ?? ''}
                        onChange={event =>
                          patch({ auth: { ...form.auth, username: event.target.value } })
                        }
                        placeholder="用户名"
                      />
                    </Field>
                    <Field label="密码">
                      <input
                        className="input"
                        value={form.auth?.password ?? ''}
                        onChange={event =>
                          patch({ auth: { ...form.auth, password: event.target.value } })
                        }
                        placeholder="密码"
                      />
                    </Field>
                  </div>
                ) : null}
                {form.auth_type === 'apikey' ? (
                  <div className="grid gap-3 sm:grid-cols-2">
                    <Field label="Header 名称">
                      <input
                        className="input font-mono text-[12px]"
                        value={form.auth?.api_key_name ?? ''}
                        onChange={event =>
                          patch({ auth: { ...form.auth, api_key_name: event.target.value } })
                        }
                        placeholder="如 X-API-Key"
                      />
                    </Field>
                    <Field label="密钥值">
                      <input
                        className="input font-mono text-[12px]"
                        value={form.auth?.api_key_value ?? ''}
                        onChange={event =>
                          patch({ auth: { ...form.auth, api_key_value: event.target.value } })
                        }
                        placeholder="密钥值"
                      />
                    </Field>
                  </div>
                ) : null}
                {form.auth_type === 'none' ? (
                  <div className="def-empty-hint">
                    不配置认证；需要登录态时选 Bearer / Basic / API Key，生成用例时会自动转成请求头。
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
                      前置处理器（{form.pre_processors?.length ?? 0}）
                    </button>
                    <button
                      type="button"
                      className={clsx(processorSide === 'post' && 'is-active')}
                      onClick={() => setProcessorSide('post')}
                    >
                      后置处理器（{form.post_processors?.length ?? 0}）
                    </button>
                  </div>
                  <span className="text-[11px] text-subtle">SQL / Redis / Kafka 读写，结果写入变量</span>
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
                    请求前按真实请求体算值，响应后改写变量或断言；与新建压测任务的脚本钩子同一套配置。
                  </p>
                  {form.script ? (
                    <button
                      type="button"
                      className="btn btn-xs btn-ghost"
                      onClick={() => patch({ script: undefined })}
                    >
                      清空脚本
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
                  该接口执行后的思考时间，覆盖全局配置；支持固定、均匀随机与正态分布。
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
      title={`引用关系：${def?.name ?? ''}`}
      subtitle="查看哪些用例引用了这条定义，以及是否落后于当前版本"
      onClose={onClose}
      footer={
        <button type="button" className="btn btn-sm ml-auto" onClick={onClose}>
          关闭
        </button>
      }
    >
      <div className="flex flex-col gap-3">
        <p className="text-sm text-muted-fg">
          当前版本 v{def?.version}；引用旧版本的用例可以同步更新
        </p>
        {query.isPending ? (
          <TableSkeleton rows={3} />
        ) : references.length === 0 ? (
          <p className="text-xs text-subtle">还没有用例引用这条定义</p>
        ) : (
          <table className="gs-table">
            <thead>
              <tr>
                <th>用例</th>
                <th style={{ width: '22%' }}>接口</th>
                <th style={{ width: '18%' }}>引用版本</th>
                <th style={{ width: '14%' }}>状态</th>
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
                        <span className="dot" /> 定义有更新
                      </span>
                    ) : (
                      <span className="badge badge-good">
                        <span className="dot" /> 已同步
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

  useEffect(() => {
    if (name === '') setName(def.name)
  }, [def])

  return (
    <Drawer
      open
      width={540}
      title={`从定义生成用例：${def.name}`}
      subtitle="用例正文由定义展开，后续定义更新时可一键同步"
      onClose={onClose}
      footer={
        <div className="ml-auto flex gap-2">
          <button type="button" className="btn btn-sm" onClick={onClose}>
            取消
          </button>
          <button
            type="button"
            className="btn btn-sm btn-primary"
            disabled={pending || name.trim() === ''}
            onClick={() => onSubmit(name.trim(), folderId)}
          >
            {pending ? '生成中…' : '生成用例'}
          </button>
        </div>
      }
    >
      <div className="flex flex-col gap-3">
        <p className="text-sm text-muted-fg">
          用例正文由定义展开（方法 / 地址 / 请求头 / 请求体 / 认证），接口带 ref 标记；
          定义更新后这里会提示同步
        </p>
        <input
          className="input"
          value={name}
          onChange={event => setName(event.target.value)}
          placeholder="用例名称（默认同定义名）"
        />
        <Select className="input" value={folderId} onChange={event => setFolderId(event.target.value)}>
          <option value="">未分组</option>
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
  const query = useQuery({
    queryKey: ['case-sync-preview', caseId, apiName],
    queryFn: () => api.caseSyncPreview(caseId, apiName),
    enabled: open,
  })
  const apply = useMutation({
    mutationFn: () => api.caseSyncApply(caseId, apiName),
    onSuccess: () => {
      toast.success('已同步到定义当前版本', { description: '同步结果已生成一个新版本' })
      onSynced()
      onClose()
    },
    onError: error => toast.error('同步失败', { description: errorText(error) }),
  })

  return (
    <Drawer
      open={open}
      width={880}
      title={`接口与用例差异对比：${apiName}`}
      subtitle={`定义「${defName}」已更新，确认差异后再同步`}
      onClose={onClose}
      footer={
        <div className="ml-auto flex gap-2">
          <button type="button" className="btn btn-sm" onClick={onClose}>
            取消
          </button>
          <button
            type="button"
            className="btn btn-sm btn-primary"
            disabled={query.isPending || apply.isPending}
            onClick={() => apply.mutate()}
          >
            {apply.isPending ? '同步中…' : '同步定义参数'}
          </button>
        </div>
      }
    >
      <div className="flex flex-col gap-3">
        <p className="text-sm text-muted-fg">
          定义「{defName}」已更新：下面是「用例当前 → 定义当前」的差异；同步会更新
          方法 / 地址 / 请求头 / 请求体 / 断言 / 提取器，用例的编排（依赖、权重、等待时间、前后置脚本）保持不变
        </p>
        {query.isPending ? (
          <TableSkeleton rows={4} />
        ) : query.isError ? (
          <p className="text-xs text-danger">{errorText(query.error)}</p>
        ) : (
          <DiffView
            diff={query.data?.diff ?? ''}
            emptyText="（参数一致，无需同步）"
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
