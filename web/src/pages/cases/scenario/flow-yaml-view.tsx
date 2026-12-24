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
import { useI18n } from '@/lib/i18n'

export function FlowYamlView({
  caseId,
  onIssues,
}: {
  caseId: string
  /** 把校验问题同步给上层，切回画布时节点仍能看到问题标记 */
  onIssues: (issues: V1FlowIssue[]) => void
}) {
  const queryClient = useQueryClient()
  const { t } = useI18n()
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
      if (result.ok) toast.success(t('cases.yaml.validated'))
      else toast.error(t('cases.yaml.issuesToast', { count: list.length }), { description: list[0]?.message })
    },
    onError: error => toast.error(t('cases.yaml.validateFailed'), { description: errorText(error) }),
  })

  const save = useMutation({
    mutationFn: async () => {
      if (!detail) throw new Error(t('cases.yaml.notLoaded'))
      const item = detail.case
      return api.commitCase(caseId, {
        content,
        name: item.name,
        folder: item.folder,
        folder_id: item.folder_id ?? '',
        tags: item.tags ?? [],
        message: t('cases.yaml.commitMessage'),
      })
    },
    onSuccess: () => {
      toast.success(t('cases.yaml.saved'), {
        description: t('cases.yaml.savedDesc'),
      })
      setBaseline(content)
      void queryClient.invalidateQueries({ queryKey: ['case-flow', caseId] })
      void queryClient.invalidateQueries({ queryKey: ['case', caseId] })
      void queryClient.invalidateQueries({ queryKey: ['case-preview', caseId] })
      void queryClient.invalidateQueries({ queryKey: ['cases'] })
    },
    onError: error => toast.error(t('cases.yaml.saveFailed'), { description: errorText(error) }),
  })

  if (detailQuery.isPending) return <TableSkeleton rows={6} />
  if (detailQuery.isError) {
    return (
      <EmptyState
        icon="!"
        title={t('cases.yaml.loadFailed')}
        hint={errorText(detailQuery.error)}
        action={
          <button type="button" className="btn btn-sm" onClick={() => void detailQuery.refetch()}>
            {t('cases.common.retry')}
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
          {validate.isPending ? t('cases.yaml.validating') : t('cases.yaml.validate')}
        </button>
        <button
          type="button"
          className="btn btn-sm btn-primary"
          disabled={!dirty || save.isPending}
          onClick={() => save.mutate()}
        >
          <IconDeviceFloppy size={14} stroke={1.8} />
          {save.isPending ? t('cases.yaml.saving') : t('cases.yaml.save')}
        </button>
        <button
          type="button"
          className="btn btn-sm btn-ghost"
          title={t('cases.yaml.discard')}
          disabled={!dirty}
          onClick={() => {
            setContent(baseline)
            setIssues([])
            setValidated(false)
          }}
        >
          {t('cases.yaml.reset')}
        </button>
        <button
          type="button"
          className="btn btn-sm btn-ghost"
          title={t('cases.yaml.reloadTitle')}
          onClick={() => void detailQuery.refetch()}
        >
          <IconRefresh size={14} stroke={1.8} />
        </button>
        {dirty ? <span className="text-[11px] text-warning">{t('cases.yaml.unsaved')}</span> : null}
        <span className="ml-auto text-[11px] text-subtle">
          {t('cases.yaml.irHint')}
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
                <IconCircleCheck size={14} stroke={1.8} /> {t('cases.yaml.validNoIssues')}
              </p>
            ) : (
              <div className="flex flex-col gap-1.5">
                <p className="flex items-center gap-1.5 text-xs text-danger">
                  <IconAlertTriangle size={14} stroke={1.8} /> {t('cases.yaml.issuesFound', { count: issues.length })}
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
