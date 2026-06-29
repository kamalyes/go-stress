/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\assistant\skill\sandbox.go
 * @Description: 技能三层沙箱：路径白名单、命令白名单与网络/输出限制，默认拒绝越界访问
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package skill

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
)

// 沙箱限制层名称
//
// [EN] Sandbox layer names.
const (
	SandboxLayerPath    = "path"
	SandboxLayerCommand = "command"
	SandboxLayerNetwork = "network"
	SandboxLayerOutput  = "output"
)

// ErrSandboxViolation 沙箱越界哨兵错误，调用方用 errors.Is 判定
var ErrSandboxViolation = errors.New("技能沙箱越界")

// ViolationError 一次具体的越界记录：带层名与细节，方便审计与前端提示
type ViolationError struct {
	Layer  string `json:"layer"`
	Detail string `json:"detail"`
}

// Error 实现 error 接口
func (e *ViolationError) Error() string {
	return fmt.Sprintf("技能沙箱拒绝（%s）：%s", e.Layer, e.Detail)
}

// Unwrap 支持 errors.Is(err, ErrSandboxViolation)
func (e *ViolationError) Unwrap() error { return ErrSandboxViolation }

// Sandbox 技能三层沙箱配置
//
// 路径白名单限制文件工具只能访问指定根目录；命令白名单限制 shell_run 可执行命令；
// 网络开关与主机白名单限制访问外部地址；输出与单文件大小限制防止刷屏与写爆磁盘
//
// [EN] Three-layer sandbox: path allowlist, command allowlist, network/host policy and size caps.
type Sandbox struct {
	Paths          []string `yaml:"paths,omitempty" json:"paths,omitempty"`
	Commands       []string `yaml:"commands,omitempty" json:"commands,omitempty"`
	AllowNetwork   bool     `yaml:"allow_network,omitempty" json:"allow_network,omitempty"`
	AllowedHosts   []string `yaml:"allowed_hosts,omitempty" json:"allowed_hosts,omitempty"`
	MaxOutputBytes int      `yaml:"max_output_bytes,omitempty" json:"max_output_bytes,omitempty"`
	MaxFileBytes   int64    `yaml:"max_file_bytes,omitempty" json:"max_file_bytes,omitempty"`
}

// DefaultSandbox 默认沙箱：只允许访问工作目录，禁止执行命令与访问网络
//
// [EN] Default sandbox: workspace-only paths, no shell commands, no network.
func DefaultSandbox() *Sandbox {
	return &Sandbox{
		Paths:          []string{"."},
		Commands:       []string{},
		AllowNetwork:   false,
		AllowedHosts:   []string{},
		MaxOutputBytes: 64 * 1024,
		MaxFileBytes:   1 << 20,
	}
}

// WithDefaults 补齐零值限制：未写路径时按工作目录，未写输出上限时按 64KB
func (s *Sandbox) WithDefaults() *Sandbox {
	if s == nil {
		return nil
	}
	out := *s
	if len(out.Paths) == 0 {
		out.Paths = []string{"."}
	}
	if out.MaxOutputBytes <= 0 {
		out.MaxOutputBytes = 64 * 1024
	}
	if out.MaxFileBytes <= 0 {
		out.MaxFileBytes = 1 << 20
	}
	return &out
}

// 活跃技能上下文键
type activeSkillKey struct{}

// WithActive 把当前技能放进 context：工具调用前按它的沙箱校验
func WithActive(ctx context.Context, item Skill) context.Context {
	return context.WithValue(ctx, activeSkillKey{}, item)
}

// ActiveFromContext 取当前活跃技能
func ActiveFromContext(ctx context.Context) (Skill, bool) {
	if ctx == nil {
		return Skill{}, false
	}
	item, ok := ctx.Value(activeSkillKey{}).(Skill)
	return item, ok
}

// 文件类工具携带路径的参数名
var pathArgNames = []string{"path", "file", "file_path", "dir", "directory", "target_path"}

// 网络类工具名
var networkToolNames = map[string]bool{
	"browser_open":     true,
	"browser_navigate": true,
	"http_request":     true,
	"http_get":         true,
	"fetch_url":        true,
	"web_fetch":        true,
}

// CheckToolCall 按工具名与入参执行沙箱校验；baseDir 为工作目录（相对路径基准）
//
// 任一层不通过都返回 *ViolationError，调用方据此拒绝执行并记审计
//
// [EN] Validates a tool call against the sandbox; returns *ViolationError on any violation.
func (s *Sandbox) CheckToolCall(toolName string, args json.RawMessage, baseDir string) error {
	if s == nil {
		return nil
	}
	policy := s.WithDefaults()
	var input map[string]any
	if len(args) > 0 {
		_ = json.Unmarshal(args, &input)
	}

	// 路径层：任何工具带了路径参数都要落在白名单内
	for _, key := range pathArgNames {
		value, ok := input[key].(string)
		if !ok || strings.TrimSpace(value) == "" {
			continue
		}
		if err := policy.CheckPath(value, baseDir); err != nil {
			return err
		}
	}

	// 命令层：shell_run 按命令白名单逐段校验
	if toolName == "shell_run" {
		command, _ := input["command"].(string)
		if strings.TrimSpace(command) == "" {
			command, _ = input["cmd"].(string)
		}
		if err := policy.CheckCommand(command); err != nil {
			return err
		}
	}

	// 网络层：网络类工具或带 url 参数的调用要过主机白名单
	if networkToolNames[toolName] || input["url"] != nil {
		rawURL, _ := input["url"].(string)
		if err := policy.CheckNetwork(rawURL); err != nil {
			return err
		}
	}

	// 写入大小限制：防止单个文件写爆磁盘
	if toolName == "workspace_write" {
		if content, ok := input["content"].(string); ok && int64(len(content)) > policy.MaxFileBytes {
			return &ViolationError{
				Layer:  SandboxLayerOutput,
				Detail: fmt.Sprintf("写入内容 %d 字节超过上限 %d", len(content), policy.MaxFileBytes),
			}
		}
	}
	return nil
}

// CheckPath 校验路径是否落在允许根目录内；解析符号链接后判断，防止借软链逃逸
//
// [EN] Ensures the path stays inside allowed roots after symlink resolution.
func (s *Sandbox) CheckPath(target, baseDir string) error {
	policy := s.WithDefaults()
	if policy == nil {
		return nil
	}
	if strings.TrimSpace(baseDir) == "" {
		baseDir, _ = os.Getwd()
	}
	baseAbs, err := filepath.Abs(baseDir)
	if err != nil {
		return &ViolationError{Layer: SandboxLayerPath, Detail: "工作目录无法解析: " + err.Error()}
	}
	resolved := target
	if !filepath.IsAbs(resolved) {
		resolved = filepath.Join(baseAbs, resolved)
	}
	resolved = filepath.Clean(resolved)
	resolved = resolveSymlinkPrefix(resolved)

	roots := make([]string, 0, len(policy.Paths))
	for _, root := range policy.Paths {
		rootPath := root
		if !filepath.IsAbs(rootPath) {
			rootPath = filepath.Join(baseAbs, rootPath)
		}
		rootAbs := resolveSymlinkPrefix(filepath.Clean(rootPath))
		roots = append(roots, rootAbs)
	}
	for _, root := range roots {
		if resolved == root || strings.HasPrefix(resolved, root+string(filepath.Separator)) {
			return nil
		}
	}
	return &ViolationError{
		Layer:  SandboxLayerPath,
		Detail: fmt.Sprintf("路径 %s 不在允许范围 %s", target, strings.Join(policy.Paths, ", ")),
	}
}

// resolveSymlinkPrefix 对存在的前缀做符号链接解析，不存在部分保持原样
func resolveSymlinkPrefix(path string) string {
	existing := path
	var suffix []string
	for {
		if resolved, err := filepath.EvalSymlinks(existing); err == nil {
			parts := append([]string{resolved}, suffix...)
			return filepath.Join(parts...)
		}
		parent := filepath.Dir(existing)
		if parent == existing {
			return path
		}
		suffix = append([]string{filepath.Base(existing)}, suffix...)
		existing = parent
	}
}

// CheckCommand 校验命令：按 && || ; | 与换行拆段，每段可执行命令都必须在白名单
//
// 白名单为空表示禁止执行任何命令
//
// [EN] Validates every command segment against the allowlist; empty allowlist denies all.
func (s *Sandbox) CheckCommand(command string) error {
	policy := s.WithDefaults()
	if policy == nil {
		return nil
	}
	segments := splitCommandSegments(command)
	if len(segments) == 0 {
		return &ViolationError{Layer: SandboxLayerCommand, Detail: "空命令"}
	}
	allowed := make(map[string]bool, len(policy.Commands))
	for _, name := range policy.Commands {
		allowed[strings.TrimSpace(name)] = true
	}
	for _, segment := range segments {
		token := commandToken(segment)
		if token == "" {
			continue
		}
		base := filepath.Base(token)
		if !allowed[base] && !allowed[token] {
			return &ViolationError{
				Layer:  SandboxLayerCommand,
				Detail: fmt.Sprintf("命令 %s 不在白名单（允许：%s）", base, strings.Join(policy.Commands, ", ")),
			}
		}
	}
	return nil
}

// splitCommandSegments 按命令分隔符拆分
func splitCommandSegments(command string) []string {
	normalized := strings.NewReplacer("&&", "\n", "||", "\n", ";", "\n", "|", "\n", "`", "\n").Replace(command)
	raw := strings.Split(normalized, "\n")
	out := make([]string, 0, len(raw))
	for _, item := range raw {
		item = strings.TrimSpace(item)
		if item != "" {
			out = append(out, item)
		}
	}
	return out
}

// commandToken 取一段命令的可执行文件名，跳过前置环境变量赋值
func commandToken(segment string) string {
	fields := strings.Fields(segment)
	for _, field := range fields {
		if strings.Contains(field, "=") && !strings.HasPrefix(field, "./") && !strings.HasPrefix(field, "/") {
			continue
		}
		return strings.Trim(field, `"'`)
	}
	return ""
}

// CheckNetwork 校验网络访问：未开启网络直接拒绝；配置了主机白名单时按后缀匹配
//
// [EN] Denies network access unless enabled; restricts hosts when an allowlist is configured.
func (s *Sandbox) CheckNetwork(rawURL string) error {
	policy := s.WithDefaults()
	if policy == nil {
		return nil
	}
	if !policy.AllowNetwork {
		return &ViolationError{Layer: SandboxLayerNetwork, Detail: "该技能未开启网络访问"}
	}
	if len(policy.AllowedHosts) == 0 {
		return nil
	}
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return &ViolationError{Layer: SandboxLayerNetwork, Detail: "缺少目标地址"}
	}
	parsed, err := url.Parse(rawURL)
	if err != nil || parsed.Hostname() == "" {
		return &ViolationError{Layer: SandboxLayerNetwork, Detail: "无法解析目标主机: " + rawURL}
	}
	host := strings.ToLower(parsed.Hostname())
	for _, allowed := range policy.AllowedHosts {
		allowed = strings.ToLower(strings.TrimSpace(allowed))
		if allowed == "" {
			continue
		}
		if host == allowed || strings.HasSuffix(host, "."+allowed) {
			return nil
		}
	}
	return &ViolationError{
		Layer:  SandboxLayerNetwork,
		Detail: fmt.Sprintf("主机 %s 不在白名单（允许：%s）", host, strings.Join(policy.AllowedHosts, ", ")),
	}
}

// TruncateOutput 按输出上限截断工具结果，避免大输出撑爆上下文
func (s *Sandbox) TruncateOutput(output string) string {
	if s == nil {
		return output
	}
	limit := s.WithDefaults().MaxOutputBytes
	if limit <= 0 || len(output) <= limit {
		return output
	}
	cut := output[:limit]
	for len(cut) > 0 && cut[len(cut)-1]&0xC0 == 0x80 {
		cut = cut[:len(cut)-1]
	}
	return cut + fmt.Sprintf("\n…（输出超过 %d 字节已截断）", limit)
}
