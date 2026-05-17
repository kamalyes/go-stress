/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 00:00:00
 * @FilePath: \go-stress\mcp\stdio.go
 * @Description: MCP stdio 传输：Claude Code / Cursor / Claude Desktop 的默认接入方式
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
)

// ServeStdio 以 stdio 传输提供 MCP 服务
//
// 协议是一行一条 JSON-RPC 消息stdout 只能出现协议数据：
// 日志、banner、进度条都必须写到 stderr，否则客户端会解析失败
func (s *Server) ServeStdio(ctx context.Context, in io.Reader, out io.Writer) error {
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 64*1024), maxRequestBody)
	encoder := json.NewEncoder(out)

	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}

		// 批量请求
		if line[0] == '[' {
			var batch []json.RawMessage
			if err := json.Unmarshal(line, &batch); err != nil {
				_ = encoder.Encode(errorResponse(nil, codeParseError, "JSON-RPC 批量请求解析失败: "+err.Error()))
				continue
			}
			responses := make([]*rpcResponse, 0, len(batch))
			for _, raw := range batch {
				if resp := s.process(ctx, raw); resp != nil {
					responses = append(responses, resp)
				}
			}
			if len(responses) > 0 {
				_ = encoder.Encode(responses)
			}
			continue
		}

		if resp := s.process(ctx, line); resp != nil {
			_ = encoder.Encode(resp)
		}
	}
	if err := scanner.Err(); err != nil {
		return fmt.Errorf("读取 stdin 失败: %w", err)
	}
	return nil
}
