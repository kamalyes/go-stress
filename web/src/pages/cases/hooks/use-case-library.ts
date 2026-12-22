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
import {
  EMPTY_DRAFT,
  NEW_CASE_TEMPLATE,
  parseTags,
  type CaseDraft,
  type CaseDraftPatch,
  type CaseRunOptions,
} from '../case-shared'

export function useCaseLibrary() {
  const queryClient = useQueryClient()
  const [selectedId, setSelectedId] = useState<string | null>(null)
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
  const selected = cases.find(item => item.id === selectedId) ?? null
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
        name: '新建用例',
        folder: '',
        folder_id: folderSelection || undefined,
        content: NEW_CASE_TEMPLATE,
        filename: 'case.yaml',
      }),
    onSuccess: ({ case: created }) => {
      toast.success('用例已创建', { description: '编辑后提交，历史会从初始版本开始' })
      setSelectedId(created.id)
      invalidate()
    },
    onError: error => toast.error('创建失败', { description: errorText(error) }),
  })

  const commit = useMutation({
    mutationFn: (message: string) => {
      if (!selectedId) throw new Error('未选择用例')
      return api.commitCase(selectedId, buildCommit(message))
    },
    onSuccess: ({ case: saved }) => {
      toast.success('提交成功', { description: `${saved.name} · ${saved.entry}` })
      // 用刚提交的内容回填缓存，避免立刻重拉把编辑器光标位置冲掉
      queryClient.setQueryData(['case', saved.id], { case: saved, content: draft.content })
      invalidate()
      void queryClient.invalidateQueries({ queryKey: ['case-revisions', saved.id] })
      void queryClient.invalidateQueries({ queryKey: ['case-preview', saved.id] })
    },
    onError: error => toast.error('提交失败', { description: errorText(error) }),
  })

  // 只保存用例信息（名称/目录/标签）：正文传空串让后端沿用当前内容，
  // 避免覆盖画布里尚未保存的流程改动
  const saveMeta = useMutation({
    mutationFn: async () => {
      if (!selectedId) throw new Error('未选择用例')
      const name = draft.name.trim()
      if (!name) throw new Error('用例名称不能为空')
      return api.commitCase(selectedId, {
        name,
        folder: draft.folder.trim(),
        folder_id: draft.folderId,
        tags: parseTags(draft.tags),
        content: '',
        message: '更新用例信息',
      })
    },
    onSuccess: ({ case: saved }) => {
      toast.success('用例信息已保存', { description: saved.name })
      invalidate()
      void queryClient.invalidateQueries({ queryKey: ['case-revisions', saved.id] })
    },
    onError: error => toast.error('保存用例信息失败', { description: errorText(error) }),
  })

  const validate = useMutation({
    mutationFn: async () => {
      if (!selectedId) throw new Error('未选择用例')
      // 未提交的修改先落盘：预检必须针对用户眼前这份内容
      if (dirty) await api.commitCase(selectedId, buildCommit('保存并预检'))
      return api.validateCase(selectedId)
    },
    onSuccess: result => {
      setValidation(result)
      if (dirty) invalidate()
      if (result.ok) toast.success('预检通过')
      else toast.error('预检未通过', { description: result.error })
    },
    onError: error => toast.error('预检失败', { description: errorText(error) }),
  })

  // 预检缺失变量时就地配置凭证：保存后立即重跑预检，缺变量提示随之消失
  const saveSecrets = useMutation({
    mutationFn: (values: Record<string, string>) =>
      Promise.all(
        Object.entries(values).map(([key, value]) =>
          api.saveSecret(key, { value, description: '用例凭证' }),
        ),
      ),
    onSuccess: () => {
      toast.success('凭证已保存')
      void queryClient.invalidateQueries({ queryKey: ['secrets'] })
      validate.mutate()
    },
    onError: error => toast.error('凭证保存失败', { description: errorText(error) }),
  })

  const remove = useMutation({
    mutationFn: (id: string) => api.deleteCase(id),
    onSuccess: () => {
      toast.success('用例已删除')
      setSelectedId(null)
      invalidate()
    },
    onError: error => toast.error('删除失败', { description: errorText(error) }),
  })

  // 批量删除 / 批量移动：成功多少算多少，失败项把第一条原因带出来
  const batchDelete = useMutation({
    mutationFn: (ids: string[]) => api.batchDeleteCases(ids),
    onSuccess: result => {
      const count = result.deleted?.length ?? 0
      const failed = Object.values(result.failed ?? {})
      if (failed.length > 0) {
        toast.warning(`已删除 ${count} 个用例，${failed.length} 个失败`, { description: failed[0] })
      } else {
        toast.success(`已删除 ${count} 个用例`)
      }
      if (selectedId && result.deleted?.includes(selectedId)) setSelectedId(null)
      invalidate()
      void queryClient.invalidateQueries({ queryKey: ['folders'] })
    },
    onError: error => toast.error('批量删除失败', { description: errorText(error) }),
  })

  const batchMove = useMutation({
    mutationFn: (input: { ids: string[]; folderId: string }) =>
      api.batchMoveCases(input.ids, input.folderId),
    onSuccess: result => {
      const count = result.moved?.length ?? 0
      const failed = Object.values(result.failed ?? {})
      if (failed.length > 0) {
        toast.warning(`已移动 ${count} 个用例，${failed.length} 个失败`, { description: failed[0] })
      } else {
        toast.success(`已移动 ${count} 个用例`)
      }
      invalidate()
      void queryClient.invalidateQueries({ queryKey: ['folders'] })
    },
    onError: error => toast.error('批量移动失败', { description: errorText(error) }),
  })

  const run = useMutation({
    mutationFn: async (options: CaseRunOptions) => {
      if (!selectedId) throw new Error('未选择用例')
      if (dirty) await api.commitCase(selectedId, buildCommit('保存并试跑'))
      return api.runCase(selectedId, options)
    },
    onSuccess: result => {
      if (dirty) invalidate()
      if (result.warning) {
        toast.warning('任务已创建，但未启动', { description: result.warning })
      } else {
        toast.success(result.started ? '任务已启动' : '任务已创建', {
          description: `task ${result.task_id}`,
        })
      }
    },
    onError: error => toast.error('试跑失败', { description: errorText(error) }),
  })

  const importZip = useMutation({
    mutationFn: ({ file, folder, tags }: { file: File; folder: string; tags: string }) =>
      api.importCasesZip(file, { folder, folder_id: folderSelection || undefined, tags }),
    onSuccess: result => {
      const count = result.cases?.length ?? 0
      const skipped = result.skipped?.length ?? 0
      toast.success(`导入 ${count} 个用例`, {
        description: skipped > 0 ? `另有 ${skipped} 个文件未识别为压测配置` : `扫描 ${result.scanned} 个配置文件`,
      })
      invalidate()
      const first = result.cases?.[0]
      if (first) setSelectedId(first.id)
    },
    onError: error => toast.error('导入失败', { description: errorText(error) }),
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
      toast.success(`导入 ${result.cases?.length ?? 0} 个用例`, { description: result.workspace })
      invalidate()
      const first = result.cases?.[0]
      if (first) setSelectedId(first.id)
    },
    onError: error => toast.error('导入失败', { description: errorText(error) }),
  })

  const fromRun = useMutation({
    mutationFn: (taskId: string) => api.createCaseFromRun(taskId),
    onSuccess: ({ case: created }) => {
      toast.success('已从运行记录生成用例')
      invalidate()
      setSelectedId(created.id)
    },
    onError: error => toast.error('生成失败', { description: errorText(error) }),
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
        toast.success(`已导入 ${result.api_count} 个接口`, {
          description: result.schedule
            ? `用例「${result.case.name}」，已开启每 ${result.schedule.interval_minutes} 分钟同步`
            : `用例「${result.case.name}」`,
        })
      } else {
        toast.success(`已导入 ${result.api_count} 个接口定义`, {
          description: `新增 ${result.created ?? 0} 个，更新 ${result.updated ?? 0} 个（覆盖模式）`,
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
    onError: error => toast.error('导入失败', { description: errorText(error) }),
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
        toast.success(`已导入 ${result.api_count} 个请求`, {
          description: `用例「${result.case.name}」`,
        })
      } else {
        toast.success(`已导入 ${result.api_count} 个接口定义`, {
          description: `新增 ${result.created ?? 0} 个，更新 ${result.updated ?? 0} 个`,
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
    onError: error => toast.error('导入 Postman Collection 失败', { description: errorText(error) }),
  })

  // 目录：新建 / 改名 / 删除都走目录接口，用例只保存 folder_id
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
      void queryClient.invalidateQueries({ queryKey: ['cases'] })
    },
    onError: error => toast.error(`删除目录失败：${errorText(error)}`),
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
