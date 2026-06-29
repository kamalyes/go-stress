/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-07-05 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-07-05 00:00:00
 * @FilePath: \go-stress\distributed\master\notify.go
 * @Description: 通知机器人：群机器人渠道配置、任务终态推送与投递记录
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package notify

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/kamalyes/go-logger"
	proto "github.com/kamalyes/go-stress/apis"
	"github.com/kamalyes/go-stress/internal/infra/notify"
	repo "github.com/kamalyes/go-stress/internal/repository"
)

// 通知模块的容量与存储约定
//
//	notify.json   文件模式下的渠道配置（webhook 视为凭证，权限 0600，不上报明文）；
//	              接了数据库则落 ops.documents 的 notify 命名空间
//
// 投递记录只放内存：排障看的是「刚才那条发出去没有」，
// 落盘反而会把 webhook 的错误响应长期留在卷里
const (
	notifyFileName = "notify.json"

	// DefaultFileName 通知配置默认文件名，装配层拼路径时共用 | [EN] default notify config file name
	DefaultFileName      = notifyFileName
	NotifyMaxChannels    = 8
	notifyMaxDeliveries  = 50
	notifySendTimeout    = 8 * time.Second
	notifyMaskKeepLength = 4
)

// 投递事件：前三个来自任务终态，test 是手动测试
//
// 导出给传输层做枚举映射：事件字符串只在这里定义一次，
// proto 的 NotifyEvent 与投递记录共用同一份取值
//
// [EN] Delivery events: the first three come from terminal task states and test is a manual probe.
// [EN] Exported so the transport layer can map them: the strings are defined once here and shared by the
// [EN] proto NotifyEvent enum and the delivery records.
const (
	NotifyEventTaskCompleted = "task_completed"
	NotifyEventTaskFailed    = "task_failed"
	NotifyEventTaskStopped   = "task_stopped"
	NotifyEventTest          = "test"
)

// NotifyChannel 一个群机器人渠道
type NotifyChannel struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Kind    string `json:"kind"` // dingtalk | wecom
	URL     string `json:"url"`  // webhook 地址；读接口返回掩码
	On      string `json:"on"`   // always 每轮都发 | failure 仅失败时发
	Enabled bool   `json:"enabled"`
}

// NotifySettings 通知总配置
type NotifySettings struct {
	Enabled   bool            `json:"enabled"`
	Channels  []NotifyChannel `json:"channels"`
	UpdatedAt time.Time       `json:"updated_at,omitempty"`
}

// NotifyDelivery 一次投递记录
type NotifyDelivery struct {
	ID        int64     `json:"id"`
	At        time.Time `json:"at"`
	Channel   string    `json:"channel"`
	Kind      string    `json:"kind"`
	Event     string    `json:"event"`
	TaskID    string    `json:"task_id,omitempty"`
	OK        bool      `json:"ok"`
	Error     string    `json:"error,omitempty"`
	LatencyMS int64     `json:"latency_ms"`
	Title     string    `json:"title,omitempty"`
}

// NotifyStore 通知配置与投递记录
type NotifyStore struct {
	docs   repo.Document
	logger logger.ILogger

	mu         sync.Mutex
	settings   NotifySettings
	deliveries []NotifyDelivery
	seq        int64
}

// NewNotifyStore 创建文件存储的通知库（单机与单测用）
func NewNotifyStore(path string, log logger.ILogger) *NotifyStore {
	return newNotifyStore(repo.NewFileDocument(path), log)
}

// NewDocumentStore 由具体存储实现构造通知库（装配层按是否配置数据库选择文档实现）
//
// [EN] Builds the notification store from a document implementation chosen by the assembly layer.
func NewDocumentStore(docs repo.Document, log logger.ILogger) *NotifyStore {
	return newNotifyStore(docs, log)
}

// newNotifyStore 由具体存储实现构造通知库并载入已有配置
func newNotifyStore(docs repo.Document, log logger.ILogger) *NotifyStore {
	if log == nil {
		log = logger.NewEmptyLogger()
	}
	store := &NotifyStore{docs: docs, logger: log}
	store.load()
	return store
}

// Path 配置存储位置
func (s *NotifyStore) Path() string { return s.docs.Location() }

// load 读取已保存的渠道配置
func (s *NotifyStore) load() {
	data, err := s.docs.Load(context.Background())
	if err != nil {
		s.logger.WarnKV("读取通知配置失败", "location", s.docs.Location(), "error", err)
		return
	}
	if data == "" {
		return
	}
	var settings NotifySettings
	if err := json.Unmarshal([]byte(data), &settings); err != nil {
		s.logger.WarnKV("通知配置损坏，已忽略", "location", s.docs.Location(), "error", err)
		return
	}
	s.settings = settings
}

// Settings 返回渠道配置（webhook 已掩码），供控制台展示
func (s *NotifyStore) Settings() NotifySettings {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.maskedSettingsLocked()
}

// maskedSettingsLocked 生成掩码后的配置视图（调用方须持有 s.mu）
//
// Save 在锁内也要返回这份视图：直接调 Settings 会二次加锁而死锁
func (s *NotifyStore) maskedSettingsLocked() NotifySettings {
	out := NotifySettings{
		Enabled:   s.settings.Enabled,
		UpdatedAt: s.settings.UpdatedAt,
		Channels:  make([]NotifyChannel, 0, len(s.settings.Channels)),
	}
	for _, ch := range s.settings.Channels {
		cp := ch
		cp.URL = maskWebhook(ch.URL)
		out.Channels = append(out.Channels, cp)
	}
	return out
}

// Save 保存渠道配置；URL 为空或仍是掩码时沿用原值
func (s *NotifyStore) Save(in NotifySettings) (NotifySettings, error) {
	if len(in.Channels) > NotifyMaxChannels {
		return NotifySettings{}, fmt.Errorf("机器人数量超过上限 %d", NotifyMaxChannels)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	previous := make(map[string]NotifyChannel, len(s.settings.Channels))
	for _, ch := range s.settings.Channels {
		previous[ch.ID] = ch
	}

	channels := make([]NotifyChannel, 0, len(in.Channels))
	seen := make(map[string]struct{}, len(in.Channels))
	for index, ch := range in.Channels {
		ch.Name = strings.TrimSpace(ch.Name)
		if ch.Name == "" {
			ch.Name = fmt.Sprintf("机器人 %d", index+1)
		}
		ch.Kind = normalizeNotifyKind(ch.Kind)
		if ch.Kind == "" {
			return NotifySettings{}, fmt.Errorf("渠道 %q 的类型只支持 dingtalk / wecom", ch.Name)
		}
		on := strings.TrimSpace(strings.ToLower(ch.On))
		switch on {
		case "":
			on = notify.OnAlways
		case notify.OnAlways, notify.OnFailure:
		default:
			return NotifySettings{}, fmt.Errorf("渠道 %q 的触发条件只支持 always / failure", ch.Name)
		}
		ch.On = on

		// 掩码回传是「显示值」而不是「真实值」：保存时原样带回表示没改
		raw := strings.TrimSpace(ch.URL)
		if raw == "" || strings.Contains(raw, "***") {
			if old, ok := previous[ch.ID]; ok {
				raw = old.URL
			}
		}
		if err := validateWebhookURL(raw); err != nil {
			return NotifySettings{}, fmt.Errorf("渠道 %q：%w", ch.Name, err)
		}
		ch.URL = raw

		if ch.ID == "" {
			ch.ID = fmt.Sprintf("ch_%d", time.Now().UnixNano()+int64(index))
		}
		if _, dup := seen[ch.ID]; dup {
			return NotifySettings{}, fmt.Errorf("渠道 ID 重复: %s", ch.ID)
		}
		seen[ch.ID] = struct{}{}
		channels = append(channels, ch)
	}

	s.settings = NotifySettings{
		Enabled:   in.Enabled,
		Channels:  channels,
		UpdatedAt: time.Now(),
	}
	if err := s.saveFile(); err != nil {
		return NotifySettings{}, err
	}
	return s.maskedSettingsLocked(), nil
}

// saveFile 覆盖保存配置（调用方须持有 s.mu）
//
// webhook 等同于凭证：文件实现写 0600，数据库实现落 ops.documents
func (s *NotifyStore) saveFile() error {
	data, err := json.MarshalIndent(s.settings, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化通知配置失败: %w", err)
	}
	if err := s.docs.Save(context.Background(), string(data)); err != nil {
		return fmt.Errorf("保存通知配置失败: %w", err)
	}
	return nil
}

// Deliveries 最近的投递记录（最新在前）
func (s *NotifyStore) Deliveries() []NotifyDelivery {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]NotifyDelivery, len(s.deliveries))
	for i, item := range s.deliveries {
		out[len(s.deliveries)-1-i] = item
	}
	return out
}

// record 记录一次投递（最新的在前，超出容量丢最旧的）
func (s *NotifyStore) record(item NotifyDelivery) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.seq++
	item.ID = s.seq
	if item.At.IsZero() {
		item.At = time.Now()
	}
	s.deliveries = append(s.deliveries, item)
	if len(s.deliveries) > notifyMaxDeliveries {
		s.deliveries = s.deliveries[len(s.deliveries)-notifyMaxDeliveries:]
	}
}

// SendTest 给指定渠道发一条测试消息；未保存的定义也可以直接试
func (s *NotifyStore) SendTest(ctx context.Context, channel NotifyChannel) (NotifyDelivery, error) {
	s.mu.Lock()
	var saved *NotifyChannel
	for i := range s.settings.Channels {
		if s.settings.Channels[i].ID == channel.ID {
			cp := s.settings.Channels[i]
			saved = &cp
			break
		}
	}
	s.mu.Unlock()

	kind := normalizeNotifyKind(channel.Kind)
	if kind == "" {
		kind = notify.KindDingTalk
	}
	raw := strings.TrimSpace(channel.URL)
	if (raw == "" || strings.Contains(raw, "***")) && saved != nil {
		raw = saved.URL
	}
	if err := validateWebhookURL(raw); err != nil {
		return NotifyDelivery{}, err
	}

	name := strings.TrimSpace(channel.Name)
	if name == "" && saved != nil {
		name = saved.Name
	}
	if name == "" {
		name = "未命名机器人"
	}

	title, markdown := buildTestNotifyMessage(name, kind)
	delivery := s.send(ctx, NotifyChannel{Name: name, Kind: kind, URL: raw}, NotifyEventTest, "", title, markdown)
	return delivery, deliveryError(delivery)
}

// PreviewSample 控制台「消息预览」用的示例消息
//
// 用钉钉模板渲染一条测试消息：预览只是让人看清排版，不涉及任何真实渠道。
//
// [EN] Sample message for the console preview. It renders a test message with the DingTalk template so
// [EN] the layout is visible without touching any real channel.
func (s *NotifyStore) PreviewSample() (string, string) {
	return buildTestNotifyMessage("示例机器人", notify.KindDingTalk)
}

// TaskSource 返回当前任务快照的取数端口，由装配层注入调度队列
//
// [EN] Port returning the current task snapshot, wired by the assembly layer from the task queue.
type TaskSource func() []*proto.Task

// RunLookup 按任务 ID 查运行记录，由装配层注入运行记录存储
//
// [EN] Port looking up a run record by task id, wired by the assembly layer from the run store.
type RunLookup func(taskID string) (*proto.RunRecord, bool)

// WatchTerminal 按秒扫描任务队列，把新结束的任务推给配置好的渠道
//
// 通知属于领域行为，不挂在某条 HTTP 通道上：控制台没打开时任务结束一样要发出去。
// 首次见到只记基线，避免重启后把历史终态重播一遍。
//
// [EN] Scans the task queue once per second and pushes newly terminal tasks to the configured channels.
// [EN] Notification is a domain concern, not tied to any HTTP channel, so a finished task is delivered even
// [EN] when no console is open. First sighting only records a baseline.
func (s *NotifyStore) WatchTerminal(ctx context.Context, tasks TaskSource, getRun RunLookup) {
	if s == nil || tasks == nil {
		return
	}
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()

	seen := make(map[string]proto.TaskState)
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			for _, task := range tasks() {
				if task == nil {
					continue
				}

				previous, known := seen[task.Id]
				seen[task.Id] = task.State
				if !known || previous == task.State || !isTerminalTaskState(task.State) {
					continue
				}

				var run *proto.RunRecord
				if getRun != nil {
					run, _ = getRun(task.Id)
				}
				// 推送失败只记日志，不影响调度与下一次扫描
				s.NotifyTask(ctx, task, run)
			}
		}
	}
}

// isTerminalTaskState 任务是否已经结束
func isTerminalTaskState(state proto.TaskState) bool {
	switch state {
	case proto.TaskState_TASK_STATE_COMPLETED, proto.TaskState_TASK_STATE_FAILED, proto.TaskState_TASK_STATE_STOPPED:
		return true
	default:
		return false
	}
}

// NotifyTask 把任务终态推给所有匹配的渠道
//
// 推送在后台协程里做：webhook 不通时不能拖住控制台的实时通道，
// 但失败要写进投递记录，让页面上看得见「这条没发出去」
func (s *NotifyStore) NotifyTask(ctx context.Context, task *proto.Task, run *proto.RunRecord) {
	if task == nil {
		return
	}
	s.mu.Lock()
	enabled := s.settings.Enabled
	channels := make([]NotifyChannel, 0, len(s.settings.Channels))
	for _, ch := range s.settings.Channels {
		if ch.Enabled {
			channels = append(channels, ch)
		}
	}
	s.mu.Unlock()

	if !enabled || len(channels) == 0 {
		return
	}

	event, passed := notifyEventForTask(task.State)
	if event == "" {
		return
	}
	title, markdown := buildTaskNotifyMessage(task, run)

	for _, ch := range channels {
		// failure 语义与配置文件里的 notify.on 保持一致：只在未通过时发
		if ch.On == notify.OnFailure && passed {
			continue
		}
		go func(channel NotifyChannel) {
			delivery := s.send(context.WithoutCancel(ctx), channel, event, task.Id, title, markdown)
			if !delivery.OK {
				s.logger.WarnKV("任务通知发送失败",
					"task_id", task.Id, "channel", channel.Name, "error", delivery.Error)
			}
		}(ch)
	}
}

// send 发送并记录结果
func (s *NotifyStore) send(ctx context.Context, ch NotifyChannel, event, taskID, title, markdown string) NotifyDelivery {
	started := time.Now()
	err := notify.Send(ctx, notify.Options{
		Kind:    ch.Kind,
		URL:     ch.URL,
		On:      notify.OnAlways,
		Timeout: notifySendTimeout,
	}, title, markdown)

	delivery := NotifyDelivery{
		At:        started,
		Channel:   ch.Name,
		Kind:      ch.Kind,
		Event:     event,
		TaskID:    taskID,
		OK:        err == nil,
		LatencyMS: time.Since(started).Milliseconds(),
		Title:     title,
	}
	if err != nil {
		delivery.Error = err.Error()
	}
	s.record(delivery)
	return delivery
}

// notifyEventForTask 任务状态映射成投递事件与「是否通过」
func notifyEventForTask(state proto.TaskState) (string, bool) {
	switch state {
	case proto.TaskState_TASK_STATE_COMPLETED:
		return NotifyEventTaskCompleted, true
	case proto.TaskState_TASK_STATE_FAILED:
		return NotifyEventTaskFailed, false
	case proto.TaskState_TASK_STATE_STOPPED:
		return NotifyEventTaskStopped, false
	default:
		return "", false
	}
}

// deliveryError 把投递结果转成 error，方便调用方直接返回给页面
func deliveryError(delivery NotifyDelivery) error {
	if delivery.OK {
		return nil
	}
	return fmt.Errorf("%s", delivery.Error)
}

// normalizeNotifyKind 归一化渠道类型
func normalizeNotifyKind(kind string) string {
	switch strings.TrimSpace(strings.ToLower(kind)) {
	case notify.KindDingTalk, "dingding", "ding":
		return notify.KindDingTalk
	case notify.KindWeCom, "wechat", "qywx":
		return notify.KindWeCom
	default:
		return ""
	}
}

// validateWebhookURL 只接受 http(s) 地址
func validateWebhookURL(raw string) error {
	if strings.TrimSpace(raw) == "" {
		return fmt.Errorf("webhook 地址不能为空")
	}
	parsed, err := url.Parse(raw)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") {
		return fmt.Errorf("webhook 地址必须是 http(s) 链接")
	}
	return nil
}

// maskWebhook 掩码 webhook：保留主机与路径，只藏住最后那段密钥
//
// 用手工拼接而不是 url.Values.Encode：Encode 会把 *** 转义成 %2A%2A%2A，
// 控制台看到的掩码就不是星号了，回写时也无法识别「保持原值」
func maskWebhook(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	parsed, err := url.Parse(raw)
	if err != nil {
		return "***"
	}
	if parsed.RawQuery == "" {
		return raw
	}

	parts := strings.Split(parsed.RawQuery, "&")
	for index, part := range parts {
		key, value, found := strings.Cut(part, "=")
		if !found {
			continue
		}
		if decoded, decodeErr := url.QueryUnescape(value); decodeErr == nil {
			value = decoded
		}
		if len(value) <= notifyMaskKeepLength {
			parts[index] = key + "=***"
			continue
		}
		parts[index] = key + "=***" + value[len(value)-notifyMaskKeepLength:]
	}
	parsed.RawQuery = strings.Join(parts, "&")
	return parsed.String()
}

// notifyKindLabel 渠道类型的中文名
func notifyKindLabel(kind string) string {
	if normalizeNotifyKind(kind) == notify.KindWeCom {
		return "企业微信群机器人"
	}
	return "钉钉群机器人"
}

// buildTaskNotifyMessage 构造任务终态消息
func buildTaskNotifyMessage(task *proto.Task, run *proto.RunRecord) (string, string) {
	state := string(task.State)
	label := "压测完成"
	switch task.State {
	case proto.TaskState_TASK_STATE_FAILED:
		label = "压测失败"
	case proto.TaskState_TASK_STATE_STOPPED:
		label = "压测已停止"
	}
	target := task.Target
	if target == "" {
		target = "未知目标"
	}
	title := fmt.Sprintf("%s：%s", label, target)

	lines := []string{
		fmt.Sprintf("## %s", title),
		fmt.Sprintf("- 任务：`%s`", task.Id),
		fmt.Sprintf("- 状态：%s", state),
	}
	if task.Protocol != "" {
		lines = append(lines, fmt.Sprintf("- 协议：%s · 并发 %d", task.Protocol, task.TotalWorkers))
	}
	if task.Metadata != nil {
		if plan := task.Metadata["plan_name"]; plan != "" {
			stage := task.Metadata["plan_stage"]
			if stage != "" {
				plan = plan + " / " + stage
			}
			lines = append(lines, fmt.Sprintf("- 计划：%s", plan))
		}
		if name := task.Metadata["case_name"]; name != "" {
			lines = append(lines, fmt.Sprintf("- 用例：%s", name))
		}
	}
	if run != nil && run.Summary != nil {
		summary := run.Summary
		lines = append(lines,
			fmt.Sprintf("- 成功率：%.2f%%（失败 %d）", summary.SuccessRate, summary.FailedRequests),
			fmt.Sprintf("- QPS：%.2f · P95：%.0fms · P99：%.0fms", summary.Qps, summary.P95Ms, summary.P99Ms),
		)
	}
	if run != nil && run.ReportUrl != "" {
		lines = append(lines, fmt.Sprintf("- [查看报告](%s)", run.ReportUrl))
	}
	if task.CompletedAt != nil && task.CreatedAt != nil {
		lines = append(lines, fmt.Sprintf("- 耗时：%s", TimeOf(task.CompletedAt).Sub(TimeOf(task.CreatedAt)).Truncate(time.Second)))
	}

	return title, strings.Join(lines, "\n")
}

// buildTestNotifyMessage 构造测试消息
func buildTestNotifyMessage(name, kind string) (string, string) {
	title := "通知测试：控制台连通正常"
	lines := []string{
		"## " + title,
		fmt.Sprintf("- 渠道：%s（%s）", name, notifyKindLabel(kind)),
		fmt.Sprintf("- 时间：%s", time.Now().Format("2006-01-02 15:04:05")),
		"- 说明：收到这条说明 webhook 可用，压测结束会按「触发条件」推送结果摘要",
	}
	return title, strings.Join(lines, "\n")
}

// sampleTask 预览用的示例任务：不依赖真实运行，页面打开就能看到消息长相
func sampleTask() (*proto.Task, *proto.RunRecord) {
	now := time.Now()
	task := &proto.Task{
		Id:           "task_demo_0001",
		Protocol:     "http",
		Target:       "https://api.example.com/v1/orders",
		TotalWorkers: 200,
		State:        proto.TaskState_TASK_STATE_COMPLETED,
		CreatedAt:    tsOf(now.Add(-3 * time.Minute)),
		CompletedAt:  tsOf(now),
		Metadata: map[string]string{
			"plan_name":  "每日基线回归",
			"plan_stage": "全量",
		},
	}
	run := &proto.RunRecord{
		TaskId:    task.Id,
		ReportUrl: "/runs/task_demo_0001/index.html",
		Summary: &proto.RunSummary{
			TotalRequests:  1200000,
			FailedRequests: 1200,
			SuccessRate:    99.9,
			Qps:            6666.67,
			P95Ms:          128,
			P99Ms:          240,
		},
	}
	return task, run
}

// PreviewMessage 返回模板生成的示例消息，前端预览与真实推送共用一份文案
func PreviewMessage() (string, string) {
	task, run := sampleTask()
	return buildTaskNotifyMessage(task, run)
}
