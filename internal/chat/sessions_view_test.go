/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 11:20:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 11:20:00
 * @FilePath: \go-stress\chat\sessions_view_test.go
 * @Description: 会话标签栏测试：时间分组、树形兜底、标签宽度与鼠标命中范围、生态检索分组
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package chat

import (
	"bytes"
	"testing"
	"time"

	"github.com/kamalyes/go-stress/internal/assistant/session"
	"github.com/kamalyes/go-stress/internal/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestGroupSessionsBuckets 会话按更新时间落进 今天/昨天/本周/更早
func TestGroupSessionsBuckets(t *testing.T) {
	now := time.Date(2026, 12, 13, 15, 0, 0, 0, time.Local)
	metas := []session.Meta{
		{ID: "a", Title: "今天", UpdatedAt: now.Add(-time.Hour)},
		{ID: "b", Title: "昨天", UpdatedAt: now.AddDate(0, 0, -1)},
		{ID: "c", Title: "本周", UpdatedAt: now.AddDate(0, 0, -3)},
		{ID: "d", Title: "更早", UpdatedAt: now.AddDate(0, 0, -30)},
	}

	groups := groupSessions(metas, now)
	require.Len(t, groups, 4)
	assert.Equal(t, "今天", groups[0].Label)
	assert.Equal(t, "b", groups[1].Metas[0].ID)
	assert.Equal(t, "c", groups[2].Metas[0].ID)
	assert.Equal(t, "d", groups[3].Metas[0].ID)
}

// TestPrintSessionTreeNumbers 非交互终端用树形列表，编号与 /open 序号一致
func TestPrintSessionTreeNumbers(t *testing.T) {
	now := time.Now()
	var out bytes.Buffer
	r := &repl{out: &out, theme: newTheme(false), sessionID: "second"}

	r.printSessionTree([]session.Meta{
		{ID: "first", Title: "写登录压测", Turns: 4, UpdatedAt: now},
		{ID: "second", Title: "分析报告", Turns: 2, UpdatedAt: now},
	})

	text := out.String()
	assert.Contains(t, text, "历史会话")
	assert.Contains(t, text, "今天")
	assert.Contains(t, text, "├─")
	assert.Contains(t, text, "└─")
	assert.Contains(t, text, "●")
	assert.Contains(t, text, "1)")
	assert.Contains(t, text, "2)")
	assert.Contains(t, text, "写登录压测")
	assert.Contains(t, text, "/rm 序号 删除")
}

// TestRenderTabBarSpans 标签栏编号连续，鼠标命中范围与列宽对齐
func TestRenderTabBarSpans(t *testing.T) {
	metas := []session.Meta{
		{ID: "a", Title: "写登录压测"},
		{ID: "b", Title: "分析报告"},
		{ID: "c", Title: "HAR 导入"},
	}
	bar, spans := renderTabBar(newTheme(false), metas, 1, "b", 100)

	require.Len(t, spans, 3)
	assert.Contains(t, bar, "1 ")
	assert.Contains(t, bar, "2 ")
	assert.Contains(t, bar, "3 ")
	assert.Contains(t, bar, "●")
	for index := 1; index < len(spans); index++ {
		assert.Greater(t, spans[index].Start, spans[index-1].Start, "命中范围必须递增")
	}
	// 选中项与相邻标签之间有空隙列也被记录，点击不会串位
	assert.Equal(t, 0, spans[0].Index)
	assert.Equal(t, 2, spans[2].Index)
}

// TestRenderTabBarKeepsSelectedVisible 窄终端里围绕选中项开窗，选中项不会跑出屏幕
func TestRenderTabBarKeepsSelectedVisible(t *testing.T) {
	metas := make([]session.Meta, 0, 12)
	for index := 0; index < 12; index++ {
		metas = append(metas, session.Meta{ID: string(rune('a' + index)), Title: "会话标题比较长"})
	}
	bar, spans := renderTabBar(newTheme(false), metas, 9, "", 50)

	found := false
	for _, span := range spans {
		if span.Index == 9 {
			found = true
		}
	}
	assert.True(t, found, "选中标签必须在可见窗口内")
	assert.Contains(t, bar, "‹")
}

// TestEcosystemRowsGroups 检索结果按来源分组，过滤后只剩命中的行
func TestEcosystemRowsGroups(t *testing.T) {
	report := mcp.EcosystemReport{
		Query: "jira",
		Items: []mcp.EcosystemItem{
			{Kind: "mcp", Source: "mcp-registry", Name: "jira-mcp"},
			{Kind: "skill", Source: "claude", Name: "jira-sync", Description: "同步 Jira 缺陷"},
		},
	}

	rows := ecosystemRows(report, "")
	require.Len(t, rows, 4)
	assert.Equal(t, "mcp-registry · 1", rows[0].Header)
	assert.Equal(t, "claude · 1", rows[2].Header)

	filtered := ecosystemRows(report, "同步")
	require.Len(t, filtered, 2)
	assert.Equal(t, "claude · 1", filtered[0].Header)
	assert.Equal(t, "jira-sync", filtered[1].Item.Name)
}

// TestMoveSelectableRowSkipsHeaders 上下移动必须跳过分组标题
func TestMoveSelectableRowSkipsHeaders(t *testing.T) {
	rows := []ecoRow{
		{Header: "claude · 1"},
		{Index: 0},
		{Header: "trae · 1"},
		{Index: 1},
	}
	assert.Equal(t, 1, firstSelectableRow(rows))
	assert.Equal(t, 3, lastSelectableRow(rows))
	assert.Equal(t, 3, moveSelectableRow(rows, 1, 1))
	assert.Equal(t, 3, moveSelectableRow(rows, 1, -1), "到头后循环到最后一个可选项")
	assert.Equal(t, -1, firstSelectableRow([]ecoRow{{Header: "空"}}))
}

// TestClipWidthCJK 中文按两列计算，标题不会被截出半个字
func TestClipWidthCJK(t *testing.T) {
	assert.Equal(t, 10, textWidth("写登录压测"))
	assert.Equal(t, "写登录…", clipWidth("写登录压测用例", 7))
	assert.Equal(t, "abc", clipWidth("abc", 10))
}
