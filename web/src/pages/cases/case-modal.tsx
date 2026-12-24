/**
 * 用例库通用弹窗：与 confirm 共用 .modal 样式，避免每个导入入口各写一套遮罩
 */
import type { ReactNode } from 'react'
import { IconX } from '@tabler/icons-react'
import { useI18n } from '@/lib/i18n'

export function CaseModal({
  open,
  title,
  subtitle,
  children,
  onClose,
  footer,
  wide,
}: {
  open: boolean
  title: string
  subtitle?: ReactNode
  children: ReactNode
  onClose: () => void
  footer?: ReactNode
  /** 宽弹窗：计划编辑这类多列表单用，默认 520px 放不下 */
  wide?: boolean
}) {
  const { t } = useI18n()
  if (!open) return null
  return (
    <div
      className="modal-mask"
      onClick={event => {
        if (event.target === event.currentTarget) onClose()
      }}
    >
      <div className={wide ? 'modal is-wide' : 'modal'} role="dialog" aria-modal="true">
        <div className="modal-head">
          <div className="min-w-0">
            <h3>{title}</h3>
            {subtitle ? <p className="modal-subtitle">{subtitle}</p> : null}
          </div>
          <button type="button" className="btn-remove shrink-0" title={t('cases.common.close')} aria-label={t('cases.common.close')} onClick={onClose}>
            <IconX size={16} stroke={1.8} />
          </button>
        </div>
        <div className="modal-body">{children}</div>
        {footer ? <div className="modal-foot">{footer}</div> : null}
      </div>
    </div>
  )
}
