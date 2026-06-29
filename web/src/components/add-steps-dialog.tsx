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
import { useI18n } from '@/lib/i18n'
import { Drawer } from '@/components/drawer'
import { TableSkeleton } from '@/components/ui'

type Source = 'def' | 'case' | 'manual'

const SOURCE_TABS: Array<{ value: Source; label: string; hint: string }> = [
  { value: 'def', label: 'components.addSteps.source.def', hint: 'components.addSteps.source.defHint' },
  { value: 'case', label: 'components.addSteps.source.case', hint: 'components.addSteps.source.caseHint' },
  { value: 'manual', label: 'components.addSteps.source.manual', hint: 'components.addSteps.source.manualHint' },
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
  const { t } = useI18n()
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
        name: manualName.trim() || t('components.addSteps.defaultName'),
        method: manualMethod,
        url: manualURL.trim(),
      },
    ]
  }

  const submit = async () => {
    const steps = composeSteps()
    if (steps.length === 0) {
      toast.error(t('components.addSteps.pickFirst'))
      return
    }
    if (source === 'manual' && !manualURL.trim()) {
      toast.error(t('components.addSteps.urlRequired'))
      return
    }
    setSaving(true)
    try {
      const result = await api.addCaseSteps(caseId, { steps, link_depends: true })
      toast.success(t('components.addSteps.added', { count: result.added.length }), {
        description: result.added.join('、'),
      })
      onAdded?.()
      onClose()
    } catch (error) {
      toast.error(t('components.addSteps.addFailed'), { description: errorText(error) })
    } finally {
      setSaving(false)
    }
  }

  const currentTab = SOURCE_TABS.find(item => item.value === source) ?? SOURCE_TABS[0]

  return (
    <Drawer
      open
      width={720}
      title={t('components.addSteps.title')}
      subtitle={t('components.addSteps.subtitle')}
      onClose={onClose}
      footer={
        <div className="ml-auto flex gap-2">
          <button type="button" className="btn btn-sm" onClick={onClose}>
            {t('components.common.cancel')}
          </button>
          <button
            type="button"
            className="btn btn-sm btn-primary"
            disabled={saving}
            onClick={() => void submit()}
          >
            {saving ? t('components.addSteps.adding') : t('components.addSteps.add')}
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
              {t(item.label)}
            </button>
          ))}
        </div>
        <p className="text-[11px] text-subtle">{t(currentTab.hint)}</p>

        {source === 'def' ? (
          <div className="flex flex-col gap-2">
            <input
              className="input h-8"
              value={keyword}
              onChange={event => setKeyword(event.target.value)}
              placeholder={t('components.common.searchInterfacePlaceholder')}
            />
            {defsQuery.isPending ? (
              <TableSkeleton rows={4} />
            ) : filteredDefs.length === 0 ? (
              <p className="rounded-[8px] border border-dashed border-border p-3 text-xs text-subtle">
                {defs.length === 0
                  ? t('components.common.noDefsHint')
                  : t('components.common.noMatchingDefs')}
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
            <span className="text-[11px] text-subtle">{t('components.addSteps.pickedDefs', { count: pickedDefs.length })}</span>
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
              <option value="">{t('components.addSteps.chooseSourceCase')}</option>
              {otherCases.map(item => (
                <option key={item.id} value={item.id}>
                  {item.name}
                </option>
              ))}
            </Select>
            {fromCase === '' ? (
              <p className="text-[11px] text-subtle">{t('components.addSteps.chooseCaseHint')}</p>
            ) : sourcePreview.isPending ? (
              <TableSkeleton rows={3} />
            ) : sourceApis.length === 0 ? (
              <p className="rounded-[8px] border border-dashed border-border p-3 text-xs text-subtle">
                {t('components.addSteps.noApis')}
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
            <span className="text-[11px] text-subtle">{t('components.addSteps.pickedApis', { count: pickedApis.length })}</span>
          </div>
        ) : null}

        {source === 'manual' ? (
          <div className="flex flex-col gap-2">
            <input
              className="input h-8"
              value={manualName}
              onChange={event => setManualName(event.target.value)}
              placeholder={t('components.addSteps.namePlaceholder')}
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
              {t('components.addSteps.manualHint')}
            </p>
          </div>
        ) : null}
      </div>
    </Drawer>
  )
}
