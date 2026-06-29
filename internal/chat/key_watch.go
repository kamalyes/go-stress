package chat

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/kamalyes/go-stress/internal/assistant"
)

// keyWatcher 模型回复期间监听键盘：Esc 中断当前回复，其它可见字符记为提前输入，下一轮输入框里预填
//
// 终端处于 cbreak 模式（关行缓冲与回显，保留 Ctrl+C 信号与输出换行），停止时恢复原模式，
// 审批询问等需要按行读输入的地方先停再开
type keyWatcher struct {
	stop    chan struct{}
	done    chan struct{}
	restore func()
}

// startKeyWatch 开始监听；非交互终端或拿不到 cbreak 模式时返回 nil
func (r *repl) startKeyWatch() *keyWatcher {
	if !r.lineEditorEnabled() {
		return nil
	}
	restore, err := enterCbreak(r.inFile)
	if err != nil {
		return nil
	}
	w := &keyWatcher{stop: make(chan struct{}), done: make(chan struct{}), restore: restore}
	go func() {
		defer close(w.done)
		for {
			event, ok := r.keys.pollKey(w.stop)
			if !ok {
				return
			}
			switch event.Kind {
			case keyEsc:
				if r.handleInterrupt() {
					r.spinStop()
				}
			case keyRune:
				if unicode.IsPrint(event.Rune) {
					r.appendTypeAhead(string(event.Rune))
				}
			case keyPaste:
				r.appendTypeAhead(event.Text)
			case keyBackspace:
				r.trimTypeAhead()
			}
		}
	}()
	return w
}

// stopKeyWatch 停止监听并恢复终端模式；可对 nil 调用
func (w *keyWatcher) stopKeyWatch() {
	if w == nil {
		return
	}
	close(w.stop)
	<-w.done
	w.restore()
}

func (r *repl) appendTypeAhead(text string) {
	r.mu.Lock()
	r.typeAhead = append(r.typeAhead, []rune(text)...)
	r.mu.Unlock()
}

func (r *repl) trimTypeAhead() {
	r.mu.Lock()
	if n := len(r.typeAhead); n > 0 {
		r.typeAhead = r.typeAhead[:n-1]
	}
	r.mu.Unlock()
}

// takeTypeAhead 取走提前输入的内容，交给下一轮输入框
func (r *repl) takeTypeAhead() string {
	r.mu.Lock()
	defer r.mu.Unlock()
	text := string(r.typeAhead)
	r.typeAhead = nil
	return text
}

// approvalModes Shift+Tab 的切换顺序与说明；自定义模式只能在配置文件里设，不进轮换
var approvalModes = []struct {
	mode, label, help string
}{
	{assistant.ApprovalModeManual, "手动审批", "白名单外的操作逐次询问"},
	{assistant.ApprovalModeAuto, "自动审批", "白名单外直接放行并记录审计"},
	{assistant.ApprovalModeFull, "完全访问", "不经审批直接执行"},
}

func approvalLabel(mode string) string {
	for _, item := range approvalModes {
		if item.mode == mode {
			return item.label
		}
	}
	return "自定义审批"
}

// cycleApprovalMode Shift+Tab 切到下一个审批模式并落盘（与 Web 控制台同一份配置），返回页脚提示
func (r *repl) cycleApprovalMode() string {
	current := r.service.ApprovalMode()
	next := approvalModes[0]
	for i, item := range approvalModes {
		if item.mode == current {
			next = approvalModes[(i+1)%len(approvalModes)]
			break
		}
	}
	if err := r.service.SetApprovalMode(next.mode); err != nil {
		return "切换审批模式失败：" + err.Error()
	}
	return "审批模式：" + next.label + " · " + next.help
}

// statusRight 页脚右侧：当前模型与审批模式
func (r *repl) statusRight() string {
	model := fmt.Sprint(r.service.SettingsView()["model"])
	return model + " · " + approvalLabel(r.service.ApprovalMode())
}

// printLastTool 打印上一条工具结果全文（Ctrl+O 与 /last）
func (r *repl) printLastTool() {
	if strings.TrimSpace(r.lastTool) == "" {
		r.printf("%s\n", r.dim("  还没有工具结果"))
		return
	}
	r.printf("%s\n", r.lastTool)
}
