/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\server\service\record\service_record.go
 * @Description: RecordService 的 RPC 实现：领域调用 + 转换 + 业务错误映射，不直接碰 HTTP
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package record

import (
	"context"
	"errors"

	consolepb "github.com/kamalyes/go-stress/apis/console"
	bizerr "github.com/kamalyes/go-stress/internal/server/error"
)

const (
	// RecordCAURL 根证书下载地址：浏览器装上它才能解密 HTTPS 录制
	// [EN] Where the root certificate is downloaded from
	RecordCAURL = "/api/v1/record/ca"
	// RecordCAFilename 根证书下载时的建议文件名
	// [EN] Suggested file name for the root certificate
	RecordCAFilename = "go-stress-record-ca.pem"
)

var _ consolepb.RecordServiceServer = (*Service)(nil)

// currentStatus 读取并转换当前录制状态
func (s *Service) currentStatus() (*consolepb.RecordStatus, error) {
	status, err := s.Snapshot().ToPB(RecordCAURL)
	if err != nil {
		return nil, bizerr.InternalError.Wrap(err)
	}
	return status, nil
}

// recordError 把录制领域的失败映射成业务错误码
// [EN] Maps expected recording failures onto business error codes
func recordError(err error) error {
	switch {
	case err == nil:
		return nil
	case errors.Is(err, ErrUnavailable):
		return bizerr.RecordUnavailable.Wrap(err)
	case errors.Is(err, ErrEntryNotFound):
		return bizerr.RecordEntryNotFound.Wrap(err)
	case errors.Is(err, ErrCertUnavailable):
		return bizerr.RecordCertUnavailable.Wrap(err)
	default:
		return bizerr.InternalError.Wrap(err)
	}
}

// RecordStatus 查询录制状态
// [EN] Recording status
func (s *Service) RecordStatus(context.Context, *consolepb.RecordStatusRequest) (*consolepb.RecordStatusResponse, error) {
	status, err := s.currentStatus()
	if err != nil {
		return nil, err
	}
	return &consolepb.RecordStatusResponse{Status: status}, nil
}

// RecordStart 开始录制
// [EN] Turns recording on
func (s *Service) RecordStart(context.Context, *consolepb.RecordStartRequest) (*consolepb.RecordStartResponse, error) {
	if err := s.Enable(); err != nil {
		return nil, recordError(err)
	}
	status, err := s.currentStatus()
	if err != nil {
		return nil, err
	}
	return &consolepb.RecordStartResponse{Status: status}, nil
}

// RecordStop 停止录制
// [EN] Turns recording off
func (s *Service) RecordStop(context.Context, *consolepb.RecordStopRequest) (*consolepb.RecordStopResponse, error) {
	if err := s.Disable(); err != nil {
		return nil, recordError(err)
	}
	status, err := s.currentStatus()
	if err != nil {
		return nil, err
	}
	return &consolepb.RecordStopResponse{Status: status}, nil
}

// RecordClear 清空已录制内容
// [EN] Drops everything captured so far
func (s *Service) RecordClear(context.Context, *consolepb.RecordClearRequest) (*consolepb.RecordClearResponse, error) {
	if err := s.Clear(); err != nil {
		return nil, recordError(err)
	}
	status, err := s.currentStatus()
	if err != nil {
		return nil, err
	}
	return &consolepb.RecordClearResponse{Status: status}, nil
}

// RecordEntry 单条录制记录详情
// [EN] One captured entry with full bodies
func (s *Service) RecordEntry(_ context.Context, req *consolepb.RecordEntryRequest) (*consolepb.RecordEntryResponse, error) {
	seq := int(req.GetSeq())
	if seq <= 0 {
		return nil, bizerr.RecordSeqInvalid.Err()
	}
	entry, err := s.Entry(seq)
	if err != nil {
		return nil, recordError(err)
	}
	out, err := entry.ToDetail()
	if err != nil {
		return nil, bizerr.InternalError.Wrap(err)
	}
	return out, nil
}

// RecordEntryDelete 删除单条录制记录
// [EN] Deletes one captured entry
func (s *Service) RecordEntryDelete(_ context.Context, req *consolepb.RecordEntryDeleteRequest) (*consolepb.RecordEntryDeleteResponse, error) {
	seq := int(req.GetSeq())
	if seq <= 0 {
		return nil, bizerr.RecordSeqInvalid.Err()
	}
	if err := s.Delete(seq); err != nil {
		return nil, recordError(err)
	}
	status, err := s.currentStatus()
	if err != nil {
		return nil, err
	}
	return &consolepb.RecordEntryDeleteResponse{Status: status}, nil
}

// RecordSnapshot 导出 HAR
// [EN] Exports captured traffic as HAR
func (s *Service) RecordSnapshot(context.Context, *consolepb.RecordSnapshotRequest) (*consolepb.RecordSnapshotResponse, error) {
	payload, err := s.HAR()
	if err != nil {
		return nil, recordError(err)
	}
	return &consolepb.RecordSnapshotResponse{Har: string(payload)}, nil
}

// RecordCA 下载根证书
// [EN] Returns the root certificate
func (s *Service) RecordCA(context.Context, *consolepb.RecordCARequest) (*consolepb.RecordCAResponse, error) {
	pem, err := s.CACert()
	if err != nil {
		return nil, recordError(err)
	}
	return &consolepb.RecordCAResponse{Pem: string(pem), Filename: RecordCAFilename}, nil
}
