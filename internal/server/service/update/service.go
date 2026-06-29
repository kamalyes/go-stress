/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\server\service\update\service.go
 * @Description: 控制台更新 RPC：Release 检查、更新记录与校验换装
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package update

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/kamalyes/go-logger"
	consolepb "github.com/kamalyes/go-stress/apis/console"
	coreupdate "github.com/kamalyes/go-stress/internal/core/update"
	"github.com/kamalyes/go-stress/internal/infra/notify"
	"github.com/kamalyes/go-stress/internal/model"
	"github.com/kamalyes/go-stress/internal/repository"
	"github.com/kamalyes/go-stress/internal/server/service/common"
)

// defaultRepo 默认检查的 GitHub 仓库
//
// [EN] Default GitHub repository checked for releases.
const defaultRepo = "kamalyes/go-stress"

// Settings 更新 RPC 服务构造参数
//
// [EN] Dependencies of the update RPC service.
type Settings struct {
	Logger     logger.ILogger
	Version    string
	Records    *repository.UpdateRecordStore
	Downloader *coreupdate.Downloader
}

// Service 控制台更新 RPC 服务
//
// [EN] Console update RPC service.
type Service struct {
	consolepb.UnimplementedUpdateServiceServer

	logger     logger.ILogger
	version    string
	records    *repository.UpdateRecordStore
	downloader *coreupdate.Downloader
}

// New 创建控制台更新 RPC 服务
//
// [EN] Creates the update RPC service.
func New(settings Settings) *Service {
	log := settings.Logger
	if log == nil {
		log = logger.NewEmptyLogger()
	}
	records := settings.Records
	if records == nil {
		records = repository.NewUpdateRecordStore(repository.DefaultUpdateRecordsPath())
	}
	downloader := settings.Downloader
	if downloader == nil {
		downloader = coreupdate.NewDownloader("")
	}
	return &Service{logger: log, version: settings.Version, records: records, downloader: downloader}
}

// CheckUpdate 检查更新
//
// [EN] Checks for a newer release.
func (s *Service) CheckUpdate(ctx context.Context, req *consolepb.CheckUpdateRequest) (*consolepb.UpdateCheckResult, error) {
	current := strings.TrimSpace(req.GetVersion())
	if current == "" {
		current = s.version
	}
	repo := strings.TrimSpace(req.GetRepo())
	if repo == "" {
		repo = defaultRepo
	}
	result, err := coreupdate.NewChecker(repo, current).Check(ctx)
	if err != nil {
		return nil, common.Internal(err.Error())
	}
	return checkResultToPB(result), nil
}

// ListUpdateRecords 更新记录
//
// [EN] Lists update records.
func (s *Service) ListUpdateRecords(_ context.Context, _ *consolepb.ListUpdateRecordsRequest) (*consolepb.ListUpdateRecordsResponse, error) {
	records := s.records.List()
	out := make([]*consolepb.UpdateRecord, 0, len(records))
	for _, record := range records {
		out = append(out, &consolepb.UpdateRecord{
			Version:         record.Version,
			PreviousVersion: record.PreviousVersion,
			Sha256:          record.SHA256,
			Status:          updateStatusToPB(record.Status),
			Error:           record.Error,
			At:              common.TimeOrNil(record.At),
		})
	}
	return &consolepb.ListUpdateRecordsResponse{Records: out}, nil
}

// ApplyUpdate 下载校验并原子换装
//
// [EN] Downloads, verifies and applies an update.
func (s *Service) ApplyUpdate(ctx context.Context, req *consolepb.ApplyUpdateRequest) (*consolepb.ApplyUpdateResponse, error) {
	if hint := coreupdate.DockerHint(); hint != "" {
		return &consolepb.ApplyUpdateResponse{Ok: false, DockerHint: hint}, nil
	}
	target, err := os.Executable()
	if err != nil {
		return nil, common.Internal("无法定位当前程序路径: " + err.Error())
	}
	if resolved, evalErr := filepath.EvalSymlinks(target); evalErr == nil {
		target = resolved
	}
	store := s.records
	downloadPath := filepath.Join(os.TempDir(), "go-stress-update", "go-stress.new")
	var actual string
	fromBackground := req.GetUseDownloaded()
	if fromBackground {
		status, beginErr := s.downloader.BeginApply()
		if beginErr != nil {
			return nil, common.Argument(beginErr.Error())
		}
		downloadPath = status.Path
		actual = status.SHA256
	} else {
		var downloadErr error
		actual, downloadErr = coreupdate.DownloadAndVerify(ctx, req.GetUrl(), req.GetSha256(), downloadPath, 60*time.Second)
		if downloadErr != nil {
			_ = store.Append(model.UpdateRecord{Status: "failed", Error: downloadErr.Error()})
			notifyUpdate("error", "控制台更新下载或校验失败", downloadErr.Error())
			return nil, common.Argument(downloadErr.Error())
		}
	}
	backup, err := coreupdate.ApplyBinary(downloadPath, target)
	if err != nil {
		if fromBackground {
			s.downloader.FailApply(err)
		}
		_ = store.Append(model.UpdateRecord{Status: "rolled_back", SHA256: actual, Error: err.Error()})
		notifyUpdate("warn", "控制台更新失败已回滚", err.Error())
		return nil, common.Internal(err.Error())
	}
	_ = os.Remove(downloadPath)
	if fromBackground {
		s.downloader.CompleteApply()
	}
	_ = store.Append(model.UpdateRecord{Status: "applied", SHA256: actual})
	notifyUpdate("success", "控制台更新已换装", "校验通过并完成原子替换，重启后生效；备份："+backup)
	return &consolepb.ApplyUpdateResponse{Ok: true, Backup: backup, Sha256: actual}, nil
}

// StartUpdateDownload 非阻塞启动后台下载：已有活动任务时返回当前进度
//
// [EN] Starts a background download without blocking; an active task returns current progress.
func (s *Service) StartUpdateDownload(_ context.Context, req *consolepb.StartUpdateDownloadRequest) (*consolepb.UpdateDownloadStatus, error) {
	if hint := coreupdate.DockerHint(); hint != "" {
		return nil, common.Argument(hint)
	}
	status, err := s.downloader.Start(req.GetUrl(), req.GetSha256(), req.GetVersion())
	if err != nil {
		return nil, common.Argument(err.Error())
	}
	return downloadStatusToPB(status), nil
}

// GetUpdateDownload 查询后台下载状态
//
// [EN] Returns the current background download status.
func (s *Service) GetUpdateDownload(_ context.Context, _ *consolepb.GetUpdateDownloadRequest) (*consolepb.UpdateDownloadStatus, error) {
	return downloadStatusToPB(s.downloader.Status()), nil
}

// CancelUpdateDownload 取消后台下载
//
// [EN] Cancels the active background download.
func (s *Service) CancelUpdateDownload(_ context.Context, _ *consolepb.CancelUpdateDownloadRequest) (*consolepb.UpdateDownloadStatus, error) {
	return downloadStatusToPB(s.downloader.Cancel()), nil
}

// downloadStatusToPB 下载状态转协议
func downloadStatusToPB(status model.UpdateDownloadStatus) *consolepb.UpdateDownloadStatus {
	out := &consolepb.UpdateDownloadStatus{
		Phase:         downloadPhaseToPB(status.Phase),
		Version:       status.Version,
		Url:           status.URL,
		Sha256:        status.SHA256,
		ReceivedBytes: status.ReceivedBytes,
		TotalBytes:    status.TotalBytes,
		Error:         status.Error,
		Active:        status.Active(),
	}
	if !status.StartedAt.IsZero() {
		out.StartedAt = common.TimeOrNil(status.StartedAt)
	}
	if !status.FinishedAt.IsZero() {
		out.FinishedAt = common.TimeOrNil(status.FinishedAt)
	}
	return out
}

// downloadPhaseToPB 下载阶段转枚举
func downloadPhaseToPB(phase string) consolepb.UpdateDownloadPhase {
	switch phase {
	case model.UpdateDownloadDownloading:
		return consolepb.UpdateDownloadPhase_UPDATE_DOWNLOAD_PHASE_DOWNLOADING
	case model.UpdateDownloadVerifying:
		return consolepb.UpdateDownloadPhase_UPDATE_DOWNLOAD_PHASE_VERIFYING
	case model.UpdateDownloadReady:
		return consolepb.UpdateDownloadPhase_UPDATE_DOWNLOAD_PHASE_READY
	case model.UpdateDownloadApplying:
		return consolepb.UpdateDownloadPhase_UPDATE_DOWNLOAD_PHASE_APPLYING
	case model.UpdateDownloadFailed:
		return consolepb.UpdateDownloadPhase_UPDATE_DOWNLOAD_PHASE_FAILED
	case model.UpdateDownloadCanceled:
		return consolepb.UpdateDownloadPhase_UPDATE_DOWNLOAD_PHASE_CANCELED
	case model.UpdateDownloadIdle:
		return consolepb.UpdateDownloadPhase_UPDATE_DOWNLOAD_PHASE_IDLE
	default:
		return consolepb.UpdateDownloadPhase_UPDATE_DOWNLOAD_PHASE_UNSPECIFIED
	}
}

// checkResultToPB 检查结果转协议
//
// [EN] Converts a release check result into its proto message.
func checkResultToPB(result *model.UpdateCheckResult) *consolepb.UpdateCheckResult {
	if result == nil {
		return nil
	}
	release := &consolepb.UpdateRelease{
		Version:     result.Release.Version,
		TagName:     result.Release.TagName,
		Notes:       result.Release.Notes,
		PublishedAt: result.Release.PublishedAt,
	}
	release.Assets = make([]*consolepb.UpdateAsset, 0, len(result.Release.Assets))
	for _, asset := range result.Release.Assets {
		release.Assets = append(release.Assets, assetToPB(&asset))
	}
	out := &consolepb.UpdateCheckResult{
		CurrentVersion: result.CurrentVersion,
		LatestVersion:  result.LatestVersion,
		HasUpdate:      result.HasUpdate,
		Release:        release,
		DockerHint:     result.DockerHint,
	}
	if result.PlatformAsset != nil {
		out.PlatformAsset = assetToPB(result.PlatformAsset)
	}
	return out
}

// assetToPB 发布包产物转协议
//
// [EN] Converts a release artifact into its proto message.
func assetToPB(asset *model.UpdateAsset) *consolepb.UpdateAsset {
	if asset == nil {
		return nil
	}
	return &consolepb.UpdateAsset{
		Name:   asset.Name,
		Url:    asset.URL,
		Size:   asset.Size,
		Sha256: asset.SHA256,
	}
}

// updateStatusToPB 更新状态字面量转枚举
//
// [EN] Converts an update status literal into its enum.
func updateStatusToPB(status string) consolepb.UpdateStatus {
	switch status {
	case "applied":
		return consolepb.UpdateStatus_UPDATE_STATUS_APPLIED
	case "failed":
		return consolepb.UpdateStatus_UPDATE_STATUS_FAILED
	case "rolled_back":
		return consolepb.UpdateStatus_UPDATE_STATUS_ROLLED_BACK
	default:
		return consolepb.UpdateStatus_UPDATE_STATUS_UNSPECIFIED
	}
}

// notifyUpdate 把更新结果写入通知中心，TUI 与通知接口可直接看到
//
// [EN] Publishes update outcomes to the notification center for TUI/API consumers.
func notifyUpdate(level, title, message string) {
	notify.Default().Publish(notify.Notification{
		Level:   level,
		Source:  "update",
		Title:   title,
		Message: message,
		Link:    "/operations?tab=update",
	})
}
