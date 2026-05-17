/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-22 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-22 00:00:00
 * @FilePath: \go-stress\scripting\http.go
 * @Description: 脚本发起的 HTTP 调用（后台保活脚本主动换新会话用）
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package scripting

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

const (
	// maxScriptHTTPBody 单次脚本 HTTP 调用的响应体上限
	//
	// 保活脚本只需要读回令牌，给 4MB 已经远超实际需要；
	// 不设上限时一个错发的下载地址能把压测进程的内存吃满
	maxScriptHTTPBody = 4 << 20
	// maxScriptHTTPRedirects 跟随重定向的次数上限
	maxScriptHTTPRedirects = 3
	// defaultScriptHTTPMethod 未指定方法时的默认值
	defaultScriptHTTPMethod = http.MethodGet
)

// scriptHTTPClient 脚本共用的 HTTP 客户端
//
// 连接复用照常享受 Transport 的池化；超时不挂在 Client 上，
// 而是由每次调用的 ctx 决定：同一个脚本在请求钩子里是 100ms、
// 在保活任务里是 5s，用固定 Client 超时反而会把两种场景绑死
var scriptHTTPClient = &http.Client{
	CheckRedirect: func(req *http.Request, via []*http.Request) error {
		if len(via) >= maxScriptHTTPRedirects {
			return fmt.Errorf("重定向超过 %d 次，已停止跟随", maxScriptHTTPRedirects)
		}
		return nil
	},
}

// ScriptHTTP 由脚本发起一次 HTTP 调用
//
// 返回值语义与 HTTP 客户端一致：只要拿到了响应就是 (status, body, nil)，
// 4xx/5xx 也算拿到了响应 —— 脚本要根据状态码自己判断成功与否；
// error 只表示请求本身没发出去或读不回来
//
// 只放行 http/https：脚本是配置里写的，让它能访问 file:// 只是给自己留一个坑
func ScriptHTTP(ctx context.Context, method, url string, headers map[string]string, body string) (int, string, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	method = strings.ToUpper(strings.TrimSpace(method))
	if method == "" {
		method = defaultScriptHTTPMethod
	}
	target := strings.TrimSpace(url)
	if target == "" {
		return 0, "", errors.New("http: 缺少 url")
	}
	// 用 http.NewRequestWithContext 而不是 http.NewRequest + 手动挂 ctx：
	// 后者容易在错误分支上漏掉，泄漏一个永不结束的请求
	var payload io.Reader
	if body != "" {
		payload = strings.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, target, payload)
	if err != nil {
		return 0, "", fmt.Errorf("http: 构造请求失败: %w", err)
	}
	if req.URL.Scheme != "http" && req.URL.Scheme != "https" {
		return 0, "", fmt.Errorf("http: 只支持 http/https，收到 %q", req.URL.Scheme)
	}
	for name, value := range headers {
		if name == "" {
			continue
		}
		req.Header.Set(name, value)
	}

	resp, err := scriptHTTPClient.Do(req)
	if err != nil {
		return 0, "", fmt.Errorf("http: 请求失败: %w", err)
	}
	defer resp.Body.Close()

	// 截断而不是报错：脚本只想读一段令牌，超长响应按上限读完即可
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxScriptHTTPBody))
	if err != nil {
		return resp.StatusCode, string(data), fmt.Errorf("http: 读取响应失败: %w", err)
	}
	return resp.StatusCode, string(data), nil
}
