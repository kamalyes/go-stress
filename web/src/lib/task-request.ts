// 切换方法时保留编辑草稿，提交时只发送当前方法可见的请求体。
export function showRequestBody(protocol: string, method: string) {
  return protocol !== 'redis' && (protocol !== 'http' || !['GET', 'DELETE'].includes(method.toUpperCase()))
}

export function requestBudget(concurrency: number, requests: number) {
  const total = requests * concurrency
  if (![requests, concurrency, total].every(n => Number.isSafeInteger(n) && n > 0)) return null
  return { requests, concurrency, total }
}

export function plannedRequestCount(configText: string) {
  try {
    const config = JSON.parse(configText)
    if (config.duration || config.advanced?.stages?.length) return null
    return requestBudget(Number(config.concurrency), Number(config.requests))
  } catch {
    return null
  }
}
