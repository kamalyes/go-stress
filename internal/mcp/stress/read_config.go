/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 10:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 10:00:00
 * @FilePath: \go-stress\mcp\stress\read_config.go
 * @Description: stress_read_config：按压测配置语义读取脚本，返回原文与结构化摘要
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package stress

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/kamalyes/go-stress/internal/mcp/core"
)

// maxReadBytes 单次读取上限
const maxReadBytes = 1 << 20

func registerReadConfigTool(s *core.Registry) {
	s.Add(&core.Tool{
		Name: "stress_read_config",
		Description: "读取并解析工作目录内的压测脚本（YAML/JSON），返回原文、结构化摘要（接口、并发、断言、达标线）" +
			"与文件信息改脚本前先读它确认现状，不要凭记忆猜",
		InputSchema: core.Object(map[string]any{
			"path": core.Prop("string", "压测脚本路径，如 cases/login.yaml"),
		}, "path"),
		Call: core.Bind(s, readConfigFileTool),
	})
}

// readConfigFileTool 读取压测脚本并解析成结构化摘要
//
// 与 workspace_read 的区别：这是「按 go-stress 配置语义读」，
// 模型能直接拿到接口、并发、断言与达标线，不用自己解析 YAML
func readConfigFileTool(s *core.Registry, _ context.Context, args json.RawMessage) (any, error) {
	var in struct {
		Path string `json:"path"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, fmt.Errorf("参数解析失败: %w", err)
	}
	if strings.TrimSpace(in.Path) == "" {
		return nil, fmt.Errorf("path 不能为空")
	}
	absPath, err := s.ResolvePath(in.Path)
	if err != nil {
		return nil, err
	}

	info, err := os.Stat(absPath)
	if err != nil {
		return map[string]any{"ok": false, "error": "脚本不存在: " + in.Path}, nil
	}
	if info.IsDir() {
		return map[string]any{"ok": false, "error": "这是目录，不是压测脚本: " + in.Path}, nil
	}
	if info.Size() > maxReadBytes {
		return map[string]any{"ok": false, "error": fmt.Sprintf("脚本超过 %d KB", maxReadBytes>>10)}, nil
	}

	data, err := os.ReadFile(absPath)
	if err != nil {
		return nil, fmt.Errorf("读取脚本失败: %w", err)
	}

	text := string(data)
	content, truncated := truncateText(text, 12000)
	result := map[string]any{
		"ok":        true,
		"path":      in.Path,
		"bytes":     len(data),
		"lines":     countLines(text),
		"modified":  info.ModTime().Format(time.RFC3339),
		"content":   content,
		"truncated": truncated,
	}

	cfg, parseErr := loadConfigText(text, "")
	if parseErr != nil {
		// 解析失败也把原文给出去：模型可以自己读字段，而不是只拿到一句报错
		result["valid"] = false
		result["error"] = parseErr.Error()
		return result, nil
	}
	result["valid"] = true
	result["summary"] = summarizeConfig(cfg)
	return result, nil
}

// truncateText 按字符截断
func truncateText(text string, max int) (string, bool) {
	runes := []rune(text)
	if len(runes) <= max {
		return text, false
	}
	return string(runes[:max]) + "\n…", true
}

// countLines 按行计数，末尾换行不额外算一行
func countLines(text string) int {
	if text == "" {
		return 0
	}
	return strings.Count(strings.TrimRight(text, "\n"), "\n") + 1
}
