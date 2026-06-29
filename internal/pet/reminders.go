/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 11:10:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 11:10:00
 * @FilePath: \go-stress\pet\reminders.go
 * @Description: 用户随口记的提醒：落盘到 ~/.go-stress/internal/pet-reminders.json，Web 到点弹提醒
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package pet

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
)

// Reminder 一条提醒
type Reminder struct {
	// ID 自增标识，前端去重与删除都靠它
	ID string `json:"id"`
	// Time 提醒时间，格式 HH:MM
	Time string `json:"time"`
	// Text 到点要说的话
	Text string `json:"text"`
	// Mood 可选情绪：lunch / dinner / work_end / overtime 等，前端据此选表情
	Mood string `json:"mood,omitempty"`
	// Once 是否只提醒一次；默认 true
	Once bool `json:"once"`
	// Date 一次性提醒的日期（YYYY-MM-DD）
	Date string `json:"date,omitempty"`
	// Created 创建时间，便于排查
	Created string `json:"created,omitempty"`
}

// maxReminders 单个文件最多存多少条，防止模型刷屏
const maxReminders = 50

// StorePath 提醒文件路径；可用 GO_STRESS_PET_REMINDERS 覆盖
func StorePath() string {
	if custom := strings.TrimSpace(os.Getenv("GO_STRESS_PET_REMINDERS")); custom != "" {
		return custom
	}
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return filepath.Join(os.TempDir(), "go-stress-pet-reminders.json")
	}
	return filepath.Join(home, ".go-stress", "pet-reminders.json")
}

// LoadReminders 读取全部提醒；文件不存在时返回空列表
func LoadReminders() ([]Reminder, error) {
	raw, err := os.ReadFile(StorePath())
	if err != nil {
		if os.IsNotExist(err) {
			return []Reminder{}, nil
		}
		return nil, err
	}
	var reminders []Reminder
	if err := json.Unmarshal(raw, &reminders); err != nil {
		return nil, fmt.Errorf("提醒文件解析失败: %w", err)
	}
	sortReminders(reminders)
	return reminders, nil
}

// SaveReminders 覆盖写入提醒列表
func SaveReminders(reminders []Reminder) error {
	sortReminders(reminders)
	path := StorePath()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(reminders, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, raw, 0o644)
}

// AddReminder 新增提醒；时间非法直接报错，不猜
func AddReminder(reminder Reminder) ([]Reminder, error) {
	parsed, err := time.Parse("15:04", reminder.Time)
	if err != nil {
		return nil, fmt.Errorf("时间格式要 HH:MM，比如 12:00")
	}
	reminder.Time = parsed.Format("15:04")
	reminder.Text = strings.TrimSpace(reminder.Text)
	if reminder.Text == "" {
		return nil, fmt.Errorf("提醒内容不能为空")
	}
	if reminder.ID == "" {
		reminder.ID = fmt.Sprintf("r%d", time.Now().UnixNano())
	}
	reminder.Created = time.Now().Format(time.RFC3339)

	reminders, err := LoadReminders()
	if err != nil {
		return nil, err
	}
	if len(reminders) >= maxReminders {
		return nil, fmt.Errorf("提醒太多了（上限 %d 条），先删几条", maxReminders)
	}
	reminders = append(reminders, reminder)
	if err := SaveReminders(reminders); err != nil {
		return nil, err
	}
	return reminders, nil
}

// RemoveReminder 按 ID 删除；找不到时返回当前列表
func RemoveReminder(id string) ([]Reminder, error) {
	reminders, err := LoadReminders()
	if err != nil {
		return nil, err
	}
	kept := make([]Reminder, 0, len(reminders))
	for _, reminder := range reminders {
		if reminder.ID != id {
			kept = append(kept, reminder)
		}
	}
	if err := SaveReminders(kept); err != nil {
		return nil, err
	}
	return kept, nil
}

// ClearReminders 清空全部提醒
func ClearReminders() error {
	return SaveReminders([]Reminder{})
}

// sortReminders 按时间升序，同一时间按创建顺序
func sortReminders(reminders []Reminder) {
	sort.SliceStable(reminders, func(i, j int) bool {
		if reminders[i].Time == reminders[j].Time {
			return reminders[i].Created < reminders[j].Created
		}
		return reminders[i].Time < reminders[j].Time
	})
}
