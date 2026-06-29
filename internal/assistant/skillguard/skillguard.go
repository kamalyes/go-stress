/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\assistant\skillguard\skillguard.go
 * @Description: 技能包安全校验：来源白名单、路径越界与体积限制、确定性摘要
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package skillguard

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strings"
)

const (
	// MaxPackageFiles 单个技能包最多文件数
	// [EN] Maximum number of files in one skill package.
	MaxPackageFiles = 200
	// MaxPackageBytes 单个技能包最大总字节数（5MB）
	// [EN] Maximum total size of one skill package (5MB).
	MaxPackageBytes = 5 << 20
)

// windowsDrivePattern Windows 盘符路径：在非 Windows 环境 filepath.IsAbs 识别不出来
var windowsDrivePattern = regexp.MustCompile(`^[A-Za-z]:`)

// Manifest 技能包清单：导入响应里作为 provenance 使用
//
// [EN] Skill package manifest used as provenance in import responses.
type Manifest struct {
	Name       string   `json:"name"`
	Digest     string   `json:"digest"`
	FileCount  int      `json:"file_count"`
	TotalBytes int      `json:"total_bytes"`
	Warnings   []string `json:"warnings,omitempty"`
}

// ValidateSource 校验技能来源：只允许 https 地址与本地路径
//
// 拒绝 http、file:// 等协议、URL 内嵌凭据、路径穿越与空值；
// 本地路径不校验是否存在，由调用方按导入方式自行处理
//
// [EN] Validates a skill source: only https URLs and local paths are allowed.
// Rejects http/file:// and other schemes, embedded URL credentials, path traversal and empty input.
func ValidateSource(source string) error {
	raw := strings.TrimSpace(source)
	if raw == "" {
		return fmt.Errorf("技能来源不能为空")
	}
	if hasControlRunes(raw) {
		return fmt.Errorf("技能来源包含非法控制字符")
	}
	if strings.Contains(raw, "://") {
		parsed, err := url.Parse(raw)
		if err != nil {
			return fmt.Errorf("技能来源地址非法: %w", err)
		}
		scheme := strings.ToLower(parsed.Scheme)
		if scheme != "https" {
			return fmt.Errorf("技能来源只允许 https 地址或本地路径，拒绝 %q 协议", scheme)
		}
		if parsed.User != nil {
			return fmt.Errorf("技能来源地址不允许包含凭据")
		}
		if strings.TrimSpace(parsed.Hostname()) == "" {
			return fmt.Errorf("技能来源地址缺少主机名")
		}
		if hasPathTraversal(parsed.Path) {
			return fmt.Errorf("技能来源地址不允许包含路径穿越")
		}
		return nil
	}
	lower := strings.ToLower(raw)
	if strings.HasPrefix(lower, "file:") || strings.HasPrefix(lower, "http:") || strings.HasPrefix(lower, "https:") {
		return fmt.Errorf("技能来源只允许 https 地址或本地路径")
	}
	if hasPathTraversal(raw) {
		return fmt.Errorf("技能来源路径不允许包含穿越: %s", source)
	}
	return nil
}

// ValidatePackage 校验技能包文件集合并生成确定性清单
//
// 要求存在 SKILL.md（根目录或一级子目录，文件名大小写不敏感），拒绝绝对路径与路径穿越，
// 限制文件数与总大小；摘要按排序后的相对路径与内容计算，与 map 遍历顺序无关
//
// [EN] Validates a skill package file set and builds a deterministic manifest.
// Requires SKILL.md at the root or one top-level directory (case-insensitive), rejects absolute
// and traversal paths, caps file count and total size, and hashes sorted relative paths + contents.
func ValidatePackage(files map[string][]byte) (Manifest, error) {
	if len(files) == 0 {
		return Manifest{}, fmt.Errorf("技能包为空")
	}
	if len(files) > MaxPackageFiles {
		return Manifest{}, fmt.Errorf("技能包文件数超过上限 %d", MaxPackageFiles)
	}

	rawPaths := make([]string, 0, len(files))
	for raw := range files {
		rawPaths = append(rawPaths, raw)
	}
	sort.Strings(rawPaths)

	normalized := make(map[string][]byte, len(files))
	topDirs := make(map[string]struct{})
	warnings := make([]string, 0)
	totalBytes := 0
	skillPath, skillName := "", ""
	for _, raw := range rawPaths {
		clean, err := normalizePackagePath(raw)
		if err != nil {
			return Manifest{}, err
		}
		if _, exists := normalized[clean]; exists {
			return Manifest{}, fmt.Errorf("技能包包含重复路径: %s", clean)
		}
		data := files[raw]
		totalBytes += len(data)
		if totalBytes > MaxPackageBytes {
			return Manifest{}, fmt.Errorf("技能包总大小超过上限 %d 字节", MaxPackageBytes)
		}
		normalized[clean] = data
		if index := strings.Index(clean, "/"); index >= 0 {
			topDirs[clean[:index]] = struct{}{}
		}
		if !strings.EqualFold(path.Base(clean), "SKILL.md") {
			continue
		}
		depth := strings.Count(clean, "/")
		if depth > 1 {
			continue
		}
		// 根目录 SKILL.md 优先于一级子目录里的同名文件
		if skillPath == "" || depth < strings.Count(skillPath, "/") {
			skillPath = clean
			skillName = path.Base(clean)
		}
	}
	if skillPath == "" {
		return Manifest{}, fmt.Errorf("技能包缺少 SKILL.md（需位于根目录或一级子目录）")
	}
	if skillName != "SKILL.md" {
		warnings = append(warnings, "SKILL.md 文件名大小写不标准: "+skillName)
	}
	// 只有 SKILL.md 位于子目录时才把额外顶层目录视为异常：根目录技能包的子目录通常是资料
	if strings.Contains(skillPath, "/") && len(topDirs) > 1 {
		dirs := make([]string, 0, len(topDirs))
		for dir := range topDirs {
			dirs = append(dirs, dir)
		}
		sort.Strings(dirs)
		warnings = append(warnings, "技能包包含多个顶层目录: "+strings.Join(dirs, ", "))
	}

	return Manifest{
		Name:       manifestName(skillPath, normalized[skillPath]),
		Digest:     packageDigest(normalized),
		FileCount:  len(normalized),
		TotalBytes: totalBytes,
		Warnings:   warnings,
	}, nil
}

// normalizePackagePath 归一化并校验技能包内的相对路径
func normalizePackagePath(raw string) (string, error) {
	if strings.TrimSpace(raw) == "" {
		return "", fmt.Errorf("技能包包含空路径")
	}
	if hasControlRunes(raw) {
		return "", fmt.Errorf("技能包路径包含非法字符: %q", raw)
	}
	replaced := strings.ReplaceAll(raw, "\\", "/")
	if strings.HasPrefix(replaced, "/") || windowsDrivePattern.MatchString(replaced) {
		return "", fmt.Errorf("技能包不允许绝对路径: %s", raw)
	}
	for _, segment := range strings.Split(replaced, "/") {
		if segment == ".." {
			return "", fmt.Errorf("技能包路径不允许穿越: %s", raw)
		}
	}
	clean := path.Clean(replaced)
	if clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || strings.HasPrefix(clean, "/") {
		return "", fmt.Errorf("技能包路径非法: %s", raw)
	}
	return clean, nil
}

// manifestName 技能名：优先一级目录名，其次 SKILL.md frontmatter 的 name，最后回退 skill
func manifestName(skillPath string, content []byte) string {
	if index := strings.Index(skillPath, "/"); index > 0 {
		if name := strings.TrimSpace(skillPath[:index]); name != "" {
			return name
		}
	}
	if name := frontmatterName(content); name != "" {
		return name
	}
	return "skill"
}

// frontmatterName 从 SKILL.md 的 YAML frontmatter 里取 name 字段
func frontmatterName(content []byte) string {
	text := strings.ReplaceAll(string(content), "\r\n", "\n")
	lines := strings.Split(text, "\n")
	if len(lines) == 0 || strings.TrimSpace(lines[0]) != "---" {
		return ""
	}
	for _, line := range lines[1:] {
		trimmed := strings.TrimSpace(line)
		if trimmed == "---" {
			break
		}
		if !strings.HasPrefix(trimmed, "name:") {
			continue
		}
		value := strings.TrimSpace(strings.TrimPrefix(trimmed, "name:"))
		value = strings.Trim(value, `"'`)
		return strings.TrimSpace(value)
	}
	return ""
}

// packageDigest 对排序后的路径与内容计算 SHA256：路径与内容都带长度前缀，避免拼接歧义
func packageDigest(files map[string][]byte) string {
	paths := make([]string, 0, len(files))
	for item := range files {
		paths = append(paths, item)
	}
	sort.Strings(paths)
	digest := sha256.New()
	for _, item := range paths {
		data := files[item]
		fmt.Fprintf(digest, "%d:%s:%d:", len(item), item, len(data))
		_, _ = digest.Write(data)
	}
	return hex.EncodeToString(digest.Sum(nil))
}

// hasPathTraversal 判断路径里是否含 .. 段
func hasPathTraversal(raw string) bool {
	normalized := strings.ReplaceAll(raw, "\\", "/")
	for _, segment := range strings.Split(normalized, "/") {
		if segment == ".." {
			return true
		}
	}
	return false
}

// hasControlRunes 判断是否含控制字符（含换行与 Unicode 行分隔符）
func hasControlRunes(value string) bool {
	for _, r := range value {
		if r < 0x20 || r == 0x7f || r == '\u2028' || r == '\u2029' {
			return true
		}
	}
	return false
}
