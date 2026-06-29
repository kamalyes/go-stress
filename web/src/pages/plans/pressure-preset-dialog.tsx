import { useEffect, useState } from 'react'
import { IconPlus, IconTrash } from '@tabler/icons-react'
import { toast } from 'sonner'
import { Field } from '@/components/ui'
import { Drawer } from '@/components/drawer'
import { useI18n } from '@/lib/i18n'
import {
  DEFAULT_PRESSURE_PRESETS,
  type PressurePreset,
} from './plan-shared'

/**
 * 压力预设有管理：新增 / 编辑 / 删除 / 恢复默认
 *
 * 预设保存在本地并同时供「新建压测向导」与「压测计划编辑」使用，
 * 用户可以把团队常用的并发/时长组合固化下来，下次一点即填
 */
export function PressurePresetDialog({
  open,
  presets,
  onClose,
  onSave,
}: {
  open: boolean
  presets: PressurePreset[]
  onClose: () => void
  onSave: (presets: PressurePreset[]) => void
}) {
  const { t } = useI18n()
  const [rows, setRows] = useState<PressurePreset[]>(() => presets.map(item => ({ ...item })))

  useEffect(() => {
    if (open) setRows(presets.map(item => ({ ...item })))
  }, [open, presets])

  const updateRow = (id: string, patch: Partial<PressurePreset>) =>
    setRows(prev => prev.map(item => (item.id === id ? { ...item, ...patch } : item)))

  const addRow = () => {
    const seq = rows.length + 1
    setRows(prev => [
      ...prev,
      {
        id: `custom-${Date.now()}-${seq}`,
        label: t('plans.preset.customName', { index: seq }),
        description: '',
        concurrency: 20,
        durationSeconds: 120,
        requests: 0,
      },
    ])
  }

  const submit = () => {
    const cleaned: PressurePreset[] = []
    for (const row of rows) {
      const label = row.label.trim()
      if (!label) {
        toast.error(t('plans.preset.nameRequired'))
        return
      }
      if (!Number.isFinite(row.concurrency) || row.concurrency < 1) {
        toast.error(t('plans.preset.concurrencyInvalid', { name: label }))
        return
      }
      if (row.durationSeconds < 0 || row.requests < 0) {
        toast.error(t('plans.preset.negative', { name: label }))
        return
      }
      if (row.durationSeconds < 1 && row.requests < 1) {
        toast.error(t('plans.preset.needDurationOrRequests', { name: label }))
        return
      }
      cleaned.push({
        ...row,
        label,
        description: row.description.trim(),
        concurrency: Math.floor(row.concurrency),
        durationSeconds: Math.floor(row.durationSeconds),
        requests: Math.floor(row.requests),
      })
    }
    onSave(cleaned)
  }

  return (
    <Drawer
      open={open}
      width={860}
      title={t('plans.preset.managerTitle')}
      subtitle={t('plans.preset.managerSubtitle')}
      onClose={onClose}
      footer={
        <div className="flex w-full items-center justify-between gap-2">
          <button
            type="button"
            className="btn btn-sm btn-ghost"
            onClick={() => setRows(DEFAULT_PRESSURE_PRESETS.map(item => ({ ...item })))}
          >
            {t('plans.preset.restoreDefaults')}
          </button>
          <div className="flex items-center gap-2">
            <button type="button" className="btn btn-sm" onClick={onClose}>
              {t('plans.action.cancel')}
            </button>
            <button type="button" className="btn btn-sm btn-primary" onClick={submit}>
              {t('plans.preset.save')}
            </button>
          </div>
        </div>
      }
    >
      <div className="flex flex-col gap-3">
        <div className="flex items-center justify-between gap-2">
          <span className="text-xs text-subtle">
            {t('plans.preset.countHint', { count: rows.length })}
          </span>
          <button type="button" className="btn btn-sm" onClick={addRow}>
            <IconPlus size={14} stroke={1.8} /> {t('plans.preset.add')}
          </button>
        </div>
        {rows.length === 0 ? (
          <div className="rounded-[10px] border border-dashed border-border px-4 py-6 text-center text-xs text-subtle">
            {t('plans.preset.empty')}
          </div>
        ) : (
          <div className="flex flex-col gap-2.5">
            {rows.map(row => (
              <div
                key={row.id}
                className="rounded-[10px] border border-border bg-card p-3 transition hover:border-primary/30"
              >
                <div className="grid gap-2.5 sm:grid-cols-12">
                  <div className="sm:col-span-4">
                    <Field label={t('plans.preset.name')} required>
                      <input
                        className="input h-8"
                        value={row.label}
                        placeholder={t('plans.preset.namePlaceholder')}
                        onChange={event => updateRow(row.id, { label: event.target.value })}
                      />
                    </Field>
                  </div>
                  <div className="sm:col-span-2">
                    <Field label={t('plans.preset.concurrency')} required>
                      <input
                        type="number"
                        min={1}
                        className="input h-8"
                        value={row.concurrency}
                        onChange={event =>
                          updateRow(row.id, { concurrency: Number(event.target.value) })
                        }
                      />
                    </Field>
                  </div>
                  <div className="sm:col-span-3">
                    <Field label={t('plans.preset.duration')}>
                      <input
                        type="number"
                        min={0}
                        className="input h-8"
                        value={row.durationSeconds}
                        onChange={event =>
                          updateRow(row.id, { durationSeconds: Number(event.target.value) })
                        }
                      />
                    </Field>
                  </div>
                  <div className="sm:col-span-2">
                    <Field label={t('plans.preset.requests')}>
                      <input
                        type="number"
                        min={0}
                        className="input h-8"
                        value={row.requests}
                        onChange={event =>
                          updateRow(row.id, { requests: Number(event.target.value) })
                        }
                      />
                    </Field>
                  </div>
                  <div className="flex items-end justify-end sm:col-span-1">
                    <button
                      type="button"
                      className="btn btn-xs btn-ghost text-danger"
                      title={t('plans.preset.deleteTitle')}
                      onClick={() => setRows(prev => prev.filter(item => item.id !== row.id))}
                    >
                      <IconTrash size={13} stroke={1.8} />
                    </button>
                  </div>
                </div>
                <div className="mt-2">
                  <Field label={t('plans.preset.description')}>
                    <input
                      className="input h-8"
                      value={row.description}
                      placeholder={t('plans.preset.descriptionPlaceholder')}
                      onChange={event => updateRow(row.id, { description: event.target.value })}
                    />
                  </Field>
                </div>
              </div>
            ))}
          </div>
        )}
      </div>
    </Drawer>
  )
}
