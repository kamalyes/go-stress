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
