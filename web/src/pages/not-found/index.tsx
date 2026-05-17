import { Link } from 'react-router'
import { EmptyState } from '@/components/ui'

export function NotFoundPage() {
  return (
    <EmptyState
      icon="?"
      title="页面不存在"
      hint="该地址没有对应的控制台页面，可能已被移除或链接有误"
      action={
        <Link className="btn btn-sm" to="/">
          返回任务列表
        </Link>
      }
    />
  )
}
