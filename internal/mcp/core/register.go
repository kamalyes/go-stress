/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-16 10:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-16 10:00:00
 * @FilePath: \go-stress\mcp\core\register.go
 * @Description: MCP 工具注册表与共享基建：各能力子包只依赖这里，不反向依赖 Server
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package core

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// DefaultRunsDir 与 Master 的 artifact-dir 默认值保持一致
const DefaultRunsDir = "runs"

// Tool 一个 MCP 工具
type Tool struct {
	Name string
	// Title 展示用短标题：客户端工具列表据此识别，不影响调用
	Title       string
	Description string
	InputSchema map[string]any
	// Annotations 显式声明的 MCP 工具注解（readOnlyHint 等）；为空时由 Server 按工具名推断
	Annotations map[string]any
	Call        func(ctx context.Context, args json.RawMessage) (any, error)
}

// Registry 工具注册表：承载工具集合与文件工具的工作目录边界
//
// 子包通过 Register(registry) 把工具注册进来，Server 只负责协议层；
// 这样各能力域可以独立成包，也不会出现包循环依赖
type Registry struct {
	tools   map[string]*Tool
	order   []string
	workDir string
	runsDir string
	version string
}

// NewRegistry 创建注册表；workDir 为空时取进程当前目录
func NewRegistry(version, workDir, runsDir string) *Registry {
	registry := &Registry{
		tools:   make(map[string]*Tool),
		workDir: normalizeDir(workDir),
		runsDir: runsDir,
		version: version,
	}
	if registry.workDir == "" {
		if cwd, err := os.Getwd(); err == nil {
			registry.workDir = normalizeDir(cwd)
		}
	}
	if registry.runsDir == "" {
		registry.runsDir = DefaultRunsDir
	}
	return registry
}

// normalizeDir 转绝对路径并解析符号链接
//
// macOS 上 /var 指向 /private/var；不先规范化，后面每次越界检查都会把合法路径判成逃逸
func normalizeDir(dir string) string {
	trimmed := strings.TrimSpace(dir)
	if trimmed == "" {
		return ""
	}
	abs, err := filepath.Abs(trimmed)
	if err != nil {
		return trimmed
	}
	if resolved, evalErr := filepath.EvalSymlinks(abs); evalErr == nil {
		return resolved
	}
	return abs
}

// Add 注册一个工具；同名工具后者覆盖并保持首次注册位置
//
// 注册时统一包一层参数校验：别名归一、未知参数拦截与必填报错都走 core 同一套逻辑，
// 业务工具不用各自处理模型传错键名的情况
func (r *Registry) Add(tool *Tool) {
	if tool == nil || strings.TrimSpace(tool.Name) == "" {
		return
	}
	if _, exists := r.tools[tool.Name]; !exists {
		r.order = append(r.order, tool.Name)
	}
	r.tools[tool.Name] = guardCall(tool)
}

// Remove 移除一个工具；不存在时静默忽略
func (r *Registry) Remove(name string) {
	if _, exists := r.tools[name]; !exists {
		return
	}
	delete(r.tools, name)
	kept := make([]string, 0, len(r.order))
	for _, item := range r.order {
		if item != name {
			kept = append(kept, item)
		}
	}
	r.order = kept
}

// Get 按名字取工具
func (r *Registry) Get(name string) (*Tool, bool) {
	tool, ok := r.tools[name]
	return tool, ok
}

// Names 按注册顺序返回工具名（副本，调用方可安全修改）
func (r *Registry) Names() []string {
	return append([]string(nil), r.order...)
}

// Count 已注册工具数量
func (r *Registry) Count() int { return len(r.order) }

// Version 构建版本
func (r *Registry) Version() string { return r.version }

// WorkDir 文件与命令工具的活动目录
func (r *Registry) WorkDir() string { return r.workDir }

// SetWorkDir 指定文件与命令工具的活动目录
func (r *Registry) SetWorkDir(dir string) {
	if normalized := normalizeDir(dir); normalized != "" {
		r.workDir = normalized
	}
}

// RunsDir 报告产物根目录
func (r *Registry) RunsDir() string { return r.runsDir }

// SetRunsDir 指定报告产物根目录
func (r *Registry) SetRunsDir(dir string) {
	if trimmed := strings.TrimSpace(dir); trimmed != "" {
		r.runsDir = trimmed
	}
}

// ResolvePath 把路径解析到工作目录内，越界与符号链接逃逸都拒绝
func (r *Registry) ResolvePath(raw string) (string, error) {
	path := strings.TrimSpace(raw)
	if path == "" {
		return "", fmt.Errorf("path 不能为空")
	}

	root := r.workDir
	if root == "" {
		cwd, err := os.Getwd()
		if err != nil {
			return "", fmt.Errorf("获取工作目录失败: %w", err)
		}
		root = cwd
	}
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return "", fmt.Errorf("解析工作目录失败: %w", err)
	}
	// 工作目录本身可能是符号链接（macOS /var → /private/var），
	// 两种形态都作为合法根，避免同一目录因前缀不同被误判为越界
	roots := []string{rootAbs}
	if real := realPathAllowMissing(rootAbs); real != "" && real != rootAbs {
		roots = append(roots, real)
	}

	target := path
	if !filepath.IsAbs(target) {
		target = filepath.Join(rootAbs, target)
	}
	absPath, err := filepath.Abs(target)
	if err != nil {
		return "", fmt.Errorf("解析路径失败: %w", err)
	}

	// 目标可能还不存在（新建文件）：存在就解析符号链接，不存在就解析父目录再拼回名字
	//
	// 一旦拿到真实路径，就只按真实路径判断：符号链接本身在工作目录内、
	// 但指向目录外时必须拒绝，不能拿字面路径放行
	if real := realPathAllowMissing(absPath); real != "" {
		for _, rootPath := range roots {
			if WithinRoot(rootPath, real) {
				return absPath, nil
			}
		}
		return "", fmt.Errorf("只允许访问工作目录内（%s）: %s", rootAbs, path)
	}
	for _, rootPath := range roots {
		if WithinRoot(rootPath, absPath) {
			return absPath, nil
		}
	}
	return "", fmt.Errorf("只允许访问工作目录内（%s）: %s", rootAbs, path)
}

// realPathAllowMissing 取真实路径；目标不存在时解析父目录，符号链接逃逸仍会被识别
func realPathAllowMissing(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	if resolvedDir, err := filepath.EvalSymlinks(filepath.Dir(path)); err == nil {
		return filepath.Join(resolvedDir, filepath.Base(path))
	}
	return ""
}

// ReadText 取内联内容或读取工作目录内的文件
//
// 走 ResolvePath 而不是直接 os.ReadFile：MCP HTTP 服务可能暴露给远端，
// 不能让一个 path 参数读到工作目录外的任意文件
func (r *Registry) ReadText(inline, path, label string) (string, error) {
	if strings.TrimSpace(inline) != "" {
		return inline, nil
	}
	if strings.TrimSpace(path) == "" {
		return "", fmt.Errorf("%s 或 path 至少提供一个", label)
	}
	absPath, err := r.ResolvePath(path)
	if err != nil {
		return "", err
	}
	data, err := os.ReadFile(absPath)
	if err != nil {
		return "", fmt.Errorf("读取 %s 失败: %w", path, err)
	}
	return string(data), nil
}

// WithinRoot 判断 target 是否落在 root 内
func WithinRoot(root, target string) bool {
	relative, err := filepath.Rel(root, target)
	if err != nil {
		return false
	}
	return relative == "." || (relative != ".." && !strings.HasPrefix(relative, ".."+string(filepath.Separator)))
}

// ToolFunc 需要访问注册表（工作目录、报告目录）的工具实现
type ToolFunc func(r *Registry, ctx context.Context, args json.RawMessage) (any, error)

// Bind 把工具实现绑定成 MCP 回调；子包用普通函数即可，无需给 Registry 加方法
func Bind(r *Registry, fn ToolFunc) func(ctx context.Context, args json.RawMessage) (any, error) {
	return func(ctx context.Context, args json.RawMessage) (any, error) {
		return fn(r, ctx, args)
	}
}
