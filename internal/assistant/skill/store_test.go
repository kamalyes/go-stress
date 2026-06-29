/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 13:55:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 13:55:00
 * @FilePath: \go-stress\assistant\skill\store_test.go
 * @Description: 技能注册表测试：内置兜底、YAML 覆盖、非法文件隔离、热加载
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package skill

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func write(t *testing.T, dir, name, body string) {
	t.Helper()
	require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600))
}

func TestRegistryFallsBackToBuiltin(t *testing.T) {
	// 目录不存在时只用内置技能，不能报错
	registry := NewRegistry(filepath.Join(t.TempDir(), "not-exist"))
	skills, loadErrors := registry.List()
	assert.Empty(t, loadErrors)
	assert.NotEmpty(t, skills)

	builtin, ok := registry.Find("/service-test")
	assert.True(t, ok)
	assert.Equal(t, "服务压测", builtin.Title)
	assert.NotEmpty(t, builtin.PromptBlock())
}

func TestRegistryLoadsAndOverrides(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "custom.yaml", `name: tenant-isolation
title: 多租户隔离压测
description: 按租户拆任务
tools: [stress_run]
instructions: |
  1. 先确认租户数据量级
  2. 不同租户拆独立任务
`)
	// 同名覆盖内置
	write(t, dir, "override.yml", `name: service-test
title: 覆盖后的服务压测
instructions: 覆盖规则
`)
	// 非法：名字里有空格，无法作为斜杠命令
	write(t, dir, "bad.yaml", "name: bad name\ninstructions: x\n")

	registry := NewRegistry(dir)
	skills, loadErrors := registry.List()

	require.Len(t, loadErrors, 1)
	assert.Equal(t, "bad.yaml", loadErrors[0].File)

	titles := make(map[string]string, len(skills))
	for _, item := range skills {
		titles[item.Name] = item.Title
	}
	assert.Equal(t, "多租户隔离压测", titles["tenant-isolation"])
	assert.Equal(t, "覆盖后的服务压测", titles["service-test"])
	// 内置的其它技能仍在
	assert.Equal(t, "结果归因", titles["report"])

	custom, ok := registry.Find("tenant-isolation")
	assert.True(t, ok)
	assert.Contains(t, custom.PromptBlock(), "当前技能：多租户隔离压测")
}

func TestRegistryReloadsOnChange(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "a.yaml", "name: first\ntitle: 第一版\ninstructions: 规则一\n")

	registry := NewRegistry(dir)
	_, ok := registry.Find("first")
	require.True(t, ok)

	// 改写文件后应重新解析（目录指纹变化）
	write(t, dir, "a.yaml", "name: first\ntitle: 第二版\ninstructions: 规则二\n")
	// Windows 文件修改时间精度较粗，连续写入可能落到同一时间戳，显式推进 mtime 避免伪失败
	future := time.Now().Add(2 * time.Second)
	require.NoError(t, os.Chtimes(filepath.Join(dir, "a.yaml"), future, future))
	updated, ok := registry.Find("first")
	require.True(t, ok)
	assert.Equal(t, "第二版", updated.Title)

	// 删除文件后该技能消失
	require.NoError(t, os.Remove(filepath.Join(dir, "a.yaml")))
	_, ok = registry.Find("first")
	assert.False(t, ok)
}
