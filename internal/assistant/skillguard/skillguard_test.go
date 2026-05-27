/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\assistant\skillguard\skillguard_test.go
 * @Description: 技能包安全校验测试：来源协议与凭据、路径越界、体积上限与确定性摘要
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package skillguard

import (
	"fmt"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestValidateSource(t *testing.T) {
	valid := []string{
		"https://example.com/skills/demo.tar.gz",
		"https://example.com/skills/demo?version=1",
		"/tmp/skills/demo",
		"./skills/demo",
		"skills/demo",
	}
	for _, source := range valid {
		t.Run("valid_"+source, func(t *testing.T) {
			assert.NoError(t, ValidateSource(source))
		})
	}

	invalid := []string{
		"",
		"   ",
		"http://example.com/skill.zip",
		"file:///etc/passwd",
		"ftp://example.com/skill.zip",
		"https://user:pass@example.com/skill.zip",
		"https://user@example.com/skill.zip",
		"../secret/skill",
		"/tmp/../etc/passwd",
		"https://example.com/skills/../secret",
		"skills/\n../escape",
	}
	for _, source := range invalid {
		t.Run("invalid_"+strings.ReplaceAll(source, "/", "_"), func(t *testing.T) {
			assert.Error(t, ValidateSource(source), "应拒绝来源: %q", source)
		})
	}
}

func TestValidatePackageRootSkill(t *testing.T) {
	files := map[string][]byte{
		"SKILL.md":         []byte("---\nname: demo-skill\ntitle: 演示\n---\n正文"),
		"docs/guide.md":    []byte("指南"),
		"scripts/check.sh": []byte("echo ok"),
	}
	manifest, err := ValidatePackage(files)
	require.NoError(t, err)
	assert.Equal(t, "demo-skill", manifest.Name)
	assert.Equal(t, 3, manifest.FileCount)
	assert.Equal(t, len(files["SKILL.md"])+len(files["docs/guide.md"])+len(files["scripts/check.sh"]), manifest.TotalBytes)
	assert.Len(t, manifest.Digest, 64)
	assert.Empty(t, manifest.Warnings)

	// map 遍历顺序不影响摘要
	reordered := map[string][]byte{
		"scripts/check.sh": files["scripts/check.sh"],
		"SKILL.md":         files["SKILL.md"],
		"docs/guide.md":    files["docs/guide.md"],
	}
	second, err := ValidatePackage(reordered)
	require.NoError(t, err)
	assert.Equal(t, manifest.Digest, second.Digest)

	// 内容变化会改变摘要
	files["docs/guide.md"] = []byte("新指南")
	changed, err := ValidatePackage(files)
	require.NoError(t, err)
	assert.NotEqual(t, manifest.Digest, changed.Digest)
}

func TestValidatePackageNestedSkillAndCaseInsensitive(t *testing.T) {
	manifest, err := ValidatePackage(map[string][]byte{
		"api-review/SKILL.md": []byte("逐条检查断言"),
		"api-review/ref.md":   []byte("参考"),
	})
	require.NoError(t, err)
	assert.Equal(t, "api-review", manifest.Name)
	assert.Empty(t, manifest.Warnings)

	manifest, err = ValidatePackage(map[string][]byte{
		"api-review/Skill.MD": []byte("逐条检查断言"),
	})
	require.NoError(t, err)
	assert.Equal(t, "api-review", manifest.Name)
	require.Len(t, manifest.Warnings, 1)
	assert.Contains(t, manifest.Warnings[0], "大小写")

	// 多个顶层目录给出提示但不影响校验
	manifest, err = ValidatePackage(map[string][]byte{
		"api-review/SKILL.md": []byte("正文"),
		"other/notes.md":      []byte("备注"),
	})
	require.NoError(t, err)
	assert.NotEmpty(t, manifest.Warnings)
}

func TestValidatePackageRejectsInvalidPathsAndMissingSkill(t *testing.T) {
	cases := []struct {
		name  string
		files map[string][]byte
		want  string
	}{
		{name: "empty", files: nil, want: "为空"},
		{name: "missing skill", files: map[string][]byte{"README.md": []byte("x")}, want: "SKILL.md"},
		{name: "too deep skill", files: map[string][]byte{"a/b/SKILL.md": []byte("x")}, want: "SKILL.md"},
		{name: "absolute", files: map[string][]byte{"/SKILL.md": []byte("x")}, want: "绝对路径"},
		{name: "windows absolute", files: map[string][]byte{`C:\skill\SKILL.md`: []byte("x")}, want: "绝对路径"},
		{name: "traversal", files: map[string][]byte{"../SKILL.md": []byte("x")}, want: "穿越"},
		{name: "nested traversal", files: map[string][]byte{"pkg/../../SKILL.md": []byte("x")}, want: "穿越"},
		{name: "duplicate normalized", files: map[string][]byte{
			"pkg/SKILL.md":   []byte("x"),
			"pkg/./SKILL.md": []byte("y"),
		}, want: "重复路径"},
	}
	for _, item := range cases {
		t.Run(item.name, func(t *testing.T) {
			_, err := ValidatePackage(item.files)
			require.Error(t, err)
			assert.Contains(t, err.Error(), item.want)
		})
	}
}

func TestValidatePackageEnforcesLimits(t *testing.T) {
	many := make(map[string][]byte, MaxPackageFiles+1)
	many["SKILL.md"] = []byte("x")
	for index := 0; index < MaxPackageFiles; index++ {
		many[fmt.Sprintf("assets/file-%d.txt", index)] = []byte("x")
	}
	_, err := ValidatePackage(many)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "文件数")

	large := map[string][]byte{
		"SKILL.md": []byte("x"),
		"big.bin":  make([]byte, MaxPackageBytes),
	}
	_, err = ValidatePackage(large)
	require.Error(t, err)
	assert.Contains(t, err.Error(), "总大小")
}
