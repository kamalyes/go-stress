/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 10:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 10:00:00
 * @FilePath: \go-stress\mcp\ecosystem.go
 * @Description: 生态检索：一站式搜 MCP Registry 与本地 Claude Code / Trae / VS Code / Codex / Cursor 的技能与 MCP 配置，并可导入成 go-stress 技能
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package discovery

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/kamalyes/go-stress/internal/mcp/core"

	"github.com/kamalyes/go-stress/internal/assistant/skill"
)

const (
	mcpRegistryURL = "https://registry.modelcontextprotocol.io/v0/servers"
	// maxEcosystemFileBytes 单个技能/配置文件读取上限
	maxEcosystemFileBytes = 256 << 10
	// maxSkillScanDepth 本地技能目录扫描深度，避免 walk 整块磁盘
	maxSkillScanDepth = 6
	// maxSkillScanFiles 单次检索最多检查的文件数，防止大插件目录拖死终端
	maxSkillScanFiles = 600
	// maxMCPConfigBytes MCP 配置文件上限：.claude.json 这类文件可能有几十 MB，不做兜底会卡住
	maxMCPConfigBytes = 4 << 20
)

// EcosystemQuery 生态检索条件（Ecosystem search query）
type EcosystemQuery struct {
	// Query 关键词；为空时只扫本地，远程 Registry 需要关键词
	Query string
	// Sources 检索范围：mcp / claude / trae / vscode / codex / cursor；为空表示全部
	Sources []string
	// Limit 每个来源最多返回多少条，默认 5，上限 20
	Limit int
}

// EcosystemItem 一条检索结果（One ecosystem search hit）
type EcosystemItem struct {
	// Kind skill 或 mcp
	Kind        string `json:"kind"`
	Source      string `json:"source"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Version     string `json:"version,omitempty"`
	Path        string `json:"path,omitempty"`
	InstallHint string `json:"install_hint,omitempty"`
}

// EcosystemReport 检索结果汇总（Aggregated ecosystem search report）
type EcosystemReport struct {
	Query string          `json:"query"`
	Items []EcosystemItem `json:"items"`
	Notes []string        `json:"notes"`
}

// SourceNames 支持的检索来源，终端帮助与参数校验共用
func SourceNames() []string {
	return []string{"mcp", "claude", "trae", "vscode", "codex", "cursor"}
}

func registerEcosystemTools(s *core.Registry) {
	s.Add(&core.Tool{
		Name: "ecosystem_search",
		Description: "检索现成的技能与 MCP：查官方 MCP Registry，并扫描本机 Claude Code（~/.claude）、" +
			"Trae 插件（~/.trae-cn/plugins）、VS Code / Copilot（User/prompts、mcp.json）、" +
			"Codex（~/.codex）、Cursor（~/.cursor/rules、mcp.json）里的 SKILL.md、prompt 与 MCP 配置" +
			"返回名称、描述、来源与安装提示想复用别人写好的能力时先搜一搜，别从零写",
		InputSchema: core.Object(map[string]any{
			"query":   core.Prop("string", "关键词，如 jira、pdf、browser、k8s"),
			"sources": core.ArrayProp("string", "检索范围：mcp / claude / trae / vscode / codex / cursor，默认全部"),
			"limit":   core.Prop("integer", "每个来源最多返回多少条，默认 5，上限 20"),
		}, "query"),
		Call: core.Bind(s, ecosystemSearchTool),
	})

	s.Add(&core.Tool{
		Name: "skill_import",
		Description: "把外部技能导入成 go-stress 技能：支持 Claude Code / Trae / Codex / Cursor 的 SKILL.md" +
			"（YAML frontmatter + 正文）、prompt / rule 文件，以及本地或远程 URL" +
			"导入后按触发词自动命中，也可以 /name 手动启用",
		InputSchema: core.Object(map[string]any{
			"path":      core.Prop("string", "本地 SKILL.md 或 YAML 路径"),
			"url":       core.Prop("string", "远程地址；与 path 二选一"),
			"name":      core.Prop("string", "导入后的技能名，留空用文件里的 name"),
			"triggers":  core.ArrayProp("string", "额外触发词；留空用技能名"),
			"overwrite": core.Prop("boolean", "同名技能已存在时是否覆盖"),
		}),
		Call: core.Bind(s, skillImportTool),
	})
}

// ecosystemSearchTool 汇总多来源检索结果
func ecosystemSearchTool(s *core.Registry, _ context.Context, args json.RawMessage) (any, error) {
	var in EcosystemQuery
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, fmt.Errorf("参数解析失败: %w", err)
	}
	if strings.TrimSpace(in.Query) == "" {
		return nil, fmt.Errorf("query 不能为空")
	}

	report := SearchEcosystem(in)
	return map[string]any{
		"query":   report.Query,
		"total":   len(report.Items),
		"results": report.Items,
		"notes":   report.Notes,
		"hint": "技能用 skill_import 导入（终端里直接按 i）；" +
			"MCP 只能看安装方式，go-stress 助手不会自动装载外部 MCP server",
	}, nil
}

// SearchEcosystem 多来源检索技能与 MCP（Search skills and MCP servers across vendors）
//
// 远程 Registry 失败只记 note，不影响本地结果：离线环境里本地技能照样能查
func SearchEcosystem(query EcosystemQuery) EcosystemReport {
	keyword := strings.TrimSpace(query.Query)
	limit := query.Limit
	if limit <= 0 {
		limit = 5
	}
	if limit > 20 {
		limit = 20
	}

	wanted := make(map[string]bool, len(query.Sources))
	for _, source := range query.Sources {
		wanted[strings.ToLower(strings.TrimSpace(source))] = true
	}
	all := len(wanted) == 0
	pick := func(name string) bool { return all || wanted[name] }

	home, _ := os.UserHomeDir()
	workdir, _ := os.Getwd()

	report := EcosystemReport{Query: keyword, Items: make([]EcosystemItem, 0, limit*3), Notes: make([]string, 0, 2)}

	// Registry 放最前：别人已经发布过的 MCP 往往比自己写的更省事
	if pick("mcp") {
		if keyword == "" {
			report.Notes = append(report.Notes, "关键词为空，跳过 MCP Registry 远程检索")
		} else if items, err := searchMCPRegistry(keyword, limit); err != nil {
			report.Notes = append(report.Notes, "MCP Registry 检索失败："+err.Error())
		} else {
			report.Items = append(report.Items, items...)
		}
	}

	for _, source := range ecosystemSources(home, workdir) {
		if !pick(source.name) {
			continue
		}
		items := scanEcosystemSource(source, keyword, limit)
		if len(items) == 0 && !all {
			// 用户点名要这个来源却没结果：说明是目录不存在或没匹配，别让人误以为搜过了
			report.Notes = append(report.Notes, source.name+" 未找到匹配项（目录可能不存在或关键词不匹配）")
		}
		report.Items = append(report.Items, items...)
	}
	return report
}

// skillImportTool 把外部技能文件转成 go-stress 技能
func skillImportTool(s *core.Registry, _ context.Context, args json.RawMessage) (any, error) {
	var in struct {
		Path      string   `json:"path"`
		URL       string   `json:"url"`
		Name      string   `json:"name"`
		Triggers  []string `json:"triggers"`
		Overwrite bool     `json:"overwrite"`
	}
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, fmt.Errorf("参数解析失败: %w", err)
	}
	return ImportSkill(SkillImportRequest{
		Path:      in.Path,
		URL:       in.URL,
		Name:      in.Name,
		Triggers:  in.Triggers,
		Overwrite: in.Overwrite,
	}), nil
}

// SkillImportRequest 导入外部技能的入参（Import request）
type SkillImportRequest struct {
	Path      string
	URL       string
	Name      string
	Triggers  []string
	Overwrite bool
}

// SkillImportResult 导入结果（Import result）
type SkillImportResult struct {
	OK       bool     `json:"ok"`
	Name     string   `json:"name,omitempty"`
	Path     string   `json:"path,omitempty"`
	Triggers []string `json:"triggers,omitempty"`
	Source   string   `json:"source,omitempty"`
	Hint     string   `json:"hint,omitempty"`
	Error    string   `json:"error,omitempty"`
}

// ImportSkill 把外部技能文件导入成 go-stress 技能（Import an external skill into go-stress）
//
// MCP 工具与终端视图共用这一份实现：解析、命名、触发词、落盘规则只写一次
func ImportSkill(req SkillImportRequest) SkillImportResult {
	content, source, err := readSkillSource(req.Path, req.URL)
	if err != nil {
		return SkillImportResult{OK: false, Error: err.Error()}
	}

	name, description, instructions := parseSkillDocument(content)
	if strings.TrimSpace(req.Name) != "" {
		name = req.Name
	}
	if strings.TrimSpace(name) == "" {
		// 没有 name 就用文件名兜底，至少能导入
		base := strings.TrimSuffix(filepath.Base(source), filepath.Ext(source))
		name = strings.ToLower(base)
	}
	if strings.TrimSpace(instructions) == "" {
		return SkillImportResult{OK: false, Error: "没解析到技能正文（instructions 为空）"}
	}

	triggers := trimList(req.Triggers)
	if len(triggers) == 0 {
		triggers = []string{strings.ToLower(strings.ReplaceAll(name, "_", "-"))}
	}

	item := skill.New(name, describeTitle(name), description, nil, triggers, instructions+"\n\n> 来源："+source)
	path, err := skill.Save(skill.DefaultDir(), item, req.Overwrite)
	if err != nil {
		return SkillImportResult{OK: false, Error: err.Error(), Name: name}
	}

	return SkillImportResult{
		OK:       true,
		Name:     name,
		Path:     path,
		Triggers: triggers,
		Source:   source,
		Hint:     "已导入并热加载；下一轮按触发词自动命中，或输入 /" + name + " 手动启用",
	}
}

// ecoSource 一个可检索的厂商来源
type ecoSource struct {
	name       string
	skillRoots []string
	mcpConfigs []string
}

// ecosystemSources 汇总各家默认目录：找不到的目录会在扫描时静默跳过
func ecosystemSources(home, workdir string) []ecoSource {
	if home == "" {
		return nil
	}
	codeUser := vscodeUserDir(home)
	cursorUser := cursorUserDir(home)

	return []ecoSource{
		{
			name:       "claude",
			skillRoots: []string{filepath.Join(home, ".claude", "skills"), filepath.Join(home, ".claude", "commands")},
			mcpConfigs: compactPaths(
				claudeDesktopConfig(home),
				filepath.Join(workdir, ".mcp.json"),
			),
		},
		{
			name: "trae",
			skillRoots: []string{
				filepath.Join(home, ".trae-cn", "plugins"),
				filepath.Join(home, ".trae", "plugins"),
			},
		},
		{
			name:       "vscode",
			skillRoots: []string{filepath.Join(codeUser, "prompts")},
			mcpConfigs: compactPaths(
				filepath.Join(codeUser, "mcp.json"),
				filepath.Join(workdir, ".vscode", "mcp.json"),
			),
		},
		{
			name:       "codex",
			skillRoots: []string{filepath.Join(home, ".codex", "prompts"), filepath.Join(home, ".codex", "skills")},
			mcpConfigs: []string{filepath.Join(home, ".codex", "config.toml")},
		},
		{
			name:       "cursor",
			skillRoots: []string{filepath.Join(home, ".cursor", "rules")},
			mcpConfigs: compactPaths(
				filepath.Join(home, ".cursor", "mcp.json"),
				filepath.Join(cursorUser, "mcp.json"),
				filepath.Join(workdir, ".cursor", "mcp.json"),
			),
		},
	}
}
