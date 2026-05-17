/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 22:10:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 22:10:00
 * @FilePath: \go-stress\assistant\browser_api.go
 * @Description: 浏览器实时画面接口：状态轮询 + 视口帧，让用户看到它正在操作什么
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// HandleBrowserLive GET /api/v1/assistant/browser/live：当前地址、标题与最近动作
func (s *Service) HandleBrowserLive(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "只支持 GET"})
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	writeJSON(w, http.StatusOK, s.tools.BrowserLive(r.Context()))
}

// HandleBrowserFrame GET /api/v1/assistant/browser/frame：抓一帧视口
//
// 直接写二进制，不走 writeJSON：前端把它当 <img src> 轮询
func (s *Service) HandleBrowserFrame(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "只支持 GET"})
		return
	}

	frame, err := s.tools.BrowserFrame(r.Context())
	if err != nil {
		w.Header().Set("Cache-Control", "no-store")
		writeJSON(w, http.StatusNotFound, map[string]any{"error": err.Error()})
		return
	}

	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "no-store, no-cache, must-revalidate")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(frame)
}

// HandleBrowserStream GET /api/v1/assistant/browser/stream：SSE 持续推帧
//
// 走 CDP screencast，浏览器有变化就推，比定时截图更接近「实时画面」
func (s *Service) HandleBrowserStream(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "只支持 GET"})
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeJSON(w, http.StatusInternalServerError, map[string]any{"error": "当前连接不支持流式输出"})
		return
	}

	w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Connection", "keep-alive")
	w.Header().Set("X-Accel-Buffering", "no")
	w.WriteHeader(http.StatusOK)
	flusher.Flush()

	frames, cancel, err := s.tools.BrowserStream()
	if err != nil {
		fmt.Fprintf(w, "event: error\ndata: %s\n\n", strings.ReplaceAll(err.Error(), "\n", " "))
		flusher.Flush()
		return
	}
	defer cancel()

	heartbeat := time.NewTicker(15 * time.Second)
	defer heartbeat.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-heartbeat.C:
			if _, err := fmt.Fprint(w, ": ping\n\n"); err != nil {
				return
			}
			flusher.Flush()
		case frame := <-frames:
			if _, err := fmt.Fprintf(w, "data: %s\n\n", base64.StdEncoding.EncodeToString(frame)); err != nil {
				return
			}
			flusher.Flush()
		}
	}
}

// HandleBrowserWindow POST /api/v1/assistant/browser/window：切换无头 / 真实窗口
func (s *Service) HandleBrowserWindow(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "只支持 POST"})
		return
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, maxApprovalBody))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "读取请求体失败: " + err.Error()})
		return
	}
	var input struct {
		Headless *bool `json:"headless"`
	}
	if err := json.Unmarshal(body, &input); err != nil || input.Headless == nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": "需要 headless=true/false"})
		return
	}

	lastURL, err := s.tools.SetBrowserHeadless(r.Context(), *input.Headless)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":       true,
		"headless": *input.Headless,
		"url":      lastURL,
	})
}
