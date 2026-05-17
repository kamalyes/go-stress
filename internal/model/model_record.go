/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\model\model_record.go
 * @Description: 流量录制状态模型与协议转换
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package model

import (
	consolepb "github.com/kamalyes/go-stress/apis/console"
	recorder "github.com/kamalyes/go-stress/internal/infra/record"
)

// RecordSnapshot 某一刻的录制状态
type RecordSnapshot struct {
	Available bool
	Enabled   bool
	Addr      string
	Entries   int
	CertPath  string
	Recent    []recorder.EntryView
}

// ToPB 录制状态转协议
func (s RecordSnapshot) ToPB(caURL string) (*consolepb.RecordStatus, error) {
	recent, err := recorder.EntryViewsToPB(s.Recent)
	if err != nil {
		return nil, err
	}
	return &consolepb.RecordStatus{
		Available: s.Available,
		Enabled:   s.Enabled,
		Addr:      s.Addr,
		Entries:   int32(s.Entries),
		CertPath:  s.CertPath,
		CaUrl:     caURL,
		Recent:    recent,
	}, nil
}
