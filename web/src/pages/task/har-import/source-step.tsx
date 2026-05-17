import { Field } from '@/components/ui'

/** 第一步：选文件或粘贴 HAR，解析后进入排序 */
export function SourceStep({
  harText,
  fileName,
  pending,
  onTextChange,
  onFile,
  onAnalyze,
}: {
  harText: string
  fileName: string
  pending: boolean
  onTextChange: (value: string) => void
  onFile: (file: File | undefined) => void
  onAnalyze: () => void
}) {
  return (
    <div className="flex flex-col gap-4 px-5 py-4">
      <div className="rounded-lg border border-dashed border-border px-4 py-6 text-center">
        <p className="text-sm font-semibold">选择浏览器导出的 .har 文件</p>
        <p className="hint mt-1">DevTools → Network → 右键请求列表 → Save all as HAR with content</p>
        <label className="btn btn-sm btn-primary mt-3 inline-flex cursor-pointer">
          选择 HAR 文件
          <input
            type="file"
            accept=".har,application/json"
            className="hidden"
            onChange={event => {
              onFile(event.target.files?.[0])
              event.target.value = ''
            }}
          />
        </label>
        {fileName ? <p className="mt-2 text-xs text-subtle">已选择：{fileName}</p> : null}
      </div>

      <Field label="或者直接粘贴 HAR 内容" hint="只导入 fetch / xhr 请求，图片、脚本等静态资源会被忽略">
        <textarea
          className="textarea mono"
          rows={12}
          spellCheck={false}
          placeholder='{"log":{"entries":[...]}}'
          value={harText}
          onChange={event => onTextChange(event.target.value)}
        />
      </Field>

      <div className="flex justify-end">
        <button type="button" className="btn btn-primary" disabled={!harText.trim() || pending} onClick={onAnalyze}>
          {pending ? '解析中…' : '解析 HAR'}
        </button>
      </div>
    </div>
  )
}
