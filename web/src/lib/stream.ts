import { useEffect, useRef, useState } from 'react'

import { consoleStreamURL, type TaskEvent, type WatchConsoleResponse } from './api/client'

/**
 * 一帧控制台快照
 *
 * 结构就是 ControlService.WatchConsole 的响应：字段与各 REST 接口同形，
 * 页面连上时直接用帧里的数据渲染，断流时回退到 react-query 的轮询结果。
 *
 * [EN] One console snapshot frame, structurally identical to ControlService.WatchConsole responses.
 * [EN] Fields match the REST endpoints, so a page renders straight from the frame while connected and
 * [EN] falls back to react-query polling once the stream drops.
 */
export type ConsoleStreamFrame = WatchConsoleResponse

/** 任务进入终态时后端推送一次的事件 */
export type TaskStreamEvent = TaskEvent

export type StreamStatus = 'connecting' | 'open' | 'closed'

interface UseConsoleStreamOptions {
  /** 节点详情：请求中带上它，帧里会额外包含节点信息与资源采样 */
  slaveId?: string
  /** 任务详情：请求中带上它，帧里会额外包含该任务 */
  taskId?: string
  /** 顶栏开关；关闭时断开连接，页面回到手动刷新 */
  enabled?: boolean
  /** 只订阅任务终态事件，用于全站完成/失败通知，不拉整份快照 */
  eventsOnly?: boolean
  /** 收到终态事件时回调；页面可据此弹通知 */
  onEvent?: (event: TaskStreamEvent) => void
}

interface UseConsoleStreamResult {
  frame: ConsoleStreamFrame | null
  status: StreamStatus
}

/**
 * 订阅控制台实时通道
 *
 * 用 EventSource 而非 fetch：断线由浏览器自动重连，重连成功后后端会
 * 立即补一帧最新快照，页面无需自己写重试与退避
 */
export function useConsoleStream({
  slaveId,
  taskId,
  enabled = true,
  eventsOnly = false,
  onEvent,
}: UseConsoleStreamOptions = {}): UseConsoleStreamResult {
  const [frame, setFrame] = useState<ConsoleStreamFrame | null>(null)
  const [status, setStatus] = useState<StreamStatus>(enabled ? 'connecting' : 'closed')
  // 回调每次渲染都可能是新函数，用 ref 持有最新引用，避免反复重建连接
  const handlerRef = useRef(onEvent)
  useEffect(() => {
    handlerRef.current = onEvent
  }, [onEvent])

  useEffect(() => {
    if (!enabled) {
      setFrame(null)
      setStatus('closed')
      return
    }

    // 浏览器前进/后退缓存会保留整个 React 树，不能只依赖组件卸载释放连接。
    let source: EventSource | undefined
    const disconnect = () => {
      source?.close()
      source = undefined
    }
    const connect = () => {
      if (source) return
      setFrame(null)
      source = new EventSource(
        consoleStreamURL({
          slaveId,
          taskId,
          scope: eventsOnly ? 'events' : undefined,
        }),
      )
      setStatus('connecting')

      source.onopen = () => setStatus('open')
      source.onerror = () => {
        setFrame(null)
        // 连接中断：浏览器会自动重连，这里只把状态切回去，让页面回退到轮询
        setStatus('connecting')
      }
      source.onmessage = event => {
        if (!event.data) return

        let next: ConsoleStreamFrame
        try {
          next = JSON.parse(event.data) as ConsoleStreamFrame
        } catch {
          return
        }

        setStatus('open')
        setFrame(next)
        for (const item of next.events ?? []) {
          handlerRef.current?.(item)
        }
      }
    }

    connect()
    window.addEventListener('pagehide', disconnect)
    window.addEventListener('pageshow', connect)
    return () => {
      window.removeEventListener('pagehide', disconnect)
      window.removeEventListener('pageshow', connect)
      disconnect()
    }
  }, [enabled, eventsOnly, slaveId, taskId])

  return { frame, status }
}
