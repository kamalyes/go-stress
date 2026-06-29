/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-26 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-26 00:00:00
 * @FilePath: \go-stress\internal\assistant\approval_policy_test.go
 * @Description: 规则化审批策略单测：校验、匹配、优先级、落盘与模式联动
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/kamalyes/go-stress/internal/mcp"
	"github.com/kamalyes/go-stress/internal/model"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestApprovalPolicyValidate 覆盖动作、匹配条件与正则校验
func TestApprovalPolicyValidate(t *testing.T) {
	cases := []struct {
		name    string
		policy  ApprovalPolicy
		wantErr bool
	}{
		{"允许策略", ApprovalPolicy{Action: "allow", Tools: []string{"shell_run"}}, false},
		{"拒绝策略带域名", ApprovalPolicy{Action: "deny", HostPatterns: []string{"*.internal.example"}}, false},
		{"动作非法", ApprovalPolicy{Action: "block", Tools: []string{"shell_run"}}, true},
		{"缺少匹配条件", ApprovalPolicy{Action: "allow"}, true},
		{"风险级别非法", ApprovalPolicy{Action: "ask", RiskLevels: []string{"extreme"}}, true},
		{"正则非法", ApprovalPolicy{Action: "deny", CommandPatterns: []string{"("}}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := validateApprovalPolicy(&tc.policy)
			if tc.wantErr {
				assert.Error(t, err)
				return
			}
			assert.NoError(t, err)
		})
	}
}

// TestPolicyStoreEvaluateMatching 覆盖工具前缀、命令正则、路径前缀、域名通配与风险级别
func TestPolicyStoreEvaluateMatching(t *testing.T) {
	store := newPolicyStore("")
	_, err := store.Upsert(ApprovalPolicy{
		Name: "危险命令拒绝", Enabled: true, Priority: 10, Action: PolicyActionDeny,
		Tools: []string{"shell_*"}, CommandPatterns: []string{`rm\s+-rf`},
	})
	require.NoError(t, err)
	_, err = store.Upsert(ApprovalPolicy{
		Name: "内网域名放行", Enabled: true, Priority: 5, Action: PolicyActionAllow,
		HostPatterns: []string{"*.internal.example", "localhost"},
	})
	require.NoError(t, err)
	_, err = store.Upsert(ApprovalPolicy{
		Name: "高风险确认", Enabled: true, Priority: 1, Action: PolicyActionAsk,
		RiskLevels: []string{RiskHigh},
	})
	require.NoError(t, err)
	_, err = store.Upsert(ApprovalPolicy{
		Name: "停用策略", Enabled: false, Priority: 99, Action: PolicyActionAllow,
		Tools: []string{"shell_run"},
	})
	require.NoError(t, err)

	action, matched := store.Evaluate(mcp.ApprovalRequest{Tool: "shell_run", Command: "rm -rf /tmp/x"})
	assert.Equal(t, PolicyActionDeny, action)
	assert.Equal(t, "危险命令拒绝", matched.Name)

	action, matched = store.Evaluate(mcp.ApprovalRequest{Tool: "shell_run", Command: "ls -la"})
	assert.Equal(t, PolicyActionAsk, action)
	assert.Equal(t, "高风险确认", matched.Name)

	action, matched = store.Evaluate(mcp.ApprovalRequest{Kind: mcp.ApprovalKindBrowserHost, Host: "api.internal.example:8080"})
	assert.Equal(t, PolicyActionAllow, action)
	assert.Equal(t, "内网域名放行", matched.Name)

	action, matched = store.Evaluate(mcp.ApprovalRequest{Kind: mcp.ApprovalKindBrowserHost, Host: "evil.example.com"})
	assert.Equal(t, PolicyActionAsk, action)
	assert.Nil(t, matched)
}

// TestPolicyStorePersistAndDelete 策略落盘后可重新载入，删除后消失
func TestPolicyStorePersistAndDelete(t *testing.T) {
	path := filepath.Join(t.TempDir(), "policies.json")
	store := newPolicyStore(path)
	saved, err := store.Upsert(ApprovalPolicy{
		Name: "放行本地", Enabled: true, Action: PolicyActionAllow, HostPatterns: []string{"localhost"},
	})
	require.NoError(t, err)
	require.NotEmpty(t, saved.ID)

	reloaded := newPolicyStore(path)
	list := reloaded.List()
	require.Len(t, list, 1)
	assert.Equal(t, "放行本地", list[0].Name)

	_, err = reloaded.Upsert(ApprovalPolicy{
		ID: saved.ID, Name: "更新后", Enabled: true, Action: PolicyActionDeny, HostPatterns: []string{"localhost"},
	})
	require.NoError(t, err)
	again := newPolicyStore(path)
	require.Len(t, again.List(), 1)
	assert.Equal(t, "更新后", again.List()[0].Name)
	assert.Equal(t, saved.CreatedAt.Unix(), again.List()[0].CreatedAt.Unix())

	require.NoError(t, reloaded.Delete(saved.ID))
	assert.Empty(t, newPolicyStore(path).List())
	assert.Error(t, reloaded.Delete("missing"))
	assert.Error(t, reloaded.Delete(""))
}

// TestApproveToolPolicyOverridesMode 策略优先于审批模式：拒绝覆盖自动放行，放行覆盖手动确认
func TestApproveToolPolicyOverridesMode(t *testing.T) {
	svc := New(Settings{ApprovalMode: ApprovalModeAuto}, nil, nil)
	_, err := svc.policies.Upsert(ApprovalPolicy{
		Name: "拒绝删除", Enabled: true, Action: PolicyActionDeny, Tools: []string{"shell_run"},
	})
	require.NoError(t, err)
	decision := svc.approveTool(context.Background(), mcp.ApprovalRequest{Tool: "shell_run", Command: "rm -rf /"})
	assert.False(t, decision.Allowed)
	assert.Contains(t, decision.Message, "策略拒绝")

	svcManual := New(Settings{ApprovalMode: ApprovalModeManual}, nil, nil)
	_, err = svcManual.policies.Upsert(ApprovalPolicy{
		Name: "放行只读", Enabled: true, Action: PolicyActionAllow, Tools: []string{"shell_run"},
	})
	require.NoError(t, err)
	decision = svcManual.approveTool(context.Background(), mcp.ApprovalRequest{Tool: "shell_run", Command: "ls"})
	assert.True(t, decision.Allowed)
	assert.Contains(t, decision.Message, "策略放行")
}

// TestAuditApprovalHook 审批结论写入审计钩子
func TestAuditApprovalHook(t *testing.T) {
	svc := New(Settings{ApprovalMode: ApprovalModeManual}, nil, nil)
	var entries []model.AuditEntry
	svc.SetApprovalAudit(func(entry model.AuditEntry) {
		entries = append(entries, entry)
	})
	_, err := svc.policies.Upsert(ApprovalPolicy{
		Name: "放行", Enabled: true, Action: PolicyActionAllow, HostPatterns: []string{"localhost"},
	})
	require.NoError(t, err)
	svc.approveTool(context.Background(), mcp.ApprovalRequest{Kind: mcp.ApprovalKindBrowserHost, Host: "localhost"})
	require.Len(t, entries, 1)
	assert.True(t, entries[0].Allowed)
	assert.Equal(t, "tool_approval", entries[0].Action)
	assert.Contains(t, entries[0].Reason, "策略放行")
}

// TestClassifyApprovalRisk 风险分级：告警最高、浏览器域名中等、只读工具最低
func TestClassifyApprovalRisk(t *testing.T) {
	assert.Equal(t, RiskHigh, classifyApprovalRisk(mcp.ApprovalRequest{Tool: "shell_run", Warnings: []string{"rm -rf"}}))
	assert.Equal(t, RiskHigh, classifyApprovalRisk(mcp.ApprovalRequest{Tool: "workspace_write"}))
	assert.Equal(t, RiskMedium, classifyApprovalRisk(mcp.ApprovalRequest{Tool: "ops_restart"}))
	assert.Equal(t, RiskMedium, classifyApprovalRisk(mcp.ApprovalRequest{Kind: mcp.ApprovalKindBrowserHost}))
	assert.Equal(t, RiskLow, classifyApprovalRisk(mcp.ApprovalRequest{Tool: "stress_report"}))
}
