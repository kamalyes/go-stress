/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 10:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 10:00:00
 * @FilePath: \go-stress\internal\mcp\stress\report_values.go
 * @Description: 报告 JSON 取值与通用小工具
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package stress

import (
	"bytes"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// goalFromThresholds 由达标线结果推导目标闸门视图
//
// 无达标线时 skipped；全部通过 met；否则 unmet
//
// [EN] Derives the goal gate view from threshold results: skipped / met / unmet.
func goalFromThresholds(thresholds []map[string]any, passed bool) map[string]any {
	if len(thresholds) == 0 {
		return map[string]any{
			"status":  "skipped",
			"summary": "未配置目标标准",
			"met":     true,
		}
	}
	if passed {
		return map[string]any{
			"status":   "met",
			"summary":  fmt.Sprintf("全部 %d 项目标达成", len(thresholds)),
			"met":      true,
			"criteria": thresholds,
		}
	}
	failed := 0
	for _, item := range thresholds {
		if !asBool(item, "passed") {
			failed++
		}
	}
	return map[string]any{
		"status":   "unmet",
		"summary":  fmt.Sprintf("%d/%d 项目标未达成", failed, len(thresholds)),
		"met":      false,
		"criteria": thresholds,
	}
}

// shrink 控制返回体积：请求级明细与时序曲线对归因没有帮助，直接不返回
func shrink(detail map[string]any) map[string]any {
	delete(detail, "request_details")
	delete(detail, "timeseries")
	return detail
}

// decodeObject 用 json.Number 解析，避免大整数/小数精度差异
func decodeObject(data []byte) (map[string]any, error) {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	var out map[string]any
	if err := decoder.Decode(&out); err != nil {
		return nil, err
	}
	return out, nil
}

func asFloat(source map[string]any, key string) float64 {
	return toFloat(source[key])
}

func toFloat(value any) float64 {
	switch v := value.(type) {
	case float64:
		return v
	case float32:
		return float64(v)
	case int:
		return float64(v)
	case int64:
		return float64(v)
	case json.Number:
		f, _ := v.Float64()
		return f
	case string:
		f, _ := strconv.ParseFloat(v, 64)
		return f
	default:
		return 0
	}
}

func asUint(source map[string]any, key string) uint64 {
	return toUint(source[key])
}

func toUint(value any) uint64 {
	switch v := value.(type) {
	case float64:
		return uint64(v)
	case int:
		return uint64(v)
	case uint64:
		return v
	case int64:
		return uint64(v)
	case json.Number:
		n, _ := v.Int64()
		return uint64(n)
	case string:
		n, _ := strconv.ParseUint(v, 10, 64)
		return n
	default:
		return 0
	}
}

func asInt(source map[string]any, key string) int {
	return int(toUint(source[key]))
}

func asString(source map[string]any, key string) string {
	if value, ok := source[key].(string); ok {
		return value
	}
	return ""
}

func asBool(source map[string]any, key string) bool {
	if value, ok := source[key].(bool); ok {
		return value
	}
	return false
}

func asStringSlice(value any) []string {
	raw, ok := value.([]any)
	if !ok {
		return nil
	}
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		if text, ok := item.(string); ok {
			out = append(out, text)
		}
	}
	return out
}

func detailTime(detail map[string]any) time.Time {
	for _, key := range []string{"started_at", "completed_at"} {
		if text := asString(detail, key); text != "" {
			if parsed, err := time.Parse(time.RFC3339Nano, text); err == nil {
				return parsed
			}
		}
	}
	return time.Time{}
}

func fileTime(dir string) string {
	info, err := os.Stat(filepath.Join(dir, reportFileName))
	if err != nil {
		return ""
	}
	return info.ModTime().Format(time.RFC3339)
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// round2 保留两位小数，四舍五入（负数远离零）
func round2(value float64) float64 {
	return math.Round(value*100) / 100
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}

func firstNonZeroInt(values ...int) int {
	for _, value := range values {
		if value != 0 {
			return value
		}
	}
	return 0
}
