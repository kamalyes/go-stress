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
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/kamalyes/go-stress/internal/mcp/core"

	"github.com/kamalyes/go-stress/internal/assistant/skill"
	"gopkg.in/yaml.v3"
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

// compactPaths 去掉空路径，避免空串被当成当前目录
func compactPaths(paths ...string) []string {
	out := make([]string, 0, len(paths))
	for _, path := range paths {
		if strings.TrimSpace(path) != "" {
			out = append(out, path)
		}
	}
	return out
}

// scanEcosystemSource 扫描单个来源的技能目录与 MCP 配置
func scanEcosystemSource(source ecoSource, keyword string, limit int) []EcosystemItem {
	items := make([]EcosystemItem, 0, limit)
	seen := make(map[string]bool, limit)

	for _, root := range source.skillRoots {
		if len(items) >= limit {
			break
		}
		for _, item := range scanSkillRoot(root, source.name, keyword, limit-len(items)) {
			if seen[item.Name] {
				continue
			}
			seen[item.Name] = true
			items = append(items, item)
			if len(items) >= limit {
				break
			}
		}
	}
	for _, path := range source.mcpConfigs {
		if len(items) >= limit {
			break
		}
		for _, item := range scanMCPConfig(path, source.name, keyword, limit-len(items)) {
			// MCP 与技能可能同名，加前缀区分
			key := "mcp:" + item.Name
			if seen[key] {
				continue
			}
			seen[key] = true
			items = append(items, item)
			if len(items) >= limit {
				break
			}
		}
	}
	return items
}

// scanSkillRoot 扫描技能根目录里的 SKILL.md / prompt / rule 文件
func scanSkillRoot(root, source, keyword string, limit int) []EcosystemItem {
	if limit <= 0 || strings.TrimSpace(root) == "" {
		return nil
	}
	if _, err := os.Stat(root); err != nil {
		return nil
	}

	lower := strings.ToLower(strings.TrimSpace(keyword))
	out := make([]EcosystemItem, 0, limit)
	scanned := 0

	_ = filepath.WalkDir(root, func(path string, entry os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if len(out) >= limit || scanned >= maxSkillScanFiles {
			return filepath.SkipAll
		}
		if entry.IsDir() {
			// Trae 插件目录是 publisher/plugin/version/skills/name 五层
			if depthOf(root, path) > maxSkillScanDepth {
				return filepath.SkipDir
			}
			return nil
		}
		if !isEcosystemSkillFile(entry.Name()) {
			return nil
		}
		scanned++

		content, err := os.ReadFile(path)
		if err != nil {
			return nil
		}
		name, description, _ := parseSkillDocument(string(content))
		if name == "" {
			name = strings.TrimSuffix(entry.Name(), filepath.Ext(entry.Name()))
			if strings.EqualFold(entry.Name(), "SKILL.md") || strings.TrimSpace(name) == "" {
				name = filepath.Base(filepath.Dir(path))
			}
		}
		if description == "" {
			description = firstMeaningfulLine(string(content))
		}
		if lower != "" && !strings.Contains(strings.ToLower(name+" "+description+" "+path), lower) {
			return nil
		}
		out = append(out, EcosystemItem{
			Kind:        "skill",
			Source:      source,
			Name:        name,
			Description: description,
			Path:        path,
			InstallHint: "按 i 直接导入；或 skill_import 传 path",
		})
		return nil
	})

	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out
}

// isEcosystemSkillFile 判定是否属于技能/规则文件
//
// 各家格式不统一：Claude 用 SKILL.md，VS Code 用 *.prompt.md，
// Cursor 规则用 *.mdc，Codex 的 prompts 就是普通 *.md
func isEcosystemSkillFile(name string) bool {
	lower := strings.ToLower(name)
	switch {
	case strings.EqualFold(name, "SKILL.md"):
		return true
	case strings.HasSuffix(lower, ".prompt.md"):
		return true
	case strings.HasSuffix(lower, ".mdc"):
		return true
	case strings.HasSuffix(lower, ".md"):
		// 目录里的 README 不算技能，避免把说明文档也当成规则导入
		return lower != "readme.md"
	}
	return false
}

// firstMeaningfulLine 取正文第一行有效内容当描述
func firstMeaningfulLine(content string) string {
	for _, line := range strings.Split(content, "\n") {
		trimmed := strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(line), "#>"))
		if trimmed == "" || trimmed == "---" {
			continue
		}
		return truncateRunes(trimmed, 120)
	}
	return ""
}

// scanMCPConfig 解析客户端 MCP 配置，列出已配置的 server
func scanMCPConfig(path, source, keyword string, limit int) []EcosystemItem {
	if limit <= 0 {
		return nil
	}
	info, err := os.Stat(path)
	if err != nil || info.IsDir() {
		return nil
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}
	if len(data) > maxMCPConfigBytes {
		data = data[:maxMCPConfigBytes]
	}

	var entries map[string]string
	if strings.HasSuffix(strings.ToLower(path), ".toml") {
		entries = parseCodexMCPConfig(string(data))
	} else {
		entries = parseJSONMCPConfig(data)
	}

	lower := strings.ToLower(strings.TrimSpace(keyword))
	names := make([]string, 0, len(entries))
	for name := range entries {
		names = append(names, name)
	}
	sort.Strings(names)

	out := make([]EcosystemItem, 0, limit)
	for _, name := range names {
		hint := entries[name]
		if lower != "" && !strings.Contains(strings.ToLower(name+" "+hint+" "+path), lower) {
			continue
		}
		out = append(out, EcosystemItem{
			Kind:        "mcp",
			Source:      source,
			Name:        name,
			Description: hint,
			Path:        path,
			InstallHint: "已在该客户端配置；go-stress 助手不会自动装载外部 MCP server",
		})
		if len(out) >= limit {
			break
		}
	}
	return out
}

// parseJSONMCPConfig 解析 mcpServers / servers 两种常见结构
func parseJSONMCPConfig(data []byte) map[string]string {
	var payload struct {
		MCPServers map[string]mcpServerEntry `json:"mcpServers"`
		Servers    map[string]mcpServerEntry `json:"servers"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil
	}

	entries := make(map[string]string, len(payload.MCPServers)+len(payload.Servers))
	collect := func(servers map[string]mcpServerEntry) {
		for name, entry := range servers {
			entries[name] = entry.hint()
		}
	}
	collect(payload.MCPServers)
	collect(payload.Servers)
	return entries
}

// mcpServerEntry 客户端 MCP 配置里的单个 server
type mcpServerEntry struct {
	Command   string   `json:"command"`
	Args      []string `json:"args"`
	URL       string   `json:"url"`
	ServerURL string   `json:"serverUrl"`
	Type      string   `json:"type"`
}

// hint 拼一行能看懂的启动方式
func (e mcpServerEntry) hint() string {
	if strings.TrimSpace(e.URL) != "" {
		return "url " + e.URL
	}
	if strings.TrimSpace(e.ServerURL) != "" {
		return "url " + e.ServerURL
	}
	parts := append([]string{e.Command}, e.Args...)
	command := strings.Join(strings.Fields(strings.Join(parts, " ")), " ")
	if command == "" {
		return ""
	}
	return truncateRunes(command, 120)
}

// codexMCPSection 匹配 Codex config.toml 里的 [mcp_servers.xxx] 段
//
// 两种写法都要认：[mcp_servers.fetch] 与带引号的 [mcp_servers."chrome-devtools"]
var codexMCPSection = regexp.MustCompile(`(?m)^\[mcp_servers\.(?:"([^"]+)"|([A-Za-z0-9_.-]+))\]`)

// parseCodexMCPConfig 用正则抽取 Codex 的 MCP server 名
//
// 只为列个名字专门引一个 TOML 解析库不划算：段头格式很固定，正则足够
func parseCodexMCPConfig(content string) map[string]string {
	matches := codexMCPSection.FindAllStringSubmatch(content, -1)
	if len(matches) == 0 {
		return nil
	}
	entries := make(map[string]string, len(matches))
	for _, match := range matches {
		name := match[1]
		if name == "" {
			name = match[2]
		}
		entries[name] = "见 config.toml 的 [mcp_servers." + name + "]"
	}
	return entries
}

// searchMCPRegistry 查官方 MCP Registry
func searchMCPRegistry(query string, limit int) ([]EcosystemItem, error) {
	request := fmt.Sprintf("%s?search=%s&limit=%d", mcpRegistryURL, url.QueryEscape(query), limit)
	client := &http.Client{Timeout: 8 * time.Second}
	resp, err := client.Get(request)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP %d", resp.StatusCode)
	}

	var payload struct {
		Servers []struct {
			Server struct {
				Name        string `json:"name"`
				Description string `json:"description"`
				Version     string `json:"version"`
				WebsiteURL  string `json:"websiteUrl"`
				Remotes     []struct {
					Type string `json:"type"`
					URL  string `json:"url"`
				} `json:"remotes"`
				Packages []struct {
					RegistryName string `json:"registry_name"`
					Identifier   string `json:"identifier"`
				} `json:"packages"`
			} `json:"server"`
		} `json:"servers"`
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&payload); err != nil {
		return nil, err
	}

	out := make([]EcosystemItem, 0, len(payload.Servers))
	for _, item := range payload.Servers {
		server := item.Server
		hint := server.WebsiteURL
		if len(server.Remotes) > 0 && server.Remotes[0].URL != "" {
			hint = server.Remotes[0].Type + " · " + server.Remotes[0].URL
		} else if len(server.Packages) > 0 {
			pkg := server.Packages[0]
			hint = strings.TrimSpace(pkg.RegistryName + " · " + pkg.Identifier)
		}
		out = append(out, EcosystemItem{
			Kind:        "mcp",
			Source:      "mcp-registry",
			Name:        server.Name,
			Description: server.Description,
			Version:     server.Version,
			InstallHint: hint,
		})
	}
	return out, nil
}

// readSkillSource 读取本地文件或远程内容
func readSkillSource(path, rawURL string) (string, string, error) {
	if strings.TrimSpace(path) != "" {
		data, err := os.ReadFile(path)
		if err != nil {
			return "", path, fmt.Errorf("读取文件失败: %w", err)
		}
		return string(data), path, nil
	}
	if strings.TrimSpace(rawURL) == "" {
		return "", "", fmt.Errorf("path 与 url 至少给一个")
	}
	if _, err := url.ParseRequestURI(rawURL); err != nil {
		return "", rawURL, fmt.Errorf("URL 不合法: %w", err)
	}

	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Get(rawURL)
	if err != nil {
		return "", rawURL, fmt.Errorf("下载失败: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", rawURL, fmt.Errorf("下载失败: HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxEcosystemFileBytes))
	if err != nil {
		return "", rawURL, fmt.Errorf("读取响应失败: %w", err)
	}
	return string(data), rawURL, nil
}

// parseSkillDocument 解析 SKILL.md（frontmatter + 正文）、prompt / rule 或 go-stress 技能 YAML
func parseSkillDocument(content string) (name, description, instructions string) {
	trimmed := strings.TrimSpace(content)

	// 标准 SKILL.md / Cursor 规则：--- 包住 frontmatter
	if strings.HasPrefix(trimmed, "---") {
		rest := strings.TrimPrefix(trimmed, "---")
		if index := strings.Index(rest, "\n---"); index >= 0 {
			header := rest[:index]
			body := strings.TrimSpace(rest[index+len("\n---"):])

			var meta struct {
				Name        string `yaml:"name"`
				Description string `yaml:"description"`
			}
			if err := yaml.Unmarshal([]byte(header), &meta); err == nil {
				if meta.Description == "" {
					meta.Description = firstMeaningfulLine(body)
				}
				return meta.Name, meta.Description, body
			}
			return "", "", body
		}
	}

	// 我们自己的技能 YAML：name / title / description / instructions
	var stored struct {
		Name         string `yaml:"name"`
		Title        string `yaml:"title"`
		Description  string `yaml:"description"`
		Instructions string `yaml:"instructions"`
	}
	if err := yaml.Unmarshal([]byte(trimmed), &stored); err == nil && stored.Instructions != "" {
		description = stored.Description
		if description == "" {
			description = stored.Title
		}
		return stored.Name, description, stored.Instructions
	}

	// 纯文本：整段当规则
	return "", firstMeaningfulLine(trimmed), trimmed
}

// vscodeUserDir VS Code 的 User 目录：三家平台的默认位置
func vscodeUserDir(home string) string {
	switch runtime.GOOS {
	case "darwin":
		return filepath.Join(home, "Library", "Application Support", "Code", "User")
	case "windows":
		if appData := strings.TrimSpace(os.Getenv("APPDATA")); appData != "" {
			return filepath.Join(appData, "Code", "User")
		}
	}
	return filepath.Join(home, ".config", "Code", "User")
}

// cursorUserDir Cursor 的 User 目录
func cursorUserDir(home string) string {
	switch runtime.GOOS {
	case "darwin":
		return filepath.Join(home, "Library", "Application Support", "Cursor", "User")
	case "windows":
		if appData := strings.TrimSpace(os.Getenv("APPDATA")); appData != "" {
			return filepath.Join(appData, "Cursor", "User")
		}
	}
	return filepath.Join(home, ".config", "Cursor", "User")
}

// claudeDesktopConfig Claude 桌面版的 MCP 配置
func claudeDesktopConfig(home string) string {
	switch runtime.GOOS {
	case "darwin":
		return filepath.Join(home, "Library", "Application Support", "Claude", "claude_desktop_config.json")
	case "windows":
		if appData := strings.TrimSpace(os.Getenv("APPDATA")); appData != "" {
			return filepath.Join(appData, "Claude", "claude_desktop_config.json")
		}
	}
	return filepath.Join(home, ".config", "Claude", "claude_desktop_config.json")
}

// depthOf 相对 root 的目录深度
func depthOf(root, path string) int {
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == "." {
		return 0
	}
	return strings.Count(rel, string(os.PathSeparator)) + 1
}

// truncateRunes 按字符截断，避免把超长描述铺满终端
func truncateRunes(text string, max int) string {
	runes := []rune(text)
	if len(runes) <= max {
		return text
	}
	return string(runes[:max]) + "…"
}

// describeTitle 用技能名拼一个展示标题
func describeTitle(name string) string {
	name = strings.TrimSpace(name)
	if name == "" {
		return "导入的技能"
	}
	return "导入：" + name
}
