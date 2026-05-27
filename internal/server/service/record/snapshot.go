/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\server\service\record\snapshot.go
 * @Description: 录制状态快照与协议转换：模型只服务录制领域，不放进通用 model
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package record

import (
	consolepb "github.com/kamalyes/go-stress/apis/console"
	recorder "github.com/kamalyes/go-stress/internal/infra/record"
)

// RecordSnapshot 某一刻的录制状态
//
// [EN] Traffic recording status at a point in time.
type RecordSnapshot struct {
	Available bool
	Enabled   bool
	Addr      string
	Entries   int
	CertPath  string
	Recent    []recorder.EntryView
}

// ToPB 录制状态转协议
//
// [EN] Converts the recording snapshot into its proto message.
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
