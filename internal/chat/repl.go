/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 16:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 16:00:00
 * @FilePath: \go-stress\chat\repl.go
 * @Description: 终端交互式会话（go-stress chat）：像 Claude Code 一样在命令行里写用例、试跑、看报告
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package chat

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/assistant"
	"github.com/kamalyes/go-stress/internal/assistant/session"
	"github.com/kamalyes/go-stress/internal/mcp"
)

// Options 会话启动参数
type Options struct {
	Version  string
	RunsDir  string
	Settings assistant.Settings
	In       io.Reader
	Out      io.Writer
	// Fake 使用进程内假模型，不连真实厂商
	//
	// 用途：没有 API Key 时演示与自测整条终端体验（思考动效、工具调用、
	// 流式正文、代码块边框），也方便 CI 做端到端冒烟
	Fake bool
	// WorkDir 文件与命令工具的活动目录；为空表示当前工作目录
	//
	// 所有读写与命令执行都被限制在这个目录内，避免模型手滑改到系统文件
	WorkDir string
}

// Run 启动交互式会话，直到用户退出或输入结束
func Run(opts Options) error {
	if opts.In == nil {
		opts.In = os.Stdin
	}
	if opts.Out == nil {
		opts.Out = os.Stdout
	}

	// 假模型必须在构造 Service 之前替换配置：Service 会按 BaseURL 建客户端
	if opts.Fake {
		model, err := StartFakeModel()
		if err != nil {
			return err
		}
		defer model.Close()
		opts.Settings.BaseURL = model.BaseURL()
		opts.Settings.Model = "go-stress-fake"
		opts.Settings.ConfigPath = "" // 不读也不写真实配置文件
		if opts.Settings.Timeout <= 0 {
			opts.Settings.Timeout = 30 * time.Second
		}
	}

	// 终端没有控制台的 .env：浏览器工具默认打开，显式设成 0 才关
	//
	// 之前命令行里根本不存在 browser_* 工具，模型只能回答「我没有浏览器」，
	// 想让它抓页面的人得先知道去翻环境变量；这里把默认值改成与 Master 一致
	if strings.TrimSpace(os.Getenv(mcp.BrowserEnabledEnv)) == "" {
		_ = os.Setenv(mcp.BrowserEnabledEnv, "1")
	}

	toolbox := mcp.NewServer(logger.NewEmptyLogger(), opts.Version)
	toolbox.SetRunsDir(opts.RunsDir)
	toolbox.SetWorkDir(opts.WorkDir)
	service := assistant.New(opts.Settings, toolbox, logger.NewEmptyLogger())
	if !service.Configured() {
		return errors.New("AI 助手未配置模型：先设置 GO_STRESS_LLM_BASE_URL 与 GO_STRESS_LLM_MODEL" +
			"（密钥视服务而定），或在 Web 控制台「AI 助手 → 模型设置」里保存；" +
			"想先看终端效果可以加 -fake")
	}
	// 终端同样支持授权：白名单外域名就地询问，而不是直接失败
	service.EnableApprovals()

	session := &repl{
		service:     service,
		toolbox:     toolbox,
		out:         opts.Out,
		color:       colorEnabled(opts.Out),
		interactive: isTerminal(opts.In),
	}
	session.theme = newTheme(session.color)
	// 动效只在交互式终端里开：管道输入时 \r 与转义序列会把日志搅乱
	session.anim = session.interactive && session.color
	if session.interactive {
		// 交互终端只保留一个输入消费者：全屏标签栏与行输入共用它，
		// 否则 raw 界面结束后残留的读取协程会抢走用户接下来的输入
		session.keys = newKeyReader(opts.In)
		session.inFile = fileOf(opts.In)
		session.outFile = fileOf(opts.Out)
	}
	return session.loop(opts.In)
}

// Configured 当前环境（环境变量 + 已保存的设置文件）是否配好可用模型
//
// 供「裸跑 go-stress 直接进 AI 会话」判断：没配模型时应当回落到用法说明，
// 而不是把用户丢进一个只会报错的 REPL
func Configured(settings assistant.Settings) bool {
	service := assistant.New(settings, mcp.NewServer(logger.NewEmptyLogger(), ""), logger.NewEmptyLogger())
	return service.Configured()
}

// repl 一次终端会话的全部状态
type repl struct {
	service *assistant.Service
	toolbox *mcp.Server
	out     io.Writer
	color   bool
	// interactive 标准输入是终端时才打印提示符，管道输入保持输出干净
	interactive bool
	theme       theme
	// anim 是否播放等待动效（交互式终端且支持颜色）
	anim bool

	history  []assistant.Turn
	lastTool string
	// activeSkill 手动启用的技能名（/api-case 或 /skill api-case），空串表示按提问自动匹配
	activeSkill string
	// sessionID 当前落盘的会话；为空时下一轮问答自动新建
	sessionID string
	// sessionChoices /sessions 列出的会话，编号给 /open 用
	sessionChoices []session.Meta
	// scanner 非交互管道的行输入器
	scanner *bufio.Scanner
	// keys 交互终端的唯一输入源；全屏标签栏也用它读按键
	keys *keyReader
	// inFile / outFile 仅在两者都是终端时用于全屏界面
	inFile, outFile *os.File

	mu      sync.Mutex
	cancel  context.CancelFunc
	running bool

	// 等待动效状态，由 mu 保护
	spin     *spinnerState
	spinLine bool // 当前光标所在行是否是动效行（需要先清行再输出）
}

// spinnerState 一次等待动效的生命周期
type spinnerState struct {
	label string
	stop  chan struct{}
	done  chan struct{}
}

func (r *repl) loop(in io.Reader) error {
	r.banner()
	defer r.printf("\n  %s %s\n", r.theme.accent("✻"), r.dim("会话结束"))

	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(signals)

	done := make(chan struct{})
	defer close(done)
	go func() {
		for {
			select {
			case <-done:
				return
			case <-signals:
				if r.handleInterrupt() {
					r.printf("\n%s\n", r.dim("  已取消当前响应"))
					continue
				}
				// 空闲时 Ctrl-C 直接退出：此时正卡在终端读取上，取消信号救不了
				if r.interactive {
					r.printf("\n")
					os.Exit(0)
				}
			}
		}
	}()

	// 非交互输入（管道/测试）仍走 Scanner；交互终端由 keys 统一读取
	if !r.interactive {
		scanner := bufio.NewScanner(in)
		scanner.Buffer(make([]byte, 64*1024), 4<<20)
		r.scanner = scanner
	}

	for {
		if r.interactive {
			r.printf("\n%s ", r.theme.accentBold("❯"))
		}
		line, ok := r.readLine()
		if !ok {
			break
		}
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		// /技能名 [提问]：与 Web 斜杠面板一致，命中技能就启用并把剩余正文交给本轮
		if question, handled := r.resolveSkillCommand(line); handled {
			if question == "" {
				continue
			}
			line = question
		}
		if handled, quit := r.command(line); quit {
			return nil
		} else if handled {
			continue
		}

		if err := r.turn(line); err != nil {
			if errors.Is(err, context.Canceled) {
				r.printf("\n%s\n", r.dim("  已取消当前响应"))
				continue
			}
			r.printf("\n  %s %v\n", r.red("✗"), err)
		}
	}

	return nil
}

// turn 跑一轮完整会话：写用例 → 工具调用 → 结论
//
// 等待模型期间显示 Claude Code 式的旋转动效：模型首字可能要等好几秒，
// 没有任何反馈时看起来就像卡死；一旦有可见输出（正文/工具行）就停掉动效，
// 让出终端行给真正的内容
func (r *repl) turn(input string) error {
	images, notes := collectImages(input)
	for _, note := range notes {
		r.printf("  %s\n", r.dim("↳ "+note))
	}
	if len(images) > 0 {
		r.printf("  %s\n", r.dim(fmt.Sprintf("↳ 已附加 %d 张图片", len(images))))
	}
	r.history = append(r.history, assistant.Turn{Role: "user", Content: input, Images: images})

	ctx, cancel := context.WithCancel(context.Background())
	r.setCancel(cancel)
	defer r.setCancel(nil)
	defer cancel()
	defer r.spinStop()

	renderer := newStreamRenderer(r.out, r.color)
	answer := ""
	started := time.Now()
	// 与 Web 会话落盘同构：保留步数、耗时、token 与工具过程，控制台打开同一会话时不缺内容
	toolRecords := make([]assistant.ToolRecord, 0, 4)
	pendingArgs := make(map[string]string, 4)
	var done assistant.Event

	if r.activeSkill != "" {
		r.printf("  %s\n", r.dim("↳ 使用技能 /"+r.activeSkill))
	}
	r.spinStart(thinkingStages[0].label, "esc 中断")

	err := r.service.RunSessionWithSkill(ctx, r.history, r.activeSkill, func(event assistant.Event) {
		assistant.CollectToolRecord(&toolRecords, pendingArgs, event)
		switch event.Type {
		case "meta":
			// 技能是按提问自动命中的：说一声，用户才知道这轮换了规则
			if event.SkillAuto && event.Skill != "" {
				r.printf("  %s\n", r.dim("↳ 自动启用技能 /"+event.Skill))
			}

		case "reasoning":
			// 推理片段：Claude Code 也会把它与正文分开显示
			r.spinStop()
			renderer.reasoning(event.Delta)

		case "text":
			r.spinStop()
			renderer.write(event.Delta)

		case "tool_start":
			r.spinStop()
			renderer.closeParagraph()
			if args := formatToolArgs(event.Name, event.Arguments); args != "" {
				r.printf("  %s %s %s\n", r.theme.accentBold("⏺"), r.theme.soft(event.Name), r.theme.dim(args))
			} else {
				r.printf("  %s %s\n", r.theme.accentBold("⏺"), r.theme.soft(event.Name))
			}
			// 工具执行同样是等待：本地跑一次压测/解析可能要几秒
			r.spinStart("执行中", "esc 中断")

		case "tool_end":
			r.spinStop()
			r.lastTool = event.Content
			ok := event.OK == nil || *event.OK
			mark := r.theme.ok("✓")
			if !ok {
				mark = r.theme.fail("✗")
			}
			// 超过 1s 的工具调用用橙色提醒：慢工具往往就是问题所在
			elapsed := r.theme.dim(formatElapsed(event.ElapsedMS))
			if event.ElapsedMS >= 1000 {
				elapsed = r.theme.accent(formatElapsed(event.ElapsedMS))
			}
			r.printf("    %s %s %s %s\n", r.theme.dim("⎿"), mark, r.theme.soft(event.Name), elapsed)
			if !ok {
				// 失败时让小宠物出来说句话，终端里也有情绪
				r.printf("    %s\n", r.theme.fail(petAngryLine(event.Name)))
			}
			if event.Direct {
				// 直出模式下结果马上会作为正文完整给出，不再重复「输出 N 行」
				r.printf("    %s\n", r.theme.dim("已直接输出结果"))
			} else if !r.printDetailResult(event) {
				r.printToolResult(event, ok)
			}
			// 浏览器操作后补一行当前页面，终端里也能确认它停在哪
			if strings.HasPrefix(event.Name, "browser_") {
				r.printBrowserPage()
			}

		case "approval":
			// 浏览器要访问白名单外域名：终端里就地询问，回答完再放工具继续
			r.spinStop()
			renderer.closeParagraph()
			r.handleApproval(event.Approval)

		case "done":
			r.spinStop()
			done = event
			answer = event.Answer
			renderer.closeParagraph()
			r.printf("  %s %s\n", r.theme.accent("⏱"), footerLine(r.theme, event))

		case "error":
			r.spinStop()
			renderer.closeParagraph()
			r.printf("  %s %s\n", r.theme.fail("✗"), event.Message)
		}
	})

	if err != nil {
		return err
	}
	if strings.TrimSpace(answer) != "" {
		r.history = append(r.history, assistant.Turn{Role: "assistant", Content: answer})
		// 落盘：命令行聊过的会话也能在 /sessions 与控制台里看到并切回来
		if saved, saveErr := r.service.AppendSessionResult(r.sessionID, assistant.SessionTurnInput{
			Question:  input,
			Images:    images,
			Answer:    answer,
			Steps:     done.Steps,
			ToolCalls: done.ToolCalls,
			ElapsedMS: time.Since(started).Milliseconds(),
			Usage:     done.Usage,
			Direct:    done.Direct,
			Tools:     toolRecords,
		}); saveErr == nil {
			r.sessionID = saved.ID
		}
		// 与 Web 控制台一致：轮次结束自动提炼长期记忆，失败只影响记忆
		go r.service.AutoRemember(input, answer)
	}
	return nil
}

// handleApproval 终端内联授权：y 本会话 / a 永久 / 其它一律拒绝
func (r *repl) handleApproval(prompt *assistant.ApprovalPrompt) {
	if prompt == nil {
		return
	}

	allowed, scope := false, ""
	if prompt.Kind == "tool" {
		r.printf("\n  %s 需要授权：模型要执行 %s\n", r.theme.accent("⚠"), r.bold(prompt.Tool))
	} else {
		r.printf("\n  %s 需要授权：浏览器要访问 %s\n", r.theme.accent("⚠"), r.bold(prompt.Host))
	}
	if prompt.Command != "" {
		r.printf("    %s\n", r.dim("将执行: "+prompt.Command))
	}
	if prompt.Path != "" {
		r.printf("    %s\n", r.dim("将修改: "+prompt.Path))
	}
	for _, warning := range prompt.Warnings {
		r.printf("    %s\n", r.theme.fail("危险: "+warning))
	}
	r.printf("    %s\n", r.dim(fmt.Sprintf("工具 %s · %d 秒内有效", prompt.Tool, prompt.TimeoutSeconds)))
	if r.interactive {
		r.printf("    %s ", r.theme.soft("[y] 允许本会话  [a] 永久允许  [n] 拒绝（默认）>"))
		if answer, ok := r.readLine(); ok {
			switch strings.ToLower(strings.TrimSpace(answer)) {
			case "y", "yes":
				allowed, scope = true, "session"
			case "a", "always":
				allowed, scope = true, "always"
			}
		}
	}

	if !r.service.ResolveApproval(prompt.ID, allowed, scope, "", "") {
		r.printf("    %s\n", r.dim("授权请求已过期"))
		return
	}
	if allowed {
		r.printf("    %s\n", r.theme.ok("已允许"))
		return
	}
	r.printf("    %s\n", r.theme.fail("已拒绝"))
}

// printToolResult 结果只给摘要，全文留在 /last，避免终端被 JSON 冲爆
func (r *repl) printToolResult(event assistant.Event, ok bool) {
	content := strings.TrimSpace(event.Content)
	if content == "" {
		return
	}
	if !ok {
		for index, line := range firstLines(content, 6) {
			if index == 0 {
				r.printf("    %s\n", r.red(line))
				continue
			}
			r.printf("    %s\n", r.dim(line))
		}
		return
	}

	hint := fmt.Sprintf("输出 %d 行（/last 查看全文）", countLines(content))
	if looksLikeYAML(content) {
		hint = "已生成 YAML 配置（/last 查看全文）"
	}
	if event.Truncated {
		hint += " · 已截断"
	}
	r.printf("    %s\n", r.dim(hint))
}

// logoLines ASCII 大字标：GOS 的 ANSI Shadow 字形，逐行分段渐变后像一块霓虹招牌
var logoLines = []string{
	" ██████╗  ██████╗ ███████╗",
	"██╔════╝ ██╔═══██╗██╔════╝",
	"██║  ███╗██║   ██║███████╗",
	"██║   ██║██║   ██║╚════██║",
	"╚██████╔╝╚██████╔╝███████║",
	" ╚═════╝  ╚═════╝ ╚══════╝",
}

// minLogoWidth 低于该列数就不画字标：窄终端里大字会折行，反而更丑
const minLogoWidth = 46

func (r *repl) banner() {
	view := r.service.SettingsView()
	model := fmt.Sprint(view["model"])

	r.printf("\n")
	if r.color {
		if width := terminalWidth(r.out); width == 0 || width >= minLogoWidth {
			r.printLogo()
		}
	}

	// OMP 式分段：反色徽章 + 箭头 + 渐变标题
	r.printf("  %s %s %s %s\n",
		r.theme.badge(" GOS "),
		r.theme.dim("▶"),
		r.theme.gradient("go-stress chat", titleStops),
		r.theme.dim("▶ "+model))
	r.printf("  %s\n", r.theme.dim("端点 ")+r.theme.soft(fmt.Sprint(view["base_url"])))
	r.printf("  %s\n", r.theme.dim("报告 ")+r.theme.soft(r.toolbox.RunsDir())+
		r.theme.dim(fmt.Sprintf(" · %d 个工具", len(r.toolbox.Specs()))))
	r.printf("  %s\n", r.theme.dim("/help 命令 · /tools 工具 · /sessions 会话标签栏 · /ecosystem 找技能 · /window 真实窗口"))
	// 有历史会话就把入口露出来：不然没人知道 /sessions 能接着聊
	if metas, err := r.service.ListSessions(); err == nil && len(metas) > 0 {
		r.sessionChoices = metas
		r.printf("  %s\n", r.theme.dim(fmt.Sprintf(
			"/sessions 切回之前的会话（%d 个）· 最近：%s", len(metas), metas[0].Title)))
	}
	r.printf("\n  %s\n\n", r.theme.rule(58))
}

// printLogo 逐行打印字标：每行取渐变的一小段，六行拼成一条对角光带
//
// 交互终端里行间稍作停顿，像启动时点亮招牌；管道输出一次性写完
func (r *repl) printLogo() {
	for index, line := range logoLines {
		from := float64(index) / float64(len(logoLines))
		to := float64(index+1) / float64(len(logoLines))
		r.printf("  %s\n", r.theme.gradientFrom(line, titleStops, from, to))
		if r.anim {
			time.Sleep(28 * time.Millisecond)
		}
	}
	r.printf("\n")
}

func (r *repl) command(line string) (handled bool, quit bool) {
	switch line {
	case "exit", "quit":
		return true, true
	}
	if !strings.HasPrefix(line, "/") {
		return false, false
	}

	fields := strings.Fields(line)
	switch fields[0] {
	case "/exit", "/quit":
		return true, true
	case "/help":
		r.help()
	case "/tools":
		r.tools()
	case "/config":
		r.config()
	case "/last":
		if strings.TrimSpace(r.lastTool) == "" {
			r.printf("%s\n", r.dim("  还没有工具结果"))
		} else {
			r.printf("%s\n", r.lastTool)
		}
	case "/new":
		r.history = nil
		// 同时断开当前会话：下一轮问答重新建一个，不会写进旧会话
		r.sessionID = ""
		r.printf("%s\n", r.dim("  上下文已清空"))
	case "/memory", "/mem":
		r.memories()
	case "/remember":
		text := strings.TrimSpace(strings.TrimPrefix(line, "/remember"))
		if text == "" {
			r.printf("  %s\n", r.dim("用法：/remember 要长期记住的内容（与 Web 输入框共用同一份记忆）"))
			break
		}
		if r.service == nil {
			r.printf("  %s\n", r.theme.fail("✗ 服务不可用，无法写入记忆"))
			break
		}
		saved, err := r.service.Remember(text, "")
		if err != nil {
			r.printf("  %s\n", r.theme.fail("✗ 写入记忆失败："+err.Error()))
			break
		}
		r.printf("  %s %s\n", r.theme.ok("✓"), r.dim(fmt.Sprintf("已记住 [%s] %s", saved.Kind, saved.Text)))
	case "/skills":
		r.listSkills()
	case "/skill":
		r.switchSkill(strings.TrimSpace(strings.TrimPrefix(line, "/skill")))
	case "/sessions", "/ls":
		r.listSessions()
	case "/open":
		r.openSession(fields)
	case "/rm":
		r.removeSession(fields)
	case "/ecosystem", "/eco":
		r.ecosystem(fields)
	case "/window", "/headful":
		r.switchBrowserWindow(false)
	case "/headless":
		r.switchBrowserWindow(true)
	default:
		r.printf("  %s 未知命令 %s，输入 /help 查看\n", r.red("✗"), fields[0])
	}
	return true, false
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

func (r *repl) help() {
	lines := [][2]string{
		{"/help", "命令列表"},
		{"/tools", "当前可用工具"},
		{"/skills", "列出可用技能（内置 + 自定义，与 Web 斜杠面板同源）"},
		{"/skill <名>", "手动启用技能；/skill off 关闭，也可直接用 /技能名 提问"},
		{"/config", "模型配置与来源"},
		{"/last", "上一条工具结果全文"},
		{"/memory", "最近自动记住的内容"},
		{"/remember", "手动写入一条长期记忆（与 Web 输入框同一份存储）"},
		{"/sessions", "会话标签栏：1/2/3 切换，x 关闭（非终端退化为树形列表）"},
		{"/open <n>", "切到第 n 个历史会话，接着聊"},
		{"/rm <n>", "删除第 n 个历史会话"},
		{"/ecosystem <词>", "搜 MCP Registry 与 Claude/Trae/VS Code/Codex/Cursor 的技能"},
		{"/window", "切到真实浏览器窗口，能直接看到操作"},
		{"/headless", "切回无头模式"},
		{"/new", "清空上下文，重新开始"},
		{"/exit", "退出会话"},
	}
	r.printf("  %s\n", r.bold("命令"))
	for _, item := range lines {
		r.printf("  %s %s\n", r.cyan(fmt.Sprintf("%-14s", item[0])), r.dim(item[1]))
	}
	r.printf("\n  %s\n", r.dim("直接输入自然语言即可：写用例、试跑、分析最近一次报告"))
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
	switch name {
	case "", "remember", "skills", "skill", "memory", "mem", "tools", "config", "last",
		"new", "sessions", "ls", "open", "rm", "ecosystem", "eco", "window", "headful",
		"headless", "exit", "quit", "help":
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

// setCancel 记录当前响应的取消函数，供信号协程中断
func (r *repl) setCancel(cancel context.CancelFunc) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.cancel = cancel
	r.running = cancel != nil
}

// handleInterrupt 由信号协程调用；返回 true 表示当前响应已被取消
func (r *repl) handleInterrupt() bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.running && r.cancel != nil {
		r.cancel()
		return true
	}
	return false
}

func (r *repl) printf(format string, args ...any) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.clearSpinLineLocked()
	fmt.Fprintf(r.out, format, args...)
}

// clearSpinLineLocked 若光标停在动效行上，先回车清行再输出真实内容
//
// 必须与动效共用同一把锁：否则正文会插在 \r 刷新到一半的动效行里
func (r *repl) clearSpinLineLocked() {
	if r.spinLine {
		fmt.Fprint(r.out, "\r\x1b[2K")
		r.spinLine = false
	}
}

// spinStart 启动等待动效（幂等：已存在则先停掉）
func (r *repl) spinStart(label, hint string) {
	if !r.anim {
		return
	}
	r.spinStop()

	r.mu.Lock()
	st := &spinnerState{label: label, stop: make(chan struct{}), done: make(chan struct{})}
	r.spin = st
	r.mu.Unlock()

	go r.spinLoop(st, hint)
}

// spinStop 停止等待动效并清掉那一行（幂等）
func (r *repl) spinStop() {
	r.mu.Lock()
	st := r.spin
	r.spin = nil
	r.mu.Unlock()
	if st == nil {
		return
	}

	close(st.stop)
	<-st.done

	r.mu.Lock()
	r.clearSpinLineLocked()
	r.mu.Unlock()
}

// spinLoop 按固定帧率重绘动效行，直到被停止
func (r *repl) spinLoop(st *spinnerState, hint string) {
	defer close(st.done)

	ticker := time.NewTicker(spinnerInterval)
	defer ticker.Stop()

	start := time.Now()
	for frame := 0; ; frame++ {
		r.paintSpin(st, frame, time.Since(start), hint)
		select {
		case <-st.stop:
			return
		case <-ticker.C:
		}
	}
}

// paintSpin 重绘一帧；已被替换的动效不再抢行
func (r *repl) paintSpin(st *spinnerState, frame int, elapsed time.Duration, hint string) {
	line := spinnerLine(r.theme, stageAt(st.label, elapsed), frame, elapsed, hint)

	r.mu.Lock()
	defer r.mu.Unlock()
	if r.spin != st {
		return
	}
	fmt.Fprintf(r.out, "\r\x1b[2K  %s", line)
	r.spinLine = true
}

func (r *repl) dim(text string) string  { return r.theme.dim(text) }
func (r *repl) bold(text string) string { return r.theme.strong(text) }
func (r *repl) soft(text string) string { return r.theme.soft(text) }
func (r *repl) red(text string) string  { return r.theme.fail(text) }
func (r *repl) cyan(text string) string { return r.theme.accent(text) }

// streamRenderer 把流式文本按行渲染：有颜色时交给 glamour 渲染 Markdown，
// 无颜色时退到轻量缩进输出（管道日志里不能出现转义序列）
type streamRenderer struct {
	out    io.Writer
	color  bool
	theme  theme
	inCode bool
	// codeLang 当前代码块语言，用于决定是否做键名高亮（仅无颜色路径）
	codeLang string
	partial  string
	// md Markdown 渲染器；nil 表示走轻量路径
	md *markdownRenderer
	// mdBuf 待渲染的 Markdown 片段：按段落/代码块整块交给 glamour，
	// 因为它不支持增量渲染，逐 token 调用会重复输出
	mdBuf []string
	// inReasoning 上一条输出是推理片段时，正文开始前补一个空行，
	// 免得灰色推理与正式回答黏在一起
	inReasoning bool
	mu          sync.Mutex
}

func newStreamRenderer(out io.Writer, color bool) *streamRenderer {
	renderer := &streamRenderer{out: out, color: color, theme: newTheme(color)}
	if !color {
		return renderer
	}
	if md, err := newMarkdownRenderer(terminalWidth(out), renderer.theme.truecolor); err == nil {
		renderer.md = md
	}
	return renderer
}

// reasoning 渲染推理片段：整行灰色斜体，与正文区分
func (r *streamRenderer) reasoning(delta string) {
	if delta == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.inReasoning = true
	// 推理是草稿：模型常在每句之间留空行，这里把连续空行压掉，
	// 灰色的思考块才不会占掉大半屏
	text := delta
	for strings.Contains(text, "\n\n") {
		text = strings.ReplaceAll(text, "\n\n", "\n")
	}
	fmt.Fprintf(r.out, "%s", r.theme.italic(r.theme.dim(strings.ReplaceAll(text, "\n", "\n  "))))
}

func (r *streamRenderer) write(delta string) {
	if delta == "" {
		return
	}
	r.mu.Lock()
	defer r.mu.Unlock()

	// 推理片段之后的正文另起一段：两者视觉上同属「模型输出」，
	// 但混在一起会让读者分不清哪句是结论
	if r.inReasoning {
		r.inReasoning = false
		// 一个换行只够结束推理行，再补一个才是空行
		fmt.Fprint(r.out, "\n\n")
	}

	r.partial += delta
	for {
		index := strings.IndexByte(r.partial, '\n')
		if index < 0 {
			return
		}
		line := r.partial[:index]
		r.partial = r.partial[index+1:]
		r.line(line)
	}
}

func (r *streamRenderer) line(line string) {
	if r.md != nil {
		r.markdownLine(line)
		return
	}

	trimmed := strings.TrimSpace(line)

	if strings.HasPrefix(trimmed, "```") {
		r.inCode = !r.inCode
		if r.inCode {
			language := strings.TrimSpace(strings.TrimPrefix(trimmed, "```"))
			if language == "" {
				language = "code"
			}
			r.codeLang = strings.ToLower(language)
			fmt.Fprintf(r.out, "%s\n", r.theme.accentBold("  ┌─ "+language))
			return
		}
		r.codeLang = ""
		fmt.Fprintf(r.out, "%s\n", r.theme.accentBold("  └─"))
		return
	}

	if r.inCode {
		fmt.Fprintf(r.out, "%s%s\n", r.theme.dim("  │ "), r.highlightCode(line))
		return
	}
	if trimmed == "" {
		fmt.Fprintln(r.out)
		return
	}
	fmt.Fprintf(r.out, "  %s\n", line)
}

// closeParagraph 收尾最后一行（可能没有换行），并保证与后续输出隔开
func (r *streamRenderer) closeParagraph() {
	r.mu.Lock()
	defer r.mu.Unlock()

	// 推理片段是流式写的、没有收尾换行；若下一条是工具行，必须先断行，
	// 否则会出现「推理…  ⏺ stress_capabilities」粘在同一行
	if r.inReasoning {
		r.inReasoning = false
		fmt.Fprint(r.out, "\n")
		if len(r.mdBuf) == 0 && r.partial == "" && !r.inCode {
			return
		}
	}
	if r.md != nil {
		if r.partial != "" {
			r.markdownLine(r.partial)
			r.partial = ""
		}
		r.inCode = false
		r.flushMarkdown()
		return
	}
	if r.partial != "" {
		if r.inCode {
			fmt.Fprintf(r.out, "%s%s", r.theme.dim("  │ "), r.highlightCode(r.partial))
		} else {
			fmt.Fprintf(r.out, "  %s", r.partial)
		}
		r.partial = ""
	}
	if r.inCode {
		r.inCode = false
		fmt.Fprintf(r.out, "\n%s\n", r.theme.accent("  └─"))
		return
	}
	fmt.Fprintln(r.out)
}

// markdownLine 累积一行 Markdown，凑够一个完整段落或代码块再整体渲染
//
// glamour 只支持整段渲染，逐 token 调用会把已经输出的内容重复一遍；
// 因此按「空行 / 代码围栏 / 标题 / 超长段落」切块
func (r *streamRenderer) markdownLine(line string) {
	trimmed := strings.TrimSpace(line)

	if strings.HasPrefix(trimmed, "```") {
		if !r.inCode {
			r.flushMarkdown()
			r.inCode = true
			r.mdBuf = append(r.mdBuf, line)
			return
		}
		r.mdBuf = append(r.mdBuf, line)
		r.inCode = false
		r.flushMarkdownCode()
		return
	}

	if r.inCode {
		r.mdBuf = append(r.mdBuf, line)
		// 超长代码块先渲染一段，避免整块内容长时间不出现
		if len(r.mdBuf) >= 60 {
			r.flushMarkdownCode()
		}
		return
	}

	if trimmed == "" {
		r.flushMarkdown()
		return
	}

	r.mdBuf = append(r.mdBuf, line)
	// 标题单独成块；长段落也先渲染，不然首屏要等很久
	if strings.HasPrefix(trimmed, "#") || len(r.mdBuf) >= 24 {
		r.flushMarkdown()
	}
}

// flushMarkdown 渲染普通段落，并统一缩进两格对齐工具行
func (r *streamRenderer) flushMarkdown() {
	r.flushMarkdownBlock(false)
}

// flushMarkdownCode 渲染完整代码块：保留 glamour 的背景填充，像一张卡片
func (r *streamRenderer) flushMarkdownCode() {
	r.flushMarkdownBlock(true)
}

func (r *streamRenderer) flushMarkdownBlock(code bool) {
	if len(r.mdBuf) == 0 {
		return
	}
	source := strings.Join(r.mdBuf, "\n")
	r.mdBuf = r.mdBuf[:0]

	rendered := strings.Trim(r.md.render(source), "\n")
	if rendered == "" {
		return
	}
	for _, line := range strings.Split(rendered, "\n") {
		if code {
			// 代码块靠背景色撑成整块，空行也要保留背景填充
			fmt.Fprintf(r.out, "  %s\n", line)
			continue
		}
		// glamour 会按渲染宽度补齐行尾，普通段落要削掉，否则复制会带一堆空格
		line = trimBlankANSI(line)
		if line == "" {
			fmt.Fprintln(r.out)
			continue
		}
		fmt.Fprintf(r.out, "  %s\n", line)
	}
	// 段落之间留一个空行，和工具行、下一步输出隔开；
	// 纯正文段落之间只留一个换行——模型爱把每句话单独成段，
	// 每段后面都空一行，一屏只能看到几行字，读起来很累
	if !denseBlock(source) || code {
		fmt.Fprintln(r.out)
	}
}

// denseBlock 判断这个块是否属于「纯正文」：没有标题、列表与代码
//
// 这类块在流式输出里往往只有一两行，块间再空行会把回答拉得很长
func denseBlock(source string) bool {
	for _, line := range strings.Split(source, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, "- ") ||
			strings.HasPrefix(trimmed, "* ") || strings.HasPrefix(trimmed, "• ") ||
			strings.HasPrefix(trimmed, "```") || strings.HasPrefix(trimmed, ">") {
			return false
		}
		if index := strings.IndexByte(trimmed, '.'); index > 0 {
			if _, err := strconv.Atoi(trimmed[:index]); err == nil {
				return false
			}
		}
	}
	return true
}

// trimBlankANSI 削掉行尾空白与不可见的转义序列
//
// glamour 会按渲染宽度在行尾补白，且补白前后都夹着颜色码，
// 只 TrimRight(" ") 削不干净；必须连尾部 SGR 一起剥掉再补回 reset
func trimBlankANSI(line string) string {
	for {
		trimmed := strings.TrimRight(line, " ")
		if index := ansiSuffixIndex(trimmed); index >= 0 {
			line = trimmed[:index]
			continue
		}
		if trimmed == line {
			break
		}
		line = trimmed
	}
	if line == "" {
		return ""
	}
	return line + ansiReset
}

// ansiSuffixIndex 返回行尾 SGR 序列的起始下标；没有则 -1
func ansiSuffixIndex(line string) int {
	if !strings.HasSuffix(line, "m") {
		return -1
	}
	index := strings.LastIndex(line, "\x1b[")
	if index < 0 {
		return -1
	}
	for _, char := range line[index+2 : len(line)-1] {
		if (char < '0' || char > '9') && char != ';' && char != ':' {
			return -1
		}
	}
	return index
}

// highlightCode 给 YAML/JSON 的键名上色，让代码块一眼能看出结构
//
// 只处理「缩进 + 键: 值」这种最常见形态；其余语法原样用灰度输出——
// 宁可少上色，也不要把缩进和引号弄乱，毕竟这段文本会被直接复制去执行
func (r *streamRenderer) highlightCode(line string) string {
	if !r.theme.enabled {
		return line
	}
	switch r.codeLang {
	case "yaml", "yml", "json", "jsonc":
	default:
		return r.theme.dim(line)
	}

	indent := line[:len(line)-len(strings.TrimLeft(line, " \t"))]
	rest := strings.TrimLeft(line, " \t")
	dash := ""
	if strings.HasPrefix(rest, "- ") {
		dash = "- "
		rest = strings.TrimSpace(rest[2:])
	}
	colon := strings.IndexByte(rest, ':')
	if colon <= 0 {
		return r.theme.dim(line)
	}
	key := rest[:colon]
	if strings.ContainsAny(key, " \t#") {
		return r.theme.dim(line)
	}
	return r.theme.dim(indent+dash) + r.theme.accent(key+":") + r.theme.dim(rest[colon+1:])
}

// footerLine 结束摘要：数字提亮、量词压暗，tokens 单独用强调色
func footerLine(t theme, event assistant.Event) string {
	segments := []string{
		t.strong(strconv.Itoa(event.Steps)) + t.dim(" 步"),
		t.strong(strconv.Itoa(event.ToolCalls)) + t.dim(" 次工具"),
	}
	if event.Usage != nil && event.Usage.TotalTokens > 0 {
		segments = append(segments, t.accent(thousands(event.Usage.TotalTokens))+t.dim(" tokens"))
	}
	return strings.Join(segments, t.dim(" · "))
}

// thousands 给 token 数加千分位：四位数一眼才能读出量级
func thousands(value int) string {
	text := strconv.Itoa(value)
	prefix := ""
	if strings.HasPrefix(text, "-") {
		prefix, text = "-", text[1:]
	}
	var builder strings.Builder
	for index, char := range text {
		if index > 0 && (len(text)-index)%3 == 0 {
			builder.WriteByte(',')
		}
		builder.WriteRune(char)
	}
	return prefix + builder.String()
}

// formatToolArgs 工具调用参数展示
//
// 文件与命令类只显示关键字段（路径/命令），避免把整个文件内容铺在终端；
// 其它工具放宽到 240 字，比原来的 72 字能看到更多上下文
func formatToolArgs(name, args string) string {
	var fields map[string]any
	if err := json.Unmarshal([]byte(args), &fields); err == nil {
		pick := func(key string) string {
			value, ok := fields[key].(string)
			if !ok {
				return ""
			}
			return strings.TrimSpace(value)
		}
		switch name {
		case "workspace_read", "workspace_write", "workspace_edit", "stress_save_config":
			if path := pick("path"); path != "" {
				return path
			}
		case "workspace_list":
			if dir := pick("dir"); dir != "" {
				return dir
			}
			return "."
		case "shell_run":
			if command := pick("command"); command != "" {
				return truncate(command, 240)
			}
		}
	}

	compact := strings.Join(strings.Fields(args), " ")
	if compact == "" || compact == "{}" {
		return ""
	}
	return truncate(compact, 240)
}

// printDetailResult 打印文件/命令类工具的结构化明细
//
// 返回 false 表示不是这类工具，调用方继续走通用的「输出 N 行」摘要
func (r *repl) printDetailResult(event assistant.Event) bool {
	switch event.Name {
	case "workspace_read", "workspace_write", "workspace_edit", "workspace_list", "shell_run":
	default:
		return false
	}

	var payload map[string]any
	if err := json.Unmarshal([]byte(event.Content), &payload); err != nil {
		return false
	}
	if success, ok := payload["ok"].(bool); ok && !success {
		if message := textValue(payload["error"]); message != "" {
			r.printf("    %s\n", r.red(message))
		}
		return true
	}

	switch event.Name {
	case "workspace_read":
		r.printf("    %s %s %s\n",
			r.theme.dim("读取"), r.theme.soft(textValue(payload["path"])),
			r.theme.dim(fmt.Sprintf("%d 行（共 %d 行）",
				intValue(payload["lines"]), intValue(payload["total_lines"]))))
		if content := textValue(payload["content"]); content != "" {
			for _, line := range firstLines(content, 5) {
				r.printf("      %s\n", r.theme.dim(line))
			}
		}

	case "workspace_write":
		r.printf("    %s %s %s\n",
			r.theme.ok(textValue(payload["action"])), r.theme.soft(textValue(payload["path"])),
			r.theme.dim(fmt.Sprintf("%d 行 · %d B",
				intValue(payload["lines"]), intValue(payload["bytes"]))))

	case "workspace_edit":
		r.printf("    %s %s\n", r.theme.soft(textValue(payload["path"])),
			r.theme.dim(fmt.Sprintf("替换 %d 处 · %d → %d 行",
				intValue(payload["replacements"]), intValue(payload["lines_before"]), intValue(payload["lines_after"]))))
		for _, line := range strings.Split(textValue(payload["diff"]), "\n") {
			switch {
			case line == "":
				continue
			case strings.HasPrefix(line, "+"):
				r.printf("      %s\n", r.theme.ok(line))
			case strings.HasPrefix(line, "-"):
				r.printf("      %s\n", r.theme.fail(line))
			default:
				r.printf("      %s\n", r.theme.dim(line))
			}
		}

	case "workspace_list":
		r.printf("    %s %s\n", r.theme.soft(textValue(payload["dir"])),
			r.theme.dim(fmt.Sprintf("%d 个条目", intValue(payload["count"]))))
		entries, _ := payload["entries"].([]any)
		for index, item := range entries {
			if index >= 20 {
				r.printf("      %s\n", r.theme.dim(fmt.Sprintf("…还有 %d 个", len(entries)-20)))
				break
			}
			entry, ok := item.(map[string]any)
			if !ok {
				continue
			}
			marker := "·"
			if boolValue(entry["dir"]) {
				marker = "▸"
			}
			r.printf("      %s %s\n", r.theme.dim(marker), r.theme.soft(textValue(entry["name"])))
		}

	case "shell_run":
		r.printf("    %s %s\n", r.theme.dim("$"), r.theme.soft(textValue(payload["command"])))
		r.printf("    %s\n", r.theme.dim(fmt.Sprintf("退出码 %d · %s",
			intValue(payload["exit_code"]), formatElapsed(int64(intValue(payload["elapsed_ms"]))))))
		if stdout := strings.TrimRight(textValue(payload["stdout"]), "\n"); stdout != "" {
			for _, line := range lastLines(stdout, 20) {
				r.printf("      %s\n", r.theme.dim(line))
			}
		}
		if stderr := strings.TrimRight(textValue(payload["stderr"]), "\n"); stderr != "" {
			for _, line := range lastLines(stderr, 20) {
				r.printf("      %s\n", r.theme.fail(line))
			}
		}
		if boolValue(payload["truncated"]) {
			r.printf("      %s\n", r.theme.dim("（输出已截断）"))
		}
	}
	return true
}

func textValue(value any) string {
	text, _ := value.(string)
	return text
}

func intValue(value any) int {
	number, _ := value.(float64)
	return int(number)
}

func boolValue(value any) bool {
	flag, _ := value.(bool)
	return flag
}

// lastLines 取末尾若干行，命令输出通常结论在最后
func lastLines(text string, limit int) []string {
	lines := strings.Split(text, "\n")
	if len(lines) > limit {
		lines = lines[len(lines)-limit:]
	}
	return lines
}

func formatElapsed(milliseconds int64) string {
	if milliseconds < 1000 {
		return fmt.Sprintf("%dms", milliseconds)
	}
	return fmt.Sprintf("%.2fs", float64(milliseconds)/1000)
}

func looksLikeYAML(content string) bool {
	return strings.Contains(content, `"yaml"`) && strings.Contains(content, `\n`)
}

func countLines(content string) int {
	return len(strings.Split(content, "\n"))
}

func firstLines(content string, limit int) []string {
	lines := strings.Split(content, "\n")
	if len(lines) > limit {
		lines = lines[:limit]
	}
	return lines
}

func truncate(text string, max int) string {
	runes := []rune(text)
	if len(runes) <= max {
		return text
	}
	return string(runes[:max]) + "…"
}

// readLine 从统一输入源读一行：交互终端走 keys，管道走 Scanner
func (r *repl) readLine() (string, bool) {
	if r.keys != nil {
		return r.keys.readLine()
	}
	if r.scanner == nil || !r.scanner.Scan() {
		return "", false
	}
	return r.scanner.Text(), true
}

// canScreen 全屏标签栏需要 stdin/stdout 都是真终端
func (r *repl) canScreen() bool {
	return r.keys != nil && r.inFile != nil && r.outFile != nil
}

// fileOf 取出底层文件；测试用的缓冲 reader 不是文件，返回 nil 走降级路径
func fileOf(value any) *os.File {
	file, _ := value.(*os.File)
	return file
}

func isTerminal(reader io.Reader) bool {
	file, ok := reader.(*os.File)
	if !ok {
		return false
	}
	info, err := file.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

func colorEnabled(writer io.Writer) bool {
	if os.Getenv("NO_COLOR") != "" || os.Getenv("TERM") == "dumb" {
		return false
	}
	file, ok := writer.(*os.File)
	if !ok {
		return false
	}
	info, err := file.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}
