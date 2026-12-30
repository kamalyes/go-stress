import { useQuery } from '@tanstack/react-query'
import { api, type Plan } from '@/lib/api'
import { hasExecutionNode } from '@/lib/scheduling'

export function usePlanNodes(enabled: boolean) {
  const query = useQuery({
    queryKey: ['slaves'],
    queryFn: api.listSlaves,
    enabled,
    refetchInterval: 5000,
  })
  const nodes = query.data?.slaves ?? []
  return {
    nodes,
    ready: query.isSuccess,
    canRun: (plan: Plan) => query.isSuccess && hasExecutionNode(nodes, plan.slave_ids, plan.slave_region),
    unavailableKey: query.isPending ? 'quickStart.summary.checkingNodes'
      : query.isError ? 'quickStart.summary.nodeError' : 'task.detail.selectSlaves.empty',
  }
}
