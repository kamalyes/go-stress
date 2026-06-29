/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 00:00:00
 * @FilePath: \go-stress\statistics\abort.go
 * @Description: 阈值熔断：运行中持续评估达标线，未通过即中止压测
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package statistics

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// 熔断判定的默认值
//
// 刚起压的几秒里连接在建立、缓存是冷的，错误率与延迟都会虚高；
// 样本太少时一两条慢请求就能把 p99 拉爆。两道门槛都过了才开始判定
const (
	DefaultAbortDelay       = 10 * time.Second
	DefaultAbortMinRequests = 100
)

// ErrAborted 阈值熔断取消执行上下文时用的 cause：执行器据此区分「熔断」与「用户中断」
//
// 必须能被 errors.Is(err, context.Canceled) 识别：net/http 会把 cause 原样作为请求错误返回，
// 认不出来的话，熔断那一刻的在途请求会被当成失败计入统计（本应和用户中断一样被剔除）
var ErrAborted error = abortedError{}

type abortedError struct{}

func (abortedError) Error() string { return "达标线未通过，已熔断中止" }
func (abortedError) Unwrap() error { return context.Canceled }

// AbortPolicy 熔断判定参数
//
// [EN] Parameters of the abort-on-threshold check.
type AbortPolicy struct {
	Delay       time.Duration // 起压后多久开始判定 | [EN] warm-up before evaluating
	MinRequests uint64        // 至少完成多少请求才判定 | [EN] minimum completed requests
}

// Normalize 零值取默认，负值视为关闭对应门槛
func (p AbortPolicy) Normalize() AbortPolicy {
	if p.Delay == 0 {
		p.Delay = DefaultAbortDelay
	}
	if p.Delay < 0 {
		p.Delay = 0
	}
	if p.MinRequests == 0 {
		p.MinRequests = DefaultAbortMinRequests
	}
	return p
}

// AbortInfo 熔断记录，写入报告供事后追溯「为什么停」
//
// [EN] Records why and when a run was aborted by thresholds.
type AbortInfo struct {
	Reason   string            `json:"reason"`           // 人类可读原因 | [EN] human readable reason
	At       time.Time         `json:"at"`               // 触发时刻 | [EN] trigger time
	Elapsed  float64           `json:"elapsed_seconds"`  // 起压后第几秒触发 | [EN] seconds since start
	Requests uint64            `json:"requests"`         // 触发时已完成的请求数 | [EN] requests at trigger
	Failed   []ThresholdResult `json:"failed,omitempty"` // 触发时未通过的达标线 | [EN] failing thresholds
}

// CheckAbort 判定是否应当熔断
//
// 用累计口径评估（与结束时的最终判定一致），所以熔断时报告里的达标线结论与
// 触发原因不会互相矛盾；未到预热期、样本不足、没有配置达标线时一律不熔断
// 表达式写错不触发熔断：配错是配置问题，不该在压测途中突然把任务停掉，最终判定里照常报红
//
// [EN] Decides whether to abort. Uses cumulative metrics, the same basis as the final verdict.
func CheckAbort(specs map[string][]string, r *Report, elapsed time.Duration, policy AbortPolicy) *AbortInfo {
	if len(specs) == 0 || r == nil {
		return nil
	}
	policy = policy.Normalize()
	if elapsed < policy.Delay || r.TotalRequests < policy.MinRequests {
		return nil
	}

	var failed []ThresholdResult
	for _, res := range EvaluateThresholds(specs, r) {
		if res.Passed || isMalformedThreshold(res, r) {
			continue
		}
		failed = append(failed, res)
	}
	if len(failed) == 0 {
		return nil
	}

	parts := make([]string, 0, len(failed))
	for _, f := range failed {
		parts = append(parts, fmt.Sprintf("%s %s（实际 %s）", f.Metric, f.Condition, formatThresholdActual(f.Actual)))
	}
	return &AbortInfo{
		Reason:   "达标线未通过，已熔断中止：" + strings.Join(parts, "；"),
		At:       time.Now(),
		Elapsed:  elapsed.Seconds(),
		Requests: r.TotalRequests,
		Failed:   failed,
	}
}

// isMalformedThreshold 表达式解析不了或指标不认识
//
// EvaluateThresholds 对这类情况返回 Passed=false、Actual=0，和「真实值为 0 但未通过」
// 分不开，所以按同样的规则再解析一遍
func isMalformedThreshold(res ThresholdResult, r *Report) bool {
	m := thresholdExpr.FindStringSubmatch(strings.TrimSpace(res.Condition))
	if m == nil {
		return true
	}
	if _, err := strconv.ParseFloat(m[3], 64); err != nil {
		return true
	}
	// 指标不可用（表达式/标签写错、接口还没产生请求）一律不触发熔断
	_, err := metricValue(res.Metric, m[1], r)
	return err != nil
}

// formatThresholdActual 整数不带小数，其余保留两位
func formatThresholdActual(v float64) string {
	if v == float64(int64(v)) {
		return fmt.Sprintf("%d", int64(v))
	}
	return fmt.Sprintf("%.2f", v)
}
