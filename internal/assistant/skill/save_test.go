/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 16:10:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 16:10:00
 * @FilePath: \go-stress\assistant\skill\save_test.go
 * @Description: 自建技能落盘测试：写入、热加载、按触发词命中、同名保护
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package skill

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSaveCustomSkillAndMatch(t *testing.T) {
	dir := t.TempDir()
	item := New(
		"jira-sync",
		"Jira 缺陷同步",
		"把 Jira 缺陷同步成压测用例",
		[]string{"browser_open", "stress_save_config"},
		[]string{"jira", "缺陷同步"},
		"1. 打开看板确认缺陷列表\n2. 按接口分组生成用例\n",
	)

	path, err := Save(dir, item, false)
	require.NoError(t, err)
	assert.Contains(t, path, "jira-sync.yaml")

	// 重新建注册表即可读到：注册表按 mtime 热加载，不需要重启
	registry := NewRegistry(dir)
	items, loadErrors := registry.List()
	assert.Empty(t, loadErrors)

	names := make([]string, 0, len(items))
	for _, skill := range items {
		names = append(names, skill.Name)
	}
	assert.Contains(t, names, "jira-sync")
	assert.Contains(t, names, "browser", "内置技能仍应保留")

	matched, ok := registry.Match("帮我把 jira 的缺陷同步一下")
	require.True(t, ok)
	assert.Equal(t, "jira-sync", matched.Name)
	assert.Contains(t, matched.PromptBlock(), "打开看板确认缺陷列表")
	assert.Equal(t, []string{"jira", "缺陷同步"}, matched.Triggers)
}

func TestSaveCustomSkillProtectsExisting(t *testing.T) {
	dir := t.TempDir()
	item := New("weekly-report", "周报", "汇总周报", nil, []string{"周报"}, "按周汇总")

	_, err := Save(dir, item, false)
	require.NoError(t, err)

	// 同名不覆盖时应该拒绝
	_, err = Save(dir, item, false)
	require.Error(t, err)

	// 允许覆盖时写成功
	_, err = Save(dir, New("weekly-report", "周报", "汇总周报", nil, []string{"周报", "每周"}, "按周汇总"), true)
	require.NoError(t, err)

	registry := NewRegistry(dir)
	matched, ok := registry.Match("每周的周报呢")
	require.True(t, ok)
	assert.Equal(t, "weekly-report", matched.Name)
}

func TestSaveRejectsBadName(t *testing.T) {
	dir := t.TempDir()
	_, err := Save(dir, New("Bad Name", "", "", nil, nil, "规则"), false)
	require.Error(t, err)
}
