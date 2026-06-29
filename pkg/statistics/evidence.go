/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-26 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-26 00:00:00
 * @FilePath: \go-stress\pkg\statistics\evidence.go
 * @Description: 证据链：把失败请求拼成可复现的 cURL 命令，并对敏感请求头脱敏
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package statistics

import (
	"fmt"
	"sort"
	"strings"

	"github.com/kamalyes/go-stress/pkg/types"
)

// sensitiveHeaderKeys 复现命令里必须脱敏的请求头
//
// 报告经常被转发或贴进工单：把 Authorization/Cookie 原样写进 cURL，
// 等于顺手把令牌泄露给了所有看过报告的人
//
// [EN] Headers that must be redacted in reproduction commands to avoid leaking credentials.
var sensitiveHeaderKeys = map[string]bool{
	"authorization":       true,
	"proxy-authorization": true,
	"cookie":              true,
	"set-cookie":          true,
	"x-api-key":           true,
	"x-auth-token":        true,
	"x-access-token":      true,
	"x-csrf-token":        true,
}

// BuildCurl 把一条请求结果拼成可直接执行的 cURL 命令
//
// 只拼请求侧信息：方法、URL、Query、请求头与请求体；响应报文属于证据，
// 不会出现在复现命令里
//
// [EN] Builds an executable cURL command from a request result (request side only).
func BuildCurl(result *types.RequestResult) string {
	if result == nil {
		return ""
	}
	method := strings.ToUpper(strings.TrimSpace(result.Method))
	if method == "" {
		method = "GET"
	}
	target := strings.TrimSpace(result.URL)
	if target == "" {
		return ""
	}
	query := strings.TrimSpace(result.Query)
	if query != "" && !strings.Contains(target, "?") {
		target += "?" + query
	}

	parts := []string{"curl", "-X", method, shellQuote(target)}
	headers := redactHeaders(result.Headers)
	keys := make([]string, 0, len(headers))
	for key := range headers {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		parts = append(parts, "-H", shellQuote(key+": "+headers[key]))
	}
	if body := strings.TrimSpace(result.Body); body != "" {
		parts = append(parts, "--data-raw", shellQuote(body))
	}
	return strings.Join(parts, " ")
}

// redactHeaders 复制请求头并替换敏感值
//
// [EN] Copies headers and replaces sensitive values with a placeholder.
func redactHeaders(headers map[string]string) map[string]string {
	if len(headers) == 0 {
		return nil
	}
	out := make(map[string]string, len(headers))
	for key, value := range headers {
		if sensitiveHeaderKeys[strings.ToLower(strings.TrimSpace(key))] {
			out[key] = "***"
			continue
		}
		out[key] = value
	}
	return out
}

// shellQuote 单引号转义：body 里常有双引号与 $ 符号，单引号最安全
//
// [EN] Single-quote escaping for shell arguments.
func shellQuote(value string) string {
	if value == "" {
		return "''"
	}
	return "'" + strings.ReplaceAll(value, "'", `'\''`) + "'"
}

// FailedVerifications 过滤出断言失败的校验项
//
// [EN] Returns the failed verification entries of a sample.
func FailedVerifications(result *types.RequestResult) []types.VerificationResult {
	if result == nil || len(result.Verifications) == 0 {
		return nil
	}
	out := make([]types.VerificationResult, 0, len(result.Verifications))
	for _, item := range result.Verifications {
		if item.Success || item.Skipped {
			continue
		}
		out = append(out, item)
	}
	return out
}

// EvidenceSummary 证据链摘要：给报告与日志用的一句话结论
//
// [EN] One-line evidence summary for reports and logs.
func EvidenceSummary(result *types.RequestResult) string {
	if result == nil {
		return ""
	}
	failed := FailedVerifications(result)
	if len(failed) == 0 {
		return fmt.Sprintf("%s %s -> %d（%s）", result.Method, result.URL, result.StatusCode, result.ErrorMsg)
	}
	return fmt.Sprintf("%s %s -> %d，%d 项断言未通过：%s",
		result.Method, result.URL, result.StatusCode, len(failed), failed[0].Message)
}
