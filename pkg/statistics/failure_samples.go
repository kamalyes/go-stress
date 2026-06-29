/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-20 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-20 00:00:00
 * @FilePath: \go-stress\statistics\failure_samples.go
 * @Description: 失败请求样本的环形缓冲
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package statistics

import (
	"sync"
	"unicode/utf8"

	"github.com/kamalyes/go-stress/pkg/types"
)

const (
	// failureSampleCapacity 报告里保留的失败样本条数
	//
	// 失败样本是给人看的：几十万条失败里翻不出规律，最近二十条反而足够回答
	// 「它到底返回了什么」——状态码、错误消息、一小段报文
	failureSampleCapacity = 20

	// failureSampleBodyLimit 单个样本保留的报文长度（字节）
	//
	// 失败响应可能是几 MB 的 HTML 错误页，原样留着会让报告 JSON 无限膨胀；
	// 定位问题通常只需要开头那一段
	failureSampleBodyLimit = 512
)

// failureSamples 失败请求样本的环形缓冲
//
// 明细虽然都写进了存储，但内存模式不落盘、持久化模式也可能在压测后被清理，
// 报告里必须直接看得到「失败到底长什么样」，否则每次复盘都要先重跑一遍才能复现
//
// 与 recentDurations 的无锁设计不同，这里存的是结构体指针：逐字段原子化没有意义，
// 因此用一把只在失败发生时才会碰到的互斥锁；成功请求完全不受影响
type failureSamples struct {
	mu    sync.Mutex
	slots []*types.RequestResult
	next  int
	full  bool
}

// newFailureSamples 创建环形缓冲，capacity <= 0 时取默认值
func newFailureSamples(capacity int) *failureSamples {
	if capacity <= 0 {
		capacity = failureSampleCapacity
	}
	return &failureSamples{slots: make([]*types.RequestResult, capacity)}
}

// record 记入一条失败样本（复制一份并裁剪报文，避免长期持有原始对象）
func (f *failureSamples) record(result *types.RequestResult) {
	if f == nil || result == nil {
		return
	}

	sample := *result
	// 原始 error 可能携带调用栈或底层连接对象，报告只需要可读消息
	sample.Error = nil
	if sample.ErrorMsg == "" && result.Error != nil {
		sample.ErrorMsg = result.Error.Error()
	}
	sample.Body = truncateBytes(sample.Body, failureSampleBodyLimit)
	sample.ResponseBody = truncateBytes(sample.ResponseBody, failureSampleBodyLimit)
	// 复现命令用裁剪前的原始请求拼装：报文被截断会让 cURL 不可执行
	sample.Curl = BuildCurl(result)

	f.mu.Lock()
	f.slots[f.next] = &sample
	f.next++
	if f.next == len(f.slots) {
		f.next = 0
		f.full = true
	}
	f.mu.Unlock()
}

// snapshot 按时间先后返回样本副本（最早在前）
func (f *failureSamples) snapshot() []*types.RequestResult {
	if f == nil {
		return nil
	}
	f.mu.Lock()
	defer f.mu.Unlock()

	n := f.next
	if f.full {
		n = len(f.slots)
	}
	if n == 0 {
		return nil
	}

	out := make([]*types.RequestResult, 0, n)
	if f.full {
		out = append(out, f.slots[f.next:]...)
		out = append(out, f.slots[:f.next]...)
		return out
	}
	out = append(out, f.slots[:f.next]...)
	return out
}

// truncateBytes 按字节上限截断并加省略号；合法 UTF-8 的文本退到字符边界再切
//
// 样本会进 proto 的 string 字段，半个汉字会让整批统计序列化失败；
// 不是 UTF-8 的二进制报文仍按字节保留前缀，上报前由节点统一替换非法字节
func truncateBytes(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	cut := limit
	if utf8.ValidString(s) {
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
	}
	return s[:cut] + "..."
}
