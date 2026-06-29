/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-15 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-15 00:00:00
 * @FilePath: \go-stress\internal\core\testcase\cases_util.go
 * @Description: 用例命名、目录、标签等通用小工具
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package testcase

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// newCaseID 生成用例 / 工作区 ID
func newCaseID(prefix string) string {
	buf := make([]byte, 8)
	if _, err := rand.Read(buf); err != nil {
		// 随机源不可用时退化到纳秒时间戳：ID 只需唯一，不需要可预测性
		return fmt.Sprintf("%s%d", prefix, time.Now().UnixNano())
	}
	return prefix + "_" + hex.EncodeToString(buf)
}

// caseFormat 判断内容格式：优先看扩展名，其次看首字符
func caseFormat(filename, content string) string {
	switch strings.ToLower(filepath.Ext(filename)) {
	case ".json":
		return "json"
	case ".yaml", ".yml":
		return "yaml"
	}
	trimmed := strings.TrimSpace(content)
	if strings.HasPrefix(trimmed, "{") {
		return "json"
	}
	return "yaml"
}

// defaultEntryName 入口文件名，加载器按扩展名选择解析器
func defaultEntryName(format string) string {
	if format == "json" {
		return "config.json"
	}
	return caseDefaultEntry
}

// nameFromFilename 从文件名生成默认用例名
func nameFromFilename(filename string) string {
	base := path.Base(strings.TrimSpace(filename))
	if base == "" || base == "." || base == "/" {
		return "未命名用例"
	}
	name := strings.TrimSuffix(base, path.Ext(base))
	if strings.TrimSpace(name) == "" {
		return "未命名用例"
	}
	return name
}

// normalizeCaseFolder 统一目录写法：去掉首尾斜杠，空串表示根目录
func normalizeCaseFolder(folder string) string {
	folder = strings.TrimSpace(strings.ReplaceAll(folder, "\\", "/"))
	return strings.Trim(folder, "/")
}

// joinCaseFolder 拼接父目录与子目录
func joinCaseFolder(parent, child string) string {
	parts := make([]string, 0, 2)
	for _, part := range []string{parent, child} {
		if normalized := normalizeCaseFolder(part); normalized != "" {
			parts = append(parts, normalized)
		}
	}
	return strings.Join(parts, "/")
}

// 用例属性的默认值与取值，对齐 MeterSphere 功能用例的固定选项
const (
	caseReviewNone = "未评审"   // 新建用例的初始评审状态
	caseExecNone   = "未执行"   // 从未运行过的用例
	caseEditSteps  = "steps" // 步骤模式：按步骤描述用例
	caseEditText   = "text"  // 文本模式：一段自由文本描述
)

// normalizeCaseLevel 用例等级只接受 P0~P3，其余视为未设置
func normalizeCaseLevel(raw string) string {
	level := strings.ToUpper(strings.TrimSpace(raw))
	switch level {
	case "P0", "P1", "P2", "P3":
		return level
	}
	return ""
}

// firstNonEmptyText 取第一个非空值，用于补齐默认属性
func firstNonEmptyText(values ...string) string {
	for _, value := range values {
		if trimmed := strings.TrimSpace(value); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

// normalizeCaseTags 去重并去掉首尾空白
func normalizeCaseTags(tags []string) []string {
	if len(tags) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(tags))
	out := make([]string, 0, len(tags))
	for _, tag := range tags {
		tag = strings.TrimSpace(tag)
		if tag == "" {
			continue
		}
		if _, ok := seen[tag]; ok {
			continue
		}
		seen[tag] = struct{}{}
		out = append(out, tag)
	}
	return out
}

// missingEnvRefs 配置里引用但当前进程没有的环境变量
func missingEnvRefs(content string) []string {
	matches := envRefPattern.FindAllStringSubmatch(content, -1)
	if len(matches) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(matches))
	var missing []string
	for _, m := range matches {
		name := m[1]
		if _, ok := seen[name]; ok {
			continue
		}
		seen[name] = struct{}{}
		if _, ok := os.LookupEnv(name); !ok {
			missing = append(missing, name)
		}
	}
	sort.Strings(missing)
	return missing
}

// shortTaskID 任务 ID 的短展示形式
func shortTaskID(id string) string {
	if len(id) <= 8 {
		return id
	}
	return id[:8]
}

// sortedKeys 返回有序的 map 键
func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for key := range m {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// truncateText 截断过长的错误输出：按字符保留前 limit 个，超出加省略号
func truncateText(text string, limit int) string {
	text = strings.TrimSpace(text)
	runes := []rune(text)
	if len(runes) <= limit {
		return text
	}
	return string(runes[:limit]) + "…"
}
