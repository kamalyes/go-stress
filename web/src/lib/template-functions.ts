/**
 * 模板函数手册（后端下发）
 *
 * 目录真源在 Go 侧 config/functions.go，和 VariableResolver.funcMap 一起维护；
 * 这里只保留类型、一个模块级缓存和订阅，不再硬编码第二份函数表
 * 模板语法是 {{函数 参数}}；引用变量（提取器/处理器输出/静态变量）写成
 * {{.变量名}}——两套写法共用同一对花括号，故补全列表里把变量排在函数前面
 */

import { useEffect, useSyncExternalStore } from 'react'
import { api, errorText, type FunctionDoc } from '@/lib/api'

export type TemplateFunction = FunctionDoc

/** 配置里自定义的函数（与后端 config.CustomFunctionConfig 对齐） */
export interface CustomFunctionDoc {
  name: string
  params?: string[]
  template?: string
  description?: string
}

/** 自定义函数的默认调用片段：有参数时用参数名占位 */
export function customFunctionSnippet(item: CustomFunctionDoc): string {
  const params = item.params ?? []
  return params.length > 0 ? `${item.name} ${params.join(' ')}` : item.name
}

export interface FunctionCatalogState {
  status: 'loading' | 'ready' | 'error'
  /** 全部内置函数：scope=template 的给模板与补全用，scope=script 的只在脚本里 */
  functions: TemplateFunction[]
  /** 模板函数的分组顺序（后端按展示顺序给） */
  groups: string[]
  /** 失败原因，status=error 时非空 */
  error: string
}

const initialState: FunctionCatalogState = {
  status: 'loading',
  functions: [],
  groups: [],
  error: '',
}

let snapshot: FunctionCatalogState = initialState
const listeners = new Set<() => void>()
let inflight: Promise<void> | null = null

function publish(next: FunctionCatalogState) {
  snapshot = next
  for (const listener of listeners) listener()
}

/** 同步读取当前手册：补全在输入时同步取数，不能等 React 渲染 */
export function getFunctionCatalog(): FunctionCatalogState {
  return snapshot
}

function subscribe(listener: () => void): () => void {
  listeners.add(listener)
  return () => {
    listeners.delete(listener)
  }
}

/**
 * 拉取函数手册：成功后全站复用
 *
 * force=true 用于失败后重试；并发调用共用同一个请求，避免每个输入框各拉一次
 */
export function loadFunctionCatalog(force = false): Promise<void> {
  if (!force) {
    if (snapshot.status === 'ready') return Promise.resolve()
    if (inflight) return inflight
  }

  publish({ ...snapshot, status: 'loading', error: '' })
  inflight = api
    .functions()
    .then(res => {
      publish({
        status: 'ready',
        functions: res.functions ?? [],
        groups: res.groups ?? [],
        error: '',
      })
    })
    .catch(error => {
      publish({ status: 'error', functions: [], groups: [], error: errorText(error) })
    })
    .finally(() => {
      inflight = null
    })
  return inflight
}

/** 订阅函数手册：首次挂载时触发拉取，之后跟随缓存更新 */
export function useFunctionCatalog(): FunctionCatalogState {
  const state = useSyncExternalStore(subscribe, getFunctionCatalog, getFunctionCatalog)
  useEffect(() => {
    void loadFunctionCatalog()
  }, [])
  return state
}

/** 模板与补全可用的函数 */
export function templateFunctions(state: FunctionCatalogState): TemplateFunction[] {
  return state.functions.filter(item => item.scope !== 'script')
}

/** 脚本专用函数（模板里没有） */
export function scriptFunctions(state: FunctionCatalogState): TemplateFunction[] {
  return state.functions.filter(item => item.scope === 'script')
}

/** 函数签名展示：{{randomInt 1 100}} */
export function functionTemplate(item: TemplateFunction): string {
  return `{{${item.snippet}}}`
}

/** 变量引用展示：{{.token}} */
export function variableTemplate(name: string): string {
  return `{{.${name}}}`
}

/** 按关键字过滤（函数名 / 中文说明 / 参数说明 / 分组） */
export function filterFunctions(keyword: string, items: TemplateFunction[]): TemplateFunction[] {
  const key = keyword.trim().toLowerCase()
  if (!key) return items
  return items.filter(
    item =>
      item.name.toLowerCase().includes(key) ||
      item.summary.toLowerCase().includes(key) ||
      item.args.toLowerCase().includes(key) ||
      item.group.includes(key),
  )
}
