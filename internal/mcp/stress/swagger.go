/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 11:20:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 11:20:00
 * @FilePath: \go-stress\mcp\stress\swagger.go
 * @Description: Swagger / OpenAPI 导入工具
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package stress

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/internal/mcp/core"
)

func registerSwaggerTools(s *core.Registry) {
	s.Add(&core.Tool{
		Name: "stress_import_swagger",
		Description: "从 Swagger 2.0 / OpenAPI 3 文档生成压测配置：source 支持文档 URL、文档原文或本地文件路径" +
			"每个 path+method 生成一个 API，path 与 query 参数写成 {{.参数名}} 并生成 variables 默认值" +
			"（查询参数值为空时不会拼进 URL）；OpenAPI 3 的 requestBody 按 schema 生成示例请求体；" +
			"返回可直接创建的 YAML 与接口摘要",
		InputSchema: core.Object(map[string]any{
			"source":   core.Prop("string", "文档 URL 或文档原文（JSON/YAML）"),
			"path":     core.Prop("string", "本地文档路径；与 source 二选一"),
			"base_url": core.Prop("string", "覆盖文档里的 host/basePath/servers，如 https://api.example.com"),
			"filter":   core.Prop("string", "只导入路径包含该关键字的接口（可选）"),
		}),
		Call: core.Bind(s, swaggerImportTool),
	})
}

func swaggerImportTool(s *core.Registry, ctx context.Context, args json.RawMessage) (any, error) {
	var in struct {
		Source  string `json:"source"`
		Path    string `json:"path"`
		BaseURL string `json:"base_url"`
		Filter  string `json:"filter"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, fmt.Errorf("参数解析失败: %w", err)
	}

	text, err := s.ReadText(in.Source, in.Path, "source")
	if err != nil {
		return nil, err
	}

	data, err := config.LoadSwaggerSource(text, 10*time.Second)
	if err != nil {
		return nil, err
	}

	result, err := config.ImportSwagger(data, config.SwaggerImportOptions{
		BaseURL: in.BaseURL,
		Filter:  in.Filter,
		// 文档地址用于在文档缺少 host/servers 时兜底推导目标域名
		SourceURL: swaggerSourceURL(text),
	})
	if err != nil {
		return nil, err
	}

	text, err = marshalYAML(result.Config)
	if err != nil {
		return nil, fmt.Errorf("生成 YAML 失败: %w", err)
	}

	apis := make([]map[string]any, 0, len(result.Config.APIs))
	for _, api := range result.Config.APIs {
		item := map[string]any{"name": api.Name, "method": api.Method, "path": api.Path}
		if api.Body != "" {
			item["body"] = api.Body
		}
		apis = append(apis, item)
	}

	return map[string]any{
		"ok":        true,
		"title":     result.Title,
		"version":   result.Version,
		"base_url":  result.BaseURL,
		"api_count": result.APICount,
		"apis":      apis,
		"skipped":   result.Skipped,
		"yaml":      text,
		"next":      "把 yaml 交给 stress_validate_config 校验，再用 stress_run 以小并发试跑",
	}, nil
}

// swaggerSourceURL 只把真正的 URL 当作文档地址，本地路径或文档原文返回空
func swaggerSourceURL(source string) string {
	source = strings.TrimSpace(source)
	if strings.HasPrefix(source, "http://") || strings.HasPrefix(source, "https://") {
		return source
	}
	return ""
}
