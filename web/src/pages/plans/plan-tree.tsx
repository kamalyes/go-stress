/**
 * 计划目录树
 *
 * 交互对齐 MeterSphere 的左栏：搜索框 + 新建、全部计划与未分组固定在最上面、
 * 目录按层级缩进、每行右侧是计数（悬停时换成操作按钮）、支持建子目录 / 改名 / 删除。
 * 目录数据由服务端平铺返回，这里按 parent_id 组树，只负责展示与交互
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
import type { Folder } from '@/lib/api'
import { buildFolderTree, expandableFolderIds, filterFolderTree, type FolderNode } from '@/lib/folder-tree'
import { useI18n } from '@/lib/i18n'

/** selectedId：null 表示全部计划，空串表示未分组，其余为目录 ID */
export type FolderSelection = string | null

interface PlanTreeProps {
  folders: Folder[]
  /** 计划总数（含未分组） */
  planTotal: number
  /** 未分组的计划数 */
  ungroupedCount: number
  selectedId: FolderSelection
  onSelect: (id: FolderSelection) => void
  loading: boolean
  error: string
  onRetry: () => void
  /** 目录树不可用（未配置 PostgreSQL）时的提示 */
  unavailable?: string
  onCreatePlan: () => void
  onCreateFolder: (parentId: string, name: string) => Promise<unknown> | void
  onRenameFolder: (id: string, name: string) => Promise<unknown> | void
  onDeleteFolder: (folder: Folder) => void
}

export function PlanTree({
  folders,
  planTotal,
  ungroupedCount,
  selectedId,
  onSelect,
  loading,
  error,
  onRetry,
  unavailable,
  onCreatePlan,
  onCreateFolder,
  onRenameFolder,
  onDeleteFolder,
}: PlanTreeProps) {
  const { t } = useI18n()
  const [keyword, setKeyword] = useState('')
  const [expanded, setExpanded] = useState<Set<string>>(new Set())
  const [creatingParent, setCreatingParent] = useState<string | undefined>(undefined)
  const [draftName, setDraftName] = useState('')
  const [renamingId, setRenamingId] = useState<string | null>(null)
  const [renameValue, setRenameValue] = useState('')
  const createInputRef = useRef<HTMLInputElement>(null)

  const tree = useMemo(() => buildFolderTree(folders), [folders])
  const visibleTree = useMemo(() => filterFolderTree(tree, keyword), [tree, keyword])

  // 搜索时自动展开命中路径，清空后再回到用户手动的展开状态
  const searching = keyword.trim().length > 0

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

  const expandAll = () => setExpanded(expandableFolderIds(tree))

  const collapseAll = () => setExpanded(new Set())

  const anyExpanded = expanded.size > 0

  const startCreate = (parentId: string) => {
    setCreatingParent(parentId)
    setDraftName('')
    // 建子目录时顺手展开父节点，否则输入框会藏起来
    if (parentId) {
      setExpanded(previous => new Set(previous).add(parentId))
    }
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

  // 目录不可用（没接数据库）时只留一句提示，不渲染半残的树
  if (unavailable) {
    return (
      <aside className="flex w-[280px] shrink-0 flex-col border-r border-border max-lg:w-full max-lg:border-b max-lg:border-r-0">
        <div className="border-b border-border p-3">
          <span className="text-xs font-medium text-muted-fg">{t('plans.tree.title')}</span>
        </div>
        <div className="p-3 text-xs text-subtle">{unavailable}</div>
      </aside>
    )
  }

  const renderCreateInput = (parentId: string) => (
    <div className="flex items-center gap-1 px-2 py-1">
      <IconFolder size={14} stroke={1.7} className="shrink-0 text-subtle" />
      <input
        ref={createInputRef}
        className="input h-7 min-w-0 flex-1 px-1.5 text-xs"
        value={draftName}
        placeholder={parentId ? t('plans.tree.subfolderPlaceholder') : t('plans.tree.folderPlaceholder')}
        onChange={event => setDraftName(event.target.value)}
        onKeyDown={event => {
          if (event.key === 'Enter') void submitCreate()
          if (event.key === 'Escape') setCreatingParent(undefined)
        }}
        onBlur={() => void submitCreate()}
      />
    </div>
  )

  const renderNode = (node: FolderNode, depth: number): React.ReactNode => {
    const hasChildren = node.children.length > 0
    const open = searching || expanded.has(node.id)
    const active = selectedId === node.id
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
          onClick={() => onSelect(node.id)}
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
              aria-label={open ? t('plans.tree.collapse') : t('plans.tree.expand')}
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
            {node.total_count}
          </span>
          <div
            className="ml-auto hidden shrink-0 items-center gap-0.5 group-hover:flex"
            onClick={event => event.stopPropagation()}
          >
            <button
              type="button"
              className="grid h-5 w-5 place-items-center rounded text-subtle hover:bg-border/60 hover:text-foreground"
              title={t('plans.tree.newSubfolder')}
              onClick={() => startCreate(node.id)}
            >
              <IconPlus size={12} />
            </button>
            <RowMenu
              title={t('plans.tree.menuTitle')}
              width={150}
              items={[
                {
                  label: t('plans.tree.newSubfolder'),
                  icon: <IconFolderPlus size={13} stroke={1.9} />,
                  onSelect: () => startCreate(node.id),
                },
                {
                  label: t('plans.tree.rename'),
                  icon: <IconPencil size={13} stroke={1.9} />,
                  onSelect: () => {
                    setRenamingId(node.id)
                    setRenameValue(node.name)
                  },
                },
                {
                  label: t('plans.tree.deleteFolder'),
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
    <aside className="flex w-[280px] shrink-0 flex-col border-r border-border max-lg:w-full max-lg:border-b max-lg:border-r-0">
      <div className="flex items-center gap-2 border-b border-border p-3">
        <SearchInput
          className="tree-search"
          value={keyword}
          onChange={setKeyword}
          placeholder={t('plans.tree.searchPlaceholder')}
        />
        <button
          type="button"
          className="btn btn-xs btn-ghost shrink-0"
          title={anyExpanded ? t('plans.tree.collapseAll') : t('plans.tree.expandAll')}
          onClick={anyExpanded ? collapseAll : expandAll}
        >
          {anyExpanded ? <IconChevronRight size={14} /> : <IconChevronDown size={14} />}
        </button>
        <button
          type="button"
          className="btn btn-xs shrink-0"
          title={t('plans.tree.newRoot')}
          onClick={() => startCreate('')}
        >
          <IconFolderPlus size={14} stroke={1.8} /> {t('plans.tree.new')}
        </button>
      </div>

      <div className="min-h-0 flex-1 overflow-y-auto p-2">
        <div
          className={clsx(
            'flex h-8 cursor-pointer items-center gap-1.5 rounded-md px-2 text-[13px] transition',
            selectedId === null
              ? 'bg-[color:var(--primary-soft)] font-medium text-[color:var(--primary)]'
              : 'text-muted-fg hover:bg-muted',
          )}
          onClick={() => onSelect(null)}
        >
          <IconFolderOpen size={15} stroke={1.7} />
          <span>{t('plans.tree.allPlans')}</span>
          <span className="ml-auto text-[11px] tabular-nums text-subtle">{planTotal}</span>
        </div>

        <div
          className={clsx(
            'flex h-8 cursor-pointer items-center gap-1.5 rounded-md px-2 text-[13px] transition',
            selectedId === ''
              ? 'bg-[color:var(--primary-soft)] font-medium text-[color:var(--primary)]'
              : 'text-muted-fg hover:bg-muted',
          )}
          onClick={() => onSelect('')}
        >
          <IconFolder size={15} stroke={1.7} />
          <span>{t('plans.folder.ungrouped')}</span>
          <span className="ml-auto text-[11px] tabular-nums text-subtle">{ungroupedCount}</span>
        </div>

        {creatingParent === '' ? renderCreateInput('') : null}

        {loading ? (
          <div className="p-3 text-xs text-muted-fg">{t('plans.tree.loading')}</div>
        ) : error ? (
          <div className="p-3 text-xs text-muted-fg">
            {t('plans.tree.loadFailed')}
            <button type="button" className="btn btn-xs ml-2" onClick={onRetry}>
              {t('plans.tree.retry')}
            </button>
          </div>
        ) : visibleTree.length === 0 ? (
          <div className="px-2 py-3 text-xs text-subtle">
            {folders.length === 0 ? t('plans.tree.emptyHint') : t('plans.tree.noMatch')}
          </div>
        ) : (
          visibleTree.map(node => renderNode(node, 0))
        )}
      </div>

      <div className="border-t border-border p-2">
        <button type="button" className="btn btn-sm btn-primary w-full" onClick={onCreatePlan}>
          <IconPlus size={14} stroke={1.9} />
          {t('plans.new')}
        </button>
      </div>
    </aside>
  )
}
