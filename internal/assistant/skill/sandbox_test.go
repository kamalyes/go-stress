/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\assistant\skill\sandbox_test.go
 * @Description: 技能沙箱测试：路径白名单与软链逃逸、命令白名单、网络限制、输出截断与导入
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package skill

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSandboxPathAllowlist(t *testing.T) {
	base := t.TempDir()
	workspace := filepath.Join(base, "workspace")
	require.NoError(t, os.MkdirAll(workspace, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(workspace, "ok.txt"), []byte("x"), 0o600))
	outside := filepath.Join(base, "secret.txt")
	require.NoError(t, os.WriteFile(outside, []byte("secret"), 0o600))

	sandbox := DefaultSandbox()
	assert.NoError(t, sandbox.CheckPath("ok.txt", workspace))
	assert.NoError(t, sandbox.CheckPath(filepath.Join(workspace, "sub", "new.txt"), workspace))

	err := sandbox.CheckPath(outside, workspace)
	require.Error(t, err)
	assert.True(t, errors.Is(err, ErrSandboxViolation))
	assert.Contains(t, err.Error(), "path")

	err = sandbox.CheckPath("../secret.txt", workspace)
	require.Error(t, err)
	assert.True(t, errors.Is(err, ErrSandboxViolation))

	// 软链逃逸：工作区内的软链指向外部文件也必须被拒绝
	link := filepath.Join(workspace, "escape.txt")
	require.NoError(t, os.Symlink(outside, link))
	err = sandbox.CheckPath(link, workspace)
	require.Error(t, err)
	assert.True(t, errors.Is(err, ErrSandboxViolation))
}

func TestSandboxCommandAllowlist(t *testing.T) {
	empty := DefaultSandbox()
	err := empty.CheckCommand("ls -la")
	require.Error(t, err)
	assert.True(t, errors.Is(err, ErrSandboxViolation))

	sandbox := &Sandbox{Commands: []string{"ls", "cat", "grep"}}
	assert.NoError(t, sandbox.CheckCommand("ls -la"))
	assert.NoError(t, sandbox.CheckCommand("cat a.txt | grep x"))
	assert.NoError(t, sandbox.CheckCommand("FOO=1 ls"))

	err = sandbox.CheckCommand("ls && rm -rf /")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "rm")
	err = sandbox.CheckCommand("cat a.txt; curl http://x")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "curl")
	err = sandbox.CheckCommand("")
	require.Error(t, err)
}

func TestSandboxNetworkPolicy(t *testing.T) {
	deny := DefaultSandbox()
	args, _ := json.Marshal(map[string]any{"url": "https://api.example.com/x"})
	err := deny.CheckToolCall("browser_open", args, t.TempDir())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "network")

	allowed := &Sandbox{AllowNetwork: true, AllowedHosts: []string{"example.com"}}
	assert.NoError(t, allowed.CheckNetwork("https://api.example.com/x"))
	err = allowed.CheckNetwork("https://evil.com/x")
	require.Error(t, err)
	assert.Contains(t, err.Error(), "evil.com")

	// 非网络工具带 url 参数也要校验；文件工具带路径要校验
	assert.NoError(t, allowed.CheckToolCall("browser_open", args, t.TempDir()))
	pathArgs, _ := json.Marshal(map[string]any{"path": "../../etc/passwd"})
	err = allowed.CheckToolCall("workspace_read", pathArgs, t.TempDir())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "path")
}

func TestSandboxWriteLimitAndOutputTruncate(t *testing.T) {
	sandbox := &Sandbox{MaxFileBytes: 10, MaxOutputBytes: 8}
	args, _ := json.Marshal(map[string]any{"path": "a.txt", "content": strings.Repeat("x", 20)})
	err := sandbox.CheckToolCall("workspace_write", args, t.TempDir())
	require.Error(t, err)
	assert.Contains(t, err.Error(), "output")

	assert.Equal(t, "short", sandbox.TruncateOutput("short"))
	truncated := sandbox.TruncateOutput(strings.Repeat("y", 30))
	assert.Contains(t, truncated, "已截断")
	assert.Less(t, len(truncated), 80)
}

func TestImportDirFlattensNestedPackages(t *testing.T) {
	source := t.TempDir()
	target := filepath.Join(t.TempDir(), "skills")

	// 嵌套 SKILL.md（带 frontmatter）
	require.NoError(t, os.MkdirAll(filepath.Join(source, "nested", "api-review"), 0o755))
	md := "---\nname: api-review\ntitle: 接口评审\ndescription: 检查接口用例覆盖\ntriggers: [评审]\n---\n\n# 接口评审\n逐条检查断言与依赖链\n"
	require.NoError(t, os.WriteFile(filepath.Join(source, "nested", "api-review", "SKILL.md"), []byte(md), 0o600))

	// 嵌套 YAML 技能
	require.NoError(t, os.MkdirAll(filepath.Join(source, "yaml-pack"), 0o755))
	yamlContent := "name: report-polish\ntitle: 报告润色\ndescription: 把结论写成人话\ninstructions: 先结论后依据\n"
	require.NoError(t, os.WriteFile(filepath.Join(source, "yaml-pack", "report.yaml"), []byte(yamlContent), 0o600))

	// 元数据与不支持的文件
	require.NoError(t, os.WriteFile(filepath.Join(source, "_meta.yaml"), []byte("category: skills\n"), 0o600))
	require.NoError(t, os.WriteFile(filepath.Join(source, "notes.txt"), []byte("ignore"), 0o600))

	result, err := ImportDir(source, target, false)
	require.NoError(t, err)
	assert.ElementsMatch(t, []string{"api-review", "report-polish"}, result.Imported)
	assert.Empty(t, result.Errors)
	assert.Len(t, result.Skipped, 2)

	// 导入的技能平铺落盘并带默认沙箱
	registry := NewRegistry(target)
	item, ok := registry.Find("api-review")
	require.True(t, ok)
	assert.Equal(t, "接口评审", item.Title)
	require.NotNil(t, item.Sandbox)
	assert.False(t, item.Sandbox.AllowNetwork)
	assert.Equal(t, []string{"."}, item.Sandbox.Paths)

	// 重复导入不覆盖
	second, err := ImportDir(source, target, false)
	require.NoError(t, err)
	assert.Empty(t, second.Imported)
	assert.NotEmpty(t, second.Skipped)

	overwrite, err := ImportDir(source, target, true)
	require.NoError(t, err)
	assert.Len(t, overwrite.Imported, 2)
}

func TestImportFilesRejectsTraversal(t *testing.T) {
	target := filepath.Join(t.TempDir(), "skills")
	result, err := ImportFiles(map[string]string{
		"api-check/SKILL.md": "---\nname: api-check\ndescription: 检查接口\n---\n正文规则",
	}, target, false)
	require.NoError(t, err)
	assert.Equal(t, []string{"api-check"}, result.Imported)

	_, err = ImportFiles(map[string]string{"../escape/SKILL.md": "x"}, target, false)
	require.ErrorContains(t, err, "非法文件路径")

	_, err = ImportFiles(nil, target, false)
	require.ErrorContains(t, err, "没有可导入")
}
