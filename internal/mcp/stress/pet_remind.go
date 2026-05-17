/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 11:15:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 11:15:00
 * @FilePath: \go-stress\mcp\stress\pet_remind.go
 * @Description: 用户随口记的作息提醒：增删查清，到点由控制台小宠物弹提醒
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package stress

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/kamalyes/go-stress/internal/mcp/core"
	"github.com/kamalyes/go-stress/internal/pet"
)

// registerPetRemindTool 注册提醒管理工具
func registerPetRemindTool(s *core.Registry) {
	s.Add(&core.Tool{
		Name: "pet_remind",
		Description: "管理控制台小宠物的到点提醒用户说「提醒我 12 点吃饭」「下午 3 点提醒我摸鱼」「每天 18:00 提醒我下班」时调用，" +
			"不要自己另写定时任务action=add 新增（需 time 与 text）；list 查看；remove 按 id 删除；clear 清空" +
			"到点后 Web 控制台的小宠物会带特效弹出提醒",
		InputSchema: core.Object(map[string]any{
			"action": core.Prop("string", "add / list / remove / clear"),
			"time":   core.Prop("string", "提醒时间 HH:MM，如 12:00"),
			"text":   core.Prop("string", "到点要说的话，如「该炫饭了」"),
			"mood":   core.Prop("string", "可选情绪：lunch / dinner / break / work_start / work_end / overtime，用于选表情"),
			"once":   core.Prop("boolean", "true 表示只提醒一次（默认），false 表示每天重复"),
			"date":   core.Prop("string", "once=true 时可指定日期 YYYY-MM-DD，默认今天"),
			"id":     core.Prop("string", "remove 时必填，提醒 ID"),
		}),
		Call: core.Bind(s, petRemindTool),
	})
}

// petRemindInput pet_remind 入参
type petRemindInput struct {
	Action string `json:"action"`
	Time   string `json:"time"`
	Text   string `json:"text"`
	Mood   string `json:"mood"`
	Once   *bool  `json:"once"`
	Date   string `json:"date"`
	ID     string `json:"id"`
}

func petRemindTool(_ *core.Registry, _ context.Context, args json.RawMessage) (any, error) {
	var in petRemindInput
	if err := json.Unmarshal(args, &in); err != nil {
		return nil, fmt.Errorf("参数解析失败: %w", err)
	}

	action := strings.ToLower(strings.TrimSpace(in.Action))
	if action == "" {
		action = "list"
	}

	switch action {
	case "add":
		once := true
		if in.Once != nil {
			once = *in.Once
		}
		date := strings.TrimSpace(in.Date)
		if once && date == "" {
			date = time.Now().Format("2006-01-02")
		}
		reminders, err := pet.AddReminder(pet.Reminder{
			Time: in.Time,
			Text: in.Text,
			Mood: strings.TrimSpace(in.Mood),
			Once: once,
			Date: date,
		})
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"reminders": reminders,
			"message":   fmt.Sprintf("已记下：%s %s", in.Time, strings.TrimSpace(in.Text)),
			"hint":      "到点后控制台的小宠物会带特效提醒；说「看看我的提醒」可以核对",
		}, nil
	case "remove":
		if strings.TrimSpace(in.ID) == "" {
			return nil, fmt.Errorf("remove 需要 id，先用 action=list 查")
		}
		reminders, err := pet.RemoveReminder(in.ID)
		if err != nil {
			return nil, err
		}
		return map[string]any{"reminders": reminders, "message": "已删除"}, nil
	case "clear":
		if err := pet.ClearReminders(); err != nil {
			return nil, err
		}
		return map[string]any{"reminders": []pet.Reminder{}, "message": "已清空全部提醒"}, nil
	case "list":
		reminders, err := pet.LoadReminders()
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"reminders": reminders,
			"count":     len(reminders),
			"hint":      "时间按 HH:MM 记录；once=true 只提醒一次，false 每天提醒",
		}, nil
	default:
		return nil, fmt.Errorf("不支持的 action：%s（add / list / remove / clear）", in.Action)
	}
}
