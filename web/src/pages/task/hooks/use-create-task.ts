import { useMutation } from '@tanstack/react-query'
import { useNavigate } from 'react-router'
import { toast } from 'sonner'
import { api, errorText } from '@/lib/api'

export function useCreateTask() {
  const navigate = useNavigate()
  return useMutation({
    mutationFn: (configFile: string) => api.createTask(configFile),
    onSuccess: data => {
      toast.success(`任务已创建：${data.task_id}`, { description: '已进入任务详情，可直接选择节点启动' })
      navigate(`/tasks/${data.task_id}`)
    },
    onError: error => toast.error(`创建任务失败：${errorText(error)}`),
  })
}
