import { useEffect, useState } from 'react'
import { IconKey, IconLock } from '@tabler/icons-react'
import { toast } from 'sonner'
import { ApiError } from '@/lib/api'
import { authService } from '@/lib/api/business'
import { useI18n } from '@/lib/i18n'

/**
 * 令牌登录门：服务端启用令牌鉴权时，未登录先展示输入框
 *
 * 与 DBX 一致只校验一个访问令牌：提交后服务端写入 HttpOnly Cookie，后续请求自动携带。
 * 未启用鉴权时组件不渲染任何内容。
 */
export function TokenGate() {
  const { t } = useI18n()
  const [checking, setChecking] = useState(true)
  const [authRequired, setAuthRequired] = useState(false)
  const [token, setToken] = useState('')
  const [submitting, setSubmitting] = useState(false)
  const [error, setError] = useState('')

  useEffect(() => {
    let alive = true
    authService
      .authVerify()
      .then(() => {
        if (alive) setAuthRequired(false)
      })
      .catch(error => {
        if (!alive) return
        if (error instanceof ApiError && error.status === 401) {
          setAuthRequired(true)
        }
      })
      .finally(() => {
        if (alive) setChecking(false)
      })
    return () => {
      alive = false
    }
  }, [])

  const submit = async (event: React.FormEvent) => {
    event.preventDefault()
    const value = token.trim()
    if (!value) {
      setError(t('components.tokenGate.emptyToken'))
      return
    }
    setSubmitting(true)
    setError('')
    try {
      await authService.authLogin({ body: { token: value } })
      toast.success(t('components.tokenGate.verified'))
      window.location.reload()
    } catch (error) {
      if (error instanceof ApiError && error.status !== 0) {
        setError(error.status === 401 ? t('components.tokenGate.invalidToken') : error.message)
      } else {
        setError(t('components.tokenGate.networkError'))
      }
    } finally {
      setSubmitting(false)
    }
  }

  if (checking || !authRequired) return null

  return (
    <div className="fixed inset-0 z-[999] flex items-center justify-center bg-background/95 backdrop-blur">
      <form
        onSubmit={submit}
        className="w-[min(420px,92vw)] rounded-2xl border border-border bg-card p-6 shadow-xl"
      >
        <div className="flex items-center gap-3">
          <div className="flex h-10 w-10 items-center justify-center rounded-xl bg-primary/10 text-primary">
            <IconLock size={20} />
          </div>
          <div>
            <h2 className="text-base font-semibold">{t('components.tokenGate.title')}</h2>
            <p className="text-xs text-muted-foreground">{t('components.tokenGate.subtitle')}</p>
          </div>
        </div>
        <label className="mt-5 block text-xs font-medium text-muted-foreground">{t('components.tokenGate.tokenLabel')}</label>
        <div className="mt-1.5 flex items-center gap-2 rounded-xl border border-border bg-background px-3">
          <IconKey size={16} className="shrink-0 text-muted-foreground" />
          <input
            type="password"
            autoFocus
            value={token}
            onChange={event => setToken(event.target.value)}
            placeholder={t('components.tokenGate.placeholder')}
            className="h-10 w-full bg-transparent text-sm outline-none"
          />
        </div>
        {error ? <p className="mt-2 text-xs text-destructive">{error}</p> : null}
        <button
          type="submit"
          disabled={submitting}
          className="mt-5 h-10 w-full rounded-xl bg-primary text-sm font-medium text-primary-foreground transition hover:opacity-90 disabled:opacity-60"
        >
          {submitting ? t('components.tokenGate.verifying') : t('components.tokenGate.submit')}
        </button>
      </form>
    </div>
  )
}
