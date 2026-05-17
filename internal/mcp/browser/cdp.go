/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 02:10:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 02:10:00
 * @FilePath: \go-stress\mcp\browser_cdp.go
 * @Description: 极简 CDP 客户端：直连本地 Chrome/Chromium，不额外引入浏览器自动化依赖
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package browser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

const (
	// cdpCallTimeout 单条 CDP 命令超时；导航等待另有超时
	cdpCallTimeout = 30 * time.Second
	// cdpReadLimit 单帧上限；截图帧可能较大
	cdpReadLimit = 64 << 20
	// cdpNavigatePoll 轮询 document.readyState 的间隔
	cdpNavigatePoll = 120 * time.Millisecond
	// cdpSettleDelay 首屏渲染稳定后再取快照，避免拿到空白骨架
	cdpSettleDelay = 250 * time.Millisecond
)

// cdpFrame CDP 消息（双向共用）
type cdpFrame struct {
	ID        int64           `json:"id,omitempty"`
	Method    string          `json:"method,omitempty"`
	Params    json.RawMessage `json:"params,omitempty"`
	SessionID string          `json:"sessionId,omitempty"`
	Result    json.RawMessage `json:"result,omitempty"`
	Error     *cdpErrorBody   `json:"error,omitempty"`
}

// cdpErrorBody CDP 错误
type cdpErrorBody struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func (e *cdpErrorBody) Error() string { return fmt.Sprintf("CDP %d: %s", e.Code, e.Message) }

// chromeRuntime 一个已连接的本机浏览器实例
type chromeRuntime struct {
	cmd     *exec.Cmd
	conn    *websocket.Conn
	target  string
	session string

	writeMu sync.Mutex
	mu      sync.Mutex
	nextID  int64
	pending map[int64]chan cdpFrame
	readErr error
	closed  bool
	// eventHandler 浏览器主动推送的事件回调（如 screencast 帧）
	eventHandler func(method string, params json.RawMessage)
}

func newChromeRuntime(cmd *exec.Cmd, conn *websocket.Conn) *chromeRuntime {
	rt := &chromeRuntime{cmd: cmd, conn: conn, pending: make(map[int64]chan cdpFrame)}
	go rt.readLoop()
	return rt
}

// readLoop 持续读取响应帧，按 id 唤醒等待方
func (rt *chromeRuntime) readLoop() {
	for {
		_, data, err := rt.conn.ReadMessage()
		if err != nil {
			rt.mu.Lock()
			rt.readErr = err
			for id, ch := range rt.pending {
				close(ch)
				delete(rt.pending, id)
			}
			rt.mu.Unlock()
			return
		}

		var frame cdpFrame
		if json.Unmarshal(data, &frame) != nil {
			continue
		}
		if frame.ID == 0 {
			// 事件帧：没有 id，按 method 派发给订阅者（实时画面靠它）
			if frame.Method != "" {
				rt.dispatchEvent(frame.Method, frame.Params)
			}
			continue
		}
		rt.mu.Lock()
		ch, ok := rt.pending[frame.ID]
		if ok {
			delete(rt.pending, frame.ID)
		}
		rt.mu.Unlock()
		if ok {
			ch <- frame
		}
	}
}

// call 发送一条 CDP 命令并等待响应
func (rt *chromeRuntime) call(ctx context.Context, session, method string, params any) (json.RawMessage, error) {
	raw, err := marshalOptional(params)
	if err != nil {
		return nil, fmt.Errorf("序列化 CDP 参数失败: %w", err)
	}

	rt.mu.Lock()
	if rt.readErr != nil {
		readErr := rt.readErr
		rt.mu.Unlock()
		return nil, fmt.Errorf("CDP 连接已断开: %w", readErr)
	}
	rt.nextID++
	id := rt.nextID
	ch := make(chan cdpFrame, 1)
	rt.pending[id] = ch
	rt.mu.Unlock()

	payload, err := json.Marshal(cdpFrame{ID: id, Method: method, Params: raw, SessionID: session})
	if err != nil {
		rt.dropPending(id)
		return nil, fmt.Errorf("序列化 CDP 命令失败: %w", err)
	}

	rt.writeMu.Lock()
	writeErr := rt.conn.WriteMessage(websocket.TextMessage, payload)
	rt.writeMu.Unlock()
	if writeErr != nil {
		rt.dropPending(id)
		return nil, fmt.Errorf("发送 CDP 命令 %s 失败: %w", method, writeErr)
	}

	timer := time.NewTimer(cdpCallTimeout)
	defer timer.Stop()

	select {
	case reply, ok := <-ch:
		if !ok {
			return nil, errors.New("CDP 连接已关闭")
		}
		if reply.Error != nil {
			return nil, reply.Error
		}
		return reply.Result, nil
	case <-ctx.Done():
		rt.dropPending(id)
		return nil, ctx.Err()
	case <-timer.C:
		rt.dropPending(id)
		return nil, fmt.Errorf("CDP 命令 %s 超时（%s）", method, cdpCallTimeout)
	}
}

func (rt *chromeRuntime) dropPending(id int64) {
	rt.mu.Lock()
	delete(rt.pending, id)
	rt.mu.Unlock()
}

// setEventHandler 注册事件回调；同一条连接只保留一个订阅方
func (rt *chromeRuntime) setEventHandler(handler func(method string, params json.RawMessage)) {
	rt.mu.Lock()
	rt.eventHandler = handler
	rt.mu.Unlock()
}

// dispatchEvent 在读循环里同步派发事件；回调必须自行保证非阻塞
func (rt *chromeRuntime) dispatchEvent(method string, params json.RawMessage) {
	rt.mu.Lock()
	handler := rt.eventHandler
	rt.mu.Unlock()
	if handler != nil {
		handler(method, params)
	}
}

// callJSON 发送命令并把结果解析到 out
func (rt *chromeRuntime) callJSON(ctx context.Context, session, method string, params, out any) error {
	result, err := rt.call(ctx, session, method, params)
	if err != nil {
		return err
	}
	if out == nil || len(result) == 0 {
		return nil
	}
	if err := json.Unmarshal(result, out); err != nil {
		return fmt.Errorf("解析 CDP 结果失败: %w", err)
	}
	return nil
}

// evaluate 在页面上下文执行表达式，返回按值序列化的结果
func (rt *chromeRuntime) evaluate(ctx context.Context, expression string) (json.RawMessage, error) {
	result, err := rt.call(ctx, rt.session, "Runtime.evaluate", map[string]any{
		"expression":    expression,
		"returnByValue": true,
		"awaitPromise":  true,
		"userGesture":   true,
	})
	if err != nil {
		return nil, err
	}

	var out struct {
		Result struct {
			Type        string          `json:"type"`
			Value       json.RawMessage `json:"value"`
			Description string          `json:"description"`
		} `json:"result"`
		Exception *struct {
			Text        string `json:"text"`
			Description string `json:"description"`
		} `json:"exceptionDetails"`
	}
	if err := json.Unmarshal(result, &out); err != nil {
		return nil, fmt.Errorf("解析页面脚本结果失败: %w", err)
	}
	if out.Exception != nil {
		message := strings.TrimSpace(out.Exception.Description)
		if message == "" {
			message = strings.TrimSpace(out.Exception.Text)
		}
		return nil, fmt.Errorf("页面脚本报错: %s", message)
	}
	if len(out.Result.Value) == 0 {
		return json.RawMessage("null"), nil
	}
	return out.Result.Value, nil
}

// locationHref 读取当前页面地址
func (rt *chromeRuntime) locationHref(ctx context.Context) string {
	value, err := rt.evaluate(ctx, "location.href")
	if err != nil {
		return ""
	}
	var href string
	if json.Unmarshal(value, &href) != nil {
		return ""
	}
	return href
}

// navigate 打开地址并等待首屏就绪
func (rt *chromeRuntime) navigate(ctx context.Context, url string, timeout time.Duration) error {
	if timeout <= 0 {
		timeout = cdpCallTimeout
	}
	if _, err := rt.call(ctx, rt.session, "Page.navigate", map[string]any{"url": url}); err != nil {
		return fmt.Errorf("打开页面失败: %w", err)
	}

	deadline := time.Now().Add(timeout)
	for {
		state := ""
		if value, err := rt.evaluate(ctx, "document.readyState"); err == nil {
			_ = json.Unmarshal(value, &state)
		}
		if state == "complete" {
			break
		}
		if time.Now().After(deadline) {
			// 页面可能一直挂着长连接，已渲染出内容就继续，不要卡死整轮对话
			if text, err := rt.evaluate(ctx, "document.body ? document.body.innerText.length : 0"); err == nil {
				var length int
				if json.Unmarshal(text, &length) == nil && length > 0 {
					break
				}
			}
			return fmt.Errorf("等待页面加载超时（%s）", timeout)
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(cdpNavigatePoll):
		}
	}

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(cdpSettleDelay):
	}
	return nil
}

// Close 断开连接并回收浏览器进程
func (rt *chromeRuntime) Close() {
	rt.mu.Lock()
	if rt.closed {
		rt.mu.Unlock()
		return
	}
	rt.closed = true
	rt.mu.Unlock()

	// 复用的实例没有子进程可杀，用协议让它自己退出，避免留下孤儿浏览器
	if rt.cmd == nil {
		closeCtx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		_, _ = rt.call(closeCtx, "", "Browser.close", nil)
		cancel()
	}

	rt.writeMu.Lock()
	_ = rt.conn.WriteControl(websocket.CloseMessage,
		websocket.FormatCloseMessage(websocket.CloseNormalClosure, ""), time.Now().Add(time.Second))
	rt.writeMu.Unlock()
	_ = rt.conn.Close()

	killChromeProcess(rt.cmd)
	if rt.cmd != nil {
		_ = rt.cmd.Wait()
	}
}

// launchChrome 启动本地浏览器并接入新的空白标签页
//
// 先尝试复用上一轮残留的实例：Master 被强杀时 Chrome 可能还活着，
// 直接新起一个会被 Chrome 的单例锁顶掉，表现为端口文件永远不出现
func launchChrome(cfg Config) (*chromeRuntime, error) {
	profile := strings.TrimSpace(cfg.ProfileDir)
	if profile == "" {
		profile = defaultBrowserProfile()
	}
	if err := os.MkdirAll(profile, 0o755); err != nil {
		return nil, fmt.Errorf("创建浏览器配置目录失败: %w", err)
	}
	portFile := filepath.Join(profile, "DevToolsActivePort")

	if conn, ok := reuseChrome(portFile); ok {
		rt, err := attachChrome(conn, nil, cfg)
		if err == nil {
			return rt, nil
		}
		_ = conn.Close()
	}

	// 还占着同一个用户目录的残留进程会让新进程直接退出，先清干净
	terminateProfileProcesses(profile)
	_ = os.Remove(portFile)

	binary, err := resolveChromeBinary(cfg.ChromePath)
	if err != nil {
		return nil, err
	}

	args := []string{
		"--remote-debugging-port=0",
		"--user-data-dir=" + profile,
		"--no-first-run",
		"--no-default-browser-check",
		"--disable-background-networking",
		"--disable-backgrounding-occluded-windows",
		"--disable-background-timer-throttling",
		"--disable-renderer-backgrounding",
		"--disable-default-apps",
		"--disable-sync",
		"--disable-features=Translate,MediaRouter,OptimizationHints",
		"--window-size=1440,960",
		"about:blank",
	}
	if cfg.Headless {
		args = append([]string{"--headless=new", "--hide-scrollbars", "--mute-audio", "--disable-gpu"}, args...)
	}

	cmd := exec.Command(binary, args...)
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	setChildProcessGroup(cmd)
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("启动浏览器失败（%s）: %w", binary, err)
	}

	stop := func(reason error) (*chromeRuntime, error) {
		killChromeProcess(cmd)
		_ = cmd.Wait()
		return nil, reason
	}

	port, browserPath, err := waitDevToolsPort(portFile, cfg.Timeout)
	if err != nil {
		return stop(err)
	}
	wsURL := fmt.Sprintf("ws://127.0.0.1:%s%s", port, browserPath)
	if !strings.HasPrefix(browserPath, "/") {
		wsURL = fmt.Sprintf("ws://127.0.0.1:%s/devtools/browser", port)
	}

	dialer := websocket.Dialer{HandshakeTimeout: 10 * time.Second}
	conn, resp, err := dialer.Dial(wsURL, nil)
	if err != nil {
		if resp != nil {
			return stop(fmt.Errorf("连接浏览器调试端口失败（HTTP %d）: %w", resp.StatusCode, err))
		}
		return stop(fmt.Errorf("连接浏览器调试端口失败: %w", err))
	}
	conn.SetReadLimit(cdpReadLimit)

	rt, err := attachChrome(conn, cmd, cfg)
	if err != nil {
		return stop(err)
	}
	return rt, nil
}

// reuseChrome 读取残留的调试端口并试连；连不上就当没有
func reuseChrome(portFile string) (*websocket.Conn, bool) {
	data, err := os.ReadFile(portFile)
	if err != nil {
		return nil, false
	}
	lines := strings.Split(strings.TrimSpace(string(data)), "\n")
	if len(lines) == 0 {
		return nil, false
	}
	port := strings.TrimSpace(lines[0])
	if port == "" {
		return nil, false
	}
	browserPath := "/devtools/browser"
	if len(lines) > 1 {
		if trimmed := strings.TrimSpace(lines[1]); trimmed != "" && strings.HasPrefix(trimmed, "/") {
			browserPath = trimmed
		}
	}

	dialer := websocket.Dialer{HandshakeTimeout: 2 * time.Second}
	conn, _, err := dialer.Dial(fmt.Sprintf("ws://127.0.0.1:%s%s", port, browserPath), nil)
	if err != nil {
		return nil, false
	}
	conn.SetReadLimit(cdpReadLimit)
	return conn, true
}

// attachChrome 接入一个页面标签：优先复用已有页面，没有才新建空白页
func attachChrome(conn *websocket.Conn, cmd *exec.Cmd, cfg Config) (*chromeRuntime, error) {
	rt := newChromeRuntime(cmd, conn)

	ctx, cancel := context.WithTimeout(context.Background(), cfg.Timeout)
	defer cancel()

	// 复用实例时如果总是新建标签，原来的页面会被留在旧标签里，
	// 我们的会话则attach到空白页——表现为「页面自己变成了 about:blank」
	targetID, err := pickPageTarget(ctx, rt)
	if err != nil || targetID == "" {
		var created struct {
			TargetID string `json:"targetId"`
		}
		if err := rt.callJSON(ctx, "", "Target.createTarget", map[string]any{"url": "about:blank"}, &created); err != nil {
			rt.Close()
			return nil, fmt.Errorf("创建标签页失败: %w", err)
		}
		if created.TargetID == "" {
			rt.Close()
			return nil, errors.New("创建标签页失败: 未拿到 targetId")
		}
		targetID = created.TargetID
	}

	var attached struct {
		SessionID string `json:"sessionId"`
	}
	if err := rt.callJSON(ctx, "", "Target.attachToTarget",
		map[string]any{"targetId": targetID, "flatten": true}, &attached); err != nil {
		rt.Close()
		return nil, fmt.Errorf("附加标签页失败: %w", err)
	}
	if attached.SessionID == "" {
		rt.Close()
		return nil, errors.New("附加标签页失败: 未拿到 sessionId")
	}

	rt.target = targetID
	rt.session = attached.SessionID
	if err := rt.callJSON(ctx, rt.session, "Page.enable", nil, nil); err != nil {
		rt.Close()
		return nil, fmt.Errorf("启用 Page 域失败: %w", err)
	}
	if err := rt.callJSON(ctx, rt.session, "Runtime.enable", nil, nil); err != nil {
		rt.Close()
		return nil, fmt.Errorf("启用 Runtime 域失败: %w", err)
	}
	return rt, nil
}

// pickPageTarget 挑一个已有页面标签：优先非空白页，其次任意页面
//
// 复用实例时用它代替 Target.createTarget，避免把用户正在看的页面留在旧标签里
func pickPageTarget(ctx context.Context, rt *chromeRuntime) (string, error) {
	var result struct {
		TargetInfos []struct {
			TargetID string `json:"targetId"`
			Type     string `json:"type"`
			URL      string `json:"url"`
		} `json:"targetInfos"`
	}
	if err := rt.callJSON(ctx, "", "Target.getTargets", nil, &result); err != nil {
		return "", err
	}

	fallback := ""
	for _, info := range result.TargetInfos {
		if info.Type != "page" || strings.HasPrefix(info.URL, "devtools://") {
			continue
		}
		if info.URL == "" || info.URL == "about:blank" {
			if fallback == "" {
				fallback = info.TargetID
			}
			continue
		}
		// 有真实页面就用它；多个时取最后一个（后出现的更可能是用户目标页）
		fallback = info.TargetID
	}
	return fallback, nil
}

// firstPageURL 找浏览器里第一个真实页面地址；会话自身停在空白页时用来找回现场
func (rt *chromeRuntime) firstPageURL(ctx context.Context) string {
	var result struct {
		TargetInfos []struct {
			Type string `json:"type"`
			URL  string `json:"url"`
		} `json:"targetInfos"`
	}
	if err := rt.callJSON(ctx, "", "Target.getTargets", nil, &result); err != nil {
		return ""
	}
	for _, info := range result.TargetInfos {
		if info.Type != "page" || strings.HasPrefix(info.URL, "devtools://") {
			continue
		}
		if info.URL == "" || info.URL == "about:blank" {
			continue
		}
		return info.URL
	}
	return ""
}

// waitDevToolsPort 读取 DevToolsActivePort：首行端口，次行浏览器 websocket 路径
func waitDevToolsPort(portFile string, timeout time.Duration) (string, string, error) {
	if timeout <= 0 {
		timeout = 20 * time.Second
	}
	deadline := time.Now().Add(timeout)
	for {
		data, err := os.ReadFile(portFile)
		if err == nil {
			lines := strings.Split(strings.TrimSpace(string(data)), "\n")
			if len(lines) > 0 {
				port := strings.TrimSpace(lines[0])
				if port != "" {
					path := "/devtools/browser"
					if len(lines) > 1 {
						if trimmed := strings.TrimSpace(lines[1]); trimmed != "" {
							path = trimmed
						}
					}
					return port, path, nil
				}
			}
		}
		if time.Now().After(deadline) {
			return "", "", fmt.Errorf("浏览器调试端口未就绪（%s）：可设置 GO_STRESS_BROWSER_CHROME 指定可执行文件", timeout)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

// resolveChromeBinary 解析浏览器可执行文件：显式配置优先，其次常见安装路径
func resolveChromeBinary(custom string) (string, error) {
	trimmed := strings.TrimSpace(custom)
	if trimmed != "" {
		info, err := os.Stat(trimmed)
		if err != nil || info.IsDir() {
			return "", fmt.Errorf("GO_STRESS_BROWSER_CHROME 指向的文件不可用: %s", trimmed)
		}
		return trimmed, nil
	}

	for _, candidate := range chromeCandidates() {
		if candidate == "" {
			continue
		}
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() {
			return candidate, nil
		}
	}
	for _, name := range []string{"google-chrome", "google-chrome-stable", "chromium", "chromium-browser", "msedge", "chrome"} {
		if path, err := exec.LookPath(name); err == nil {
			return path, nil
		}
	}
	return "", errors.New("未找到 Chrome/Chromium，请用 GO_STRESS_BROWSER_CHROME 指定可执行文件路径")
}

// chromeCandidates 各平台常见安装路径
func chromeCandidates() []string {
	home, _ := os.UserHomeDir()
	switch runtime.GOOS {
	case "darwin":
		return []string{
			"/Applications/Google Chrome.app/Contents/MacOS/Google Chrome",
			"/Applications/Chromium.app/Contents/MacOS/Chromium",
			"/Applications/Microsoft Edge.app/Contents/MacOS/Microsoft Edge",
			"/Applications/Brave Browser.app/Contents/MacOS/Brave Browser",
			filepath.Join(home, "Applications", "Google Chrome.app", "Contents", "MacOS", "Google Chrome"),
		}
	case "windows":
		return []string{
			filepath.Join(os.Getenv("ProgramFiles"), "Google", "Chrome", "Application", "chrome.exe"),
			filepath.Join(os.Getenv("ProgramFiles(x86)"), "Google", "Chrome", "Application", "chrome.exe"),
			filepath.Join(os.Getenv("LOCALAPPDATA"), "Google", "Chrome", "Application", "chrome.exe"),
			filepath.Join(os.Getenv("ProgramFiles"), "Microsoft", "Edge", "Application", "msedge.exe"),
		}
	default:
		return []string{
			"/usr/bin/google-chrome",
			"/usr/bin/google-chrome-stable",
			"/usr/bin/chromium",
			"/usr/bin/chromium-browser",
			"/snap/bin/chromium",
		}
	}
}

// marshalOptional 参数为 nil 时返回空负载
func marshalOptional(params any) (json.RawMessage, error) {
	if params == nil {
		return nil, nil
	}
	data, err := json.Marshal(params)
	if err != nil {
		return nil, err
	}
	return data, nil
}
