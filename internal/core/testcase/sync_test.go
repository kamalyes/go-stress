/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\server\testcase\sync_test.go
 * @Description: 用例内接口与定义同步的单元测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package testcase

import (
	"fmt"
	"strings"
	"testing"

	"github.com/kamalyes/go-logger"
	consolepb "github.com/kamalyes/go-stress/apis/console"
	"github.com/kamalyes/go-stress/internal/core/apidef"
	repo "github.com/kamalyes/go-stress/internal/repository"
)

// TestSyncAPIFromDefinition 同步只覆盖定义字段并刷新 ref_version，保留用例编排字段
func TestSyncAPIFromDefinition(t *testing.T) {
	store := NewStore(t.TempDir(), logger.NewEmptyLogger())
	defs := apidef.NewAPIDefStore(repo.NewFileDocument(""), logger.NewEmptyLogger())
	def, err := defs.Create(apidef.APIDefInput{Name: "getUser", Method: "GET", Path: "/old"})
	if err != nil {
		t.Fatalf("创建定义失败: %v", err)
	}
	content := fmt.Sprintf(`protocol: http
host: http://example.com
concurrency: 1
requests: 1
apis:
  - name: getUser
    method: GET
    path: /old
    weight: 3
    repeat: 2
    ref: %s
    ref_version: 1
`, def.ID)
	created, err := store.createCase(&consolepb.CreateCaseRequest{Name: "同步测试", Content: content})
	if err != nil {
		t.Fatalf("创建用例失败: %v", err)
	}
	if _, err := defs.Update(def.ID, apidef.APIDefInput{Name: "getUser", Method: "POST", Path: "/new"}); err != nil {
		t.Fatalf("更新定义失败: %v", err)
	}

	preview, err := store.PreviewSyncAPI(&consolepb.PreviewCaseSyncRequest{CaseId: created.ID, Api: "getUser"}, defs)
	if err != nil {
		t.Fatalf("差异预览失败: %v", err)
	}
	if preview.GetDefinitionName() != "getUser" || preview.GetDefinitionVersion() != 2 {
		t.Fatalf("预览定义信息异常: %+v", preview)
	}
	if !strings.Contains(preview.GetDiff(), "/new") || !strings.Contains(preview.GetDiff(), "/old") {
		t.Fatalf("差异内容异常: %s", preview.GetDiff())
	}

	synced, err := store.SyncAPI(&consolepb.SyncCaseAPIRequest{CaseId: created.ID, Api: "getUser"}, defs)
	if err != nil {
		t.Fatalf("同步失败: %v", err)
	}
	if synced.GetDiff() == "" || synced.GetCase().GetId() != created.ID {
		t.Fatalf("同步结果异常: %+v", synced)
	}
	next, err := store.Content(created.ID)
	if err != nil {
		t.Fatalf("读取同步后正文失败: %v", err)
	}
	for _, want := range []string{"method: POST", "/new", "ref_version: 2", "weight: 3", "repeat: 2"} {
		if !strings.Contains(next, want) {
			t.Fatalf("同步后正文缺少 %q: %s", want, next)
		}
	}
}
