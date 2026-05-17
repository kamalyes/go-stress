/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 10:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 10:00:00
 * @FilePath: \go-stress\assistant\openai.go
 * @Description: OpenAI 兼容 Chat Completions 模型：一次实现，DeepSeek/OpenAI/vLLM/Ollama 都能接
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package llm

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	llmx "github.com/kamalyes/go-llmx"
)

// ChatModel OpenAI 兼容的对话模型（实现 llmx.Model）
//
// go-llmx 的厂商适配器是独立子模块，这里只需要 Chat Completions 一个协议，
// 直接在仓库内实现，避免给主模块引入额外依赖
type Client struct {
	// BaseURL 以 /v1 结尾的端点，如 https://api.deepseek.com/v1
	BaseURL string
	// APIKey 认证密钥（本地 Ollama 之类可随便填）
	APIKey string
	// Model 默认模型名
	Model string
	// Client HTTP 客户端
	Client *http.Client
}

// New 创建模型客户端
func New(baseURL, apiKey, model string) *Client {
	return &Client{
		BaseURL: strings.TrimRight(strings.TrimSpace(baseURL), "/"),
		APIKey:  strings.TrimSpace(apiKey),
		Model:   strings.TrimSpace(model),
		Client:  &http.Client{Timeout: 5 * time.Minute},
	}
}

// GenerateContent 非流式生成（内部仍走流式，便于统一用量统计）
func (m *Client) GenerateContent(ctx context.Context, messages []llmx.Message, opts ...llmx.Option) (*llmx.Response, error) {
	return m.stream(ctx, messages, nil, opts...)
}

// StreamGenerateContent 流式生成，逐增量回调
func (m *Client) StreamGenerateContent(ctx context.Context, messages []llmx.Message, stream llmx.StreamHandler, opts ...llmx.Option) (*llmx.Response, error) {
	return m.stream(ctx, messages, stream, opts...)
}

func (m *Client) stream(ctx context.Context, messages []llmx.Message, handler llmx.StreamHandler, opts ...llmx.Option) (*llmx.Response, error) {
	options := llmx.Apply(opts...)
	model := m.Model
	if options.Model != "" {
		model = options.Model
	}
	if model == "" {
		return nil, fmt.Errorf("未指定模型名")
	}
	if m.BaseURL == "" {
		return nil, fmt.Errorf("未配置 LLM 端点")
	}

	payload := wireChatRequest{
		Model:    model,
		Messages: toWireMessages(messages),
		Stream:   true,
		// 大多数 OpenAI 兼容服务支持 include_usage；不支持的会忽略该字段
		StreamOptions: &streamOptions{IncludeUsage: true},
	}
	if options.Temperature > 0 {
		temperature := options.Temperature
		payload.Temperature = &temperature
	}
	if options.TopP > 0 {
		topP := options.TopP
		payload.TopP = &topP
	}
	if options.MaxTokens > 0 {
		payload.MaxTokens = options.MaxTokens
	}
	for _, def := range options.Tools {
		payload.Tools = append(payload.Tools, wireTool{
			Type: "function",
			Function: wireToolDef{
				Name:        def.Name,
				Description: def.Description,
				Parameters:  def.Parameters,
			},
		})
	}

	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("序列化 LLM 请求失败: %w", err)
	}

	if options.Timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, options.Timeout)
		defer cancel()
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, m.BaseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("构造 LLM 请求失败: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "text/event-stream")
	if m.APIKey != "" {
		req.Header.Set("Authorization", "Bearer "+m.APIKey)
	}

	resp, err := m.Client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("请求 LLM 失败: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode != http.StatusOK {
		limited, _ := io.ReadAll(io.LimitReader(resp.Body, 2048))
		return nil, fmt.Errorf("LLM 返回 %d: %s", resp.StatusCode, strings.TrimSpace(string(limited)))
	}

	return consumeStream(resp.Body, handler)
}

// consumeStream 解析 SSE 流并聚合出完整回答
func consumeStream(body io.Reader, handler llmx.StreamHandler) (*llmx.Response, error) {
	var (
		text      strings.Builder
		reasoning strings.Builder
		usage     llmx.Usage
		finish    string
		calls     = make(map[int]*llmx.ToolCallPart)
		order     []int
	)

	scanner := bufio.NewScanner(body)
	// 单帧可能包含较长的参数增量，默认 64KB 不够
	scanner.Buffer(make([]byte, 64*1024), 4*1024*1024)

	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, ":") || !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "" {
			continue
		}
		if data == "[DONE]" {
			break
		}

		var frame streamFrame
		if err := json.Unmarshal([]byte(data), &frame); err != nil {
			// 单帧解析失败不终止整条流：有的网关会插入心跳/日志帧
			continue
		}
		if frame.Usage != nil {
			usage = llmx.Usage{
				PromptTokens:     frame.Usage.PromptTokens,
				CompletionTokens: frame.Usage.CompletionTokens,
				TotalTokens:      frame.Usage.TotalTokens,
			}
		}
		if len(frame.Choices) == 0 {
			continue
		}

		choice := frame.Choices[0]
		if choice.FinishReason != "" {
			finish = choice.FinishReason
		}
		if choice.Delta.Content != "" {
			text.WriteString(choice.Delta.Content)
			if err := emitChunk(handler, &llmx.Chunk{Content: choice.Delta.Content}); err != nil {
				return buildResponse(text.String(), reasoning.String(), calls, order, finish, usage), err
			}
		}
		if choice.Delta.ReasoningContent != "" {
			reasoning.WriteString(choice.Delta.ReasoningContent)
			if err := emitChunk(handler, &llmx.Chunk{Reasoning: choice.Delta.ReasoningContent}); err != nil {
				return buildResponse(text.String(), reasoning.String(), calls, order, finish, usage), err
			}
		}

		for _, delta := range choice.Delta.ToolCalls {
			call, ok := calls[delta.Index]
			if !ok {
				call = &llmx.ToolCallPart{}
				calls[delta.Index] = call
				order = append(order, delta.Index)
			}
			if delta.ID != "" {
				call.ID = delta.ID
			}
			if delta.Function.Name != "" {
				call.Name = delta.Function.Name
			}
			call.Arguments += delta.Function.Arguments

			if err := emitChunk(handler, &llmx.Chunk{ToolCallDelta: &llmx.ToolCallDelta{
				Index:     delta.Index,
				ID:        delta.ID,
				Name:      delta.Function.Name,
				Arguments: delta.Function.Arguments,
			}}); err != nil {
				return buildResponse(text.String(), reasoning.String(), calls, order, finish, usage), err
			}
		}
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("读取 LLM 流失败: %w", err)
	}

	return buildResponse(text.String(), reasoning.String(), calls, order, finish, usage), nil
}

func emitChunk(handler llmx.StreamHandler, chunk *llmx.Chunk) error {
	if handler == nil {
		return nil
	}
	return handler(chunk)
}

func buildResponse(text, reasoning string, calls map[int]*llmx.ToolCallPart, order []int, finish string, usage llmx.Usage) *llmx.Response {
	parts := make([]llmx.Part, 0, len(order)+1)
	if text != "" {
		parts = append(parts, llmx.TextPart{Text: text})
	}
	for _, index := range order {
		call := calls[index]
		if call == nil || call.Name == "" {
			continue
		}
		// 部分服务不下发调用 ID，补一个稳定的本地 ID 以便回传工具结果
		if call.ID == "" {
			call.ID = fmt.Sprintf("call_%d", index)
		}
		parts = append(parts, *call)
	}
	if finish == "" {
		if len(order) > 0 {
			finish = "tool_calls"
		} else {
			finish = "stop"
		}
	}

	return &llmx.Response{
		Choices: []llmx.Choice{{
			Content:      parts,
			Reasoning:    reasoning,
			FinishReason: finish,
		}},
		Usage: usage,
	}
}

// toWireMessages 把 llmx 消息转成 OpenAI 线上格式
//
// 纯文本消息仍发字符串，兼容所有 OpenAI 兼容实现；
// 带图片时改为 content parts（text + image_url），这是多模态接口的通用形态
func toWireMessages(messages []llmx.Message) []wireMessage {
	out := make([]wireMessage, 0, len(messages))
	for _, message := range messages {
		wire := wireMessage{Role: string(message.Role)}

		var text strings.Builder
		parts := make([]wireContentPart, 0, 2)
		for _, part := range message.Content {
			switch value := part.(type) {
			case llmx.TextPart:
				text.WriteString(value.Text)
			case llmx.ImagePart:
				if url := imageURL(value); url != "" {
					parts = append(parts, wireContentPart{
						Type:     "image_url",
						ImageURL: &wireImageURL{URL: url},
					})
				}
			case llmx.ToolResultPart:
				text.WriteString(value.Result)
				if value.Error != "" {
					if text.Len() > 0 {
						text.WriteString("\n")
					}
					text.WriteString(value.Error)
				}
			}
		}

		switch {
		case len(parts) > 0:
			content := make([]wireContentPart, 0, len(parts)+1)
			if text.Len() > 0 {
				content = append(content, wireContentPart{Type: "text", Text: text.String()})
			}
			wire.Content = append(content, parts...)
		case text.Len() > 0:
			wire.Content = text.String()
		}

		for _, call := range message.ToolCalls() {
			wire.ToolCalls = append(wire.ToolCalls, wireToolCall{
				ID:   call.ID,
				Type: "function",
				Function: wireFunction{
					Name:      call.Name,
					Arguments: call.Arguments,
				},
			})
		}
		if message.Role == llmx.RoleTool {
			wire.ToolCallID = message.ToolCallID
			wire.Name = message.Name
		}
		out = append(out, wire)
	}
	return out
}

// imageURL 把图片片段转成 image_url 可接受的形式：URL 原样，Data 转 data URL
func imageURL(part llmx.ImagePart) string {
	if url := strings.TrimSpace(part.URL); url != "" {
		return url
	}
	if len(part.Data) == 0 {
		return ""
	}
	mimeType := strings.TrimSpace(part.MIMEType)
	if mimeType == "" {
		mimeType = "image/png"
	}
	return "data:" + mimeType + ";base64," + base64.StdEncoding.EncodeToString(part.Data)
}

type wireChatRequest struct {
	Model         string         `json:"model"`
	Messages      []wireMessage  `json:"messages"`
	Stream        bool           `json:"stream"`
	StreamOptions *streamOptions `json:"stream_options,omitempty"`
	Temperature   *float64       `json:"temperature,omitempty"`
	TopP          *float64       `json:"top_p,omitempty"`
	MaxTokens     int            `json:"max_tokens,omitempty"`
	Tools         []wireTool     `json:"tools,omitempty"`
}

type streamOptions struct {
	IncludeUsage bool `json:"include_usage"`
}

type wireMessage struct {
	Role       string         `json:"role"`
	Content    any            `json:"content,omitempty"`
	ToolCalls  []wireToolCall `json:"tool_calls,omitempty"`
	ToolCallID string         `json:"tool_call_id,omitempty"`
	Name       string         `json:"name,omitempty"`
}

// wireContentPart 多模态 content part：文本或图片
type wireContentPart struct {
	Type     string        `json:"type"`
	Text     string        `json:"text,omitempty"`
	ImageURL *wireImageURL `json:"image_url,omitempty"`
}

type wireImageURL struct {
	URL string `json:"url"`
}

type wireTool struct {
	Type     string      `json:"type"`
	Function wireToolDef `json:"function"`
}

type wireToolDef struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Parameters  any    `json:"parameters,omitempty"`
}

type wireToolCall struct {
	ID       string       `json:"id"`
	Type     string       `json:"type"`
	Function wireFunction `json:"function"`
}

type wireFunction struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type streamFrame struct {
	Choices []struct {
		Delta struct {
			Content          string `json:"content"`
			ReasoningContent string `json:"reasoning_content"`
			ToolCalls        []struct {
				Index    int    `json:"index"`
				ID       string `json:"id"`
				Type     string `json:"type"`
				Function struct {
					Name      string `json:"name"`
					Arguments string `json:"arguments"`
				} `json:"function"`
			} `json:"tool_calls"`
		} `json:"delta"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage *struct {
		PromptTokens     int `json:"prompt_tokens"`
		CompletionTokens int `json:"completion_tokens"`
		TotalTokens      int `json:"total_tokens"`
	} `json:"usage"`
}
