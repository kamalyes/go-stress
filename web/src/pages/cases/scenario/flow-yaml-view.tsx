/**
 * YAML 源码视图：与画布是同一份 IR 的两个视图
 *
 * 读取用例正文直接编辑并提交版本；校验走 FlowValidate（同一套解析/校验逻辑），
 * 保存后通知上层失效流程查询，切回画布即看到最新 IR。
 *
 * [EN] YAML source view over the same flow IR: edit case content, validate via FlowValidate, commit.
 */
import { useEffect, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'
import { IconAlertTriangle, IconCircleCheck, IconDeviceFloppy, IconRefresh } from '@tabler/icons-react'
import { ConfigEditor } from '@/components/code-editor'
import { EmptyState, TableSkeleton } from '@/components/ui'
import { api, errorText, flowApi, type CaseDetailResponse } from '@/lib/api'
import type { V1FlowIssue, V1FlowValidateResponse } from '@/lib/api/business'

export function FlowYamlView({
  caseId,
  onIssues,
}: {
  caseId: string
  /** 把校验问题同步给上层，切回画布时节点仍能看到问题标记 */
  onIssues: (issues: V1FlowIssue[]) => void
}) {
  const queryClient = useQueryClient()
  const detailQuery = useQuery({
    queryKey: ['case', caseId],
    queryFn: () => api.getCase(caseId),
  })
  const detail = detailQuery.data as CaseDetailResponse | undefined
  const [content, setContent] = useState('')
  const [baseline, setBaseline] = useState('')
  const [issues, setIssues] = useState<V1FlowIssue[]>([])
  const [validated, setValidated] = useState(false)

  useEffect(() => {
    if (!detail) return
    const text = detail.content ?? ''
    setContent(text)
    setBaseline(text)
  }, [detail])

  const dirty = content !== baseline

  const validate = useMutation({
    mutationFn: () => flowApi.validateFlow({ content }),
    onSuccess: (result: V1FlowValidateResponse) => {
      const list = result.issues ?? []
      setIssues(list)
      setValidated(true)
      onIssues(list)
      if (result.ok) toast.success('YAML 校验通过')
      else toast.error(`YAML 有 ${list.length} 个问题`, { description: list[0]?.message })
    },
    onError: error => toast.error('校验失败', { description: errorText(error) }),
  })

  const save = useMutation({
    mutationFn: async () => {
      if (!detail) throw new Error('用例尚未加载完成')
      const item = detail.case
      return api.commitCase(caseId, {
        content,
        name: item.name,
        folder: item.folder,
        folder_id: item.folder_id ?? '',
        tags: item.tags ?? [],
        message: '积木流程：YAML 源码修改',
      })
    },
    onSuccess: () => {
      toast.success('YAML 已保存为新版本', {
        description: '切回画布会重新加载最新流程',
      })
      setBaseline(content)
      void queryClient.invalidateQueries({ queryKey: ['case-flow', caseId] })
      void queryClient.invalidateQueries({ queryKey: ['case', caseId] })
      void queryClient.invalidateQueries({ queryKey: ['case-preview', caseId] })
      void queryClient.invalidateQueries({ queryKey: ['cases'] })
    },
    onError: error => toast.error('保存 YAML 失败', { description: errorText(error) }),
  })

  if (detailQuery.isPending) return <TableSkeleton rows={6} />
  if (detailQuery.isError) {
    return (
      <EmptyState
        icon="!"
        title="用例正文加载失败"
        hint={errorText(detailQuery.error)}
        action={
          <button type="button" className="btn btn-sm" onClick={() => void detailQuery.refetch()}>
            重试
          </button>
        }
      />
    )
  }

  if (!detail) return <TableSkeleton rows={6} />

  return (
    <div className="flex min-h-0 flex-1 flex-col">
      <div className="flex flex-wrap items-center gap-2 border-b border-border px-4 py-2.5">
        <button
          type="button"
          className="btn btn-sm"
          disabled={validate.isPending}
          onClick={() => validate.mutate()}
        >
          {validate.isPending ? '校验中…' : '校验 YAML'}
        </button>
        <button
          type="button"
          className="btn btn-sm btn-primary"
          disabled={!dirty || save.isPending}
          onClick={() => save.mutate()}
        >
          <IconDeviceFloppy size={14} stroke={1.8} />
          {save.isPending ? '保存中…' : '保存 YAML'}
        </button>
        <button
          type="button"
          className="btn btn-sm btn-ghost"
          title="放弃修改"
          disabled={!dirty}
          onClick={() => {
            setContent(baseline)
            setIssues([])
            setValidated(false)
          }}
        >
          重置
        </button>
        <button
          type="button"
          className="btn btn-sm btn-ghost"
          title="重新加载用例正文"
          onClick={() => void detailQuery.refetch()}
        >
          <IconRefresh size={14} stroke={1.8} />
        </button>
        {dirty ? <span className="text-[11px] text-warning">有未保存的 YAML 修改</span> : null}
        <span className="ml-auto text-[11px] text-subtle">
          YAML 与画布共用同一份流程 IR：apis 是请求节点，flow 段是控制块与显式边
        </span>
      </div>

      <div className="min-h-0 flex-1 overflow-auto px-4 py-3">
        <ConfigEditor
          value={content}
          language={detail.case.format === 'json' ? 'json' : 'yaml'}
          onChange={value => setContent(value)}
          height="min(56vh, 560px)"
        />

        {validated ? (
          <div className="mt-3 rounded-[10px] border border-border bg-background p-3">
            {issues.length === 0 ? (
              <p className="flex items-center gap-1.5 text-xs text-success">
                <IconCircleCheck size={14} stroke={1.8} /> 校验通过，没有发现问题
              </p>
            ) : (
              <div className="flex flex-col gap-1.5">
                <p className="flex items-center gap-1.5 text-xs text-danger">
                  <IconAlertTriangle size={14} stroke={1.8} /> 发现 {issues.length} 个问题
                </p>
                {issues.map((issue, index) => (
                  <div key={index} className="flex items-start gap-1.5 text-[11px] text-muted-fg">
                    <span className="text-danger">!</span>
                    <span>
                      {issue.node_id ? (
                        <code className="mr-1 rounded bg-muted px-1 font-mono text-[10px]">{issue.node_id}</code>
                      ) : null}
                      {issue.field ? <span className="mr-1 text-subtle">[{issue.field}]</span> : null}
                      {issue.message}
                    </span>
                  </div>
                ))}
              </div>
            )}
          </div>
        ) : null}
      </div>
    </div>
  )
}
