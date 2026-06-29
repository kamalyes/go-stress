/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\assistant\session\fork_test.go
 * @Description: 会话分支单测：保留前缀轮次、完整克隆保留摘要与目标、源会话不受影响
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package session

import (
	"testing"
)

func TestStoreForkPrefix(t *testing.T) {
	store := NewStore(t.TempDir())
	source, err := store.Create("压测排查")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Append(source.ID,
		Turn{Role: "user", Content: "第一轮"},
		Turn{Role: "assistant", Content: "回答一"},
		Turn{Role: "user", Content: "第二轮"},
		Turn{Role: "assistant", Content: "回答二"},
	); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetGoal(source.ID, &Goal{Status: "met"}); err != nil {
		t.Fatal(err)
	}
	if err := store.SetSummary(source.ID, &ContextSummary{Text: "摘要"}); err != nil {
		t.Fatal(err)
	}

	forked, err := store.Fork(source.ID, 2, "")
	if err != nil {
		t.Fatal(err)
	}
	if forked.ID == source.ID {
		t.Fatal("分支应生成新会话 ID")
	}
	if len(forked.Turns) != 2 || forked.Turns[1].Content != "回答一" {
		t.Fatalf("应只保留前两轮: %+v", forked.Turns)
	}
	if forked.Title != "压测排查 · 分支" {
		t.Fatalf("标题应自动追加分支后缀: %q", forked.Title)
	}
	if forked.Goal != nil || forked.Summary != nil {
		t.Fatalf("截断分支不应继承目标与摘要: %+v", forked)
	}

	original, err := store.Get(source.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(original.Turns) != 4 {
		t.Fatalf("源会话不应被修改: %d", len(original.Turns))
	}
}

func TestStoreForkFullClone(t *testing.T) {
	store := NewStore(t.TempDir())
	source, err := store.Create("完整克隆")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Append(source.ID, Turn{Role: "user", Content: "问题"}); err != nil {
		t.Fatal(err)
	}
	if _, err := store.SetGoal(source.ID, &Goal{Status: "unmet"}); err != nil {
		t.Fatal(err)
	}
	if err := store.SetSummary(source.ID, &ContextSummary{Text: "摘要"}); err != nil {
		t.Fatal(err)
	}

	forked, err := store.Fork(source.ID, -1, "并行探索")
	if err != nil {
		t.Fatal(err)
	}
	if len(forked.Turns) != 1 || forked.Title != "并行探索" {
		t.Fatalf("完整克隆轮次或标题不符: %+v", forked)
	}
	if forked.Summary == nil || forked.Goal == nil {
		t.Fatalf("完整克隆应保留摘要与目标: %+v", forked)
	}
	reloaded, err := store.Get(forked.ID)
	if err != nil || len(reloaded.Turns) != 1 {
		t.Fatalf("分支应独立落盘: %v %+v", err, reloaded)
	}
}

func TestStoreForkMissingSession(t *testing.T) {
	store := NewStore(t.TempDir())
	if _, err := store.Fork("deadbeef", 1, ""); err != ErrNotFound {
		t.Fatalf("不存在的会话应返回 ErrNotFound: %v", err)
	}
}
