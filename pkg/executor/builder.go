/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2025-12-30 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-01-26 21:42:01
 * @FilePath: \go-stress\executor\builder.go
 * @Description: 结果构建器
 *
 * Copyright (c) 2025 by kamalyes, All Rights Reserved.
 */
package executor

import (
	"os"
	"strconv"
	"time"
	"unicode/utf8"
)

// DefaultMaxDetailBodyBytes 明细里请求/响应体的默认保留长度
//
// 明细要能排查问题，但把整段响应体塞进每条记录是内存放大最狠的一处：
// 压测下载类接口时单条响应可能几 MB，配合十万条明细直接把进程撑爆
// 超出部分截断并留下标记，完整体积仍记在 Size 里
const DefaultMaxDetailBodyBytes = 256 << 10

// envMaxDetailBody 明细 body 上限环境变量，0 表示不截断
const envMaxDetailBody = "GO_STRESS_MAX_DETAIL_BODY"

// detailBodyLimit 当前生效的明细 body 上限
var detailBodyLimit = readDetailBodyLimit()

func readDetailBodyLimit() int {
	raw := os.Getenv(envMaxDetailBody)
	if raw == "" {
		return DefaultMaxDetailBodyBytes
	}
	value, err := strconv.Atoi(raw)
	if err != nil || value < 0 {
		return DefaultMaxDetailBodyBytes
	}
	return value
}

// truncateMarker 截断标记
const truncateMarker = "…[truncated]"

// truncateText 按上限截断文本，按 UTF-8 字符边界回退，避免切出半个汉字
//
// 未超限时直接返回原串，不做 string→[]byte 的拷贝；真正截断才交给 truncateBytes，
// 截断逻辑（标记、字符边界、上限）只留一份
func truncateText(body string) string {
	limit := detailBodyLimit
	if limit <= 0 || len(body) <= limit {
		return body
	}
	// 上限比标记还短时无从拼接标记，直接硬截
	if limit <= len(truncateMarker) {
		return body[:limit]
	}
	return truncateBytes([]byte(body))
}

// truncateBytes 按上限截断字节串，超限时避免先整段转成字符串
func truncateBytes(body []byte) string {
	limit := detailBodyLimit
	if limit <= 0 || len(body) <= limit {
		return string(body)
	}

	cut := limit - len(truncateMarker)
	if cut < 0 {
		cut = 0
	}
	for cut > 0 && !utf8.RuneStart(body[cut]) {
		cut--
	}
	return string(body[:cut]) + truncateMarker
}

// BuildRequestResult 构建请求结果
func BuildRequestResult(resp *Response, err error) *RequestResult {
	result := &RequestResult{
		Success:   err == nil,
		Timestamp: time.Now(),
		Error:     err,
	}

	if resp != nil {
		result.StatusCode = resp.StatusCode
		result.Duration = resp.Duration
		result.Timing = resp.Timing
		result.Size = float64(len(resp.Body))

		// 填充请求详情
		result.URL = resp.RequestURL
		result.Method = resp.RequestMethod
		result.Query = resp.RequestQuery
		result.Headers = resp.RequestHeaders
		result.Body = truncateText(resp.RequestBody)

		// 填充响应详情
		result.ResponseBody = truncateBytes(resp.Body)
		result.ResponseHeaders = resp.Headers

		// 填充验证结果
		result.Verifications = resp.Verifications
	}

	return result
}
