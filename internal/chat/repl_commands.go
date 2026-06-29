/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 16:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 16:00:00
 * @FilePath: \go-stress\internal\chat\repl_commands.go
 * @Description: 斜杠命令：会话、技能、记忆、浏览器与配置
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package chat

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/kamalyes/go-stress/internal/mcp"
)

// command 统一命令分发：查 commandTable 生成的分发索引，不再维护散落的 switch
//
// [EN] Dispatches slash commands through the index derived from commandTable.
func (r *repl) command(line string) (handled bool, quit bool) {
	switch line {
	case "exit", "quit":
		return true, true
	}
	if !strings.HasPrefix(line, "/") {
		return false, false
	}

	fields := strings.Fields(line)
	entry, ok := commandIndex[strings.ToLower(fields[0])]
	if !ok {
		r.printf("  %s 未知命令 %s，输入 /help 查看\n", r.red("✗"), fields[0])
		return true, false
	}
	return entry.Run(r, fields, line)
}

// listSessions 打开会话标签栏；非交互终端退到时间分组树
func (r *repl) listSessions() {
	metas, err := r.service.ListSessions()
	if err != nil {
		r.printf("  %s 读取会话失败：%v\n", r.theme.fail("✗"), err)
		return
	}
	if len(metas) == 0 {
		r.printf("  %s\n", r.dim("还没有历史会话，聊一轮就会自动存下来"))
		return
	}

	r.sessionChoices = metas
	if r.canScreen() {
		if chosen := r.pickSession(metas); chosen != nil {
			r.openSessionAt(chosen.ID, chosen.Title)
		}
		return
	}
	r.printSessionTree(metas)
}

// removeSession 删除第 n 个会话：非交互终端没有 × 可点，用命令兜底
func (r *repl) removeSession(fields []string) {
	if len(fields) < 2 {
		r.printf("  %s\n", r.dim("用法：/rm 序号（先 /sessions 看列表）"))
		return
	}
	index, err := strconv.Atoi(fields[1])
	if err != nil || index < 1 || index > len(r.sessionChoices) {
		r.printf("  %s 序号无效，先输入 /sessions 刷新列表\n", r.theme.fail("✗"))
		return
	}

	target := r.sessionChoices[index-1]
	if err := r.service.DeleteSession(target.ID); err != nil {
		r.printf("  %s 删除失败：%v\n", r.theme.fail("✗"), err)
		return
	}
	if target.ID == r.sessionID {
		r.sessionID = ""
		r.history = nil
	}
	r.sessionChoices = append(r.sessionChoices[:index-1], r.sessionChoices[index:]...)
	r.printf("  %s 已删除「%s」\n", r.theme.ok("✓"), clipWidth(target.Title, 30))
}

// openSession 切到第 n 个历史会话，把它的上下文接回来
func (r *repl) openSession(fields []string) {
	if len(fields) < 2 {
		r.printf("  %s\n", r.dim("用法：/open 序号（先 /sessions 看列表）"))
		return
	}
	index, err := strconv.Atoi(fields[1])
	if err != nil || index < 1 || index > len(r.sessionChoices) {
		r.printf("  %s 序号无效，先输入 /sessions 刷新列表\n", r.theme.fail("✗"))
		return
	}

	target := r.sessionChoices[index-1]
	r.openSessionAt(target.ID, target.Title)
}

// openSessionAt 载入指定会话：标签栏点选与 /open 序号共用
func (r *repl) openSessionAt(id, title string) {
	turns, err := r.service.SessionTurns(id)
	if err != nil {
		r.printf("  %s 读取会话失败：%v\n", r.theme.fail("✗"), err)
		return
	}

	r.sessionID = id
	r.history = turns
	r.printf("\n  %s 已切到「%s」，载入 %d 条历史\n", r.theme.accent("↺"), title, len(turns))
	for _, turn := range turns {
		line := strings.TrimSpace(strings.SplitN(turn.Content, "\n", 2)[0])
		if runes := []rune(line); len(runes) > 56 {
			line = string(runes[:56]) + "…"
		}
		prefix := "❯"
		if turn.Role == "assistant" {
			prefix = "⏺"
		}
		r.printf("  %s %s\n", r.dim(prefix), r.dim(line))
	}
	r.printf("\n")
}

// help 命令列表直接由 commandTable 渲染，保证与真实分发一致
func (r *repl) help() {
	r.printf("  %s\n", r.bold("命令"))
	for _, entry := range commandTable {
		r.printf("  %s %s\n", r.cyan(padWidth(entry.Usage, 16)), r.dim(entry.Help))
	}
	r.printf("\n  %s\n", r.dim("直接输入自然语言即可：写用例、试跑、分析最近一次报告"))
	r.printf("  %s\n", r.dim("输入 / 弹出联想词，Tab 补全，↑↓ 翻历史，←→ 移动光标"))
}

// resolveSkillCommand 处理 /技能名 [提问]：命中技能就启用该技能，可选把同轮正文继续交给模型
func (r *repl) resolveSkillCommand(line string) (string, bool) {
	if r.service == nil || !strings.HasPrefix(line, "/") {
		return line, false
	}
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return line, false
	}
	name := strings.TrimPrefix(fields[0], "/")
	if name == "" || commandReservedNames[strings.ToLower(name)] {
		return line, false
	}
	summary, ok := r.service.FindSkill(name)
	if !ok {
		return line, false
	}
	r.activeSkill = summary.Name
	r.printf("  %s\n", r.dim("↳ 已启用技能 /"+summary.Name+"："+summary.Title))
	if len(fields) == 1 {
		return "", true
	}
	trimmed := strings.TrimSpace(line)
	if idx := strings.IndexAny(trimmed, " \t"); idx > 0 {
		return strings.TrimSpace(trimmed[idx+1:]), true
	}
	return "", true
}

// listSkills 列出当前可用技能：与 /skills 及各技能目录一致
func (r *repl) listSkills() {
	if r.service == nil {
		r.printf("  %s\n", r.theme.fail("✗ 服务不可用"))
		return
	}
	items := r.service.ListSkills()
	if len(items) == 0 {
		r.printf("  %s\n", r.dim("  还没有可用技能"))
		return
	}
	current := ""
	if r.activeSkill != "" {
		current = "（当前：/" + r.activeSkill + "）"
	}
	r.printf("  %s %s\n", r.bold("可用技能"), r.dim(fmt.Sprintf("%d 个%s", len(items), current)))
	for _, item := range items {
		source := "内置"
		if !item.Builtin {
			source = "自定义"
		}
		r.printf("  %s %s %s\n", r.cyan(fmt.Sprintf("/%-16s", item.Name)),
			r.dim(fmt.Sprintf("[%s]", source)), r.dim(item.Title))
		if item.Description != "" {
			r.printf("  %s %s\n", strings.Repeat(" ", 17), r.dim(item.Description))
		}
	}
	r.printf("\n  %s\n", r.dim("用法：/技能名 直接启用，或 /skill <名>；/skill off 关闭"))
}

// switchSkill 切换或关闭手动技能：空参数打印当前状态
func (r *repl) switchSkill(raw string) {
	name := strings.TrimSpace(raw)
	switch strings.ToLower(name) {
	case "":
		if r.activeSkill == "" {
			r.printf("  %s\n", r.dim("  当前按提问自动匹配技能；用 /skill <名> 或 /技能名 手动启用"))
			return
		}
		r.printf("  %s\n", r.dim("  当前手动技能：/"+r.activeSkill+"（/skill off 关闭）"))
		return
	case "off", "none", "clear", "reset", "关闭":
		if r.activeSkill == "" {
			r.printf("  %s\n", r.dim("  当前没有手动启用的技能"))
			return
		}
		old := r.activeSkill
		r.activeSkill = ""
		r.printf("  %s\n", r.dim("  已关闭技能 /"+old+"，恢复按提问自动匹配"))
		return
	}
	if r.service == nil {
		r.printf("  %s\n", r.theme.fail("✗ 服务不可用"))
		return
	}
	summary, ok := r.service.FindSkill(name)
	if !ok {
		r.printf("  %s\n", r.theme.fail("✗ 没有技能 /"+name+"，输入 /skills 查看可用技能"))
		return
	}
	r.activeSkill = summary.Name
	r.printf("  %s %s\n", r.theme.ok("✓"), r.dim("已启用技能 /"+summary.Name+"："+summary.Title))
}

// memories 打印最近自动记住的内容，让用户知道助手到底记住了什么
func (r *repl) memories() {
	items := r.service.Memories(10)
	if len(items) == 0 {
		r.printf("%s\n", r.dim("  还没有记忆：多聊几轮，或手动发一条 /remember 内容"))
		return
	}
	r.printf("  %s %s\n", r.bold("长期记忆"), r.dim(fmt.Sprintf("最近 %d 条", len(items))))
	for _, item := range items {
		r.printf("  %s %s\n", r.cyan(fmt.Sprintf("%-12s", item.Kind)), r.dim(truncate(item.Text, 72)))
	}
}

// switchBrowserWindow 切换真实窗口 / 无头模式
//
// 终端看不了推流，但切成非无头后 Chrome 会弹真窗口，
// 模型点哪里、输入什么都能直接看到
func (r *repl) switchBrowserWindow(headless bool) {
	if !hasBrowserTools(r.toolbox.Specs()) {
		r.printf("  %s\n", r.dim("浏览器工具未开启：设置 GO_STRESS_BROWSER_ENABLED=true 后重启"))
		return
	}

	current := r.toolbox.BrowserLive(context.Background())
	if current.Headless == headless {
		if headless {
			r.printf("  %s\n", r.dim("当前已经是无头模式"))
		} else {
			r.printf("  %s\n", r.dim("当前已经是真实窗口模式"))
		}
		return
	}

	url, err := r.toolbox.SetBrowserHeadless(context.Background(), headless)
	if err != nil {
		r.printf("  %s %v\n", r.red("✗"), err)
		return
	}

	if headless {
		r.printf("  %s\n", r.dim("已切回无头模式，下次打开网页不再弹窗"))
		return
	}
	if url == "" {
		r.printf("  %s\n", r.dim("已切到真实窗口模式：下次调用 browser_open 会弹出 Chrome 窗口"))
		return
	}
	r.printf("  %s %s\n", r.theme.ok("已打开真实窗口"), r.dim(url))
	r.printf("  %s\n", r.dim("窗口里的鼠标与输入就是模型的实际操作"))
}

// hasBrowserTools 是否注册了浏览器工具
func hasBrowserTools(specs []mcp.ToolSpec) bool {
	for _, spec := range specs {
		if strings.HasPrefix(spec.Name, "browser_") {
			return true
		}
	}
	return false
}

// printBrowserPage 浏览器操作后补一行当前页面
func (r *repl) printBrowserPage() {
	live := r.toolbox.BrowserLive(context.Background())
	if !live.Running || live.URL == "" {
		return
	}
	title := truncate(live.Title, 40)
	if title == "" {
		title = "（无标题）"
	}
	r.printf("      %s %s\n", r.dim(title), r.dim(truncate(live.URL, 72)))
}

func (r *repl) tools() {
	specs := r.toolbox.Specs()
	r.printf("  %s %s\n", r.bold("可用工具"), r.dim(fmt.Sprintf("(%d)", len(specs))))
	for _, spec := range specs {
		r.printf("  %s %s\n", r.cyan(fmt.Sprintf("%-26s", spec.Name)), r.dim(truncate(spec.Description, 56)))
	}
}

func (r *repl) config() {
	view := r.service.SettingsView()
	keyState := "未配置"
	if configured, ok := view["api_key_set"].(bool); ok && configured {
		keyState = "已配置"
	}
	r.printf("  端点   %v\n", view["base_url"])
	r.printf("  模型   %v\n", view["model"])
	r.printf("  密钥   %s\n", keyState)
	r.printf("  来源   %v\n", view["source"])
	r.printf("  文件   %v\n", view["config_path"])
	r.printf("  %s\n", r.dim("Web 控制台「AI 助手 → 模型设置」保存后立即生效"))
}
