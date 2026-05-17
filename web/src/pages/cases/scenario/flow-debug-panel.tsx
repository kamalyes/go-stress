/**
 * 单步试跑面板：对选中的 HTTP 节点发一次真实请求
 *
 * 展示请求方法/URL、状态码与耗时、断言逐条结果、提取器结果、回填变量与响应摘要；
 * 支持把回填变量写回流程变量，供下一个节点通过 {{.name}} 引用。
 *
 * [EN] Single-node debug panel reusing FlowDebugNode, with assertions/extractors/response summary.
 */
import { useState } from 'react'
import { useMutation } from '@tanstack/react-query'
import { toast } from 'sonner'
import { IconPlayerPlay, IconRefresh } from '@tabler/icons-react'
import { flowApi, errorText } from '@/lib/api'
import type { V1Flow, V1FlowDebugNodeResponse, V1FlowNode } from '@/lib/api/business'
import { RecordEditor } from './flow-fields'
import { variablesToRecord } from './flow-utils'

export function FlowDebugPanel({
  caseId,
  flow,
  node,
  onMergeVariables,
}: {
  caseId: string
  flow: V1Flow
  node: V1FlowNode
  onMergeVariables: (record: Record<string, string>) => void
}) {
  const [variables, setVariables] = useState<Record<string, string>>(() =>
    variablesToRecord(flow.variables),
  )
  const [response, setResponse] = useState<V1FlowDebugNodeResponse | null>(null)

  const debug = useMutation({
    mutationFn: () =>
      flowApi.debugNode({
        case_id: caseId,
        flow,
        node,
        variables,
        timeout_seconds: 15,
      }),
    onSuccess: data => {
      setResponse(data)
      if (data.result?.error) {
        toast.warning('请求已发出，但返回错误', { description: data.result.error })
      } else {
        toast.success('试跑完成', {
          description: `状态码 ${data.result?.status ?? '—'} · 耗时 ${data.result?.elapsed_ms ?? 0} ms`,
        })
      }
    },
    onError: error => toast.error('试跑失败', { description: errorText(error) }),
  })

  const result = response?.result
  const failureCount = result?.assertions?.filter(item => !item.ok).length ?? 0

  return (
    <div className="flex flex-col gap-2.5">
      <div className="flex items-center justify-between gap-2">
        <span className="text-[11px] text-subtle">调试入参（覆盖同名流程变量，仅本次试跑生效）</span>
      </div>
      <RecordEditor
        value={variables}
        onChange={setVariables}
        keyPlaceholder="变量名"
        valuePlaceholder="值"
        emptyHint="没有入参变量；请求里可直接写 {{.name}} 引用流程变量"
      />

      <div className="flex flex-wrap items-center gap-1.5">
        <button
          type="button"
          className="btn btn-sm btn-primary"
          disabled={debug.isPending}
          onClick={() => debug.mutate()}
        >
          <IconPlayerPlay size={13} stroke={1.9} />
          {debug.isPending ? '试跑中…' : '试跑此步骤'}
        </button>
        {response ? (
          <button
            type="button"
            className="btn btn-xs"
            title="重新发送一次"
            disabled={debug.isPending}
            onClick={() => debug.mutate()}
          >
            <IconRefresh size={12} stroke={1.8} /> 再跑一次
          </button>
        ) : null}
        {response?.variables && Object.keys(response.variables).length > 0 ? (
          <button
            type="button"
            className="btn btn-xs"
            title="把本次提取到的变量写回流程变量，后续节点可直接引用"
            onClick={() => {
              const merged = response.variables ?? {}
              setVariables(current => ({ ...current, ...merged }))
              onMergeVariables(merged)
              toast.success('已写回流程变量', {
                description: Object.keys(merged).join('、'),
              })
            }}
          >
            回填到流程变量
          </button>
        ) : null}
      </div>

      {result ? (
        <div className="flex flex-col gap-2 rounded-[8px] border border-border bg-background p-2.5">
          <div className="flex flex-wrap items-center gap-2">
            <span
              className={
                result.error
                  ? 'badge badge-bad'
                  : failureCount > 0
                    ? 'badge badge-warn'
                    : 'badge badge-good'
              }
            >
              <span className="dot" />
              {result.error ? '请求失败' : failureCount > 0 ? `${failureCount} 条断言失败` : '通过'}
            </span>
            {result.status ? <span className="badge badge-muted">HTTP {result.status}</span> : null}
            {typeof result.elapsed_ms === 'number' ? (
              <span className="badge badge-muted">{result.elapsed_ms} ms</span>
            ) : null}
            {result.body_bytes ? (
              <span className="text-[11px] text-subtle">{result.body_bytes} bytes</span>
            ) : null}
          </div>

          {result.error ? (
            <pre className="whitespace-pre-wrap break-all rounded-[6px] bg-danger-soft px-2 py-1.5 font-mono text-[11px] text-danger">
              {result.error}
            </pre>
          ) : null}
          {result.processor_error ? (
            <p className="text-[11px] text-danger">处理器错误：{result.processor_error}</p>
          ) : null}
          {result.script_error ? (
            <p className="text-[11px] text-danger">脚本错误：{result.script_error}</p>
          ) : null}

          <div className="text-[11px] text-muted-fg">
            <span className="font-mono">{result.method || 'GET'}</span>{' '}
            <span className="break-all font-mono">{result.url || '—'}</span>
          </div>

          {result.assertions && result.assertions.length > 0 ? (
            <div className="flex flex-col gap-1">
              <span className="text-[11px] font-medium text-muted-fg">断言结果</span>
              {result.assertions.map((item, index) => (
                <div
                  key={index}
                  className="flex items-start gap-1.5 rounded-[6px] border border-border px-2 py-1 text-[11px]"
                >
                  <span className={item.ok ? 'text-success' : 'text-danger'}>{item.ok ? '✓' : '✗'}</span>
                  <div className="min-w-0 flex-1">
                    <div className="font-mono">
                      {item.type}
                      {item.jsonpath ? ` ${item.jsonpath}` : ''}
                      {item.operator ? ` ${item.operator}` : ''}
                      {item.expect !== undefined ? ` ${item.expect}` : ''}
                    </div>
                    {item.description ? <div className="text-subtle">{item.description}</div> : null}
                    {!item.ok ? (
                      <div className="text-danger">
                        {item.error || item.message || `实际值：${item.actual ?? '—'}`}
                      </div>
                    ) : item.actual ? (
                      <div className="text-subtle">实际值：{item.actual}</div>
                    ) : null}
                  </div>
                </div>
              ))}
            </div>
          ) : null}

          {result.extractors && result.extractors.length > 0 ? (
            <div className="flex flex-col gap-1">
              <span className="text-[11px] font-medium text-muted-fg">提取结果</span>
              {result.extractors.map((item, index) => (
                <div key={index} className="flex flex-wrap items-center gap-1.5 text-[11px]">
                  <span className="font-mono text-muted-fg">{item.name}</span>
                  <span className="text-subtle">=</span>
                  {item.error ? (
                    <span className="text-danger">{item.error}</span>
                  ) : (
                    <code className="break-all rounded bg-muted px-1.5 py-0.5 font-mono text-[11px]">
                      {item.value || '（空）'}
                    </code>
                  )}
                  {item.type ? <span className="text-subtle">{item.type}</span> : null}
                </div>
              ))}
            </div>
          ) : null}

          {result.body ? (
            <details className="text-[11px]">
              <summary className="cursor-pointer text-muted-fg">
                响应体{result.body_truncated ? '（已截断）' : ''}
              </summary>
              <pre className="mt-1 max-h-52 overflow-auto whitespace-pre-wrap break-all rounded-[6px] bg-muted px-2 py-1.5 font-mono text-[11px]">
                {result.body}
              </pre>
            </details>
          ) : null}

          {result.headers && Object.keys(result.headers).length > 0 ? (
            <details className="text-[11px]">
              <summary className="cursor-pointer text-muted-fg">响应头</summary>
              <pre className="mt-1 max-h-40 overflow-auto whitespace-pre-wrap break-all rounded-[6px] bg-muted px-2 py-1.5 font-mono text-[11px]">
                {Object.entries(result.headers)
                  .map(([key, value]) => `${key}: ${value}`)
                  .join('\n')}
              </pre>
            </details>
          ) : null}

          {response?.variables && Object.keys(response.variables).length > 0 ? (
            <div className="flex flex-col gap-1">
              <span className="text-[11px] font-medium text-muted-fg">执行后变量</span>
              <div className="flex flex-wrap gap-1.5">
                {Object.entries(response.variables).map(([key, value]) => (
                  <code
                    key={key}
                    className="rounded bg-muted px-1.5 py-0.5 font-mono text-[11px]"
                    title={value}
                  >
                    {key}={value}
                  </code>
                ))}
              </div>
            </div>
          ) : null}
        </div>
      ) : null}
    </div>
  )
}
