/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 11:22:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 11:22:00
 * @FilePath: \go-stress\assistant\llm\models_test.go
 * @Description: 模型清单测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package llm

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// TestListModels 解析 OpenAI 兼容的 /models 响应并排序去重
func TestListModels(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			t.Fatalf("请求路径不符: %s", r.URL.Path)
		}
		if r.Header.Get("Authorization") != "Bearer test-key" {
			t.Fatalf("认证头不符: %s", r.Header.Get("Authorization"))
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"model-b"},{"id":"model-a"},{"id":"model-b"}]}`))
	}))
	defer server.Close()

	client := New(server.URL+"/v1", "test-key", "model-b")
	models, err := client.ListModels(context.Background())
	if err != nil {
		t.Fatalf("列举模型失败: %v", err)
	}
	if len(models) != 2 || models[0] != "model-a" || models[1] != "model-b" {
		t.Fatalf("模型清单不符: %+v", models)
	}
}

// TestListModelsHTTPError 非 200 时返回可读错误
func TestListModelsHTTPError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		http.Error(w, "boom", http.StatusUnauthorized)
	}))
	defer server.Close()

	client := New(server.URL, "", "model")
	if _, err := client.ListModels(context.Background()); err == nil {
		t.Fatal("HTTP 401 应当报错")
	}
}
