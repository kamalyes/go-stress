/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 05:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 05:00:00
 * @FilePath: \go-stress\internal\assistant\memory\shared.go
 * @Description: 进程内共享记忆存储：助手服务与 MCP 工具读写同一份记忆，避免各开各的缓存
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package memory

import (
	"path/filepath"
	"strings"
	"sync"
)

var (
	sharedMu     sync.Mutex
	sharedStores = map[string]*Store{}
)

// SharedStore 返回按目录共享的存储实例：同一目录在进程内只加载一次，
// 助手与 MCP 跨工具桥接写的是同一份内存与磁盘，不会互相覆盖
func SharedStore(dir string) *Store {
	if strings.TrimSpace(dir) == "" {
		dir = defaultDir()
	}
	if abs, err := filepath.Abs(dir); err == nil {
		dir = abs
	}

	sharedMu.Lock()
	defer sharedMu.Unlock()
	if store, ok := sharedStores[dir]; ok {
		return store
	}
	store := NewStore(dir)
	sharedStores[dir] = store
	return store
}
