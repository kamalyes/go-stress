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
        title={editing ? `编辑环境：${editing.name}` : '新建环境'}
        subtitle="集中维护一个部署的地址、公共请求头、变量与凭证映射"
        width={880}
        onClose={onClose}
        footer={
          <div className="ml-auto flex items-center gap-2">
            <button type="button" className="btn btn-sm" onClick={onClose}>
              取消
            </button>
            <button
              type="button"
              className="btn btn-sm btn-primary"
              disabled={!canSave}
              onClick={() => onSubmit(name, form)}
            >
              {pending ? '保存中…' : '保存环境'}
            </button>
          </div>
        }
      >
        <div className="flex flex-col gap-4">
        <div className="grid gap-3 md:grid-cols-2">
          <Field label="环境名称" required hint={nameTaken ? '同名环境已存在，请换一个名字' : '数字、字母、中文均可；用例里通过 environment 引用'}>
            <input
              className="input"
              value={form.name}
              disabled={Boolean(editing)}
              onChange={event => patch({ name: event.target.value })}
              placeholder="例如 staging / 预发环境"
              autoFocus={!editing}
            />
          </Field>
          <Field label="说明" hint="可选，写清楚这个环境给谁用">
            <input
              className="input"
              value={form.description}
              onChange={event => patch({ description: event.target.value })}
              placeholder="例如 预发环境，数据每天凌晨同步"
            />
          </Field>
        </div>

        <Field
          label="基础地址 Host"
          hint={hostInvalid ? '需以 http:// 或 https:// 开头，或写成变量模板' : '选中该环境后替换配置级 host，结尾斜杠会自动去掉；支持 {{randomString 8}} 等函数'}
        >
          <TemplateInput
            className="input font-mono text-xs"
            value={form.host}
            onChange={host => patch({ host })}
            placeholder="https://staging.example.com 或 https://{{randomString 6}}.example.com"
            mono
          />
        </Field>

        <div className="grid gap-4 lg:grid-cols-2">
          <div className="flex flex-col gap-2">
            <div className="flex items-center justify-between">
              <span className="text-xs font-semibold">公共请求头</span>
              <span className="text-[11px] text-subtle">随环境合并到所有接口，值支持函数</span>
            </div>
            <KVTable
              rows={form.headers}
              onChange={headers => patch({ headers })}
              withDescription={false}
              keyPlaceholder="Header 名，如 X-Tenant"
              valuePlaceholder="Header 值，如 {{randomString 8}}"
              emptyHint="暂无公共请求头"
              templateValues
              variables={variableNames}
            />
          </div>

          <div className="flex flex-col gap-2">
            <div className="flex items-center justify-between gap-2">
              <span className="text-xs font-semibold">环境变量</span>
              <span className="text-[11px] text-subtle">
                在 URL / Header / Body 用 {'{{.变量名}}'} 引用，值支持函数
              </span>
            </div>
            <KVTable
              rows={form.variables}
              onChange={variables => patch({ variables })}
              withDescription={false}
              keyPlaceholder="变量名，如 region"
              valuePlaceholder="值，如 {{randomInt 1 100}} / sh"
              emptyHint="暂无环境变量"
              templateValues
              variables={variableNames}
            />
          </div>

          <div className="flex flex-col gap-2 lg:col-span-2">
            <div className="flex items-center justify-between">
              <span className="text-xs font-semibold">凭证映射</span>
              <span className="text-[11px] text-subtle">
                变量名 → 凭证库里的键，构建任务时替换成实际值
              </span>
            </div>
            <KVTable
              rows={form.secrets}
              onChange={secrets => patch({ secrets })}
              withDescription={false}
              keyPlaceholder="变量名，如 password"
              valuePlaceholder="凭证库键，如 DEMO_PWD"
              emptyHint="需要密码 / 令牌时在这里映射到凭证库"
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
      toast.success(`环境已保存：${data.environment?.name ?? ''}`)
      setDialogOpen(false)
      setEditing(null)
      void queryClient.invalidateQueries({ queryKey: ['environments'] })
    },
    onError: error => toast.error('保存失败', { description: errorText(error) }),
  })

  const remove = useMutation({
    mutationFn: (name: string) => api.deleteEnvironment(name),
    onSuccess: () => {
      toast.success('环境已删除')
      void queryClient.invalidateQueries({ queryKey: ['environments'] })
    },
    onError: error => toast.error('删除失败', { description: errorText(error) }),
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
        title="环境配置"
        subtitle={
          environments.length > 0
            ? `${environments.length} 个环境 · 用例里写 environment: 环境名即可复用`
            : '集中维护 host / 公共请求头 / 环境变量 / 凭证映射，换部署只换环境名'
        }
        actions={
          <>
            <button
              type="button"
              className="btn btn-sm btn-ghost"
              title="查看可用的模板函数与变量写法"
              onClick={() => setPaletteOpen(true)}
            >
              <IconBook size={15} stroke={1.8} /> 函数手册
            </button>
            <button type="button" className="btn btn-sm btn-primary" onClick={openCreate}>
              <IconPlus size={15} stroke={1.8} /> 新建环境
            </button>
            <button
              type="button"
              className="btn btn-sm btn-ghost"
              title="刷新"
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
            title="加载环境配置失败"
            hint={errorText(environmentsQuery.error)}
            action={
              <button
                type="button"
                className="btn btn-sm"
                onClick={() => void environmentsQuery.refetch()}
              >
                重试
              </button>
            }
          />
        </div>
      ) : environments.length === 0 ? (
        <div className="p-5">
          <EmptyState
            icon="🌐"
            title="还没有环境配置"
            hint="把 staging / prod 的地址与变量配在这里，用例里只写 environment: staging，不用每个用例重复抄环境段"
            action={
              <button type="button" className="btn btn-sm btn-primary" onClick={openCreate}>
                新建第一个环境
              </button>
            }
          />
        </div>
      ) : (
        <div className="overflow-x-auto">
          <table className="gs-table">
            <thead>
              <tr>
                <th>环境</th>
                <th>基础地址</th>
                <th>配置</th>
                <th>说明</th>
                <th>更新时间</th>
                <th className="cell-actions">操作</th>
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
                        <span className="badge">请求头 {countOf(item.headers)}</span>
                      ) : null}
                      {countOf(item.variables) > 0 ? (
                        <span className="badge">变量 {countOf(item.variables)}</span>
                      ) : null}
                      {countOf(item.secrets) > 0 ? (
                        <span className="badge badge-info">凭证 {countOf(item.secrets)}</span>
                      ) : null}
                      {countOf(item.headers) + countOf(item.variables) + countOf(item.secrets) ===
                      0 ? (
                        <span className="text-xs text-subtle">仅地址</span>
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
                        <IconPencil size={13} stroke={1.8} /> 编辑
                      </button>
                      <button
                        type="button"
                        className="btn btn-xs btn-ghost"
                        onClick={async () => {
                          const ok = await confirm({
                            title: '删除环境',
                            message: `删除「${item.name}」后，引用它的用例在加载时会提示环境不存在`,
                            danger: true,
                            confirmText: '删除',
                          })
                          if (ok) remove.mutate(item.name)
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

      <div className="border-t border-border px-5 py-3 text-xs leading-relaxed text-muted-fg">
        用法：配置里写 <code>environment: staging</code>（或在积木「流程设置 → 数据与环境」里设为默认环境），
        配置内没声明 <code>environments</code> 段时会自动套用这里的全局环境；Host / 请求头 / 环境变量的值
        都支持模板函数（如 <code>{'{{randomInt 1 100}}'}</code>），与用例静态变量一样在加载时求值；
        凭证映射填写凭证库里的键，Master 构建任务时再替换成实际值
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
