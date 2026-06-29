package executor

import (
	"net/http"
	"testing"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestScenariosRunIndependently 两个场景各自限速、各自起止，请求数按各自的速率与时长对得上
func TestScenariosRunIndependently(t *testing.T) {
	srv, hits := scenarioTestServer(t)
	cfg := config.DefaultConfig()
	cfg.Timeout = 5 * time.Second
	cfg.Advanced.DisableRealtime = true
	cfg.APIs = []config.APIConfig{
		{Name: "browse", URL: srv.URL + "/browse", Method: http.MethodGet},
		{Name: "order", URL: srv.URL + "/order", Method: http.MethodGet},
	}
	cfg.Scenarios = []config.ScenarioConfig{
		{Name: "浏览", APIs: []string{"browse"}, Concurrency: 4, TargetQPS: 100, Duration: 2 * time.Second},
		{Name: "下单", APIs: []string{"order"}, Concurrency: 2, TargetQPS: 20, StartTime: time.Second, Duration: time.Second},
	}

	start := time.Now()
	result := RunTask(RunOptions{
		Logger:      logger.NewEmptyLogger(),
		StorageMode: StorageModeMemory,
		NoReport:    true,
		NoPrint:     true,
		NoWait:      true,
		ConfigFunc:  func() *config.Config { return cfg },
	})
	require.NoError(t, result.Error)
	elapsed := time.Since(start)

	assert.InDelta(t, 200, hits("/browse"), 20, "100 QPS × 2 秒")
	assert.InDelta(t, 20, hits("/order"), 4, "20 QPS × 1 秒，第 1 秒才开始")
	assert.Less(t, elapsed, 4*time.Second, "整轮按最晚结束的场景收尾")

	require.NotNil(t, result.Report)
	require.Len(t, result.Report.Scenarios, 2)
	browse, order := result.Report.Scenarios[0], result.Report.Scenarios[1]
	// 场景到点停止时在途的那一条：服务端收到了，客户端被取消不计入，与整轮按时长结束的口径一致
	assert.InDelta(t, hits("/browse"), browse.Requests, 4)
	assert.InDelta(t, hits("/order"), order.Requests, 2)
	assert.InDelta(t, 100, browse.QPS, 12)
	assert.InDelta(t, 20, order.QPS, 5)
	assert.Equal(t, 1.0, order.StartSec)
}
