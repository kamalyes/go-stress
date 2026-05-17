import { copyText } from '@/lib/clipboard'

/** 第四步：预览生成的 YAML，可复制或直接带去新建任务 */
export function PreviewStep({
  yamlText,
  onBack,
  onCreate,
}: {
  yamlText: string
  onBack: () => void
  onCreate: () => void
}) {
  return (
    <div className="flex flex-col gap-4 px-5 py-4">
      <div className="flex flex-wrap items-center justify-between gap-2">
        <span className="text-sm font-semibold">生成的配置</span>
        <div className="flex gap-2">
          <button type="button" className="btn btn-sm" onClick={() => void copyText(yamlText, '已复制 YAML')}>
            复制 YAML
          </button>
          <button type="button" className="btn btn-sm" onClick={onBack}>
            返回调整
          </button>
          <button type="button" className="btn btn-sm btn-primary" onClick={onCreate}>
            去创建任务
          </button>
        </div>
      </div>
      <pre
        className="mono max-h-[520px] overflow-auto rounded-lg border border-border bg-muted px-4 py-3 text-xs"
        style={{ whiteSpace: 'pre' }}
      >
        {yamlText}
      </pre>
    </div>
  )
}
