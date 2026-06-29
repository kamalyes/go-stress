/**
 * 文件下载工具：把导出内容包装成浏览器下载
 *
 * [EN] Browser download helper for exported documents.
 */
export function downloadTextFile(filename: string, content: string, mime = 'application/octet-stream') {
  const blob = new Blob([content], { type: mime })
  const url = URL.createObjectURL(blob)
  const link = document.createElement('a')
  link.href = url
  link.download = filename
  document.body.appendChild(link)
  link.click()
  link.remove()
  URL.revokeObjectURL(url)
}
