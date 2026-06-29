/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\assistant\sessions_fork_api_test.go
 * @Description: 会话分支接口单测：按 keep 截断复制与省略 keep 完整克隆
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kamalyes/go-stress/internal/assistant/session"
)

func TestHandleSessionForkAPI(t *testing.T) {
	store := session.NewStore(t.TempDir())
	source, err := store.Create("接口分支")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Append(source.ID,
		session.Turn{Role: "user", Content: "一"},
		session.Turn{Role: "assistant", Content: "二"},
		session.Turn{Role: "user", Content: "三"},
	); err != nil {
		t.Fatal(err)
	}
	svc := &Service{sessions: store}

	req := httptest.NewRequest(http.MethodPost, "/api/v1/assistant/sessions/"+source.ID+"/fork", strings.NewReader(`{"keep":2}`))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	svc.HandleSession(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("分支接口状态码异常: %d %s", rec.Code, rec.Body.String())
	}
	var forked session.Session
	if err := json.Unmarshal(rec.Body.Bytes(), &forked); err != nil {
		t.Fatalf("解析分支响应失败: %v", err)
	}
	if forked.ID == source.ID || len(forked.Turns) != 2 || forked.Title != "接口分支 · 分支" {
		t.Fatalf("分支结果不符: %+v", forked)
	}

	req = httptest.NewRequest(http.MethodPost, "/api/v1/assistant/sessions/"+source.ID+"/fork", strings.NewReader(`{}`))
	rec = httptest.NewRecorder()
	svc.HandleSession(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("完整克隆状态码异常: %d %s", rec.Code, rec.Body.String())
	}
	var clone session.Session
	if err := json.Unmarshal(rec.Body.Bytes(), &clone); err != nil {
		t.Fatalf("解析克隆响应失败: %v", err)
	}
	if len(clone.Turns) != 3 {
		t.Fatalf("省略 keep 应完整克隆: %+v", clone)
	}
}
