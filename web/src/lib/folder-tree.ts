/**
 * 目录树公共构建逻辑
 *
 * 目录接口平铺返回（parent_id 邻接表），用例树与计划树都要组树、
 * 搜索时保留命中节点的祖先；两处共用同一份实现，避免交互与排序走样
 */
import type { Folder } from './api'

export interface FolderNode extends Folder {
  children: FolderNode[]
}

/** 把平铺目录拼成树；同级按 sort 再按名称排，保证刷新后顺序稳定 */
export function buildFolderTree(folders: Folder[]): FolderNode[] {
  const nodes = new Map<string, FolderNode>()
  for (const folder of folders) nodes.set(folder.id, { ...folder, children: [] })

  const roots: FolderNode[] = []
  for (const node of nodes.values()) {
    const parent = node.parent_id ? nodes.get(node.parent_id) : undefined
    if (parent) parent.children.push(node)
    else roots.push(node)
  }

  const sortNodes = (list: FolderNode[]) => {
    list.sort((left, right) => left.sort - right.sort || left.name.localeCompare(right.name, 'zh-CN'))
    for (const node of list) sortNodes(node.children)
  }
  sortNodes(roots)
  return roots
}

/** 搜索时保留命中节点及其祖先，父目录用来保持层级上下文 */
export function filterFolderTree<T extends FolderNode>(nodes: T[], keyword: string): T[] {
  const query = keyword.trim().toLowerCase()
  if (!query) return nodes
  return nodes
    .map(node => ({ ...node, children: filterFolderTree(node.children as T[], keyword) }) as T)
    .filter(node => node.name.toLowerCase().includes(query) || node.children.length > 0)
}

/** 所有含子目录的节点 ID，用于「全部展开」 */
export function expandableFolderIds(nodes: FolderNode[]): Set<string> {
  const ids = new Set<string>()
  const walk = (list: FolderNode[]) => {
    for (const node of list) {
      if (node.children.length > 0) ids.add(node.id)
      walk(node.children)
    }
  }
  walk(nodes)
  return ids
}

/** 选中目录及其全部子孙目录：点开父目录时子目录的内容也要一起看到 */
export function folderScopeIds(folders: Folder[], folderId: string): Set<string> {
  const scope = new Set([folderId])
  let grown = true
  while (grown) {
    grown = false
    for (const folder of folders) {
      if (folder.parent_id && scope.has(folder.parent_id) && !scope.has(folder.id)) {
        scope.add(folder.id)
        grown = true
      }
    }
  }
  return scope
}
