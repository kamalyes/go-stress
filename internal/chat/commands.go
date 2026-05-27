/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\chat\commands.go
 * @Description: 终端会话扩展命令：/model 选择模型、/agent 选择角色、/plan /task /node /notify 查看 Master 状态
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package chat

import (
	"fmt"
	"net/http"
	"strconv"
	"strings"
)

// commandEntry 终端斜杠命令定义：主命令、别名、用法与说明
//
// 分发、/help 输出与技能保留名都从 commandTable 派生，
// 新增命令只改这一张表，不会出现「分发加了、帮助漏了、技能匹配抢走」的情况。
//
// [EN] Slash command definition. Dispatch, /help output and reserved skill names are all derived
// [EN] from commandTable, so adding a command only touches this table.
type commandEntry struct {
	Name    string
	Aliases []string
	Usage   string
	Help    string
	Run     func(r *repl, fields []string, line string) (handled bool, quit bool)
}

// commandTable 终端命令总表：顺序即 /help 的展示顺序；在 init 里装配，避免与 help 形成初始化环
var commandTable []commandEntry

func init() {
	commandTable = []commandEntry{
		{
			Name: "/help", Usage: "/help", Help: "命令列表",
			Run: func(r *repl, _ []string, _ string) (bool, bool) { r.help(); return true, false },
		},
		{
			Name: "/tools", Usage: "/tools", Help: "当前可用工具",
			Run: func(r *repl, _ []string, _ string) (bool, bool) { r.tools(); return true, false },
		},
		{
			Name: "/model", Aliases: []string{"/models"}, Usage: "/model [名]",
			Help: "选择或切换模型：不带参数列出可选模型，/model <编号或名称> 切换",
			Run: func(r *repl, fields []string, _ string) (bool, bool) {
				r.switchModel(fields)
				return true, false
			},
		},
		{
			Name: "/agent", Aliases: []string{"/agents"}, Usage: "/agent [名]",
			Help: "选择或切换子 agent 角色；/agent off 回到主线助手",
			Run: func(r *repl, fields []string, _ string) (bool, bool) {
				r.agentCommand(fields)
				return true, false
			},
		},
		{
			Name: "/plan", Aliases: []string{"/plans"}, Usage: "/plan",
			Help: "查看 Master 上的计划列表（读取 GO_STRESS_MASTER_URL）",
			Run:  func(r *repl, _ []string, _ string) (bool, bool) { r.showPlans(); return true, false },
		},
		{
			Name: "/task", Aliases: []string{"/tasks"}, Usage: "/task [条数]",
			Help: "查看 Master 上的任务列表",
			Run: func(r *repl, fields []string, _ string) (bool, bool) {
				r.showTasks(fields)
				return true, false
			},
		},
		{
			Name: "/node", Aliases: []string{"/nodes"}, Usage: "/node",
			Help: "查看 Master 上的节点列表与资源占用",
			Run:  func(r *repl, _ []string, _ string) (bool, bool) { r.showNodes(); return true, false },
		},
		{
			Name: "/notify", Aliases: []string{"/notifications"}, Usage: "/notify",
			Help: "查看通知中心；/notify unread 只看未读，/notify readall 全部已读",
			Run: func(r *repl, fields []string, _ string) (bool, bool) {
				r.showNotifications(fields)
				return true, false
			},
		},
		{
			Name: "/skills", Usage: "/skills",
			Help: "列出可用技能（内置 + 自定义，与 Web 斜杠面板同源）",
			Run:  func(r *repl, _ []string, _ string) (bool, bool) { r.listSkills(); return true, false },
		},
		{
			Name: "/skill", Usage: "/skill <名>",
			Help: "手动启用技能；/skill off 关闭，也可直接用 /技能名 提问",
			Run: func(r *repl, fields []string, line string) (bool, bool) {
				r.switchSkill(strings.TrimSpace(strings.TrimPrefix(line, fields[0])))
				return true, false
			},
		},
		{
			Name: "/config", Usage: "/config", Help: "模型配置与来源",
			Run: func(r *repl, _ []string, _ string) (bool, bool) { r.config(); return true, false },
		},
		{
			Name: "/last", Usage: "/last", Help: "上一条工具结果全文",
			Run: func(r *repl, _ []string, _ string) (bool, bool) {
				if strings.TrimSpace(r.lastTool) == "" {
					r.printf("%s\n", r.dim("  还没有工具结果"))
				} else {
					r.printf("%s\n", r.lastTool)
				}
				return true, false
			},
		},
		{
			Name: "/memory", Aliases: []string{"/mem"}, Usage: "/memory", Help: "最近自动记住的内容",
			Run: func(r *repl, _ []string, _ string) (bool, bool) { r.memories(); return true, false },
		},
		{
			Name: "/remember", Usage: "/remember", Help: "手动写入一条长期记忆（与 Web 输入框同一份存储）",
			Run: func(r *repl, fields []string, line string) (bool, bool) {
				text := strings.TrimSpace(strings.TrimPrefix(line, fields[0]))
				if text == "" {
					r.printf("  %s\n", r.dim("用法：/remember 要长期记住的内容（与 Web 输入框共用同一份记忆）"))
					return true, false
				}
				if r.service == nil {
					r.printf("  %s\n", r.theme.fail("✗ 服务不可用，无法写入记忆"))
					return true, false
				}
				saved, err := r.service.Remember(text, "")
				if err != nil {
					r.printf("  %s\n", r.theme.fail("✗ 写入记忆失败："+err.Error()))
					return true, false
				}
				r.printf("  %s %s\n", r.theme.ok("✓"), r.dim(fmt.Sprintf("已记住 [%s] %s", saved.Kind, saved.Text)))
				return true, false
			},
		},
		{
			Name: "/sessions", Aliases: []string{"/session", "/ls"}, Usage: "/sessions",
			Help: "会话标签栏：←/→ 或 1/2/3 切换，x 关闭（非终端退化为树形列表）",
			Run:  func(r *repl, _ []string, _ string) (bool, bool) { r.listSessions(); return true, false },
		},
		{
			Name: "/open", Usage: "/open <n>", Help: "切到第 n 个历史会话，接着聊",
			Run: func(r *repl, fields []string, _ string) (bool, bool) {
				r.openSession(fields)
				return true, false
			},
		},
		{
			Name: "/rm", Usage: "/rm <n>", Help: "删除第 n 个历史会话",
			Run: func(r *repl, fields []string, _ string) (bool, bool) {
				r.removeSession(fields)
				return true, false
			},
		},
		{
			Name: "/ecosystem", Aliases: []string{"/eco"}, Usage: "/ecosystem <词>",
			Help: "搜 MCP Registry 与 Claude/Trae/VS Code/Codex/Cursor 的技能",
			Run: func(r *repl, fields []string, _ string) (bool, bool) {
				r.ecosystem(fields)
				return true, false
			},
		},
		{
			Name: "/window", Aliases: []string{"/headful"}, Usage: "/window",
			Help: "切到真实浏览器窗口，能直接看到操作",
			Run: func(r *repl, _ []string, _ string) (bool, bool) {
				r.switchBrowserWindow(false)
				return true, false
			},
		},
		{
			Name: "/headless", Usage: "/headless", Help: "切回无头模式",
			Run: func(r *repl, _ []string, _ string) (bool, bool) {
				r.switchBrowserWindow(true)
				return true, false
			},
		},
		{
			Name: "/new", Usage: "/new", Help: "清空上下文，重新开始",
			Run: func(r *repl, _ []string, _ string) (bool, bool) {
				r.history = nil
				// 同时断开当前会话：下一轮问答重新建一个，不会写进旧会话
				r.sessionID = ""
				r.printf("%s\n", r.dim("  上下文已清空"))
				return true, false
			},
		},
		{
			Name: "/exit", Aliases: []string{"/quit"}, Usage: "/exit", Help: "退出会话",
			Run: func(_ *repl, _ []string, _ string) (bool, bool) { return true, true },
		},
	}
	commandIndex = buildCommandIndex()
	commandReservedNames = buildCommandReservedNames()
}

// commandIndex 命令与别名的统一查找表（键为小写命令名）
var commandIndex map[string]*commandEntry

// commandReservedNames 斜杠技能匹配时需要让出的命令名（不带前导 /）
var commandReservedNames map[string]bool

func buildCommandIndex() map[string]*commandEntry {
	index := make(map[string]*commandEntry, len(commandTable)*2)
	for position := range commandTable {
		entry := &commandTable[position]
		index[strings.ToLower(entry.Name)] = entry
		for _, alias := range entry.Aliases {
			index[strings.ToLower(alias)] = entry
		}
	}
	return index
}

func buildCommandReservedNames() map[string]bool {
	reserved := make(map[string]bool, len(commandTable)*2)
	for _, entry := range commandTable {
		reserved[strings.TrimPrefix(strings.ToLower(entry.Name), "/")] = true
		for _, alias := range entry.Aliases {
			reserved[strings.TrimPrefix(strings.ToLower(alias), "/")] = true
		}
	}
	return reserved
}

// switchModel /model：不带参数列出可选模型并交互选择，/model <名称> 直接切换
func (r *repl) switchModel(fields []string) {
	if r.service == nil {
		r.printf("  %s 服务不可用，无法切换模型\n", r.theme.fail("✗"))
		return
	}
	if len(fields) >= 2 {
		r.applyModelChoice(strings.TrimSpace(strings.Join(fields[1:], " ")))
		return
	}

	view := r.service.Models()
	if len(view.Models) == 0 {
		r.printf("  %s\n", r.dim("没有可用模型：先在环境变量或 Web 控制台配置模型"))
		return
	}
	r.printf("  %s %s\n", r.bold("可用模型"), r.dim("当前："+view.Current))
	for index, name := range view.Models {
		marker := " "
		suffix := ""
		if name == view.Current {
			marker = "*"
			suffix = r.theme.ok("  （当前）")
		}
		r.printf("  %s %s %s%s\n", r.theme.accent(marker), r.cyan(fmt.Sprintf("%d.", index+1)), r.soft(name), suffix)
	}
	if view.ErrMsg != "" {
		r.printf("  %s\n", r.dim("端点模型列表不可用："+truncate(view.ErrMsg, 80)))
	}
	if !r.interactive {
		r.printf("  %s\n", r.dim("用法：/model <编号或模型名>"))
		return
	}

	r.printf("  %s\n", r.dim("选择模型编号或输入模型名（回车取消）"))
	line, ok := r.readPlainLine()
	if !ok {
		return
	}
	choice := strings.TrimSpace(line)
	if choice == "" {
		r.printf("  %s\n", r.dim("已取消"))
		return
	}
	if index, err := strconv.Atoi(choice); err == nil {
		if index < 1 || index > len(view.Models) {
			r.printf("  %s 序号超出范围（1-%d）\n", r.theme.fail("✗"), len(view.Models))
			return
		}
		choice = view.Models[index-1]
	}
	r.applyModelChoice(choice)
}

// applyModelChoice 执行模型切换并提示结果
func (r *repl) applyModelChoice(name string) {
	if err := r.service.SwitchModel(name); err != nil {
		r.printf("  %s 切换模型失败：%v\n", r.theme.fail("✗"), err)
		return
	}
	r.printf("  %s %s\n", r.theme.ok("✓"), r.dim("已切换到模型 "+name))
}

// agentCommand /agent：不带参数列出角色并交互选择，/agent <名> 切换，/agent off 回到主线
func (r *repl) agentCommand(fields []string) {
	if r.service == nil {
		r.printf("  %s 服务不可用，无法切换角色\n", r.theme.fail("✗"))
		return
	}
	if len(fields) >= 2 {
		r.applyAgentChoice(strings.TrimSpace(strings.Join(fields[1:], " ")))
		return
	}

	roles := r.service.Agents()
	if len(roles) == 0 {
		r.printf("  %s\n", r.dim("没有可用角色"))
		return
	}
	r.printf("  %s %s\n", r.bold("子 agent 角色"), r.dim("当前："+r.currentAgentLabel()))
	for index, role := range roles {
		marker := " "
		suffix := ""
		if role.Name == r.activeAgent {
			marker = "*"
			suffix = r.theme.ok("  （当前）")
		}
		title := role.Title
		if title == "" {
			title = role.Description
		}
		r.printf("  %s %s %s %s%s\n", r.theme.accent(marker), r.cyan(fmt.Sprintf("%d.", index+1)),
			r.soft(padWidth(role.Name, 12)), r.dim(truncate(title, 48)), suffix)
	}
	if !r.interactive {
		r.printf("  %s\n", r.dim("用法：/agent <角色名>；/agent off 回到主线"))
		return
	}

	r.printf("  %s\n", r.dim("选择角色编号或名称（0 回到主线，回车取消）"))
	line, ok := r.readPlainLine()
	if !ok {
		return
	}
	choice := strings.TrimSpace(line)
	if choice == "" {
		r.printf("  %s\n", r.dim("已取消"))
		return
	}
	if index, err := strconv.Atoi(choice); err == nil {
		if index == 0 {
			r.applyAgentChoice("off")
			return
		}
		if index < 1 || index > len(roles) {
			r.printf("  %s 序号超出范围（1-%d，0 回到主线）\n", r.theme.fail("✗"), len(roles))
			return
		}
		choice = roles[index-1].Name
	}
	r.applyAgentChoice(choice)
}

// currentAgentLabel 当前角色显示名
func (r *repl) currentAgentLabel() string {
	if r.activeAgent == "" {
		return "主线助手"
	}
	return "角色 " + r.activeAgent
}

// applyAgentChoice 设置或清除当前显式角色
func (r *repl) applyAgentChoice(raw string) {
	name := strings.TrimPrefix(strings.TrimSpace(raw), "/")
	switch strings.ToLower(name) {
	case "off", "none", "main", "0", "reset", "关闭":
		r.activeAgent = ""
		r.printf("  %s %s\n", r.theme.ok("✓"), r.dim("已回到主线助手"))
		return
	}
	role, ok := r.service.FindAgent(name)
	if !ok {
		names := make([]string, 0)
		for _, item := range r.service.Agents() {
			names = append(names, item.Name)
		}
		r.printf("  %s 未知角色 %q，可用：%s\n", r.theme.fail("✗"), name, strings.Join(names, " / "))
		return
	}
	r.activeAgent = role.Name
	title := role.Title
	if title == "" {
		title = role.Description
	}
	r.printf("  %s %s\n", r.theme.ok("✓"),
		r.dim(fmt.Sprintf("已切换到角色 %s（%s），下一轮对话由它执行；/agent off 回到主线", role.Name, title)))
}

// masterError 输出 Master 调用失败并补一句启动提示
func (r *repl) masterError(err error) {
	r.printf("  %s %v\n", r.theme.fail("✗"), err)
	r.printf("  %s\n", r.dim("Master 未启动时先运行 go-stress master；远程地址用 GO_STRESS_MASTER_URL 指定"))
}

// showTasks /task [条数]：查看 Master 上的任务列表
func (r *repl) showTasks(fields []string) {
	limit := 10
	if len(fields) >= 2 {
		if parsed, err := strconv.Atoi(fields[1]); err == nil && parsed > 0 {
			limit = parsed
		}
	}
	payload, err := newMasterClient().call(http.MethodGet, "/api/v1/tasks", nil)
	if err != nil {
		r.masterError(err)
		return
	}
	items := remoteItems(payload, "tasks")
	if len(items) == 0 {
		r.printf("  %s\n", r.dim("Master 上还没有任务"))
		return
	}
	shown := limit
	if shown > len(items) {
		shown = len(items)
	}
	r.printf("  %s %s\n", r.bold("任务"), r.dim(fmt.Sprintf("共 %d 个，展示最近 %d 个", len(items), shown)))
	r.printf("  %s\n", r.dim(fmt.Sprintf("%-22s %-10s %-10s %-8s %-8s %s", "ID", "状态", "协议", "并发", "节点数", "目标")))
	for _, item := range items[:shown] {
		r.printf("  %s %s %s %s %s %s\n",
			r.cyan(padWidth(clipWidth(remoteText(item, "id"), 22), 22)),
			r.soft(padWidth(clipWidth(stateLabel(remoteText(item, "state")), 10), 10)),
			r.dim(padWidth(clipWidth(stateLabel(remoteText(item, "protocol")), 10), 10)),
			r.soft(padWidth(remoteText(item, "total_workers"), 8)),
			r.dim(padWidth(strconv.Itoa(remoteListLen(item, "assigned_slaves")), 8)),
			r.dim(clipWidth(remoteText(item, "target"), 48)))
	}
	r.printf("  %s\n", r.dim("提示：在对话里直接问「看看任务 <id> 的进度」即可查看实时指标"))
}

// showPlans /plan：查看 Master 上的计划列表
func (r *repl) showPlans() {
	payload, err := newMasterClient().call(http.MethodGet, "/api/v1/plans", nil)
	if err != nil {
		r.masterError(err)
		return
	}
	items := remoteItems(payload, "plans")
	if len(items) == 0 {
		r.printf("  %s\n", r.dim("还没有计划：在控制台或用对话创建计划后再查看"))
		return
	}
	r.printf("  %s %s\n", r.bold("计划"), r.dim(fmt.Sprintf("共 %d 个", len(items))))
	r.printf("  %s\n", r.dim(fmt.Sprintf("%-16s %-20s %-6s %-6s %-14s %s", "ID", "名称", "启用", "运行", "阶段", "错误")))
	for _, item := range items {
		r.printf("  %s %s %s %s %s %s\n",
			r.cyan(padWidth(clipWidth(remoteText(item, "id"), 16), 16)),
			r.soft(padWidth(clipWidth(remoteText(item, "name"), 20), 20)),
			r.dim(padWidth(remoteText(item, "enabled"), 6)),
			r.dim(padWidth(remoteText(item, "running"), 6)),
			r.dim(padWidth(clipWidth(remoteText(item, "current_stage", "currentStage"), 14), 14)),
			r.dim(clipWidth(remoteText(item, "last_error", "lastError"), 40)))
	}
	r.printf("  %s\n", r.dim("提示：最近运行任务与阶段进度也可在对话里直接问助手"))
}

// showNodes /node：查看 Master 上的节点列表
func (r *repl) showNodes() {
	payload, err := newMasterClient().call(http.MethodGet, "/api/v1/slaves", nil)
	if err != nil {
		r.masterError(err)
		return
	}
	items := remoteItems(payload, "slaves")
	if len(items) == 0 {
		r.printf("  %s\n", r.dim("还没有节点注册：启动 go-stress slave -master <地址> 后会出现在这里"))
		return
	}
	r.printf("  %s %s\n", r.bold("节点"), r.dim(fmt.Sprintf("共 %d 个", len(items))))
	r.printf("  %s\n", r.dim(fmt.Sprintf("%-22s %-12s %-10s %-16s %-6s %-6s %-5s %s", "ID", "状态", "区域", "地址", "CPU", "内存", "任务", "驱逐")))
	for _, item := range items {
		usage := remoteMap(item, "resource_usage")
		r.printf("  %s %s %s %s %s %s %s %s\n",
			r.cyan(padWidth(clipWidth(remoteText(item, "id"), 22), 22)),
			r.soft(padWidth(clipWidth(stateLabel(remoteText(item, "state")), 12), 12)),
			r.dim(padWidth(clipWidth(remoteText(item, "region"), 10), 10)),
			r.dim(padWidth(clipWidth(remoteText(item, "ip"), 16), 16)),
			r.dim(padWidth(fmt.Sprintf("%.0f%%", remoteNumber(usage, "cpu_percent")), 6)),
			r.dim(padWidth(fmt.Sprintf("%.0f%%", remoteNumber(usage, "memory_percent")), 6)),
			r.soft(padWidth(strconv.Itoa(remoteListLen(item, "running_tasks")), 5)),
			r.dim(remoteText(item, "draining")))
	}
	r.printf("  %s\n", r.dim("提示：节点详情与资源历史可在对话里直接问助手"))
}

// showNotifications /notify [unread|readall]：查看通知中心或全部标记已读
func (r *repl) showNotifications(fields []string) {
	unreadOnly := false
	for _, field := range fields[1:] {
		switch strings.ToLower(field) {
		case "unread", "未读":
			unreadOnly = true
		case "readall", "all", "已读":
			r.markNotificationsRead()
			return
		}
	}
	path := "/api/v1/assistant/notifications?limit=20"
	if unreadOnly {
		path += "&unread=1"
	}
	payload, err := newMasterClient().call(http.MethodGet, path, nil)
	if err != nil {
		r.masterError(err)
		return
	}
	items := remoteItems(payload, "notifications", "items")
	if len(items) == 0 {
		if unreadOnly {
			r.printf("  %s\n", r.dim("没有未读通知"))
		} else {
			r.printf("  %s\n", r.dim("通知中心是空的"))
		}
		return
	}
	r.printf("  %s %s\n", r.bold("通知"), r.dim(fmt.Sprintf("共 %d 条", len(items))))
	for _, item := range items {
		readMark := "未读"
		if remoteText(item, "read") == "是" {
			readMark = "已读"
		}
		r.printf("  %s %s %s %s %s %s\n",
			r.dim(padWidth("["+clipWidth(remoteText(item, "level"), 7)+"]", 9)),
			r.soft(padWidth(clipWidth(remoteText(item, "title"), 28), 28)),
			r.dim(padWidth(clipWidth(remoteText(item, "message"), 40), 40)),
			r.dim(padWidth("来源:"+clipWidth(remoteText(item, "source"), 10), 14)),
			r.dim(padWidth(shortTime(remoteText(item, "at")), 12)),
			r.dim(readMark))
	}
	r.printf("  %s\n", r.dim("用法：/notify unread 只看未读 · /notify readall 全部标记已读"))
}

// markNotificationsRead 通知中心全部标记已读
func (r *repl) markNotificationsRead() {
	payload, err := newMasterClient().call(http.MethodPost, "/api/v1/assistant/notifications", map[string]string{"action": "all_read"})
	if err != nil {
		r.masterError(err)
		return
	}
	if updated := remoteText(payload, "updated"); updated != "" {
		r.printf("  %s %s\n", r.theme.ok("✓"), r.dim("已全部标记为已读（"+updated+" 条）"))
		return
	}
	r.printf("  %s %s\n", r.theme.ok("✓"), r.dim("已全部标记为已读"))
}
