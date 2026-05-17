/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-19 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-19 00:00:00
 * @FilePath: \go-stress\executor\hook.go
 * @Description: 收尾钩子：压测结束后执行一次清理链，并把结果写进报告
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package executor

import (
	"context"
	"time"

	"github.com/kamalyes/go-stress/internal/config"
	"github.com/kamalyes/go-stress/pkg/statistics"
)

// defaultHookTimeout 清理阶段默认总超时
const defaultHookTimeout = 30 * time.Second

// RunHook 执行收尾清理钩子，返回可放进报告的清理结果
//
// 时机：主压测结束后（无论正常跑完、按时长结束、出错返回还是用户中断），
// 清理本身就发生在「现场已经脏了」的时候，中断后更需要收拾
//
// 隔离：独立 Executor + 内存存储跑，不写进主报告的统计，但结果单独记在
// report.Hook 里 —— 清理耗时混进性能数据就再也解释不清，而完全不记录
// 又会让「没清干净」永远没人发现
//
// 校验：清理链同样继承公共 verify，并支持 API 级断言断言不过与请求失败
// 一样计入 Failed，状态标为 failed；主压测的结论不受影响（不触发阈值与通知）
func (e *Executor) RunHook(ctx context.Context) *statistics.HookReport {
	if e.config == nil || !e.config.Hook.Enabled() {
		return nil
	}

	timeout := e.config.Hook.Timeout
	if timeout <= 0 {
		timeout = defaultHookTimeout
	}
	start := time.Now()
	hookCfg := e.buildHookConfig()

	result := &statistics.HookReport{Status: statistics.HookStatusPassed}
	for _, api := range hookCfg.APIs {
		if api.Name != "" {
			result.APIs = append(result.APIs, api.Name)
		}
	}

	// 主 ctx 可能因为 duration 到点或用户 Ctrl+C 已经取消，
	// 清理请求必须仍然能发出去，所以脱离父 ctx 的取消信号
	hookCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), timeout)
	defer cancel()

	hookExecutor, err := NewExecutor(hookCfg, StorageModeMemory, "", e.logger)
	if err != nil {
		result.Status = statistics.HookStatusError
		result.Duration = time.Since(start)
		result.Error = err.Error()
		e.logger.Warnf("🧹 收尾清理未启动: %v", err)
		return result
	}

	e.logger.Infof("🧹 开始收尾清理（%d 个 API，超时 %s）", len(hookCfg.APIs), timeout)
	report, err := hookExecutor.Run(hookCtx)
	result.Duration = time.Since(start)
	if report != nil {
		result.Requests = report.TotalRequests
		result.Failed = report.FailedRequests
	}
	if err != nil {
		result.Status = statistics.HookStatusError
		result.Error = err.Error()
		e.logger.Warnf("🧹 收尾清理未完成: %v", err)
		return result
	}
	if report != nil && report.FailedRequests > 0 {
		result.Status = statistics.HookStatusFailed
		result.Error = "清理链存在失败请求或断言未通过"
		e.logger.Warnf("🧹 收尾清理有 %d 个请求失败，请确认测试数据是否清干净", report.FailedRequests)
		return result
	}

	e.logger.Infof("🧹 收尾清理完成（%d 个请求，耗时 %s）", result.Requests, result.Duration.Round(time.Millisecond))
	return result
}

// buildHookConfig 由主配置派生清理用配置
//
// 只替换执行相关的字段，Host/Headers/Script/Verify/Connections 全部沿用，
// 这样清理请求与主压测请求走同一套签名、续期链与断言口径
func (e *Executor) buildHookConfig() *config.Config {
	hook := e.config.Hook
	cfg := *e.config // 浅拷贝：清理阶段只读共享字段，不改动主配置

	// 复制一份 API：下面的 URL/Header 补全不能改到主配置里的对象
	apis := make([]config.APIConfig, len(hook.APIs))
	copy(apis, hook.APIs)
	for i := range apis {
		// 配置由代码直接构造（未过 Loader）时不会走公共配置合并，
		// 这里补上 Host / Method / Headers，否则清理请求会缺少鉴权头、
		// 或以相对 URL 发出，表现为「钩子静默不生效」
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
	cfg.Hook = nil // 防止清理阶段再触发一次清理

	// 清理链也要做校验：只发请求不断言，等于「删了但不知道删没删掉」
	inheritCommonVerify(&cfg)

	cfg.Concurrency = 1
	// 单轮把清理链每个 API 走一遍：有提取器时选择器按依赖拓扑轮转，
	// 请求数等于 API 数才刚好覆盖完整链路
	cfg.Requests = uint64(len(apis))
	cfg.Duration = 0
	cfg.Thresholds = nil
	cfg.Notify = nil
	cfg.Outputs = nil
	cfg.Storage = ""
	cfg.CSVData = nil
	// 变量表必须独立：主压测的 vars 属于各 worker，复用它会让清理链
	// 误读上一轮的 token/ID，甚至与已结束的 worker 共享状态
	cfg.VarResolver = nil

	if cfg.Advanced != nil {
		advanced := *cfg.Advanced
		advanced.DisableRealtime = true
		advanced.RampUp = 0
		cfg.Advanced = &advanced
	} else {
		cfg.Advanced = &config.AdvancedConfig{DisableRealtime: true}
	}

	return &cfg
}
