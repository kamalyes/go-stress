/**
 * 凭证库
 *
 * 用例里写 `{{env "ACCOUNT_PWD"}}` 或 `{{.Env.ACCOUNT_PWD}}` 的引用，
 * 在这里配一次即可；Master 构建任务时替换成实际值，Slave 不需要环境变量
 * 列表只展示元数据，值加密落盘、不回传明文
 */
import { useEffect, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { IconCopy, IconKey, IconPlus, IconRefresh, IconTrash } from '@tabler/icons-react'
import { toast } from 'sonner'
import { useConfirm } from '@/components/confirm'
import { Drawer } from '@/components/drawer'
import { EmptyState, Panel, PanelHead, TableSkeleton } from '@/components/ui'
import { api, errorText, type SecretMeta } from '@/lib/api'
import { copyText } from '@/lib/clipboard'
import { formatDateTime } from '@/lib/format'
import { useI18n } from '@/lib/i18n'

interface SecretForm {
  key: string
  value: string
  description: string
}

const EMPTY_FORM: SecretForm = { key: '', value: '', description: '' }

/** 新增 / 覆盖凭证：名称在覆盖时不可改 */
function SecretDialog({
  open,
  editing,
  pending,
  onClose,
  onSubmit,
}: {
  open: boolean
  editing: SecretMeta | null
  pending: boolean
  onClose: () => void
  onSubmit: (input: SecretForm) => void
}) {
  const { t } = useI18n()
  const [form, setForm] = useState<SecretForm>(EMPTY_FORM)

  useEffect(() => {
    if (!open) return
    setForm(
      editing
        ? { key: editing.key, value: '', description: editing.description ?? '' }
        : EMPTY_FORM,
    )
  }, [open, editing])

  const keyValid = /^[A-Za-z_][A-Za-z0-9_]*$/.test(form.key)

  return (
    <Drawer
      open={open}
      width={520}
      title={editing ? t('secrets.dialog.titleEdit') : t('secrets.dialog.titleCreate')}
      subtitle={editing ? editing.key : t('secrets.dialog.subtitleNew')}
      onClose={onClose}
      footer={
        <>
          <button type="button" className="btn btn-sm" onClick={onClose}>
            {t('secrets.dialog.cancel')}
          </button>
          <button
            type="button"
            className="btn btn-sm btn-primary"
            disabled={pending || !keyValid || !form.value.trim()}
            onClick={() => onSubmit(form)}
          >
            {pending ? t('secrets.dialog.saving') : t('secrets.dialog.save')}
          </button>
        </>
      }
    >
      <div className="flex flex-col gap-3">
        <input
          className="input"
          value={form.key}
          disabled={Boolean(editing)}
          onChange={event => setForm(previous => ({ ...previous, key: event.target.value }))}
          placeholder={t('secrets.dialog.keyPlaceholder')}
          autoFocus={!editing}
        />
        {form.key && !keyValid ? (
          <span className="text-xs text-danger">{t('secrets.dialog.keyInvalid')}</span>
        ) : null}
        <textarea
          className="input min-h-[96px] font-mono text-xs"
          value={form.value}
          onChange={event => setForm(previous => ({ ...previous, value: event.target.value }))}
          placeholder={editing ? t('secrets.dialog.valuePlaceholderEdit') : t('secrets.dialog.valuePlaceholderNew')}
          spellCheck={false}
          autoFocus={Boolean(editing)}
        />
        <input
          className="input"
          value={form.description}
          onChange={event => setForm(previous => ({ ...previous, description: event.target.value }))}
          placeholder={t('secrets.dialog.descriptionPlaceholder')}
        />
        <p className="text-xs text-muted-fg">
          {t('secrets.dialog.encryptNote')}
        </p>
      </div>
    </Drawer>
  )
}

export function SecretsPage() {
  const { t } = useI18n()
  const queryClient = useQueryClient()
  const confirm = useConfirm()
  const [dialogOpen, setDialogOpen] = useState(false)
  const [editing, setEditing] = useState<SecretMeta | null>(null)

  const secretsQuery = useQuery({
    queryKey: ['secrets'],
    queryFn: api.listSecrets,
  })

  const save = useMutation({
    mutationFn: (input: SecretForm) =>
      api.saveSecret(input.key.trim(), {
        value: input.value,
        description: input.description.trim(),
      }),
    onSuccess: ({ secret }) => {
      toast.success(t('secrets.toast.saved'), { description: secret.key })
      setDialogOpen(false)
      setEditing(null)
      void queryClient.invalidateQueries({ queryKey: ['secrets'] })
    },
    onError: error => toast.error(t('secrets.toast.saveFailed'), { description: errorText(error) }),
  })

  const remove = useMutation({
    mutationFn: (key: string) => api.deleteSecret(key),
    onSuccess: () => {
      toast.success(t('secrets.toast.deleted'))
      void queryClient.invalidateQueries({ queryKey: ['secrets'] })
    },
    onError: error => toast.error(t('secrets.toast.deleteFailed'), { description: errorText(error) }),
  })

  const secrets = secretsQuery.data?.secrets ?? []

  return (
    <Panel>
      <PanelHead
        title={t('secrets.list.title')}
        subtitle={
          secrets.length > 0
            ? t('secrets.list.subtitleCount', { count: secrets.length })
            : t('secrets.list.subtitle')
        }
        actions={
          <>
            <button
              type="button"
              className="btn btn-sm btn-primary"
              onClick={() => {
                setEditing(null)
                setDialogOpen(true)
              }}
            >
              <IconPlus size={15} stroke={1.8} /> {t('secrets.actions.create')}
            </button>
            <button
              type="button"
              className="btn btn-sm btn-ghost"
              title={t('secrets.actions.refresh')}
              onClick={() => void secretsQuery.refetch()}
            >
              <IconRefresh size={15} stroke={1.8} />
            </button>
          </>
        }
      />

      {secretsQuery.isPending ? (
        <div className="p-5">
          <TableSkeleton rows={3} />
        </div>
      ) : secretsQuery.isError ? (
        <div className="p-5">
          <EmptyState
            icon="!"
            title={t('secrets.loadFailed')}
            hint={errorText(secretsQuery.error)}
            action={
              <button type="button" className="btn btn-sm" onClick={() => void secretsQuery.refetch()}>
                {t('secrets.retry')}
              </button>
            }
          />
        </div>
      ) : secrets.length === 0 ? (
        <div className="p-5">
          <EmptyState
            icon="⌘"
            title={t('secrets.emptyTitle')}
            hint={t('secrets.emptyHint')}
            action={
              <button
                type="button"
                className="btn btn-sm btn-primary"
                onClick={() => {
                  setEditing(null)
                  setDialogOpen(true)
                }}
              >
                {t('secrets.createFirst')}
              </button>
            }
          />
        </div>
      ) : (
        <div className="overflow-x-auto">
          <table className="gs-table">
            <thead>
              <tr>
                <th>{t('secrets.col.name')}</th>
                <th>{t('secrets.col.description')}</th>
                <th>{t('secrets.col.updatedAt')}</th>
                <th>{t('secrets.col.status')}</th>
                <th className="cell-actions">{t('secrets.col.actions')}</th>
              </tr>
            </thead>
            <tbody>
              {secrets.map(secret => (
                <tr
                  key={secret.key}
                  className="is-clickable"
                  title={t('secrets.rowTitle')}
                  onClick={() => {
                    setEditing(secret)
                    setDialogOpen(true)
                  }}
                >
                  <td>
                    <span className="flex items-center gap-1.5 font-mono text-xs">
                      <IconKey size={14} stroke={1.7} className="text-subtle" />
                      {secret.key}
                    </span>
                  </td>
                  <td className="text-muted-fg">{secret.description || '—'}</td>
                  <td className="text-muted-fg">{formatDateTime(secret.updated_at)}</td>
                  <td>
                    <span className="badge badge-good">{t('secrets.status.configured')}</span>
                  </td>
                  <td className="cell-actions" onClick={event => event.stopPropagation()}>
                    <div className="flex items-center justify-end gap-1">
                      <button
                        type="button"
                        className="btn btn-xs btn-ghost"
                        title={t('secrets.copyRefHint')}
                        onClick={() => void copyText(`{{env "${secret.key}"}}`)}
                      >
                        <IconCopy size={13} stroke={1.8} /> {t('secrets.copyRef')}
                      </button>
                      <button
                        type="button"
                        className="btn btn-xs btn-ghost"
                        onClick={() => {
                          setEditing(secret)
                          setDialogOpen(true)
                        }}
                      >
                        {t('secrets.updateValue')}
                      </button>
                      <button
                        type="button"
                        className="btn btn-xs btn-ghost"
                        onClick={async () => {
                          const ok = await confirm({
                            title: t('secrets.delete.title'),
                            message: t('secrets.delete.message', { key: secret.key }),
                            danger: true,
                            confirmText: t('secrets.delete.confirm'),
                          })
                          if (ok) remove.mutate(secret.key)
                        }}
                      >
                        <IconTrash size={13} stroke={1.8} /> {t('secrets.delete.action')}
                      </button>
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      <div className="border-t border-border px-5 py-3 text-xs text-muted-fg">
        {t('secrets.footnote.part1')}
        <code>{'{{env "ACCOUNT_PWD"}}'}</code>
        {t('secrets.footnote.part2')}
        <code>{'{{.Env.ACCOUNT_PWD}}'}</code>
        {t('secrets.footnote.part3')}
        <code>GO_STRESS_CONN_KEY</code>
        {t('secrets.footnote.part4')}
      </div>

      <SecretDialog
        open={dialogOpen}
        editing={editing}
        pending={save.isPending}
        onClose={() => {
          setDialogOpen(false)
          setEditing(null)
        }}
        onSubmit={input => save.mutate(input)}
      />
    </Panel>
  )
}
