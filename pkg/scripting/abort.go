/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-06 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-06 00:00:00
 * @FilePath: \go-stress\scripting\abort.go
 * @Description: 脚本协作式中断信号
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package scripting

import (
	"runtime"
	"sync"
	"sync/atomic"
)

// abortSignals 正在运行的脚本实例的中断信号
//
// key 由「脚本作用域 + Session 编号」组成：同一份源码在不同 Worker 上
// 各有一份信号，某个 Worker 超时不会误伤其它 Worker
var abortSignals sync.Map // map[string]*AbortSignal

// AbortSignal 单个脚本实例的中断信号
//
// 解释型 Engine（Go/yaegi）无法从外部杀死正在执行的协程，
// 因此在编译期把检查点插进脚本，由脚本自己「看到信号就退出」：
// 这是协作式取消，语义与 JS 的 vm.Interrupt 一致，代价是每次检查读一次原子变量
type AbortSignal struct {
	aborted atomic.Bool
}

// Abort 置位中断标记
func (s *AbortSignal) Abort() {
	if s != nil {
		s.aborted.Store(true)
	}
}

// Aborted 是否已请求中断
func (s *AbortSignal) Aborted() bool {
	return s != nil && s.aborted.Load()
}

// RegisterAbortSignal 注册一个脚本实例的中断信号
func RegisterAbortSignal(key string) *AbortSignal {
	signal := &AbortSignal{}
	abortSignals.Store(key, signal)
	return signal
}

// UnregisterAbortSignal 注销中断信号
//
// 只在确认该脚本不会再执行检查点后调用：过早注销会让还在跑的协程
// 在下一个检查点找不到信号，于是继续跑下去
func UnregisterAbortSignal(key string) {
	abortSignals.Delete(key)
}

// AbortScript 请求中断某个脚本实例，返回是否找到了对应信号
func AbortScript(key string) bool {
	value, ok := abortSignals.Load(key)
	if !ok {
		return false
	}
	value.(*AbortSignal).Abort()
	return true
}

// CheckAbort 中断检查点
//
// Go 引擎会在每个函数入口与循环体开头插入这个调用；
// 其它语言引擎不会用到它
//
// 用 runtime.Goexit 而不是 panic：recover() 拦不住 Goexit，
// 脚本即使写了 defer recover() 也无法把「被中断」吞掉继续跑，
// 失控协程一定会结束；Goexit 会正常执行已注册的 defer
func CheckAbort(key string) {
	if value, ok := abortSignals.Load(key); ok && value.(*AbortSignal).Aborted() {
		runtime.Goexit()
	}
}
