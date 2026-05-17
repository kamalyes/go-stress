/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\internal\server\service\record\service.go
 * @Description: 流量录制领域服务：录制代理的生命周期、开关与录制结果读取
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */

// Package record 承载流量录制领域
//
// 代理本身只管「转发 + 记一条」（internal/infra/record），这里补上领域语义：
// 什么时候开、什么时候关、状态怎么读、记录找不到时怎么表达，都由本包决定；
// 传输层只做参数校验与状态码映射，不再直接持有代理
//
// [EN] Package record owns the traffic-recording domain. The proxy in
// [EN] internal/infra/record only forwards and captures; this package decides when
// [EN] recording is on, how state is read and how "entry missing" is expressed.
// [EN] The transport layer only validates input and maps status codes.
package record

import (
	"context"
	"errors"

	"github.com/kamalyes/go-logger"
	consolepb "github.com/kamalyes/go-stress/apis/console"
	recorder "github.com/kamalyes/go-stress/internal/infra/record"
	"github.com/kamalyes/go-stress/internal/model"
)

// 录制领域的可预期失败
//
// 传输层据此映射状态码：不可用回 503、记录不存在回 404，不必再各写一份判断。
//
// [EN] Expected failures of the domain, mapped to status codes by the transport:
// [EN] unavailable becomes 503 and a missing entry becomes 404.
var (
	// ErrUnavailable 录制代理未启用（Master 未配置 -record-port 或启动失败）
	// [EN] The proxy is unavailable: no -record-port configured, or it failed to start
	ErrUnavailable = errors.New("录制代理未启用：Master 启动时需指定 -record-port（如 8899）")
	// ErrEntryNotFound 该条录制记录已不存在（被删除、被清空或被容量截断）
	// [EN] The entry is gone: deleted, cleared or evicted by the capacity limit
	ErrEntryNotFound = errors.New("该录制记录已不存在（可能已被删除或清空）")
	// ErrCertUnavailable 根证书尚未生成
	// [EN] The root certificate has not been generated yet
	ErrCertUnavailable = errors.New("根证书尚未生成")
)

// 列表接口返回的最近记录条数：够前端首屏用，又不会把整屏记录全塞进状态接口
const recentLimit = 50

// Settings 录制代理的启动参数
//
// 只有装配层需要它：端口为 0 表示不启用录制，代理监听地址默认回环
//
// [EN] Startup settings of the proxy. Port 0 disables recording and the bind address defaults to loopback.
type Settings struct {
	Bind  string // 监听地址，空表示 127.0.0.1
	Port  int    // 监听端口，0 表示不启用
	CADir string // 根证书目录，空表示默认目录
}

// Service 录制领域服务
type Service struct {
	consolepb.UnimplementedRecordServiceServer

	proxy  *recorder.Proxy
	logger logger.ILogger
}

// New 按配置启动录制代理
//
// 端口未配置、端口被占用或根证书无法落盘时只告警并返回不可用的服务：
// 录制是辅助能力，不能因为它起不来就挡住 Master 的管理端
//
// [EN] Starts the proxy from settings. A missing port, a busy port or an unwritable CA
// [EN] directory only logs a warning and yields an unavailable service: recording must
// [EN] never keep the console from starting.
func New(settings Settings, log logger.ILogger) *Service {
	service := &Service{logger: log}
	if settings.Port <= 0 {
		return service
	}

	proxy, err := recorder.New(recorder.Options{
		Bind:   settings.Bind,
		Port:   settings.Port,
		CADir:  settings.CADir,
		Logger: log,
	})
	if err != nil {
		log.WarnKV("录制代理初始化失败，录制功能不可用", "error", err)
		return service
	}
	if err := proxy.Start(); err != nil {
		log.WarnKV("录制代理启动失败，录制功能不可用", "port", settings.Port, "error", err)
		return service
	}
	service.proxy = proxy
	return service
}

// Close 停止录制代理
// [EN] Stops the proxy
func (s *Service) Close(ctx context.Context) error {
	if s == nil || s.proxy == nil {
		return nil
	}
	return s.proxy.Stop(ctx)
}

// Snapshot 读取当前录制状态；代理不可用时 Available 为 false
// [EN] Reads the current state; Available is false when the proxy never started
func (s *Service) Snapshot() model.RecordSnapshot {
	if s == nil || s.proxy == nil {
		return model.RecordSnapshot{}
	}
	status := s.proxy.Status(recentLimit)
	return model.RecordSnapshot{
		Available: true,
		Enabled:   status.Enabled,
		Addr:      status.Addr,
		Entries:   status.Entries,
		CertPath:  status.CertPath,
		Recent:    status.Recent,
	}
}

// Enable 开始录制
// [EN] Turns recording on
func (s *Service) Enable() error {
	if s == nil || s.proxy == nil {
		return ErrUnavailable
	}
	s.proxy.SetEnabled(true)
	s.logger.Info("🎥 录制已开启")
	return nil
}

// Disable 停止录制：代理继续转发，只是不再记录
// [EN] Turns recording off; the proxy keeps forwarding but stops capturing
func (s *Service) Disable() error {
	if s == nil || s.proxy == nil {
		return ErrUnavailable
	}
	s.proxy.SetEnabled(false)
	s.logger.Info("🎥 录制已停止")
	return nil
}

// Clear 清空已录制内容
// [EN] Drops everything captured so far
func (s *Service) Clear() error {
	if s == nil || s.proxy == nil {
		return ErrUnavailable
	}
	s.proxy.Clear()
	return nil
}

// Entry 取单条录制记录（含完整报文）
// [EN] Reads one captured entry including the full request/response
func (s *Service) Entry(seq int) (recorder.Entry, error) {
	if s == nil || s.proxy == nil {
		return recorder.Entry{}, ErrUnavailable
	}
	entry, ok := s.proxy.EntryAt(seq)
	if !ok {
		return recorder.Entry{}, ErrEntryNotFound
	}
	return entry, nil
}

// Delete 删除单条录制记录
// [EN] Deletes one captured entry
func (s *Service) Delete(seq int) error {
	if s == nil || s.proxy == nil {
		return ErrUnavailable
	}
	if !s.proxy.Delete(seq) {
		return ErrEntryNotFound
	}
	s.logger.InfoKV("🎥 已删除一条录制记录", "seq", seq)
	return nil
}

// HAR 导出已录制内容为 HAR，供导入向导直接消费
// [EN] Exports captured traffic as HAR for the import wizard
func (s *Service) HAR() ([]byte, error) {
	if s == nil || s.proxy == nil {
		return nil, ErrUnavailable
	}
	return s.proxy.HAR(), nil
}

// CACert 根证书 PEM，用于浏览器或系统安装信任
// [EN] Returns the root certificate PEM for the browser or OS trust store
func (s *Service) CACert() ([]byte, error) {
	if s == nil || s.proxy == nil {
		return nil, ErrUnavailable
	}
	pem := s.proxy.CertPEM()
	if len(pem) == 0 {
		return nil, ErrCertUnavailable
	}
	return pem, nil
}
