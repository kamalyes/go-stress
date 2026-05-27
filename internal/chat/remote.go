/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\chat\remote.go
 * @Description: 终端会话访问 Master 控制台：/plan /task /node /notify 的数据来源
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package chat

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
)

// defaultMasterBaseURL 终端默认连接的 Master 地址，与 MCP 集群工具保持一致
const defaultMasterBaseURL = "http://127.0.0.1:8080"

// masterClient 访问 Master 控制台 HTTP API 的最小客户端
type masterClient struct {
	baseURL string
	token   string
	client  *http.Client
}

// newMasterClient 按 GO_STRESS_MASTER_URL 与 GO_STRESS_API_TOKEN 构造客户端
func newMasterClient() *masterClient {
	base := strings.TrimSpace(os.Getenv("GO_STRESS_MASTER_URL"))
	if base == "" {
		base = defaultMasterBaseURL
	}
	return &masterClient{
		baseURL: strings.TrimRight(base, "/"),
		token:   strings.TrimSpace(os.Getenv("GO_STRESS_API_TOKEN")),
		client:  &http.Client{Timeout: 8 * time.Second},
	}
}

// call 发一次请求并解析 JSON 对象响应；4xx/5xx 带出响应体方便定位
func (c *masterClient) call(method, path string, body any) (map[string]any, error) {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("序列化请求失败: %w", err)
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, c.baseURL+path, reader)
	if err != nil {
		return nil, fmt.Errorf("构造请求失败: %w", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if c.token != "" {
		req.Header.Set("Authorization", "Bearer "+c.token)
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("连接 Master 失败（%s）: %w", c.baseURL, err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return nil, fmt.Errorf("读取 Master 响应失败: %w", err)
	}
	if resp.StatusCode >= http.StatusBadRequest {
		return nil, fmt.Errorf("Master 返回 %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	if len(bytes.TrimSpace(raw)) == 0 {
		return map[string]any{}, nil
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("解析 Master 响应失败: %w", err)
	}
	return out, nil
}

// remoteItems 从响应对象里取列表
func remoteItems(payload map[string]any, keys ...string) []map[string]any {
	var list []any
	for _, key := range keys {
		if items, ok := payload[key].([]any); ok {
			list = items
			break
		}
	}
	out := make([]map[string]any, 0, len(list))
	for _, item := range list {
		if row, ok := item.(map[string]any); ok {
			out = append(out, row)
		}
	}
	return out
}

// remoteMap 读取嵌套对象
func remoteMap(item map[string]any, key string) map[string]any {
	if nested, ok := item[key].(map[string]any); ok {
		return nested
	}
	return nil
}

// remoteText 按候选键顺序取文本；数字去掉多余小数，布尔转成是/否
func remoteText(item map[string]any, keys ...string) string {
	for _, key := range keys {
		value, ok := item[key]
		if !ok || value == nil {
			continue
		}
		switch typed := value.(type) {
		case string:
			return typed
		case bool:
			if typed {
				return "是"
			}
			return "否"
		case float64:
			if typed == float64(int64(typed)) {
				return fmt.Sprintf("%d", int64(typed))
			}
			return fmt.Sprintf("%.1f", typed)
		default:
			return fmt.Sprintf("%v", typed)
		}
	}
	return ""
}

// remoteNumber 读取数字字段，兼容字符串形式
func remoteNumber(item map[string]any, keys ...string) float64 {
	for _, key := range keys {
		switch typed := item[key].(type) {
		case float64:
			return typed
		case string:
			var parsed float64
			if _, err := fmt.Sscanf(typed, "%f", &parsed); err == nil {
				return parsed
			}
		}
	}
	return 0
}

// remoteListLen 读取数组字段长度
func remoteListLen(item map[string]any, key string) int {
	if list, ok := item[key].([]any); ok {
		return len(list)
	}
	return 0
}

// stateLabel 把 protojson 枚举名缩成易读状态：TASK_STATE_RUNNING → running
func stateLabel(value string) string {
	value = strings.TrimSpace(value)
	for _, prefix := range []string{"TASK_STATE_", "AGENT_STATE_", "PROTOCOL_"} {
		value = strings.TrimPrefix(value, prefix)
	}
	return strings.ToLower(value)
}

// shortTime 把 RFC3339 时间裁成「日期 时间」，解析失败原样返回
func shortTime(value string) string {
	value = strings.TrimSpace(value)
	if value == "" {
		return ""
	}
	if parsed, err := time.Parse(time.RFC3339Nano, value); err == nil {
		return parsed.Local().Format("01-02 15:04")
	}
	if parsed, err := time.Parse(time.RFC3339, value); err == nil {
		return parsed.Local().Format("01-02 15:04")
	}
	if len(value) > 19 {
		return strings.Replace(value[:19], "T", " ", 1)
	}
	return strings.Replace(value, "T", " ", 1)
}
