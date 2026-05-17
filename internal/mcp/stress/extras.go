/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 22:10:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 22:10:00
 * @FilePath: \go-stress\mcp\extras.go
 * @Description: 模板渲染、CSV 检查、JMeter 互转与文件读取
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package stress

import (
	"encoding/csv"
	"fmt"
	"strings"

	"github.com/kamalyes/go-stress/internal/config"
)

// renderTemplate 模拟运行时渲染：先替换 {{.变量}}，再交给函数解析器
func renderTemplate(text string, variables map[string]any, repeat int) (map[string]any, error) {
	if strings.TrimSpace(text) == "" {
		return nil, fmt.Errorf("template 不能为空")
	}
	if repeat <= 0 {
		repeat = 1
	}
	if repeat > 20 {
		repeat = 20
	}
	if variables == nil {
		variables = map[string]any{}
	}

	resolver := config.NewVariableResolver()
	resolver.SetVariables(variables)

	// 与 Worker 的 replaceVars 一致：{{.name}} 按字面量替换，
	// 这样步骤名.变量名这种带点的 key 也能命中
	prepared := text
	for key, value := range variables {
		prepared = strings.ReplaceAll(prepared, "{{."+key+"}}", fmt.Sprint(value))
	}

	rendered := make([]string, 0, repeat)
	for i := 0; i < repeat; i++ {
		out, err := resolver.Resolve(prepared)
		if err != nil {
			return nil, fmt.Errorf("第 %d 次渲染失败: %w", i+1, err)
		}
		rendered = append(rendered, out)
	}

	return map[string]any{"rendered": rendered, "repeat": repeat}, nil
}

// inspectCSV 解析 CSV 并返回列名、行数与预览
func inspectCSV(text, delimiter string, previewRows int) (map[string]any, error) {
	comma := ','
	if delimiter != "" {
		comma = rune(delimiter[0])
	}
	previewRows = clampInt(previewRows, 1, 50, 5)

	reader := csv.NewReader(strings.NewReader(text))
	reader.Comma = comma
	reader.FieldsPerRecord = -1

	records, err := reader.ReadAll()
	if err != nil {
		return nil, fmt.Errorf("解析 CSV 失败: %w", err)
	}
	if len(records) == 0 {
		return map[string]any{"columns": []string{}, "total_rows": 0, "preview": [][]string{}, "delimiter": string(comma)}, nil
	}

	columns := records[0]
	rows := records[1:]
	preview := rows
	if len(preview) > previewRows {
		preview = preview[:previewRows]
	}

	return map[string]any{
		"columns":      columns,
		"total_rows":   len(rows),
		"preview":      preview,
		"delimiter":    string(comma),
		"preview_rows": len(preview),
	}, nil
}

// importJMeter 导入 .jmx 内容
func importJMeter(text string, allowLossy bool) (map[string]any, error) {
	if strings.TrimSpace(text) == "" {
		return nil, fmt.Errorf("jmx 内容不能为空")
	}

	cfg, report, err := config.LoadJMeterPlanBytes([]byte(text), "inline", allowLossy)
	if err != nil {
		return nil, err
	}
	yamlText, err := marshalYAML(cfg)
	if err != nil {
		return nil, err
	}

	reportText := ""
	if report != nil {
		reportText = report.String()
	}
	return map[string]any{
		"yaml":    yamlText,
		"report":  reportText,
		"summary": summarizeConfig(cfg),
	}, nil
}

// exportJMeter 导出 .jmx
func exportJMeter(cfg *config.Config) (map[string]any, error) {
	data, report, err := config.ExportJMeterPlan(cfg)
	if err != nil {
		return nil, err
	}

	reportText := ""
	if report != nil {
		reportText = report.String()
	}
	return map[string]any{
		"jmx":    string(data),
		"report": reportText,
	}, nil
}

// clampInt 把值夹到 [min,max]，value 为 0 时取 fallback
func clampInt(value, min, max, fallback int) int {
	if value == 0 {
		value = fallback
	}
	if value < min {
		return min
	}
	if value > max {
		return max
	}
	return value
}
