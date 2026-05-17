/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-06 00:00:00
 * @FilePath: \go-stress\executor\setup.go
 * @Description: 准备阶段：主压测前跑一遍造数/预热链，产物交给全部 Worker
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package executor

import (
	"context"
	"fmt"
	"time"

	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/pkg/statistics"
	"github.com/kamalyes/go-stress/pkg/storage"
)

// runSetup 执行准备阶段，失败时按配置决定是否中断主压测
//
// 时机：在主压测开始之前、按时长的 ctx 生效之前 —— 准备阶段不该吃掉压测时长
//
// 隔离：准备阶段用自己的内存统计，不写进主报告；但提取到的变量要经共享变量表
// 交给主压测，否则「先造 1000 个对象，再让并发去读写」这条链路就断在这里
func (e *Executor) runSetup(ctx context.Context) error {
	setup := e.config.Setup
	if !setup.Enabled() {
		return nil
	}

	cfg := e.buildSetupConfig()
	setupCtx, cancel := context.WithTimeout(ctx, setup.TimeoutOrDefault())
	defer cancel()

	store, err := storage.NewStorageFactory(e.logger).CreateStorage(&storage.StorageConfig{
		Type:   storage.StorageModeMemory,
		NodeID: "setup",
	})
	if err != nil {
		return fmt.Errorf("准备阶段创建统计存储失败: %w", err)
	}
	setupCollector := statistics.NewCollector(store, e.logger)
	defer func() {
		if err := setupCollector.Close(); err != nil {
			e.logger.Warnf("⚠️  关闭准备阶段统计失败: %v", err)
		}
	}()

	client, err := e.createClientFactory()()
	if err != nil {
		return fmt.Errorf("准备阶段创建客户端失败: %w", err)
	}

	worker := NewWorker(WorkerConfig{
		ID:          0,
		Client:      client,
		Handler:     e.handler,
		Collector:   setupCollector,
		ReqCount:    cfg.Requests,
		APISelector: CreateAPISelector(cfg),
		Logger:      e.logger,
		Processors:  e.processors,
		Scripts:     e.scripts,
		CSVSource:   e.csvSource,
		// 准备阶段同样读写共享变量表：既能读到配置级静态变量，
		// 也让自己提取出来的 ID / 令牌对主压测可见
		Shared: e.shared,
	}, cfg.VarResolver)

	start := time.Now()
	e.logger.InfoKV("🧱 准备阶段开始",
		"apis", len(cfg.APIs), "rounds", cfg.Requests, "timeout", setup.TimeoutOrDefault())

	runErr := worker.Run(setupCtx)
	metrics := setupCollector.GetMetrics()
	elapsed := time.Since(start)

	// 产物发布：只把提取到的变量并进共享表，整表替换会丢掉种子变量
	vars := e.shared.Snapshot()
	for key, value := range worker.Vars() {
		vars[key] = value
	}
	e.shared.Commit(vars)

	if runErr != nil {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		return fmt.Errorf("准备阶段执行失败: %w", runErr)
	}

	e.logger.InfoKV("🧱 准备阶段完成",
		"requests", metrics.TotalRequests,
		"failed", metrics.FailedRequests,
		"variables", len(worker.Vars()),
		"duration", elapsed.Round(time.Millisecond))

	if metrics.FailedRequests > 0 && !setup.ContinueOnError {
		return fmt.Errorf("准备阶段有 %d/%d 个请求失败（需要继续压测请设置 setup.continue_on_error: true）",
			metrics.FailedRequests, metrics.TotalRequests)
	}
	return nil
}

// buildSetupConfig 由主配置派生准备阶段用的配置
//
// 只替换执行相关字段，Host / Headers / Script / Verify 全部沿用：
// 准备请求与主压测请求走同一套签名、鉴权与断言口径
func (e *Executor) buildSetupConfig() *config.Config {
	setup := e.config.Setup
	cfg := *e.config // 浅拷贝：准备阶段只读共享字段

	apis := make([]config.APIConfig, len(setup.APIs))
	copy(apis, setup.APIs)
	for i := range apis {
		// 配置由代码直接构造（未经 Loader）时不会合并公共配置，
		// 这里补上 Host / Method / Headers，否则准备请求会缺鉴权头或以相对 URL 发出
		host := apis[i].Host
		if host == "" {
			host = e.config.Host
		}
		if apis[i].URL == "" && apis[i].Path != "" {
			apis[i].URL = host + apis[i].Path
		}
		if apis[i].Method == "" {
			apis[i].Method = "GET"
			if e.config.Method != "" {
				apis[i].Method = e.config.Method
			}
		}
		if apis[i].Headers == nil {
			apis[i].Headers = make(map[string]string, len(e.config.Headers))
		}
		for key, value := range e.config.Headers {
			if _, exists := apis[i].Headers[key]; !exists {
				apis[i].Headers[key] = value
			}
		}
	}

	cfg.APIs = apis
	cfg.Setup = nil // 防止准备阶段再递归触发一次准备
	cfg.Hook = nil
	inheritCommonVerify(&cfg)

	// 轮数：显式配置优先；否则「有 CSV 就按数据行数、没有就 1 轮」
	rounds := setup.Rounds
	if rounds == 0 {
		rounds = 1
		if e.csvSource != nil && e.csvSource.ShardRows() > 0 {
			rounds = uint64(e.csvSource.ShardRows())
		}
	}

	cfg.Concurrency = 1
	cfg.Requests = rounds
	cfg.Duration = 0
	cfg.Thresholds = nil
	cfg.Notify = nil
	cfg.Outputs = nil
	cfg.Storage = ""
	cfg.Token = nil
	// 变量表独立：主压测的 vars 属于各并发，复用会让准备阶段读到上一轮残留值
	cfg.VarResolver = nil
	// CSV 与主压测共用同一个游标：准备阶段取走的行，主压测不会重复取
	cfg.CSVData = e.config.CSVData

	if cfg.Advanced != nil {
		advanced := *cfg.Advanced
		advanced.DisableRealtime = true
		advanced.RampUp = 0
		advanced.Stages = nil
		advanced.TargetQPS = 0
		cfg.Advanced = &advanced
	} else {
		cfg.Advanced = &config.AdvancedConfig{DisableRealtime: true}
	}

	return &cfg
}
