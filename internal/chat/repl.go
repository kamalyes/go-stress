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
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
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
	// activeAgent 显式点名的子 agent 角色；为空走主线助手，由 /agent 设置
	activeAgent string
	// inputHistory 交互终端里输入过的行，供 ↑↓ 召回
	inputHistory []string
	// typeAhead 模型回复期间提前敲下的内容，下一轮输入框里预填
	typeAhead []rune
	// historyLoaded 已从历史文件读入；只有交互行编辑器才读写文件，测试与管道输入不落盘
	historyLoaded bool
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
		// raw 行编辑器自己画提示符与联想词；降级路径仍由这里打印提示符
		if r.interactive && !r.lineEditorEnabled() {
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
	if r.activeAgent != "" {
		r.printf("  %s\n", r.dim("↳ 使用角色 "+r.activeAgent))
	}
	r.spinStart(thinkingStages[0].label, "esc 中断")
	watch := r.startKeyWatch()
	defer func() { watch.stopKeyWatch() }()

	err := r.service.RunSessionWithOptions(ctx, r.history, r.activeSkill, r.activeAgent, func(event assistant.Event) {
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
			// 审批要按行读回答：先停掉按键监听并恢复终端模式，答完再接着监听
			watch.stopKeyWatch()
			r.handleApproval(event.Approval)
			watch = r.startKeyWatch()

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

	expand := "/last 查看全文"
	if r.lineEditorEnabled() {
		expand = "Ctrl+O 展开"
	}
	hint := fmt.Sprintf("输出 %d 行（%s）", countLines(content), expand)
	if looksLikeYAML(content) {
		hint = "已生成 YAML 配置（" + expand + "）"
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
	r.printf("  %s\n", r.theme.dim("/help 命令 · / 联想词 · /model 模型 · /agent 角色 · /plan /task /node /notify · /sessions 会话 · /tools 工具"))
	// 有历史会话就把入口露出来：不然没人知道 /sessions 能接着聊
	if metas, err := r.service.ListSessions(); err == nil && len(metas) > 0 {
		r.sessionChoices = metas
		r.printf("  %s\n", r.theme.dim(fmt.Sprintf(
			"/sessions 切回之前的会话（%d 个）· 最近：%s", len(metas), metas[0].Title)))
	}
	// 启动横幅轮换一条服务端推荐词，与 Web 底部提示同源
	if r.service != nil {
		if tips := r.service.Tips(); len(tips) > 0 {
			tip := tips[int(time.Now().UnixNano())%len(tips)]
			r.printf("  %s %s\n", r.theme.dim("提示"), r.theme.dim(tip))
		}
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

// readLine 从统一输入源读一行：交互终端走带联想词的行编辑器，降级与管道走按行读取
func (r *repl) readLine() (string, bool) {
	if r.lineEditorEnabled() {
		return r.readLineInteractive()
	}
	return r.readPlainLine()
}

// readPlainLine 不启用行编辑器的按行读取：选择器与测试场景用
func (r *repl) readPlainLine() (string, bool) {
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
