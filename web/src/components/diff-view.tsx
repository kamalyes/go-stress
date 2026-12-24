/**
 * 统一 diff 文本渲染（通用组件）
 *
 * 版本历史、整库快照、定义同步预览里的差异展示都走这一份：
 * 按行首字符着色（+ 新增 / - 删除 / @@ 与文件头灰），支持卡片与裸两种外观
 */
import clsx from 'clsx'
import { useI18n } from '@/lib/i18n'

/** 差异行着色：只在前缀上做判断，避免把正文里的 +/- 误判 */
function diffLineClass(line: string): string {
  if (line.startsWith('+++') || line.startsWith('---') || line.startsWith('@@')) {
    return 'text-subtle'
  }
  if (line.startsWith('+')) return 'text-success'
  if (line.startsWith('-')) return 'text-danger'
  return ''
}

export function DiffView({
  diff,
  bare = false,
  maxHeight = '380px',
  emptyText,
  className,
}: {
  diff: string
  /** bare=true 时不带边框与背景，嵌在已有卡片里的紧凑场景使用 */
  bare?: boolean
  maxHeight?: string
  /** 内容为空时的占位文案 */
  emptyText?: string
  className?: string
}) {
  const { t } = useI18n()
  if (!diff.trim()) {
    return <p className="text-xs text-subtle">{emptyText ?? t('components.diffView.empty')}</p>
  }
  const lines = diff.split('\n')
  return (
    <pre
      className={clsx(
        'overflow-auto font-mono text-xs leading-5',
        !bare && 'rounded-[8px] border border-border bg-background p-3',
        className,
      )}
      style={{ maxHeight }}
    >
      {lines.map((line, index) => (
        <div key={index} className={clsx('whitespace-pre-wrap break-all', diffLineClass(line))}>
          {line || ' '}
        </div>
      ))}
    </pre>
  )
}
