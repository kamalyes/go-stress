/** 当前会话：刷新后优先恢复它，避免被新建的空会话顶掉 */
const ACTIVE_SESSION_KEY = 'go-stress.assistant.active-session'

export function loadActiveSession(): string {
  try {
    return window.localStorage.getItem(ACTIVE_SESSION_KEY) ?? ''
  } catch {
    return ''
  }
}

export function saveActiveSession(id: string): void {
  try {
    if (id) window.localStorage.setItem(ACTIVE_SESSION_KEY, id)
    else window.localStorage.removeItem(ACTIVE_SESSION_KEY)
  } catch {
    // 隐私模式下写不了 localStorage，忽略即可
  }
}
