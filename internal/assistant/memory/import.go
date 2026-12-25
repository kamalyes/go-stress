/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-12-25 05:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-12-25 05:00:00
 * @FilePath: \go-stress\internal\assistant\memory\import.go
 * @Description: 记忆导入：把 Trae / Claude 的 Markdown 记忆拆成结构化条目写入记忆库
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package memory

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// 导入来源标识：用于区分自动提炼、手动补录与外部记忆
const (
	SourceImportTrae   = "import:trae"
	SourceImportClaude = "import:claude"
	SourceImportFile   = "import:file"
)

// minImportRunes 导入条目的最短长度：过短的标题或标签不入库
const minImportRunes = 6

// ImportSummary 一次导入的统计：文件、行数、新增、重复与跳过
type ImportSummary struct {
	Files      int      `json:"files"`
	Lines      int      `json:"lines"`
	Imported   int      `json:"imported"`
	Duplicates int      `json:"duplicates"`
	Skipped    int      `json:"skipped"`
	Paths      []string `json:"paths,omitempty"`
	Errors     []string `json:"errors,omitempty"`
}

// ImportMarkdown 导入单个 Markdown 文件：按行拆成条目，标题与列表语法会被剥离
func (s *Store) ImportMarkdown(path string, scope Scope, source string) (ImportSummary, error) {
	summary := ImportSummary{}
	path = strings.TrimSpace(path)
	if path == "" {
		return summary, fmt.Errorf("导入路径不能为空")
	}
	expanded := expandHome(path)
	data, err := os.ReadFile(expanded)
	if err != nil {
		return summary, fmt.Errorf("读取 %s 失败: %w", path, err)
	}
	summary.Files = 1
	summary.Paths = []string{expanded}

	existing := s.existingTexts()
	existingIDs := s.existingIDs()
	// scope 为空表示交给内容自我学习归类；路径能明确判断项目/环境时由调用方传入
	source = strings.TrimSpace(source)
	if source == "" {
		source = guessImportSource(expanded)
	}

	sectionKind := Kind("")
	inCode := false
	for _, rawLine := range strings.Split(string(data), "\n") {
		line := strings.TrimSpace(rawLine)
		summary.Lines++
		if strings.HasPrefix(line, "```") || strings.HasPrefix(line, "~~~") {
			inCode = !inCode
			summary.Skipped++
			continue
		}
		if inCode || line == "" {
			summary.Skipped++
			continue
		}
		if strings.HasPrefix(line, "#") {
			// 标题只决定后续条目的类别倾向，本身不入库
			sectionKind = kindFromHeading(line)
			summary.Skipped++
			continue
		}
		// 表格分隔行、纯分隔线与 HTML 注释不入库
		if isTableDivider(line) || strings.HasPrefix(line, "<!--") || strings.HasPrefix(line, "---") {
			summary.Skipped++
			continue
		}
		text := cleanMarkdownLine(line)
		if len([]rune(text)) < minImportRunes {
			summary.Skipped++
			continue
		}
		// 同一文件里重复出现的句子直接跳过
		key := strings.ToLower(text)
		if existing[key] {
			summary.Duplicates++
			continue
		}

		kind := sectionKind
		if kind == "" {
			kind = guessKind(text)
		}
		saved, err := s.Add(Memory{
			Text:     text,
			Kind:     kind,
			Scope:    scope,
			Source:   source,
			Verified: true,
			Evidence: "导入自 " + filepath.Base(expanded),
		})
		if err != nil {
			summary.Skipped++
			continue
		}
		if existingIDs[saved.ID] {
			summary.Duplicates++
			continue
		}
		existingIDs[saved.ID] = true
		existing[key] = true
		summary.Imported++
	}
	return summary, nil
}

// ImportSources 按来源批量导入：trae / claude 会扫描默认记忆文件，其它项按路径处理
func (s *Store) ImportSources(sources []string) ImportSummary {
	total := ImportSummary{}
	for _, raw := range sources {
		source := strings.TrimSpace(raw)
		if source == "" {
			continue
		}
		switch strings.ToLower(source) {
		case "trae":
			for _, file := range defaultTraeMemoryFiles() {
				mergeImportSummary(&total, s.importFileAuto(file))
			}
		case "claude":
			for _, file := range defaultClaudeMemoryFiles() {
				mergeImportSummary(&total, s.importFileAuto(file))
			}
		default:
			mergeImportSummary(&total, s.importFileAuto(source))
		}
	}
	return total
}

// importFileAuto 按路径推断来源、作用域与来源标记，失败只记错误不中断整批
func (s *Store) importFileAuto(path string) ImportSummary {
	expanded := expandHome(path)
	summary, err := s.ImportMarkdown(expanded, scopeFromPath(expanded), guessImportSource(expanded))
	if err != nil {
		return ImportSummary{Errors: []string{err.Error()}, Paths: []string{expanded}}
	}
	return summary
}

// mergeImportSummary 累加两次导入统计
func mergeImportSummary(total *ImportSummary, part ImportSummary) {
	total.Files += part.Files
	total.Lines += part.Lines
	total.Imported += part.Imported
	total.Duplicates += part.Duplicates
	total.Skipped += part.Skipped
	total.Paths = append(total.Paths, part.Paths...)
	total.Errors = append(total.Errors, part.Errors...)
}

// existingTexts 取当前所有条目文本的小写集合，用于导入去重计数
func (s *Store) existingTexts() map[string]bool {
	items := s.snapshot()
	set := make(map[string]bool, len(items))
	for i := range items {
		set[strings.ToLower(strings.TrimSpace(items[i].Text))] = true
	}
	return set
}

// existingIDs 取当前条目 ID 集合：导入后判断是新增还是合并到已有条目
func (s *Store) existingIDs() map[string]bool {
	items := s.snapshot()
	set := make(map[string]bool, len(items))
	for i := range items {
		set[items[i].ID] = true
	}
	return set
}

// defaultTraeMemoryFiles Trae 记忆文件：全局画像 + 各项目的项目记忆
func defaultTraeMemoryFiles() []string {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	root := filepath.Join(home, ".trae-cn", "memory")
	files := make([]string, 0, 4)
	files = appendIfFile(files, filepath.Join(root, "user_profile.md"))
	for _, pattern := range []string{
		filepath.Join(root, "projects", "*", "project_memory.md"),
		filepath.Join(root, "projects", "*", "*", "project_memory.md"),
	} {
		matches, _ := filepath.Glob(pattern)
		for _, match := range matches {
			files = appendIfFile(files, match)
		}
	}
	return uniqueStrings(files)
}

// defaultClaudeMemoryFiles Claude 记忆目录下的全部 Markdown
func defaultClaudeMemoryFiles() []string {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	matches, _ := filepath.Glob(filepath.Join(home, ".claude", "memory", "*.md"))
	files := make([]string, 0, len(matches))
	for _, match := range matches {
		files = appendIfFile(files, match)
	}
	return files
}

func appendIfFile(files []string, path string) []string {
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return files
	}
	return append(files, path)
}

func uniqueStrings(items []string) []string {
	seen := make(map[string]bool, len(items))
	out := make([]string, 0, len(items))
	for _, item := range items {
		if seen[item] {
			continue
		}
		seen[item] = true
		out = append(out, item)
	}
	return out
}

// expandHome 展开 ~ 前缀
func expandHome(path string) string {
	if !strings.HasPrefix(path, "~/") {
		return path
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return path
	}
	return filepath.Join(home, path[2:])
}

// guessImportSource 按路径猜来源标记
func guessImportSource(path string) string {
	lower := strings.ToLower(path)
	switch {
	case strings.Contains(lower, ".trae"):
		return SourceImportTrae
	case strings.Contains(lower, ".claude"):
		return SourceImportClaude
	default:
		return SourceImportFile
	}
}

// scopeFromPath 按路径给作用域提示：项目记忆归 project，环境/会话目录按关键字识别，
// 其余返回空串交给内容自我学习归类
func scopeFromPath(path string) Scope {
	lower := strings.ToLower(path)
	switch {
	case strings.Contains(lower, "project_memory"), strings.Contains(lower, "projects"):
		return ScopeProject
	case strings.Contains(lower, "session"), strings.Contains(lower, "topics"):
		return ScopeSession
	default:
		return ""
	}
}

// kindFromHeading 按 Markdown 标题猜类别
func kindFromHeading(line string) Kind {
	lower := strings.ToLower(line)
	switch {
	case containsAny(lower, "偏好", "习惯", "约定", "规则", "约束", "preference", "convention", "rule"):
		return KindPreference
	case containsAny(lower, "经验", "流程", "做法", "步骤", "experience", "workflow", "howto"):
		return KindExperience
	case containsAny(lower, "教训", "反思", "踩坑", "reflection", "lesson", "mistake"):
		return KindReflection
	case containsAny(lower, "结论", "事实", "结论", "conclusion", "fact"):
		return KindConclusion
	}
	return ""
}

// guessKind 按条目文案猜类别：带约束词按偏好，带复盘词按反思，带步骤词按经验
func guessKind(text string) Kind {
	lower := strings.ToLower(text)
	switch {
	case containsAny(lower, "不要", "禁止", "不得", "必须", "一律", "优先", "偏好", "习惯", "默认", "避免", "never", "always", "must"):
		return KindPreference
	case containsAny(lower, "失败", "教训", "踩坑", "根因", "原因", "下次", "避免再次", "lesson", "root cause"):
		return KindReflection
	case containsAny(lower, "步骤", "流程", "做法", "经验", "方案", "命令", "先", "再", "step", "workflow"):
		return KindExperience
	default:
		return KindFact
	}
}

func containsAny(text string, needles ...string) bool {
	for _, needle := range needles {
		if strings.Contains(text, needle) {
			return true
		}
	}
	return false
}

func isTableDivider(line string) bool {
	trimmed := strings.TrimSpace(line)
	if trimmed == "" {
		return false
	}
	if strings.HasPrefix(trimmed, "|") {
		rest := strings.Trim(trimmed, "|")
		rest = strings.ReplaceAll(rest, " ", "")
		rest = strings.ReplaceAll(rest, "-", "")
		rest = strings.ReplaceAll(rest, ":", "")
		return rest == ""
	}
	return false
}

// cleanMarkdownLine 去掉列表标记、勾选框、粗体/斜体与反引号，保留可读正文
func cleanMarkdownLine(line string) string {
	text := strings.TrimSpace(line)
	// 无序列表 / 有序列表 / 引用 / 勾选框
	text = strings.TrimPrefix(text, "- ")
	text = strings.TrimPrefix(text, "* ")
	text = strings.TrimPrefix(text, "• ")
	text = strings.TrimPrefix(text, "> ")
	text = strings.TrimPrefix(text, "[ ] ")
	text = strings.TrimPrefix(text, "[x] ")
	text = trimOrderedPrefix(text)
	text = strings.ReplaceAll(text, "**", "")
	text = strings.ReplaceAll(text, "__", "")
	text = strings.ReplaceAll(text, "`", "")
	// 去掉行内链接的外层括号，保留文案
	if strings.Contains(text, "](") {
		text = stripMarkdownLinks(text)
	}
	text = strings.TrimSpace(strings.TrimPrefix(text, "#"))
	// 去掉行尾的句号与分号：导入后统一用陈述句
	text = strings.TrimRight(text, "。.;；")
	return strings.TrimSpace(text)
}

// trimOrderedPrefix 去掉 "1. " / "1) " 这类序号
func trimOrderedPrefix(text string) string {
	index := 0
	for index < len(text) && text[index] >= '0' && text[index] <= '9' {
		index++
	}
	if index == 0 || index >= len(text) {
		return text
	}
	if text[index] == '.' || text[index] == ')' {
		return strings.TrimSpace(text[index+1:])
	}
	if strings.HasPrefix(text[index:], "、") {
		return strings.TrimSpace(text[index+len("、"):])
	}
	return text
}

// stripMarkdownLinks 把 [文案](链接) 替换成「文案（链接）」
func stripMarkdownLinks(text string) string {
	var b strings.Builder
	for i := 0; i < len(text); i++ {
		if text[i] != '[' {
			b.WriteByte(text[i])
			continue
		}
		closeLabel := strings.IndexByte(text[i:], ']')
		if closeLabel < 0 || i+closeLabel+1 >= len(text) || text[i+closeLabel+1] != '(' {
			b.WriteByte(text[i])
			continue
		}
		labelEnd := i + closeLabel
		closeURL := strings.IndexByte(text[labelEnd:], ')')
		if closeURL < 0 {
			b.WriteByte(text[i])
			continue
		}
		urlEnd := labelEnd + closeURL
		label := text[i+1 : labelEnd]
		url := text[labelEnd+2 : urlEnd]
		b.WriteString(label)
		if url != "" {
			b.WriteString("（")
			b.WriteString(url)
			b.WriteString("）")
		}
		i = urlEnd
	}
	return b.String()
}
