/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-26 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-26 00:00:00
 * @FilePath: \go-stress\internal\assistant\approval_policy.go
 * @Description: 规则化 HITL 审批策略：按工具、命令、路径、域名与风险级别决定放行、拒绝或人工确认
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/kamalyes/go-stress/internal/mcp"
	"github.com/kamalyes/go-stress/internal/model"
)

// 审批动作
//
// [EN] Policy actions.
const (
	PolicyActionAllow = "allow" // 自动放行 | [EN] allow automatically
	PolicyActionDeny  = "deny"  // 直接拒绝 | [EN] deny immediately
	PolicyActionAsk   = "ask"   // 交给人工确认 | [EN] ask the user
)

// 风险级别
//
// [EN] Risk levels used by policy matching.
const (
	RiskLow    = "low"
	RiskMedium = "medium"
	RiskHigh   = "high"
)

// ApprovalPolicy 一条审批策略
//
// 多个匹配维度之间是「与」关系，同一维度内的多个值之间是「或」关系；
// 未填写的维度不参与匹配。优先级数字越大越先命中，同优先级按创建顺序
//
// [EN] One approval policy. Dimensions are ANDed, values within a dimension are ORed,
// [EN] and empty dimensions are ignored. Higher priority matches first.
type ApprovalPolicy struct {
	ID              string    `json:"id"`
	Name            string    `json:"name,omitempty"`
	Enabled         bool      `json:"enabled"`
	Priority        int       `json:"priority,omitempty"`
	Action          string    `json:"action"`                     // allow / deny / ask
	Kinds           []string  `json:"kinds,omitempty"`            // browser_host / tool
	Tools           []string  `json:"tools,omitempty"`            // 工具名，支持前缀通配 shell_*
	RiskLevels      []string  `json:"risk_levels,omitempty"`      // low / medium / high
	CommandPatterns []string  `json:"command_patterns,omitempty"` // 命令正则
	PathPrefixes    []string  `json:"path_prefixes,omitempty"`    // 路径前缀
	HostPatterns    []string  `json:"host_patterns,omitempty"`    // 域名，支持 *.example.com 与 *
	Reason          string    `json:"reason,omitempty"`           // 命中说明 | [EN] explanation shown to the model
	CreatedAt       time.Time `json:"created_at,omitempty"`
	UpdatedAt       time.Time `json:"updated_at,omitempty"`
}

// compiledPolicy 编译后的策略：正则只编译一次
//
// [EN] A policy with precompiled regexes so matching stays cheap on every tool call.
type compiledPolicy struct {
	policy      ApprovalPolicy
	commandRegs []*regexp.Regexp
	order       int
}

// policyStore 策略存储：JSON 文件落盘，内存保留编译结果
//
// [EN] Policy store persisted as JSON with compiled regexes kept in memory.
type policyStore struct {
	path string
	mu   sync.RWMutex
	list []*compiledPolicy
}

// defaultPolicyPath 策略文件路径：GO_STRESS_APPROVAL_POLICIES 可覆盖
//
// [EN] Policy file path; overridable via GO_STRESS_APPROVAL_POLICIES.
func defaultPolicyPath() string {
	if path := strings.TrimSpace(os.Getenv("GO_STRESS_APPROVAL_POLICIES")); path != "" {
		return path
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "approval-policies.json"
	}
	return filepath.Join(home, ".go-stress", "approval-policies.json")
}

// newPolicyStore 创建策略存储并载入已有策略
//
// [EN] Creates a policy store and loads existing policies from disk.
func newPolicyStore(path string) *policyStore {
	store := &policyStore{path: path}
	_ = store.reload()
	return store
}

// reload 从磁盘重新载入；文件不存在视为空列表
//
// [EN] Reloads policies from disk; a missing file means an empty list.
func (s *policyStore) reload() error {
	if strings.TrimSpace(s.path) == "" {
		return nil
	}
	data, err := os.ReadFile(s.path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return fmt.Errorf("读取审批策略失败: %w", err)
	}
	var policies []ApprovalPolicy
	if len(strings.TrimSpace(string(data))) > 0 {
		if err := json.Unmarshal(data, &policies); err != nil {
			return fmt.Errorf("解析审批策略失败: %w", err)
		}
	}
	compiled, err := compilePolicies(policies)
	if err != nil {
		return err
	}
	s.mu.Lock()
	s.list = compiled
	s.mu.Unlock()
	return nil
}

// persistLocked 写入磁盘；调用方需持写锁
//
// [EN] Persists policies to disk; caller must hold the write lock.
func (s *policyStore) persistLocked() error {
	if strings.TrimSpace(s.path) == "" {
		return nil
	}
	policies := make([]ApprovalPolicy, 0, len(s.list))
	for _, item := range s.list {
		policies = append(policies, item.policy)
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return fmt.Errorf("创建策略目录失败: %w", err)
	}
	data, err := json.MarshalIndent(policies, "", "  ")
	if err != nil {
		return fmt.Errorf("序列化审批策略失败: %w", err)
	}
	temp := s.path + ".tmp"
	if err := os.WriteFile(temp, append(data, '\n'), 0o600); err != nil {
		return fmt.Errorf("写入审批策略失败: %w", err)
	}
	if err := os.Rename(temp, s.path); err != nil {
		_ = os.Remove(temp)
		return fmt.Errorf("保存审批策略失败: %w", err)
	}
	return nil
}

// compilePolicies 校验并编译策略列表，按优先级降序排序
//
// [EN] Validates and compiles policies, sorted by priority descending.
func compilePolicies(policies []ApprovalPolicy) ([]*compiledPolicy, error) {
	out := make([]*compiledPolicy, 0, len(policies))
	for index, policy := range policies {
		if err := validateApprovalPolicy(&policy); err != nil {
			return nil, err
		}
		item := &compiledPolicy{policy: policy, order: index}
		for _, pattern := range policy.CommandPatterns {
			re, err := regexp.Compile(pattern)
			if err != nil {
				return nil, fmt.Errorf("策略 %s 的命令正则非法: %w", policy.ID, err)
			}
			item.commandRegs = append(item.commandRegs, re)
		}
		out = append(out, item)
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].policy.Priority != out[j].policy.Priority {
			return out[i].policy.Priority > out[j].policy.Priority
		}
		return out[i].order < out[j].order
	})
	return out, nil
}

// validateApprovalPolicy 校验单条策略并补齐默认值
//
// [EN] Validates one policy and fills defaults.
func validateApprovalPolicy(policy *ApprovalPolicy) error {
	if policy == nil {
		return fmt.Errorf("策略不能为空")
	}
	policy.Action = strings.ToLower(strings.TrimSpace(policy.Action))
	switch policy.Action {
	case PolicyActionAllow, PolicyActionDeny, PolicyActionAsk:
	default:
		return fmt.Errorf("策略动作只支持 allow / deny / ask")
	}
	if len(policy.Kinds) == 0 && len(policy.Tools) == 0 && len(policy.RiskLevels) == 0 &&
		len(policy.CommandPatterns) == 0 && len(policy.PathPrefixes) == 0 && len(policy.HostPatterns) == 0 {
		return fmt.Errorf("策略至少需要一个匹配条件（工具、风险级别、命令、路径或域名）")
	}
	for _, level := range policy.RiskLevels {
		switch strings.ToLower(strings.TrimSpace(level)) {
		case RiskLow, RiskMedium, RiskHigh:
		default:
			return fmt.Errorf("风险级别只支持 low / medium / high: %s", level)
		}
	}
	for _, pattern := range policy.CommandPatterns {
		if _, err := regexp.Compile(pattern); err != nil {
			return fmt.Errorf("命令正则非法: %w", err)
		}
	}
	return nil
}

// List 返回全部策略（已按优先级排序）
//
// [EN] Returns all policies sorted by priority.
func (s *policyStore) List() []ApprovalPolicy {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]ApprovalPolicy, 0, len(s.list))
	for _, item := range s.list {
		out = append(out, item.policy)
	}
	return out
}

// Upsert 新增或更新策略
//
// [EN] Creates or updates a policy.
func (s *policyStore) Upsert(policy ApprovalPolicy) (ApprovalPolicy, error) {
	if s == nil {
		return ApprovalPolicy{}, fmt.Errorf("策略存储不可用")
	}
	now := time.Now()
	policy.ID = strings.TrimSpace(policy.ID)
	if policy.ID == "" {
		policy.ID = "pol_" + randomHex(6)
		policy.CreatedAt = now
	}
	policy.UpdatedAt = now
	if err := validateApprovalPolicy(&policy); err != nil {
		return ApprovalPolicy{}, err
	}
	item := &compiledPolicy{policy: policy}
	for _, pattern := range policy.CommandPatterns {
		re, err := regexp.Compile(pattern)
		if err != nil {
			return ApprovalPolicy{}, fmt.Errorf("命令正则非法: %w", err)
		}
		item.commandRegs = append(item.commandRegs, re)
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	replaced := false
	for index, existing := range s.list {
		if existing.policy.ID == policy.ID {
			if existing.policy.CreatedAt.IsZero() {
				item.policy.CreatedAt = now
			} else {
				item.policy.CreatedAt = existing.policy.CreatedAt
			}
			s.list[index] = item
			replaced = true
			break
		}
	}
	if !replaced {
		s.list = append(s.list, item)
	}
	sort.SliceStable(s.list, func(i, j int) bool {
		if s.list[i].policy.Priority != s.list[j].policy.Priority {
			return s.list[i].policy.Priority > s.list[j].policy.Priority
		}
		return s.list[i].policy.CreatedAt.Before(s.list[j].policy.CreatedAt)
	})
	if err := s.persistLocked(); err != nil {
		return ApprovalPolicy{}, err
	}
	return item.policy, nil
}

// Delete 按 ID 删除策略
//
// [EN] Deletes a policy by ID.
func (s *policyStore) Delete(id string) error {
	if s == nil {
		return fmt.Errorf("策略存储不可用")
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return fmt.Errorf("缺少策略 ID")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	found := false
	kept := make([]*compiledPolicy, 0, len(s.list))
	for _, item := range s.list {
		if item.policy.ID == id {
			found = true
			continue
		}
		kept = append(kept, item)
	}
	if !found {
		return fmt.Errorf("策略不存在: %s", id)
	}
	s.list = kept
	return s.persistLocked()
}

// Evaluate 按策略评估一次审批请求
//
// 返回命中的动作与策略；没有任何策略命中时返回 ask，由调用方按审批模式兜底
//
// [EN] Evaluates a request against policies; returns ask when nothing matches.
func (s *policyStore) Evaluate(request mcp.ApprovalRequest) (string, *ApprovalPolicy) {
	if s == nil {
		return PolicyActionAsk, nil
	}
	risk := classifyApprovalRisk(request)
	s.mu.RLock()
	defer s.mu.RUnlock()
	for _, item := range s.list {
		if !item.policy.Enabled {
			continue
		}
		if item.matches(request, risk) {
			matched := item.policy
			return matched.Action, &matched
		}
	}
	return PolicyActionAsk, nil
}

// matches 判断策略是否命中请求
//
// [EN] Reports whether a policy matches the given request.
func (c *compiledPolicy) matches(request mcp.ApprovalRequest, risk string) bool {
	p := c.policy
	if len(p.Kinds) > 0 && !matchStringList(p.Kinds, request.Kind, false) {
		return false
	}
	if len(p.Tools) > 0 && !matchStringList(p.Tools, request.Tool, true) {
		return false
	}
	if len(p.RiskLevels) > 0 && !matchStringList(p.RiskLevels, risk, false) {
		return false
	}
	if len(p.CommandPatterns) > 0 {
		if strings.TrimSpace(request.Command) == "" {
			return false
		}
		hit := false
		for _, re := range c.commandRegs {
			if re.MatchString(request.Command) {
				hit = true
				break
			}
		}
		if !hit {
			return false
		}
	}
	if len(p.PathPrefixes) > 0 {
		if strings.TrimSpace(request.Path) == "" {
			return false
		}
		path := filepath.Clean(request.Path)
		hit := false
		for _, prefix := range p.PathPrefixes {
			prefix = filepath.Clean(strings.TrimSpace(prefix))
			if prefix == "" || prefix == "." {
				continue
			}
			if path == prefix || strings.HasPrefix(path, prefix+string(filepath.Separator)) {
				hit = true
				break
			}
		}
		if !hit {
			return false
		}
	}
	if len(p.HostPatterns) > 0 {
		if strings.TrimSpace(request.Host) == "" {
			return false
		}
		host := normalizeHost(request.Host)
		hit := false
		for _, pattern := range p.HostPatterns {
			if matchHostPattern(pattern, host) {
				hit = true
				break
			}
		}
		if !hit {
			return false
		}
	}
	return true
}

// matchStringList 列表匹配：支持大小写不敏感与工具名前缀通配
//
// [EN] Matches a value against a list, case-insensitively and with tool-name prefix wildcards.
func matchStringList(list []string, value string, allowWildcard bool) bool {
	value = strings.ToLower(strings.TrimSpace(value))
	for _, raw := range list {
		item := strings.ToLower(strings.TrimSpace(raw))
		if item == "" {
			continue
		}
		if allowWildcard && strings.HasSuffix(item, "*") {
			if strings.HasPrefix(value, strings.TrimSuffix(item, "*")) {
				return true
			}
			continue
		}
		if item == value {
			return true
		}
	}
	return false
}

// matchHostPattern 域名匹配：支持 * 与 *.example.com
//
// [EN] Matches a host against exact, wildcard-subdomain or catch-all patterns.
func matchHostPattern(pattern, host string) bool {
	pattern = normalizeHost(pattern)
	if pattern == "" {
		return false
	}
	if pattern == "*" {
		return true
	}
	if strings.HasPrefix(pattern, "*.") {
		suffix := strings.TrimPrefix(pattern, "*")
		return strings.HasSuffix(host, suffix) && len(host) > len(suffix)
	}
	return host == pattern
}

// normalizeHost 归一域名：小写、去端口、去尾点
//
// [EN] Normalizes a host: lowercase, port stripped, trailing dot removed.
func normalizeHost(host string) string {
	host = strings.ToLower(strings.TrimSpace(host))
	if idx := strings.Index(host, ":"); idx >= 0 {
		host = host[:idx]
	}
	return strings.TrimSuffix(host, ".")
}

// classifyApprovalRisk 根据工具与告警粗分风险级别
//
// [EN] Classifies request risk from the tool name and warnings.
func classifyApprovalRisk(request mcp.ApprovalRequest) string {
	if len(request.Warnings) > 0 {
		return RiskHigh
	}
	if request.Kind == mcp.ApprovalKindBrowserHost {
		return RiskMedium
	}
	switch request.Tool {
	case "shell_run", "workspace_write", "workspace_edit", "browser_eval",
		"stress_save_config", "stress_run":
		return RiskHigh
	}
	if strings.HasPrefix(request.Tool, "ops_") {
		return RiskMedium
	}
	return RiskLow
}

// randomHex 生成 n 字节随机数的十六进制串
//
// [EN] Generates a hex string from n random bytes.
func randomHex(n int) string {
	buf := make([]byte, n)
	if _, err := rand.Read(buf); err != nil {
		return fmt.Sprintf("%x", time.Now().UnixNano())
	}
	return hex.EncodeToString(buf)
}

// auditApproval 记录一次审批结论：日志 + 可选审计钩子
//
// [EN] Records an approval verdict to the logger and the optional audit hook.
func (s *Service) auditApproval(request mcp.ApprovalRequest, allowed bool, reason string) {
	target := request.Tool
	if strings.TrimSpace(target) == "" {
		target = request.Host
	}
	entry := model.AuditEntry{
		Time:    s.now(),
		Actor:   "assistant",
		Action:  "tool_approval",
		Target:  target,
		Allowed: allowed,
		Reason:  reason,
	}
	s.mu.RLock()
	hook := s.approvalAudit
	s.mu.RUnlock()
	if hook != nil {
		hook(entry)
	}
}

// SetApprovalAudit 挂载审批审计钩子：装配层把记录写进统一审计
//
// [EN] Registers the approval audit hook so the assembly layer can persist entries.
func (s *Service) SetApprovalAudit(hook func(model.AuditEntry)) {
	s.mu.Lock()
	s.approvalAudit = hook
	s.mu.Unlock()
}

// Policies 返回策略存储（测试与装配层使用）
//
// [EN] Returns the policy store for tests and wiring.
func (s *Service) Policies() []ApprovalPolicy {
	if s.policies == nil {
		return nil
	}
	return s.policies.List()
}

// HandleApprovalPolicies GET 列表 / POST 新增或更新 / DELETE 删除
//
// [EN] Lists, upserts or deletes approval policies.
func (s *Service) HandleApprovalPolicies(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		writeJSON(w, http.StatusOK, map[string]any{
			"policies": s.Policies(),
			"mode":     s.ApprovalMode(),
		})
	case http.MethodPost:
		body, err := io.ReadAll(io.LimitReader(r.Body, maxApprovalBody*4))
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "读取请求体失败: " + err.Error()})
			return
		}
		var input ApprovalPolicy
		if err := json.Unmarshal(body, &input); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": "请求体解析失败: " + err.Error()})
			return
		}
		saved, err := s.policies.Upsert(input)
		if err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		s.log.InfoKV("审批策略已保存", "id", saved.ID, "action", saved.Action)
		writeJSON(w, http.StatusOK, map[string]any{"policy": saved})
	case http.MethodDelete:
		id := strings.TrimSpace(r.URL.Query().Get("id"))
		if id == "" {
			body, err := io.ReadAll(io.LimitReader(r.Body, maxApprovalBody))
			if err == nil && len(body) > 0 {
				var input struct {
					ID string `json:"id"`
				}
				if json.Unmarshal(body, &input) == nil {
					id = strings.TrimSpace(input.ID)
				}
			}
		}
		if err := s.policies.Delete(id); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]any{"error": err.Error()})
			return
		}
		s.log.InfoKV("审批策略已删除", "id", id)
		writeJSON(w, http.StatusOK, map[string]any{"ok": true})
	default:
		w.Header().Set("Allow", "GET, POST, DELETE")
		writeJSON(w, http.StatusMethodNotAllowed, map[string]any{"error": "只支持 GET / POST / DELETE"})
	}
}
