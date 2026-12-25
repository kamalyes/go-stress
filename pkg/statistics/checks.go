/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-12-25 18:50:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-12-25 18:50:00
 * @FilePath: \go-stress\pkg\statistics\checks.go
 * @Description: 断言通过率：按接口逐条统计每条断言通过与失败的次数
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package statistics

import (
	"sort"
	"sync"
	"sync/atomic"

	"github.com/kamalyes/go-stress/pkg/types"
)

// MaxChecksPerAPI 单个接口最多分开统计的断言条数
//
// 断言来自配置，条数本就有限；上限只防配置里写了几百条规则时报告无界膨胀，
// 超出的部分不再单独成行
const MaxChecksPerAPI = 32

// CheckKey 断言的身份：类型、字段、操作符与描述
//
// 不含期望值与实际值：期望值里常有 {{.token}} 之类逐次渲染的变量，
// 拿它当键会让同一条规则裂成成千上万行
type CheckKey struct {
	Type        string `json:"type"`
	Field       string `json:"field,omitempty"`
	Operator    string `json:"operator,omitempty"`
	Description string `json:"description,omitempty"`
}

// CheckStat 一条断言的累计结果
type CheckStat struct {
	CheckKey
	Pass     uint64  `json:"pass"`
	Fail     uint64  `json:"fail"`
	PassRate float64 `json:"pass_rate"` // 通过率（百分比）
}

// checkKeyOf 取一条断言结果的身份
func checkKeyOf(v *types.VerificationResult) CheckKey {
	return CheckKey{Type: string(v.Type), Field: v.Field, Operator: v.Operator, Description: v.Description}
}

// checkEntry 单条断言的原子计数
type checkEntry struct {
	key  CheckKey
	pass atomic.Uint64
	fail atomic.Uint64
}

// checkCounter 单个接口的断言计数，热路径无锁、无分配
//
// 一个接口的断言通常只有几条，按身份线性比对比哈希更快，也不需要把结构体
// 装箱成 interface 当 sync.Map 的键；条目表是只增不改的切片，新条目
// 加锁复制后整体替换，读侧只做一次原子加载
type checkCounter struct {
	entries atomic.Pointer[[]*checkEntry]
	mu      sync.Mutex
}

// record 记录一次请求上的全部断言结果；未执行（跳过）的断言不计入
func (c *checkCounter) record(results []types.VerificationResult) {
	for i := range results {
		v := &results[i]
		if v.Skipped {
			continue
		}
		e := c.entry(checkKeyOf(v))
		if e == nil {
			continue
		}
		if v.Success {
			e.pass.Add(1)
		} else {
			e.fail.Add(1)
		}
	}
}

// entry 找到（或首次建立）断言条目；达到上限后返回 nil
func (c *checkCounter) entry(key CheckKey) *checkEntry {
	if p := c.entries.Load(); p != nil {
		for _, e := range *p {
			if e.key == key {
				return e
			}
		}
	}

	c.mu.Lock()
	defer c.mu.Unlock()
	var cur []*checkEntry
	if p := c.entries.Load(); p != nil {
		cur = *p
		for _, e := range cur {
			if e.key == key {
				return e
			}
		}
	}
	if len(cur) >= MaxChecksPerAPI {
		return nil
	}
	e := &checkEntry{key: key}
	next := append(append(make([]*checkEntry, 0, len(cur)+1), cur...), e)
	c.entries.Store(&next)
	return e
}

// stats 生成断言结果快照，按配置中首次出现的顺序排列
func (c *checkCounter) stats() []CheckStat {
	p := c.entries.Load()
	if p == nil {
		return nil
	}
	out := make([]CheckStat, 0, len(*p))
	for _, e := range *p {
		s := CheckStat{CheckKey: e.key, Pass: e.pass.Load(), Fail: e.fail.Load()}
		if s.Pass+s.Fail == 0 {
			continue
		}
		s.PassRate = types.SuccessRatePercent(s.Pass, s.Pass+s.Fail)
		out = append(out, s)
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// CountChecks 把一批请求上的断言结果计入 acc（非并发场景，如分布式节点按窗口汇总）
//
// 顺序与单机一致：按首次出现排列；超出上限的新断言不再成行
func CountChecks(acc []CheckStat, results []types.VerificationResult) []CheckStat {
	for i := range results {
		v := &results[i]
		if v.Skipped {
			continue
		}
		key := checkKeyOf(v)
		idx := -1
		for j := range acc {
			if acc[j].CheckKey == key {
				idx = j
				break
			}
		}
		if idx < 0 {
			if len(acc) >= MaxChecksPerAPI {
				continue
			}
			acc = append(acc, CheckStat{CheckKey: key})
			idx = len(acc) - 1
		}
		if v.Success {
			acc[idx].Pass++
		} else {
			acc[idx].Fail++
		}
	}
	return acc
}

// MergeChecks 把 in 按断言身份累加进 acc，并重算通过率
func MergeChecks(acc, in []CheckStat) []CheckStat {
	for _, s := range in {
		idx := -1
		for j := range acc {
			if acc[j].CheckKey == s.CheckKey {
				idx = j
				break
			}
		}
		if idx < 0 {
			if len(acc) >= MaxChecksPerAPI {
				continue
			}
			acc = append(acc, CheckStat{CheckKey: s.CheckKey})
			idx = len(acc) - 1
		}
		acc[idx].Pass += s.Pass
		acc[idx].Fail += s.Fail
	}
	FinalizeChecks(acc)
	return acc
}

// FinalizeChecks 重算每条断言的通过率
func FinalizeChecks(checks []CheckStat) {
	for i := range checks {
		checks[i].PassRate = types.SuccessRatePercent(checks[i].Pass, checks[i].Pass+checks[i].Fail)
	}
}

// ChecksSummary 全部接口的断言汇总
type ChecksSummary struct {
	Total    uint64  `json:"total"`     // 断言执行总次数
	Pass     uint64  `json:"pass"`      // 通过次数
	Fail     uint64  `json:"fail"`      // 失败次数
	PassRate float64 `json:"pass_rate"` // 通过率（百分比）
	Rules    int     `json:"rules"`     // 断言条数（各接口相加）
}

// FailedCheck 失败断言及其所属接口，用于报告与诊断里「失败最多的断言」
type FailedCheck struct {
	API string `json:"api"`
	CheckStat
}

// SummarizeChecks 汇总各接口的断言，并按失败次数列出失败的断言
//
// 没有任何断言执行时返回 nil，报告据此不显示这一块
func SummarizeChecks(apis []APIStat) (*ChecksSummary, []FailedCheck) {
	var sum ChecksSummary
	var failed []FailedCheck
	for _, a := range apis {
		for _, c := range a.Checks {
			sum.Pass += c.Pass
			sum.Fail += c.Fail
			sum.Rules++
			if c.Fail > 0 {
				failed = append(failed, FailedCheck{API: a.Name, CheckStat: c})
			}
		}
	}
	sum.Total = sum.Pass + sum.Fail
	if sum.Total == 0 {
		return nil, nil
	}
	sum.PassRate = types.SuccessRatePercent(sum.Pass, sum.Total)
	sort.SliceStable(failed, func(i, j int) bool { return failed[i].Fail > failed[j].Fail })
	return &sum, failed
}

// CheckLabel 断言的可读名称：有描述用描述，否则拼「类型 字段 操作符」
func CheckLabel(k CheckKey) string {
	if k.Description != "" {
		return k.Description
	}
	label := k.Type
	if k.Field != "" {
		label += " " + k.Field
	}
	if k.Operator != "" {
		label += " " + k.Operator
	}
	return label
}
