/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-12-25 05:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-12-25 05:00:00
 * @FilePath: \go-stress\internal\assistant\gates_test.go
 * @Description: 内置压测门禁测试：发压拦截、内置规则清单与审批入口生效
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package assistant

import (
	"context"
	"testing"

	"github.com/kamalyes/go-stress/internal/mcp"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestEvaluateRunGate(t *testing.T) {
	// 用户明确说先别跑：拦下发压工具
	blocked := evaluateRunGate("先帮我写好配置就行，先别跑", "stress_run")
	require.NotNil(t, blocked)
	assert.Equal(t, "explicit_run_intent", blocked.Gate)
	assert.Contains(t, blocked.Message, "门禁拦截")

	// 只写配置：import_run 也被拦
	assert.NotNil(t, evaluateRunGate("只写配置，不要发压", "stress_import_run"))

	// 正常要求压测：放行
	assert.Nil(t, evaluateRunGate("帮我压一下订单接口，并发 50", "stress_run"))

	// 要求只本机试跑：拦集群工具，但本机试跑不受影响
	clusterBlocked := evaluateRunGate("先只本机试跑，不要集群", "cluster_run")
	require.NotNil(t, clusterBlocked)
	assert.Contains(t, clusterBlocked.Message, "不要提交集群发压任务")
	assert.Nil(t, evaluateRunGate("先只本机试跑，不要集群", "stress_run"))

	// 没让发压时，只读工具不受影响
	assert.Nil(t, evaluateRunGate("先别跑", "stress_validate_config"))
}

func TestBuiltinGatesContainCoreRules(t *testing.T) {
	ids := map[string]bool{}
	for _, gate := range builtinGates() {
		ids[gate.ID] = true
		assert.True(t, gate.Builtin)
		assert.NotEmpty(t, gate.Rule)
	}
	for _, want := range []string{"validate_before_run", "smoke_before_scale", "real_metrics_only", "attribute_failure", "explicit_run_intent", "evidence_summary"} {
		assert.True(t, ids[want], "缺少内置门禁 %s", want)
	}
	assert.Contains(t, gateBlock(), "先校验再执行")
	assert.Contains(t, gateBlock(), "task_checkpoint")
}

// 审批入口生效：门禁先于策略与审批模式拦截发压
func TestApproveToolBlockedByGate(t *testing.T) {
	service := New(Settings{}, nil, nil)
	ctx := withUserRequest(context.Background(), "先别跑，只写配置")
	decision := service.approveTool(ctx, mcp.ApprovalRequest{
		Kind: mcp.ApprovalKindTool,
		Tool: "stress_run",
	})
	assert.False(t, decision.Allowed)
	assert.Contains(t, decision.Message, "门禁拦截")
}
