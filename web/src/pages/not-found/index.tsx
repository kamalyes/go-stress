import { Link } from 'react-router'
import { EmptyState } from '@/components/ui'
import { useI18n } from '@/lib/i18n'

export function NotFoundPage() {
  const { t } = useI18n()
  return (
    <EmptyState
      icon="?"
      title={t('notFound.title')}
      hint={t('notFound.hint')}
      action={
        <Link className="btn btn-sm" to="/runs">
          {t('notFound.back')}
        </Link>
      }
    />
  )
}
