/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 22:05:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 22:05:00
 * @FilePath: \go-stress\mcp\browser_live.go
 * @Description: 浏览器实时状态与视口帧：控制台据此显示「它正在操作什么」
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package browser

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// maxBrowserActionHistory 实时面板保留的动作条数
const maxBrowserActionHistory = 12

// ErrBrowserNotRunning 浏览器尚未启动
var ErrBrowserNotRunning = errors.New("浏览器还没启动")

// browserAction 一次浏览器动作
type browserAction struct {
	Tool    string
	Target  string
	Detail  string
	Allowed bool
	At      time.Time
}

// ActionView 下发给前端的动作条目
type ActionView struct {
	Tool    string    `json:"tool"`
	Target  string    `json:"target,omitempty"`
	Detail  string    `json:"detail,omitempty"`
	Allowed bool      `json:"allowed"`
	At      time.Time `json:"at"`
}

// Live 浏览器实时状态
type Live struct {
	// Enabled 浏览器工具是否开启
	Enabled bool `json:"enabled"`
	// Running 浏览器进程是否已启动
	Running bool `json:"running"`
	// Headless 是否无头运行（false 表示能看到真实窗口）
	Headless bool `json:"headless"`
	// URL / Title 当前页面
	URL   string `json:"url,omitempty"`
	Title string `json:"title,omitempty"`
	// Tool / Target / Detail 最近一次动作
	Tool   string `json:"tool,omitempty"`
	Target string `json:"target,omitempty"`
	Detail string `json:"detail,omitempty"`
	// Allowed 最近一次动作是否被放行
	Allowed bool `json:"allowed"`
	// At 最近一次动作时间；没有动作时不下发
	At *time.Time `json:"at,omitempty"`
	// Actions 最近的动作序列（新在前），用于面板里的操作时间线
	Actions []ActionView `json:"actions,omitempty"`
	// Streaming 是否有控制台正在订阅推流
	Streaming bool `json:"streaming"`
	// Subscribers 正在看实时画面的客户端数量
	Subscribers int `json:"subscribers"`
	// FrameAt 最近一帧画面时间
	FrameAt *time.Time `json:"frame_at,omitempty"`
}

// recordBrowserAction 记录一次动作；审计关闭时也要记，实时面板靠它
func (r *Runtime) recordBrowserAction(tool, target string, allowed bool, detail string) {
	action := browserAction{
		Tool:    tool,
		Target:  target,
		Detail:  truncateAudit(detail),
		Allowed: allowed,
		At:      time.Now(),
	}

	r.liveMu.Lock()
	r.live = action
	r.actions = append(r.actions, action)
	if len(r.actions) > maxBrowserActionHistory {
		r.actions = r.actions[len(r.actions)-maxBrowserActionHistory:]
	}
	r.liveMu.Unlock()
}

// Live 读实时状态：浏览器在跑时顺带取当前地址与标题
func (r *Runtime) Live(ctx context.Context) Live {
	r.cfgMu.RLock()
	live := Live{Enabled: r.cfg.Enabled, Headless: r.cfg.Headless}
	r.cfgMu.RUnlock()

	r.liveMu.Lock()
	action := r.live
	// 新的在前，前端直接渲染成时间线
	actions := make([]ActionView, 0, len(r.actions))
	for index := len(r.actions) - 1; index >= 0; index-- {
		item := r.actions[index]
		actions = append(actions, ActionView{
			Tool:    item.Tool,
			Target:  item.Target,
			Detail:  item.Detail,
			Allowed: item.Allowed,
			At:      item.At,
		})
	}
	r.liveMu.Unlock()
	live.Actions = actions

	live.Subscribers, live.FrameAt = r.cast.stats()
	live.Streaming = live.Subscribers > 0

	if !action.At.IsZero() {
		live.Tool = action.Tool
		live.Target = action.Target
		live.Detail = action.Detail
		live.Allowed = action.Allowed
		at := action.At
		live.At = &at
	}

	rt := r.currentBrowser()
	if rt == nil {
		return live
	}
	live.Running = true

	// 取状态失败不影响面板：可能正卡在导航里
	callCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	raw, err := rt.evaluate(callCtx, `({url: location.href, title: document.title})`)
	if err != nil {
		return live
	}
	var page struct {
		URL   string `json:"url"`
		Title string `json:"title"`
	}
	if json.Unmarshal(raw, &page) == nil {
		live.URL, live.Title = page.URL, page.Title
	}
	return live
}

// Frame 抓一帧视口（JPEG）：控制台轮询显示，比整页 PNG 省带宽
func (r *Runtime) Frame(ctx context.Context) ([]byte, error) {
	rt := r.currentBrowser()
	if rt == nil {
		return nil, ErrBrowserNotRunning
	}

	callCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	result, err := rt.call(callCtx, rt.session, "Page.captureScreenshot", map[string]any{
		"format":      "jpeg",
		"quality":     65,
		"fromSurface": true,
	})
	if err != nil {
		return nil, err
	}

	var shot struct {
		Data string `json:"data"`
	}
	if err := json.Unmarshal(result, &shot); err != nil {
		return nil, err
	}
	return base64.StdEncoding.DecodeString(shot.Data)
}

// currentBrowser 取当前实例，但不触发启动
func (r *Runtime) currentBrowser() *chromeRuntime {
	r.rtMu.Lock()
	defer r.rtMu.Unlock()
	return r.rt
}

// SetHeadless 切换无头模式
//
// headless 是启动参数，只能重启实例；重启后会回到原地址，
// 登录态靠 profile 目录保留，不丢 cookie
func (r *Runtime) SetHeadless(ctx context.Context, headless bool) (string, error) {
	r.cfgMu.RLock()
	enabled := r.cfg.Enabled
	current := r.cfg.Headless
	r.cfgMu.RUnlock()
	if !enabled {
		return "", errors.New("浏览器工具未开启")
	}
	if current == headless {
		return "", nil
	}

	lastURL := ""
	if rt := r.currentBrowser(); rt != nil {
		lastURL = strings.TrimSpace(rt.locationHref(ctx))
		// 会话停在空白页时，从其它标签里找回现场，避免重启后丢掉用户页面
		if lastURL == "" || lastURL == "about:blank" {
			if recovered := rt.firstPageURL(ctx); recovered != "" {
				lastURL = recovered
			}
		}
	}

	r.rtMu.Lock()
	old := r.rt
	r.rt = nil
	r.rtMu.Unlock()
	if old != nil {
		old.Close()
	}
	r.cast.reset()

	r.cfgMu.Lock()
	r.cfg.Headless = headless
	timeout := r.cfg.Timeout
	r.cfgMu.Unlock()

	mode := "已切到真实窗口"
	if headless {
		mode = "已切回无头模式"
	}
	r.recordBrowserAction("browser_window", lastURL, true, mode)

	if lastURL == "" || lastURL == "about:blank" {
		return "", nil
	}

	rt, err := r.browserRuntime()
	if err != nil {
		return lastURL, err
	}
	if err := rt.navigate(ctx, lastURL, timeout); err != nil {
		return lastURL, err
	}
	return lastURL, nil
}
