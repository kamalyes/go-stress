import { toast } from 'sonner'

/**
 * 复制文本并给出统一提示
 *
 * 会话、HAR 预览、录制代理地址都要「一键复制」，提示语与失败兜底保持一致
 */
export async function copyText(text: string, successMessage = '已复制'): Promise<void> {
  try {
    await navigator.clipboard.writeText(text)
    toast.success(successMessage)
  } catch {
    toast.error('复制失败，请手动选择复制')
  }
}
