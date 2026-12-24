import { toast } from 'sonner'
import { translate } from './i18n'

/**
 * 复制文本并给出统一提示
 *
 * 会话、HAR 预览、录制代理地址都要「一键复制」，提示语与失败兜底保持一致
 */
export async function copyText(text: string, successMessage = translate('lib.clipboard.copied')): Promise<void> {
  try {
    await navigator.clipboard.writeText(text)
    toast.success(successMessage)
  } catch {
    toast.error(translate('lib.clipboard.copyFailed'))
  }
}
