/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\internal\assistant\skill\skill_test.go
 * @Description: 测试 skill.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package skill

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSkillPromptBlock(t *testing.T) {
	assert.Empty(t, Skill{Name: "x", Title: "X"}.PromptBlock(), "没有规则正文时不注入")
	assert.Empty(t, New("x", "X", "", nil, nil, "  \n ").PromptBlock())

	block := New("demo", "演示", "描述", nil, nil, "规则一\n规则二").PromptBlock()
	assert.Equal(t, "## 当前技能：演示（/demo）\n规则一\n规则二", block)
}

func TestSkillNew(t *testing.T) {
	tools := []string{"a", "b"}
	triggers := []string{"t1"}
	got := New("n", "标题", "描述", tools, triggers, "正文")
	assert.Equal(t, "n", got.Name)
	assert.Equal(t, "标题", got.Title)
	assert.Equal(t, "描述", got.Description)
	assert.Equal(t, tools, got.Tools)
	assert.Equal(t, triggers, got.Triggers)
	assert.Equal(t, "正文", got.instructions)
	assert.Empty(t, got.Kind)
	assert.Nil(t, got.Sandbox)
}

func TestSkillMatchSkills(t *testing.T) {
	candidates := []Skill{
		{Name: "short", Triggers: []string{"压测"}},
		{Name: "long", Triggers: []string{"压测网关"}},
		{Name: "multi", Triggers: []string{"报告", "p99"}},
		{Name: "blank", Triggers: []string{"", "  "}},
		{Name: "upper", Triggers: []string{"  GRPC "}},
	}
	cases := []struct {
		name  string
		input string
		want  string
		ok    bool
	}{
		{"空输入", "   ", "", false},
		{"无命中", "你好", "", false},
		{"单词命中", "帮我压测", "short", true},
		{"同分取更长触发词", "压测网关", "long", true},
		{"命中数多者优先", "压测报告的 p99", "multi", true},
		{"大小写与空白归一", "grpc 服务", "upper", true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := matchSkills(candidates, tc.input)
			assert.Equal(t, tc.ok, ok)
			assert.Equal(t, tc.want, got.Name)
		})
	}

	// 同分同权重时保留先出现的候选
	tie := []Skill{{Name: "first", Triggers: []string{"ab"}}, {Name: "second", Triggers: []string{"ab"}}}
	got, ok := matchSkills(tie, "ab")
	require.True(t, ok)
	assert.Equal(t, "first", got.Name)

	_, ok = matchSkills(nil, "压测")
	assert.False(t, ok)
}

func TestSkillBuiltinReturnsCopy(t *testing.T) {
	list := Builtin()
	require.Len(t, list, len(builtinSkills))
	original := builtinSkills[0].Name
	list[0].Name = "被改"
	assert.Equal(t, original, builtinSkills[0].Name, "修改返回值不能影响内置表")
}

func TestSkillFindBuiltin(t *testing.T) {
	cases := []struct {
		name  string
		input string
		want  string
		ok    bool
	}{
		{"精确", "report", "report", true},
		{"带斜杠", "/report", "report", true},
		{"大小写与空白", "  /REPORT ", "report", true},
		{"空", "", "", false},
		{"只有斜杠", "/", "", false},
		{"不存在", "no-such-skill", "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := FindBuiltin(tc.input)
			assert.Equal(t, tc.ok, ok)
			assert.Equal(t, tc.want, got.Name)
		})
	}
}
