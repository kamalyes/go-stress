import { translate } from '@/lib/i18n'
import type { ChatMessage } from './types'

/** 工具耗时：毫秒转成易读的秒数 */
function formatMs(value?: number): string {
  if (!value || value <= 0) return ''
  return value >= 1000 ? `${(value / 1000).toFixed(1)}s` : `${Math.round(value)}ms`
}

/**
 * 导出整段会话为 Markdown：把压测分析结论、工具调用摘要一起带走
 *
 * 参照 LibreChat / LobeChat 的导出格式：正文原样保留，思考过程折叠，
 * 工具输出截断成短摘录，避免把几万行压测日志塞进导出文件
 */
export function buildSessionMarkdown(messages: ChatMessage[], title: string): string {
  const lines: string[] = [`# ${title || translate('assistant.export.defaultTitle')}`, '']
  for (const message of messages) {
    if (message.steering) {
      lines.push(`> **${translate('assistant.export.steering')}**: ${message.text}`, '')
      continue
    }
    if (message.role === 'user') {
      lines.push(`## ${translate('assistant.export.user')}`, '')
      if (message.text.trim()) lines.push(message.text.trim(), '')
      if (message.images?.length) lines.push(`> ${translate('assistant.export.images', { count: message.images.length })}`, '')
      continue
    }
    lines.push(`## ${translate('assistant.export.assistant')}`, '')
    if (message.reasoning?.trim()) {
      lines.push(`<details><summary>${translate('assistant.export.reasoning')}</summary>`, '', message.reasoning.trim(), '', '</details>', '')
    }
    if (message.text.trim()) lines.push(message.text.trim(), '')
    const tools = message.tools ?? []
    if (tools.length > 0) {
      lines.push(`### ${translate('assistant.export.tools')}`, '')
      for (const tool of tools) {
        const state = tool.status === 'error' ? translate('assistant.export.toolFailed') : tool.status === 'running' ? translate('assistant.export.toolInterrupted') : translate('assistant.export.toolOk')
        const elapsed = formatMs(tool.elapsed)
        lines.push(`- \`${tool.name}\` · ${state}${elapsed ? ` · ${elapsed}` : ''}`)
        const args = tool.args?.trim()
        if (args) lines.push(`  - ${translate('assistant.export.args')}: \`${args.replace(/\s+/g, ' ').slice(0, 160)}\``)
        const content = tool.content?.trim()
        if (content) {
          const clipped = content.length > 500
          const excerpt = content.slice(0, 500).replace(/\n/g, '\n    ')
          lines.push(`  - ${translate('assistant.export.result')}: ${excerpt}${clipped || tool.truncated ? '…' : ''}`)
        }
      }
      lines.push('')
    }
    if (message.state === 'error' && message.error) {
      lines.push(`> ⚠️ ${translate('assistant.export.failed')}: ${message.error}`, '')
    }
  }
  return `${lines.join('\n').trim()}\n`
}

/** 触发浏览器下载 .md 文件 */
export function downloadSessionMarkdown(title: string, content: string) {
  const blob = new Blob([content], { type: 'text/markdown;charset=utf-8' })
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  const stamp = new Date().toISOString().slice(0, 10)
  const safe = (title || 'assistant-session').replace(/[\\/:*?"<>|]+/g, '-').trim().slice(0, 60)
  link.href = url
  link.download = `${safe || 'assistant-session'}-${stamp}.md`
  link.click()
  URL.revokeObjectURL(url)
}
