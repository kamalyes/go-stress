/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 15:20:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 15:20:00
 * @FilePath: \go-stress\notify\notify_test.go
 * @Description: 通知发送的单元测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package notify

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestSendDingTalkPayload(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(body, &got); err != nil {
			t.Errorf("请求体不是 JSON: %v", err)
		}
		_, _ = w.Write([]byte(`{"errcode":0,"errmsg":"ok"}`))
	}))
	defer srv.Close()

	err := Send(context.Background(), Options{URL: srv.URL}, "标题", "正文")
	if err != nil {
		t.Fatalf("发送失败: %v", err)
	}

	md, _ := got["markdown"].(map[string]any)
	if got["msgtype"] != "markdown" || md["title"] != "标题" || md["text"] != "正文" {
		t.Fatalf("钉钉报文不正确: %+v", got)
	}
}

func TestSendWeComPayload(t *testing.T) {
	var got map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		_ = json.Unmarshal(body, &got)
		_, _ = w.Write([]byte(`{"errcode":0}`))
	}))
	defer srv.Close()

	if err := Send(context.Background(), Options{Kind: KindWeCom, URL: srv.URL}, "标题", "正文"); err != nil {
		t.Fatalf("发送失败: %v", err)
	}

	md, _ := got["markdown"].(map[string]any)
	if md["content"] != "正文" {
		t.Fatalf("企业微信应使用 content 字段: %+v", got)
	}
	if _, exists := md["text"]; exists {
		t.Fatalf("企业微信不应带 text 字段: %+v", got)
	}
}

func TestSendRejectsErrCode(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"errcode":310000,"errmsg":"keywords not in content"}`))
	}))
	defer srv.Close()

	err := Send(context.Background(), Options{URL: srv.URL}, "t", "b")
	if err == nil || !strings.Contains(err.Error(), "310000") {
		t.Fatalf("非零 errcode 应报错: %v", err)
	}
}

func TestValidateAndShouldSend(t *testing.T) {
	if err := (&Options{}).Validate(); err == nil {
		t.Fatal("缺少 url 应报错")
	}
	if err := (&Options{URL: "ftp://x"}).Validate(); err == nil {
		t.Fatal("非 http(s) 地址应报错")
	}
	if err := (&Options{URL: "https://x", Kind: "slack"}).Validate(); err == nil {
		t.Fatal("未知渠道应报错")
	}
	if err := (&Options{URL: "https://x", On: "never"}).Validate(); err == nil {
		t.Fatal("未知触发时机应报错")
	}

	failureOnly := &Options{URL: "https://x", On: OnFailure}
	if failureOnly.ShouldSend(true) {
		t.Fatal("on=failure 时通过不应发送")
	}
	if !failureOnly.ShouldSend(false) {
		t.Fatal("on=failure 时失败应发送")
	}

	always := &Options{URL: "https://x"}
	if !always.ShouldSend(true) || !always.ShouldSend(false) {
		t.Fatal("默认应在两种结果下都发送")
	}
}
