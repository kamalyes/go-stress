import { useEffect, useState } from 'react'
import { IconPlus, IconTrash } from '@tabler/icons-react'
import { toast } from 'sonner'
import { Field } from '@/components/ui'
import { Drawer } from '@/components/drawer'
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
        label: `自定义预设 ${seq}`,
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
        toast.error('预设名称不能为空')
        return
      }
      if (!Number.isFinite(row.concurrency) || row.concurrency < 1) {
        toast.error(`「${label}」的并发数必须大于 0`)
        return
      }
      if (row.durationSeconds < 0 || row.requests < 0) {
        toast.error(`「${label}」的时长与请求数不能为负数`)
        return
      }
      if (row.durationSeconds < 1 && row.requests < 1) {
        toast.error(`「${label}」的时长与请求数至少填一个`)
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
      title="管理压力预设"
      subtitle="动态维护团队常用的并发 / 时长组合，保存后向导与计划编辑里立即生效"
      onClose={onClose}
      footer={
        <div className="flex w-full items-center justify-between gap-2">
          <button
            type="button"
            className="btn btn-sm btn-ghost"
            onClick={() => setRows(DEFAULT_PRESSURE_PRESETS.map(item => ({ ...item })))}
          >
            恢复默认预设
          </button>
          <div className="flex items-center gap-2">
            <button type="button" className="btn btn-sm" onClick={onClose}>
              取消
            </button>
            <button type="button" className="btn btn-sm btn-primary" onClick={submit}>
              保存预设
            </button>
          </div>
        </div>
      }
    >
      <div className="flex flex-col gap-3">
        <div className="flex items-center justify-between gap-2">
          <span className="text-xs text-subtle">共 {rows.length} 个预设 · 时长与请求数二选一，优先按时长</span>
          <button type="button" className="btn btn-sm" onClick={addRow}>
            <IconPlus size={14} stroke={1.8} /> 新增预设
          </button>
        </div>
        {rows.length === 0 ? (
          <div className="rounded-[10px] border border-dashed border-border px-4 py-6 text-center text-xs text-subtle">
            还没有压力预设，点右上角「新增预设」创建一个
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
                    <Field label="预设名称" required>
                      <input
                        className="input h-8"
                        value={row.label}
                        placeholder="如 核心链路回归"
                        onChange={event => updateRow(row.id, { label: event.target.value })}
                      />
                    </Field>
                  </div>
                  <div className="sm:col-span-2">
                    <Field label="并发数" required>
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
                    <Field label="时长（秒）">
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
                    <Field label="请求数">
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
                      title="删除该预设"
                      onClick={() => setRows(prev => prev.filter(item => item.id !== row.id))}
                    >
                      <IconTrash size={13} stroke={1.8} />
                    </button>
                  </div>
                </div>
                <div className="mt-2">
                  <Field label="说明（可选）">
                    <input
                      className="input h-8"
                      value={row.description}
                      placeholder="如 100 并发跑 5 分钟，常规回归基线"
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
