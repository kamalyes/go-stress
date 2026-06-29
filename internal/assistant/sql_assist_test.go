/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-17 12:10:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-17 12:10:00
 * @FilePath: \go-stress\assistant\sql_assist_test.go
 * @Description: AI SQL 助手测试：围栏解析与提示词拼装
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"context"
	"strings"
	"testing"

	"github.com/kamalyes/go-stress/internal/assistant/session"
	"github.com/kamalyes/go-stress/internal/assistant/skill"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestExtractSQLFromFence(t *testing.T) {
	raw := "先查出最近失败的记录：\n```sql\nSELECT * FROM t WHERE ok = 0;\n```\n注意只读，不会改数据"
	sqlText, explanation := extractSQL(raw)
	assert.Equal(t, "SELECT * FROM t WHERE ok = 0;", sqlText)
	assert.Contains(t, explanation, "最近失败")
	assert.Contains(t, explanation, "只读")
}

func TestExtractSQLWithoutFence(t *testing.T) {
	sqlText, explanation := extractSQL("  SELECT 1;  ")
	assert.Equal(t, "SELECT 1;", sqlText)
	assert.Empty(t, explanation)
}

func TestBuildSQLAssistMessages(t *testing.T) {
	messages := buildSQLAssistMessages(SQLAssistInput{
		Dialect:    "postgres",
		Tables:     []string{"public.leases", " ", "public.jobs"},
		CurrentSQL: "SELECT 1",
	}, "看看谁占着租约")

	require.Len(t, messages, 2)
	system := messages[0].String()
	user := messages[1].String()
	assert.Contains(t, system, "postgres")
	assert.Contains(t, system, "public.leases")
	assert.Contains(t, system, "public.jobs")
	assert.NotContains(t, system, "\n \n")
	assert.Contains(t, user, "看看谁占着租约")
	assert.Contains(t, user, "SELECT 1")
}

func TestBuildSQLAssistMessagesDefaultsDialect(t *testing.T) {
	messages := buildSQLAssistMessages(SQLAssistInput{}, "查一下")
	require.Len(t, messages, 2)
	assert.True(t, strings.Contains(messages[0].String(), "mysql"))
}

func TestNormalizeSQLAssistMode(t *testing.T) {
	if got := normalizeSQLAssistMode("EXPLAIN"); got != sqlAssistModeExplain {
		t.Fatalf("explain 归一化失败: %s", got)
	}
	if got := normalizeSQLAssistMode("optimize"); got != sqlAssistModeOptimize {
		t.Fatalf("optimize 归一化失败: %s", got)
	}
	if got := normalizeSQLAssistMode("unknown"); got != sqlAssistModeGenerate {
		t.Fatalf("未知模式应回落 generate: %s", got)
	}
}

func TestBuildSQLAssistExplainMessages(t *testing.T) {
	messages := buildSQLAssistMessagesWithMode(SQLAssistInput{CurrentSQL: "SELECT 1"}, "", sqlAssistModeExplain)
	require.Len(t, messages, 2)
	if !strings.Contains(messages[0].String(), "解释") {
		t.Fatalf("解释模式提示词不对: %s", messages[0].String())
	}
	if !strings.Contains(messages[1].String(), "SELECT 1") {
		t.Fatalf("缺少待解释的 SQL: %s", messages[1].String())
	}
}

func TestSQLSkillsBuiltin(t *testing.T) {
	count := 0
	for _, item := range skill.Builtin() {
		if item.Kind != "sql" {
			continue
		}
		count++
		assert.NotEmpty(t, item.Mode, item.Name)
		assert.NotEmpty(t, item.Description, item.Name)
	}
	assert.GreaterOrEqual(t, count, 18, "内置 SQL 技能数量太少")

	matched, ok := skill.MatchBuiltin("这条 SQL 的执行计划怎么读")
	require.True(t, ok)
	assert.Equal(t, "sql-explain", matched.Name)
}

func TestSQLSkillBlock(t *testing.T) {
	service := &Service{skills: skill.NewRegistry(t.TempDir())}
	block := service.sqlSkillBlock("sql-index")
	assert.Contains(t, block, "当前技能")
	assert.Contains(t, block, "索引")
	assert.Empty(t, service.sqlSkillBlock("not-exists"))
}

func TestSQLSessionHistoryAndAppend(t *testing.T) {
	store := session.NewStore(t.TempDir())
	created, err := store.Create("")
	require.NoError(t, err)
	_, err = store.Append(created.ID,
		session.Turn{Role: "user", Content: "帮我看看 leases 表"},
		session.Turn{Role: "assistant", Content: "SELECT * FROM leases;"},
	)
	require.NoError(t, err)

	service := &Service{sessions: store}
	history := service.sqlSessionHistory(created.ID)
	require.Len(t, history, 2)
	assert.Contains(t, history[0].String(), "leases")
	assert.Contains(t, history[1].String(), "SELECT")

	service.appendSQLSession(SQLAssistInput{SessionID: created.ID, DataSource: "e2e-postgres"}, "统计租约", "SELECT count(*) FROM leases;")
	saved, err := store.Get(created.ID)
	require.NoError(t, err)
	require.Len(t, saved.Turns, 4)
	assert.Contains(t, saved.Turns[2].Content, "SQL 工作台 · e2e-postgres")
	assert.Contains(t, saved.Turns[3].Content, "count(*)")
}

func TestEnrichSQLAssistMessages(t *testing.T) {
	store := session.NewStore(t.TempDir())
	created, err := store.Create("")
	require.NoError(t, err)
	_, err = store.Append(created.ID, session.Turn{Role: "user", Content: "上一轮问了租约"})
	require.NoError(t, err)

	service := &Service{sessions: store, skills: skill.NewRegistry(t.TempDir())}
	messages := service.enrichSQLAssistMessages(
		context.Background(),
		SQLAssistInput{SessionID: created.ID, Skill: "sql-index"},
		buildSQLAssistMessages(SQLAssistInput{Dialect: "postgres"}, "眼下这题"),
	)
	require.Len(t, messages, 3)
	assert.Contains(t, messages[0].String(), "当前技能")
	assert.Contains(t, messages[1].String(), "租约")
	assert.Contains(t, messages[2].String(), "眼下这题")
}

func TestClearSQLMemory(t *testing.T) {
	store := session.NewStore(t.TempDir())
	created, err := store.Create("混合会话")
	require.NoError(t, err)
	_, err = store.Append(created.ID,
		session.Turn{Role: "user", Content: "普通提问"},
		session.Turn{Role: "assistant", Content: "普通回答"},
		session.Turn{Role: "user", Content: "【SQL 工作台 · e2e】统计租约"},
		session.Turn{Role: "assistant", Content: "SELECT 1;"},
		session.Turn{Role: "user", Content: "【SQL 工作台】再查一次"},
		session.Turn{Role: "assistant", Content: "SELECT 2;"},
		session.Turn{Role: "user", Content: "继续聊"},
	)
	require.NoError(t, err)

	service := &Service{sessions: store}
	removed, err := service.ClearSQLMemory(created.ID)
	require.NoError(t, err)
	assert.Equal(t, 4, removed, "两条 SQL 提问与其助手回复都应被清掉")

	saved, err := store.Get(created.ID)
	require.NoError(t, err)
	require.Len(t, saved.Turns, 3)
	assert.Equal(t, "普通提问", saved.Turns[0].Content)
	assert.Equal(t, "普通回答", saved.Turns[1].Content)
	assert.Equal(t, "继续聊", saved.Turns[2].Content)

	// 再清一次应当没有可删的
	removed, err = service.ClearSQLMemory(created.ID)
	require.NoError(t, err)
	assert.Equal(t, 0, removed)
}

func TestSQLDefaultSessionGroup(t *testing.T) {
	store := session.NewStore(t.TempDir())
	service := &Service{sessions: store}

	// 只读历史时不该凭空建文件
	assert.Empty(t, service.sqlSessionID("", false))
	assert.Empty(t, service.sqlSessionID("default", false))

	first := service.sqlSessionID("", true)
	require.NotEmpty(t, first)
	saved, err := store.Get(first)
	require.NoError(t, err)
	assert.Equal(t, sqlDefaultSessionTitle, saved.Title)

	// 空值、default 与显式查询都应落到同一个默认组，不能越用越多
	assert.Equal(t, first, service.sqlSessionID("default", true))
	assert.Equal(t, first, service.sqlSessionID("", false))

	// 默认组写入与一键清除
	id := service.appendSQLSession(SQLAssistInput{DataSource: "e2e-postgres"}, "统计租约", "SELECT count(*) FROM leases;")
	assert.Equal(t, first, id)
	saved, err = store.Get(first)
	require.NoError(t, err)
	require.Len(t, saved.Turns, 2)

	removed, err := service.ClearSQLMemory("default")
	require.NoError(t, err)
	assert.Equal(t, 2, removed)
	saved, err = store.Get(first)
	require.NoError(t, err)
	assert.Empty(t, saved.Turns)
}
