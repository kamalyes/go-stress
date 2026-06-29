import { createContext, useContext, useMemo, useState, type ReactNode } from 'react'

/** 实时开关：控制台顶栏切换，页面据此订阅 SSE 推送；断流时该间隔用于回退轮询 */

interface RefreshContextValue {
  enabled: boolean
  interval: number | false
  setEnabled: (enabled: boolean) => void
}

const REFRESH_INTERVAL = 5000

const RefreshContext = createContext<RefreshContextValue>({
  enabled: true,
  interval: REFRESH_INTERVAL,
  setEnabled: () => undefined,
})

export function RefreshProvider({ children }: { children: ReactNode }) {
  const [enabled, setEnabled] = useState(true)

  const value = useMemo<RefreshContextValue>(
    () => ({
      enabled,
      interval: enabled ? REFRESH_INTERVAL : false,
      setEnabled,
    }),
    [enabled],
  )

  return <RefreshContext.Provider value={value}>{children}</RefreshContext.Provider>
}

export function useRefresh(): RefreshContextValue {
  return useContext(RefreshContext)
}
