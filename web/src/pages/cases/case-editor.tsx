/**
 * 用例工作台抽屉
 *
 * 宽幅全高抽屉，把「编排 / 预览 / 历史」收进同一处：
 * - 默认就是可交互的积木画布（不再是只读积木链 + 跳到独立场景页）
 * - 用例名、目录、标签在这里直接改，改动只更新元数据，不覆盖画布未保存的流程
 * - 顶栏只保留返回、信息保存与删除；预检/试跑在非编排页签出现，编排页签由画布工具条负责
 */
import { Select } from '@/components/select'
import type { ReactNode } from 'react'
import {
  IconAlertTriangle,
  IconArrowLeft,
  IconChevronLeft,
  IconChevronRight,
  IconCircleCheck,
  IconDeviceFloppy,
  IconDownload,
  IconPlayerPlay,
  IconTrash,
  IconX,
} from '@tabler/icons-react'
import clsx from 'clsx'
import { StatusBadge } from '@/components/ui'
import type { CaseItem, CaseValidation, Folder } from '@/lib/api'
import { formatBytes } from '@/lib/format'
import type { CaseDraft } from './case-shared'

export type CaseTab = 'flow' | 'preview' | 'history'

const TABS: Array<{ value: CaseTab; label: string }> = [
  { value: 'flow', label: '编排' },
  { value: 'preview', label: '预览' },
  { value: 'history', label: '历史' },
]

export function CaseEditor({
  caseItem,
  draft,
  folders,
  onChange,
  metadataDirty,
  flowDirty,
  savingMetadata,
  tab,
  onTabChange,
  validation,
  loading,
  error,
  onRetry,
  onSaveMetadata,
  onResetMetadata,
  onValidate,
  onRun,
  onDelete,
  onExportPostman,
  onExportOpenAPI,
  exporting,
  onClose,
  onConfigureSecrets,
  validating,
  prevCaseName,
  nextCaseName,
  onPrev,
  onNext,
  children,
}: {
  caseItem: CaseItem
  draft: CaseDraft
  /** 目录树：用例归属在这些目录里选，folder_id 为空表示未分组 */
  folders: Folder[]
  onChange: (patch: Partial<CaseDraft>) => void
  /** 用例信息（名称/目录/标签）相对已保存版本有改动 */
  metadataDirty: boolean
  /** 画布里有未保存的流程改动（来自内嵌场景编排） */
  flowDirty: boolean
  savingMetadata: boolean
  tab: CaseTab
  onTabChange: (tab: CaseTab) => void
  validation: CaseValidation | null
  loading: boolean
  error: string
  onRetry: () => void
  onSaveMetadata: () => void
  onResetMetadata: () => void
  onValidate: () => void
  onRun: () => void
  onDelete: () => void
  onExportPostman?: () => void
  onExportOpenAPI?: () => void
  exporting?: boolean
  onClose: () => void
  /** 预检发现缺失变量时，直接把名称带到凭证弹窗 */
  onConfigureSecrets: (keys: string[]) => void
  validating: boolean
  /** 上一个 / 下一个用例名称：为空表示到头了 */
  prevCaseName?: string
  nextCaseName?: string
  onPrev: () => void
  onNext: () => void
  children: ReactNode
}) {
  return (
    <div
      className="drawer drawer-case-workspace"
      style={{ maxWidth: 'min(1440px, 100vw)' }}
      role="dialog"
      aria-modal="true"
    >
      <div className="drawer-head">
        <div className="flex min-w-0 flex-1 items-center gap-2">
          <button
            type="button"
            className="btn btn-sm btn-ghost shrink-0"
            title="返回用例库"
            onClick={onClose}
          >
            <IconArrowLeft size={16} stroke={1.8} />
            用例库
          </button>
          <span className="flex shrink-0 items-center">
            <button
              type="button"
              className="btn btn-sm btn-ghost px-1.5"
              disabled={!prevCaseName}
              title={prevCaseName ? `上一个用例：${prevCaseName}` : '已经是第一个用例'}
              onClick={onPrev}
            >
              <IconChevronLeft size={15} stroke={1.8} />
            </button>
            <button
              type="button"
              className="btn btn-sm btn-ghost px-1.5"
              disabled={!nextCaseName}
              title={nextCaseName ? `下一个用例：${nextCaseName}` : '已经是最后一个用例'}
              onClick={onNext}
            >
              <IconChevronRight size={15} stroke={1.8} />
            </button>
          </span>
          <span className="badge badge-muted shrink-0">{caseItem.format}</span>
          <input
            className="input h-8 min-w-0 flex-1 border-transparent bg-transparent px-1 text-[15px] font-semibold hover:border-border focus:border-border focus:bg-card"
            value={draft.name}
            placeholder="用例名称"
            onChange={event => onChange({ name: event.target.value })}
          />
          {metadataDirty ? <span className="shrink-0 text-[11px] text-warning">信息未保存</span> : null}
          {flowDirty ? <span className="shrink-0 text-[11px] text-warning">流程未保存</span> : null}
        </div>
        <div className="flex shrink-0 items-center gap-1.5">
          {metadataDirty ? (
            <>
              <button
                type="button"
                className="btn btn-sm btn-ghost"
                title="撤销用例信息的修改"
                onClick={onResetMetadata}
              >
                还原信息
              </button>
              <button
                type="button"
                className="btn btn-sm btn-primary"
                disabled={savingMetadata}
                title="只保存名称、目录与标签，不改动用例正文"
                onClick={onSaveMetadata}
              >
                <IconDeviceFloppy size={14} stroke={1.8} />
                {savingMetadata ? '保存中…' : '保存信息'}
              </button>
            </>
          ) : null}
          {tab === 'flow' ? null : (
            <>
              <button
                type="button"
                className="btn btn-sm"
                disabled={validating || flowDirty}
                title={flowDirty ? '流程还有未保存修改，请先回「编排」保存版本' : '预检用例配置'}
                onClick={onValidate}
              >
                预检
              </button>
              <button
                type="button"
                className="btn btn-sm"
                disabled={flowDirty}
                title={flowDirty ? '流程还有未保存修改，请先回「编排」保存版本' : '试跑这份用例'}
                onClick={onRun}
              >
                <IconPlayerPlay size={14} stroke={1.8} /> 试跑
              </button>
            </>
          )}
          <button
            type="button"
            className="btn btn-sm"
            disabled={exporting || flowDirty || metadataDirty}
            title={
              flowDirty || metadataDirty
                ? '还有未保存的修改，保存后再导出'
                : '导出为 Postman Collection v2.1'
            }
            onClick={onExportPostman}
          >
            <IconDownload size={14} stroke={1.8} /> Postman
          </button>
          <button
            type="button"
            className="btn btn-sm"
            disabled={exporting || flowDirty || metadataDirty}
            title={
              flowDirty || metadataDirty
                ? '还有未保存的修改，保存后再导出'
                : '导出为 OpenAPI 3 YAML'
            }
            onClick={onExportOpenAPI}
          >
            <IconDownload size={14} stroke={1.8} /> OpenAPI
          </button>
          <button type="button" className="btn btn-sm btn-ghost" title="删除用例" onClick={onDelete}>
            <IconTrash size={15} stroke={1.8} />
          </button>
          <button type="button" className="btn btn-sm btn-ghost" title="关闭" onClick={onClose}>
            <IconX size={16} stroke={1.8} />
          </button>
        </div>
      </div>

      <div className="flex flex-wrap items-center gap-2 border-b border-border px-4 py-2.5">
        <label className="flex items-center gap-1.5 text-xs text-muted-fg">
          <span className="shrink-0">目录</span>
          <Select
            className="input h-8 w-40"
            value={draft.folderId}
            onChange={event => onChange({ folderId: event.target.value })}
          >
            <option value="">未分组</option>
            {folders.map(folder => (
              <option key={folder.id} value={folder.id}>
                {folder.path}
              </option>
            ))}
          </Select>
        </label>
        <label className="flex items-center gap-1.5 text-xs text-muted-fg">
          <span className="shrink-0">标签</span>
          <input
            className="input h-8 w-44"
            value={draft.tags}
            onChange={event => onChange({ tags: event.target.value })}
            placeholder="逗号分隔"
          />
        </label>
        <span className="text-[11px] text-subtle">
          {caseItem.entry} · {formatBytes(caseItem.size)}
        </span>
        <div className="segmented ml-auto">
          {TABS.map(item => (
            <button
              key={item.value}
              type="button"
              className={clsx(item.value === tab && 'is-active')}
              onClick={() => onTabChange(item.value)}
            >
              {item.label}
            </button>
          ))}
        </div>
      </div>

      <div className={clsx('drawer-body', tab === 'flow' && 'is-flow')}>
        {tab !== 'flow' && error ? (
          <div className="empty-state">
            <div className="empty-icon">!</div>
            <p className="empty-title">载入用例失败</p>
            <span className="empty-hint">{error}</span>
            <button type="button" className="btn btn-sm mt-3" onClick={onRetry}>
              重试
            </button>
          </div>
        ) : (
          children
        )}
        {tab !== 'flow' && loading ? <div className="text-sm text-muted-fg">载入用例内容…</div> : null}

        {tab !== 'flow' && validation ? (
          <div className="rounded-[10px] border border-border bg-background p-3 text-sm">
            <div className="flex flex-wrap items-center gap-2">
              {validation.ok ? (
                <StatusBadge tone="good">
                  <IconCircleCheck size={13} stroke={1.8} /> 预检通过
                </StatusBadge>
              ) : (
                <StatusBadge tone="bad">
                  <IconAlertTriangle size={13} stroke={1.8} /> 预检未通过
                </StatusBadge>
              )}
              {validation.protocol ? <span className="text-muted-fg">{validation.protocol}</span> : null}
              {validation.target ? <code className="text-xs">{validation.target}</code> : null}
              {validation.concurrency ? <span className="text-muted-fg">并发 {validation.concurrency}</span> : null}
              {validation.duration_seconds ? (
                <span className="text-muted-fg">时长 {validation.duration_seconds}s</span>
              ) : null}
              {validation.requests ? <span className="text-muted-fg">请求数 {validation.requests}</span> : null}
              {validation.api_count ? <span className="text-muted-fg">接口 {validation.api_count}</span> : null}
              {validation.has_script ? (
                <span className="text-muted-fg">脚本 {validation.script_engine || ''}</span>
              ) : null}
            </div>
            {validation.error ? (
              <pre className="mt-2 whitespace-pre-wrap break-all text-xs text-danger">{validation.error}</pre>
            ) : null}
            {validation.provided_env?.length ? (
              <p className="mt-2 flex items-start gap-1.5 text-xs text-success">
                <IconCircleCheck size={14} stroke={1.8} className="mt-0.5 shrink-0" />
                已由凭证库提供：{validation.provided_env.join('、')}
              </p>
            ) : null}
            {validation.missing_env?.length ? (
              <div className="mt-2 flex flex-wrap items-center gap-2 text-xs text-warning">
                <IconAlertTriangle size={14} stroke={1.8} className="shrink-0" />
                <span>缺少凭证：{validation.missing_env.join('、')}，下发后实际取值可能为空</span>
                <button
                  type="button"
                  className="btn btn-xs"
                  onClick={() => onConfigureSecrets(validation.missing_env ?? [])}
                >
                  立即配置
                </button>
              </div>
            ) : null}
          </div>
        ) : null}
      </div>
    </div>
  )
}
