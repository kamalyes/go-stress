/**
 * 用例工作台抽屉
 *
 * 宽幅全高抽屉，把「编排 / 接口调试 / 预览 / 历史」收进同一处：
 * - 默认就是可交互的积木画布（不再是只读积木链 + 跳到独立场景页）
 * - 用例名、目录、标签在这里直接改，改动只更新元数据，不覆盖画布未保存的流程
 * - 顶栏只保留返回、信息保存与删除；预检/试跑在非编排页签出现，编排页签由画布工具条负责
 */
import { Select } from '@/components/select'
import { useEffect, type ReactNode } from 'react'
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
import { useI18n } from '@/lib/i18n'
import type { CaseDraft } from './case-shared'

export type CaseTab = 'flow' | 'apis' | 'preview' | 'history'

const TABS: Array<{ value: CaseTab; labelKey: string }> = [
  { value: 'flow', labelKey: 'cases.editor.tab.flow' },
  { value: 'apis', labelKey: 'cases.debug.title' },
  { value: 'preview', labelKey: 'cases.editor.tab.preview' },
  { value: 'history', labelKey: 'cases.editor.tab.history' },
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
  const { t } = useI18n()
  // Cmd/Ctrl + S 同时保存用例信息；画布里的快捷键负责保存流程，两者可一起生效
  useEffect(() => {
    const onKeyDown = (event: KeyboardEvent) => {
      if (!(event.metaKey || event.ctrlKey) || event.key.toLowerCase() !== 's') return
      if (!metadataDirty || savingMetadata) return
      event.preventDefault()
      onSaveMetadata()
    }
    window.addEventListener('keydown', onKeyDown)
    return () => window.removeEventListener('keydown', onKeyDown)
  }, [metadataDirty, savingMetadata, onSaveMetadata])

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
            title={t('cases.editor.backToLibrary')}
            onClick={onClose}
          >
            <IconArrowLeft size={16} stroke={1.8} />
            {t('cases.editor.backLabel')}
          </button>
          <span className="flex shrink-0 items-center">
            <button
              type="button"
              className="btn btn-sm btn-ghost px-1.5"
              disabled={!prevCaseName}
              title={prevCaseName ? t('cases.editor.prevCase', { name: prevCaseName }) : t('cases.editor.firstCase')}
              onClick={onPrev}
            >
              <IconChevronLeft size={15} stroke={1.8} />
            </button>
            <button
              type="button"
              className="btn btn-sm btn-ghost px-1.5"
              disabled={!nextCaseName}
              title={nextCaseName ? t('cases.editor.nextCase', { name: nextCaseName }) : t('cases.editor.lastCase')}
              onClick={onNext}
            >
              <IconChevronRight size={15} stroke={1.8} />
            </button>
          </span>
          <span className="badge badge-muted shrink-0">{caseItem.format}</span>
          <input
            className="input h-8 min-w-0 flex-1 border-transparent bg-transparent px-1 text-[15px] font-semibold hover:border-border focus:border-border focus:bg-card"
            value={draft.name}
            placeholder={t('cases.editor.namePlaceholder')}
            onChange={event => onChange({ name: event.target.value })}
          />
          {metadataDirty ? <span className="shrink-0 text-[11px] text-warning">{t('cases.editor.metaUnsaved')}</span> : null}
          {flowDirty ? <span className="shrink-0 text-[11px] text-warning">{t('cases.editor.flowUnsaved')}</span> : null}
        </div>
        <div className="flex shrink-0 items-center gap-1.5">
          {metadataDirty ? (
            <>
              <button
                type="button"
                className="btn btn-sm btn-ghost"
                title={t('cases.editor.resetMetaTitle')}
                onClick={onResetMetadata}
              >
                {t('cases.editor.resetMeta')}
              </button>
              <button
                type="button"
                className="btn btn-sm btn-primary"
                disabled={savingMetadata}
                title={t('cases.editor.saveMetaTitle')}
                onClick={onSaveMetadata}
              >
                <IconDeviceFloppy size={14} stroke={1.8} />
                {savingMetadata ? t('cases.editor.saving') : t('cases.editor.saveMeta')}
              </button>
            </>
          ) : null}
          {tab === 'flow' ? null : (
            <>
              <button
                type="button"
                className="btn btn-sm"
                disabled={validating || flowDirty}
                title={flowDirty ? t('cases.editor.validateTitleBlocked') : t('cases.editor.validateTitle')}
                onClick={onValidate}
              >
                {t('cases.editor.validate')}
              </button>
              <button
                type="button"
                className="btn btn-sm"
                disabled={flowDirty}
                title={flowDirty ? t('cases.editor.validateTitleBlocked') : t('cases.editor.runTitle')}
                onClick={onRun}
              >
                <IconPlayerPlay size={14} stroke={1.8} /> {t('cases.editor.run')}
              </button>
            </>
          )}
          <button
            type="button"
            className="btn btn-sm"
            disabled={exporting || flowDirty || metadataDirty}
            title={
              flowDirty || metadataDirty
                ? t('cases.editor.exportBlocked')
                : t('cases.editor.exportPostman')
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
                ? t('cases.editor.exportBlocked')
                : t('cases.editor.exportOpenApi')
            }
            onClick={onExportOpenAPI}
          >
            <IconDownload size={14} stroke={1.8} /> OpenAPI
          </button>
          <button type="button" className="btn btn-sm btn-ghost" title={t('cases.editor.deleteTitle')} onClick={onDelete}>
            <IconTrash size={15} stroke={1.8} />
          </button>
          <button type="button" className="btn btn-sm btn-ghost" title={t('cases.common.close')} onClick={onClose}>
            <IconX size={16} stroke={1.8} />
          </button>
        </div>
      </div>

      <div className="flex flex-wrap items-center gap-2 border-b border-border px-4 py-2.5">
        <label className="flex items-center gap-1.5 text-xs text-muted-fg">
          <span className="shrink-0">{t('cases.editor.folder')}</span>
          <Select
            className="input h-8 w-40"
            value={draft.folderId}
            onChange={event => onChange({ folderId: event.target.value })}
          >
            <option value="">{t('cases.editor.ungrouped')}</option>
            {folders.map(folder => (
              <option key={folder.id} value={folder.id}>
                {folder.path}
              </option>
            ))}
          </Select>
        </label>
        <label className="flex items-center gap-1.5 text-xs text-muted-fg">
          <span className="shrink-0">{t('cases.editor.tags')}</span>
          <input
            className="input h-8 w-44"
            value={draft.tags}
            onChange={event => onChange({ tags: event.target.value })}
            placeholder={t('cases.editor.tagsPlaceholder')}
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
              {t(item.labelKey)}
            </button>
          ))}
        </div>
      </div>

      <div className={clsx('drawer-body', tab === 'flow' && 'is-flow')}>
        {tab !== 'flow' && error ? (
          <div className="empty-state">
            <div className="empty-icon">!</div>
            <p className="empty-title">{t('cases.editor.loadFailed')}</p>
            <span className="empty-hint">{error}</span>
            <button type="button" className="btn btn-sm mt-3" onClick={onRetry}>
              {t('cases.common.retry')}
            </button>
          </div>
        ) : (
          children
        )}
        {tab !== 'flow' && loading ? <div className="text-sm text-muted-fg">{t('cases.editor.loading')}</div> : null}

        {tab !== 'flow' && validation ? (
          <div className="rounded-[10px] border border-border bg-background p-3 text-sm">
            <div className="flex flex-wrap items-center gap-2">
              {validation.ok ? (
                <StatusBadge tone="good">
                  <IconCircleCheck size={13} stroke={1.8} /> {t('cases.editor.validPassed')}
                </StatusBadge>
              ) : (
                <StatusBadge tone="bad">
                  <IconAlertTriangle size={13} stroke={1.8} /> {t('cases.editor.validFailed')}
                </StatusBadge>
              )}
              {validation.protocol ? <span className="text-muted-fg">{validation.protocol}</span> : null}
              {validation.target ? <code className="text-xs">{validation.target}</code> : null}
              {validation.concurrency ? <span className="text-muted-fg">{t('cases.editor.concurrency', { count: validation.concurrency })}</span> : null}
              {validation.duration_seconds ? (
                <span className="text-muted-fg">{t('cases.editor.duration', { value: validation.duration_seconds })}</span>
              ) : null}
              {validation.requests ? <span className="text-muted-fg">{t('cases.editor.requests', { count: validation.requests })}</span> : null}
              {validation.api_count ? <span className="text-muted-fg">{t('cases.editor.apis', { count: validation.api_count })}</span> : null}
              {validation.has_script ? (
                <span className="text-muted-fg">{t('cases.editor.script', { engine: validation.script_engine || '' })}</span>
              ) : null}
            </div>
            {validation.error ? (
              <pre className="mt-2 whitespace-pre-wrap break-all text-xs text-danger">{validation.error}</pre>
            ) : null}
            {validation.provided_env?.length ? (
              <p className="mt-2 flex items-start gap-1.5 text-xs text-success">
                <IconCircleCheck size={14} stroke={1.8} className="mt-0.5 shrink-0" />
                {t('cases.editor.providedEnv', { names: validation.provided_env.join(t('cases.common.listSeparator')) })}
              </p>
            ) : null}
            {validation.missing_env?.length ? (
              <div className="mt-2 flex flex-wrap items-center gap-2 text-xs text-warning">
                <IconAlertTriangle size={14} stroke={1.8} className="shrink-0" />
                <span>{t('cases.editor.missingEnv', { names: validation.missing_env.join(t('cases.common.listSeparator')) })}</span>
                <button
                  type="button"
                  className="btn btn-xs"
                  onClick={() => onConfigureSecrets(validation.missing_env ?? [])}
                >
                  {t('cases.editor.configureNow')}
                </button>
              </div>
            ) : null}
          </div>
        ) : null}
      </div>
    </div>
  )
}
