/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 23:50:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 23:50:00
 * @FilePath: \go-stress\mcp\workspace_grep.go
 * @Description: 工作目录内容检索：按正则找代码与配置，替代 shell_run grep
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package fsx

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/kamalyes/go-stress/internal/mcp/core"
)

const (
	// maxGrepMatches 单次返回的命中上限
	maxGrepMatches = 200
	// maxGrepFileBytes 单个文件读取上限，超出的跳过
	maxGrepFileBytes = 1 << 20
	// maxGrepLineRunes 单行内容上限
	maxGrepLineRunes = 240
)

// grepSkipDirs 这些目录里的内容是构建产物或依赖，检索时直接跳过
var grepSkipDirs = map[string]bool{
	".git":         true,
	"node_modules": true,
	"dist":         true,
	"vendor":       true,
	"runs":         true,
	".idea":        true,
	".vscode":      true,
}

// grepMatch 一条命中
type grepMatch struct {
	Path string `json:"path"`
	Line int    `json:"line"`
	Text string `json:"text"`
}

func registerGrepTool(s *core.Registry) {
	s.Add(&core.Tool{
		Name: "workspace_grep",
		Description: "在工作目录内按正则搜索文本，返回 路径:行号:内容定位函数、字段、配置项时用它，" +
			"不要用 shell_run grep默认跳过 .git/node_modules/dist 等目录与二进制文件",
		InputSchema: core.Object(map[string]any{
			"pattern":     core.Prop("string", "Go 正则表达式，如 func \\(s \\*Server\\) 或 max_steps"),
			"path":        core.Prop("string", "搜索目录或文件，默认工作目录"),
			"glob":        core.Prop("string", "只搜匹配的文件名，如 *.go、*.yaml"),
			"ignore_case": core.Prop("boolean", "忽略大小写，默认 false"),
			"limit":       core.Prop("integer", fmt.Sprintf("最多返回多少条，默认 80，上限 %d", maxGrepMatches)),
		}, "pattern"),
		Call: core.Bind(s, workspaceGrepTool),
	})
}

func workspaceGrepTool(s *core.Registry, _ context.Context, args json.RawMessage) (any, error) {
	var in struct {
		Pattern    string `json:"pattern"`
		Path       string `json:"path"`
		Glob       string `json:"glob"`
		IgnoreCase bool   `json:"ignore_case"`
		Limit      int    `json:"limit"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, fmt.Errorf("参数解析失败: %w", err)
	}

	pattern := strings.TrimSpace(in.Pattern)
	if pattern == "" {
		return nil, fmt.Errorf("pattern 不能为空")
	}
	if in.IgnoreCase {
		pattern = "(?i)" + pattern
	}
	expression, err := regexp.Compile(pattern)
	if err != nil {
		return nil, fmt.Errorf("正则不合法: %w", err)
	}

	root := s.WorkDir()
	if strings.TrimSpace(in.Path) != "" {
		resolved, err := s.ResolvePath(in.Path)
		if err != nil {
			return nil, err
		}
		root = resolved
	}

	limit := in.Limit
	if limit <= 0 {
		limit = 80
	}
	if limit > maxGrepMatches {
		limit = maxGrepMatches
	}

	matches := make([]grepMatch, 0, limit)
	truncated := false

	walkErr := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if entry.IsDir() {
			if grepSkipDirs[entry.Name()] {
				return filepath.SkipDir
			}
			return nil
		}
		if len(matches) >= limit {
			truncated = true
			return filepath.SkipAll
		}

		relative, relErr := filepath.Rel(s.WorkDir(), path)
		if relErr != nil {
			relative = path
		}
		if glob := strings.TrimSpace(in.Glob); glob != "" {
			base := filepath.Base(path)
			matchedBase, _ := filepath.Match(glob, base)
			matchedPath, _ := filepath.Match(glob, relative)
			if !matchedBase && !matchedPath {
				return nil
			}
		}

		fileMatches := grepFile(expression, path, relative, limit-len(matches))
		matches = append(matches, fileMatches...)
		return nil
	})
	if walkErr != nil {
		return nil, fmt.Errorf("检索失败: %w", walkErr)
	}

	return map[string]any{
		"ok":        true,
		"count":     len(matches),
		"truncated": truncated,
		"matches":   matches,
		"summary":   fmt.Sprintf("命中 %d 条", len(matches)),
	}, nil
}

// grepFile 在单个文件里找命中；超限或超大文件直接跳过
func grepFile(expression *regexp.Regexp, path, relative string, remain int) []grepMatch {
	info, err := os.Stat(path)
	if err != nil || info.Size() > maxGrepFileBytes {
		return nil
	}

	file, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer func() { _ = file.Close() }()

	output := make([]grepMatch, 0, 4)
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 64*1024), 256*1024)

	lineNumber := 0
	for scanner.Scan() {
		lineNumber++
		if len(output) >= remain {
			break
		}
		line := scanner.Text()
		if !expression.MatchString(line) {
			continue
		}
		output = append(output, grepMatch{
			Path: relative,
			Line: lineNumber,
			Text: truncateGrepLine(line),
		})
	}
	return output
}

// truncateGrepLine 控制单行长度，避免把整行压缩后的产物刷屏
func truncateGrepLine(line string) string {
	runes := []rune(strings.TrimSpace(line))
	if len(runes) <= maxGrepLineRunes {
		return string(runes)
	}
	return string(runes[:maxGrepLineRunes]) + "…"
}
