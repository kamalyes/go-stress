/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-12-19 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-12-19 00:00:00
 * @FilePath: \go-stress\internal\core\update\download.go
 * @Description: 后台更新下载器：非阻塞启动、进度可查、SHA256 校验、取消与就绪包换装
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package update

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/kamalyes/go-stress/internal/model"
)

// Downloader 单任务后台下载器：同一时间只跑一个下载任务，状态可并发轮询
//
// [EN] Single-task background downloader with a concurrently readable status.
type Downloader struct {
	mu     sync.RWMutex
	client *http.Client
	dir    string
	status model.UpdateDownloadStatus
	cancel context.CancelFunc
	done   chan struct{}
}

// NewDownloader 创建后台下载器；dir 为空时使用系统临时目录
//
// [EN] Creates a background downloader; an empty dir uses the OS temp directory.
func NewDownloader(dir string) *Downloader {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		dir = filepath.Join(os.TempDir(), "go-stress-update")
	}
	return &Downloader{
		client: &http.Client{},
		dir:    dir,
		status: model.UpdateDownloadStatus{Phase: model.UpdateDownloadIdle},
	}
}

// Status 读取当前下载状态快照
//
// [EN] Returns a snapshot of the current download status.
func (d *Downloader) Status() model.UpdateDownloadStatus {
	d.mu.RLock()
	defer d.mu.RUnlock()
	return d.status
}

// Start 非阻塞启动后台下载：已有活动任务时直接返回当前状态，不重复下载
//
// [EN] Starts a background download without blocking; an active task is returned as-is.
func (d *Downloader) Start(url, sha256Hex, version string) (model.UpdateDownloadStatus, error) {
	url = strings.TrimSpace(url)
	if url == "" {
		return d.Status(), fmt.Errorf("下载地址不能为空")
	}
	d.mu.Lock()
	if d.status.Active() {
		current := d.status
		d.mu.Unlock()
		return current, nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	status := model.UpdateDownloadStatus{
		Phase:     model.UpdateDownloadDownloading,
		Version:   strings.TrimSpace(version),
		URL:       url,
		SHA256:    strings.ToLower(strings.TrimSpace(sha256Hex)),
		StartedAt: time.Now(),
	}
	done := make(chan struct{})
	d.status = status
	d.cancel = cancel
	d.done = done
	d.mu.Unlock()

	go d.run(ctx, status, done)
	return status, nil
}

// run 后台执行下载与校验，结束后关闭 done
func (d *Downloader) run(ctx context.Context, status model.UpdateDownloadStatus, done chan struct{}) {
	defer close(done)
	defer func() {
		d.mu.Lock()
		d.cancel = nil
		d.mu.Unlock()
	}()

	target := filepath.Join(d.dir, "go-stress.new")
	temp := target + ".download"
	fail := func(err error) {
		_ = os.Remove(temp)
		d.mu.Lock()
		d.status.Phase = model.UpdateDownloadFailed
		d.status.Error = err.Error()
		d.status.FinishedAt = time.Now()
		d.mu.Unlock()
	}
	if err := os.MkdirAll(d.dir, 0o700); err != nil {
		fail(fmt.Errorf("创建下载目录失败: %w", err))
		return
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, status.URL, nil)
	if err != nil {
		fail(err)
		return
	}
	req.Header.Set("User-Agent", "go-stress-updater")
	resp, err := d.client.Do(req)
	if err != nil {
		d.finishCanceledOr(fail, ctx, err)
		return
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		fail(fmt.Errorf("下载更新失败: HTTP %d", resp.StatusCode))
		return
	}
	d.mu.Lock()
	d.status.TotalBytes = resp.ContentLength
	d.mu.Unlock()

	file, err := os.OpenFile(temp, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		fail(fmt.Errorf("创建临时文件失败: %w", err))
		return
	}
	hasher := sha256.New()
	buf := make([]byte, 32*1024)
	written := int64(0)
	for {
		n, readErr := resp.Body.Read(buf)
		if n > 0 {
			if _, writeErr := file.Write(buf[:n]); writeErr != nil {
				_ = file.Close()
				fail(fmt.Errorf("写入更新包失败: %w", writeErr))
				return
			}
			_, _ = hasher.Write(buf[:n])
			written += int64(n)
			d.mu.Lock()
			d.status.ReceivedBytes = written
			d.mu.Unlock()
		}
		if readErr != nil {
			if readErr == io.EOF {
				break
			}
			_ = file.Close()
			d.finishCanceledOr(fail, ctx, readErr)
			return
		}
	}
	if err := file.Close(); err != nil {
		fail(fmt.Errorf("关闭更新包失败: %w", err))
		return
	}

	d.mu.Lock()
	d.status.Phase = model.UpdateDownloadVerifying
	d.mu.Unlock()

	actual := hex.EncodeToString(hasher.Sum(nil))
	if expected := strings.ToLower(strings.TrimSpace(status.SHA256)); expected != "" && expected != actual {
		fail(fmt.Errorf("SHA256 校验失败: 期望 %s 实际 %s", expected, actual))
		return
	}
	if err := os.Rename(temp, target); err != nil {
		fail(fmt.Errorf("保存更新包失败: %w", err))
		return
	}
	d.mu.Lock()
	d.status.Phase = model.UpdateDownloadReady
	d.status.SHA256 = actual
	d.status.Path = target
	d.status.ReceivedBytes = written
	d.status.TotalBytes = written
	d.status.Error = ""
	d.status.FinishedAt = time.Now()
	d.mu.Unlock()
}

// finishCanceledOr 区分主动取消与普通失败
func (d *Downloader) finishCanceledOr(fail func(error), ctx context.Context, err error) {
	if ctx.Err() != nil {
		d.mu.Lock()
		d.status.Phase = model.UpdateDownloadCanceled
		d.status.Error = "已取消"
		d.status.FinishedAt = time.Now()
		d.mu.Unlock()
		return
	}
	fail(err)
}

// Cancel 取消活动下载并等待后台任务收尾
//
// [EN] Cancels the active download and waits briefly for the worker to settle.
func (d *Downloader) Cancel() model.UpdateDownloadStatus {
	d.mu.Lock()
	if !d.status.Active() {
		status := d.status
		d.mu.Unlock()
		return status
	}
	cancel := d.cancel
	done := d.done
	d.mu.Unlock()
	if cancel != nil {
		cancel()
	}
	if done != nil {
		select {
		case <-done:
		case <-time.After(3 * time.Second):
			d.mu.Lock()
			if d.status.Active() {
				d.status.Phase = model.UpdateDownloadCanceled
				d.status.Error = "已取消"
				d.status.FinishedAt = time.Now()
			}
			d.mu.Unlock()
		}
	}
	return d.Status()
}

// BeginApply 将就绪的下载包置为换装中，未就绪时报错
//
// [EN] Marks a ready package as applying; errors when nothing is ready.
func (d *Downloader) BeginApply() (model.UpdateDownloadStatus, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.status.Phase != model.UpdateDownloadReady || d.status.Path == "" {
		return d.status, fmt.Errorf("没有已就绪的更新包")
	}
	d.status.Phase = model.UpdateDownloadApplying
	d.status.Error = ""
	return d.status, nil
}

// CompleteApply 换装成功后清空下载状态，回到空闲
//
// [EN] Clears the download state after a successful apply.
func (d *Downloader) CompleteApply() {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.status = model.UpdateDownloadStatus{Phase: model.UpdateDownloadIdle}
}

// FailApply 换装失败后记录错误
//
// [EN] Records the apply failure on the download status.
func (d *Downloader) FailApply(err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.status.Phase = model.UpdateDownloadFailed
	d.status.Error = err.Error()
	d.status.FinishedAt = time.Now()
}
