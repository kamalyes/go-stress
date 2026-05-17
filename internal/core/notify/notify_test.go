/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-07-05 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-07-05 00:00:00
 * @FilePath: \go-stress\distributed\master\notify_test.go
 * @Description: 通知机器人：配置保存、掩码、测试发送与终态推送
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package notify

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kamalyes/go-logger"
	proto "github.com/kamalyes/go-stress/apis"
	"github.com/kamalyes/go-stress/internal/infra/notify"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// newWebhookServer 起一个假机器人：errcode 由参数决定，收到请求计数
func newWebhookServer(t *testing.T, errcode int, hits *int32) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(hits, 1)
		body := map[string]any{}
		_ = json.NewDecoder(r.Body).Decode(&body)
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"errcode":%d,"errmsg":"test"}`, errcode)
	}))
}

// TestNotifyMaskWebhook webhook 只回传掩码，密钥尾巴保留 4 位便于核对
func TestNotifyMaskWebhook(t *testing.T) {
	raw := "https://oapi.dingtalk.com/robot/send?access_token=abcdef1234567890"
	masked := maskWebhook(raw)
	if strings.Contains(masked, "abcdef1234567890") {
		t.Fatalf("掩码后不应包含完整密钥: %s", masked)
	}
	if !strings.Contains(masked, "***7890") {
		t.Fatalf("掩码应保留末 4 位: %s", masked)
	}
}

// TestNotifySaveKeepsMaskedURL 保存时带回掩码表示「没改」，原值必须保留
func TestNotifySaveKeepsMaskedURL(t *testing.T) {
	path := filepath.Join(t.TempDir(), notifyFileName)
	store := NewNotifyStore(path, logger.NewEmptyLogger())

	saved, err := store.Save(NotifySettings{
		Enabled: true,
		Channels: []NotifyChannel{{
			Name: "发布群", Kind: "dingtalk", On: "always", Enabled: true,
			URL: "https://example.com/robot/send?access_token=secretvalue1234",
		}},
	})
	if err != nil {
		t.Fatalf("保存失败: %v", err)
	}
	if !strings.Contains(saved.Channels[0].URL, "***") {
		t.Fatalf("读接口应返回掩码: %s", saved.Channels[0].URL)
	}

	// 前端把掩码原样带回
	if _, err := store.Save(NotifySettings{Enabled: true, Channels: saved.Channels}); err != nil {
		t.Fatalf("再次保存失败: %v", err)
	}
	store.mu.Lock()
	got := store.settings.Channels[0].URL
	store.mu.Unlock()
	if !strings.Contains(got, "secretvalue1234") {
		t.Fatalf("掩码往返后真实地址丢失: %s", got)
	}

	// 换一份新配置重新载入：落盘内容同样要有原始地址
	reloaded := NewNotifyStore(path, logger.NewEmptyLogger())
	reloaded.mu.Lock()
	persisted := reloaded.settings.Channels[0].URL
	reloaded.mu.Unlock()
	if !strings.Contains(persisted, "secretvalue1234") {
		t.Fatalf("落盘地址不正确: %s", persisted)
	}
}

// TestNotifySaveValidates 类型、触发条件、地址与数量都要校验
func TestNotifySaveValidates(t *testing.T) {
	store := NewNotifyStore(filepath.Join(t.TempDir(), notifyFileName), logger.NewEmptyLogger())

	bad := []NotifySettings{
		{Channels: []NotifyChannel{{Name: "坏类型", Kind: "slack", URL: "https://example.com"}}},
		{Channels: []NotifyChannel{{Name: "坏条件", Kind: "dingtalk", On: "sometimes", URL: "https://example.com"}}},
		{Channels: []NotifyChannel{{Name: "空地址", Kind: "dingtalk"}}},
		{Channels: []NotifyChannel{{Name: "非 http", Kind: "dingtalk", URL: "ftp://example.com"}}},
	}
	for index, settings := range bad {
		if _, err := store.Save(settings); err == nil {
			t.Fatalf("第 %d 条应当校验失败", index)
		}
	}

	// 数量上限：超过 8 个直接拒绝
	var many []NotifyChannel
	for i := 0; i < NotifyMaxChannels+1; i++ {
		many = append(many, NotifyChannel{
			Name: fmt.Sprintf("机器人-%d", i), Kind: "wecom", URL: "https://example.com/hook",
		})
	}
	if _, err := store.Save(NotifySettings{Channels: many}); err == nil {
		t.Fatal("超过渠道上限应当报错")
	}
}

// TestNotifySendTest 测试发送：成功与 errcode 非零都写进投递记录
func TestNotifySendTest(t *testing.T) {
	var hits int32
	server := newWebhookServer(t, 0, &hits)
	defer server.Close()

	store := NewNotifyStore(filepath.Join(t.TempDir(), notifyFileName), logger.NewEmptyLogger())
	delivery, err := store.SendTest(context.Background(), NotifyChannel{
		Name: "测试群", Kind: "wecom", URL: server.URL,
	})
	if err != nil {
		t.Fatalf("测试发送失败: %v", err)
	}
	if !delivery.OK || delivery.Event != NotifyEventTest {
		t.Fatalf("投递结果不符: %+v", delivery)
	}
	if len(store.Deliveries()) != 1 {
		t.Fatalf("应当记录一次投递: %+v", store.Deliveries())
	}

	// errcode 非零：企业微信/钉钉都用 200 表示收到，必须按 errcode 判失败
	failing := newWebhookServer(t, 93000, &hits)
	defer failing.Close()
	delivery, err = store.SendTest(context.Background(), NotifyChannel{
		Name: "坏群", Kind: "dingtalk", URL: failing.URL,
	})
	if err == nil {
		t.Fatal("errcode 非零应当返回错误")
	}
	if delivery.OK {
		t.Fatalf("失败投递不应标记成功: %+v", delivery)
	}
	if len(store.Deliveries()) != 2 {
		t.Fatalf("失败也要留下记录: %+v", store.Deliveries())
	}
}

// TestNotifyTaskFiltersByOn 任务终态推送：failure 渠道只在未通过时收消息
func TestNotifyTaskFiltersByOn(t *testing.T) {
	var alwaysHits, failureHits int32
	alwaysServer := newWebhookServer(t, 0, &alwaysHits)
	defer alwaysServer.Close()
	failureServer := newWebhookServer(t, 0, &failureHits)
	defer failureServer.Close()

	store := NewNotifyStore(filepath.Join(t.TempDir(), notifyFileName), logger.NewEmptyLogger())
	if _, err := store.Save(NotifySettings{
		Enabled: true,
		Channels: []NotifyChannel{
			{Name: "全量群", Kind: "dingtalk", On: notify.OnAlways, Enabled: true, URL: alwaysServer.URL},
			{Name: "告警群", Kind: "wecom", On: notify.OnFailure, Enabled: true, URL: failureServer.URL},
		},
	}); err != nil {
		t.Fatalf("保存配置失败: %v", err)
	}

	task := &proto.Task{
		Id:        "task_notify_1",
		Protocol:  "http",
		Target:    "https://api.example.com",
		State:     proto.TaskState_TASK_STATE_COMPLETED,
		CreatedAt: timestamppb.New(time.Now().Add(-time.Minute)),
		Metadata:  map[string]string{"plan_name": "夜间回归"},
	}
	store.NotifyTask(context.Background(), task, nil)

	// 推送在后台协程里完成：轮询等待，避免用固定 sleep 拖慢测试
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if atomic.LoadInt32(&alwaysHits) == 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if atomic.LoadInt32(&alwaysHits) != 1 {
		t.Fatal("always 渠道应收到任务完成通知")
	}
	if atomic.LoadInt32(&failureHits) != 0 {
		t.Fatal("任务成功时 failure 渠道不应收到通知")
	}

	// 失败任务：两个渠道都该收到
	store.NotifyTask(context.Background(), &proto.Task{
		Id: "task_notify_2", State: proto.TaskState_TASK_STATE_FAILED, Target: "https://api.example.com",
	}, nil)
	deadline = time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if atomic.LoadInt32(&failureHits) == 1 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if atomic.LoadInt32(&failureHits) != 1 {
		t.Fatal("失败任务应推给 failure 渠道")
	}
}

// TestNotifyDisabledSendsNothing 总开关关闭时一条都不发
func TestNotifyDisabledSendsNothing(t *testing.T) {
	var hits int32
	server := newWebhookServer(t, 0, &hits)
	defer server.Close()

	store := NewNotifyStore(filepath.Join(t.TempDir(), notifyFileName), logger.NewEmptyLogger())
	if _, err := store.Save(NotifySettings{
		Enabled: false,
		Channels: []NotifyChannel{
			{Name: "群", Kind: "dingtalk", On: notify.OnAlways, Enabled: true, URL: server.URL},
		},
	}); err != nil {
		t.Fatalf("保存配置失败: %v", err)
	}

	store.NotifyTask(context.Background(), &proto.Task{
		Id: "task_notify_3", State: proto.TaskState_TASK_STATE_COMPLETED, Target: "https://api.example.com",
	}, nil)
	time.Sleep(120 * time.Millisecond)
	if atomic.LoadInt32(&hits) != 0 {
		t.Fatal("总开关关闭时不应发送")
	}
}

// TestBuildTaskNotifyMessage 消息里要带状态、计划与报告链接
func TestBuildTaskNotifyMessage(t *testing.T) {
	task := &proto.Task{
		Id:           "task_msg_1",
		Protocol:     "http",
		Target:       "https://api.example.com/v1/orders",
		TotalWorkers: 20,
		State:        proto.TaskState_TASK_STATE_FAILED,
		CreatedAt:    timestamppb.New(time.Now().Add(-2 * time.Minute)),
		CompletedAt:  timestamppb.Now(),
		Metadata:     map[string]string{"plan_name": "夜间回归", "plan_stage": "全量"},
	}
	run := &proto.RunRecord{
		TaskId:    task.Id,
		ReportUrl: "/runs/task_msg_1/index.html",
		Summary:   &proto.RunSummary{TotalRequests: 1000, FailedRequests: 12, SuccessRate: 98.8, Qps: 120, P95Ms: 88, P99Ms: 130},
	}

	title, markdown := buildTaskNotifyMessage(task, run)
	if !strings.Contains(title, "压测失败") {
		t.Fatalf("标题应体现失败: %s", title)
	}
	for _, want := range []string{"task_msg_1", "夜间回归", "全量", "98.80%", "查看报告"} {
		if !strings.Contains(markdown, want) {
			t.Fatalf("消息缺少 %q：\n%s", want, markdown)
		}
	}
}
