/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 05:55:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 05:55:00
 * @FilePath: \go-stress\assistant\pet_test.go
 * @Description: 小宠物台词库：分组齐全、数量够、模板能替换
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

// 出错台词至少 30 条：用户要的就是骂骂咧咧还能干活的感觉
func TestPetLinesErrorCount(t *testing.T) {
	lines := DefaultPetLines()
	assert.GreaterOrEqual(t, len(lines.Error), 30)
	assert.NotEmpty(t, lines.Happy)
	assert.NotEmpty(t, lines.Thinking)
	assert.NotEmpty(t, lines.Working)
	assert.NotEmpty(t, lines.Sleep)
}

// 同一工具名每次取到同一句，避免同一条错误反复换词
func TestPetLinesStable(t *testing.T) {
	lines := DefaultPetLines()
	first := lines.Angry("stress_run")
	for i := 0; i < 5; i++ {
		assert.Equal(t, first, lines.Angry("stress_run"))
	}
}

// 情绪指令跟着任务进度走：硬活炸、工具动、失败红、收工笑
func TestPetCueFor(t *testing.T) {
	lines := DefaultPetLines()

	hard := petCueFor(Event{Type: "meta"}, "hard", "seed", lines)
	assert.Equal(t, "rage", hard.Mood)
	assert.Equal(t, "explosion", hard.Effect)
	assert.True(t, hard.Burst)
	assert.NotEmpty(t, hard.Line)

	easy := petCueFor(Event{Type: "meta"}, "easy", "seed", lines)
	assert.Equal(t, "thinking", easy.Mood)
	assert.Empty(t, easy.Effect)
	assert.False(t, easy.Burst)

	working := petCueFor(Event{Type: "tool_start", Name: "stress_run"}, "easy", "seed", lines)
	assert.Equal(t, "working", working.Mood)
	assert.Contains(t, working.Line, "stress_run")

	ok := false
	failed := petCueFor(Event{Type: "tool_end", Name: "shell_run", OK: &ok}, "easy", "seed", lines)
	assert.Equal(t, "error", failed.Mood)
	assert.Equal(t, "shake", failed.Effect)
	assert.True(t, failed.Burst)
	assert.Equal(t, lines.Angry("shell_run"), failed.Line)

	// 工具成功不打扰：不换表情、不抢台词
	passed := true
	assert.Nil(t, petCueFor(Event{Type: "tool_end", Name: "shell_run", OK: &passed}, "easy", "seed", lines))

	approval := petCueFor(Event{Type: "approval"}, "easy", "seed", lines)
	assert.Equal(t, "thinking", approval.Mood)
	assert.Equal(t, "alert", approval.Effect)
	assert.True(t, approval.Burst)

	agent := petCueFor(Event{Type: "agent_start", Role: "性能分析师"}, "easy", "seed", lines)
	assert.Equal(t, "working", agent.Mood)
	assert.Equal(t, "sparkle", agent.Effect)
	assert.Contains(t, agent.Line, "性能分析师")

	done := petCueFor(Event{Type: "done"}, "easy", "seed", lines)
	assert.Equal(t, "happy", done.Mood)
	// 收工撒彩纸：压完一轮要有仪式感
	assert.Equal(t, "confetti", done.Effect)
	assert.True(t, done.Burst)
	assert.Equal(t, lines.HappyLine("seed"), done.Line)

	assert.Equal(t, "idle", petCueFor(Event{Type: "stopped"}, "easy", "seed", lines).Mood)
	assert.Equal(t, "error", petCueFor(Event{Type: "error", Message: "boom"}, "easy", "seed", lines).Mood)
	// 正文增量不驱动情绪，否则每个字都要换一次表情
	assert.Nil(t, petCueFor(Event{Type: "text"}, "easy", "seed", lines))
}

// 作息时间默认值齐全，环境变量能覆盖，非法值不生效
func TestPetClockFromEnv(t *testing.T) {
	clock := PetClockFromEnv()
	assert.Equal(t, "09:00", clock.WorkStart)
	assert.Equal(t, "12:00", clock.Lunch)
	assert.Equal(t, "18:00", clock.WorkEnd)
	assert.Equal(t, "19:00", clock.Overtime)

	t.Setenv("GO_STRESS_PET_LUNCH", "11:40")
	assert.Equal(t, "11:40", PetClockFromEnv().Lunch)

	t.Setenv("GO_STRESS_PET_DINNER", "not-a-time")
	assert.Equal(t, "18:30", PetClockFromEnv().Dinner)
}

// 执行台词里的 %s 必须被工具名替换掉，不能把占位符露给用户
func TestPetLinesWorkingTemplate(t *testing.T) {
	lines := DefaultPetLines()
	for _, tool := range []string{"cluster_run", "stress_run", "browser_open"} {
		line := lines.WorkingLine(tool)
		assert.NotEmpty(t, line)
		assert.NotContains(t, line, "%s")
	}
}
