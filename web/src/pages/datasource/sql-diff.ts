/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 13:20:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 13:20:00
 * @FilePath: \go-stress\web\src\pages\datasource\sql-diff.ts
 * @Description: SQL 行级差异计算，给 AI 优化结果做对比视图
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */

export type DiffKind = 'same' | 'add' | 'del'

/** 行内片段：changed 表示这段被改过，用来做词级高亮 */
export interface DiffToken {
  text: string
  changed: boolean
}

export interface DiffLine {
  kind: DiffKind
  text: string
  /** 原 SQL 行号，新增行没有 */
  before?: number
  /** 优化后行号，删除行没有 */
  after?: number
  /** 成对改写的行才有词级高亮 */
  tokens?: DiffToken[]
  /** 折叠掉的未改动行数 */
  collapsed?: number
}

export interface SQLDiff {
  lines: DiffLine[]
  added: number
  removed: number
  hasChanges: boolean
}

/** 差异计算的单元格上限；超过就退化成整块删除 + 整块新增 */
const MAX_CELLS = 250_000
/** 折叠时每段保留的上下文行数 */
const CONTEXT = 2

interface RawOp {
  kind: DiffKind
  beforeIndex: number
  afterIndex: number
}

function splitLines(sql: string): string[] {
  const normalized = sql.replace(/\r\n?/g, '\n').replace(/\s+$/, '')
  return normalized === '' ? [] : normalized.split('\n')
}

/**
 * LCS 求最长公共子序列再回溯出操作序列
 *
 * 行数太多时返回 null，由调用方降级：SQL 一般几十行，走不到这条路径
 */
function lcsOps(before: string[], after: string[], maxCells: number): RawOp[] | null {
  const rows = before.length
  const cols = after.length
  if (rows === 0 || cols === 0) return null
  if (rows * cols > maxCells) return null

  const width = cols + 1
  const dp = new Int32Array((rows + 1) * width)
  for (let i = rows - 1; i >= 0; i -= 1) {
    for (let j = cols - 1; j >= 0; j -= 1) {
      dp[i * width + j] =
        before[i] === after[j]
          ? dp[(i + 1) * width + j + 1] + 1
          : Math.max(dp[(i + 1) * width + j], dp[i * width + j + 1])
    }
  }

  const ops: RawOp[] = []
  let i = 0
  let j = 0
  while (i < rows && j < cols) {
    if (before[i] === after[j]) {
      ops.push({ kind: 'same', beforeIndex: i, afterIndex: j })
      i += 1
      j += 1
    } else if (dp[(i + 1) * width + j] >= dp[i * width + j + 1]) {
      ops.push({ kind: 'del', beforeIndex: i, afterIndex: -1 })
      i += 1
    } else {
      ops.push({ kind: 'add', beforeIndex: -1, afterIndex: j })
      j += 1
    }
  }
  while (i < rows) {
    ops.push({ kind: 'del', beforeIndex: i, afterIndex: -1 })
    i += 1
  }
  while (j < cols) {
    ops.push({ kind: 'add', beforeIndex: -1, afterIndex: j })
    j += 1
  }
  return ops
}

/** 降级路径：原来的全删、新的全增 */
function fallbackOps(rows: number, cols: number): RawOp[] {
  const ops: RawOp[] = []
  for (let i = 0; i < rows; i += 1) ops.push({ kind: 'del', beforeIndex: i, afterIndex: -1 })
  for (let j = 0; j < cols; j += 1) ops.push({ kind: 'add', beforeIndex: -1, afterIndex: j })
  return ops
}

/** 按词切开：标识符连写算一个，空白与标点单独成片，改动高亮才看得清 */
function tokenize(line: string): string[] {
  return line.match(/\s+|[A-Za-z0-9_$.]+|[^\sA-Za-z0-9_$.]/g) ?? []
}

/** 相邻同状态的片段合并，减少 DOM 节点 */
function mergeTokens(tokens: DiffToken[]): DiffToken[] {
  const merged: DiffToken[] = []
  for (const token of tokens) {
    const last = merged[merged.length - 1]
    if (last && last.changed === token.changed) last.text += token.text
    else merged.push({ text: token.text, changed: token.changed })
  }
  return merged
}

/** 一对改写的行做词级对比 */
function diffTokens(before: string, after: string): { before: DiffToken[]; after: DiffToken[] } {
  const left = tokenize(before)
  const right = tokenize(after)
  const ops = lcsOps(left, right, 20_000)
  if (!ops) {
    return {
      before: [{ text: before, changed: true }],
      after: [{ text: after, changed: true }],
    }
  }
  const leftTokens: DiffToken[] = []
  const rightTokens: DiffToken[] = []
  for (const op of ops) {
    if (op.kind === 'same') {
      leftTokens.push({ text: left[op.beforeIndex], changed: false })
      rightTokens.push({ text: right[op.afterIndex], changed: false })
      continue
    }
    if (op.kind === 'del') leftTokens.push({ text: left[op.beforeIndex], changed: true })
    else rightTokens.push({ text: right[op.afterIndex], changed: true })
  }
  return { before: mergeTokens(leftTokens), after: mergeTokens(rightTokens) }
}

/** 连续改动块里，删除行与新增行按顺序配对，配上的给词级高亮 */
function annotateTokens(lines: DiffLine[]): void {
  let index = 0
  while (index < lines.length) {
    if (lines[index].kind === 'same') {
      index += 1
      continue
    }
    let end = index
    while (end < lines.length && lines[end].kind !== 'same') end += 1
    const removed = lines.slice(index, end).filter(line => line.kind === 'del')
    const added = lines.slice(index, end).filter(line => line.kind === 'add')
    const pairs = Math.min(removed.length, added.length)
    for (let k = 0; k < pairs; k += 1) {
      const tokens = diffTokens(removed[k].text, added[k].text)
      removed[k].tokens = tokens.before
      added[k].tokens = tokens.after
    }
    index = end
  }
}

/** 未改动的长片段折叠成一行提示 */
function collapse(lines: DiffLine[]): DiffLine[] {
  const result: DiffLine[] = []
  let index = 0
  while (index < lines.length) {
    if (lines[index].kind !== 'same') {
      result.push(lines[index])
      index += 1
      continue
    }
    let end = index
    while (end < lines.length && lines[end].kind === 'same') end += 1
    const run = end - index
    if (run <= CONTEXT * 2 + 1) {
      for (let k = index; k < end; k += 1) result.push(lines[k])
    } else {
      for (let k = index; k < index + CONTEXT; k += 1) result.push(lines[k])
      result.push({ kind: 'same', text: '', collapsed: run - CONTEXT * 2 })
      for (let k = end - CONTEXT; k < end; k += 1) result.push(lines[k])
    }
    index = end
  }
  return result
}

/**
 * 对比两段 SQL，返回可渲染的行序列
 *
 * 先剥掉公共前后缀再算 LCS：优化通常只动中间几行，这样 DP 表能小一两个数量级
 */
export function diffSQL(beforeSQL: string, afterSQL: string): SQLDiff {
  const before = splitLines(beforeSQL)
  const after = splitLines(afterSQL)

  let head = 0
  while (head < before.length && head < after.length && before[head] === after[head]) head += 1
  let tailBefore = before.length
  let tailAfter = after.length
  while (tailBefore > head && tailAfter > head && before[tailBefore - 1] === after[tailAfter - 1]) {
    tailBefore -= 1
    tailAfter -= 1
  }

  const rows = tailBefore - head
  const cols = tailAfter - head
  const middle =
    rows > 0 && cols > 0 ? (lcsOps(before.slice(head, tailBefore), after.slice(head, tailAfter), MAX_CELLS) ?? fallbackOps(rows, cols)) : fallbackOps(rows, cols)

  const raw: RawOp[] = []
  for (let k = 0; k < head; k += 1) raw.push({ kind: 'same', beforeIndex: k, afterIndex: k })
  for (const op of middle) {
    raw.push({
      kind: op.kind,
      beforeIndex: op.beforeIndex >= 0 ? op.beforeIndex + head : -1,
      afterIndex: op.afterIndex >= 0 ? op.afterIndex + head : -1,
    })
  }
  for (let k = 0; tailBefore + k < before.length; k += 1) {
    raw.push({ kind: 'same', beforeIndex: tailBefore + k, afterIndex: tailAfter + k })
  }

  let added = 0
  let removed = 0
  const lines: DiffLine[] = raw.map(op => {
    if (op.kind === 'add') added += 1
    if (op.kind === 'del') removed += 1
    return {
      kind: op.kind,
      text: op.kind === 'add' ? after[op.afterIndex] : before[op.beforeIndex],
      before: op.kind === 'add' ? undefined : op.beforeIndex + 1,
      after: op.kind === 'del' ? undefined : op.afterIndex + 1,
    }
  })

  annotateTokens(lines)
  return { lines: collapse(lines), added, removed, hasChanges: added > 0 || removed > 0 }
}
