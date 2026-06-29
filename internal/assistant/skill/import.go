/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\assistant\skill\import.go
 * @Description: 技能包导入：兼容嵌套目录 YAML 与 SKILL.md，平铺注册到技能目录并套用默认沙箱
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package skill

import (
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// ImportSkip 导入时跳过的文件与原因
type ImportSkip struct {
	File   string `json:"file"`
	Reason string `json:"reason"`
}

// ImportResult 导入结果汇总
type ImportResult struct {
	Imported []string     `json:"imported"`
	Skipped  []ImportSkip `json:"skipped"`
	Errors   []LoadError  `json:"errors"`
}

// ImportDir 导入一个技能包目录：嵌套目录会平铺注册成 <技能名>.yaml
//
// 支持两类来源：技能 YAML（AboutSecurity / go-stress 格式）与 SKILL.md（带 YAML frontmatter 的 Markdown）；
// 导入的技能未显式配置沙箱时自动套用 DefaultSandbox，默认拒绝越界访问
//
// [EN] Imports a nested skill package directory, flattening entries into <name>.yaml files.
func ImportDir(sourceDir, targetDir string, overwrite bool) (ImportResult, error) {
	result := ImportResult{Imported: []string{}, Skipped: []ImportSkip{}, Errors: []LoadError{}}
	info, err := os.Stat(sourceDir)
	if err != nil {
		return result, fmt.Errorf("读取技能包目录失败: %w", err)
	}
	if !info.IsDir() {
		return result, fmt.Errorf("技能包路径不是目录: %s", sourceDir)
	}
	if strings.TrimSpace(targetDir) == "" {
		targetDir = defaultDir()
	}

	// 先收集全部候选文件并排序，保证导入顺序稳定
	var files []string
	walkErr := filepath.WalkDir(sourceDir, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		name := entry.Name()
		if entry.IsDir() {
			if path != sourceDir && strings.HasPrefix(name, ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if strings.HasPrefix(name, ".") {
			return nil
		}
		files = append(files, path)
		return nil
	})
	if walkErr != nil {
		return result, fmt.Errorf("遍历技能包失败: %w", walkErr)
	}
	sort.Strings(files)

	seen := make(map[string]bool)
	for _, path := range files {
		rel, _ := filepath.Rel(sourceDir, path)
		rel = filepath.ToSlash(rel)
		ext := strings.ToLower(filepath.Ext(path))
		name := filepath.Base(path)
		switch {
		case strings.HasPrefix(name, "_"):
			result.Skipped = append(result.Skipped, ImportSkip{File: rel, Reason: "元数据文件跳过"})
		case ext == ".yaml" || ext == ".yml":
			item, err := loadFile(path)
			if err != nil {
				result.Errors = append(result.Errors, LoadError{File: rel, Error: err.Error()})
				continue
			}
			result.importOne(item, rel, targetDir, overwrite, seen, &result)
		case ext == ".md":
			item, err := loadMarkdownSkill(path)
			if err != nil {
				result.Errors = append(result.Errors, LoadError{File: rel, Error: err.Error()})
				continue
			}
			result.importOne(item, rel, targetDir, overwrite, seen, &result)
		default:
			result.Skipped = append(result.Skipped, ImportSkip{File: rel, Reason: "不支持的文件类型"})
		}
	}
	return result, nil
}

// importOne 注册单个技能：处理重名、默认沙箱与落盘
func (r *ImportResult) importOne(item Skill, rel, targetDir string, overwrite bool, seen map[string]bool, result *ImportResult) {
	if item.Sandbox == nil {
		item.Sandbox = DefaultSandbox()
	}
	if seen[item.Name] {
		result.Skipped = append(result.Skipped, ImportSkip{File: rel, Reason: "同名技能重复: " + item.Name})
		return
	}
	seen[item.Name] = true
	if _, err := Save(targetDir, item, overwrite); err != nil {
		if strings.Contains(err.Error(), "已存在") {
			result.Skipped = append(result.Skipped, ImportSkip{File: rel, Reason: err.Error()})
			return
		}
		result.Errors = append(result.Errors, LoadError{File: rel, Error: err.Error()})
		return
	}
	result.Imported = append(result.Imported, item.Name)
}

// loadMarkdownSkill 解析 SKILL.md：支持 YAML frontmatter，无 frontmatter 时正文作为规则
func loadMarkdownSkill(path string) (Skill, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Skill{}, fmt.Errorf("读取失败: %w", err)
	}
	content := strings.TrimSpace(string(data))
	if content == "" {
		return Skill{}, fmt.Errorf("技能文件为空")
	}
	var item Skill
	body := content
	if strings.HasPrefix(content, "---") {
		rest := strings.TrimPrefix(content, "---")
		if end := strings.Index(rest, "\n---"); end >= 0 {
			front := rest[:end]
			body = strings.TrimSpace(rest[end+len("\n---"):])
			var raw struct {
				Name         string   `yaml:"name"`
				Title        string   `yaml:"title"`
				Description  string   `yaml:"description"`
				Tools        []string `yaml:"tools"`
				Triggers     []string `yaml:"triggers"`
				Instructions string   `yaml:"instructions"`
				Sandbox      *Sandbox `yaml:"sandbox"`
			}
			if err := yaml.Unmarshal([]byte(front), &raw); err != nil {
				return Skill{}, fmt.Errorf("frontmatter 解析失败: %w", err)
			}
			item.Name = raw.Name
			item.Title = raw.Title
			item.Description = raw.Description
			item.Tools = raw.Tools
			item.Triggers = raw.Triggers
			item.instructions = raw.Instructions
			item.Sandbox = raw.Sandbox
		}
	}
	if strings.TrimSpace(item.Name) == "" {
		// 嵌套目录名就是技能名：skills/api-review/SKILL.md → api-review
		item.Name = sanitizeSkillName(filepath.Base(filepath.Dir(path)))
	}
	if strings.TrimSpace(item.instructions) == "" {
		item.instructions = body
	}
	if strings.TrimSpace(item.Description) == "" {
		item.Description = firstMarkdownLine(body)
	}
	return normalizeSkill(item)
}

// firstMarkdownLine 取 Markdown 首个非空标题行作为描述
func firstMarkdownLine(body string) string {
	for _, line := range strings.Split(body, "\n") {
		line = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(line), "#"))
		if line != "" {
			runes := []rune(line)
			if len(runes) > 60 {
				return string(runes[:60])
			}
			return line
		}
	}
	return ""
}

// sanitizeSkillName 把目录名规整成合法技能名
func sanitizeSkillName(raw string) string {
	raw = strings.ToLower(strings.TrimSpace(raw))
	var b strings.Builder
	lastDash := false
	for _, r := range raw {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			lastDash = false
			continue
		}
		if !lastDash && b.Len() > 0 {
			b.WriteByte('-')
			lastDash = true
		}
	}
	name := strings.Trim(b.String(), "-")
	if len(name) > 32 {
		name = strings.TrimRight(name[:32], "-")
	}
	if name == "" {
		return "imported-skill"
	}
	return name
}

// ImportFiles 导入前端上传的一组文件：name 为相对路径，content 为正文
//
// 先写入临时目录再复用 ImportDir，保证上传与目录导入行为一致
//
// [EN] Imports uploaded files by staging them into a temp dir and reusing ImportDir.
func ImportFiles(files map[string]string, targetDir string, overwrite bool) (ImportResult, error) {
	if len(files) == 0 {
		return ImportResult{Imported: []string{}, Skipped: []ImportSkip{}, Errors: []LoadError{}}, fmt.Errorf("没有可导入的文件")
	}
	tempDir, err := os.MkdirTemp("", "gs-skill-import-*")
	if err != nil {
		return ImportResult{}, fmt.Errorf("创建临时目录失败: %w", err)
	}
	defer os.RemoveAll(tempDir)
	for name, content := range files {
		clean := filepath.Clean(filepath.FromSlash(name))
		if strings.HasPrefix(clean, "..") || filepath.IsAbs(clean) {
			return ImportResult{}, fmt.Errorf("非法文件路径: %s", name)
		}
		target := filepath.Join(tempDir, clean)
		if err := os.MkdirAll(filepath.Dir(target), 0o700); err != nil {
			return ImportResult{}, fmt.Errorf("写入临时文件失败: %w", err)
		}
		if err := os.WriteFile(target, []byte(content), 0o600); err != nil {
			return ImportResult{}, fmt.Errorf("写入临时文件失败: %w", err)
		}
	}
	return ImportDir(tempDir, targetDir, overwrite)
}
