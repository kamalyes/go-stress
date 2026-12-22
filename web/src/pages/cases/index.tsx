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
  IconTerminal2,
  IconWorld,
} from '@tabler/icons-react'
import clsx from 'clsx'
import { useConfirm } from '@/components/confirm'
import { ImportMenu } from '@/components/import-menu'
import { Panel, PanelHead, SearchInput } from '@/components/ui'
import { api, errorText, type CaseItem, type Folder } from '@/lib/api'
import { downloadTextFile } from '@/lib/download'
import { toast } from 'sonner'
import { folderScopeIds } from '@/lib/folder-tree'
import { CaseEditor, type CaseTab } from './case-editor'
import { CaseHistory } from './case-history'
import { CasePreview } from './case-preview'
import { CaseRuns } from './case-runs'
import { CaseTable } from './case-table'
import { CaseTree } from './case-tree'
import { CaseScenarioView } from './case-scenario'
import { NewCaseDialog } from '@/components/new-case-dialog'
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
  const lib = useCaseLibrary()
  const navigate = useNavigate()
  const confirm = useConfirm()
  const [searchParams, setSearchParams] = useSearchParams()

  // 目录搜索与用例搜索分开：树里搜目录、表格里搜用例，互不干扰
  const [folderKeyword, setFolderKeyword] = useState('')
  const [caseKeyword, setCaseKeyword] = useState('')
  const [tab, setTab] = useState<CaseTab>('flow')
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

  // 打开用例工作台：默认落在可交互的积木编排页签
  const openCase = (caseId: string) => {
    setTab('flow')
    setFlowDirty(false)
    lib.selectCase(caseId)
    lib.refresh()
  }

  // 切换用例时回到编排页签，并清掉上一份用例的流程脏状态
  useEffect(() => {
    setTab('flow')
    setFlowDirty(false)
  }, [lib.selectedId])

  // 支持从计划 / 任务 / 调试页带 caseId 直达积木工作台：/cases?caseId=xxx
  const routeCaseId = searchParams.get('caseId') ?? ''
  useEffect(() => {
    if (!routeCaseId) return
    setTab('flow')
    setFlowDirty(false)
    lib.selectCase(routeCaseId)
    if (lib.cases.length === 0) lib.refresh()
    setSearchParams({}, { replace: true })
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [routeCaseId, setSearchParams])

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
        title: '放弃未保存的修改',
        message: '当前用例还有未保存的改动，切换后会丢失，确定继续吗？',
        confirmText: '切换用例',
        danger: true,
      })
      if (!ok) return
    }
    setTab('flow')
    setFlowDirty(false)
    lib.selectCase(target.id)
  }

  const handleDelete = async (item: CaseItem) => {
    const ok = await confirm({
      title: '删除用例',
      message: `确定删除「${item.name}」？版本历史会一并删除；工作区不再被其他用例引用时也会清理`,
      danger: true,
      confirmText: '删除',
    })
    if (ok) lib.remove.mutate(item.id)
  }

  const handleBatchDelete = async (ids: string[]) => {
    const ok = await confirm({
      title: '批量删除用例',
      message: `确定删除选中的 ${ids.length} 个用例？版本历史会一并删除；失败项会在提示里给出原因`,
      danger: true,
      confirmText: '删除',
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
      toast.success(`已导出 ${result.api_count ?? 0} 个接口`, {
        description: format === 'postman' ? 'Postman Collection v2.1' : 'OpenAPI 3 YAML',
      })
    } catch (error) {
      toast.error('导出失败', { description: errorText(error) })
    } finally {
      setExporting(false)
    }
  }

  const handleDeleteFolder = async (folder: Folder) => {
    const ok = await confirm({
      title: '删除目录',
      message: (
        <>
          目录 <strong>{folder.path}</strong> 会被删除。只有空目录能删，
          底下还有子目录、用例或计划时会提示先搬走
        </>
      ),
      confirmText: '删除',
      danger: true,
    })
    if (ok) lib.removeFolder.mutate(folder.id)
  }

  // 关闭工作台：有未保存的流程或信息改动时先确认
  const closeDrawer = async () => {
    if (flowDirty || metadataDirty) {
      const ok = await confirm({
        title: '放弃未保存的修改',
        message:
          flowDirty && metadataDirty
            ? '当前用例的流程和用例信息都还没保存，关闭后这些改动会丢失'
            : flowDirty
              ? '当前用例的积木流程还没保存，关闭后这些改动会丢失'
              : '当前用例的名字、目录或标签还没保存，关闭后这些改动会丢失',
        confirmText: '放弃修改',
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
      ? '目录服务暂时不可用：请检查 Master 是否正常运行或存储目录是否可写'
      : undefined

  return (
    <Panel className="flex h-[calc(100dvh-13rem)] min-h-[560px] flex-col">
      <PanelHead
        title="用例库"
        subtitle={
          folderUnavailable
            ? `${lib.cases.length} 个用例 · 点任意用例进入积木工作台，编排 / 预览 / 历史在一处完成`
            : lib.cases.length > 0
              ? `${lib.cases.length} 个用例 · ${lib.folders.length} 个目录 · 点击任意用例进入积木工作台`
              : '上传 zip、导入 Git 仓库，或把跑过的任务转成用例'
        }
        actions={
          <>
            <button type="button" className="btn btn-sm btn-ghost" onClick={() => setSnapshotOpen(true)}>
              <IconClock size={15} stroke={1.8} /> 快照
            </button>
            <button type="button" className="btn btn-sm btn-ghost" title="刷新" onClick={lib.refresh}>
              <IconRefresh size={15} stroke={1.8} />
            </button>
          </>
        }
      />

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
                    全部用例（{lib.cases.length}）
                  </button>
                  <button
                    type="button"
                    className={clsx(lib.folderSelection === '' && 'is-active')}
                    onClick={() => lib.selectFolder('')}
                  >
                    未分组（{ungroupedCount}）
                  </button>
                </div>
              ) : null}
              <button
                type="button"
                className="btn btn-sm btn-primary"
                onClick={() => setNewCaseOpen(true)}
              >
                <IconPlus size={15} stroke={1.8} /> 新建用例
              </button>
              {/* 后端所有导入能力收进分组菜单：入库 / 录制转换 / 持续同步 */}
              <ImportMenu
                groups={[
                  {
                    label: '导入到用例库',
                    items: [
                      {
                        key: 'zip',
                        label: '上传 ZIP 包',
                        description: '扫描压缩包里的 YAML / JSON 配置并批量入库',
                        icon: IconFileImport,
                        badge: 'ZIP',
                        tone: 'primary',
                        action: () => setZipOpen(true),
                      },
                      {
                        key: 'git',
                        label: '从 Git 仓库导入',
                        description: '按仓库地址、分支与目录拉取用例配置',
                        icon: IconGitBranch,
                        badge: 'Git',
                        tone: 'good',
                        action: () => setGitOpen(true),
                      },
                      {
                        key: 'swagger',
                        label: 'Swagger / OpenAPI 导入用例',
                        description: '上传文件或填地址，解析勾选接口、排顺序、改变量后生成用例，可开启定时同步',
                        icon: IconSend,
                        tone: 'info',
                        action: () => setSwaggerOpen(true),
                      },
                      {
                        key: 'postman',
                        label: 'Postman Collection 导入用例',
                        description: '上传集合 JSON 或填地址，按文件夹归类生成一份新用例',
                        icon: IconSend,
                        tone: 'info',
                        action: () => setPostmanOpen(true),
                      },
                      {
                        key: 'from-run',
                        label: '从运行记录生成',
                        description: '把跑过的任务配置转成可复用的用例',
                        icon: IconHistory,
                        tone: 'warn',
                        action: () => setFromRunOpen(true),
                      },
                    ],
                  },
                  {
                    label: '录制与转换工具',
                    items: [
                      {
                        key: 'har',
                        label: 'HAR 抓包导入',
                        description: '解析 .har、选择请求并自动识别可替换变量',
                        icon: IconWorld,
                        action: () => navigate('/har'),
                      },
                      {
                        key: 'jmx',
                        label: 'JMeter .jmx 转换',
                        description: '上传脚本转成任务配置，并列出未能映射的元素',
                        icon: IconTerminal2,
                        action: () => navigate('/jmx'),
                      },
                      {
                        key: 'record',
                        label: '流量录制',
                        description: '本地代理录制真实请求，HTTPS 可经 CA 解密',
                        icon: IconActivity,
                        action: () => navigate('/record'),
                      },
                    ],
                  },
                  {
                    label: '持续同步',
                    items: [
                      {
                        key: 'schedule',
                        label: 'Swagger 定时同步',
                        description: '查看已有同步任务、立即拉取或新建定时任务',
                        icon: IconClock,
                        badge: '定时',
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
                  清除筛选
                </button>
              ) : null}
              <div className="ml-auto w-64 max-sm:w-full">
                <SearchInput value={caseKeyword} onChange={setCaseKeyword} placeholder="搜索用例名 / 标签 / 入口" />
              </div>
            </div>

            <CaseTable
              cases={filtered}
              folders={lib.folders}
              selectedId={lib.selectedId}
              loading={lib.casesQuery.isPending}
              emptyHint={
                lib.cases.length === 0
                  ? '用例保存在 Master 的用例库；点「新建用例」或导入一个 zip 包开始'
                  : '当前目录下没有匹配的用例，换个目录或清空搜索试试'
              }
              onOpen={item => {
                setTab('flow')
                lib.selectCase(item.id)
              }}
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
            onTabChange={setTab}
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
    </Panel>
  )
}
