import { useEffect } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { toast } from 'sonner'
import { api, errorText, type RecordEntryView } from '@/lib/api'
import { useI18n } from '@/lib/i18n'
import { Drawer } from '@/components/drawer'
import { MethodTag } from './method-tag'

/**
 * 单条录制记录详情弹层
 *
 * 列表接口只带 time/method/url/status，完整报文（请求头/请求体/响应头/响应体）
 * 在点开时按 seq 单独拉取，避免每 2 秒的轮询背上几十 KB 的报文
 */
export function EntryDialog({ entry, onClose }: { entry: RecordEntryView; onClose: () => void }) {
  const { t } = useI18n()
  const queryClient = useQueryClient()

  const detailQuery = useQuery({
    queryKey: ['record-entry', entry.seq],
    queryFn: () => api.recordEntryDetail(entry.seq),
    // 已录条目不可变，缓存住即可；删除时由 mutation 统一失效
    staleTime: Infinity,
    retry: false,
  })

  const deleteMutation = useMutation({
    mutationFn: () => api.deleteRecordEntry(entry.seq),
    onSuccess: data => {
      toast.success(t('task.record.toast.deleted'))
      queryClient.setQueryData(['record-status'], data)
      queryClient.removeQueries({ queryKey: ['record-entry'] })
      onClose()
    },
    onError: error => toast.error(t('task.record.toast.deleteFailed', { error: errorText(error) })),
  })

  const detail = detailQuery.data

  return (
    <Drawer
      open
      width={880}
      title={t('task.record.detail.title')}
      subtitle={entry.url}
      onClose={onClose}
      footer={
        <button
          type="button"
          className="btn btn-sm btn-danger"
          disabled={deleteMutation.isPending}
          onClick={() => deleteMutation.mutate()}
        >
          {deleteMutation.isPending
            ? t('task.record.action.deleting')
            : t('task.record.action.deleteOne')}
        </button>
      }
    >
      <div className="record-dialog">
        <div className="record-dialog-title mb-3">
          <MethodTag method={entry.method} />
          <span className="mono min-w-0 truncate" title={entry.url}>
            {entry.url}
          </span>
          <span className={`record-status ${statusTone(entry.status)}`}>{entry.status}</span>
        </div>
        <div className="flex flex-col gap-3">
          {detailQuery.isPending ? (
            <div className="record-dialog-empty">{t('task.record.detail.loading')}</div>
          ) : detailQuery.isError ? (
            <div className="record-dialog-empty">
              {t('task.record.detail.loadFailed', { error: errorText(detailQuery.error) })}
            </div>
          ) : !detail ? (
            <div className="record-dialog-empty">{t('task.record.detail.unavailable')}</div>
          ) : (
            <>
              <Section
                title={t('task.record.detail.section.requestHeaders')}
                content={prettyMap(detail.request_headers)}
              />
              <Section
                title={t('task.record.detail.section.requestBody')}
                content={prettyBody(detail.request_body)}
              />
              <Section
                title={t('task.record.detail.section.responseHeaders')}
                content={prettyMap(detail.response_headers)}
              />
              <Section
                title={t('task.record.detail.section.responseBody')}
                content={
                  detail.response_encoding === 'base64' ? null : prettyBody(detail.response_body)
                }
                hint={
                  detail.response_encoding === 'base64'
                    ? t('task.record.detail.binaryHint')
                    : undefined
                }
              />
            </>
          )}
        </div>
      </div>
    </Drawer>
  )
}

function Section({
  title,
  content,
  hint,
}: {
  title: string
  content: string | null
  hint?: string
}) {
  const { t } = useI18n()
  return (
    <div className="record-dialog-section">
      <span className="record-dialog-section-title">{title}</span>
      {content ? (
        <pre
          className="record-code"
          // 内容先经 escapeHtml 再按 token 套色，无注入面
          dangerouslySetInnerHTML={{ __html: highlightJson(content) }}
        />
      ) : (
        <div className="record-dialog-empty">{hint ?? t('task.record.detail.empty')}</div>
      )}
    </div>
  )
}

function statusTone(status: number): string {
  if (status >= 400) return 'is-bad'
  if (status >= 300) return 'is-info'
  return 'is-good'
}

/** map 报文头转成可读的 JSON 缩进文本；空 map 展示为空段落 */
function prettyMap(headers: Record<string, string> | null): string | null {
  if (!headers || Object.keys(headers).length === 0) return null
  return JSON.stringify(headers, null, 2)
}

/** 请求/响应体：JSON 则缩进排版，其余文本原样返回；空串当作没有内容 */
function prettyBody(body: string): string | null {
  if (!body) return null
  try {
    return JSON.stringify(JSON.parse(body), null, 2)
  } catch {
    return body
  }
}

const HTML_ESCAPES: Record<string, string> = {
  '&': '&amp;',
  '<': '&lt;',
  '>': '&gt;',
}

function escapeHtml(text: string): string {
  return text.replace(/[&<>]/g, ch => HTML_ESCAPES[ch])
}

// 高亮 token：字符串键名（后跟冒号）、字符串值、数字、布尔/null
// 在转义后的文本上匹配，分组决定上色，正则与括号原样保留
const JSON_TOKEN_RE =
  /("(?:\\.|[^"\\])*")(\s*:)?|\b(true|false|null)\b|(-?\b\d+(?:\.\d+)?(?:[eE][+-]?\d+)?\b)/g

/** 轻量 JSON 语法高亮（vs2015 配色观感），不引第三方高亮库 */
function highlightJson(text: string): string {
  const escaped = escapeHtml(text)
  return escaped.replace(JSON_TOKEN_RE, (match, str: string, colon: string) => {
    if (str) {
      if (colon) return `<span class="code-key">${str}</span>${colon}`
      return `<span class="code-str">${str}</span>`
    }
    if (match === 'true' || match === 'false' || match === 'null') {
      return `<span class="code-const">${match}</span>`
    }
    return `<span class="code-num">${match}</span>`
  })
}
