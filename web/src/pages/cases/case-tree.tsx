/**
 * 用例目录树
 *
 * 对齐 MeterSphere 的左栏：只有模块树，节点右侧是用例计数（悬停换成操作按钮），
 * 支持建子目录 / 改名 / 删除、整树展开收起。用例列表放在右侧表格里，
 * 点击目录只改变右侧的筛选范围，不再把列表挤在树下面
 */
import { useEffect, useMemo, useRef, useState } from 'react'
import {
  IconChevronDown,
  IconChevronRight,
  IconFolder,
  IconFolderOpen,
  IconFolderPlus,
  IconPencil,
  IconPlus,
  IconTrash,
} from '@tabler/icons-react'
import clsx from 'clsx'
import { RowMenu } from '@/components/row-menu'
import { SearchInput } from '@/components/ui'
import type { CaseItem, Folder } from '@/lib/api'
import { buildFolderTree, filterFolderTree, type FolderNode } from '@/lib/folder-tree'
import { useI18n, translate } from '@/lib/i18n'

/** 用例计数按目录累加：own 是直接挂载数，total 含子目录 */
type CaseFolderNode = Omit<FolderNode, 'children'> & {
  children: CaseFolderNode[]
  own: number
  total: number
}

/** selectedFolder：null 表示全部用例，空串表示未分组，其余为目录 ID */
export type CaseFolderSelection = string | null

interface CaseTreeProps {
  folders: Folder[]
  /** 只用于统计每个目录的条目数（用例或接口定义） */
  cases: Array<{ folder_id?: string }>
  /** 条目称呼：用例库用「用例」，接口定义用「接口」 */
  itemLabel?: string
  keyword: string
  onKeywordChange: (value: string) => void
  selectedFolder: CaseFolderSelection
  onSelectFolder: (id: CaseFolderSelection) => void
  loading: boolean
  error: string
  onRetry: () => void
  /** 目录树不可用（未配置 PostgreSQL）时的提示 */
  unavailable?: string
  onCreateFolder: (parentId: string, name: string) => Promise<unknown> | void
  onRenameFolder: (id: string, name: string) => Promise<unknown> | void
  onDeleteFolder: (folder: Folder) => void
}

export function CaseTree({
  folders,
  cases,
  itemLabel = translate('cases.tree.itemCase'),
  keyword,
  onKeywordChange,
  selectedFolder,
  onSelectFolder,
  loading,
  error,
  onRetry,
  unavailable,
  onCreateFolder,
  onRenameFolder,
  onDeleteFolder,
}: CaseTreeProps) {
  const { t } = useI18n()
  const [expanded, setExpanded] = useState<Set<string>>(new Set())
  const [creatingParent, setCreatingParent] = useState<string | undefined>(undefined)
  const [draftName, setDraftName] = useState('')
  const [renamingId, setRenamingId] = useState<string | null>(null)
  const [renameValue, setRenameValue] = useState('')
  const createInputRef = useRef<HTMLInputElement>(null)

  const searching = keyword.trim().length > 0
  const ungroupedCount = useMemo(() => cases.filter(item => !item.folder_id).length, [cases])

  // 用例数：先按目录统计直接挂载数，再从叶子往根累加出含子目录的总数
  const tree = useMemo(() => {
    const own = new Map<string, number>()
    for (const item of cases) {
      if (item.folder_id) own.set(item.folder_id, (own.get(item.folder_id) ?? 0) + 1)
    }
    const accumulate = (nodes: FolderNode[]): CaseFolderNode[] =>
      nodes.map(node => {
        const children = accumulate(node.children)
        const direct = own.get(node.id) ?? 0
        return {
          ...node,
          children,
          own: direct,
          total: direct + children.reduce((sum, child) => sum + child.total, 0),
        }
      })
    return accumulate(buildFolderTree(folders))
  }, [folders, cases])

  const visibleTree = useMemo(() => filterFolderTree(tree, keyword), [tree, keyword])
  const anyExpanded = expanded.size > 0

  useEffect(() => {
    if (creatingParent !== undefined) createInputRef.current?.focus()
  }, [creatingParent])

  const toggle = (id: string) => {
    setExpanded(previous => {
      const next = new Set(previous)
      if (next.has(id)) next.delete(id)
      else next.add(id)
      return next
    })
  }

  const expandAll = () => {
    const ids = new Set<string>()
    const walk = (list: CaseFolderNode[]) => {
      for (const node of list) {
        if (node.children.length > 0) ids.add(node.id)
        walk(node.children)
      }
    }
    walk(tree)
    setExpanded(ids)
  }

  const collapseAll = () => setExpanded(new Set())

  const startCreate = (parentId: string) => {
    setCreatingParent(parentId)
    setDraftName('')
    if (parentId) setExpanded(previous => new Set(previous).add(parentId))
  }

  const submitCreate = async () => {
    const name = draftName.trim()
    const parentId = creatingParent
    if (parentId === undefined) return
    if (!name) {
      setCreatingParent(undefined)
      return
    }
    await onCreateFolder(parentId, name)
    setCreatingParent(undefined)
    setDraftName('')
  }

  const submitRename = async () => {
    if (!renamingId) return
    const name = renameValue.trim()
    const id = renamingId
    setRenamingId(null)
    setRenameValue('')
    if (!name) return
    await onRenameFolder(id, name)
  }

  const renderCreateInput = (parentId: string) => (
    <div className="flex items-center gap-1 px-2 py-1">
      <IconFolder size={14} stroke={1.7} className="shrink-0 text-subtle" />
      <input
        ref={createInputRef}
        className="input h-7 min-w-0 flex-1 px-1.5 text-xs"
        value={draftName}
        placeholder={parentId ? t('cases.tree.subfolderName') : t('cases.tree.folderName')}
        onChange={event => setDraftName(event.target.value)}
        onKeyDown={event => {
          if (event.key === 'Enter') void submitCreate()
          if (event.key === 'Escape') setCreatingParent(undefined)
        }}
        onBlur={() => void submitCreate()}
      />
    </div>
  )

  const renderNode = (node: CaseFolderNode, depth: number): React.ReactNode => {
    const hasChildren = node.children.length > 0
    const open = searching || expanded.has(node.id)
    const active = selectedFolder === node.id
    return (
      <div key={node.id}>
        <div
          className={clsx(
            'group flex h-8 cursor-pointer items-center gap-1 rounded-md pr-1 text-[13px] transition',
            active
              ? 'bg-[color:var(--primary-soft)] font-medium text-[color:var(--primary)]'
              : 'text-muted-fg hover:bg-muted',
          )}
          style={{ paddingLeft: 4 + depth * 14 }}
          onClick={() => onSelectFolder(node.id)}
          title={node.path}
        >
          {hasChildren ? (
            <button
              type="button"
              className="grid h-4 w-4 shrink-0 place-items-center rounded text-subtle hover:bg-border/60"
              onClick={event => {
                event.stopPropagation()
                toggle(node.id)
              }}
              aria-label={open ? t('cases.tree.collapse') : t('cases.tree.expand')}
            >
              {open ? <IconChevronDown size={12} /> : <IconChevronRight size={12} />}
            </button>
          ) : (
            <span className="h-4 w-4 shrink-0" />
          )}
          {open && hasChildren ? (
            <IconFolderOpen size={14} stroke={1.7} className="shrink-0" />
          ) : (
            <IconFolder size={14} stroke={1.7} className="shrink-0" />
          )}
          {renamingId === node.id ? (
            <input
              autoFocus
              className="input h-6 min-w-0 flex-1 px-1 text-xs"
              value={renameValue}
              onChange={event => setRenameValue(event.target.value)}
              onClick={event => event.stopPropagation()}
              onKeyDown={event => {
                if (event.key === 'Enter') void submitRename()
                if (event.key === 'Escape') setRenamingId(null)
              }}
              onBlur={() => void submitRename()}
            />
          ) : (
            <span className="truncate">{node.name}</span>
          )}
          <span className="ml-auto shrink-0 text-[11px] tabular-nums text-subtle group-hover:hidden">
            {node.total}
          </span>
          <div
            className="ml-auto hidden shrink-0 items-center gap-0.5 group-hover:flex"
            onClick={event => event.stopPropagation()}
          >
            <button
              type="button"
              className="grid h-5 w-5 place-items-center rounded text-subtle hover:bg-border/60 hover:text-foreground"
              title={t('cases.tree.newSubfolder')}
              onClick={() => startCreate(node.id)}
            >
              <IconPlus size={12} />
            </button>
            <RowMenu
              title={t('cases.tree.folderActions')}
              width={150}
              items={[
                {
                  label: t('cases.tree.newSubfolder'),
                  icon: <IconFolderPlus size={13} stroke={1.9} />,
                  onSelect: () => startCreate(node.id),
                },
                {
                  label: t('cases.tree.rename'),
                  icon: <IconPencil size={13} stroke={1.9} />,
                  onSelect: () => {
                    setRenamingId(node.id)
                    setRenameValue(node.name)
                  },
                },
                {
                  label: t('cases.tree.deleteFolder'),
                  icon: <IconTrash size={13} stroke={1.9} />,
                  danger: true,
                  onSelect: () => onDeleteFolder(node),
                },
              ]}
            />
          </div>
        </div>
        {open && hasChildren ? (
          <div>{node.children.map(child => renderNode(child, depth + 1))}</div>
        ) : null}
        {open && creatingParent === node.id ? renderCreateInput(node.id) : null}
      </div>
    )
  }

  return (
    <aside className="flex w-[260px] shrink-0 flex-col border-r border-border bg-card max-lg:w-full max-lg:border-b max-lg:border-r-0">
      <div className="flex items-center gap-1.5 border-b border-border px-3 py-2.5">
        <SearchInput
          className="tree-search"
          value={keyword}
          onChange={onKeywordChange}
          placeholder={t('cases.tree.searchPlaceholder')}
        />
        <button
          type="button"
          className="btn btn-xs btn-ghost shrink-0"
          title={anyExpanded ? t('cases.tree.collapseAll') : t('cases.tree.expandAll')}
          onClick={anyExpanded ? collapseAll : expandAll}
        >
          {anyExpanded ? <IconChevronRight size={14} /> : <IconChevronDown size={14} />}
        </button>
        <button
          type="button"
          className="btn btn-xs shrink-0"
          title={t('cases.tree.newRootFolder')}
          disabled={Boolean(unavailable)}
          onClick={() => startCreate('')}
        >
          <IconFolderPlus size={14} stroke={1.8} /> {t('cases.tree.new')}
        </button>
      </div>

      <div className="min-h-0 flex-1 overflow-y-auto p-2">
        <div
          className={clsx(
            'flex h-8 cursor-pointer items-center gap-1.5 rounded-md px-2 text-[13px] transition',
            selectedFolder === null
              ? 'bg-[color:var(--primary-soft)] font-medium text-[color:var(--primary)]'
              : 'text-muted-fg hover:bg-muted',
          )}
          onClick={() => onSelectFolder(null)}
        >
          <IconFolderOpen size={15} stroke={1.7} />
          <span>{t('cases.tree.allItems', { label: itemLabel })}</span>
          <span className="ml-auto text-[11px] tabular-nums text-subtle">{cases.length}</span>
        </div>

        <div
          className={clsx(
            'flex h-8 cursor-pointer items-center gap-1.5 rounded-md px-2 text-[13px] transition',
            selectedFolder === ''
              ? 'bg-[color:var(--primary-soft)] font-medium text-[color:var(--primary)]'
              : 'text-muted-fg hover:bg-muted',
          )}
          onClick={() => onSelectFolder('')}
        >
          <IconFolder size={15} stroke={1.7} />
          <span>{t('cases.tree.ungrouped')}</span>
          <span className="ml-auto text-[11px] tabular-nums text-subtle">{ungroupedCount}</span>
        </div>

        {creatingParent === '' ? renderCreateInput('') : null}

        {unavailable ? (
          <div className="px-2 py-3 text-xs text-subtle">{unavailable}</div>
        ) : loading ? (
          <div className="px-2 py-3 text-xs text-muted-fg">{t('cases.tree.loading')}</div>
        ) : error ? (
          <div className="px-2 py-3 text-xs text-muted-fg">
            {t('cases.tree.loadFailed')}
            <button type="button" className="btn btn-xs ml-2" onClick={onRetry}>
              {t('cases.common.retry')}
            </button>
          </div>
        ) : visibleTree.length === 0 ? (
          <div className="px-2 py-3 text-xs text-subtle">
            {folders.length === 0 ? t('cases.tree.emptyNoFolders') : t('cases.tree.emptyNoMatch')}
          </div>
        ) : (
          visibleTree.map(node => renderNode(node, 0))
        )}
      </div>
    </aside>
  )
}
