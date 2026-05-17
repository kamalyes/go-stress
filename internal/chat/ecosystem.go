/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 11:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 11:00:00
 * @FilePath: \go-stress\chat\ecosystem.go
 * @Description: 终端生态检索：/ecosystem 一站式搜 MCP Registry 与各厂商技能，列表里按 i 直接导入
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package chat

import (
	"fmt"
	"strings"

	"github.com/kamalyes/go-stress/internal/mcp"
)

// ecoRow 生态检索列表的一行
type ecoRow struct {
	// Header 非空表示来源分组标题
	Header string
	// Index 对应 report.Items 的下标
	Index int
	Item  mcp.EcosystemItem
}

// ecosystemSourceOrder 分组展示顺序：远程市场在前，本地厂商在后
var ecosystemSourceOrder = []string{"mcp-registry", "claude", "trae", "vscode", "codex", "cursor"}

// ecosystemRows 按来源分组生成列表行；filter 只做本地二次过滤
func ecosystemRows(report mcp.EcosystemReport, filter string) []ecoRow {
	keyword := strings.ToLower(strings.TrimSpace(filter))
	bySource := map[string][]ecoRow{}
	for index, item := range report.Items {
		if keyword != "" && !strings.Contains(strings.ToLower(item.Name+" "+item.Description+" "+item.Source), keyword) {
			continue
		}
		bySource[item.Source] = append(bySource[item.Source], ecoRow{Index: index, Item: item})
	}

	rows := make([]ecoRow, 0, len(report.Items)+len(ecosystemSourceOrder))
	appendSource := func(source string) {
		items := bySource[source]
		if len(items) == 0 {
			return
		}
		rows = append(rows, ecoRow{Header: fmt.Sprintf("%s · %d", source, len(items)), Index: -1})
		rows = append(rows, items...)
		delete(bySource, source)
	}
	for _, source := range ecosystemSourceOrder {
		appendSource(source)
	}
	// 以后新增来源不必同步改顺序表，兜底按名字补在后面
	for source := range bySource {
		appendSource(source)
	}
	return rows
}

// ecosystem 处理 /ecosystem 命令
//
// 用法：/ecosystem <关键词> [claude trae vscode codex cursor mcp]
// 来源名可以混在关键词后面，给一个就是只搜这一家
func (r *repl) ecosystem(fields []string) {
	if len(fields) < 2 {
		r.printf("  %s\n", r.dim("用法：/ecosystem 关键词 [来源]"))
		r.printf("  %s\n", r.dim("来源："+strings.Join(mcp.SourceNames(), " / ")+"，默认全部"))
		r.printf("  %s\n", r.dim("例：/ecosystem jira · /ecosystem pdf claude trae"))
		return
	}

	known := map[string]bool{}
	for _, name := range mcp.SourceNames() {
		known[name] = true
	}
	words := make([]string, 0, len(fields)-1)
	sources := make([]string, 0, 1)
	for _, field := range fields[1:] {
		lower := strings.ToLower(field)
		if known[lower] {
			sources = append(sources, lower)
			continue
		}
		words = append(words, field)
	}
	query := strings.TrimSpace(strings.Join(words, " "))
	if query == "" {
		r.printf("  %s\n", r.dim("关键词不能为空：/ecosystem jira"))
		return
	}

	report := mcp.SearchEcosystem(mcp.EcosystemQuery{Query: query, Sources: sources, Limit: 8})
	if len(report.Items) == 0 {
		r.printf("  %s\n", r.dim(fmt.Sprintf("没有找到与「%s」匹配的技能或 MCP", query)))
		for _, note := range report.Notes {
			r.printf("  %s\n", r.dim("· "+note))
		}
		return
	}

	if r.canScreen() {
		r.showEcosystem(report)
		return
	}
	r.printEcosystem(report)
}

// showEcosystem 全屏列表：↑↓ 选择、i 导入、/ 过滤
func (r *repl) showEcosystem(report mcp.EcosystemReport) {
	sc, err := newScreen(r.inFile, r.outFile)
	if err != nil {
		r.printEcosystem(report)
		return
	}
	defer sc.close()

	rows := ecosystemRows(report, "")
	selected := firstSelectableRow(rows)
	filter := ""
	filtering := false
	status := ""

	for {
		renderEcosystem(r, sc, report.Query, rows, selected, filter, filtering, status, report.Notes)

		event, ok := r.keys.readKey()
		if !ok {
			return
		}
		status = ""

		if filtering {
			switch event.Kind {
			case keyEsc:
				filtering = false
				filter = ""
				rows = ecosystemRows(report, "")
				selected = firstSelectableRow(rows)
			case keyEnter:
				filtering = false
			case keyBackspace:
				if filter != "" {
					runes := []rune(filter)
					filter = string(runes[:len(runes)-1])
					rows = ecosystemRows(report, filter)
					selected = firstSelectableRow(rows)
				}
			case keyRune:
				filter += string(event.Rune)
				rows = ecosystemRows(report, filter)
				selected = firstSelectableRow(rows)
			}
			continue
		}

		switch event.Kind {
		case keyEsc, keyCtrlC:
			return
		case keyUp:
			selected = moveSelectableRow(rows, selected, -1)
		case keyDown, keyTab:
			selected = moveSelectableRow(rows, selected, 1)
		case keyPageUp:
			selected = moveSelectableRow(rows, selected, -8)
		case keyPageDown:
			selected = moveSelectableRow(rows, selected, 8)
		case keyHome:
			selected = firstSelectableRow(rows)
		case keyEnd:
			selected = lastSelectableRow(rows)
		case keyEnter:
			// 回车等价于 i：列表里能做的唯一动作就是导入
			status = r.importEcosystemRow(rows, selected)
		case keyRune:
			switch event.Rune {
			case 'q':
				return
			case 'j':
				selected = moveSelectableRow(rows, selected, 1)
			case 'k':
				selected = moveSelectableRow(rows, selected, -1)
			case 'g':
				selected = firstSelectableRow(rows)
			case 'G':
				selected = lastSelectableRow(rows)
			case 'i':
				status = r.importEcosystemRow(rows, selected)
			case '/':
				filtering = true
			}
		}
	}
}

// importEcosystemRow 导入选中行的技能；MCP 只提示安装方式
func (r *repl) importEcosystemRow(rows []ecoRow, selected int) string {
	if selected < 0 || selected >= len(rows) || rows[selected].Header != "" {
		return ""
	}
	item := rows[selected].Item
	if item.Kind != "skill" || strings.TrimSpace(item.Path) == "" {
		return "MCP 只能在对应客户端使用，go-stress 不会自动装载外部 server"
	}

	result := mcp.ImportSkill(mcp.SkillImportRequest{Path: item.Path})
	if !result.OK {
		return "导入失败：" + result.Error
	}
	return "已导入 " + result.Name + "（/" + result.Name + " 可手动启用）"
}

// renderEcosystem 画生态检索列表的一帧
func renderEcosystem(r *repl, sc *screen, query string, rows []ecoRow, selected int, filter string, filtering bool, status string, notes []string) {
	width, height := sc.dimensions()
	lines := make([]string, 0, height)

	title := " 生态检索 " + r.theme.soft(query)
	if filter != "" || filtering {
		title += r.theme.dim("  /" + filter)
		if filtering {
			title += r.theme.accent("▌")
		}
	}
	lines = append(lines, title)
	lines = append(lines, r.theme.rule(width))

	// 标题、分隔线、状态行、提示行各占一行，中间给列表
	available := height - 4
	if available < 1 {
		available = 1
	}
	start := 0
	if selected >= available {
		start = selected - available + 1
	}
	end := start + available
	if end > len(rows) {
		end = len(rows)
	}

	for offset := start; offset < end; offset++ {
		row := rows[offset]
		if row.Header != "" {
			lines = append(lines, " "+r.theme.accent("▾")+" "+r.theme.strong(row.Header))
			continue
		}
		if offset == selected {
			lines = append(lines, r.theme.badge(" ❯ ")+" "+
				r.theme.accent(clipWidth(row.Item.Name, 26))+" "+
				r.theme.soft(clipWidth(row.Item.Description, width-40)))
			continue
		}
		kind := "技能"
		if row.Item.Kind == "mcp" {
			kind = "MCP"
		}
		lines = append(lines, fmt.Sprintf(" %s %s %s", r.dim(padWidth(kind, 4)),
			r.soft(padWidth(clipWidth(row.Item.Name, 26), 26)),
			r.dim(clipWidth(row.Item.Description, width-40))))
	}

	for len(lines) < height-2 {
		lines = append(lines, "")
	}
	if status == "" && len(notes) > 0 {
		status = notes[0]
	}
	if status != "" {
		lines = append(lines, " "+r.theme.soft(status))
	} else {
		lines = append(lines, "")
	}
	if filtering {
		lines = append(lines, " "+r.theme.dim("输入关键词过滤 · Enter 确认 · Esc 清空"))
	} else {
		lines = append(lines, " "+r.theme.dim("↑/↓ 选择 · i 或 Enter 导入 · / 过滤 · Esc 返回"))
	}
	sc.draw(lines)
}

// printEcosystem 非交互终端下的树形结果
func (r *repl) printEcosystem(report mcp.EcosystemReport) {
	r.printf("\n  %s %s\n", r.theme.accent("生态检索"),
		r.dim(fmt.Sprintf("「%s」· %d 条", report.Query, len(report.Items))))

	rows := ecosystemRows(report, "")
	for index, row := range rows {
		if row.Header != "" {
			r.printf("  %s %s\n", r.theme.accent("▾"), r.bold(row.Header))
			continue
		}
		glyph := "├─"
		// 分组最后一个用 └─ 收尾，树形才闭合
		if index+1 >= len(rows) || rows[index+1].Header != "" {
			glyph = "└─"
		}
		kind := "技能"
		if row.Item.Kind == "mcp" {
			kind = "MCP"
		}
		r.printf("   %s %s %s %s\n", r.dim(glyph), r.soft(padWidth(kind, 4)),
			r.bold(clipWidth(row.Item.Name, 30)), r.dim(clipWidth(row.Item.Description, 60)))
		if row.Item.Kind == "skill" && row.Item.Path != "" {
			r.printf("        %s\n", r.dim(row.Item.Path))
		} else if row.Item.InstallHint != "" {
			r.printf("        %s\n", r.dim(row.Item.InstallHint))
		}
	}
	for _, note := range report.Notes {
		r.printf("  %s\n", r.dim("· "+note))
	}
	r.printf("\n  %s\n", r.dim("交互终端里按 i 可直接导入；这里可用 skill_import 工具导入技能"))
}

// firstSelectableRow 第一个非分组行
func firstSelectableRow(rows []ecoRow) int {
	for index, row := range rows {
		if row.Header == "" {
			return index
		}
	}
	return -1
}

// lastSelectableRow 最后一个非分组行
func lastSelectableRow(rows []ecoRow) int {
	for index := len(rows) - 1; index >= 0; index-- {
		if rows[index].Header == "" {
			return index
		}
	}
	return -1
}

// moveSelectableRow 上下移动并跳过分组标题
func moveSelectableRow(rows []ecoRow, selected, step int) int {
	if len(rows) == 0 {
		return -1
	}
	if selected < 0 {
		selected = firstSelectableRow(rows)
		if selected < 0 {
			return -1
		}
	}
	index := selected
	for count := 0; count < absInt(step)+len(rows); count++ {
		index += signInt(step)
		if index < 0 {
			index = len(rows) - 1
		}
		if index >= len(rows) {
			index = 0
		}
		if rows[index].Header == "" {
			return index
		}
	}
	return selected
}

func signInt(value int) int {
	if value < 0 {
		return -1
	}
	return 1
}

func absInt(value int) int {
	if value < 0 {
		return -value
	}
	return value
}
