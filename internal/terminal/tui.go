/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\terminal\tui.go
 * @Description: 轻量终端 TUI 与 SSE 订阅：零 UI 框架，供完整二进制与终端精简二进制共用
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package terminal

import (
	"bufio"
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"golang.org/x/term"
)

// Options 终端 TUI 启动参数
//
// [EN] Terminal TUI options.
type Options struct {
	URL      string
	Token    string
	Interval time.Duration
}

// WatchOptions 终端 SSE 订阅参数
//
// [EN] Terminal SSE watch options.
type WatchOptions struct {
	URL   string
	Token string
	Scope string
	Task  string
	Slave string
	Since string
}

// tuiView 终端里的功能视图标识：对应 /session /task 等斜杠命令
//
// [EN] Feature view identifiers mapped to slash commands.
type tuiView string

const (
	viewSession tuiView = "session"
	viewTask    tuiView = "task"
	viewPlan    tuiView = "plan"
	viewNode    tuiView = "node"
	viewNotify  tuiView = "notify"
	viewModel   tuiView = "model"
	viewAgent   tuiView = "agent"
)

// tuiViews 视图顺序：决定标签栏与数字键 1-7 的对应关系
var tuiViews = []tuiView{viewSession, viewTask, viewPlan, viewNode, viewNotify, viewModel, viewAgent}

var tuiViewLabels = map[tuiView]string{
	viewSession: "会话",
	viewTask:    "任务",
	viewPlan:    "计划",
	viewNode:    "节点",
	viewNotify:  "通知",
	viewModel:   "模型",
	viewAgent:   "角色",
}

// shiftTUIView 按偏移量循环切换视图
func shiftTUIView(view tuiView, delta int) tuiView {
	index := 0
	for i, candidate := range tuiViews {
		if candidate == view {
			index = i
			break
		}
	}
	total := len(tuiViews)
	index = ((index+delta)%total + total) % total
	return tuiViews[index]
}

// tuiActionKind 斜杠命令执行的动作类型
type tuiActionKind int

const (
	tuiActionNone tuiActionKind = iota
	tuiActionView
	tuiActionRefresh
	tuiActionReadAll
	tuiActionHelp
	tuiActionQuit
)

// tuiAction 命令解析结果
type tuiAction struct {
	Kind tuiActionKind
	View tuiView
}

// tuiHelpText 命令帮助文案
const tuiHelpText = "命令：/session /task /plan /node /notify /model /agent · /refresh · /readall · /help · /quit"

// tuiCommandViews 命令到视图的映射，兼容复数与简写
var tuiCommandViews = map[string]tuiView{
	"/session": viewSession, "/sessions": viewSession, "/s": viewSession,
	"/task": viewTask, "/tasks": viewTask, "/t": viewTask,
	"/plan": viewPlan, "/plans": viewPlan, "/p": viewPlan,
	"/node": viewNode, "/nodes": viewNode, "/n": viewNode,
	"/notify": viewNotify, "/notifications": viewNotify,
	"/model": viewModel, "/models": viewModel, "/m": viewModel,
	"/agent": viewAgent, "/agents": viewAgent, "/a": viewAgent,
}

// parseTUICommand 解析斜杠命令；允许省略前导 /，大小写不敏感
func parseTUICommand(input string) (tuiAction, error) {
	raw := strings.ToLower(strings.TrimSpace(input))
	if raw == "" || raw == "/" {
		return tuiAction{Kind: tuiActionNone}, nil
	}
	if !strings.HasPrefix(raw, "/") {
		raw = "/" + raw
	}
	command := strings.Fields(raw)[0]
	if view, ok := tuiCommandViews[command]; ok {
		return tuiAction{Kind: tuiActionView, View: view}, nil
	}
	switch command {
	case "/refresh", "/r":
		return tuiAction{Kind: tuiActionRefresh}, nil
	case "/readall", "/read":
		return tuiAction{Kind: tuiActionReadAll}, nil
	case "/help", "/h", "/?":
		return tuiAction{Kind: tuiActionHelp}, nil
	case "/quit", "/q", "/exit":
		return tuiAction{Kind: tuiActionQuit}, nil
	default:
		return tuiAction{}, fmt.Errorf("未知命令 %s，输入 /help 查看可用命令", command)
	}
}

// tuiRunState 运行期界面状态
type tuiRunState struct {
	view         tuiView
	sessionIndex int
	scroll       int
	commandMode  bool
	command      string
	message      string
	title        string
	lines        []string
	errMsg       string
	updated      time.Time
}

// RunTUI 终端全屏仪表盘：支持斜杠命令、左右切换会话/视图与上下滚动
func RunTUI(opts Options) {
	token := opts.Token
	if token == "" {
		token = os.Getenv("GO_STRESS_API_TOKEN")
	}
	client := newTuiClient(opts.URL, token)
	interval := opts.Interval
	if interval < 500*time.Millisecond {
		interval = 500 * time.Millisecond
	}

	fd := int(os.Stdin.Fd())
	oldState, err := term.MakeRaw(fd)
	if err != nil {
		fmt.Fprintln(os.Stderr, "TUI 需要交互式终端；非交互场景请使用 go-stress watch / 现有子命令")
		return
	}
	defer func() {
		_, _ = fmt.Print("\x1b[?25h\x1b[?1049l")
		_ = term.Restore(fd, oldState)
	}()
	_, _ = fmt.Print("\x1b[?1049h\x1b[?25l")

	keys := make(chan tuiKey, 32)
	go readTUIKeys(bufio.NewReader(os.Stdin), keys)

	state := tuiRunState{view: viewSession}
	refresh := true
	render := func() {
		width, height, sizeErr := term.GetSize(fd)
		if sizeErr != nil || width <= 0 || height <= 0 {
			width, height = 120, 36
		}
		_, _ = fmt.Print(renderTUI(tuiFrame{
			Width:       width,
			Height:      height,
			View:        state.view,
			URL:         client.baseURL,
			Title:       state.title,
			Lines:       state.lines,
			Scroll:      state.scroll,
			ErrMsg:      state.errMsg,
			CommandMode: state.commandMode,
			Command:     state.command,
			Message:     state.message,
			Updated:     state.updated,
		}))
	}
	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		if refresh {
			refresh = false
			title, lines, errMsg := client.loadView(state.view, &state.sessionIndex)
			state.title, state.lines, state.errMsg = title, lines, errMsg
			state.updated = time.Now()
			state.scroll = clampScroll(state.scroll, len(state.lines))
			render()
		}
		select {
		case key, ok := <-keys:
			if !ok {
				return
			}
			switch key.kind {
			case tuiKeyCtrlC:
				return
			case tuiKeyEsc:
				if state.commandMode {
					state.commandMode = false
					state.command = ""
					state.message = ""
					render()
				} else {
					return
				}
			case tuiKeyEnter:
				if !state.commandMode {
					continue
				}
				input := state.command
				state.commandMode = false
				state.command = ""
				action, parseErr := parseTUICommand(input)
				if parseErr != nil {
					state.message = parseErr.Error()
					render()
					continue
				}
				switch action.Kind {
				case tuiActionQuit:
					return
				case tuiActionView:
					if state.view != action.View {
						state.view = action.View
						state.scroll = 0
						state.sessionIndex = 0
					}
					state.message = ""
					refresh = true
				case tuiActionRefresh:
					state.message = ""
					refresh = true
				case tuiActionReadAll:
					if markErr := client.markAllRead(); markErr != nil {
						state.errMsg = markErr.Error()
						render()
					} else {
						state.message = "已全部标记为已读"
						refresh = true
					}
				case tuiActionHelp:
					state.message = tuiHelpText
					render()
				default:
					render()
				}
			case tuiKeyBackspace:
				if state.commandMode && len(state.command) > 0 {
					runes := []rune(state.command)
					state.command = string(runes[:len(runes)-1])
					render()
				}
			case tuiKeyRune:
				if state.commandMode {
					state.command += string(key.r)
					render()
					continue
				}
				switch key.r {
				case 'q', 'Q':
					return
				case '/':
					state.commandMode = true
					state.command = "/"
					state.message = ""
					render()
				case 'r', 'R':
					refresh = true
				case 'a', 'A':
					if state.view == viewNotify {
						if markErr := client.markAllRead(); markErr != nil {
							state.errMsg = markErr.Error()
							render()
						} else {
							refresh = true
						}
					}
				case 'j':
					state.scroll = clampScroll(state.scroll+1, len(state.lines))
					render()
				case 'k':
					state.scroll = clampScroll(state.scroll-1, len(state.lines))
					render()
				default:
					if key.r >= '1' && key.r <= '9' {
						index := int(key.r - '1')
						if index < len(tuiViews) {
							next := tuiViews[index]
							if next != state.view {
								state.view = next
								state.scroll = 0
								state.sessionIndex = 0
								refresh = true
							}
						}
					}
				}
			case tuiKeyUp:
				if !state.commandMode {
					state.scroll = clampScroll(state.scroll-1, len(state.lines))
					render()
				}
			case tuiKeyDown:
				if !state.commandMode {
					state.scroll = clampScroll(state.scroll+1, len(state.lines))
					render()
				}
			case tuiKeyLeft:
				if state.commandMode {
					continue
				}
				if state.view == viewSession {
					state.sessionIndex--
					state.scroll = 0
					refresh = true
				} else {
					state.view = shiftTUIView(state.view, -1)
					state.scroll = 0
					refresh = true
				}
			case tuiKeyRight:
				if state.commandMode {
					continue
				}
				if state.view == viewSession {
					state.sessionIndex++
					state.scroll = 0
					refresh = true
				} else {
					state.view = shiftTUIView(state.view, 1)
					state.scroll = 0
					refresh = true
				}
			}
		case <-ticker.C:
			refresh = true
		}
	}
}

// runWatch 终端流式订阅 SSE：断线自动带 Last-Event-ID 续传
func RunWatch(opts WatchOptions) {
	token := opts.Token
	if token == "" {
		token = os.Getenv("GO_STRESS_API_TOKEN")
	}
	base := strings.TrimRight(strings.TrimSpace(opts.URL), "/")
	if base == "" {
		base = "http://127.0.0.1:8080"
	}
	lastID := strings.TrimSpace(opts.Since)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	for {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/api/v1/stream", nil)
		if err != nil {
			fmt.Fprintln(os.Stderr, "watch 请求构造失败:", err)
			return
		}
		query := req.URL.Query()
		if opts.Scope != "" {
			query.Set("scope", opts.Scope)
		}
		if opts.Task != "" {
			query.Set("task_id", opts.Task)
		}
		if opts.Slave != "" {
			query.Set("slave_id", opts.Slave)
		}
		if lastID != "" {
			query.Set("since", lastID)
			req.Header.Set("Last-Event-ID", lastID)
		}
		req.URL.RawQuery = query.Encode()
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			fmt.Fprintln(os.Stderr, "watch 连接失败，2s 后重试:", err)
			time.Sleep(2 * time.Second)
			continue
		}
		scanner := bufio.NewScanner(resp.Body)
		scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
		for scanner.Scan() {
			line := scanner.Text()
			if strings.HasPrefix(line, "id: ") {
				lastID = strings.TrimSpace(strings.TrimPrefix(line, "id: "))
				continue
			}
			if strings.HasPrefix(line, "data: ") {
				fmt.Printf("\x1b[2m[%s]\x1b[0m %s\n", lastID, strings.TrimPrefix(line, "data: "))
			}
		}
		_ = resp.Body.Close()
		select {
		case <-ctx.Done():
			return
		case <-time.After(time.Second):
		}
	}
}
