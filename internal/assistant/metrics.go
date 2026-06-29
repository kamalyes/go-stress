/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\assistant\metrics.go
 * @Description: 助手模型调用指标：按 provider / model 记录次数、错误、延迟与 token
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"net/url"
	"strings"
	"time"

	llmx "github.com/kamalyes/go-llmx"
	"github.com/kamalyes/go-stress/internal/infra/metrics"
)

// observeModelCall 记录一次模型调用：provider 取端点域名，失败也计数便于算错误率
//
// [EN] Records one model call; provider is the endpoint host, failures included for error rate.
func observeModelCall(settings Settings, started time.Time, resp *llmx.Response, err error) {
	promptTokens, completionTokens := 0, 0
	if resp != nil {
		promptTokens = resp.Usage.PromptTokens
		completionTokens = resp.Usage.CompletionTokens
	}
	metrics.DefaultRegistry().RecordModelCall(
		modelProvider(settings.BaseURL),
		settings.Model,
		"main",
		time.Since(started),
		err,
		promptTokens,
		completionTokens,
	)
}

func modelProvider(baseURL string) string {
	parsed, err := url.Parse(strings.TrimSpace(baseURL))
	if err == nil && parsed.Host != "" {
		return parsed.Host
	}
	return "default"
}
