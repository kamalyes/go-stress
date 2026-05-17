import { useMemo, useState } from 'react'
import { toast } from 'sonner'
import { Drawer } from '@/components/drawer'
import { SearchInput } from '@/components/ui'
import {
  filterFunctions,
  functionTemplate,
  loadFunctionCatalog,
  scriptFunctions,
  templateFunctions,
  useFunctionCatalog,
  variableTemplate,
  type TemplateFunction,
} from '@/lib/template-functions'

/**
 * 函数手册：可搜索的模板函数表
 *
 * 补全负责「写着写着就能选」，手册负责「不知道有什么、想先看看」
 * 两处读的都是后端 /api/v1/functions 下发的同一份目录，不会出现文档与实现不一致
 */
export function FunctionPalette({ open, onClose }: { open: boolean; onClose: () => void }) {
  const [keyword, setKeyword] = useState('')
  const catalog = useFunctionCatalog()
  const functions = useMemo(() => templateFunctions(catalog), [catalog])
  const scripts = useMemo(() => scriptFunctions(catalog), [catalog])

  const grouped = useMemo(() => {
    const matched = filterFunctions(keyword, functions)
    return catalog.groups
      .map(group => ({
        group,
        items: matched.filter(item => item.group === group),
      }))
      .filter(section => section.items.length > 0)
  }, [keyword, functions, catalog.groups])

  const copySnippet = async (text: string) => {
    try {
      await navigator.clipboard.writeText(text)
      toast.success(`已复制 ${text}`)
    } catch {
      toast.error('复制失败，请手动选中复制')
    }
  }

  return (
    <Drawer
      open={open}
      width={820}
      title="模板函数手册"
      subtitle={
        <>
          函数写 <code className="mono">{'{{randomInt 1 100}}'}</code>
          ，变量写 <code className="mono">{variableTemplate('token')}</code>
        </>
      }
      onClose={onClose}
      footer={
        <>
          <span className="mr-auto text-xs text-subtle">
            变量来自：静态变量、提取器、前置/后置处理器的结果变量
          </span>
          <button type="button" className="btn btn-sm" onClick={onClose}>
            关闭
          </button>
        </>
      }
    >
      <div className="flex flex-col gap-3">
        <SearchInput value={keyword} onChange={setKeyword} placeholder="搜索函数名或用途，如 随机 / 时间戳 / uuid" />

          {catalog.status === 'error' ? (
            <div className="flex flex-col items-start gap-2">
              <p className="hint">函数手册加载失败：{catalog.error}</p>
              <button
                type="button"
                className="btn btn-sm"
                onClick={() => void loadFunctionCatalog(true)}
              >
                重试
              </button>
            </div>
          ) : functions.length === 0 ? (
            <p className="hint">正在加载函数手册…</p>
          ) : (
            <div className="flex flex-col gap-4">
              {grouped.length === 0 ? (
                <p className="hint">没有匹配的函数，换个关键字试试</p>
              ) : (
                grouped.map(section => (
                  <div key={section.group} className="flex flex-col gap-1.5">
                    <span className="fn-group-label">{section.group}</span>
                    {section.items.map(item => (
                      <FunctionRow key={item.name} item={item} onCopy={copySnippet} />
                    ))}
                  </div>
                ))
              )}
            </div>
          )}

          <VariablesHint />
          <ScriptFunctionsHint items={scripts} />
      </div>
    </Drawer>
  )
}

/** 一行函数：点击复制可直接粘贴的片段 */
function FunctionRow({ item, onCopy }: { item: TemplateFunction; onCopy: (text: string) => void }) {
  return (
    <button type="button" className="fn-row" onClick={() => onCopy(functionTemplate(item))} title="点击复制">
      <code>{functionTemplate(item)}</code>
      <span className="fn-row-summary">{item.summary}</span>
      <span className="fn-row-args">{item.args || '无参'}</span>
    </button>
  )
}

/** 变量引用说明：花括号里带点的写法最容易写错 */
function VariablesHint() {
  const examples: Array<{ name: string; from: string }> = [
    { name: 'token', from: '提取器（JSON 路径 / 正则 / 响应头）' },
    { name: 'user_id', from: '前置处理器的 output_variables' },
    { name: 'cache_reply', from: '任意处理器的 output' },
    { name: 'response_body', from: '后置处理器内置：本次响应体' },
  ]
  return (
    <div className="fn-var-hint">
      <span className="fn-group-label">变量怎么引用</span>
      <div className="flex flex-col gap-1.5">
        {examples.map(item => (
          <div key={item.name} className="fn-var-row">
            <code>{variableTemplate(item.name)}</code>
            <span className="hint">{item.from}</span>
          </div>
        ))}
      </div>
    </div>
  )
}

/** 脚本钩子的函数说明：模板函数同名可用，另有几个专用函数 */
function ScriptFunctionsHint({ items }: { items: TemplateFunction[] }) {
  if (items.length === 0) return null
  return (
    <div className="fn-var-hint">
      <span className="fn-group-label">脚本钩子里也能用</span>
      <p className="hint">
        上面全部模板函数在脚本里同名可用（`var` 除外，脚本直接读写 vars 表）；Go 引擎用导出名，如
        randomInt → rt.RandomInt
      </p>
      <div className="flex flex-col gap-1.5">
        {items.map(item => (
          <div key={item.name} className="fn-var-row">
            <code>
              {item.name}({item.args})
            </code>
            <span className="hint">
              {item.summary}
              {item.go_name ? `（Go: ${item.go_name}）` : ''}
            </span>
          </div>
        ))}
      </div>
    </div>
  )
}
