/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\assistant\resource\resource.go
 * @Description: 结构化压测资源库：按 _meta.yaml 校验目录元数据，按自然语言检索并引用来源
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package resource

import (
	"fmt"
	"io/fs"
	"path"
	"regexp"
	"sort"
	"strings"

	"gopkg.in/yaml.v3"
)

// 允许的资源分类目录
//
// [EN] Allowed resource category directories.
var categories = []string{"skills", "templates", "payloads", "diagnostics"}

// namePattern 目录与文件名统一小写连字符
var namePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*(\.[a-z0-9]+)?$`)

// FileMeta 元数据里登记的一个资源文件
type FileMeta struct {
	Name        string `yaml:"name" json:"name"`
	Description string `yaml:"description" json:"description"`
}

// Meta 一个分类目录的元数据
type Meta struct {
	Category    string     `yaml:"category" json:"category"`
	Description string     `yaml:"description" json:"description"`
	Tags        []string   `yaml:"tags" json:"tags"`
	Files       []FileMeta `yaml:"files" json:"files"`
	Usage       string     `yaml:"usage" json:"usage"`
}

// Resource 一条可检索资源
type Resource struct {
	ID          string   `json:"id"`
	Category    string   `json:"category"`
	Name        string   `json:"name"`
	Description string   `json:"description"`
	Tags        []string `json:"tags,omitempty"`
	Usage       string   `json:"usage,omitempty"`
	Path        string   `json:"path"`
	Content     string   `json:"content"`
	Score       int      `json:"score,omitempty"`
}

// Load 从文件系统读取全部资源；元数据缺失或引用不存在的文件都会返回错误
//
// [EN] Loads all resources; missing metadata or dangling file references return errors.
func Load(fsys fs.FS) ([]Resource, []error) {
	var out []Resource
	var errs []error
	for _, category := range categories {
		metaPath := path.Join(category, "_meta.yaml")
		data, err := fs.ReadFile(fsys, metaPath)
		if err != nil {
			errs = append(errs, fmt.Errorf("缺少元数据 %s: %w", metaPath, err))
			continue
		}
		var meta Meta
		if err := yaml.Unmarshal(data, &meta); err != nil {
			errs = append(errs, fmt.Errorf("解析元数据 %s 失败: %w", metaPath, err))
			continue
		}
		if err := validateMeta(category, &meta); err != nil {
			errs = append(errs, err)
			continue
		}
		for _, file := range meta.Files {
			filePath := path.Join(category, file.Name)
			content, err := fs.ReadFile(fsys, filePath)
			if err != nil {
				errs = append(errs, fmt.Errorf("资源 %s 引用文件不存在: %w", metaPath, err))
				continue
			}
			out = append(out, Resource{
				ID:          category + "/" + file.Name,
				Category:    meta.Category,
				Name:        file.Name,
				Description: file.Description,
				Tags:        meta.Tags,
				Usage:       meta.Usage,
				Path:        filePath,
				Content:     string(content),
			})
		}
		// 校验目录下是否有多余未登记文件
		entries, err := fs.ReadDir(fsys, category)
		if err != nil {
			continue
		}
		registered := make(map[string]bool, len(meta.Files))
		for _, file := range meta.Files {
			registered[file.Name] = true
		}
		for _, entry := range entries {
			name := entry.Name()
			if name == "_meta.yaml" || name == ".DS_Store" || entry.IsDir() {
				continue
			}
			if !registered[name] {
				errs = append(errs, fmt.Errorf("资源 %s/%s 未在 _meta.yaml 中登记", category, name))
			}
		}
	}
	return out, errs
}

// validateMeta 校验元数据完整性与命名规范
func validateMeta(category string, meta *Meta) error {
	if meta.Category != category {
		return fmt.Errorf("资源 %s/_meta.yaml 的 category=%q 与目录不一致", category, meta.Category)
	}
	if strings.TrimSpace(meta.Description) == "" {
		return fmt.Errorf("资源 %s/_meta.yaml 缺少 description", category)
	}
	if len(meta.Tags) == 0 {
		return fmt.Errorf("资源 %s/_meta.yaml 缺少 tags", category)
	}
	if strings.TrimSpace(meta.Usage) == "" {
		return fmt.Errorf("资源 %s/_meta.yaml 缺少 usage", category)
	}
	if len(meta.Files) == 0 {
		return fmt.Errorf("资源 %s/_meta.yaml 缺少 files", category)
	}
	for _, file := range meta.Files {
		if !namePattern.MatchString(file.Name) {
			return fmt.Errorf("资源 %s 文件名 %q 不符合小写连字符规范", category, file.Name)
		}
		if strings.TrimSpace(file.Description) == "" {
			return fmt.Errorf("资源 %s/%s 缺少 description", category, file.Name)
		}
	}
	return nil
}

// Validate 校验文件系统里的资源库，返回全部错误
//
// [EN] Validates the resource library and returns all issues found.
func Validate(fsys fs.FS) []error {
	_, errs := Load(fsys)
	return errs
}

// Search 按自然语言检索资源：在名称、描述、标签、使用说明与正文里匹配查询词
//
// [EN] Searches resources by natural-language query across metadata and content.
func Search(list []Resource, query string, topK int) []Resource {
	terms := queryTerms(query)
	if len(terms) == 0 || len(list) == 0 {
		return nil
	}
	scored := make([]Resource, 0, len(list))
	for _, item := range list {
		score := scoreResource(item, terms)
		if score <= 0 {
			continue
		}
		item.Score = score
		scored = append(scored, item)
	}
	sort.SliceStable(scored, func(i, j int) bool {
		if scored[i].Score != scored[j].Score {
			return scored[i].Score > scored[j].Score
		}
		return scored[i].ID < scored[j].ID
	})
	if topK > 0 && len(scored) > topK {
		scored = scored[:topK]
	}
	return scored
}

// scoreResource 给单个资源打分：元数据命中权重高于正文
func scoreResource(item Resource, terms []string) int {
	score := 0
	name := strings.ToLower(item.Name + " " + item.ID)
	desc := strings.ToLower(item.Description + " " + strings.Join(item.Tags, " ") + " " + item.Usage)
	content := strings.ToLower(item.Content)
	for _, term := range terms {
		if strings.Contains(name, term) {
			score += 4
		}
		if strings.Contains(desc, term) {
			score += 3
		}
		if strings.Contains(content, term) {
			score++
		}
	}
	return score
}

// queryTerms 把查询拆成检索词；中文整句没有空格时补充二元组
func queryTerms(query string) []string {
	normalized := strings.ToLower(strings.TrimSpace(query))
	if normalized == "" {
		return nil
	}
	splitter := func(r rune) bool {
		switch r {
		case ' ', '\t', '\n', ',', '，', '。', '、', ';', '；', ':', '：', '/', '|':
			return true
		}
		return false
	}
	raw := strings.FieldsFunc(normalized, splitter)
	seen := map[string]bool{}
	terms := make([]string, 0, len(raw)*4)
	add := func(term string) {
		term = strings.TrimSpace(term)
		if len([]rune(term)) < 2 || seen[term] {
			return
		}
		seen[term] = true
		terms = append(terms, term)
	}
	for _, token := range raw {
		add(token)
		// 长中文词补充二元组，避免整句必须逐字命中；英文词不做二元组，防止误命中
		runes := []rune(token)
		if len(runes) > 4 && containsCJK(token) {
			for index := 0; index+1 < len(runes); index++ {
				add(string(runes[index : index+2]))
			}
		}
	}
	return terms
}

// containsCJK 判断字符串是否包含中文字符
func containsCJK(text string) bool {
	for _, r := range text {
		if r >= '\u4e00' && r <= '\u9fff' {
			return true
		}
	}
	return false
}

// Block 拼装注入提示词的资源块：带来源路径，要求模型引用
//
// [EN] Builds a prompt block with citations to matched resources.
func Block(hits []Resource, maxRunes int) string {
	if len(hits) == 0 {
		return ""
	}
	if maxRunes <= 0 {
		maxRunes = 1600
	}
	var b strings.Builder
	b.WriteString("## 压测资源库（与本次问题相关的模板、样例与排查清单，引用时标注 [资源:路径]）\n")
	used := 0
	for _, item := range hits {
		snippet := strings.TrimSpace(item.Content)
		if snippet == "" {
			snippet = item.Description
		}
		snippet = compactText(snippet, 500)
		length := len([]rune(snippet))
		if used > 0 && used+length > maxRunes {
			break
		}
		fmt.Fprintf(&b, "- [资源:%s] %s：%s\n", item.Path, item.Description, snippet)
		used += length
	}
	return b.String()
}

// compactText 压成单行并截断，避免提示词被多行内容撑爆
func compactText(text string, max int) string {
	text = strings.Join(strings.Fields(text), " ")
	runes := []rune(text)
	if len(runes) <= max {
		return text
	}
	return string(runes[:max]) + "…"
}
