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
  const lines: string[] = [`# ${title || 'AI 助手会话'}`, '']
  for (const message of messages) {
    if (message.steering) {
      lines.push(`> **中途插话**：${message.text}`, '')
      continue
    }
    if (message.role === 'user') {
      lines.push('## 用户', '')
      if (message.text.trim()) lines.push(message.text.trim(), '')
      if (message.images?.length) lines.push(`> 附带 ${message.images.length} 张图片`, '')
      continue
    }
    lines.push('## 助手', '')
    if (message.reasoning?.trim()) {
      lines.push('<details><summary>思考过程</summary>', '', message.reasoning.trim(), '', '</details>', '')
    }
    if (message.text.trim()) lines.push(message.text.trim(), '')
    const tools = message.tools ?? []
    if (tools.length > 0) {
      lines.push('### 工具调用', '')
      for (const tool of tools) {
        const state = tool.status === 'error' ? '失败' : tool.status === 'running' ? '中断' : '成功'
        const elapsed = formatMs(tool.elapsed)
        lines.push(`- \`${tool.name}\` · ${state}${elapsed ? ` · ${elapsed}` : ''}`)
        const args = tool.args?.trim()
        if (args) lines.push(`  - 参数：\`${args.replace(/\s+/g, ' ').slice(0, 160)}\``)
        const content = tool.content?.trim()
        if (content) {
          const clipped = content.length > 500
          const excerpt = content.slice(0, 500).replace(/\n/g, '\n    ')
          lines.push(`  - 结果：${excerpt}${clipped || tool.truncated ? '…' : ''}`)
        }
      }
      lines.push('')
    }
    if (message.state === 'error' && message.error) {
      lines.push(`> ⚠️ 本轮失败：${message.error}`, '')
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
