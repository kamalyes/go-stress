/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\assistant\knowledge_api_test.go
 * @Description: 知识库 HTTP 接口单测：JSON 导入、列表、检索与删除
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestKnowledgeAPI JSON 导入 → 列表 → 检索 → 删除全链路
func TestKnowledgeAPI(t *testing.T) {
	svc := New(Settings{}, nil, nil)
	require.NotNil(t, svc.knowledge)

	// 导入文档
	body, _ := json.Marshal(map[string]any{
		"title":  "压测规范",
		"scope":  "global",
		"tags":   []string{"规范", "P95"},
		"source": "handbook.md",
		"content": "压测前必须确认环境隔离与数据准备。\n\n" +
			"报告里要包含 P95 延迟与失败率，P95 需要小于 300ms。",
	})
	req := httptest.NewRequest(http.MethodPost, "/api/v1/assistant/knowledge", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	svc.HandleKnowledge(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	var created struct {
		Document struct {
			ID     string `json:"id"`
			Chunks []struct {
				Text string `json:"text"`
			} `json:"chunks"`
		} `json:"document"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &created))
	require.NotEmpty(t, created.Document.ID)
	require.NotEmpty(t, created.Document.Chunks)

	// 列表
	req = httptest.NewRequest(http.MethodGet, "/api/v1/assistant/knowledge", nil)
	rec = httptest.NewRecorder()
	svc.HandleKnowledge(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	var listed struct {
		Documents []map[string]any `json:"documents"`
		Stats     struct {
			Documents int `json:"documents"`
		} `json:"stats"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &listed))
	assert.Equal(t, 1, listed.Stats.Documents)
	assert.Len(t, listed.Documents, 1)

	// 检索
	req = httptest.NewRequest(http.MethodGet, "/api/v1/assistant/knowledge?q=P95+%E5%BB%B6%E8%BF%9F", nil)
	rec = httptest.NewRecorder()
	svc.HandleKnowledge(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	var searched struct {
		Hits []struct {
			Title string `json:"title"`
			Text  string `json:"text"`
		} `json:"hits"`
	}
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &searched))
	require.NotEmpty(t, searched.Hits)
	assert.Equal(t, "压测规范", searched.Hits[0].Title)

	// 提示词块带来源标注
	block := svc.knowledgeBlock(t.Context(), "P95 延迟")
	assert.Contains(t, block, "知识库")
	assert.Contains(t, block, "《压测规范》")

	// 非法入参
	req = httptest.NewRequest(http.MethodPost, "/api/v1/assistant/knowledge", bytes.NewReader([]byte(`{"title":"空"}`)))
	rec = httptest.NewRecorder()
	svc.HandleKnowledge(rec, req)
	assert.Equal(t, http.StatusBadRequest, rec.Code)

	// 删除
	req = httptest.NewRequest(http.MethodDelete, "/api/v1/assistant/knowledge?id="+created.Document.ID, nil)
	rec = httptest.NewRecorder()
	svc.HandleKnowledge(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)

	req = httptest.NewRequest(http.MethodDelete, "/api/v1/assistant/knowledge?id="+created.Document.ID, nil)
	rec = httptest.NewRecorder()
	svc.HandleKnowledge(rec, req)
	assert.Equal(t, http.StatusBadRequest, rec.Code)

	// 方法不支持
	req = httptest.NewRequest(http.MethodPut, "/api/v1/assistant/knowledge", nil)
	rec = httptest.NewRecorder()
	svc.HandleKnowledge(rec, req)
	assert.Equal(t, http.StatusMethodNotAllowed, rec.Code)
}

// TestSplitTags 标签拆分支持中英文逗号与分号
func TestSplitTags(t *testing.T) {
	assert.Nil(t, splitTags("  "))
	assert.Equal(t, []string{"压测", "P95", "规范"}, splitTags("压测, P95；规范"))
}
