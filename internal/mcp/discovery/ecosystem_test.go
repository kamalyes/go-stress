/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 16:50:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 10:00:00
 * @FilePath: \go-stress\mcp\ecosystem_test.go
 * @Description: 生态检索与导入测试：解析多厂商技能文件、扫描本地目录、解析 MCP 配置、导入落盘
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package discovery

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/kamalyes/go-stress/internal/mcp/core"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParseSkillDocument(t *testing.T) {
	content := "---\nname: pdf-fill\ndescription: 填充 PDF 表单\n---\n\n第一步：读表单\n第二步：回填\n"
	name, description, instructions := parseSkillDocument(content)
	assert.Equal(t, "pdf-fill", name)
	assert.Equal(t, "填充 PDF 表单", description)
	assert.Contains(t, instructions, "第一步：读表单")
}

func TestParseSkillDocumentFallsBackToYAML(t *testing.T) {
	content := "name: weekly-report\ntitle: 周报\ndescription: 汇总周报\ninstructions: 按周汇总\n"
	name, description, instructions := parseSkillDocument(content)
	assert.Equal(t, "weekly-report", name)
	assert.Equal(t, "汇总周报", description)
	assert.Equal(t, "按周汇总", instructions)
}

// TestParseSkillDocumentInfersDescription 无 frontmatter 的 prompt / rule 用首行当描述
func TestParseSkillDocumentInfersDescription(t *testing.T) {
	_, description, instructions := parseSkillDocument("# 代码评审\n\n先看错误处理\n")
	assert.Equal(t, "代码评审", description)
	assert.Contains(t, instructions, "先看错误处理")
}

// TestScanSkillRootFiltersByKeyword 技能根目录按关键词过滤，并识别多种文件形态
func TestScanSkillRootFiltersByKeyword(t *testing.T) {
	root := t.TempDir()
	writeFile := func(relative, body string) {
		path := filepath.Join(root, relative)
		require.NoError(t, os.MkdirAll(filepath.Dir(path), 0o755))
		require.NoError(t, os.WriteFile(path, []byte(body), 0o644))
	}
	writeFile("jira-sync/SKILL.md", "---\nname: jira-sync\ndescription: 同步 Jira 缺陷\n---\n\n规则正文\n")
	writeFile("pdf-tools/SKILL.md", "---\nname: pdf-tools\ndescription: 处理 PDF 表单\n---\n\n规则正文\n")
	writeFile("review.prompt.md", "---\ndescription: 代码评审\n---\n\n检查错误处理\n")
	writeFile("README.md", "# 目录说明\n")

	all := scanSkillRoot(root, "claude", "", 10)
	assert.Len(t, all, 3)

	matched := scanSkillRoot(root, "claude", "jira", 10)
	require.Len(t, matched, 1)
	assert.Equal(t, "jira-sync", matched[0].Name)
	assert.Equal(t, "claude", matched[0].Source)
	assert.Equal(t, "skill", matched[0].Kind)
	assert.Equal(t, filepath.Join(root, "jira-sync", "SKILL.md"), matched[0].Path)
}

// TestScanMCPConfigParsesServers 客户端 MCP 配置能解析出 server 名称与启动方式
func TestScanMCPConfigParsesServers(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mcp.json")
	require.NoError(t, os.WriteFile(path, []byte(`{
		"mcpServers": {"jira": {"command": "npx", "args": ["-y", "jira-mcp"]}},
		"servers": {"browser": {"type": "http", "url": "http://localhost:8080/mcp"}}
	}`), 0o644))

	items := scanMCPConfig(path, "cursor", "", 10)
	require.Len(t, items, 2)
	assert.Equal(t, "browser", items[0].Name)
	assert.Contains(t, items[0].Description, "http://localhost:8080/mcp")
	assert.Equal(t, "mcp", items[0].Kind)

	matched := scanMCPConfig(path, "cursor", "jira", 10)
	require.Len(t, matched, 1)
	assert.Contains(t, matched[0].Description, "jira-mcp")
}

// TestParseCodexMCPConfig 只列出 config.toml 里的 mcp_servers 段
func TestParseCodexMCPConfig(t *testing.T) {
	content := "model = \"gpt-5\"\n\n[mcp_servers.fetch]\ncommand = \"uvx\"\n\n[mcp_servers.\"chrome-devtools\"]\ncommand = \"npx\"\n"
	entries := parseCodexMCPConfig(content)
	require.Len(t, entries, 2)
	assert.Contains(t, entries, "fetch")
	assert.Contains(t, entries, "chrome-devtools")
}

// TestScanEcosystemSourceDedupes 同名技能在多份配置里只保留一条
func TestScanEcosystemSourceDedupes(t *testing.T) {
	root := t.TempDir()
	config := filepath.Join(t.TempDir(), "mcp.json")
	require.NoError(t, os.WriteFile(config, []byte(`{"mcpServers":{"jira":{"command":"npx"}}}`), 0o644))
	require.NoError(t, os.MkdirAll(filepath.Join(root, "jira"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "jira", "SKILL.md"),
		[]byte("---\nname: jira\ndescription: Jira 技能\n---\n正文\n"), 0o644))

	items := scanEcosystemSource(ecoSource{
		name:       "claude",
		skillRoots: []string{root},
		mcpConfigs: []string{config, config},
	}, "", 10)
	assert.Len(t, items, 2, "技能与 MCP 同名时各保留一条")
}

// TestSearchEcosystemLocalOnly 关键词为空时不上远程，只退到本地扫描
func TestSearchEcosystemLocalOnly(t *testing.T) {
	report := SearchEcosystem(EcosystemQuery{Query: "", Sources: []string{"mcp"}, Limit: 3})
	assert.Empty(t, report.Query)
	assert.Contains(t, report.Notes, "关键词为空，跳过 MCP Registry 远程检索")
}

func TestSkillImportWritesSkillFile(t *testing.T) {
	skillsDir := t.TempDir()
	t.Setenv("GO_STRESS_SKILLS_DIR", skillsDir)

	source := filepath.Join(t.TempDir(), "SKILL.md")
	require.NoError(t, os.WriteFile(source, []byte(
		"---\nname: jira-sync\ndescription: 同步 Jira 缺陷\n---\n\n1. 打开看板\n2. 拉缺陷\n"), 0o644))

	registry := core.NewRegistry("test", "", "")
	Register(registry)
	tool, ok := registry.Get("skill_import")
	require.True(t, ok, "skill_import 应已注册")

	// 用 json.Marshal 拼参数：Windows 路径带反斜杠，手工拼接会变成非法转义
	args, err := json.Marshal(map[string]any{
		"path":     source,
		"triggers": []string{"jira", "缺陷同步"},
	})
	require.NoError(t, err)

	raw, err := tool.Call(context.Background(), json.RawMessage(args))
	require.NoError(t, err)

	result, isResult := raw.(SkillImportResult)
	require.True(t, isResult)
	assert.True(t, result.OK, result.Error)
	assert.Equal(t, "jira-sync", result.Name)

	// 落到技能目录，下一次注册表加载就能命中
	_, statErr := os.Stat(filepath.Join(skillsDir, "jira-sync.yaml"))
	require.NoError(t, statErr)
}
