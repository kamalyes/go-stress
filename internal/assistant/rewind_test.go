/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 09:10:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 09:10:00
 * @FilePath: \go-stress\assistant\rewind_test.go
 * @Description: 重试 / 编辑重发的回退逻辑：保留轮数与落盘截断
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"testing"

	"github.com/kamalyes/go-stress/internal/assistant/session"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestRewindKeep 重试只丢助手回复，编辑重发把一组问答都丢掉
func TestRewindKeep(t *testing.T) {
	turns := []session.Turn{
		{Role: "user", Content: "第一问"},
		{Role: "assistant", Content: "第一答"},
		{Role: "user", Content: "第二问"},
		{Role: "assistant", Content: "第二答"},
	}

	keep, changed := rewindKeep(turns, "retry")
	assert.True(t, changed)
	assert.Equal(t, 3, keep, "重试只回退最后一条助手回复")

	keep, changed = rewindKeep(turns, "edit")
	assert.True(t, changed)
	assert.Equal(t, 2, keep, "编辑重发要连最后一条提问一起回退")

	// 结尾没有助手回复（比如被中断）：重试不动，避免删掉用户刚打的字
	kept := []session.Turn{{Role: "user", Content: "只问没人答"}}
	_, changed = rewindKeep(kept, "retry")
	assert.False(t, changed)

	// 未知模式与空会话都保持原样
	_, changed = rewindKeep(turns, "")
	assert.False(t, changed)
	_, changed = rewindKeep(nil, "retry")
	assert.False(t, changed)
}

// TestSessionRunSteerQueue 中途插话队列：空白丢弃，取走即清空
func TestSessionRunSteerQueue(t *testing.T) {
	run := &sessionRun{}
	assert.Empty(t, run.drainSteers())

	run.pushSteer("  改成 50 并发  ")
	run.pushSteer("   ")
	assert.Equal(t, []string{"改成 50 并发"}, run.drainSteers())
	assert.Empty(t, run.drainSteers(), "取走后队列应为空")
}

// TestStoreRewind 截断落盘历史：超出范围不动，正常回退后不再包含旧问答
func TestStoreRewind(t *testing.T) {
	store := session.NewStore(t.TempDir())
	sess, err := store.Create("")
	require.NoError(t, err)

	sess, err = store.Append(sess.ID,
		session.Turn{Role: "user", Content: "问一"},
		session.Turn{Role: "assistant", Content: "答一"},
		session.Turn{Role: "user", Content: "问二"},
		session.Turn{Role: "assistant", Content: "答二"},
	)
	require.NoError(t, err)
	require.Len(t, sess.Turns, 4)

	rewound, err := store.Rewind(sess.ID, 2)
	require.NoError(t, err)
	require.Len(t, rewound.Turns, 2)
	assert.Equal(t, "问一", rewound.Turns[0].Content)

	// 再读一遍确认真的落盘了
	reloaded, err := store.Get(sess.ID)
	require.NoError(t, err)
	assert.Len(t, reloaded.Turns, 2)

	// 保留轮数超过现有轮数时不做任何改动
	unchanged, err := store.Rewind(sess.ID, 10)
	require.NoError(t, err)
	assert.Len(t, unchanged.Turns, 2)
}
