/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\infra\notify\center_test.go
 * @Description: 通知中心测试：ID/时间分配、上限裁剪、未读过滤、已读与移除、并发安全
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package notify

import (
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func newFixedCenter() (*Center, time.Time) {
	fixed := time.Date(2026, 12, 19, 10, 0, 0, 0, time.UTC)
	center := New()
	center.now = func() time.Time { return fixed }
	return center, fixed
}

func TestPublishAssignsIDTimeAndTrimsOldest(t *testing.T) {
	center, fixed := newFixedCenter()
	var last Notification
	for index := 0; index < MaxNotifications+5; index++ {
		last = center.Publish(Notification{
			Title:   fmt.Sprintf("通知-%d", index),
			Message: "内容",
			Source:  "test",
			Level:   LevelWarn,
		})
	}
	assert.Equal(t, fmt.Sprintf("ntf-%d", MaxNotifications+5), last.ID)
	assert.Equal(t, fixed, last.At)
	assert.Equal(t, LevelWarn, last.Level)
	assert.False(t, last.Read)

	items := center.List(0, false)
	require.Len(t, items, MaxNotifications)
	// 最新在前，最旧的 5 条被裁剪
	assert.Equal(t, last.ID, items[0].ID)
	assert.Equal(t, "通知-204", items[0].Title)
	assert.Equal(t, "通知-5", items[len(items)-1].Title)
	assert.Equal(t, "ntf-6", items[len(items)-1].ID)
}

func TestListFilterAndLimit(t *testing.T) {
	center, _ := newFixedCenter()
	first := center.Publish(Notification{Title: "一", Level: ""})
	second := center.Publish(Notification{Title: "二", Level: "ERROR"})
	third := center.Publish(Notification{Title: "三", Level: "unknown"})

	assert.Equal(t, LevelInfo, first.Level)
	assert.Equal(t, LevelError, second.Level)
	assert.Equal(t, LevelInfo, third.Level)

	all := center.List(0, false)
	require.Len(t, all, 3)
	assert.Equal(t, []string{third.ID, second.ID, first.ID}, []string{all[0].ID, all[1].ID, all[2].ID})

	limited := center.List(2, false)
	require.Len(t, limited, 2)
	assert.Equal(t, []string{third.ID, second.ID}, []string{limited[0].ID, limited[1].ID})

	require.True(t, center.MarkRead(second.ID))
	unread := center.List(0, true)
	require.Len(t, unread, 2)
	assert.Equal(t, []string{third.ID, first.ID}, []string{unread[0].ID, unread[1].ID})

	unreadLimited := center.List(1, true)
	require.Len(t, unreadLimited, 1)
	assert.Equal(t, third.ID, unreadLimited[0].ID)

	// 返回的是副本，外部修改不影响中心内数据
	unreadLimited[0].Title = "被改了"
	assert.Equal(t, "三", center.List(1, true)[0].Title)
}

func TestMarkReadMarkAllReadAndDismiss(t *testing.T) {
	center, _ := newFixedCenter()
	first := center.Publish(Notification{Title: "一"})
	second := center.Publish(Notification{Title: "二"})
	third := center.Publish(Notification{Title: "三"})

	assert.False(t, center.MarkRead("not-exist"))
	assert.True(t, center.MarkRead(first.ID))
	all := center.List(0, false)
	require.Len(t, all, 3)
	assert.True(t, all[2].Read)

	// 剩余两条未读：本次变更 2 条，再次调用 0 条
	assert.Equal(t, 2, center.MarkAllRead())
	assert.Equal(t, 0, center.MarkAllRead())
	assert.Empty(t, center.List(0, true))

	assert.False(t, center.Dismiss("not-exist"))
	assert.True(t, center.Dismiss(second.ID))
	items := center.List(0, false)
	require.Len(t, items, 2)
	assert.Equal(t, []string{third.ID, first.ID}, []string{items[0].ID, items[1].ID})
	assert.False(t, center.Dismiss(second.ID))
}

func TestConcurrentPublishAndRead(t *testing.T) {
	center := New()
	var wg sync.WaitGroup
	for worker := 0; worker < 8; worker++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for index := 0; index < 60; index++ {
				item := center.Publish(Notification{Title: fmt.Sprintf("w%d-%d", worker, index)})
				center.MarkRead(item.ID)
				center.List(10, false)
				center.List(5, true)
			}
		}(worker)
	}
	wg.Wait()
	items := center.List(0, false)
	assert.Len(t, items, MaxNotifications)
	center.MarkAllRead()
	assert.Empty(t, center.List(0, true))
	if len(items) > 0 {
		assert.True(t, center.Dismiss(items[0].ID))
	}
}

func TestDefaultReturnsSingleton(t *testing.T) {
	assert.Same(t, Default(), Default())
}
