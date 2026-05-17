/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 00:30:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 00:30:00
 * @FilePath: \go-stress\mcp\browser\runtime.go
 * @Description: 浏览器模块入口：依赖注入、工具注册与生命周期
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package browser

import (
	"context"
	"encoding/json"
	"sync"

	"github.com/kamalyes/go-logger"
)

// Tool 模块对外注册的工具定义
type Tool struct {
	Name        string
	Description string
	InputSchema map[string]any
	Call        func(ctx context.Context, args json.RawMessage) (any, error)
}

// Options 组装浏览器模块所需的依赖（由核心 mcp.Server 注入）
type Options struct {
	// Config 启动配置
	Config Config
	// Log 日志
	Log logger.ILogger
	// WorkDir 返回当前工作目录，截图落盘用
	WorkDir func() string
	// ResolvePath 把相对路径解析到工作目录内
	ResolvePath func(string) (string, error)
	// Register 注册工具；核心据此塞进工具表
	Register func(tool Tool)
}

// Runtime 浏览器运行时：懒启动、推流、授权与审计都在这里
type Runtime struct {
	opts Options
	log  logger.ILogger

	cfgMu  sync.RWMutex
	cfg    Config
	grants map[string]bool

	rtMu sync.Mutex
	rt   *chromeRuntime

	cast *screencastHub

	liveMu  sync.Mutex
	live    browserAction
	actions []browserAction

	approverMu sync.Mutex
	approver   Approver
}

// New 创建浏览器运行时；Enabled=false 时只保留空实现，不注册任何工具
func New(opts Options) *Runtime {
	if opts.Log == nil {
		opts.Log = logger.NewEmptyLogger()
	}
	if opts.WorkDir == nil {
		opts.WorkDir = func() string { return "" }
	}
	if opts.ResolvePath == nil {
		opts.ResolvePath = func(path string) (string, error) { return path, nil }
	}

	runtime := &Runtime{
		opts:   opts,
		log:    opts.Log,
		cfg:    opts.Config,
		grants: make(map[string]bool, 4),
		cast:   newScreencastHub(),
	}
	if !opts.Config.Enabled {
		return runtime
	}

	// 永久白名单在启动时并入放行集合：手工编辑文件后重启即可生效
	if hosts, err := loadBrowserAllowFile(opts.Config.AllowFile); err != nil {
		runtime.log.WarnKV("读取浏览器永久白名单失败，忽略该文件", "path", opts.Config.AllowFile, "error", err)
	} else {
		for _, host := range hosts {
			runtime.grants[host] = true
		}
	}
	runtime.registerTools()
	return runtime
}

// Enabled 浏览器工具是否开启
func (r *Runtime) Enabled() bool {
	r.cfgMu.RLock()
	defer r.cfgMu.RUnlock()
	return r.cfg.Enabled
}

// registerTool 交给核心注册；没有注册回调时（单测）直接丢弃
func (r *Runtime) registerTool(tool *Tool) {
	if r.opts.Register != nil {
		r.opts.Register(*tool)
	}
}
