/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 21:20:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 21:20:00
 * @FilePath: \go-stress\mcp\helpers.go
 * @Description: MCP 工具的 schema 构造与结果格式化小工具
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package stress

import (
	"math"
	"sort"
	"time"

	"github.com/kamalyes/go-stress/internal/config"
	"gopkg.in/yaml.v3"
)

// derefUint64 取指针值，nil 返回 0（0 表示不覆盖）
func derefUint64(value *uint64) uint64 {
	if value == nil {
		return 0
	}
	return *value
}

// millis 时长转毫秒，保留两位小数
func millis(value time.Duration) float64 {
	return math.Round(float64(value)/float64(time.Millisecond)*100) / 100
}

// topErrors 按次数倒序取前 N 条错误，输出稳定
func topErrors(errors map[string]uint64, limit int) []map[string]any {
	if len(errors) == 0 {
		return nil
	}

	type entry struct {
		message string
		count   uint64
	}
	list := make([]entry, 0, len(errors))
	for message, count := range errors {
		list = append(list, entry{message: message, count: count})
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].count != list[j].count {
			return list[i].count > list[j].count
		}
		return list[i].message < list[j].message
	})
	if limit > 0 && len(list) > limit {
		list = list[:limit]
	}

	out := make([]map[string]any, 0, len(list))
	for _, item := range list {
		out = append(out, map[string]any{"error": item.message, "count": item.count})
	}
	return out
}

// marshalYAML 把配置导出成 YAML
func marshalYAML(cfg *config.Config) (string, error) {
	data, err := yaml.Marshal(cfg)
	if err != nil {
		return "", err
	}
	return string(data), nil
}
