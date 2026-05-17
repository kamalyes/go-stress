package testcase

import (
	"fmt"
	"testing"

	"github.com/kamalyes/go-logger"
	consolepb "github.com/kamalyes/go-stress/apis/console"
	"github.com/kamalyes/go-stress/internal/core/apidef"
	repo "github.com/kamalyes/go-stress/internal/repository"
)

// fakeFolderEnsurer 模拟目录库：按 父目录/名称 复用已有目录，不存在则创建
type fakeFolderEnsurer struct {
	next  int
	ids   map[string]string
	calls int
}

func newFakeFolderEnsurer() *fakeFolderEnsurer {
	return &fakeFolderEnsurer{ids: map[string]string{}}
}

func (f *fakeFolderEnsurer) ensure(parentID, name string) (string, error) {
	f.calls++
	key := parentID + "/" + name
	if id, ok := f.ids[key]; ok {
		return id, nil
	}
	f.next++
	id := fmt.Sprintf("folder-%d", f.next)
	f.ids[key] = id
	return id, nil
}

func TestImportSwaggerDefinitionAutoCreatesAndReusesFolders(t *testing.T) {
	store := newTestStore(t)
	ensurer := newFakeFolderEnsurer()
	store.SetFolderEnsurer(ensurer.ensure)
	defs := apidef.NewAPIDefStore(repo.NewFileDocument(""), logger.NewEmptyLogger())

	doc := `{
	  "openapi": "3.0.0",
	  "info": {"title": "商城 API", "version": "1.0"},
	  "servers": [{"url": "https://api.demo.com"}],
	  "paths": {
	    "/users": {"get": {"operationId": "listUsers", "tags": ["用户"]}},
	    "/orders": {"post": {"operationId": "createOrder", "tags": ["订单"]}},
	    "/health": {"get": {"operationId": "health"}}
	  }
	}`

	out, err := store.ImportSwagger(&consolepb.ImportCasesSwaggerRequest{
		File:   []byte(doc),
		Target: "definition",
		Name:   "商城接口",
	}, defs)
	if err != nil {
		t.Fatalf("首次导入失败: %v", err)
	}
	if out.GetCreated() != 3 {
		t.Fatalf("应创建 3 条定义: %+v", out)
	}
	docFolderID := out.GetFolderId()
	if docFolderID == "" {
		t.Fatal("应自动创建文档目录并返回 folder_id")
	}
	if len(ensurer.ids) != 3 {
		t.Fatalf("应创建 文档/用户/订单 3 个目录，实际 %d: %+v", len(ensurer.ids), ensurer.ids)
	}

	byPath := map[string]*apidef.APIDefinition{}
	for _, def := range defs.List() {
		byPath[def.Path] = def
	}
	if byPath["/users"].Module != "用户" || byPath["/users"].FolderID != ensurer.ids[docFolderID+"/用户"] {
		t.Fatalf("带标签接口应归入标签子目录: %+v", byPath["/users"])
	}
	if byPath["/health"].FolderID != docFolderID || byPath["/health"].Module != "商城接口" {
		t.Fatalf("无标签接口应留在文档目录: %+v", byPath["/health"])
	}

	// 二次导入：目录复用不新增，定义按 method+path 合并更新
	second, err := store.ImportSwagger(&consolepb.ImportCasesSwaggerRequest{
		File:   []byte(doc),
		Target: "definition",
		Name:   "商城接口",
	}, defs)
	if err != nil {
		t.Fatalf("二次导入失败: %v", err)
	}
	if second.GetCreated() != 0 || second.GetUpdated() != 3 {
		t.Fatalf("二次导入应更新 3 条: %+v", second)
	}
	if len(ensurer.ids) != 3 {
		t.Fatalf("二次导入应复用目录，不应新增: %+v", ensurer.ids)
	}
	if second.GetFolderId() != docFolderID {
		t.Fatalf("二次导入应返回同一文档目录: %s != %s", second.GetFolderId(), docFolderID)
	}
}

func TestImportSwaggerCaseAutoCreatesFolderWhenEmpty(t *testing.T) {
	store := newTestStore(t)
	ensurer := newFakeFolderEnsurer()
	store.SetFolderEnsurer(ensurer.ensure)
	defs := apidef.NewAPIDefStore(repo.NewFileDocument(""), logger.NewEmptyLogger())
	doc := `{"openapi":"3.0.0","info":{"title":"订单接口","version":"1.0"},"servers":[{"url":"https://api.demo.com"}],"paths":{"/orders":{"get":{}}}}`

	first, err := store.ImportSwagger(&consolepb.ImportCasesSwaggerRequest{
		File: []byte(doc),
		Name: "订单用例",
	}, defs)
	if err != nil {
		t.Fatalf("导入用例失败: %v", err)
	}
	folderID := first.GetCase().GetFolderId()
	if folderID == "" || folderID != first.GetFolderId() {
		t.Fatalf("未指定目录时应自动创建文档目录: case=%s resp=%s", folderID, first.GetFolderId())
	}
	second, err := store.ImportSwagger(&consolepb.ImportCasesSwaggerRequest{
		File: []byte(doc),
		Name: "订单用例",
	}, defs)
	if err != nil {
		t.Fatalf("二次导入用例失败: %v", err)
	}
	if second.GetFolderId() != folderID {
		t.Fatalf("二次导入应合并复用同一目录: %s != %s", second.GetFolderId(), folderID)
	}
	if len(ensurer.ids) != 1 {
		t.Fatalf("目录不应重复创建: %+v", ensurer.ids)
	}
}
