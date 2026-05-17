/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-01 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-01 00:00:00
 * @FilePath: \go-stress\snapshot\diff.go
 * @Description: 快照与当前文件的行级差异
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package snapshot

import (
	"fmt"
	"os"
	"strings"
)

// diffMaxCells LCS 表的单元上限
//
// 行数乘积超过这个量级说明文件很大，逐行 diff 既慢又没人看；
// 直接整段替换展示，信息不丢，代价可控
const diffMaxCells = 4 << 20

// diffFiles 读取两份文件并生成差异
func diffFiles(oldPath, newPath string) (string, error) {
	oldData, err := os.ReadFile(oldPath)
	if err != nil {
		return "", err
	}
	newData, err := os.ReadFile(newPath)
	if err != nil {
		return "", err
	}
	return unifiedDiff(string(oldData), string(newData)), nil
}

// unifiedDiff 生成简化版统一 diff：变更行以 -/+ 标注
func unifiedDiff(oldText, newText string) string {
	oldLines := splitLines(oldText)
	newLines := splitLines(newText)

	var builder strings.Builder
	builder.WriteString("--- 快照\n+++ 当前\n")
	if len(oldLines)*len(newLines) > diffMaxCells {
		for _, line := range oldLines {
			builder.WriteString("- ")
			builder.WriteString(line)
			builder.WriteByte('\n')
		}
		for _, line := range newLines {
			builder.WriteString("+ ")
			builder.WriteString(line)
			builder.WriteByte('\n')
		}
		return builder.String()
	}

	for _, item := range lcsDiff(oldLines, newLines) {
		switch item.kind {
		case diffSame:
			builder.WriteString("  ")
			builder.WriteString(item.text)
			builder.WriteByte('\n')
		case diffRemove:
			builder.WriteString("- ")
			builder.WriteString(item.text)
			builder.WriteByte('\n')
		case diffAdd:
			builder.WriteString("+ ")
			builder.WriteString(item.text)
			builder.WriteByte('\n')
		}
	}
	return builder.String()
}

type diffKind int

const (
	diffSame diffKind = iota
	diffRemove
	diffAdd
)

type diffItem struct {
	kind diffKind
	text string
}

// lcsDiff 基于最长公共子序列生成行差异
func lcsDiff(a, b []string) []diffItem {
	rows, cols := len(a), len(b)
	// table[i][j] 表示 a[i:] 与 b[j:] 的 LCS 长度
	table := make([][]int32, rows+1)
	for i := range table {
		table[i] = make([]int32, cols+1)
	}
	for i := rows - 1; i >= 0; i-- {
		for j := cols - 1; j >= 0; j-- {
			if a[i] == b[j] {
				table[i][j] = table[i+1][j+1] + 1
				continue
			}
			if table[i+1][j] >= table[i][j+1] {
				table[i][j] = table[i+1][j]
			} else {
				table[i][j] = table[i][j+1]
			}
		}
	}

	items := make([]diffItem, 0, rows+cols)
	i, j := 0, 0
	for i < rows && j < cols {
		switch {
		case a[i] == b[j]:
			items = append(items, diffItem{kind: diffSame, text: a[i]})
			i++
			j++
		case table[i+1][j] >= table[i][j+1]:
			items = append(items, diffItem{kind: diffRemove, text: a[i]})
			i++
		default:
			items = append(items, diffItem{kind: diffAdd, text: b[j]})
			j++
		}
	}
	for ; i < rows; i++ {
		items = append(items, diffItem{kind: diffRemove, text: a[i]})
	}
	for ; j < cols; j++ {
		items = append(items, diffItem{kind: diffAdd, text: b[j]})
	}
	return items
}

// splitLines 按行切分并去掉末尾空行
func splitLines(text string) []string {
	trimmed := strings.TrimSuffix(text, "\n")
	if trimmed == "" {
		return nil
	}
	return strings.Split(trimmed, "\n")
}

// FormatChanges 把差异列表渲染成终端输出
func FormatChanges(changes []Change) string {
	if len(changes) == 0 {
		return "没有差异\n"
	}
	var builder strings.Builder
	for _, change := range changes {
		switch change.Type {
		case "added":
			fmt.Fprintf(&builder, "新增  %s\n", change.Path)
		case "removed":
			fmt.Fprintf(&builder, "删除  %s\n", change.Path)
		case "modified":
			fmt.Fprintf(&builder, "修改  %s\n", change.Path)
		}
		if change.Diff != "" {
			builder.WriteString(change.Diff)
			if !strings.HasSuffix(change.Diff, "\n") {
				builder.WriteString("\n")
			}
		}
	}
	return builder.String()
}
