/**
 * 凭证库
 *
 * 用例里写 `{{env "ACCOUNT_PWD"}}` 或 `{{.Env.ACCOUNT_PWD}}` 的引用，
 * 在这里配一次即可；Master 构建任务时替换成实际值，Slave 不需要环境变量
 * 列表只展示元数据，值加密落盘、不回传明文
 */
import { useEffect, useState } from 'react'
import { useMutation, useQuery, useQueryClient } from '@tanstack/react-query'
import { IconKey, IconPlus, IconRefresh, IconTrash } from '@tabler/icons-react'
import { toast } from 'sonner'
import { useConfirm } from '@/components/confirm'
import { Drawer } from '@/components/drawer'
import { EmptyState, Panel, PanelHead, TableSkeleton } from '@/components/ui'
import { api, errorText, type SecretMeta } from '@/lib/api'
import { formatDateTime } from '@/lib/format'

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
      title={editing ? '更新凭证' : '新增凭证'}
      subtitle={editing ? editing.key : '值加密落盘，界面不回传明文'}
      onClose={onClose}
      footer={
        <>
          <button type="button" className="btn btn-sm" onClick={onClose}>
            取消
          </button>
          <button
            type="button"
            className="btn btn-sm btn-primary"
            disabled={pending || !keyValid || !form.value.trim()}
            onClick={() => onSubmit(form)}
          >
            {pending ? '保存中…' : '保存'}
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
          placeholder="名称，如 LINMI_STRESS_ACCOUNT"
          autoFocus={!editing}
        />
        {form.key && !keyValid ? (
          <span className="text-xs text-danger">只支持字母、数字与下划线，且不能以数字开头</span>
        ) : null}
        <textarea
          className="input min-h-[96px] font-mono text-xs"
          value={form.value}
          onChange={event => setForm(previous => ({ ...previous, value: event.target.value }))}
          placeholder={editing ? '输入新值（保存会覆盖旧值）' : '凭证值，例如密码或访问令牌'}
          spellCheck={false}
          autoFocus={Boolean(editing)}
        />
        <input
          className="input"
          value={form.description}
          onChange={event => setForm(previous => ({ ...previous, description: event.target.value }))}
          placeholder="说明（可选），如：测试环境登录密码"
        />
        <p className="text-xs text-muted-fg">
          值使用 AES-GCM 加密后写入 Master 的 cases/secrets.json（权限 0600），列表与接口都不会回传明文
        </p>
      </div>
    </Drawer>
  )
}

export function SecretsPage() {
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
      toast.success('凭证已保存', { description: secret.key })
      setDialogOpen(false)
      setEditing(null)
      void queryClient.invalidateQueries({ queryKey: ['secrets'] })
    },
    onError: error => toast.error('保存失败', { description: errorText(error) }),
  })

  const remove = useMutation({
    mutationFn: (key: string) => api.deleteSecret(key),
    onSuccess: () => {
      toast.success('凭证已删除')
      void queryClient.invalidateQueries({ queryKey: ['secrets'] })
    },
    onError: error => toast.error('删除失败', { description: errorText(error) }),
  })

  const secrets = secretsQuery.data?.secrets ?? []

  return (
    <Panel>
      <PanelHead
        title="凭证库"
        subtitle={
          secrets.length > 0
            ? `${secrets.length} 个凭证 · 构建任务时替换 {{env "X"}} / {{.Env.X}}`
            : '用例里的账号、密码、令牌在这里配一次，Slave 无需环境变量'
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
              <IconPlus size={15} stroke={1.8} /> 新增凭证
            </button>
            <button
              type="button"
              className="btn btn-sm btn-ghost"
              title="刷新"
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
            title="加载凭证失败"
            hint={errorText(secretsQuery.error)}
            action={
              <button type="button" className="btn btn-sm" onClick={() => void secretsQuery.refetch()}>
                重试
              </button>
            }
          />
        </div>
      ) : secrets.length === 0 ? (
        <div className="p-5">
          <EmptyState
            icon="⌘"
            title="还没有凭证"
            hint='用例里写 {{env "ACCOUNT_PWD"}} 后，在这里配置实际值；预检会提示缺哪些凭证'
            action={
              <button
                type="button"
                className="btn btn-sm btn-primary"
                onClick={() => {
                  setEditing(null)
                  setDialogOpen(true)
                }}
              >
                新增第一个凭证
              </button>
            }
          />
        </div>
      ) : (
        <div className="overflow-x-auto">
          <table className="gs-table">
            <thead>
              <tr>
                <th>名称</th>
                <th>说明</th>
                <th>更新时间</th>
                <th>状态</th>
                <th className="cell-actions">操作</th>
              </tr>
            </thead>
            <tbody>
              {secrets.map(secret => (
                <tr
                  key={secret.key}
                  className="is-clickable"
                  title="点击更新凭证值"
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
                    <span className="badge badge-good">已配置</span>
                  </td>
                  <td className="cell-actions" onClick={event => event.stopPropagation()}>
                    <div className="flex items-center justify-end gap-1">
                      <button
                        type="button"
                        className="btn btn-xs btn-ghost"
                        onClick={() => {
                          setEditing(secret)
                          setDialogOpen(true)
                        }}
                      >
                        更新值
                      </button>
                      <button
                        type="button"
                        className="btn btn-xs btn-ghost"
                        onClick={async () => {
                          const ok = await confirm({
                            title: '删除凭证',
                            message: `删除「${secret.key}」后，引用它的用例在预检时会重新提示缺失`,
                            danger: true,
                            confirmText: '删除',
                          })
                          if (ok) remove.mutate(secret.key)
                        }}
                      >
                        <IconTrash size={13} stroke={1.8} /> 删除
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
        用法：用例配置里写 <code>{'{{env "ACCOUNT_PWD"}}'}</code> 或 <code>{'{{.Env.ACCOUNT_PWD}}'}</code>，
        Master 在构建任务时替换为这里配置的值并随任务下发；加密密钥与连接信息共用
        <code>GO_STRESS_CONN_KEY</code>，更换密钥后需要重新填写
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
