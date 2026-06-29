/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2025-12-30 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-01-23 00:00:00
 * @FilePath: \go-stress\executor\pool.go
 * @Description: 客户端连接池（使用 syncx.Pool 优化）
 *
 * Copyright (c) 2025 by kamalyes, All Rights Reserved.
 */
package executor

import (
	"github.com/kamalyes/go-toolbox/pkg/syncx"
)

// ClientPool 客户端连接池（使用 syncx.Pool）
type ClientPool struct {
	factory ClientFactory
	pool    *syncx.Pool[Client]
}

// NewClientPool 创建客户端连接池
//
// 不接收容量参数：底层 syncx.Pool 没有上限语义，传进来的数字会被静默忽略
// 实际并发上限由 Worker 数决定——每个 Worker 取一个客户端、跑完归还
func NewClientPool(factory ClientFactory) *ClientPool {
	return &ClientPool{
		factory: factory,
		pool: syncx.NewPool(func() Client {
			client, _ := factory()
			return client
		}),
	}
}

// Get 从池中获取客户端
func (cp *ClientPool) Get() (Client, error) {
	// syncx.Pool 自动管理对象创建和复用
	client := cp.pool.Get()
	if client != nil {
		return client, nil
	}

	// 池的构造函数签名不带错误，构造失败时只能回一个 nil，错误被吞掉
	// 直接返回 (nil, nil) 会让 Worker 在 nil 客户端上调用 Connect 而 panic，
	// 所以这里再构造一次，把真正的错误交给调用方
	return cp.factory()
}

// Put 将客户端放回池中
func (cp *ClientPool) Put(client Client) {
	if client != nil {
		cp.pool.Put(client)
	}
}

// Close 关闭连接池
func (cp *ClientPool) Close() {
	// syncx.Pool 会自动处理清理
	// 不需要手动关闭每个客户端
}
