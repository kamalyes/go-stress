/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-12-25 05:00:00
 * @FilePath: \go-stress\assistant\model_switch_test.go
 * @Description: 厂商通道切换测试：当前通道提权、模型切换落盘与失效清空
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/kamalyes/go-stress/internal/assistant/llm"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPreferActiveChannelMatchesSelectedModel(t *testing.T) {
	channels := []llm.Channel{
		{ID: "a", Model: "m1", Enabled: true, Priority: 10},
		{ID: "b", Model: "m2", Enabled: true, Priority: 0},
	}
	boosted := preferActiveChannel(channels, "b", "m2")
	require.Len(t, boosted, 2)
	assert.Equal(t, 11, boosted[1].Priority, "选中的通道应被提到最高优先级")
	assert.Equal(t, 0, channels[1].Priority, "不能修改原通道切片")

	assert.Equal(t, 0, preferActiveChannel(channels, "b", "m1")[1].Priority, "模型不匹配时不提权")
	disabled := []llm.Channel{{ID: "b", Model: "m2", Enabled: false, Priority: 20}}
	assert.Equal(t, 20, preferActiveChannel(disabled, "b", "m2")[0].Priority, "停用通道不提权")
	assert.Equal(t, 0, preferActiveChannel(channels, "", "m2")[1].Priority, "未选通道时保持原优先级")
}

func TestSetModelWithChannelPersistsActiveChannel(t *testing.T) {
	path := filepath.Join(t.TempDir(), "llm.json")
	svc := &Service{
		settings: Settings{
			ConfigPath: path,
			Model:      "m1",
			Channels: []llm.Channel{
				{ID: "a", Model: "m1", Enabled: true, Priority: 5},
				{ID: "b", Model: "m2", Enabled: true, Priority: 0},
			},
		},
		now: time.Now,
	}

	require.NoError(t, svc.setModel("m2", "b"))
	settings, _ := svc.snapshot()
	assert.Equal(t, "m2", settings.Model)
	assert.Equal(t, "b", settings.ActiveChannelID)

	stored, found, err := loadStored(path)
	require.NoError(t, err)
	require.True(t, found)
	assert.Equal(t, "m2", stored.Model)
	assert.Equal(t, "b", stored.ActiveChannelID, "重启后仍应保持选中的厂商通道")

	// 只切模型名且不再对应任何通道时清空选中通道
	require.NoError(t, svc.setModel("m1", ""))
	settings, _ = svc.snapshot()
	assert.Equal(t, "m1", settings.Model)
	assert.Equal(t, "", settings.ActiveChannelID)

	stored, found, err = loadStored(path)
	require.NoError(t, err)
	require.True(t, found)
	assert.Equal(t, "", stored.ActiveChannelID)
}
