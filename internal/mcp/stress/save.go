/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 17:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 17:00:00
 * @FilePath: \go-stress\mcp\save.go
 * @Description: stress_save_config：把校验通过的配置落盘到当前工作目录
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package stress

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/kamalyes/go-stress/internal/mcp/core"
)

func registerSaveTool(s *core.Registry) {
	s.Add(&core.Tool{
		Name: "stress_save_config",
		Description: "把配置校验后写入文件（相对路径按当前工作目录解析，只允许写在工作目录内），" +
			"返回最终路径、字节数与摘要文件已存在时需要 overwrite=true复杂任务可直接产出 cases/xxx.yaml",
		InputSchema: core.Object(map[string]any{
			"path":      core.Prop("string", "目标文件路径，如 cases/order.yaml"),
			"config":    core.Prop("string", "完整配置内容（YAML 或 JSON）"),
			"format":    core.Prop("string", "yaml 或 json；留空按扩展名判断"),
			"overwrite": core.Prop("boolean", "文件已存在时是否覆盖，默认 false"),
		}, "path", "config"),
		Call: core.Bind(s, saveConfigTool),
	})
}

func saveConfigTool(s *core.Registry, _ context.Context, args json.RawMessage) (any, error) {
	var in struct {
		Path      string `json:"path"`
		Config    string `json:"config"`
		Format    string `json:"format"`
		Overwrite bool   `json:"overwrite"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, fmt.Errorf("参数解析失败: %w", err)
	}

	absPath, err := s.ResolvePath(in.Path)
	if err != nil {
		return nil, err
	}

	format := strings.ToLower(strings.TrimSpace(in.Format))
	if format == "" {
		if strings.EqualFold(filepath.Ext(absPath), ".json") {
			format = "json"
		} else {
			format = "yaml"
		}
	}

	cfg, err := loadConfigText(in.Config, format)
	if err != nil {
		return map[string]any{"ok": false, "error": err.Error()}, nil
	}

	if _, statErr := os.Stat(absPath); statErr == nil && !in.Overwrite {
		return map[string]any{
			"ok":    false,
			"error": "文件已存在，确认覆盖请传 overwrite=true",
			"path":  absPath,
		}, nil
	}

	var text string
	if format == "json" {
		data, err := json.MarshalIndent(cfg, "", "  ")
		if err != nil {
			return nil, fmt.Errorf("序列化 JSON 失败: %w", err)
		}
		text = string(data) + "\n"
	} else {
		text, err = marshalYAML(cfg)
		if err != nil {
			return nil, err
		}
	}

	if err := os.MkdirAll(filepath.Dir(absPath), 0o755); err != nil {
		return nil, fmt.Errorf("创建目录失败: %w", err)
	}
	if err := os.WriteFile(absPath, []byte(text), 0o644); err != nil {
		return nil, fmt.Errorf("写入配置文件失败: %w", err)
	}

	return map[string]any{
		"ok":      true,
		"path":    absPath,
		"format":  format,
		"bytes":   len(text),
		"summary": summarizeConfig(cfg),
	}, nil
}
