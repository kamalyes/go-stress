package statistics

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// abortReport 构造一份失败率 5%、p95=800ms 的累计报告
func abortReport(total uint64) *Report {
	return &Report{
		TotalRequests:   total,
		SuccessRequests: total * 95 / 100,
		FailedRequests:  total * 5 / 100,
		P95Latency:      800,
	}
}

func TestCheckAbortTriggersAfterWarmup(t *testing.T) {
	specs := map[string][]string{"http_req_failed": {"rate<0.01"}}
	info := CheckAbort(specs, abortReport(1000), 12*time.Second, AbortPolicy{})
	require.NotNil(t, info, "失败率 5% 超过 1% 且已过预热期，应熔断")
	assert.Len(t, info.Failed, 1)
	assert.Equal(t, uint64(1000), info.Requests)
	assert.Contains(t, info.Reason, "http_req_failed rate<0.01")
	assert.InDelta(t, 12, info.Elapsed, 0.001)
}

func TestCheckAbortRespectsWarmupAndSamples(t *testing.T) {
	specs := map[string][]string{"http_req_failed": {"rate<0.01"}}
	assert.Nil(t, CheckAbort(specs, abortReport(1000), 5*time.Second, AbortPolicy{}), "预热期内不判定")
	assert.Nil(t, CheckAbort(specs, abortReport(50), time.Minute, AbortPolicy{}), "样本不足不判定")
	assert.NotNil(t, CheckAbort(specs, abortReport(50), time.Second,
		AbortPolicy{Delay: -1, MinRequests: 10}), "显式关闭预热、降低样本门槛后应判定")
}

func TestCheckAbortPassingAndMalformed(t *testing.T) {
	r := abortReport(1000)
	assert.Nil(t, CheckAbort(map[string][]string{"http_req_failed": {"rate<0.1"}}, r, time.Minute, AbortPolicy{}),
		"全部通过时不熔断")
	assert.Nil(t, CheckAbort(map[string][]string{"http_req_failed": {"rate<<0.1"}, "no_such_metric": {"avg<1"}},
		r, time.Minute, AbortPolicy{}), "表达式写错或指标不认识时不熔断，留给最终判定报红")
	assert.Nil(t, CheckAbort(nil, r, time.Minute, AbortPolicy{}), "未配置达标线不熔断")
}

// TestErrAbortedIsCanceled 熔断 cause 必须被识别为取消：在途请求才会和用户中断一样不计入统计
func TestErrAbortedIsCanceled(t *testing.T) {
	ctx, cancel := context.WithCancelCause(context.Background())
	cancel(ErrAborted)
	assert.ErrorIs(t, context.Cause(ctx), context.Canceled)
	assert.ErrorIs(t, fmt.Errorf("Get \"http://x\": %w", context.Cause(ctx)), context.Canceled)
}
