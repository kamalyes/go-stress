/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 00:00:00
 * @FilePath: \go-stress\internal\assistant\automation.go
 * @Description: 定时任务与 IM 推送：到点把提示词派发给助手，结果进会话并推送钉钉/企业微信
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/kamalyes/go-stress/internal/infra/notify"
)

const (
	// automationFreqDaily 每天固定时刻触发；automationFreqInterval 按间隔分钟循环
	automationFreqDaily    = "daily"
	automationFreqInterval = "interval"

	automationMaxBody         = 64 << 10
	automationMaxNameRunes    = 60
	automationMaxPromptRunes  = 4000
	automationMinInterval     = 5
	automationMaxInterval     = 7 * 24 * 60
	automationTickInterval    = 20 * time.Second
	automationRunTimeout      = 10 * time.Minute
	automationNotifyTimeout   = 8 * time.Second
	automationSummaryRunes    = 200
	automationNotifyBodyRunes = 1500
	automationFileName        = "automations.json"
	automationDirName         = "automations"
	automationENVFileKey      = "GO_STRESS_AUTOMATIONS_FILE"
	automationSourceScheduled = "scheduled"
	automationSourceManual    = "manual"
)

// automationRunRecord 一次执行的结论，供界面展示与排查
type automationRunRecord struct {
	At        time.Time `json:"at"`
	Status    string    `json:"status"` // ok | error
	SessionID string    `json:"session_id,omitempty"`
	Summary   string    `json:"summary,omitempty"`
	Error     string    `json:"error,omitempty"`
	ElapsedMS int64     `json:"elapsed_ms,omitempty"`
}

// automationItem 一条定时任务：到点把 prompt 交给助手执行
type automationItem struct {
	ID              string               `json:"id"`
	Name            string               `json:"name"`
	Prompt          string               `json:"prompt"`
	Freq            string               `json:"freq"` // daily | interval
	Time            string               `json:"time,omitempty"`
	IntervalMinutes int                  `json:"interval_minutes,omitempty"`
	Enabled         bool                 `json:"enabled"`
	NotifyKind      string               `json:"notify_kind,omitempty"`
	NotifyURL       string               `json:"notify_url,omitempty"`
	CreatedAt       time.Time            `json:"created_at"`
	UpdatedAt       time.Time            `json:"updated_at"`
	NextRunAt       time.Time            `json:"next_run_at"`
	LastRun         *automationRunRecord `json:"last_run,omitempty"`
}

// automationStore 定时任务存储：JSON 落盘，path 为空时只驻留内存（单测场景）
type automationStore struct {
	mu    sync.Mutex
	path  string
	items []automationItem
}

func defaultAutomationPath() string {
	if path := strings.TrimSpace(os.Getenv(automationENVFileKey)); path != "" {
		return path
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return filepath.Join(automationDirName, automationFileName)
	}
	return filepath.Join(home, ".go-stress", automationFileName)
}

func newAutomationStore(path string) *automationStore {
	store := &automationStore{path: path}
	store.loadLocked()
	return store
}

// loadLocked 读取落盘文件；损坏的文件按空列表处理，不阻塞服务启动
func (s *automationStore) loadLocked() {
	if s.path == "" {
		return
	}
	data, err := os.ReadFile(s.path)
	if err != nil {
		return
	}
	var items []automationItem
	if err := json.Unmarshal(data, &items); err != nil {
		return
	}
	s.items = items
}

// saveLocked 写临时文件再改名：避免写到一半崩溃把任务列表写坏
func (s *automationStore) saveLocked() error {
	if s.path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(s.items, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

// List 返回任务副本，调用方改动不会影响存储
func (s *automationStore) List() []automationItem {
	s.mu.Lock()
	defer s.mu.Unlock()
	output := make([]automationItem, len(s.items))
	copy(output, s.items)
	return output
}

// Get 按 ID 取任务
func (s *automationStore) Get(id string) (automationItem, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, item := range s.items {
		if item.ID == id {
			return item, true
		}
	}
	return automationItem{}, false
}

// Upsert 新增或覆盖任务并落盘
func (s *automationStore) Upsert(item automationItem) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.items {
		if s.items[i].ID == item.ID {
			s.items[i] = item
			return s.saveLocked()
		}
	}
	s.items = append(s.items, item)
	return s.saveLocked()
}

// Delete 删除任务并落盘
func (s *automationStore) Delete(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.items {
		if s.items[i].ID == id {
			s.items = append(s.items[:i], s.items[i+1:]...)
			return s.saveLocked()
		}
	}
	return nil
}

// automationInput 保存接口入参；指针字段用于区分「没传」与「传了零值」
type automationInput struct {
	Action          string `json:"action"`
	ID              string `json:"id"`
	Name            string `json:"name"`
	Prompt          string `json:"prompt"`
	Freq            string `json:"freq"`
	Time            string `json:"time"`
	IntervalMinutes int    `json:"interval_minutes"`
	Enabled         *bool  `json:"enabled"`
	NotifyKind      string `json:"notify_kind"`
	NotifyURL       string `json:"notify_url"`
}

func newAutomationID() string {
	buf := make([]byte, 4)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Sprintf("auto-%d", time.Now().UnixNano())
	}
	return "auto-" + hex.EncodeToString(buf)
}

// nextAutomationRun 计算下一次触发时间：每日按 HH:MM 对齐，间隔从当前时间往后推
func nextAutomationRun(item automationItem, from time.Time) time.Time {
	if item.Freq == automationFreqInterval {
		minutes := item.IntervalMinutes
		if minutes <= 0 {
			minutes = automationMinInterval
		}
		return from.Add(time.Duration(minutes) * time.Minute)
	}
	parsed, err := time.Parse("15:04", strings.TrimSpace(item.Time))
	if err != nil {
		return from.Add(24 * time.Hour)
	}
	next := time.Date(from.Year(), from.Month(), from.Day(), parsed.Hour(), parsed.Minute(), 0, 0, from.Location())
	if !next.After(from) {
		next = next.AddDate(0, 0, 1)
	}
	return next
}

// normalizeAutomationInput 校验并归一化保存入参；existing 为空表示新建
func normalizeAutomationInput(input automationInput, existing *automationItem, now time.Time) (automationItem, error) {
	item := automationItem{Enabled: true}
	if existing != nil {
		item = *existing
	}
	item.ID = strings.TrimSpace(input.ID)
	item.Prompt = strings.TrimSpace(input.Prompt)
	if item.Prompt == "" {
		return automationItem{}, fmt.Errorf("提示词不能为空")
	}
	if len([]rune(item.Prompt)) > automationMaxPromptRunes {
		return automationItem{}, fmt.Errorf("提示词不能超过 %d 字", automationMaxPromptRunes)
	}
	item.Name = strings.TrimSpace(input.Name)
	if item.Name == "" {
		item.Name = deriveAutomationName(item.Prompt)
	}
	if len([]rune(item.Name)) > automationMaxNameRunes {
		item.Name = firstRunes(item.Name, automationMaxNameRunes)
	}

	freq := strings.ToLower(strings.TrimSpace(input.Freq))
	if freq == "" {
		freq = automationFreqDaily
	}
	item.Freq = freq
	switch freq {
	case automationFreqDaily:
		parsed, err := time.Parse("15:04", strings.TrimSpace(input.Time))
		if err != nil {
			return automationItem{}, fmt.Errorf("每日触发需要 HH:MM 格式的时间")
		}
		item.Time = parsed.Format("15:04")
		item.IntervalMinutes = 0
	case automationFreqInterval:
		minutes := input.IntervalMinutes
		if minutes < automationMinInterval || minutes > automationMaxInterval {
			return automationItem{}, fmt.Errorf("间隔需在 %d 到 %d 分钟之间", automationMinInterval, automationMaxInterval)
		}
		item.IntervalMinutes = minutes
		item.Time = ""
	default:
		return automationItem{}, fmt.Errorf("不支持的触发频率 %q", input.Freq)
	}

	item.NotifyKind = strings.ToLower(strings.TrimSpace(input.NotifyKind))
	item.NotifyURL = strings.TrimSpace(input.NotifyURL)
	if item.NotifyURL == "" {
		item.NotifyKind = ""
	} else {
		options := notify.Options{Kind: item.NotifyKind, URL: item.NotifyURL}
		if err := options.Validate(); err != nil {
			return automationItem{}, err
		}
		if item.NotifyKind == "" {
			item.NotifyKind = notify.KindDingTalk
		}
	}

	if input.Enabled != nil {
		item.Enabled = *input.Enabled
	}
	item.UpdatedAt = now
	if item.CreatedAt.IsZero() {
		item.CreatedAt = now
	}
	if item.ID == "" {
		item.ID = newAutomationID()
	}
	if item.Enabled {
		item.NextRunAt = nextAutomationRun(item, now)
	} else {
		// 关闭状态下不保留排期，重新开启时再按当前时间计算
		item.NextRunAt = time.Time{}
	}
	return item, nil
}

// deriveAutomationName 没填名称时取提示词首行前 24 字，避免列表里一片「新任务」
func deriveAutomationName(prompt string) string {
	line := prompt
	if index := strings.IndexAny(line, "\r\n"); index >= 0 {
		line = line[:index]
	}
	line = strings.TrimSpace(line)
	if len([]rune(line)) > 24 {
		line = firstRunes(line, 24)
	}
	if line == "" {
		return "定时任务"
	}
	return line
}

// HandleAutomations 定时任务接口：GET 列表；POST 创建/更新/删除/开关/立即执行
func (s *Service) HandleAutomations(w http.ResponseWriter, r *http.Request) {
	if s.automations == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]any{"error": "定时任务未启用"})
		return
	}
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]any{"automations": s.automations.List()})
	case http.MethodPost:
		body, err := io.ReadAll(io.LimitReader(r.Body, automationMaxBody))
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "读取请求体失败"})
			return
		}
		var input automationInput
		if err := json.Unmarshal(body, &input); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请求体解析失败"})
			return
		}
		now := s.now()
		id := strings.TrimSpace(input.ID)
		switch strings.ToLower(strings.TrimSpace(input.Action)) {
		case "delete":
			if id == "" {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": "缺少 id"})
				return
			}
			if err := s.automations.Delete(id); err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"ok": true})
		case "toggle":
			existing, ok := s.automations.Get(id)
			if !ok {
				writeJSON(w, http.StatusNotFound, map[string]any{"error": "任务不存在"})
				return
			}
			existing.Enabled = !existing.Enabled
			existing.UpdatedAt = now
			if existing.Enabled {
				existing.NextRunAt = nextAutomationRun(existing, now)
			}
			if err := s.automations.Upsert(existing); err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"automation": existing})
		case "run":
			if _, ok := s.automations.Get(id); !ok {
				writeJSON(w, http.StatusNotFound, map[string]any{"error": "任务不存在"})
				return
			}
			started := s.startAutomation(id, automationSourceManual)
			writeJSON(w, http.StatusOK, map[string]any{"ok": true, "started": started})
		case "create", "update", "":
			var existing *automationItem
			if id != "" {
				if found, ok := s.automations.Get(id); ok {
					existing = &found
					input.ID = id
				} else if strings.EqualFold(input.Action, "update") {
					writeJSON(w, http.StatusNotFound, map[string]any{"error": "任务不存在"})
					return
				}
			}
			item, err := normalizeAutomationInput(input, existing, now)
			if err != nil {
				writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
				return
			}
			if err := s.automations.Upsert(item); err != nil {
				writeJSON(w, http.StatusInternalServerError, map[string]any{"error": err.Error()})
				return
			}
			writeJSON(w, http.StatusOK, map[string]any{"automation": item})
		default:
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "不支持的操作: " + input.Action})
		}
	default:
		w.Header().Set("Allow", "GET, POST")
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "只支持 GET / POST"})
	}
}

// StartAutomations 启动定时调度循环：控制台启动后调用一次
func (s *Service) StartAutomations() {
	if s.automations == nil {
		return
	}
	s.automationMu.Lock()
	if s.automationStop != nil {
		s.automationMu.Unlock()
		return
	}
	stop := make(chan struct{})
	s.automationStop = stop
	s.automationMu.Unlock()

	go func() {
		ticker := time.NewTicker(automationTickInterval)
		defer ticker.Stop()
		for {
			select {
			case <-stop:
				return
			case now := <-ticker.C:
				s.automationTick(now)
			}
		}
	}()
}

// StopAutomations 停止调度循环：服务退出时回收
func (s *Service) StopAutomations() {
	s.automationMu.Lock()
	defer s.automationMu.Unlock()
	if s.automationStop != nil {
		close(s.automationStop)
		s.automationStop = nil
	}
}

// automationTick 检查到期任务并触发：同一任务运行中不重复派发
func (s *Service) automationTick(now time.Time) {
	if s.automations == nil {
		return
	}
	for _, item := range s.automations.List() {
		if !item.Enabled || item.NextRunAt.IsZero() || item.NextRunAt.After(now) {
			continue
		}
		s.startAutomation(item.ID, automationSourceScheduled)
	}
}

// startAutomation 异步执行一条任务；返回是否真正启动（运行中会跳过）
func (s *Service) startAutomation(id, source string) bool {
	s.automationMu.Lock()
	if s.automationRunning == nil {
		s.automationRunning = make(map[string]bool, 4)
	}
	if s.automationRunning[id] {
		s.automationMu.Unlock()
		return false
	}
	s.automationRunning[id] = true
	s.automationMu.Unlock()

	go func() {
		defer func() {
			s.automationMu.Lock()
			delete(s.automationRunning, id)
			s.automationMu.Unlock()
		}()
		s.executeAutomation(id, source)
	}()
	return true
}

// executeAutomation 跑一条任务：调用助手的完整会话流程，落盘会话、记录结果并推送 IM
func (s *Service) executeAutomation(id, source string) {
	item, ok := s.automations.Get(id)
	if !ok {
		return
	}
	started := s.now()
	question := "【定时任务】" + item.Name + "\n" + item.Prompt
	ctx, cancel := context.WithTimeout(context.Background(), automationRunTimeout)
	defer cancel()

	var collected strings.Builder
	var done Event
	runErr := ""
	err := s.RunSession(withAutomationRun(ctx), []Turn{{Role: "user", Content: question}}, func(event Event) {
		switch event.Type {
		case "text":
			collected.WriteString(event.Delta)
		case "done":
			done = event
		case "error":
			if runErr == "" {
				runErr = event.Message
			}
		}
	})
	if err != nil && runErr == "" {
		runErr = err.Error()
	}
	final := strings.TrimSpace(done.Answer)
	if final == "" {
		final = strings.TrimSpace(collected.String())
	}
	elapsed := time.Since(started).Milliseconds()

	record := automationRunRecord{
		At:        started,
		Status:    "ok",
		ElapsedMS: elapsed,
		Summary:   summarizeAutomation(final, automationSummaryRunes),
	}
	if runErr != "" || final == "" {
		record.Status = "error"
		record.Error = runErr
		if record.Error == "" {
			record.Error = "没有产出内容"
		}
	}
	if final != "" {
		saved, saveErr := s.AppendSessionResult("", SessionTurnInput{
			Question:  question,
			Answer:    final,
			Steps:     done.Steps,
			ToolCalls: done.ToolCalls,
			ElapsedMS: elapsed,
			Usage:     done.Usage,
			Direct:    done.Direct,
		})
		if saveErr != nil {
			s.log.WarnKV("定时任务保存会话失败", "id", item.ID, "error", saveErr)
		} else {
			record.SessionID = saved.ID
		}
	}

	// 推送结果到钉钉/企业微信；通知失败只记日志，不改变任务本身的成败
	if err := s.notifyAutomation(ctx, item, record, final, source); err != nil {
		s.log.WarnKV("定时任务通知发送失败", "id", item.ID, "error", err)
	}

	// 运行期间用户可能改过配置：重读最新再只写结果与下次触发时间
	if latest, ok := s.automations.Get(id); ok {
		latest.LastRun = &record
		latest.NextRunAt = nextAutomationRun(latest, s.now())
		if err := s.automations.Upsert(latest); err != nil {
			s.log.WarnKV("定时任务结果落盘失败", "id", id, "error", err)
		}
	}
	s.log.InfoKV("定时任务执行完成", "id", item.ID, "name", item.Name,
		"status", record.Status, "elapsed_ms", elapsed)
}

// notifyAutomation 把本轮结论推送到配置的机器人；未配置时直接返回
func (s *Service) notifyAutomation(ctx context.Context, item automationItem, record automationRunRecord, answer, source string) error {
	if strings.TrimSpace(item.NotifyURL) == "" {
		return nil
	}
	statusLabel := "已达标"
	if record.Status != "ok" {
		statusLabel = "执行失败"
	}
	sourceLabel := "定时触发"
	if source == automationSourceManual {
		sourceLabel = "手动触发"
	}
	var b strings.Builder
	b.WriteString("### ⏰ " + item.Name + "\n")
	b.WriteString(fmt.Sprintf("- 状态: %s（%s）\n", statusLabel, sourceLabel))
	b.WriteString(fmt.Sprintf("- 耗时: %.1fs\n", float64(record.ElapsedMS)/1000))
	if record.SessionID != "" {
		b.WriteString("- 会话: `" + record.SessionID + "`\n")
	}
	if record.Error != "" {
		b.WriteString("- 错误: " + firstRunes(record.Error, 300) + "\n")
	}
	if strings.TrimSpace(answer) != "" {
		b.WriteString("\n" + firstRunes(strings.TrimSpace(answer), automationNotifyBodyRunes))
	}
	return notify.Send(ctx, notify.Options{
		Kind:    item.NotifyKind,
		URL:     item.NotifyURL,
		Timeout: automationNotifyTimeout,
	}, "Go-Stress 定时任务: "+item.Name, b.String())
}

// summarizeAutomation 压缩成一句话摘要：换行压成空格，超长截断
func summarizeAutomation(text string, limit int) string {
	clean := strings.Join(strings.Fields(text), " ")
	if len([]rune(clean)) <= limit {
		return clean
	}
	return firstRunes(clean, limit)
}

// automationRunKey 标记当前轮由定时任务发起：无人值守时按工具自动放行处理
type automationRunKey struct{}

func withAutomationRun(ctx context.Context) context.Context {
	return context.WithValue(ctx, automationRunKey{}, true)
}

func isAutomationRun(ctx context.Context) bool {
	value, _ := ctx.Value(automationRunKey{}).(bool)
	return value
}
