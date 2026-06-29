/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 10:30:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 10:30:00
 * @FilePath: \go-stress\chat\sessions_view.go
 * @Description: 会话标签栏：1/2/3 编号并排，←→ 或鼠标点击切换，x 关闭；非交互终端回退时间分组树
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package chat

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/kamalyes/go-stress/internal/assistant/session"
)

// maxTabTitle 标签上标题最多显示多少列
const maxTabTitle = 18

// sessionGroup 会话的时间分组
type sessionGroup struct {
	Label string
	Metas []session.Meta
}

// groupSessions 按更新时间把会话分到 今天 / 昨天 / 本周 / 更早
//
// metas 已按更新时间倒序，这里只做切分，不重新排序：
// 编号顺序必须与 /open 序号一致，用户看到的 1、2、3 就是可切换的序号
func groupSessions(metas []session.Meta, now time.Time) []sessionGroup {
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	yesterday := today.AddDate(0, 0, -1)
	weekStart := today.AddDate(0, 0, -6)

	groups := []sessionGroup{
		{Label: "今天"},
		{Label: "昨天"},
		{Label: "本周"},
		{Label: "更早"},
	}
	for _, meta := range metas {
		switch updated := meta.UpdatedAt.In(now.Location()); {
		case !updated.Before(today):
			groups[0].Metas = append(groups[0].Metas, meta)
		case !updated.Before(yesterday):
			groups[1].Metas = append(groups[1].Metas, meta)
		case !updated.Before(weekStart):
			groups[2].Metas = append(groups[2].Metas, meta)
		default:
			groups[3].Metas = append(groups[3].Metas, meta)
		}
	}

	out := make([]sessionGroup, 0, len(groups))
	for _, group := range groups {
		if len(group.Metas) > 0 {
			out = append(out, group)
		}
	}
	return out
}

// sessionTimeLabel 会话时间：今天只给时分，昨天带前缀，跨年给完整日期
func sessionTimeLabel(at, now time.Time) string {
	at = at.In(now.Location())
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location())
	switch {
	case !at.Before(today):
		return at.Format("15:04")
	case at.Year() == now.Year():
		return at.Format("01-02 15:04")
	}
	return at.Format("2006-01-02")
}

// printSessionTree 非交互终端下的时间分组树形列表
func (r *repl) printSessionTree(metas []session.Meta) {
	now := time.Now()
	r.printf("\n  %s %s\n", r.theme.accent("历史会话"),
		r.dim(fmt.Sprintf("共 %d 个 · /open 序号 切换 · /rm 序号 删除", len(metas))))

	index := 0
	for _, group := range groupSessions(metas, now) {
		r.printf("  %s %s\n", r.theme.accent("▾"),
			r.bold(group.Label)+r.dim(fmt.Sprintf(" · %d", len(group.Metas))))
		for position, meta := range group.Metas {
			index++
			glyph := "├─"
			if position == len(group.Metas)-1 {
				glyph = "└─"
			}
			mark := " "
			if meta.ID == r.sessionID {
				mark = r.theme.ok("●")
			}
			r.printf("   %s %s %s %s\n", mark, r.dim(glyph),
				r.soft(fmt.Sprintf("%2d)", index)),
				r.bold(clipWidth(meta.Title, 34))+
					r.dim(fmt.Sprintf("  · %d 条 · %s", meta.Turns, sessionTimeLabel(meta.UpdatedAt, now))))
		}
	}
	r.printf("\n")
}

// tabSpan 标签在屏幕上的列范围（0 基），鼠标点击用
type tabSpan struct {
	Start, End int
	Index      int
}

// renderTabBar 渲染标签栏
//
// 只对纯文本做宽度计算，颜色最后整段套上：夹着转义序列算宽度，
// 中文标题和鼠标命中范围都会歪
func renderTabBar(t theme, metas []session.Meta, selected int, currentID string, width int) (string, []tabSpan) {
	if len(metas) == 0 || width <= 0 {
		return "", nil
	}
	if selected < 0 {
		selected = 0
	}
	if selected >= len(metas) {
		selected = len(metas) - 1
	}

	type piece struct {
		plain string
		width int
	}
	pieces := make([]piece, len(metas))
	for index, meta := range metas {
		marker := " "
		if meta.ID == currentID {
			marker = "●"
		}
		plain := fmt.Sprintf(" %s%d %s × ", marker, index+1, clipWidth(meta.Title, maxTabTitle))
		pieces[index] = piece{plain: plain, width: textWidth(plain)}
	}

	// 预留左右翻页指示与分隔线，避免标签栏折行把鼠标行号顶掉
	available := width - 6
	if available < 10 {
		available = 10
	}
	// 围绕选中项开窗：先保证选中项在视野里，再往右装到放不下为止
	start := 0
	for start < selected {
		total := 0
		for index := start; index <= selected; index++ {
			total += pieces[index].width
			if index < selected {
				total++ // 标签之间的分隔线
			}
		}
		if total <= available {
			break
		}
		start++
	}
	end := selected + 1
	total := 0
	for index := start; index < end; index++ {
		total += pieces[index].width
		if index > start {
			total++
		}
	}
	for end < len(metas) && total+pieces[end].width+1 <= available {
		total += pieces[end].width + 1
		end++
	}

	var builder strings.Builder
	spans := make([]tabSpan, 0, end-start)
	column := 0
	if start > 0 {
		builder.WriteString(t.dim("‹"))
		column++
	}
	for index := start; index < end; index++ {
		plain := pieces[index].plain
		span := tabSpan{Start: column, End: column + pieces[index].width, Index: index}
		spans = append(spans, span)
		if index == selected {
			builder.WriteString(t.badge(plain))
		} else if metas[index].ID == currentID {
			builder.WriteString(t.soft(plain))
		} else {
			builder.WriteString(t.dim(plain))
		}
		column += pieces[index].width
		// 标签之间的分隔线，等宽视觉
		if index < end-1 {
			builder.WriteString(t.dim("│"))
			column++
		}
	}
	if end < len(metas) {
		builder.WriteString(t.dim("›+" + strconv.Itoa(len(metas)-end)))
	}
	return builder.String(), spans
}

// sessionView 标签栏视图的运行时状态
type sessionView struct {
	r        *repl
	screen   *screen
	metas    []session.Meta
	selected int
	// pendingClose 第一次按 x 只是让用户确认，第二次才真的删
	pendingClose bool
	status       string
	// previews 会话预览缓存：来回切换时不必反复读文件
	previews map[string][]string
}

// pickSession 打开标签栏并返回用户选中的会话；返回 nil 表示直接退出
func (r *repl) pickSession(metas []session.Meta) *session.Meta {
	if len(metas) == 0 {
		return nil
	}
	sc, err := newScreen(r.inFile, r.outFile)
	if err != nil {
		// raw 模式开不起来时退到树形打印，功能不丢
		r.printf("  %s\n", r.dim("当前终端不支持全屏交互，已改用列表："))
		r.printSessionTree(metas)
		return nil
	}
	defer sc.close()

	view := &sessionView{r: r, screen: sc, metas: metas, previews: map[string][]string{}}
	for index, meta := range metas {
		if meta.ID == r.sessionID {
			view.selected = index
		}
	}
	view.render()

	for {
		event, ok := r.keys.readKey()
		if !ok {
			return nil
		}
		switch event.Kind {
		case keyEsc, keyCtrlC:
			r.sessionChoices = view.metas
			return nil
		case keyLeft, keyUp:
			view.move(-1)
		case keyRight, keyDown, keyTab:
			view.move(1)
		case keyEnter:
			chosen := view.metas[view.selected]
			r.sessionChoices = view.metas
			return &chosen
		case keyMouse:
			view.handleMouse(event.Mouse)
		case keyRune:
			switch event.Rune {
			case 'q':
				r.sessionChoices = view.metas
				return nil
			case 'h':
				view.move(-1)
			case 'l':
				view.move(1)
			case 'x':
				view.requestClose()
			case 'r':
				view.reload()
			default:
				if event.Rune >= '1' && event.Rune <= '9' {
					view.jump(int(event.Rune - '1'))
				}
			}
		}
		view.render()
	}
}

// move 左右切换标签，到头后循环
func (v *sessionView) move(step int) {
	if len(v.metas) == 0 {
		return
	}
	v.selected = (v.selected + step + len(v.metas)) % len(v.metas)
	v.pendingClose = false
	v.status = ""
}

// jump 数字键直达
func (v *sessionView) jump(index int) {
	if index < 0 || index >= len(v.metas) {
		return
	}
	v.selected = index
	v.pendingClose = false
	v.status = ""
}

// requestClose 两步确认关闭：第一次提示，第二次删除
func (v *sessionView) requestClose() {
	if len(v.metas) == 0 {
		return
	}
	target := v.metas[v.selected]
	if !v.pendingClose {
		v.pendingClose = true
		v.status = "再按一次 x 关闭「" + clipWidth(target.Title, maxTabTitle) + "」（删除本地记录）"
		return
	}

	if err := v.r.service.DeleteSession(target.ID); err != nil {
		v.status = "关闭失败：" + err.Error()
		v.pendingClose = false
		return
	}
	if v.r.sessionID == target.ID {
		// 关掉的就是当前会话：上下文一并清空，避免下一轮又写回已删除的文件
		v.r.sessionID = ""
		v.r.history = nil
	}
	v.metas = append(v.metas[:v.selected], v.metas[v.selected+1:]...)
	if v.selected >= len(v.metas) {
		v.selected = len(v.metas) - 1
	}
	if v.selected < 0 {
		v.selected = 0
	}
	delete(v.previews, target.ID)
	v.pendingClose = false
	v.status = "已关闭「" + clipWidth(target.Title, maxTabTitle) + "」"
}

// reload 重新读会话列表：控制台刚聊完的会话这里刷新就能看到
func (v *sessionView) reload() {
	metas, err := v.r.service.ListSessions()
	if err != nil {
		v.status = "刷新失败：" + err.Error()
		return
	}
	v.metas = metas
	v.previews = map[string][]string{}
	if v.selected >= len(v.metas) {
		v.selected = len(v.metas) - 1
	}
	if v.selected < 0 {
		v.selected = 0
	}
	v.status = "已刷新"
}

// handleMouse 鼠标点击标签切换、滚轮左右翻
func (v *sessionView) handleMouse(mouse mouseEvent) {
	if mouse.Wheel != 0 {
		v.move(mouse.Wheel)
		return
	}
	if !mouse.Press || mouse.Y != 1 {
		return
	}
	_, spans := renderTabBar(v.r.theme, v.metas, v.selected, v.r.sessionID, v.width())
	for _, span := range spans {
		// SGR 坐标从 1 开始，内部列号从 0 开始
		if mouse.X-1 >= span.Start && mouse.X-1 < span.End {
			v.jump(span.Index)
			return
		}
	}
}

// width 当前可用列数
func (v *sessionView) width() int {
	width, _ := v.screen.dimensions()
	return width
}

// render 画一整帧：标签栏 + 预览 + 操作提示
func (v *sessionView) render() {
	width, height := v.screen.dimensions()
	lines := make([]string, 0, height)

	bar, _ := renderTabBar(v.r.theme, v.metas, v.selected, v.r.sessionID, width)
	lines = append(lines, bar)
	lines = append(lines, v.r.theme.rule(width))

	if len(v.metas) == 0 {
		lines = append(lines, "  "+v.r.dim("没有会话了，按 Esc 返回"))
		v.screen.draw(lines)
		return
	}

	meta := v.metas[v.selected]
	current := ""
	if meta.ID == v.r.sessionID {
		current = v.r.theme.ok("（当前会话）")
	}
	lines = append(lines, " "+v.r.theme.strong(clipWidth(meta.Title, width-14))+current+
		v.r.dim(fmt.Sprintf(" · %d 条 · %s", meta.Turns, sessionTimeLabel(meta.UpdatedAt, time.Now()))))
	lines = append(lines, "")

	preview := v.preview(meta, width)
	// 标签栏、分隔线、会话信息、空行固定四行，底部还有状态与提示两行
	available := height - 6
	if available < 1 {
		available = 1
	}
	if len(preview) > available {
		preview = preview[len(preview)-available:]
	}
	lines = append(lines, preview...)

	for len(lines) < height-2 {
		lines = append(lines, "")
	}
	if v.status != "" {
		lines = append(lines, " "+v.r.theme.fail(v.status))
	} else {
		lines = append(lines, "")
	}
	lines = append(lines, " "+v.r.dim("←/→ 或 1-9 切换 · 鼠标点标签 · Enter 进入 · x 关闭 · r 刷新 · Esc 返回"))

	v.screen.draw(lines)
}

// preview 取会话最近几轮的摘要行
func (v *sessionView) preview(meta session.Meta, width int) []string {
	lines, ok := v.previews[meta.ID]
	if ok {
		return lines
	}

	turns, err := v.r.service.SessionTurns(meta.ID)
	if err != nil {
		lines = []string{"  " + v.r.dim("读取会话失败："+err.Error())}
		v.previews[meta.ID] = lines
		return lines
	}
	if len(turns) == 0 {
		lines = []string{"  " + v.r.dim("（空会话）")}
		v.previews[meta.ID] = lines
		return lines
	}

	// 只取最近 8 轮：标签栏是用来挑会话的，不是读全文
	start := 0
	if len(turns) > 8 {
		start = len(turns) - 8
	}
	lines = make([]string, 0, len(turns)-start)
	for _, turn := range turns[start:] {
		marker, style := "❯", v.r.theme.accent
		if turn.Role == "assistant" {
			marker, style = "⏺", v.r.theme.soft
		}
		text := strings.TrimSpace(strings.SplitN(turn.Content, "\n", 2)[0])
		if text == "" {
			text = "（空）"
		}
		lines = append(lines, " "+v.r.theme.dim(marker)+" "+style(clipWidth(text, width-4)))
	}
	v.previews[meta.ID] = lines
	return lines
}
