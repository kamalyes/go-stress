/**
 * 环境配置（参考 MeterSphere 环境管理）
 *
 * 一个环境集中维护目标地址、公共请求头、环境变量与凭证映射；
 * 用例或压测配置里只写 environment: 环境名，换部署只换一个名字，
 * 不用在每份配置里重复抄一遍环境段
 */
import { useEffect, useMemo, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { IconBook, IconGlobe, IconPencil, IconPlus, IconRefresh, IconTrash } from '@tabler/icons-react'
import { toast } from 'sonner'
import { useConfirm } from '@/components/confirm'
import { Drawer } from '@/components/drawer'
import { FunctionPalette } from '@/components/function-palette'
import { KVTable, type KVRow } from '@/components/kv-table'
import { TemplateInput } from '@/components/template-input'
import { EmptyState, Field, Panel, PanelHead, TableSkeleton } from '@/components/ui'
import { api, errorText, type EnvironmentSetting } from '@/lib/api'
import { formatDateTime } from '@/lib/format'
import { useI18n } from '@/lib/i18n'

interface EnvironmentForm {
  name: string
  description: string
  host: string
  headers: KVRow[]
  variables: KVRow[]
  secrets: KVRow[]
}

const EMPTY_FORM: EnvironmentForm = {
  name: '',
  description: '',
  host: '',
  headers: [],
  variables: [],
  secrets: [],
}

function toRows(record?: Record<string, string>): KVRow[] {
  return Object.entries(record ?? {})
    .sort(([left], [right]) => left.localeCompare(right))
    .map(([key, value]) => ({ key, value }))
}

function fromRows(rows: KVRow[]): Record<string, string> {
  const out: Record<string, string> = {}
  for (const row of rows) {
    const key = row.key.trim()
    if (key) out[key] = row.value
  }
  return out
}

function toForm(item?: EnvironmentSetting): EnvironmentForm {
  if (!item) return { ...EMPTY_FORM }
  return {
    name: item.name,
    description: item.description ?? '',
    host: item.host ?? '',
    headers: toRows(item.headers),
    variables: toRows(item.variables),
    secrets: toRows(item.secrets),
  }
}

function countOf(record?: Record<string, string>): number {
  return Object.keys(record ?? {}).length
}

/** 编辑环境：右侧抽屉保留列表上下文，分块维护基础地址、公共头、变量与凭证映射 */
function EnvironmentDialog({
  open,
  editing,
  existingNames,
  pending,
  onClose,
  onSubmit,
}: {
  open: boolean
  editing: EnvironmentSetting | null
  existingNames: string[]
  pending: boolean
  onClose: () => void
  onSubmit: (name: string, form: EnvironmentForm) => void
}) {
  const { t } = useI18n()
  const [form, setForm] = useState<EnvironmentForm>(EMPTY_FORM)
  const [paletteOpen, setPaletteOpen] = useState(false)

  useEffect(() => {
    if (!open) return
    setForm(toForm(editing ?? undefined))
  }, [open, editing])

  const name = form.name.trim()
  const nameTaken = !editing && existingNames.includes(name)
  const hostInvalid =
    form.host.trim() !== '' &&
    !/^(https?:\/\/|\{\{)/.test(form.host.trim()) &&
    form.host.trim() !== ''
  const canSave = Boolean(name) && !nameTaken && !hostInvalid && !pending
  const variableNames = form.variables
    .map(row => row.key.trim())
    .filter((key): key is string => Boolean(key))

  const patch = (part: Partial<EnvironmentForm>) => setForm(previous => ({ ...previous, ...part }))

  return (
    <>
      <Drawer
        open={open}
        title={editing ? t('environments.dialog.titleEdit', { name: editing.name }) : t('environments.dialog.titleCreate')}
        subtitle={t('environments.dialog.subtitle')}
        width={880}
        onClose={onClose}
        footer={
          <div className="ml-auto flex items-center gap-2">
            <button type="button" className="btn btn-sm" onClick={onClose}>
              {t('environments.cancel')}
            </button>
            <button
              type="button"
              className="btn btn-sm btn-primary"
              disabled={!canSave}
              onClick={() => onSubmit(name, form)}
            >
              {pending ? t('environments.saving') : t('environments.save')}
            </button>
          </div>
        }
      >
        <div className="flex flex-col gap-4">
        <div className="grid gap-3 md:grid-cols-2">
          <Field label={t('environments.field.name')} required hint={nameTaken ? t('environments.hint.nameTaken') : t('environments.hint.name')}>
            <input
              className="input"
              value={form.name}
              disabled={Boolean(editing)}
              onChange={event => patch({ name: event.target.value })}
              placeholder={t('environments.placeholder.name')}
              autoFocus={!editing}
            />
          </Field>
          <Field label={t('environments.field.description')} hint={t('environments.field.descriptionHint')}>
            <input
              className="input"
              value={form.description}
              onChange={event => patch({ description: event.target.value })}
              placeholder={t('environments.placeholder.description')}
            />
          </Field>
        </div>

        <Field
          label={t('environments.field.host')}
          hint={hostInvalid ? t('environments.hint.hostInvalid') : t('environments.hint.host')}
        >
          <TemplateInput
            className="input font-mono text-xs"
            value={form.host}
            onChange={host => patch({ host })}
            placeholder={t('environments.placeholder.host')}
            mono
          />
        </Field>

        <div className="grid gap-4 lg:grid-cols-2">
          <div className="flex flex-col gap-2">
            <div className="flex items-center justify-between">
              <span className="text-xs font-semibold">{t('environments.headers.title')}</span>
              <span className="text-[11px] text-subtle">{t('environments.headers.hint')}</span>
            </div>
            <KVTable
              rows={form.headers}
              onChange={headers => patch({ headers })}
              withDescription={false}
              keyPlaceholder={t('environments.headers.keyPlaceholder')}
              valuePlaceholder={t('environments.headers.valuePlaceholder')}
              emptyHint={t('environments.headers.empty')}
              templateValues
              variables={variableNames}
            />
          </div>

          <div className="flex flex-col gap-2">
            <div className="flex items-center justify-between gap-2">
              <span className="text-xs font-semibold">{t('environments.variables.title')}</span>
              <span className="text-[11px] text-subtle">
                {t('environments.variables.hint')}
              </span>
            </div>
            <KVTable
              rows={form.variables}
              onChange={variables => patch({ variables })}
              withDescription={false}
              keyPlaceholder={t('environments.variables.keyPlaceholder')}
              valuePlaceholder={t('environments.variables.valuePlaceholder')}
              emptyHint={t('environments.variables.empty')}
              templateValues
              variables={variableNames}
            />
          </div>

          <div className="flex flex-col gap-2 lg:col-span-2">
            <div className="flex items-center justify-between">
              <span className="text-xs font-semibold">{t('environments.secrets.title')}</span>
              <span className="text-[11px] text-subtle">
                {t('environments.secrets.hint')}
              </span>
            </div>
            <KVTable
              rows={form.secrets}
              onChange={secrets => patch({ secrets })}
              withDescription={false}
              keyPlaceholder={t('environments.secrets.keyPlaceholder')}
              valuePlaceholder={t('environments.secrets.valuePlaceholder')}
              emptyHint={t('environments.secrets.empty')}
            />
          </div>
        </div>
        </div>
      </Drawer>
      <FunctionPalette open={paletteOpen} onClose={() => setPaletteOpen(false)} />
    </>
  )
}

export function EnvironmentsPage() {
  const { t } = useI18n()
  const queryClient = useQueryClient()
  const confirm = useConfirm()
  const [dialogOpen, setDialogOpen] = useState(false)
  const [editing, setEditing] = useState<EnvironmentSetting | null>(null)
  const [paletteOpen, setPaletteOpen] = useState(false)

  const environmentsQuery = useQuery({
    queryKey: ['environments'],
    queryFn: api.listEnvironments,
  })

  const save = useMutation({
    mutationFn: ({ name, form }: { name: string; form: EnvironmentForm }) =>
      api.saveEnvironment(name, {
        description: form.description.trim(),
        host: form.host.trim(),
        headers: fromRows(form.headers),
        variables: fromRows(form.variables),
        secrets: fromRows(form.secrets),
      }),
    onSuccess: data => {
      toast.success(t('environments.toast.saved', { name: data.environment?.name ?? '' }))
      setDialogOpen(false)
      setEditing(null)
      void queryClient.invalidateQueries({ queryKey: ['environments'] })
    },
    onError: error => toast.error(t('environments.toast.saveFailed'), { description: errorText(error) }),
  })

  const remove = useMutation({
    mutationFn: (name: string) => api.deleteEnvironment(name),
    onSuccess: () => {
      toast.success(t('environments.toast.deleted'))
      void queryClient.invalidateQueries({ queryKey: ['environments'] })
    },
    onError: error => toast.error(t('environments.toast.deleteFailed'), { description: errorText(error) }),
  })

  const environments = useMemo(
    () => environmentsQuery.data?.environments ?? [],
    [environmentsQuery.data],
  )
  const existingNames = useMemo(() => environments.map(item => item.name), [environments])

  const openCreate = () => {
    setEditing(null)
    setDialogOpen(true)
  }

  return (
    <>
    <Panel>
      <PanelHead
        title={t('environments.list.title')}
        subtitle={
          environments.length > 0
            ? t('environments.list.subtitleCount', { count: environments.length })
            : t('environments.list.subtitle')
        }
        actions={
          <>
            <button
              type="button"
              className="btn btn-sm btn-ghost"
              title={t('environments.actions.functionManualTitle')}
              onClick={() => setPaletteOpen(true)}
            >
              <IconBook size={15} stroke={1.8} /> {t('environments.actions.functionManual')}
            </button>
            <button type="button" className="btn btn-sm btn-primary" onClick={openCreate}>
              <IconPlus size={15} stroke={1.8} /> {t('environments.actions.create')}
            </button>
            <button
              type="button"
              className="btn btn-sm btn-ghost"
              title={t('environments.actions.refresh')}
              onClick={() => void environmentsQuery.refetch()}
            >
              <IconRefresh size={15} stroke={1.8} />
            </button>
          </>
        }
      />

      {environmentsQuery.isPending ? (
        <div className="p-5">
          <TableSkeleton rows={3} />
        </div>
      ) : environmentsQuery.isError ? (
        <div className="p-5">
          <EmptyState
            icon="!"
            title={t('environments.loadFailed')}
            hint={errorText(environmentsQuery.error)}
            action={
              <button
                type="button"
                className="btn btn-sm"
                onClick={() => void environmentsQuery.refetch()}
              >
                {t('environments.retry')}
              </button>
            }
          />
        </div>
      ) : environments.length === 0 ? (
        <div className="p-5">
          <EmptyState
            icon="🌐"
            title={t('environments.emptyTitle')}
            hint={t('environments.emptyHint')}
            action={
              <button type="button" className="btn btn-sm btn-primary" onClick={openCreate}>
                {t('environments.createFirst')}
              </button>
            }
          />
        </div>
      ) : (
        <div className="overflow-x-auto">
          <table className="gs-table">
            <thead>
              <tr>
                <th>{t('environments.col.env')}</th>
                <th>{t('environments.col.host')}</th>
                <th>{t('environments.col.config')}</th>
                <th>{t('environments.col.description')}</th>
                <th>{t('environments.col.updatedAt')}</th>
                <th className="cell-actions">{t('environments.col.actions')}</th>
              </tr>
            </thead>
            <tbody>
              {environments.map(item => (
                <tr
                  key={item.name}
                  className="is-clickable"
                  onClick={() => {
                    setEditing(item)
                    setDialogOpen(true)
                  }}
                >
                  <td>
                    <span className="flex items-center gap-1.5 font-medium">
                      <IconGlobe size={14} stroke={1.7} className="text-subtle" />
                      {item.name}
                    </span>
                  </td>
                  <td className="font-mono text-xs text-muted-fg">{item.host || '—'}</td>
                  <td>
                    <div className="flex flex-wrap items-center gap-1">
                      {countOf(item.headers) > 0 ? (
                        <span className="badge">
                          {t('environments.badge.headers', { count: countOf(item.headers) })}
                        </span>
                      ) : null}
                      {countOf(item.variables) > 0 ? (
                        <span className="badge">
                          {t('environments.badge.variables', { count: countOf(item.variables) })}
                        </span>
                      ) : null}
                      {countOf(item.secrets) > 0 ? (
                        <span className="badge badge-info">
                          {t('environments.badge.secrets', { count: countOf(item.secrets) })}
                        </span>
                      ) : null}
                      {countOf(item.headers) + countOf(item.variables) + countOf(item.secrets) ===
                      0 ? (
                        <span className="text-xs text-subtle">{t('environments.onlyHost')}</span>
                      ) : null}
                    </div>
                  </td>
                  <td className="text-muted-fg">{item.description || '—'}</td>
                  <td className="text-muted-fg">{formatDateTime(item.updated_at)}</td>
                  <td className="cell-actions" onClick={event => event.stopPropagation()}>
                    <div className="flex items-center justify-end gap-1">
                      <button
                        type="button"
                        className="btn btn-xs btn-ghost"
                        onClick={() => {
                          setEditing(item)
                          setDialogOpen(true)
                        }}
                      >
                        <IconPencil size={13} stroke={1.8} /> {t('environments.edit')}
                      </button>
                      <button
                        type="button"
                        className="btn btn-xs btn-ghost"
                        onClick={async () => {
                          const ok = await confirm({
                            title: t('environments.delete.title'),
                            message: t('environments.delete.message', { name: item.name }),
                            danger: true,
                            confirmText: t('environments.delete.confirm'),
                          })
                          if (ok) remove.mutate(item.name)
                        }}
                      >
                        <IconTrash size={13} stroke={1.8} /> {t('environments.delete.action')}
                      </button>
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      <div className="border-t border-border px-5 py-3 text-xs leading-relaxed text-muted-fg">
        {t('environments.footnote.part1')}
        <code>environment: staging</code>
        {t('environments.footnote.part2')}
        <code>environments</code>
        {t('environments.footnote.part3')}
        <code>{'{{randomInt 1 100}}'}</code>
        {t('environments.footnote.part4')}
      </div>

      <EnvironmentDialog
        open={dialogOpen}
        editing={editing}
        existingNames={existingNames}
        pending={save.isPending}
        onClose={() => {
          setDialogOpen(false)
          setEditing(null)
        }}
        onSubmit={(name, form) => save.mutate({ name, form })}
      />
    </Panel>
    <FunctionPalette open={paletteOpen} onClose={() => setPaletteOpen(false)} />
    </>
  )
}
