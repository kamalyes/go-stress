/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-12-19 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-12-19 00:00:00
 * @FilePath: \go-stress\internal\core\update\download_test.go
 * @Description: 后台更新下载单测：进度与校验就绪、SHA256 不匹配、取消与重复启动幂等
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package update

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/kamalyes/go-stress/internal/model"
)

func waitPhase(t *testing.T, downloader *Downloader, phases ...string) model.UpdateDownloadStatus {
	t.Helper()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		status := downloader.Status()
		for _, phase := range phases {
			if status.Phase == phase {
				return status
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("等待状态 %v 超时，当前 %+v", phases, downloader.Status())
	return model.UpdateDownloadStatus{}
}

func TestDownloaderSuccessAndApplyLifecycle(t *testing.T) {
	payload := []byte("go-stress-binary-payload")
	sum := sha256.Sum256(payload)
	expected := hex.EncodeToString(sum[:])
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write(payload)
	}))
	defer server.Close()

	downloader := NewDownloader(t.TempDir())
	started, err := downloader.Start(server.URL, expected, "v1.2.3")
	if err != nil {
		t.Fatal(err)
	}
	if started.Phase != model.UpdateDownloadDownloading || !started.Active() {
		t.Fatalf("启动状态不符: %+v", started)
	}
	ready := waitPhase(t, downloader, model.UpdateDownloadReady, model.UpdateDownloadFailed)
	if ready.Phase != model.UpdateDownloadReady {
		t.Fatalf("下载应就绪: %+v", ready)
	}
	if ready.ReceivedBytes != int64(len(payload)) || ready.TotalBytes != int64(len(payload)) {
		t.Fatalf("字节数不符: %+v", ready)
	}
	if ready.SHA256 != expected || ready.Version != "v1.2.3" {
		t.Fatalf("校验值或版本不符: %+v", ready)
	}
	data, err := os.ReadFile(ready.Path)
	if err != nil || string(data) != string(payload) {
		t.Fatalf("落盘内容不符: %v %q", err, data)
	}
	applying, err := downloader.BeginApply()
	if err != nil || applying.Phase != model.UpdateDownloadApplying {
		t.Fatalf("进入换装失败: %v %+v", err, applying)
	}
	downloader.CompleteApply()
	if status := downloader.Status(); status.Phase != model.UpdateDownloadIdle || status.Active() {
		t.Fatalf("换装完成后应回到空闲: %+v", status)
	}
}

func TestDownloaderChecksumMismatch(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte("corrupted"))
	}))
	defer server.Close()
	downloader := NewDownloader(t.TempDir())
	if _, err := downloader.Start(server.URL, "deadbeef", "v1.0.0"); err != nil {
		t.Fatal(err)
	}
	status := waitPhase(t, downloader, model.UpdateDownloadReady, model.UpdateDownloadFailed)
	if status.Phase != model.UpdateDownloadFailed || status.Error == "" {
		t.Fatalf("校验失败应进入 failed: %+v", status)
	}
	if _, err := downloader.BeginApply(); err == nil {
		t.Fatal("失败任务不应允许换装")
	}
}

func TestDownloaderCancelAndIdempotentStart(t *testing.T) {
	block := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
		select {
		case <-r.Context().Done():
		case <-block:
		}
	}))
	defer server.Close()
	defer close(block)

	downloader := NewDownloader(t.TempDir())
	if _, err := downloader.Start(server.URL, "", "v1.0.0"); err != nil {
		t.Fatal(err)
	}
	again, err := downloader.Start(server.URL, "", "v1.0.0")
	if err != nil {
		t.Fatal(err)
	}
	if again.Phase != model.UpdateDownloadDownloading {
		t.Fatalf("重复启动应返回当前活动状态: %+v", again)
	}
	canceled := downloader.Cancel()
	if canceled.Phase != model.UpdateDownloadCanceled {
		t.Fatalf("取消后状态不符: %+v", canceled)
	}
	if canceled.Active() {
		t.Fatalf("取消后不应仍为活动状态: %+v", canceled)
	}
}
