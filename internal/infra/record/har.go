/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 19:45:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 19:45:00
 * @FilePath: \go-stress\recorder\har.go
 * @Description: 把录制结果导出成 HAR，直接复用 HAR 导入向导
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package recorder

import (
	"encoding/json"
	"time"
)

type harDocument struct {
	Log harLog `json:"log"`
}

type harLog struct {
	Version string     `json:"version"`
	Creator harCreator `json:"creator"`
	Entries []harEntry `json:"entries"`
}

type harCreator struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type harEntry struct {
	ResourceType    string      `json:"_resourceType"`
	StartedDateTime string      `json:"startedDateTime"`
	Time            int         `json:"time"`
	Request         harRequest  `json:"request"`
	Response        harResponse `json:"response"`
	Timings         harTimings  `json:"timings"`
}

type harRequest struct {
	Method   string       `json:"method"`
	URL      string       `json:"url"`
	Headers  []harNameVal `json:"headers"`
	PostData *harPostData `json:"postData,omitempty"`
}

type harResponse struct {
	Status  int          `json:"status"`
	Headers []harNameVal `json:"headers"`
	Content harContent   `json:"content"`
}

type harContent struct {
	MimeType string `json:"mimeType"`
	Text     string `json:"text"`
	Encoding string `json:"encoding,omitempty"`
}

type harPostData struct {
	MimeType string `json:"mimeType"`
	Text     string `json:"text"`
}

type harNameVal struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type harTimings struct {
	Send    int `json:"send"`
	Wait    int `json:"wait"`
	Receive int `json:"receive"`
}

// HAR 把当前录制结果导出为 HAR 文档
//
// 结构与浏览器导出的 HAR 保持兼容，HAR 导入向导与 config.ParseHAR 可以
// 原样消费：录制 → 重排顺序 → 配置变量 → 生成压测配置，走同一条链路
func (p *Proxy) HAR() []byte {
	doc := harDocument{
		Log: harLog{
			Version: "1.2",
			Creator: harCreator{Name: "go-stress-recorder", Version: "1.0"},
		},
	}

	if p != nil {
		p.mu.RLock()
		entries := make([]Entry, len(p.entries))
		copy(entries, p.entries)
		p.mu.RUnlock()

		doc.Log.Entries = make([]harEntry, 0, len(entries))
		for _, entry := range entries {
			doc.Log.Entries = append(doc.Log.Entries, toHAREntry(entry))
		}
	}

	data, err := json.Marshal(doc)
	if err != nil {
		return []byte(`{"log":{"entries":[]}}`)
	}
	return data
}

func toHAREntry(entry Entry) harEntry {
	request := harRequest{
		Method:  entry.Method,
		URL:     entry.URL,
		Headers: toHARHeaders(entry.RequestHeaders),
	}
	if entry.RequestBody != "" {
		request.PostData = &harPostData{MimeType: entry.MimeType, Text: entry.RequestBody}
	}

	content := harContent{MimeType: entry.MimeType, Text: entry.ResponseBody}
	if entry.ResponseEncoding == "base64" {
		// 二进制响应在录制时已转成 base64，HAR 解析侧会按 encoding 解码
		content.Encoding = "base64"
	}

	return harEntry{
		ResourceType:    "xhr",
		StartedDateTime: entry.Time.Format(time.RFC3339Nano),
		Request:         request,
		Response: harResponse{
			Status:  entry.Status,
			Headers: toHARHeaders(entry.ResponseHeaders),
			Content: content,
		},
	}
}

func toHARHeaders(headers map[string]string) []harNameVal {
	out := make([]harNameVal, 0, len(headers))
	for name, value := range headers {
		out = append(out, harNameVal{Name: name, Value: value})
	}
	return out
}
