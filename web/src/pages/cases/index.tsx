/**
 * 用例库页面
 *
 * 两段式而不是三套视图：左侧目录树（无数据库时自动隐藏）+ 右侧用例表格；
 * 点任意用例直接打开宽幅工作台（编排 / 预览 / 历史在同一处完成），不再拆成弹窗 + 独立场景页。
 */
import { useCallback, useEffect, useMemo, useState } from 'react'
import { useNavigate, useSearchParams } from 'react-router'
import {
  IconActivity,
  IconClock,
  IconFileImport,
  IconGitBranch,
  IconHistory,
  IconPlus,
  IconRefresh,
  IconSend,
  IconSparkles,
  IconTerminal2,
  IconWorld,
} from '@tabler/icons-react'
import clsx from 'clsx'
import { useConfirm } from '@/components/confirm'
import { ImportMenu } from '@/components/import-menu'
import { Panel, SearchInput, StarterCards } from '@/components/ui'
import { api, errorText, type CaseItem, type Folder } from '@/lib/api'
import { downloadTextFile } from '@/lib/download'
import { toast } from 'sonner'
import { folderScopeIds } from '@/lib/folder-tree'
import { useI18n } from '@/lib/i18n'
import { CaseApis } from './case-apis'
import { CaseEditor, type CaseTab } from './case-editor'
import { CaseHistory } from './case-history'
import { CasePreview } from './case-preview'
import { CaseRuns } from './case-runs'
import { CaseTable } from './case-table'
import { CaseTree } from './case-tree'
import { CaseScenarioView } from './case-scenario'
import { NewCaseDialog } from '@/components/new-case-dialog'
import { HARImportDrawer } from '@/pages/task/har-import'
import { JMXImportDrawer } from '@/pages/task/jmx-import'
import { RecordDrawer } from '@/pages/task/record'
import { CaseSnapshotDialog } from './case-snapshots'
import {
  FromRunDialog,
  GitImportDialog,
  PostmanImportDialog,
  RunCaseDialog,
  SecretPromptDialog,
  SwaggerImportDialog,
  SwaggerScheduleDialog,
  ZipImportDialog,
} from './case-dialogs'
import type { CaseRunOptions } from './case-shared'
import { useCaseLibrary } from './hooks/use-case-library'

export function CaseLibraryPage() {
  const navigate = useNavigate()
  const confirm = useConfirm()
  const { t } = useI18n()
  const [searchParams, setSearchParams] = useSearchParams()

  // 工作台选中项和页签由地址栏驱动，刷新、分享和从调试页返回都能恢复。
  const caseId = searchParams.get('caseId') || null
  const requestedTab = searchParams.get('tab')
  const tab: CaseTab = requestedTab === 'apis' || requestedTab === 'preview' || requestedTab === 'history'
    ? requestedTab : 'flow'
  const showCase = (id: string | null, nextTab: CaseTab = 'flow') => {
    const next = new URLSearchParams(searchParams)
    if (id) next.set('caseId', id)
    else next.delete('caseId')
    if (id && nextTab !== 'flow') next.set('tab', nextTab)
    else next.delete('tab')
    setSearchParams(next, { replace: true })
  }
  const lib = useCaseLibrary(caseId, showCase)

  // 目录搜索与用例搜索分开：树里搜目录、表格里搜用例，互不干扰
  const [folderKeyword, setFolderKeyword] = useState('')
  const [caseKeyword, setCaseKeyword] = useState('')
  // 内嵌画布是否有未保存的流程改动
  const [flowDirty, setFlowDirty] = useState(false)
  const onFlowDirtyChange = useCallback((dirty: boolean) => setFlowDirty(dirty), [])

  const [zipOpen, setZipOpen] = useState(false)
  const [gitOpen, setGitOpen] = useState(false)
  const [runOpen, setRunOpen] = useState(false)
  // 本次试跑只压某个接口；undefined 表示整份用例
  const [runApiName, setRunApiName] = useState<string | undefined>(undefined)
  const [fromRunOpen, setFromRunOpen] = useState(false)
  // Swagger / OpenAPI 导入：文件、文档地址与定时同步都在这一个弹窗里
  const [swaggerOpen, setSwaggerOpen] = useState(false)
  // Postman Collection 导入
  const [postmanOpen, setPostmanOpen] = useState(false)
  // 当前用例导出中
  const [exporting, setExporting] = useState(false)
  // Swagger 定时同步管理：列表、立即同步、新建与删除
  const [scheduleOpen, setScheduleOpen] = useState(false)
  // 新建用例弹窗：空白起步或直接从接口定义生成
  const [newCaseOpen, setNewCaseOpen] = useState(false)
  // 整库快照：写操作前由 Master 自动留存，这里只负责查看与回滚
  const [snapshotOpen, setSnapshotOpen] = useState(false)
  // 预检缺失的凭证名；非空时打开配置弹窗
  const [secretKeys, setSecretKeys] = useState<string[] | null>(null)
  // 录制与转换工具统一用抽屉打开，避免离开用例库
  const [harOpen, setHarOpen] = useState(false)
  const [harInitialText, setHarInitialText] = useState('')
  const [jmxOpen, setJmxOpen] = useState(false)
  const [recordOpen, setRecordOpen] = useState(false)

  // 打开用例工作台：默认落在可交互的积木编排页签
  const openCase = (caseId: string) => {
    setFlowDirty(false)
    lib.selectCase(caseId)
    lib.refresh()
  }

  // 切换用例时清掉上一份用例的流程脏状态
  useEffect(() => {
    setFlowDirty(false)
  }, [lib.selectedId])

  // 支持从快捷入口带 import=swagger 直接打开统一的 Swagger / OpenAPI 导入弹窗
  const routeImport = searchParams.get('import') ?? ''
  useEffect(() => {
    if (routeImport !== 'swagger' && routeImport !== 'postman') return
    if (routeImport === 'swagger') setSwaggerOpen(true)
    if (routeImport === 'postman') setPostmanOpen(true)
    setSearchParams(
      prev => {
        const next = new URLSearchParams(prev)
        next.delete('import')
        return next
      },
      { replace: true },
    )
  }, [routeImport, setSearchParams])

  // 支持 /cases?tool=har|jmx|record 直接打开对应工具抽屉
  const routeTool = searchParams.get('tool') ?? ''
  useEffect(() => {
    if (routeTool !== 'har' && routeTool !== 'jmx' && routeTool !== 'record') return
    if (routeTool === 'har') setHarOpen(true)
    if (routeTool === 'jmx') setJmxOpen(true)
    if (routeTool === 'record') setRecordOpen(true)
    setSearchParams(
      prev => {
        const next = new URLSearchParams(prev)
        next.delete('tool')
        return next
      },
      { replace: true },
    )
  }, [routeTool, setSearchParams])

  const selected = lib.selected

  // 用例信息（名称/目录/标签）是否有改动：单独保存，不影响画布里的流程草稿
  const metadataDirty = useMemo(() => {
    if (!selected) return false
    return (
      lib.draft.name !== selected.name ||
      lib.draft.folder !== (selected.folder ?? '') ||
      lib.draft.folderId !== (selected.folder_id ?? '') ||
      lib.draft.tags !== (selected.tags ?? []).join(', ')
    )
  }, [lib.draft, selected])

  // 当前目录范围：选中父目录时把子目录的用例一起带上，再按关键字过滤
  const filtered = useMemo(() => {
    const scope =
      lib.folderSelection === null
        ? null
        : lib.folderSelection === ''
          ? ''
          : folderScopeIds(lib.folders, lib.folderSelection)
    const query = caseKeyword.trim().toLowerCase()
    return lib.cases.filter(item => {
      if (scope === '') {
        if (item.folder_id) return false
      } else if (scope instanceof Set) {
        if (!item.folder_id || !scope.has(item.folder_id)) return false
      }
      if (!query) return true
      return [item.name, item.folder, item.entry, ...(item.tags ?? [])]
        .join(' ')
        .toLowerCase()
        .includes(query)
    })
  }, [lib.cases, lib.folders, lib.folderSelection, caseKeyword])

  const ungroupedCount = useMemo(
    () => lib.cases.filter(item => !item.folder_id).length,
    [lib.cases],
  )

  // 工作台里切换上一个 / 下一个用例：按当前筛选结果、更新时间倒序排列
  const orderedCases = useMemo(() => {
    const base = filtered.length > 0 && filtered.some(item => item.id === lib.selectedId) ? filtered : lib.cases
    return [...base].sort((left, right) => {
      const leftAt = new Date(left.updated_at || left.created_at).getTime()
      const rightAt = new Date(right.updated_at || right.created_at).getTime()
      return rightAt - leftAt
    })
  }, [filtered, lib.cases, lib.selectedId])
  const selectedIndex = selected ? orderedCases.findIndex(item => item.id === selected.id) : -1
  const prevCase = selectedIndex > 0 ? orderedCases[selectedIndex - 1] : undefined
  const nextCase =
    selectedIndex >= 0 && selectedIndex < orderedCases.length - 1
      ? orderedCases[selectedIndex + 1]
      : undefined

  const switchCase = async (target?: CaseItem) => {
    if (!target) return
    if (flowDirty || metadataDirty) {
      const ok = await confirm({
        title: t('cases.list.confirmDiscardTitle'),
        message: t('cases.list.confirmSwitchMessage'),
        confirmText: t('cases.list.confirmSwitchButton'),
        danger: true,
      })
      if (!ok) return
    }
    setFlowDirty(false)
    lib.selectCase(target.id)
  }

  const handleDelete = async (item: CaseItem) => {
    const ok = await confirm({
      title: t('cases.editor.deleteTitle'),
      message: t('cases.list.confirmDeleteMessage', { name: item.name }),
      danger: true,
      confirmText: t('cases.common.delete'),
    })
    if (ok) lib.remove.mutate(item.id)
  }

  const handleBatchDelete = async (ids: string[]) => {
    const ok = await confirm({
      title: t('cases.list.confirmBatchDeleteTitle'),
      message: t('cases.list.confirmBatchDeleteMessage', { count: ids.length }),
      danger: true,
      confirmText: t('cases.common.delete'),
    })
    if (ok) lib.batchDelete.mutate(ids)
  }

  const handleBatchMove = (ids: string[], folderId: string) => {
    lib.batchMove.mutate({ ids, folderId })
  }

  const handleRun = (options: CaseRunOptions) => {
    lib.run.mutate(
      { ...options, api_name: runApiName },
      {
        onSuccess: result => {
          setRunOpen(false)
          navigate(`/tasks/${result.task_id}`)
        },
      },
    )
  }

  const handleExport = async (item: CaseItem, format: 'postman' | 'openapi') => {
    setExporting(true)
    try {
      const result =
        format === 'postman'
          ? await api.exportPostman({ case_id: item.id, title: item.name })
          : await api.exportOpenAPI({ case_id: item.id, title: item.name, format: 'yaml' })
      downloadTextFile(
        result.filename || `${item.name}.${format === 'postman' ? 'postman_collection.json' : 'openapi.yaml'}`,
        result.content ?? '',
        format === 'postman' ? 'application/json' : 'application/yaml',
      )
      toast.success(t('cases.list.exportedToast', { count: result.api_count ?? 0 }), {
        description: format === 'postman' ? 'Postman Collection v2.1' : 'OpenAPI 3 YAML',
      })
    } catch (error) {
      toast.error(t('cases.list.exportFailed'), { description: errorText(error) })
    } finally {
      setExporting(false)
    }
  }

  const handleDeleteFolder = async (folder: Folder) => {
    const ok = await confirm({
      title: t('cases.tree.deleteFolder'),
      message: (
        <>
          {t('cases.list.deleteFolderMsgBefore')} <strong>{folder.path}</strong> {t('cases.list.deleteFolderMsgAfter')}
        </>
      ),
      confirmText: t('cases.common.delete'),
      danger: true,
    })
    if (ok) lib.removeFolder.mutate(folder.id)
  }

  // 关闭工作台：有未保存的流程或信息改动时先确认
  const closeDrawer = async () => {
    if (flowDirty || metadataDirty) {
      const ok = await confirm({
        title: t('cases.list.confirmDiscardTitle'),
        message:
          flowDirty && metadataDirty
            ? t('cases.list.confirmCloseFlowAndMeta')
            : flowDirty
              ? t('cases.list.confirmCloseFlow')
              : t('cases.list.confirmCloseMeta'),
        confirmText: t('cases.list.confirmDiscardButton'),
        danger: true,
      })
      if (!ok) return
    }
    lib.selectCase(null)
    setFlowDirty(false)
  }

  // 目录树依赖 PostgreSQL：没接数据库时收起侧栏，用例仍可在宽屏表格里直接使用
  const folderDatabase = lib.foldersQuery.data?.database ?? false
  const folderUnavailable =
    lib.foldersQuery.isError || (lib.foldersQuery.isSuccess && !folderDatabase)
      ? t('cases.list.folderUnavailable')
      : undefined

  return (
    // 页头已有标题与说明，面板不再重复一条标题栏：计数、快照与刷新并进工具条
    <Panel className="flex h-[calc(100dvh-13rem)] min-h-[560px] flex-col">

      {caseId && !selected && lib.detailQuery.isError ? (
        <div role="alert" className="flex flex-wrap items-center gap-2 p-3 text-sm text-danger">
          {t('cases.editor.loadFailed')} · {errorText(lib.detailQuery.error)}
          <button type="button" className="btn btn-sm" onClick={() => void lib.detailQuery.refetch()}>
            {t('cases.common.retry')}
          </button>
          <button type="button" className="btn btn-sm" onClick={() => showCase(null)}>
            {t('cases.common.close')}
          </button>
        </div>
      ) : null}
      <div className="flex min-h-0 flex-1 max-lg:flex-col">
          {folderUnavailable ? null : (
            <CaseTree
              folders={lib.folders}
              cases={lib.cases}
              keyword={folderKeyword}
              onKeywordChange={setFolderKeyword}
              selectedFolder={lib.folderSelection}
              onSelectFolder={lib.selectFolder}
              loading={lib.foldersQuery.isPending}
              error={lib.foldersQuery.isError ? errorText(lib.foldersQuery.error) : ''}
              onRetry={() => void lib.foldersQuery.refetch()}
              unavailable={folderUnavailable}
              onCreateFolder={(parentId, name) => lib.createFolder.mutateAsync({ parentId, name })}
              onRenameFolder={(id, name) => lib.renameFolder.mutateAsync({ id, name })}
              onDeleteFolder={folder => void handleDeleteFolder(folder)}
            />
          )}

          <div className="flex min-h-0 min-w-0 flex-1 flex-col">
            {/* 工具条：主操作在左、搜索在右，和 MeterSphere 的列表页一致 */}
            <div className="flex flex-wrap items-center gap-2 border-b border-border px-4 py-2.5">
              {folderUnavailable ? (
                <div className="segmented">
                  <button
                    type="button"
                    className={clsx(lib.folderSelection === null && 'is-active')}
                    onClick={() => lib.selectFolder(null)}
                  >
                    {t('cases.list.allCases', { count: lib.cases.length })}
                  </button>
                  <button
                    type="button"
                    className={clsx(lib.folderSelection === '' && 'is-active')}
                    onClick={() => lib.selectFolder('')}
                  >
                    {t('cases.list.ungrouped', { count: ungroupedCount })}
                  </button>
                </div>
              ) : null}
              <button
                type="button"
                className="btn btn-sm btn-primary"
                onClick={() => setNewCaseOpen(true)}
              >
                <IconPlus size={15} stroke={1.8} /> {t('cases.list.newCase')}
              </button>
              {/* 后端所有导入能力收进分组菜单：入库 / 录制转换 / 持续同步 */}
              <ImportMenu
                groups={[
                  {
                    label: t('cases.list.importGroup.library'),
                    items: [
                      {
                        key: 'zip',
                        label: t('cases.list.import.zip'),
                        description: t('cases.list.import.zipDesc'),
                        icon: IconFileImport,
                        badge: 'ZIP',
                        tone: 'primary',
                        action: () => setZipOpen(true),
                      },
                      {
                        key: 'git',
                        label: t('cases.list.import.git'),
                        description: t('cases.list.import.gitDesc'),
                        icon: IconGitBranch,
                        badge: 'Git',
                        tone: 'good',
                        action: () => setGitOpen(true),
                      },
                      {
                        key: 'swagger',
                        label: t('cases.list.import.swagger'),
                        description: t('cases.list.import.swaggerDesc'),
                        icon: IconSend,
                        tone: 'info',
                        action: () => setSwaggerOpen(true),
                      },
                      {
                        key: 'postman',
                        label: t('cases.list.import.postman'),
                        description: t('cases.list.import.postmanDesc'),
                        icon: IconSend,
                        tone: 'info',
                        action: () => setPostmanOpen(true),
                      },
                      {
                        key: 'from-run',
                        label: t('cases.list.import.fromRun'),
                        description: t('cases.list.import.fromRunDesc'),
                        icon: IconHistory,
                        tone: 'warn',
                        action: () => setFromRunOpen(true),
                      },
                    ],
                  },
                  {
                    label: t('cases.list.importGroup.tools'),
                    items: [
                      {
                        key: 'har',
                        label: t('cases.list.import.har'),
                        description: t('cases.list.import.harDesc'),
                        icon: IconWorld,
                        action: () => setHarOpen(true),
                      },
                      {
                        key: 'jmx',
                        label: t('cases.list.import.jmx'),
                        description: t('cases.list.import.jmxDesc'),
                        icon: IconTerminal2,
                        action: () => setJmxOpen(true),
                      },
                      {
                        key: 'record',
                        label: t('cases.list.import.record'),
                        description: t('cases.list.import.recordDesc'),
                        icon: IconActivity,
                        action: () => setRecordOpen(true),
                      },
                    ],
                  },
                  {
                    label: t('cases.list.importGroup.schedule'),
                    items: [
                      {
                        key: 'schedule',
                        label: t('cases.list.import.schedule'),
                        description: t('cases.list.import.scheduleDesc'),
                        icon: IconClock,
                        badge: t('cases.list.import.scheduleBadge'),
                        tone: 'info',
                        action: () => setScheduleOpen(true),
                      },
                    ],
                  },
                ]}
              />
              {folderUnavailable && lib.folderSelection !== null ? (
                <button
                  type="button"
                  className="btn btn-xs btn-ghost"
                  onClick={() => lib.selectFolder(null)}
                >
                  {t('cases.list.clearFilter')}
                </button>
              ) : null}
              <div className="ml-auto flex items-center gap-1.5 max-sm:w-full">
                <span className="mr-1 text-xs text-subtle">{t('cases.list.count', { count: filtered.length })}</span>
                <button type="button" className="btn btn-sm btn-ghost" title={t('cases.list.snapshots')} onClick={() => setSnapshotOpen(true)}>
                  <IconClock size={15} stroke={1.8} />
                </button>
                <button type="button" className="btn btn-sm btn-ghost" title={t('cases.common.refresh')} onClick={lib.refresh}>
                  <IconRefresh size={15} stroke={1.8} />
                </button>
                <div className="w-64 max-sm:flex-1">
                  <SearchInput value={caseKeyword} onChange={setCaseKeyword} placeholder={t('cases.list.searchPlaceholder')} />
                </div>
              </div>
            </div>

            <CaseTable
              cases={filtered}
              folders={lib.folders}
              selectedId={lib.selectedId}
              loading={lib.casesQuery.isPending}
              emptyHint={
                lib.cases.length === 0
                  ? t('cases.list.emptyHintAll')
                  : t('cases.list.emptyHintFiltered')
              }
              emptyActions={
                lib.cases.length === 0 ? (
                  <StarterCards
                    items={[
                      {
                        key: 'new',
                        primary: true,
                        title: t('cases.list.starter.new'),
                        description: t('cases.list.starter.newDesc'),
                        icon: <IconPlus size={16} stroke={1.8} />,
                        onClick: () => setNewCaseOpen(true),
                      },
                      {
                        key: 'swagger',
                        title: t('cases.list.starter.swagger'),
                        description: t('cases.list.starter.swaggerDesc'),
                        icon: <IconSend size={16} stroke={1.8} />,
                        onClick: () => setSwaggerOpen(true),
                      },
                      {
                        key: 'har',
                        title: t('cases.list.starter.har'),
                        description: t('cases.list.starter.harDesc'),
                        icon: <IconWorld size={16} stroke={1.8} />,
                        onClick: () => setHarOpen(true),
                      },
                      {
                        key: 'postman',
                        title: t('cases.list.starter.postman'),
                        description: t('cases.list.starter.postmanDesc'),
                        icon: <IconFileImport size={16} stroke={1.8} />,
                        onClick: () => setPostmanOpen(true),
                      },
                      {
                        key: 'ai',
                        title: t('cases.list.starter.ai'),
                        description: t('cases.list.starter.aiDesc'),
                        icon: <IconSparkles size={16} stroke={1.8} />,
                        onClick: () =>
                          navigate(
                            '/assistant?ask=' +
                              encodeURIComponent(t('cases.list.aiPrompt')),
                          ),
                      },
                    ]}
                  />
                ) : undefined
              }
              onOpen={item => lib.selectCase(item.id)}
              onDelete={item => void handleDelete(item)}
              onBatchDelete={ids => void handleBatchDelete(ids)}
              onBatchMove={handleBatchMove}
            />
          </div>
        </div>

      {/* 用例工作台：宽幅全高抽屉，默认就是可交互积木画布 */}
      {selected ? (
        <div
          className="drawer-mask"
          onClick={event => {
            if (event.target === event.currentTarget) void closeDrawer()
          }}
        >
          <CaseEditor
            caseItem={selected}
            draft={lib.draft}
            folders={lib.folders}
            onChange={lib.updateDraft}
            metadataDirty={metadataDirty}
            flowDirty={flowDirty}
            savingMetadata={lib.saveMeta.isPending}
            tab={tab}
            onTabChange={next => showCase(selected.id, next)}
            validation={lib.validation}
            loading={lib.detailQuery.isPending}
            error={lib.detailQuery.isError ? errorText(lib.detailQuery.error) : ''}
            onRetry={() => void lib.detailQuery.refetch()}
            onSaveMetadata={() => lib.saveMeta.mutate()}
            onResetMetadata={() => {
              lib.updateDraft({
                name: selected.name,
                folder: selected.folder ?? '',
                folderId: selected.folder_id ?? '',
                tags: (selected.tags ?? []).join(', '),
              })
            }}
            onValidate={() => lib.validate.mutate()}
            onRun={() => {
              setRunApiName(undefined)
              setRunOpen(true)
            }}
            onDelete={() => void handleDelete(selected)}
            onExportPostman={() => void handleExport(selected, 'postman')}
            onExportOpenAPI={() => void handleExport(selected, 'openapi')}
            exporting={exporting}
            onClose={() => void closeDrawer()}
            onConfigureSecrets={setSecretKeys}
            validating={lib.validate.isPending}
            prevCaseName={prevCase?.name}
            nextCaseName={nextCase?.name}
            onPrev={() => void switchCase(prevCase)}
            onNext={() => void switchCase(nextCase)}
          >
            {/* 画布常驻挂载：切到预览/历史再切回来，未保存的积木改动不会丢 */}
            <div className={clsx('flex min-h-0 flex-1 flex-col', tab !== 'flow' && 'hidden')}>
              <CaseScenarioView
                key={selected.id}
                cases={lib.cases}
                initialCaseId={selected.id}
                locked
                onDirtyChange={onFlowDirtyChange}
              />
            </div>
            {tab === 'apis' ? (
              <CaseApis
                key={selected.id}
                caseId={selected.id}
                dirty={flowDirty || metadataDirty}
                onOpenScenario={() => showCase(selected.id)}
                onRunApi={name => {
                  setRunApiName(name)
                  setRunOpen(true)
                }}
              />
            ) : null}
            {tab === 'preview' ? (
              <CasePreview caseId={selected.id} dirty={flowDirty || metadataDirty} />
            ) : null}
            {tab === 'history' ? (
              <div className="flex flex-col gap-5">
                <CaseHistory caseId={selected.id} />
                <CaseRuns caseId={selected.id} />
              </div>
            ) : null}
          </CaseEditor>
        </div>
      ) : null}

      {selected ? (
        <RunCaseDialog
          open={runOpen}
          caseName={selected.name}
          apiName={runApiName}
          pending={lib.run.isPending}
          onClose={() => setRunOpen(false)}
          onSubmit={handleRun}
        />
      ) : null}

      <ZipImportDialog
        open={zipOpen}
        pending={lib.importZip.isPending}
        onClose={() => setZipOpen(false)}
        onSubmit={input => lib.importZip.mutate(input, { onSuccess: () => setZipOpen(false) })}
      />
      <GitImportDialog
        open={gitOpen}
        pending={lib.importGit.isPending}
        onClose={() => setGitOpen(false)}
        onSubmit={input => lib.importGit.mutate(input, { onSuccess: () => setGitOpen(false) })}
      />
      <FromRunDialog
        open={fromRunOpen}
        pending={lib.fromRun.isPending}
        onClose={() => setFromRunOpen(false)}
        onSubmit={taskId => lib.fromRun.mutate(taskId, { onSuccess: () => setFromRunOpen(false) })}
      />
      <PostmanImportDialog
        open={postmanOpen}
        purpose="case"
        folders={lib.folders}
        pending={lib.importPostman.isPending}
        onClose={() => setPostmanOpen(false)}
        onSubmit={input =>
          lib.importPostman.mutate(input, {
            onSuccess: result => {
              setPostmanOpen(false)
              if (result.case) openCase(result.case.id)
            },
          })
        }
      />
      <SwaggerImportDialog
        open={swaggerOpen}
        purpose="case"
        folders={lib.folders}
        pending={lib.importSwagger.isPending}
        onClose={() => setSwaggerOpen(false)}
        onSubmit={input =>
          lib.importSwagger.mutate(input, {
            onSuccess: result => {
              setSwaggerOpen(false)
              if (result.case) openCase(result.case.id)
            },
          })
        }
      />
      <SwaggerScheduleDialog
        open={scheduleOpen}
        cases={lib.cases}
        onClose={() => setScheduleOpen(false)}
      />
      <SecretPromptDialog
        open={secretKeys !== null}
        keys={secretKeys ?? []}
        pending={lib.saveSecrets.isPending}
        onClose={() => setSecretKeys(null)}
        onSubmit={values => lib.saveSecrets.mutate(values, { onSuccess: () => setSecretKeys(null) })}
      />
      <CaseSnapshotDialog open={snapshotOpen} onClose={() => setSnapshotOpen(false)} />
      {/* 新建用例：弹窗里可以选接口定义直接生成能跑的用例 */}
      {newCaseOpen ? (
        <NewCaseDialog
          onClose={() => setNewCaseOpen(false)}
          onCreated={caseId => openCase(caseId)}
        />
      ) : null}
      <HARImportDrawer
        open={harOpen}
        initialHarText={harInitialText}
        onClose={() => {
          setHarOpen(false)
          setHarInitialText('')
        }}
      />
      <JMXImportDrawer open={jmxOpen} onClose={() => setJmxOpen(false)} />
      <RecordDrawer
        open={recordOpen}
        onClose={() => setRecordOpen(false)}
        onExportHAR={har => {
          setRecordOpen(false)
          setHarInitialText(har)
          setHarOpen(true)
        }}
      />
    </Panel>
  )
}
