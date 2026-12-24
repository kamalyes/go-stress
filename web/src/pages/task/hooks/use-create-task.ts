import { useMutation } from '@tanstack/react-query'
import { useNavigate } from 'react-router'
import { toast } from 'sonner'
import { api, errorText } from '@/lib/api'
import { useI18n } from '@/lib/i18n'

export function useCreateTask() {
  const navigate = useNavigate()
  const { t } = useI18n()
  return useMutation({
    mutationFn: (configFile: string) => api.createTask(configFile),
    onSuccess: data => {
      toast.success(t('task.jmx.toast.created', { id: data.task_id ?? '' }), {
        description: t('task.toast.createdDesc'),
      })
      navigate(`/tasks/${data.task_id}`)
    },
    onError: error => toast.error(t('task.jmx.toast.createFailed', { error: errorText(error) })),
  })
}
