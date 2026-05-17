/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 00:00:00
 * @FilePath: \go-stress\chat\fake.go
 * @Description: 进程内的假模型：无需 API Key 即可演示/自测整套终端体验
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package chat

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"sync"
	"time"
)

// FakeModel 进程内的 OpenAI 兼容假模型
//
// 为什么要有它：终端体验（思考动效、工具调用、流式正文、代码块边框）不好用
// 真实模型去验证 —— 文案不可控、要花钱、离线跑不了这里起一个本机 SSE 服务，
// 按固定剧本吐出推理片段、一次真实工具调用和一段带 YAML 代码块的结论，
// 于是 `go-stress chat -fake` 就能在任何机器上把这套观感完整走一遍
type FakeModel struct {
	listener net.Listener
	server   *http.Server
	baseURL  string

	mu sync.Mutex
	// turns 已处理的请求数，用于让剧本在多轮之间略有变化
	turns int
}

// StartFakeModel 启动假模型，返回可用的 base URL（形如 http://127.0.0.1:port/v1）
func StartFakeModel() (*FakeModel, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("启动假模型失败: %w", err)
	}

	model := &FakeModel{
		listener: listener,
		baseURL:  "http://" + listener.Addr().String() + "/v1",
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/v1/chat/completions", model.handle)
	mux.HandleFunc("/chat/completions", model.handle)
	model.server = &http.Server{Handler: mux}

	go func() {
		_ = model.server.Serve(listener)
	}()

	return model, nil
}

// BaseURL 假模型的 OpenAI base URL
func (m *FakeModel) BaseURL() string { return m.baseURL }

// Close 关闭假模型
func (m *FakeModel) Close() error {
	if m == nil || m.server == nil {
		return nil
	}
	return m.server.Close()
}

// handle 按剧本推流
//
// 两段式：第一次请求先“想”一下再调 stress_capabilities；带着工具结果回来的
// 第二次请求才输出正文这样终端里能看到完整的「思考 → 调工具 → 结论」节奏
func (m *FakeModel) handle(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(io.LimitReader(r.Body, 8<<20))
	_ = r.Body.Close()

	flusher, ok := w.(http.Flusher)
	if !ok {
		http.Error(w, "streaming unsupported", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	w.WriteHeader(http.StatusOK)

	m.mu.Lock()
	m.turns++
	turn := m.turns
	m.mu.Unlock()

	// 不带工具定义 = 直出后的「补一段结论」调用：给一段收尾文字即可，
	// 不能按首轮剧本回 tool_calls，否则直出路径拿不到任何正文
	if !bytes.Contains(body, []byte(`"tools"`)) {
		m.emitText(w, flusher, "结论：以上是当前可用的工具清单，按「写用例 → 校验 → 试跑 → 归因」的顺序使用即可")
		m.emitUsage(w, flusher, 96)
		return
	}

	// 带了工具结果 = 第二轮：输出结论
	if bytes.Contains(body, []byte(`"role":"tool"`)) {
		m.emitReasoning(w, flusher, "能力清单已拿到，整理成一条最小可跑用例")
		m.emitText(w, flusher, "## 登录压测用例\n\n")
		m.emitText(w, flusher, "先给你一条可以直接跑的最小用例，改动量只有三处：\n\n")
		m.emitText(w, flusher, "```yaml\nurl: https://example.com/api/login\nmethod: POST\nconcurrency: 10\nrequests: 100\nbody: '{\"username\":\"demo\",\"password\":\"demo\"}'\nverify:\n  - type: status_code\n    expect: 200\n```\n\n")
		m.emitText(w, flusher, "- **并发**：先 10 并发压 30 秒，确认没有 5xx 再放大\n- **校验**：状态码 200，失败率超过 1% 就停下看日志\n\n")
		m.emitText(w, flusher, "| 指标 | 期望 |\n| --- | --- |\n| 成功率 | ≥ 99% |\n| P95 延迟 | < 300ms |\n\n")
		m.emitText(w, flusher, fmt.Sprintf("保存成 login.yaml 后执行 `go-stress -config login.yaml` 即可（第 %d 轮演示）", turn))
		m.emitUsage(w, flusher, 1280)
		return
	}

	// 第一轮：先「想」一会儿（真实模型也有首 token 延迟，留出观察动效的窗口），
	// 再调一个无参工具，验证 ⏺/⎿ 两行渲染
	time.Sleep(700 * time.Millisecond)
	m.emitReasoning(w, flusher, "先确认这个工具支持哪些断言类型与阈值指标，再给一条能直接跑的用例")

	m.emit(w, flusher, map[string]any{
		"choices": []any{map[string]any{
			"delta": map[string]any{
				"tool_calls": []any{map[string]any{
					"index": 0,
					"id":    fmt.Sprintf("call_fake_%d", turn),
					"type":  "function",
					"function": map[string]any{
						"name":      "stress_capabilities",
						"arguments": "{}",
					},
				}},
			},
			"finish_reason": "tool_calls",
		}},
	})
	fmt.Fprint(w, "data: [DONE]\n\n")
	flusher.Flush()
}

// emitReasoning 推一段推理片段（终端里以灰色斜体显示）
func (m *FakeModel) emitReasoning(w io.Writer, f http.Flusher, text string) {
	m.emit(w, f, map[string]any{
		"choices": []any{map[string]any{
			"delta": map[string]any{"reasoning_content": text},
		}},
	})
}

// emitText 推一段正文
func (m *FakeModel) emitText(w io.Writer, f http.Flusher, text string) {
	// 按小块推送，模拟真实流式输出（终端逐字出现）
	const chunk = 12
	runes := []rune(text)
	for start := 0; start < len(runes); start += chunk {
		end := start + chunk
		if end > len(runes) {
			end = len(runes)
		}
		m.emit(w, f, map[string]any{
			"choices": []any{map[string]any{
				"delta": map[string]any{"content": string(runes[start:end])},
			}},
		})
		time.Sleep(8 * time.Millisecond)
	}
}

// emitUsage 结束流：带 finish_reason 与 token 用量，终端才能显示 footer
func (m *FakeModel) emitUsage(w io.Writer, f http.Flusher, tokens int) {
	m.emit(w, f, map[string]any{
		"choices": []any{map[string]any{
			"delta":         map[string]any{},
			"finish_reason": "stop",
		}},
		"usage": map[string]any{
			"prompt_tokens":     tokens / 4,
			"completion_tokens": tokens - tokens/4,
			"total_tokens":      tokens,
		},
	})
	fmt.Fprint(w, "data: [DONE]\n\n")
	f.Flush()
}

// emit 写一条 SSE 事件
func (m *FakeModel) emit(w io.Writer, f http.Flusher, payload any) {
	encoded, err := json.Marshal(payload)
	if err != nil {
		return
	}
	fmt.Fprintf(w, "data: %s\n\n", encoded)
	f.Flush()
}
