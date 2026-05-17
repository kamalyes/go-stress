/**
 * 添加步骤弹窗（通用组件）
 *
 * 场景编排页与用例详情都用它往用例里加接口，三种来源对齐 MeterSphere 的
 * 「导入系统请求」：
 *   从定义  —— 引用接口定义，定义更新后还能同步
 *   从用例  —— 复制另一份用例里的某个接口
 *   手写    —— 直接填名称、方法、地址
 */
import { Select } from '@/components/select'
import { useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { toast } from 'sonner'
import clsx from 'clsx'
import { api, errorText, type APIDefinition, type CaseItem, type CaseStepInput } from '@/lib/api'
import { Drawer } from '@/components/drawer'
import { TableSkeleton } from '@/components/ui'

type Source = 'def' | 'case' | 'manual'

const SOURCE_TABS: Array<{ value: Source; label: string; hint: string }> = [
  { value: 'def', label: '从接口定义', hint: '引用定义：定义更新后可在用例里一键同步' },
  { value: 'case', label: '从其它用例', hint: '复制一份接口配置到当前用例，之后各改各的' },
  { value: 'manual', label: '手写一条', hint: '只有名称、方法、地址，其余到 YAML 里补' },
]

export function AddStepsDialog({
  caseId,
  cases,
  onClose,
  onAdded,
}: {
  caseId: string
  /** 可用于导入的用例（当前用例会在内部过滤掉） */
  cases: CaseItem[]
  onClose: () => void
  onAdded?: () => void
}) {
  const [source, setSource] = useState<Source>('def')
  const [keyword, setKeyword] = useState('')
  const [pickedDefs, setPickedDefs] = useState<string[]>([])
  const [fromCase, setFromCase] = useState('')
  const [pickedApis, setPickedApis] = useState<string[]>([])
  const [manualName, setManualName] = useState('')
  const [manualMethod, setManualMethod] = useState('GET')
  const [manualURL, setManualURL] = useState('')
  const [saving, setSaving] = useState(false)

  const defsQuery = useQuery({ queryKey: ['api-defs'], queryFn: api.listAPIDefs, retry: 1 })
  const defs = useMemo(() => defsQuery.data?.definitions ?? [], [defsQuery.data])
  const filteredDefs = useMemo(() => {
    const query = keyword.trim().toLowerCase()
    if (!query) return defs
    return defs.filter(item =>
      [item.name, item.method, item.path, item.module ?? ''].join(' ').toLowerCase().includes(query),
    )
  }, [defs, keyword])

  // 来源用例的接口清单：选中来源后才拉
  const sourcePreview = useQuery({
    queryKey: ['case-preview', fromCase],
    queryFn: () => api.previewCase(fromCase),
    enabled: fromCase !== '',
  })
  const sourceApis = sourcePreview.data?.apis ?? []
  const otherCases = useMemo(() => cases.filter(item => item.id !== caseId), [cases, caseId])

  const toggle = (list: string[], value: string): string[] =>
    list.includes(value) ? list.filter(item => item !== value) : [...list, value]

  const composeSteps = (): CaseStepInput[] => {
    if (source === 'def') {
      return pickedDefs.map(id => ({ kind: 'def' as const, ref: id }))
    }
    if (source === 'case') {
      return pickedApis.map(name => ({ kind: 'case' as const, from_case: fromCase, api_name: name }))
    }
    return [
      {
        kind: 'manual' as const,
        name: manualName.trim() || '新接口',
        method: manualMethod,
        url: manualURL.trim(),
      },
    ]
  }

  const submit = async () => {
    const steps = composeSteps()
    if (steps.length === 0) {
      toast.error('先选要添加的接口')
      return
    }
    if (source === 'manual' && !manualURL.trim()) {
      toast.error('手写步骤需要填地址')
      return
    }
    setSaving(true)
    try {
      const result = await api.addCaseSteps(caseId, { steps, link_depends: true })
      toast.success(`已添加 ${result.added.length} 个步骤`, {
        description: result.added.join('、'),
      })
      onAdded?.()
      onClose()
    } catch (error) {
      toast.error('添加步骤失败', { description: errorText(error) })
    } finally {
      setSaving(false)
    }
  }

  const currentTab = SOURCE_TABS.find(item => item.value === source) ?? SOURCE_TABS[0]

  return (
    <Drawer
      open
      width={720}
      title="添加步骤"
      subtitle="从接口定义引用、从其它用例复制，或手写一条请求"
      onClose={onClose}
      footer={
        <div className="ml-auto flex gap-2">
          <button type="button" className="btn btn-sm" onClick={onClose}>
            取消
          </button>
          <button
            type="button"
            className="btn btn-sm btn-primary"
            disabled={saving}
            onClick={() => void submit()}
          >
            {saving ? '添加中…' : '添加'}
          </button>
        </div>
      }
    >
      <div className="flex flex-col gap-3">
        {/* 来源切换：三选一，选中的来源决定下面展示什么 */}
        <div className="segmented w-fit">
          {SOURCE_TABS.map(item => (
            <button
              key={item.value}
              type="button"
              className={clsx(source === item.value && 'is-active')}
              onClick={() => setSource(item.value)}
            >
              {item.label}
            </button>
          ))}
        </div>
        <p className="text-[11px] text-subtle">{currentTab.hint}</p>

        {source === 'def' ? (
          <div className="flex flex-col gap-2">
            <input
              className="input h-8"
              value={keyword}
              onChange={event => setKeyword(event.target.value)}
              placeholder="搜索接口名 / 路径 / 模块"
            />
            {defsQuery.isPending ? (
              <TableSkeleton rows={4} />
            ) : filteredDefs.length === 0 ? (
              <p className="rounded-[8px] border border-dashed border-border p-3 text-xs text-subtle">
                {defs.length === 0
                  ? '还没有接口定义：先到「定义」页新建，或用 Swagger 导入'
                  : '没有匹配的定义'}
              </p>
            ) : (
              <div className="max-h-[42vh] overflow-auto rounded-[8px] border border-border">
                {filteredDefs.map((def: APIDefinition) => (
                  <label
                    key={def.id}
                    className="flex cursor-pointer items-center gap-2 border-b border-border px-3 py-2 last:border-b-0 hover:bg-muted"
                  >
                    <input
                      type="checkbox"
                      className="size-3.5 accent-[var(--primary)]"
                      checked={pickedDefs.includes(def.id)}
                      onChange={() => setPickedDefs(current => toggle(current, def.id))}
                    />
                    <span className="badge badge-muted">{def.method}</span>
                    <span className="text-xs font-medium">{def.name}</span>
                    <span className="min-w-0 flex-1 truncate font-mono text-[11px] text-subtle">
                      {def.path}
                    </span>
                  </label>
                ))}
              </div>
            )}
            <span className="text-[11px] text-subtle">已选 {pickedDefs.length} 个定义</span>
          </div>
        ) : null}

        {source === 'case' ? (
          <div className="flex flex-col gap-2">
            <Select
              className="input h-8"
              value={fromCase}
              onChange={event => {
                setFromCase(event.target.value)
                setPickedApis([])
              }}
            >
              <option value="">选择来源用例…</option>
              {otherCases.map(item => (
                <option key={item.id} value={item.id}>
                  {item.name}
                </option>
              ))}
            </Select>
            {fromCase === '' ? (
              <p className="text-[11px] text-subtle">先用例里挑一份，再勾要复制的接口</p>
            ) : sourcePreview.isPending ? (
              <TableSkeleton rows={3} />
            ) : sourceApis.length === 0 ? (
              <p className="rounded-[8px] border border-dashed border-border p-3 text-xs text-subtle">
                该用例没有 apis 段，没有可复制的接口
              </p>
            ) : (
              <div className="max-h-[42vh] overflow-auto rounded-[8px] border border-border">
                {sourceApis.map(item => (
                  <label
                    key={item.name}
                    className="flex cursor-pointer items-center gap-2 border-b border-border px-3 py-2 last:border-b-0 hover:bg-muted"
                  >
                    <input
                      type="checkbox"
                      className="size-3.5 accent-[var(--primary)]"
                      checked={pickedApis.includes(item.name)}
                      onChange={() => setPickedApis(current => toggle(current, item.name))}
                    />
                    <span className="badge badge-muted">{item.method || 'GET'}</span>
                    <span className="text-xs font-medium">{item.name}</span>
                    <span className="min-w-0 flex-1 truncate font-mono text-[11px] text-subtle">
                      {item.url}
                    </span>
                  </label>
                ))}
              </div>
            )}
            <span className="text-[11px] text-subtle">已选 {pickedApis.length} 个接口</span>
          </div>
        ) : null}

        {source === 'manual' ? (
          <div className="flex flex-col gap-2">
            <input
              className="input h-8"
              value={manualName}
              onChange={event => setManualName(event.target.value)}
              placeholder="接口名称，例如「查订单列表」"
            />
            <div className="flex gap-2">
              <Select
                className="input h-8 w-28"
                value={manualMethod}
                onChange={event => setManualMethod(event.target.value)}
              >
                {['GET', 'POST', 'PUT', 'PATCH', 'DELETE', 'HEAD'].map(method => (
                  <option key={method} value={method}>
                    {method}
                  </option>
                ))}
              </Select>
              <input
                className="input h-8 flex-1 font-mono text-[12px]"
                value={manualURL}
                onChange={event => setManualURL(event.target.value)}
                placeholder="https://api.example.com/orders"
              />
            </div>
            <p className="text-[11px] text-subtle">
              请求头、请求体、断言等细节添加后到「用例 → 编辑」里补，或改用「从接口定义」引入
            </p>
          </div>
        ) : null}
      </div>
    </Drawer>
  )
}
