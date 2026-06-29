/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-20 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-20 00:00:00
 * @FilePath: \go-stress\pkg\executor\runner_config_test.go
 * @Description: 测试 runner_config.go
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package executor

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestApplyStagesExplicitDurationWins(t *testing.T) {
	cfg := stagedConfig()
	opts := RunOptions{Duration: 5 * time.Second}
	applyOverrides(cfg, opts)
	applyStages(cfg, opts)
	if cfg.Duration != 5*time.Second || cfg.Requests != 0 {
		t.Fatalf("显式 -duration 应生效: duration=%v requests=%d", cfg.Duration, cfg.Requests)
	}
	if len(cfg.Advanced.Stages) != 2 {
		t.Fatalf("显式 -duration 应保留 stages 供限速: %+v", cfg.Advanced.Stages)
	}
}

func TestApplyStagesExplicitRequestsWins(t *testing.T) {
	cfg := stagedConfig()
	opts := RunOptions{Requests: 5}
	applyOverrides(cfg, opts)
	applyStages(cfg, opts)
	if cfg.Requests != 5 || cfg.Duration != 0 {
		t.Fatalf("显式 -n 应生效: duration=%v requests=%d", cfg.Duration, cfg.Requests)
	}
	if len(cfg.Advanced.Stages) != 0 {
		t.Fatalf("请求数模式应清空 stages: %+v", cfg.Advanced.Stages)
	}
}

// TestPrepareStoragePathUsesRunDir 持久化存储落在传入的运行目录下，不再自建时间戳目录
func TestPrepareStoragePathUsesRunDir(t *testing.T) {
	prefix := t.TempDir()
	dir := reportDirOf(prefix, "run-1")
	for mode, name := range map[StorageMode]string{StorageModeSQLite: "details.db", StorageModeBadger: "badger"} {
		path, err := prepareStoragePath(RunOptions{StorageMode: mode, Logger: logger.NewEmptyLogger()}, dir)
		require.NoError(t, err)
		assert.Equal(t, filepath.Join(dir, name), path)
	}
	entries, err := os.ReadDir(prefix)
	require.NoError(t, err)
	require.Len(t, entries, 1, "两种模式共用同一运行目录")
	assert.Equal(t, "run-1", entries[0].Name())

	path, err := prepareStoragePath(RunOptions{StorageMode: StorageModeMemory, Logger: logger.NewEmptyLogger()}, reportDirOf(prefix, "mem"))
	require.NoError(t, err)
	assert.Empty(t, path)
	_, err = os.Stat(reportDirOf(prefix, "mem"))
	assert.True(t, os.IsNotExist(err), "内存模式不建目录")

	_, err = prepareStoragePath(RunOptions{StorageMode: "nope", Logger: logger.NewEmptyLogger()}, dir)
	assert.Error(t, err)
}
