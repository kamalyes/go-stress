/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-22 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-22 00:00:00
 * @FilePath: \go-stress\executor\shared_vars.go
 * @Description: 跨 Worker 共享的变量表（后台保活任务写入，请求侧读取）
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package executor

import (
	"context"
	"sync"
	"sync/atomic"
)

// SharedVars 跨 Worker 共享的变量表
//
// 后台保活脚本写入的值必须让所有 Worker 同时看见：一个会话只该换一次，
// 而不是 -c 个 Worker 各换一次请求侧按「代」判断是否需要同步——
// 没有变化时只是一次原子读，热路径上不引入新的锁竞争
//
// 读写约定：
//   - 后台任务先 Snapshot 拿一份副本，在副本上跑脚本，成功后 Commit 回去
//   - 请求侧用 Sync 在本地变量表里合并一份，之后按需自用
//   - 「整组只该做一次」的动作（令牌续期、会话重建）用 SingleFlight
//
// 这样脚本永远碰不到别人正在读的那张表，也就不需要把锁带进请求热路径
type SharedVars struct {
	// mu 保护 vars；只在 Commit / Snapshot / Sync 命中新代时短暂持有
	mu sync.RWMutex
	// vars 当前共享值
	vars map[string]string
	// gen 内容代数：每次 Commit 自增，请求侧据此判断要不要重新合并
	gen atomic.Uint64

	// flightMu 保护单飞状态；与 mu 分开，避免执行 fn 期间挡住变量读取
	flightMu sync.Mutex
	// flying 是否已有调用方在执行
	flying bool
	// flightDone 当前这次执行的完成信号
	flightDone chan struct{}
	// flightErr 最近一次执行的结果，等待者拿到同一份结论
	flightErr error
}

// NewSharedVars 创建共享变量表，seed 作为初始值（通常是配置级静态变量）
func NewSharedVars(seed map[string]string) *SharedVars {
	s := &SharedVars{vars: make(map[string]string, len(seed)+4)}
	for key, value := range seed {
		s.vars[key] = value
	}
	// 代数从 1 起：请求侧的 seen 初值是 0，
	// 若初始值不占一代，Worker 就永远不会把种子值合并进自己的变量表
	s.gen.Store(1)
	return s
}

// Snapshot 复制一份当前值（nil 安全，返回可写的副本）
func (s *SharedVars) Snapshot() map[string]string {
	if s == nil {
		return make(map[string]string, 4)
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make(map[string]string, len(s.vars)+4)
	for key, value := range s.vars {
		out[key] = value
	}
	return out
}

// Commit 用一份新值整体替换共享表，并让代数自增
//
// 整表替换而不是按键合并：脚本删掉的键（例如手工失效的会话）必须真的从共享表消失，
// 否则每个新一轮的请求都会把它合并回来
func (s *SharedVars) Commit(vars map[string]string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	s.vars = make(map[string]string, len(vars)+4)
	for key, value := range vars {
		s.vars[key] = value
	}
	s.mu.Unlock()
	s.gen.Add(1)
}

// Generation 当前内容代数
func (s *SharedVars) Generation() uint64 {
	if s == nil {
		return 0
	}
	return s.gen.Load()
}

// Sync 把共享值合并进 dst，返回本次同步到的代数
//
// seen 为该 Worker 上次同步到的代数：相等说明共享表没变，直接返回，
// 整个调用只是两次函数内联与一次原子读
func (s *SharedVars) Sync(dst map[string]string, seen uint64) uint64 {
	if s == nil || dst == nil {
		return seen
	}
	gen := s.gen.Load()
	if gen == seen {
		return gen
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	for key, value := range s.vars {
		dst[key] = value
	}
	return gen
}

// SingleFlight 按共享代数单飞执行「整组只该做一次」的动作
//
// 令牌续期是典型场景：-c 500 同时收到 401 时只让一个 Worker 去换取新令牌，
// 其余等它结束并复用同一份新令牌；refresh_token 一次性的服务上，
// 各自刷新会互相作废，刚续上的请求立刻又 401；任何共享状态的一次性刷新
// （外部会话、签名密钥、配额续租）都可以复用这套语义
//
// observed 为调用方观察到的代数：
//   - 代数已前进：别人刚做完，直接返回 (false, nil)
//   - 有调用正在执行：等它结束并返回同样的结论（executed=false）
//   - 无人执行：由本调用执行 fn，成功后代数 +1（fn 自己 Commit 过则不再补）
//
// 失败不推进代数，下一次调用会重新尝试，而不是一次失败后整场压测放弃
// 未注入共享表（单独构造 Worker）时退化为本地执行
func (s *SharedVars) SingleFlight(ctx context.Context, observed uint64, fn func(context.Context) error) (bool, error) {
	if s == nil {
		return true, fn(ctx)
	}

	s.flightMu.Lock()
	if s.gen.Load() != observed {
		s.flightMu.Unlock()
		return false, nil
	}
	if s.flying {
		done := s.flightDone
		s.flightMu.Unlock()
		select {
		case <-done:
			s.flightMu.Lock()
			err := s.flightErr
			s.flightMu.Unlock()
			return false, err
		case <-ctx.Done():
			return false, ctx.Err()
		}
	}
	s.flying = true
	s.flightDone = make(chan struct{})
	s.flightErr = nil
	done := s.flightDone
	before := s.gen.Load()
	s.flightMu.Unlock()

	err := fn(ctx)

	s.flightMu.Lock()
	s.flightErr = err
	// fn 内部自己 Commit 过就不再补一代：代数表达的是内容变化次数，
	// 重复自增会让「按代判断要不要同步」多做一次无意义的合并
	if err == nil && s.gen.Load() == before {
		s.gen.Add(1)
	}
	s.flying = false
	close(done)
	s.flightMu.Unlock()
	return true, err
}
