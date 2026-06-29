/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 18:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 18:00:00
 * @FilePath: \go-stress\internal\assistant\skill\builtin_test.go
 * @Description: 测试 builtin.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package skill

import (
	"regexp"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// skillNamePattern 技能名即斜杠命令：小写字母、数字与连字符
var skillNamePattern = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// generalBuiltins 内置表里的通用技能（排除 init 追加的 SQL 技能）
func generalBuiltins() []Skill {
	out := make([]Skill, 0, len(builtinSkills))
	for _, item := range builtinSkills {
		if item.Kind != "sql" {
			out = append(out, item)
		}
	}
	return out
}

func TestBuiltinNamesUniqueAndWellFormed(t *testing.T) {
	require.NotEmpty(t, builtinSkills)
	seen := make(map[string]bool, len(builtinSkills))
	for _, item := range builtinSkills {
		assert.Regexp(t, skillNamePattern, item.Name)
		assert.False(t, seen[item.Name], "技能名重复: %s", item.Name)
		seen[item.Name] = true
	}
}

func TestBuiltinGeneralRequiredFields(t *testing.T) {
	general := generalBuiltins()
	require.NotEmpty(t, general)
	for _, item := range general {
		t.Run(item.Name, func(t *testing.T) {
			assert.NotEmpty(t, strings.TrimSpace(item.Title))
			assert.NotEmpty(t, strings.TrimSpace(item.Description))
			assert.NotEmpty(t, strings.TrimSpace(item.instructions))
			assert.NotEmpty(t, item.Tools, "通用技能应声明优先工具")
			assert.NotEmpty(t, item.Triggers)
			assert.Empty(t, item.Kind, "通用技能不设 Kind")
			assert.Empty(t, item.Mode, "Mode 只给 SQL 技能用")
			assert.Nil(t, item.Sandbox, "内置技能不设沙箱")
			for _, tool := range item.Tools {
				assert.NotEmpty(t, strings.TrimSpace(tool))
			}
			// 同一技能内触发词不重复、非空
			seen := make(map[string]bool, len(item.Triggers))
			for _, trigger := range item.Triggers {
				key := strings.ToLower(strings.TrimSpace(trigger))
				assert.NotEmpty(t, key)
				assert.False(t, seen[key], "触发词重复: %s", trigger)
				seen[key] = true
			}
		})
	}
}

func TestBuiltinFindAndPromptBlock(t *testing.T) {
	for _, item := range builtinSkills {
		found, ok := FindBuiltin(item.Name)
		require.True(t, ok, item.Name)
		assert.Equal(t, item.Name, found.Name)
		block := found.PromptBlock()
		assert.True(t, strings.HasPrefix(block, "## 当前技能："+item.Title+"（/"+item.Name+"）\n"), item.Name)
	}
}

// TestBuiltinEachSkillReachableByTrigger 每个技能至少有一个触发词能单独命中自己
func TestBuiltinEachSkillReachableByTrigger(t *testing.T) {
	for _, item := range builtinSkills {
		reachable := false
		for _, trigger := range item.Triggers {
			if matched, ok := MatchBuiltin(trigger); ok && matched.Name == item.Name {
				reachable = true
				break
			}
		}
		assert.True(t, reachable, "技能 %s 的触发词都被其他技能抢走了", item.Name)
	}
}

// TestBuiltinEveryTriggerHitsItsOwnSkill 每个触发词单独输入都命中所在技能，跨技能不重复
//
// 同分同权重时先出现的技能胜出，重复的触发词会让后面的技能永远命中不到
func TestBuiltinEveryTriggerHitsItsOwnSkill(t *testing.T) {
	owner := make(map[string]string)
	for _, item := range builtinSkills {
		for _, trigger := range item.Triggers {
			key := strings.ToLower(strings.TrimSpace(trigger))
			if prev, dup := owner[key]; dup {
				assert.Failf(t, "触发词跨技能重复", "%q 同时属于 %s 和 %s", trigger, prev, item.Name)
			}
			owner[key] = item.Name

			matched, ok := MatchBuiltin(trigger)
			if assert.True(t, ok, "%s 的触发词 %q 没命中任何技能", item.Name, trigger) {
				assert.Equal(t, item.Name, matched.Name, "%s 的触发词 %q 被抢走", item.Name, trigger)
			}
		}
	}
}
