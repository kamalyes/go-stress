/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-12-25 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-12-25 00:00:00
 * @FilePath: \go-stress\internal\server\service\testcase\case_run_regressions_test.go
 * @Description: 用例执行历史退化标记测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package testcase

import (
	"fmt"
	"testing"
	"time"

	proto "github.com/kamalyes/go-stress/apis"
	"github.com/stretchr/testify/assert"
	"google.golang.org/protobuf/types/known/timestamppb"
)

func caseRun(i int, spec string, state proto.TaskState, p95 float64) *proto.RunRecord {
	return &proto.RunRecord{
		TaskId: fmt.Sprintf("t%d", i), SpecHash: spec, State: state,
		StartedAt: timestamppb.New(time.Unix(int64(1000+i*60), 0)),
		Summary:   &proto.RunSummary{TotalRequests: 1000, Qps: 100, P95Ms: p95},
	}
}

// TestCaseRunRegressions 新的在前；只与同配置、跑完的运行比
func TestCaseRunRegressions(t *testing.T) {
	done := proto.TaskState_TASK_STATE_COMPLETED
	records := []*proto.RunRecord{
		caseRun(7, "a", done, 80),                                // 0：与 1..4 比，P95 退化
		caseRun(6, "b", done, 80),                                // 1：另一份配置，前面只有 1 次
		caseRun(5, "a", proto.TaskState_TASK_STATE_RUNNING, 999), // 2：没跑完，不参与
		caseRun(4, "a", done, 20),
		caseRun(3, "a", done, 20),
		caseRun(2, "b", done, 20),
		caseRun(1, "a", done, 20),
	}
	got := caseRunRegressions(records)
	assert.Equal(t, []string{"p95"}, got[0])
	assert.Nil(t, got[1])
	assert.Nil(t, got[2])
	for _, i := range []int{3, 4, 5, 6} {
		assert.Nil(t, got[i])
	}
}
