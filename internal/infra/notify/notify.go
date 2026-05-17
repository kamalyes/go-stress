/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 15:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 15:00:00
 * @FilePath: \go-stress\notify\notify.go
 * @Description: 压测结果通知（钉钉 / 企业微信机器人 webhook）
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package notify

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// 通知渠道
const (
	KindDingTalk = "dingtalk" // 钉钉群机器人
	KindWeCom    = "wecom"    // 企业微信群机器人
)

// 触发时机
const (
	OnAlways  = "always"  // 每轮压测结束都发
	OnFailure = "failure" // 仅达标线未通过或执行失败时发
)

// defaultTimeout 单次通知的超时
//
// 通知是收尾动作，不能让它拖住进程退出：webhook 不通时最多等这么久
const defaultTimeout = 5 * time.Second

// Options 一次通知的发送参数
type Options struct {
	Kind    string        `json:"kind,omitempty" yaml:"kind,omitempty"`       // dingtalk（默认）| wecom
	URL     string        `json:"url" yaml:"url"`                             // 机器人 webhook 地址
	On      string        `json:"on,omitempty" yaml:"on,omitempty"`           // always（默认）| failure
	Timeout time.Duration `json:"timeout,omitempty" yaml:"timeout,omitempty"` // 0 取 defaultTimeout
}

// Validate 校验配置
func (o *Options) Validate() error {
	if o == nil {
		return fmt.Errorf("通知配置为空")
	}
	if strings.TrimSpace(o.URL) == "" {
		return fmt.Errorf("notify.url 不能为空")
	}
	if u, err := url.Parse(o.URL); err != nil || (u.Scheme != "http" && u.Scheme != "https") {
		return fmt.Errorf("notify.url 必须是 http(s) 地址")
	}
	switch o.Kind {
	case "", KindDingTalk, KindWeCom:
	default:
		return fmt.Errorf("notify.kind 只支持 dingtalk/wecom，收到 %q", o.Kind)
	}
	switch o.On {
	case "", OnAlways, OnFailure:
	default:
		return fmt.Errorf("notify.on 只支持 always/failure，收到 %q", o.On)
	}
	return nil
}

// ShouldSend 按配置与本次是否通过判断是否发送
func (o *Options) ShouldSend(passed bool) bool {
	if o == nil || o.URL == "" {
		return false
	}
	return o.On != OnFailure || !passed
}

// kind 归一化渠道名
func (o *Options) kind() string {
	if o.Kind == "" {
		return KindDingTalk
	}
	return o.Kind
}

// Send 发送一条 markdown 通知
//
// 两个渠道的报文只在字段名上有差别：钉钉的 markdown 用 title/text，
// 企业微信用 content；其余（POST、errcode 校验）完全一致
//
// [EN] Sends one markdown notification. The two channels differ only in the markdown field names: DingTalk uses
// title/text while WeCom uses content; the POST and errcode handling are shared.
func Send(ctx context.Context, opts Options, title, markdown string) error {
	if err := opts.Validate(); err != nil {
		return err
	}

	var payload any
	switch opts.kind() {
	case KindWeCom:
		payload = map[string]any{
			"msgtype":  "markdown",
			"markdown": map[string]string{"content": markdown},
		}
	default:
		payload = map[string]any{
			"msgtype":  "markdown",
			"markdown": map[string]string{"title": title, "text": markdown},
		}
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("序列化通知失败: %w", err)
	}

	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	reqCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(reqCtx, http.MethodPost, opts.URL, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("构造通知请求失败: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return fmt.Errorf("发送通知失败: %w", err)
	}
	defer resp.Body.Close()

	respBody, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("通知接口返回 %d: %s", resp.StatusCode, strings.TrimSpace(string(respBody)))
	}

	// 两家机器人都用 HTTP 200 表示「已收到」，真正的结果在 errcode 里：
	// 地址写错、被限流、关键词不匹配时都会返回 200 + 非零 errcode
	var result struct {
		ErrCode int    `json:"errcode"`
		ErrMsg  string `json:"errmsg"`
	}
	if err := json.Unmarshal(respBody, &result); err == nil && result.ErrCode != 0 {
		return fmt.Errorf("通知被拒绝（errcode=%d）: %s", result.ErrCode, result.ErrMsg)
	}
	return nil
}
