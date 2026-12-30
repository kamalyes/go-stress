/**
 * 用例库数据层
 *
 * 页面只负责布局与弹窗开关；列表、草稿、脏检查与全部写操作都收敛在这里，
 * 组件之间通过这个 hook 共享同一份状态，避免把请求逻辑散进各个 tsx
 */
import { useEffect, useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'
import { api, errorText, type CaseCommitInput, type CaseValidation } from '@/lib/api'
import { translate } from '@/lib/i18n'
import {
  EMPTY_DRAFT,
  NEW_CASE_TEMPLATE,
  parseTags,
  type CaseDraft,
  type CaseDraftPatch,
  type CaseRunOptions,
} from '../case-shared'

export function useCaseLibrary(selectedId: string | null, setSelectedId: (id: string | null) => void) {
  const queryClient = useQueryClient()
  // 目录选择：null 全部、空串未分组、其余为目录 ID；新建与导入都落在当前目录
  const [folderSelection, setFolderSelection] = useState<string | null>(null)
  const [draft, setDraft] = useState<CaseDraft>(EMPTY_DRAFT)
  const [validation, setValidation] = useState<CaseValidation | null>(null)

  const casesQuery = useQuery({
    queryKey: ['cases'],
    queryFn: api.listCases,
    refetchInterval: 30000,
  })

  // 目录树与计划页共用一份数据，目录不可用时前端只显示平铺列表
  const foldersQuery = useQuery({ queryKey: ['folders'], queryFn: api.listFolders, retry: 1 })
  const folders = useMemo(() => foldersQuery.data?.folders ?? [], [foldersQuery.data])

  const detailQuery = useQuery({
    queryKey: ['case', selectedId],
    queryFn: () => api.getCase(selectedId as string),
    enabled: Boolean(selectedId),
  })

  // 详情到达后重置草稿：切换用例、提交后刷新都会走这里
  useEffect(() => {
    const detail = detailQuery.data
    if (!detail) return
    setDraft({
      name: detail.case.name,
      folder: detail.case.folder,
      folderId: detail.case.folder_id ?? '',
      tags: (detail.case.tags ?? []).join(', '),
      content: detail.content,
    })
    setValidation(null)
  }, [detailQuery.data])

  const cases = useMemo(() => casesQuery.data?.cases ?? [], [casesQuery.data])
  const selected = cases.find(item => item.id === selectedId) ?? detailQuery.data?.case ?? null
  const dirty =
    Boolean(selected) &&
    (draft.name !== selected?.name ||
      draft.folder !== (selected?.folder ?? '') ||
      draft.folderId !== (selected?.folder_id ?? '') ||
      draft.tags !== (selected?.tags ?? []).join(', ') ||
      draft.content !== detailQuery.data?.content)

  const invalidate = () => {
    void queryClient.invalidateQueries({ queryKey: ['cases'] })
    if (selectedId) void queryClient.invalidateQueries({ queryKey: ['case', selectedId] })
  }

  const updateDraft = (patch: CaseDraftPatch) => setDraft(previous => ({ ...previous, ...patch }))

  // 提交与预览、试跑共用同一份入参，避免「保存的」和「跑起来的」不是同一份内容
  const buildCommit = (message: string): CaseCommitInput => ({
    message,
    name: draft.name.trim(),
    folder: draft.folder.trim(),
    folder_id: draft.folderId,
    tags: parseTags(draft.tags),
    content: draft.content,
  })

  const create = useMutation({
    mutationFn: () =>
      api.createCase({
        name: translate('cases.lib.newCaseName'),
        folder: '',
        folder_id: folderSelection || undefined,
        content: NEW_CASE_TEMPLATE,
        filename: 'case.yaml',
      }),
    onSuccess: ({ case: created }) => {
      toast.success(translate('cases.lib.created'), { description: translate('cases.lib.createdDesc') })
      setSelectedId(created.id)
      invalidate()
    },
    onError: error => toast.error(translate('cases.lib.createFailed'), { description: errorText(error) }),
  })

  const commit = useMutation({
    mutationFn: (message: string) => {
      if (!selectedId) throw new Error(translate('cases.lib.noCase'))
      return api.commitCase(selectedId, buildCommit(message))
    },
    onSuccess: ({ case: saved }) => {
      toast.success(translate('cases.lib.committed'), { description: `${saved.name} · ${saved.entry}` })
      // 用刚提交的内容回填缓存，避免立刻重拉把编辑器光标位置冲掉
      queryClient.setQueryData(['case', saved.id], { case: saved, content: draft.content })
      invalidate()
      void queryClient.invalidateQueries({ queryKey: ['case-revisions', saved.id] })
      void queryClient.invalidateQueries({ queryKey: ['case-preview', saved.id] })
    },
    onError: error => toast.error(translate('cases.lib.commitFailed'), { description: errorText(error) }),
  })

  // 只保存用例信息（名称/目录/标签）：正文传空串让后端沿用当前内容，
  // 避免覆盖画布里尚未保存的流程改动
  const saveMeta = useMutation({
    mutationFn: async () => {
      if (!selectedId) throw new Error(translate('cases.lib.noCase'))
      const name = draft.name.trim()
      if (!name) throw new Error(translate('cases.lib.nameRequired'))
      return api.commitCase(selectedId, {
        name,
        folder: draft.folder.trim(),
        folder_id: draft.folderId,
        tags: parseTags(draft.tags),
        content: '',
        message: translate('cases.lib.metaCommitMessage'),
      })
    },
    onSuccess: ({ case: saved }) => {
      toast.success(translate('cases.lib.metaSaved'), { description: saved.name })
      invalidate()
      void queryClient.invalidateQueries({ queryKey: ['case-revisions', saved.id] })
    },
    onError: error => toast.error(translate('cases.lib.metaSaveFailed'), { description: errorText(error) }),
  })

  const validate = useMutation({
    mutationFn: async () => {
      if (!selectedId) throw new Error(translate('cases.lib.noCase'))
      // 未提交的修改先落盘：预检必须针对用户眼前这份内容
      if (dirty) await api.commitCase(selectedId, buildCommit(translate('cases.lib.commitAndValidate')))
      return api.validateCase(selectedId)
    },
    onSuccess: result => {
      setValidation(result)
      if (dirty) invalidate()
      if (result.ok) toast.success(translate('cases.lib.validPassed'))
      else toast.error(translate('cases.lib.validFailed'), { description: result.error })
    },
    onError: error => toast.error(translate('cases.lib.validateFailed'), { description: errorText(error) }),
  })

  // 预检缺失变量时就地配置凭证：保存后立即重跑预检，缺变量提示随之消失
  const saveSecrets = useMutation({
    mutationFn: (values: Record<string, string>) =>
      Promise.all(
        Object.entries(values).map(([key, value]) =>
          api.saveSecret(key, { value, description: translate('cases.lib.secretDesc') }),
        ),
      ),
    onSuccess: () => {
      toast.success(translate('cases.lib.secretSaved'))
      void queryClient.invalidateQueries({ queryKey: ['secrets'] })
      validate.mutate()
    },
    onError: error => toast.error(translate('cases.lib.secretSaveFailed'), { description: errorText(error) }),
  })

  const remove = useMutation({
    mutationFn: (id: string) => api.deleteCase(id),
    onSuccess: () => {
      toast.success(translate('cases.lib.deleted'))
      setSelectedId(null)
      invalidate()
    },
    onError: error => toast.error(translate('cases.lib.deleteFailed'), { description: errorText(error) }),
  })

  // 批量删除 / 批量移动：成功多少算多少，失败项把第一条原因带出来
  const batchDelete = useMutation({
    mutationFn: (ids: string[]) => api.batchDeleteCases(ids),
    onSuccess: result => {
      const count = result.deleted?.length ?? 0
      const failed = Object.values(result.failed ?? {})
      if (failed.length > 0) {
        toast.warning(translate('cases.lib.batchDeletedPartial', { count, failed: failed.length }), { description: failed[0] })
      } else {
        toast.success(translate('cases.lib.batchDeleted', { count }))
      }
      if (selectedId && result.deleted?.includes(selectedId)) setSelectedId(null)
      invalidate()
      void queryClient.invalidateQueries({ queryKey: ['folders'] })
    },
    onError: error => toast.error(translate('cases.lib.batchDeleteFailed'), { description: errorText(error) }),
  })

  const batchMove = useMutation({
    mutationFn: (input: { ids: string[]; folderId: string }) =>
      api.batchMoveCases(input.ids, input.folderId),
    onSuccess: result => {
      const count = result.moved?.length ?? 0
      const failed = Object.values(result.failed ?? {})
      if (failed.length > 0) {
        toast.warning(translate('cases.lib.batchMovedPartial', { count, failed: failed.length }), { description: failed[0] })
      } else {
        toast.success(translate('cases.lib.batchMoved', { count }))
      }
      invalidate()
      void queryClient.invalidateQueries({ queryKey: ['folders'] })
    },
    onError: error => toast.error(translate('cases.lib.batchMoveFailed'), { description: errorText(error) }),
  })

  const run = useMutation({
    mutationFn: async (options: CaseRunOptions) => {
      if (!selectedId) throw new Error(translate('cases.lib.noCase'))
      if (dirty) await api.commitCase(selectedId, buildCommit(translate('cases.lib.commitAndRun')))
      return api.runCase(selectedId, options)
    },
    onSuccess: result => {
      if (dirty) invalidate()
      if (result.warning) {
        toast.warning(translate('cases.lib.createdNotStarted'), { description: result.warning })
      } else {
        toast.success(result.started ? translate('cases.lib.taskStarted') : translate('cases.lib.taskCreated'), {
          description: `task ${result.task_id}`,
        })
      }
    },
    onError: error => toast.error(translate('cases.lib.runFailed'), { description: errorText(error) }),
  })

  const importZip = useMutation({
    mutationFn: ({ file, folder, tags }: { file: File; folder: string; tags: string }) =>
      api.importCasesZip(file, { folder, folder_id: folderSelection || undefined, tags }),
    onSuccess: result => {
      const count = result.cases?.length ?? 0
      const skipped = result.skipped?.length ?? 0
      toast.success(translate('cases.lib.zipImported', { count }), {
        description:
          skipped > 0
            ? translate('cases.lib.zipSkipped', { skipped })
            : translate('cases.lib.zipScanned', { scanned: result.scanned }),
      })
      invalidate()
      const first = result.cases?.[0]
      if (first) setSelectedId(first.id)
    },
    onError: error => toast.error(translate('cases.lib.importFailed'), { description: errorText(error) }),
  })

  const importGit = useMutation({
    mutationFn: ({ url, ref, folder }: { url: string; ref: string; folder: string }) =>
      api.importCasesGit({
        url,
        ref,
        folder,
        folder_id: folderSelection || undefined,
        tags: ['git'],
      }),
    onSuccess: result => {
      toast.success(translate('cases.lib.zipImported', { count: result.cases?.length ?? 0 }), { description: result.workspace })
      invalidate()
      const first = result.cases?.[0]
      if (first) setSelectedId(first.id)
    },
    onError: error => toast.error(translate('cases.lib.importFailed'), { description: errorText(error) }),
  })

  const fromRun = useMutation({
    mutationFn: (taskId: string) => api.createCaseFromRun(taskId),
    onSuccess: ({ case: created }) => {
      toast.success(translate('cases.lib.fromRunGenerated'))
      invalidate()
      setSelectedId(created.id)
    },
    onError: error => toast.error(translate('cases.lib.fromRunFailed'), { description: errorText(error) }),
  })

  // Swagger / OpenAPI：文件、地址或原文都走同一个接口；
  // 落点是定义层（对齐 v3）或用例，前端按返回的 target 分支提示
  const importSwagger = useMutation({
    mutationFn: (input: {
      file?: File
      source?: string
      base_url?: string
      filter?: string
      name?: string
      folder_id?: string
      interval_minutes?: number
      target?: 'case' | 'definition'
      mode?: 'overwrite' | 'skip'
    }) =>
      api.importCaseSwagger({
        ...input,
        folder_id: input.folder_id || folderSelection || undefined,
      }),
    onSuccess: result => {
      if (result.case) {
        toast.success(translate('cases.lib.swaggerImported', { count: result.api_count }), {
          description: result.schedule
            ? translate('cases.lib.swaggerCaseScheduleDesc', {
                name: result.case.name,
                minutes: result.schedule.interval_minutes,
              })
            : translate('cases.lib.swaggerCaseDesc', { name: result.case.name }),
        })
      } else {
        toast.success(translate('cases.lib.swaggerDefsImported', { count: result.api_count }), {
          description: translate('cases.lib.swaggerDefsDesc', {
            created: result.created ?? 0,
            updated: result.updated ?? 0,
          }),
        })
      }
      invalidate()
      void queryClient.invalidateQueries({ queryKey: ['folders'] })
      void queryClient.invalidateQueries({ queryKey: ['swagger-schedules'] })
      void queryClient.invalidateQueries({ queryKey: ['api-defs'] })
      if (result.case) {
        setSelectedId(result.case.id)
        if (result.folder_id) setFolderSelection(result.folder_id)
      }
    },
    onError: error => toast.error(translate('cases.lib.importFailed'), { description: errorText(error) }),
  })

  const importPostman = useMutation({
    mutationFn: (input: {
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
    }) =>
      api.importCasePostman({
        ...input,
        folder_id: input.folder_id || folderSelection || undefined,
      }),
    onSuccess: result => {
      if (result.case) {
        toast.success(translate('cases.lib.postmanImported', { count: result.api_count }), {
          description: translate('cases.lib.swaggerCaseDesc', { name: result.case.name }),
        })
      } else {
        toast.success(translate('cases.lib.postmanDefsImported', { count: result.api_count }), {
          description: translate('cases.lib.postmanDefsDesc', {
            created: result.created ?? 0,
            updated: result.updated ?? 0,
          }),
        })
      }
      invalidate()
      void queryClient.invalidateQueries({ queryKey: ['folders'] })
      void queryClient.invalidateQueries({ queryKey: ['api-defs'] })
      if (result.case) {
        setSelectedId(result.case.id)
        if (result.folder_id) setFolderSelection(result.folder_id)
      }
    },
    onError: error => toast.error(translate('cases.lib.postmanFailed'), { description: errorText(error) }),
  })

  // 目录：新建 / 改名 / 删除都走目录接口，用例只保存 folder_id
  const createFolder = useMutation({
    mutationFn: (input: { parentId: string; name: string }) =>
      api.createFolder({ name: input.name, parent_id: input.parentId }),
    onSuccess: ({ folder }) => {
      toast.success(translate('cases.lib.folderCreated', { path: folder.path }))
      void queryClient.invalidateQueries({ queryKey: ['folders'] })
    },
    onError: error => toast.error(translate('cases.lib.folderCreateFailed', { message: errorText(error) })),
  })

  const renameFolder = useMutation({
    mutationFn: (input: { id: string; name: string }) => api.updateFolder(input.id, { name: input.name }),
    onSuccess: ({ folder }) => {
      toast.success(translate('cases.lib.folderRenamed', { path: folder.path }))
      void queryClient.invalidateQueries({ queryKey: ['folders'] })
    },
    onError: error => toast.error(translate('cases.lib.folderRenameFailed', { message: errorText(error) })),
  })

  const removeFolder = useMutation({
    mutationFn: (id: string) => api.deleteFolder(id),
    onSuccess: () => {
      toast.success(translate('cases.lib.folderDeleted'))
      void queryClient.invalidateQueries({ queryKey: ['folders'] })
      void queryClient.invalidateQueries({ queryKey: ['cases'] })
    },
    onError: error => toast.error(translate('cases.lib.folderDeleteFailed', { message: errorText(error) })),
  })

  return {
    // 数据
    casesQuery,
    cases,
    selected,
    selectedId,
    selectCase: setSelectedId,
    detailQuery,
    // 目录
    foldersQuery,
    folders,
    folderSelection,
    selectFolder: setFolderSelection,
    createFolder,
    renameFolder,
    removeFolder,
    // 草稿
    draft,
    updateDraft,
    dirty,
    validation,
    // 操作
    create,
    commit,
    saveMeta,
    validate,
    saveSecrets,
    remove,
    batchDelete,
    batchMove,
    run,
    importZip,
    importGit,
    importSwagger,
    importPostman,
    fromRun,
    refresh: () => {
      void casesQuery.refetch()
      void foldersQuery.refetch()
      if (selectedId) void detailQuery.refetch()
    },
  }
}
