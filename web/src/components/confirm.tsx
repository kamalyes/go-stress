import { createContext, useCallback, useContext, useEffect, useRef, useState, type ReactNode } from 'react'
import { useI18n } from '@/lib/i18n'

/** 异步确认弹窗：替代原生 confirm，返回 Promise<boolean> */

export interface ConfirmOptions {
  title?: string
  message: ReactNode
  confirmText?: string
  cancelText?: string
  danger?: boolean
}

type ConfirmFn = (options: ConfirmOptions) => Promise<boolean>

const ConfirmContext = createContext<ConfirmFn>(() => Promise.resolve(false))

export function ConfirmProvider({ children }: { children: ReactNode }) {
  const { t } = useI18n()
  const [options, setOptions] = useState<ConfirmOptions | null>(null)
  const resolver = useRef<((result: boolean) => void) | null>(null)

  const confirm = useCallback<ConfirmFn>(next => {
    setOptions(next)
    return new Promise<boolean>(resolve => {
      resolver.current = resolve
    })
  }, [])

  const settle = useCallback((result: boolean) => {
    resolver.current?.(result)
    resolver.current = null
    setOptions(null)
  }, [])

  useEffect(() => {
    if (!options) return
    const onKeyDown = (event: KeyboardEvent) => {
      if (event.key === 'Escape') settle(false)
    }
    document.addEventListener('keydown', onKeyDown)
    return () => document.removeEventListener('keydown', onKeyDown)
  }, [options, settle])

  return (
    <ConfirmContext.Provider value={confirm}>
      {children}
      {options ? (
        <div
          className="modal-mask"
          onClick={event => {
            if (event.target === event.currentTarget) settle(false)
          }}
        >
          <div className="modal" role="dialog" aria-modal="true">
            <div className="modal-head">
              <h3>{options.title ?? t('components.confirm.title')}</h3>
              <button type="button" className="btn-remove" onClick={() => settle(false)}>
                ×
              </button>
            </div>
            <div className="modal-body">{options.message}</div>
            <div className="modal-foot">
              <button type="button" className="btn btn-sm" onClick={() => settle(false)}>
                {options.cancelText ?? t('components.common.cancel')}
              </button>
              <button
                type="button"
                className={options.danger ? 'btn btn-sm btn-danger' : 'btn btn-sm btn-primary'}
                onClick={() => settle(true)}
              >
                {options.confirmText ?? t('components.common.confirm')}
              </button>
            </div>
          </div>
        </div>
      ) : null}
    </ConfirmContext.Provider>
  )
}

export function useConfirm(): ConfirmFn {
  return useContext(ConfirmContext)
}
