/**
 * 新建用例弹窗
 *
 * 以前的「新建用例」只是落一份模板 YAML，之后还得手写接口；这里把两件事并成一步：
 * 要么空白起步，要么直接勾几个接口定义生成一份能跑的用例（接口按顺序串成链）。
 */
import { useMemo, useState } from 'react'
import { useQuery } from '@tanstack/react-query'
import { toast } from 'sonner'
import clsx from 'clsx'
import { api, errorText } from '@/lib/api'
import { useI18n } from '@/lib/i18n'
import { Drawer } from '@/components/drawer'
import { TableSkeleton } from '@/components/ui'

type Mode = 'blank' | 'defs'

export function NewCaseDialog({
  onClose,
  onCreated,
}: {
  onClose: () => void
  /** 创建成功：回传用例 ID，调用方负责选中与刷新 */
  onCreated: (caseId: string) => void
}) {
  const { t } = useI18n()
  const [mode, setMode] = useState<Mode>('blank')
  const [name, setName] = useState('')
  const [keyword, setKeyword] = useState('')
  const [picked, setPicked] = useState<string[]>([])
  const [saving, setSaving] = useState(false)

  const defsQuery = useQuery({ queryKey: ['api-defs'], queryFn: api.listAPIDefs, retry: 1 })
  const defs = useMemo(() => defsQuery.data?.definitions ?? [], [defsQuery.data])
  const filtered = useMemo(() => {
    const query = keyword.trim().toLowerCase()
    if (!query) return defs
    return defs.filter(item =>
      [item.name, item.method, item.path, item.module ?? ''].join(' ').toLowerCase().includes(query),
    )
  }, [defs, keyword])

  const submit = async () => {
    setSaving(true)
    try {
      if (mode === 'defs') {
        if (picked.length === 0) {
          toast.error(t('components.newCase.pickDefsFirst'))
          setSaving(false)
          return
        }
        const result = await api.createCaseFromDefs({
          name: name.trim() || undefined,
          def_ids: picked,
        })
        toast.success(t('components.newCase.generated', { name: result.case.name }), {
          description: t('components.newCase.generatedDesc', { count: result.apis }),
        })
        onCreated(result.case.id)
      } else {
        const result = await api.createCase({
          name: name.trim() || t('components.newCase.defaultName'),
          folder: '',
          content: 'protocol: http\nconcurrency: 10\nrequests: 100\napis: []\n',
          filename: 'case.yaml',
        })
        toast.success(t('components.newCase.created'), { description: t('components.newCase.createdDesc') })
        onCreated(result.case.id)
      }
      onClose()
    } catch (error) {
      toast.error(t('components.newCase.createFailed'), { description: errorText(error) })
    } finally {
      setSaving(false)
    }
  }

  return (
    <Drawer
      open
      width={720}
      title={t('components.newCase.title')}
      subtitle={t('components.newCase.subtitle')}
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
            {saving ? t('components.newCase.creating') : t('components.newCase.create')}
          </button>
        </div>
      }
    >
      <div className="flex flex-col gap-3">
        <input
          className="input h-8"
          value={name}
          onChange={event => setName(event.target.value)}
          placeholder={t('components.newCase.namePlaceholder')}
        />

        <div className="segmented w-fit">
          <button
            type="button"
            className={clsx(mode === 'blank' && 'is-active')}
            onClick={() => setMode('blank')}
          >
            {t('components.newCase.mode.blank')}
          </button>
          <button
            type="button"
            className={clsx(mode === 'defs' && 'is-active')}
            onClick={() => setMode('defs')}
          >
            {t('components.newCase.mode.defs')}
          </button>
        </div>

        {mode === 'blank' ? (
          <p className="rounded-[8px] border border-dashed border-border p-3 text-xs text-subtle">
            {t('components.newCase.blankHint')}
          </p>
        ) : (
          <div className="flex flex-col gap-2">
            <input
              className="input h-8"
              value={keyword}
              onChange={event => setKeyword(event.target.value)}
              placeholder={t('components.common.searchInterfacePlaceholder')}
            />
            {defsQuery.isPending ? (
              <TableSkeleton rows={4} />
            ) : filtered.length === 0 ? (
              <p className="rounded-[8px] border border-dashed border-border p-3 text-xs text-subtle">
                {defs.length === 0
                  ? t('components.common.noDefsHint')
                  : t('components.common.noMatchingDefs')}
              </p>
            ) : (
              <div className="max-h-[40vh] overflow-auto rounded-[8px] border border-border">
                {filtered.map(def => (
                  <label
                    key={def.id}
                    className="flex cursor-pointer items-center gap-2 border-b border-border px-3 py-2 last:border-b-0 hover:bg-muted"
                  >
                    <input
                      type="checkbox"
                      className="size-3.5 accent-[var(--primary)]"
                      checked={picked.includes(def.id)}
                      onChange={() =>
                        setPicked(current =>
                          current.includes(def.id)
                            ? current.filter(item => item !== def.id)
                            : [...current, def.id],
                        )
                      }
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
            <span className="text-[11px] text-subtle">
              {t('components.newCase.pickedHint', { count: picked.length })}
            </span>
          </div>
        )}
      </div>
    </Drawer>
  )
}
