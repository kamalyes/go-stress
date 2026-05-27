/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\model\model_update.go
 * @Description: 控制台更新领域模型：发布产物、发布信息、检查结果与更新记录
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package model

import (
	"time"
)

// UpdateAsset 发布包里的一个产物
//
// [EN] One release artifact.
type UpdateAsset struct {
	Name   string `json:"name"`
	URL    string `json:"browser_download_url"`
	Size   int64  `json:"size,omitempty"`
	SHA256 string `json:"sha256,omitempty"`
}

// UpdateRelease 一次发布信息
//
// [EN] Release information.
type UpdateRelease struct {
	Version     string        `json:"version"`
	TagName     string        `json:"tag_name,omitempty"`
	Notes       string        `json:"notes,omitempty"`
	PublishedAt string        `json:"published_at,omitempty"`
	Assets      []UpdateAsset `json:"assets,omitempty"`
}

// UpdateCheckResult 更新检查结果
//
// [EN] Result of checking the latest release.
type UpdateCheckResult struct {
	CurrentVersion string        `json:"current_version"`
	LatestVersion  string        `json:"latest_version"`
	HasUpdate      bool          `json:"has_update"`
	Release        UpdateRelease `json:"release"`
	PlatformAsset  *UpdateAsset  `json:"platform_asset,omitempty"`
	DockerHint     string        `json:"docker_hint,omitempty"`
}

// UpdateRecord 更新记录
//
// [EN] One update record.
type UpdateRecord struct {
	Version         string    `json:"version"`
	PreviousVersion string    `json:"previous_version,omitempty"`
	SHA256          string    `json:"sha256,omitempty"`
	Status          string    `json:"status"` // applied / failed / rolled_back
	Error           string    `json:"error,omitempty"`
	At              time.Time `json:"at"`
}

// 后台更新下载阶段常量
const (
	UpdateDownloadIdle        = "idle"
	UpdateDownloadDownloading = "downloading"
	UpdateDownloadVerifying   = "verifying"
	UpdateDownloadReady       = "ready"
	UpdateDownloadApplying    = "applying"
	UpdateDownloadFailed      = "failed"
	UpdateDownloadCanceled    = "canceled"
)

// UpdateDownloadStatus 后台更新下载状态
//
// [EN] Background update download status.
type UpdateDownloadStatus struct {
	Phase         string    `json:"phase"`
	Version       string    `json:"version,omitempty"`
	URL           string    `json:"url,omitempty"`
	SHA256        string    `json:"sha256,omitempty"`
	Path          string    `json:"path,omitempty"`
	Error         string    `json:"error,omitempty"`
	ReceivedBytes int64     `json:"received_bytes,omitempty"`
	TotalBytes    int64     `json:"total_bytes,omitempty"`
	StartedAt     time.Time `json:"started_at,omitempty"`
	FinishedAt    time.Time `json:"finished_at,omitempty"`
}

// Active 当前是否处于下载、校验或换装中
//
// [EN] Reports whether a download, verification or apply is in progress.
func (s UpdateDownloadStatus) Active() bool {
	switch s.Phase {
	case UpdateDownloadDownloading, UpdateDownloadVerifying, UpdateDownloadApplying:
		return true
	default:
		return false
	}
}
