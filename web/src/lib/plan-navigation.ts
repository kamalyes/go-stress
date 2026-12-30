export function planTaskPath(taskId: string, planId: string, tab: 'overview' | 'runs') {
  const query = new URLSearchParams({ planId, tab })
  return `/tasks/${encodeURIComponent(taskId)}?${query}`
}

export function planReturnPath(query: URLSearchParams) {
  const id = query.get('planId')
  if (!id || !/^[a-zA-Z0-9_-]+$/.test(id)) return null
  return `/plans/${id}${query.get('tab') === 'runs' ? '?tab=runs' : ''}`
}
