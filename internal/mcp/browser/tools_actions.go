/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 02:56:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 03:22:00
 * @FilePath: \go-stress\internal\mcp\browser\tools_actions.go
 * @Description: 浏览器工具的打开、快照、点击、输入、截图实现
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package browser

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// browserSnapshot 页面快照
type browserSnapshot struct {
	Title    string           `json:"title"`
	URL      string           `json:"url"`
	Text     string           `json:"text"`
	Elements []browserElement `json:"elements"`
}

// browserElement 可交互元素
type browserElement struct {
	Ref   int    `json:"ref"`
	Tag   string `json:"tag"`
	Type  string `json:"type,omitempty"`
	Name  string `json:"name,omitempty"`
	ID    string `json:"id,omitempty"`
	Label string `json:"label,omitempty"`
	Href  string `json:"href,omitempty"`
}

// browserOpenTool 打开页面并返回首屏快照
func (r *Runtime) browserOpenTool(ctx context.Context, args json.RawMessage) (any, error) {
	var in struct {
		URL         string `json:"url"`
		WaitSeconds int    `json:"wait_seconds"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, fmt.Errorf("参数解析失败: %w", err)
	}
	started := time.Now()

	target, err := r.browserCheckAddress(ctx, "browser_open", in.URL)
	if err != nil {
		r.auditBrowser("browser_open", in.URL, false, err.Error(), time.Since(started))
		return nil, err
	}

	timeout := r.browserOpTimeout(in.WaitSeconds)

	rt, err := r.browserRuntime()
	if err != nil {
		r.auditBrowser("browser_open", target, false, err.Error(), time.Since(started))
		return nil, err
	}
	if err := rt.navigate(ctx, target, timeout); err != nil {
		r.auditBrowser("browser_open", target, true, "打开失败: "+err.Error(), time.Since(started))
		return nil, err
	}
	if err := r.browserGuardCurrent(ctx, rt, "browser_open"); err != nil {
		// 不再把页面导航到空白页：跳转是站点行为，抹掉现场反而让用户失去上下文
		r.auditBrowser("browser_open", target, false, "跳转后越界: "+err.Error(), time.Since(started))
		return nil, err
	}

	snap, err := r.takeSnapshot(ctx, rt, maxBrowserSnapshotElements, maxBrowserTextRunes)
	if err != nil {
		r.auditBrowser("browser_open", target, true, "快照失败: "+err.Error(), time.Since(started))
		return nil, err
	}
	r.auditBrowser("browser_open", snap.URL, true, snap.Title, time.Since(started))
	return map[string]any{
		"ok":       true,
		"url":      snap.URL,
		"title":    snap.Title,
		"text":     snap.Text,
		"elements": snap.Elements,
		"summary":  fmt.Sprintf("已打开 %s（%d 个可交互元素）", snap.URL, len(snap.Elements)),
	}, nil
}

// browserSnapshotTool 读取当前页面快照
func (r *Runtime) browserSnapshotTool(ctx context.Context, args json.RawMessage) (any, error) {
	var in struct {
		MaxElements int `json:"max_elements"`
		MaxChars    int `json:"max_chars"`
	}
	if len(args) > 0 {
		if err := json.Unmarshal(args, &in); err != nil {
			return nil, fmt.Errorf("参数解析失败: %w", err)
		}
	}
	started := time.Now()

	rt, err := r.browserRuntime()
	if err != nil {
		r.auditBrowser("browser_snapshot", "", false, err.Error(), time.Since(started))
		return nil, err
	}
	if err := r.browserGuardCurrent(ctx, rt, "browser_snapshot"); err != nil {
		r.auditBrowser("browser_snapshot", "", false, err.Error(), time.Since(started))
		return nil, err
	}

	elements := in.MaxElements
	if elements <= 0 || elements > maxBrowserSnapshotElements {
		elements = maxBrowserSnapshotElements
	}
	chars := in.MaxChars
	if chars <= 0 || chars > maxBrowserTextRunes {
		chars = maxBrowserTextRunes
	}

	snap, err := r.takeSnapshot(ctx, rt, elements, chars)
	if err != nil {
		r.auditBrowser("browser_snapshot", "", true, "失败: "+err.Error(), time.Since(started))
		return nil, err
	}
	r.auditBrowser("browser_snapshot", snap.URL, true, snap.Title, time.Since(started))
	return map[string]any{
		"ok":       true,
		"url":      snap.URL,
		"title":    snap.Title,
		"text":     snap.Text,
		"elements": snap.Elements,
		"summary":  fmt.Sprintf("%s（%d 个可交互元素）", snap.Title, len(snap.Elements)),
	}, nil
}

// browserClickTool 点击元素
func (r *Runtime) browserClickTool(ctx context.Context, args json.RawMessage) (any, error) {
	var in browserTargetInput
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, fmt.Errorf("参数解析失败: %w", err)
	}
	expression, err := browserElementExpression(in.Ref, in.Selector)
	if err != nil {
		return nil, err
	}
	return r.runBrowserAction(ctx, "browser_click", in.Label(), fmt.Sprintf(browserClickTemplate, expression))
}

// browserTypeTool 填写文本并可提交
func (r *Runtime) browserTypeTool(ctx context.Context, args json.RawMessage) (any, error) {
	var in struct {
		browserTargetInput
		Text   string `json:"text"`
		Submit bool   `json:"submit"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, fmt.Errorf("参数解析失败: %w", err)
	}
	expression, err := browserElementExpression(in.Ref, in.Selector)
	if err != nil {
		return nil, err
	}
	encoded, err := json.Marshal(in.Text)
	if err != nil {
		return nil, fmt.Errorf("文本序列化失败: %w", err)
	}
	return r.runBrowserAction(ctx, "browser_type", in.Label(),
		fmt.Sprintf(browserTypeTemplate, expression, string(encoded), in.Submit, in.Submit))
}

// browserEvalTool 在页面执行 JS
func (r *Runtime) browserEvalTool(ctx context.Context, args json.RawMessage) (any, error) {
	var in struct {
		Expression string `json:"expression"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, fmt.Errorf("参数解析失败: %w", err)
	}
	expression := strings.TrimSpace(in.Expression)
	if expression == "" {
		return nil, errors.New("expression 不能为空")
	}
	return r.runBrowserAction(ctx, "browser_eval", "", expression)
}

// browserScreenshotTool 截图落盘
func (r *Runtime) browserScreenshotTool(ctx context.Context, args json.RawMessage) (any, error) {
	var in struct {
		Path     string `json:"path"`
		FullPage bool   `json:"full_page"`
	}
	if len(args) > 0 {
		if err := json.Unmarshal(args, &in); err != nil {
			return nil, fmt.Errorf("参数解析失败: %w", err)
		}
	}
	started := time.Now()

	target, err := r.resolveScreenshotPath(in.Path)
	if err != nil {
		return nil, err
	}

	rt, err := r.browserRuntime()
	if err != nil {
		r.auditBrowser("browser_screenshot", "", false, err.Error(), time.Since(started))
		return nil, err
	}
	if err := r.browserGuardCurrent(ctx, rt, "browser_screenshot"); err != nil {
		r.auditBrowser("browser_screenshot", "", false, err.Error(), time.Since(started))
		return nil, err
	}

	result, err := rt.call(ctx, rt.session, "Page.captureScreenshot", map[string]any{
		"format":                "png",
		"captureBeyondViewport": in.FullPage,
		"fromSurface":           true,
	})
	if err != nil {
		r.auditBrowser("browser_screenshot", "", true, "截图失败: "+err.Error(), time.Since(started))
		return nil, fmt.Errorf("截图失败: %w", err)
	}
	var shot struct {
		Data string `json:"data"`
	}
	if err := json.Unmarshal(result, &shot); err != nil {
		return nil, fmt.Errorf("解析截图结果失败: %w", err)
	}
	image, err := base64.StdEncoding.DecodeString(shot.Data)
	if err != nil {
		return nil, fmt.Errorf("解码截图失败: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
		return nil, fmt.Errorf("创建截图目录失败: %w", err)
	}
	if err := os.WriteFile(target, image, 0o644); err != nil {
		return nil, fmt.Errorf("写入截图失败: %w", err)
	}

	relative, _ := filepath.Rel(r.opts.WorkDir(), target)
	r.auditBrowser("browser_screenshot", relative, true, fmt.Sprintf("%d bytes", len(image)), time.Since(started))
	return map[string]any{
		"ok":       true,
		"path":     relative,
		"absolute": target,
		"bytes":    len(image),
		"summary":  fmt.Sprintf("截图已保存到 %s", relative),
	}, nil
}

// browserCloseTool 关闭浏览器
func (r *Runtime) browserCloseTool(_ context.Context, _ json.RawMessage) (any, error) {
	started := time.Now()
	r.rtMu.Lock()
	rt := r.rt
	r.rt = nil
	r.rtMu.Unlock()

	if rt == nil {
		return map[string]any{"ok": true, "summary": "浏览器未启动，无需关闭"}, nil
	}
	rt.Close()
	r.auditBrowser("browser_close", "", true, "已关闭", time.Since(started))
	return map[string]any{"ok": true, "summary": "浏览器已关闭"}, nil
}

// browserTargetInput 元素定位参数
type browserTargetInput struct {
	Ref      int    `json:"ref"`
	Selector string `json:"selector"`
}

// Label 审计日志里的目标描述
func (in browserTargetInput) Label() string {
	if selector := strings.TrimSpace(in.Selector); selector != "" {
		return "selector=" + selector
	}
	if in.Ref > 0 {
		return fmt.Sprintf("ref=%d", in.Ref)
	}
	return ""
}

// runBrowserAction 统一执行点击/输入/求值：先校验域名，执行后再校验一次
func (r *Runtime) runBrowserAction(ctx context.Context, tool, label, expression string) (any, error) {
	started := time.Now()

	rt, err := r.browserRuntime()
	if err != nil {
		r.auditBrowser(tool, label, false, err.Error(), time.Since(started))
		return nil, err
	}
	if err := r.browserGuardCurrent(ctx, rt, tool); err != nil {
		r.auditBrowser(tool, label, false, err.Error(), time.Since(started))
		return nil, err
	}

	// 点击/输入前先保证页面里有操作光标，用户能在实时画面里看到落点
	if tool == "browser_click" || tool == "browser_type" {
		r.ensureBrowserOverlay(ctx, rt)
	}

	raw, err := rt.evaluate(ctx, expression)
	if err != nil {
		r.auditBrowser(tool, label, true, "失败: "+err.Error(), time.Since(started))
		return nil, err
	}

	if tool != "browser_eval" {
		// 点击可能触发跳转或异步渲染，等页面稳定后再判断落地页
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(browserSettleAfterAction):
		}
	}

	current := rt.locationHref(ctx)
	if err := r.browserEnsureHref(ctx, tool, current); err != nil {
		// 保留现场：后续动作仍会先过白名单校验，不会悄悄在越界页面继续操作
		r.auditBrowser(tool, label, false, "动作后越界: "+err.Error(), time.Since(started))
		return nil, err
	}

	// 页面脚本返回 {ok:false} 时按失败处理，模型能立刻纠正定位方式
	var scriptResult map[string]any
	if json.Unmarshal(raw, &scriptResult) == nil {
		if ok, exists := scriptResult["ok"]; exists {
			if succeeded, isBool := ok.(bool); isBool && !succeeded {
				message, _ := scriptResult["error"].(string)
				if message == "" {
					message = "页面脚本执行失败"
				}
				r.auditBrowser(tool, label, true, message, time.Since(started))
				return map[string]any{"ok": false, "error": message, "url": current}, nil
			}
		}
	}

	// 把脚本结果还原成 JSON 值再回传，避免中文被转义成 \uXXXX 影响可读性
	var result any = string(raw)
	var decoded any
	if err := json.Unmarshal(raw, &decoded); err == nil {
		result = decoded
	}

	r.auditBrowser(tool, label, true, current, time.Since(started))
	return map[string]any{
		"ok":      true,
		"url":     current,
		"result":  result,
		"summary": fmt.Sprintf("%s 执行完成，当前页面 %s", tool, current),
	}, nil
}

// takeSnapshot 注入脚本采集页面结构与正文
func (r *Runtime) takeSnapshot(ctx context.Context, rt *chromeRuntime, maxElements, maxChars int) (*browserSnapshot, error) {
	expression := fmt.Sprintf(browserSnapshotTemplate, maxElements, maxChars)
	raw, err := rt.evaluate(ctx, expression)
	if err != nil {
		return nil, err
	}
	var snap browserSnapshot
	if err := json.Unmarshal(raw, &snap); err != nil {
		return nil, fmt.Errorf("解析页面快照失败: %w", err)
	}
	return &snap, nil
}
