/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\infra\notify\center_persist_test.go
 * @Description: 通知中心持久化单测：重开保留通知与已读状态，损坏文件报错
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package notify

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCenterPersistsAcrossReopen(t *testing.T) {
	path := filepath.Join(t.TempDir(), "notify", "notifications.json")
	center, err := Open(path)
	if err != nil {
		t.Fatalf("打开通知文件失败: %v", err)
	}
	first := center.Publish(Notification{Level: LevelWarn, Source: "plan", Title: "计划失败"})
	center.Publish(Notification{Level: LevelSuccess, Source: "update", Title: "更新完成"})
	if !center.MarkRead(first.ID) {
		t.Fatal("应能标记第一条已读")
	}

	reopened, err := Open(path)
	if err != nil {
		t.Fatalf("重新打开通知文件失败: %v", err)
	}
	items := reopened.List(10, false)
	if len(items) != 2 {
		t.Fatalf("重开后应保留 2 条通知，实际 %d", len(items))
	}
	if items[0].Title != "更新完成" || items[1].Title != "计划失败" {
		t.Fatalf("通知顺序或内容不符: %+v", items)
	}
	if !items[1].Read || items[0].Read {
		t.Fatalf("已读状态未持久化: %+v", items)
	}
	third := reopened.Publish(Notification{Title: "新通知"})
	if third.ID != "ntf-3" {
		t.Fatalf("序列号应继续递增，实际 %s", third.ID)
	}
	if !reopened.Dismiss(first.ID) {
		t.Fatal("应能移除已读通知")
	}
	again, err := Open(path)
	if err != nil {
		t.Fatalf("再次打开失败: %v", err)
	}
	if got := len(again.List(10, false)); got != 2 {
		t.Fatalf("移除后应剩 2 条，实际 %d", got)
	}
}

func TestOpenCorruptNotificationFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "notifications.json")
	if err := os.WriteFile(path, []byte("{bad json"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(path); err == nil {
		t.Fatal("损坏文件应返回错误")
	}
}

func TestEnablePersistenceSwitchesDefault(t *testing.T) {
	path := filepath.Join(t.TempDir(), "default.json")
	if err := EnablePersistence(path); err != nil {
		t.Fatalf("启用持久化失败: %v", err)
	}
	t.Cleanup(func() {
		defaultMu.Lock()
		defaultCenter = nil
		defaultMu.Unlock()
	})
	Default().Publish(Notification{Title: "默认中心"})
	reopened, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if items := reopened.List(10, false); len(items) != 1 || items[0].Title != "默认中心" {
		t.Fatalf("默认中心未写入文件: %+v", items)
	}
}
