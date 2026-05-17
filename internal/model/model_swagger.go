/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\model\model_swagger.go
 * @Description: Swagger 定时导入任务模型与协议转换
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package model

import (
	"time"

	consolepb "github.com/kamalyes/go-stress/apis/console"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// SwaggerSchedule 定时导入任务
type SwaggerSchedule struct {
	ID              string    `json:"id"`
	Name            string    `json:"name"`
	SourceURL       string    `json:"source_url"`
	BaseURL         string    `json:"base_url,omitempty"`
	Filter          string    `json:"filter,omitempty"`
	CaseID          string    `json:"case_id"`
	IntervalMinutes int       `json:"interval_minutes"`
	Enabled         bool      `json:"enabled"`
	LastRunAt       time.Time `json:"last_run_at,omitempty"`
	LastError       string    `json:"last_error,omitempty"`
	CreatedAt       time.Time `json:"created_at"`
	UpdatedAt       time.Time `json:"updated_at"`
}

// ToPB 定时导入任务转协议
func (s *SwaggerSchedule) ToPB() *consolepb.SwaggerSchedule {
	if s == nil {
		return nil
	}
	return &consolepb.SwaggerSchedule{
		Id:              s.ID,
		Name:            s.Name,
		SourceUrl:       s.SourceURL,
		BaseUrl:         s.BaseURL,
		Filter:          s.Filter,
		CaseId:          s.CaseID,
		IntervalMinutes: int32(s.IntervalMinutes),
		Enabled:         s.Enabled,
		LastRunAt:       scheduleTimePB(s.LastRunAt),
		LastError:       s.LastError,
		CreatedAt:       scheduleTimePB(s.CreatedAt),
		UpdatedAt:       scheduleTimePB(s.UpdatedAt),
	}
}

func scheduleTimePB(t time.Time) *timestamppb.Timestamp {
	if t.IsZero() {
		return nil
	}
	return timestamppb.New(t)
}
