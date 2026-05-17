/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-02-10 17:07:55
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-02-10 17:19:30
 * @FilePath: \go-stress\executor\csvsource_test.go
 * @Description: CSV 数据源测试
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package executor

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kamalyes/go-logger"
	"github.com/kamalyes/go-stress/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// writeCSV 落一个临时 CSV 文件并返回路径
func writeCSV(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "data.csv")
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	return path
}

func loadSource(t *testing.T, cfg *config.CSVDataConfig) *CSVSource {
	t.Helper()
	data, err := config.LoadCSVData(cfg)
	require.NoError(t, err)
	return NewCSVSource(data)
}

func TestCSVLoadHeaderAndRows(t *testing.T) {
	path := writeCSV(t, "username,password\nalice,p1\nbob,p2\ncarol,p3\n")

	t.Run("首行作为表头", func(t *testing.T) {
		src := loadSource(t, &config.CSVDataConfig{Path: path})
		assert.Equal(t, []string{"username", "password"}, src.Variables())
		assert.Equal(t, 3, src.RowCount())
	})

	t.Run("显式变量名且跳过表头", func(t *testing.T) {
		src := loadSource(t, &config.CSVDataConfig{
			Path:            path,
			Variables:       []string{"u", "p"},
			IgnoreFirstLine: true,
		})
		assert.Equal(t, []string{"u", "p"}, src.Variables())
		assert.Equal(t, 3, src.RowCount())

		vars := map[string]string{}
		require.True(t, newCSVCursor(src).injectInto(vars))
		assert.Equal(t, map[string]string{"u": "alice", "p": "p1"}, vars)
	})

	t.Run("表头两侧空白被去掉", func(t *testing.T) {
		p := writeCSV(t, "  user ,  pass \nalice,p1\n")
		src := loadSource(t, &config.CSVDataConfig{Path: p})
		assert.Equal(t, []string{"user", "pass"}, src.Variables())
	})

	t.Run("尾列缺失的行被补成空串", func(t *testing.T) {
		p := writeCSV(t, "a,b,c\n1,2,3\n4,5\n")
		src := loadSource(t, &config.CSVDataConfig{Path: p})
		require.Equal(t, 2, src.RowCount())

		c := newCSVCursor(src)
		vars := map[string]string{}
		require.True(t, c.injectInto(vars))
		require.True(t, c.injectInto(vars))
		assert.Equal(t, "", vars["c"], "缺失列应为空串而非越界 panic")
	})
}

func TestCSVLoadErrors(t *testing.T) {
	t.Run("路径为空", func(t *testing.T) {
		_, err := config.LoadCSVData(&config.CSVDataConfig{})
		assert.Error(t, err)
	})
	t.Run("文件不存在", func(t *testing.T) {
		_, err := config.LoadCSVData(&config.CSVDataConfig{Path: "/nonexistent/x.csv"})
		assert.Error(t, err)
	})
	t.Run("只有表头没有数据行", func(t *testing.T) {
		_, err := config.LoadCSVData(&config.CSVDataConfig{Path: writeCSV(t, "a,b\n")})
		assert.ErrorContains(t, err, "没有数据行")
	})
	t.Run("sharing 取值非法", func(t *testing.T) {
		_, err := config.LoadCSVData(&config.CSVDataConfig{
			Path:    writeCSV(t, "a\n1\n"),
			Sharing: "bogus",
		})
		assert.ErrorContains(t, err, "sharing")
	})
}

func TestCSVRecycle(t *testing.T) {
	path := writeCSV(t, "id\n1\n2\n")

	t.Run("默认回绕", func(t *testing.T) {
		src := loadSource(t, &config.CSVDataConfig{Path: path})
		c := newCSVCursor(src)
		got := []string{}
		for i := 0; i < 5; i++ {
			vars := map[string]string{}
			require.True(t, c.injectInto(vars))
			got = append(got, vars["id"])
		}
		assert.Equal(t, []string{"1", "2", "1", "2", "1"}, got)
	})

	t.Run("显式关闭回绕则用尽后停止", func(t *testing.T) {
		no := false
		src := loadSource(t, &config.CSVDataConfig{Path: path, Recycle: &no})
		c := newCSVCursor(src)
		require.True(t, c.injectInto(map[string]string{}))
		require.True(t, c.injectInto(map[string]string{}))
		assert.False(t, c.injectInto(map[string]string{}), "第三次应报告数据用尽")
	})
}

func TestCSVSharingModes(t *testing.T) {
	// 10 行数据，2 个并发各取 5 次
	content := "id\n"
	for i := 1; i <= 10; i++ {
		content += fmt.Sprintf("%d\n", i)
	}
	path := writeCSV(t, content)

	t.Run("all 模式全局不重复", func(t *testing.T) {
		no := false
		src := loadSource(t, &config.CSVDataConfig{
			Path: path, Sharing: config.CSVSharingAll, Recycle: &no,
		})

		var mu sync.Mutex
		seen := map[string]int{}
		var wg sync.WaitGroup
		for w := 0; w < 2; w++ {
			wg.Add(1)
			go func() {
				defer wg.Done()
				c := newCSVCursor(src)
				for i := 0; i < 5; i++ {
					vars := map[string]string{}
					if !c.injectInto(vars) {
						return
					}
					mu.Lock()
					seen[vars["id"]]++
					mu.Unlock()
				}
			}()
		}
		wg.Wait()

		assert.Len(t, seen, 10, "共享游标下 10 行应被 2 个并发各取 5 次、互不重复")
		for id, n := range seen {
			assert.Equal(t, 1, n, "id=%s 被取了 %d 次", id, n)
		}
	})

	t.Run("worker 模式各自从头开始", func(t *testing.T) {
		src := loadSource(t, &config.CSVDataConfig{Path: path, Sharing: config.CSVSharingWorker})

		first, second := newCSVCursor(src), newCSVCursor(src)
		for i := 1; i <= 3; i++ {
			a, b := map[string]string{}, map[string]string{}
			require.True(t, first.injectInto(a))
			require.True(t, second.injectInto(b))
			assert.Equal(t, fmt.Sprint(i), a["id"])
			assert.Equal(t, a["id"], b["id"], "独立游标下两者应取到同一行")
		}
	})
}

// TestCSVCursorNilSafe 未配置数据源时不应干扰执行
func TestCSVCursorNilSafe(t *testing.T) {
	assert.Nil(t, NewCSVSource(nil))
	assert.Nil(t, newCSVCursor(nil))

	var c *csvCursor
	vars := map[string]string{}
	assert.True(t, c.injectInto(vars), "未配置数据源应返回 true 以继续执行")
	assert.Empty(t, vars)
}

// clearShardEnv 把分片环境变量清成「未设置」，避免用例之间互相影响
func clearShardEnv(t *testing.T) {
	t.Helper()
	t.Setenv(config.EnvCSVShardIndex, "")
	t.Setenv(config.EnvCSVShardCount, "")
}

// collectRows 取完本片全部数据（不回绕），返回取到的值
func collectRows(t *testing.T, src *CSVSource) []string {
	t.Helper()
	c := newCSVCursor(src)
	out := make([]string, 0, src.ShardRows())
	for {
		vars := map[string]string{}
		if !c.injectInto(vars) {
			return out
		}
		out = append(out, vars["id"])
	}
}

func TestCSVShardsDisjoint(t *testing.T) {
	clearShardEnv(t)
	content := "id\n"
	for i := 1; i <= 10; i++ {
		content += fmt.Sprintf("%d\n", i)
	}
	path := writeCSV(t, content)
	no := false

	seen := map[string]int{}
	counts := make([]int, 0, 3)
	for index := 0; index < 3; index++ {
		src := loadSource(t, &config.CSVDataConfig{
			Path: path, Recycle: &no, ShardIndex: index, ShardCount: 3,
		})
		rows := collectRows(t, src)
		counts = append(counts, len(rows))
		for _, id := range rows {
			seen[id]++
		}
	}

	// 10 行分 3 片：前 1 片 4 行，其余各 3 行
	assert.Equal(t, []int{4, 3, 3}, counts)
	assert.Len(t, seen, 10, "三片合起来应覆盖全部 10 行")
	for id, n := range seen {
		assert.Equal(t, 1, n, "id=%s 跨片重复了 %d 次", id, n)
	}
}

func TestCSVShardRecycleWithinShard(t *testing.T) {
	clearShardEnv(t)
	path := writeCSV(t, "id\n1\n2\n3\n4\n5\n6\n7\n")

	src := loadSource(t, &config.CSVDataConfig{Path: path, ShardIndex: 1, ShardCount: 3})
	require.Equal(t, 3, src.ShardCount())
	require.Equal(t, 1, src.ShardIndex())
	require.Equal(t, 2, src.ShardRows(), "7 行中第 2 片只有 3、6 两行")

	c := newCSVCursor(src)
	got := []string{}
	for i := 0; i < 4; i++ {
		vars := map[string]string{}
		require.True(t, c.injectInto(vars))
		got = append(got, vars["id"])
	}
	assert.Equal(t, []string{"2", "5", "2", "5"}, got, "回绕只在本片内循环")
}

func TestCSVShardEnvOverride(t *testing.T) {
	content := "id\n"
	for i := 1; i <= 4; i++ {
		content += fmt.Sprintf("%d\n", i)
	}
	path := writeCSV(t, content)

	// 配置里不写分片，靠环境变量指定：同一份 YAML 分发给不同 Slave
	t.Setenv(config.EnvCSVShardCount, "2")
	t.Setenv(config.EnvCSVShardIndex, "1")

	src := loadSource(t, &config.CSVDataConfig{Path: path})
	assert.Equal(t, 2, src.ShardCount())
	assert.Equal(t, 1, src.ShardIndex())

	vars := map[string]string{}
	require.True(t, newCSVCursor(src).injectInto(vars))
	assert.Equal(t, "2", vars["id"], "第 1 片应从第二行起，每隔两行取一行")
}

func TestCSVShardErrors(t *testing.T) {
	clearShardEnv(t)
	path := writeCSV(t, "id\n1\n2\n")

	t.Run("序号不小于分片数", func(t *testing.T) {
		_, err := config.LoadCSVData(&config.CSVDataConfig{Path: path, ShardIndex: 2, ShardCount: 2})
		assert.ErrorContains(t, err, "分片序号")
	})

	t.Run("分片数多于数据行", func(t *testing.T) {
		_, err := config.LoadCSVData(&config.CSVDataConfig{Path: path, ShardCount: 3})
		assert.ErrorContains(t, err, "不足 3 片")
	})

	t.Run("环境变量不是整数", func(t *testing.T) {
		t.Setenv(config.EnvCSVShardIndex, "x")
		_, err := config.LoadCSVData(&config.CSVDataConfig{Path: path})
		assert.ErrorContains(t, err, config.EnvCSVShardIndex)
	})
}

// rowTestServer 入口 API 对 k=bad 的行返回 401，其余返回令牌
func rowTestServer(t *testing.T) (*httptest.Server, *atomic.Int64, *atomic.Int64) {
	t.Helper()
	var entries, probes atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/entry":
			entries.Add(1)
			key := r.URL.Query().Get("k")
			if key == "bad" {
				w.WriteHeader(http.StatusUnauthorized)
				fmt.Fprint(w, `{"error":"invalid"}`)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"token":"token-of-%s"}`, key)
		case "/next":
			probes.Add(1)
			fmt.Fprint(w, `{"ok":true}`)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)
	return srv, &entries, &probes
}

// writeRowCSV 写一份参数行文件，首行表头即变量名
func writeRowCSV(t *testing.T, rows ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "rows.csv")
	content := "k\n"
	for _, row := range rows {
		content += row + "\n"
	}
	require.NoError(t, os.WriteFile(path, []byte(content), 0o600))
	return path
}

// rowBindingConfig 入口取令牌 → 携带令牌取数据，每行一组参数
func rowBindingConfig(srvURL, csvPath string, bind bool, rotate int) func() *config.Config {
	return func() *config.Config {
		cfg := config.DefaultConfig()
		cfg.Host = srvURL
		cfg.Concurrency = 1
		cfg.Requests = 2
		cfg.Timeout = 5 * time.Second
		cfg.Advanced.DisableRealtime = true
		cfg.CSVData = &config.CSVDataConfig{
			Path:       csvPath,
			Sharing:    config.CSVSharingWorker,
			BindRow:    bind,
			RotateRows: rotate,
		}
		cfg.APIs = []config.APIConfig{
			{
				Name:   "entry",
				URL:    srvURL + "/entry?k={{.k}}",
				Method: http.MethodPost,
				Extractors: []config.ExtractorConfig{
					{Name: "token", Type: "jsonpath", JSONPath: "$.token"},
				},
				Verify: []config.VerifyConfig{{Type: config.VerifyTypeStatusCode, Expect: 200}},
			},
			{
				Name:      "next",
				URL:       srvURL + "/next",
				Method:    http.MethodGet,
				DependsOn: []string{"entry"},
				Headers:   map[string]string{"Authorization": "Bearer {{.entry.token}}"},
				Verify:    []config.VerifyConfig{{Type: config.VerifyTypeStatusCode, Expect: 200}},
			},
		}
		return cfg
	}
}

// TestCSVRowRotatesAndBinds 首行不可用时换下一行，跑通后绑定下来
func TestCSVRowRotatesAndBinds(t *testing.T) {
	srv, entries, probes := rowTestServer(t)
	csvPath := writeRowCSV(t, "bad", "good")

	result := RunTask(RunOptions{
		Logger:      logger.NewEmptyLogger(),
		StorageMode: StorageModeMemory,
		NoReport:    true,
		NoPrint:     true,
		NoWait:      true,
		ConfigFunc:  rowBindingConfig(srv.URL, csvPath, true, 1),
	})
	require.NoError(t, result.Error)
	require.NotNil(t, result.Report)

	// 第一轮 bad 失败后换 good，第二轮沿用绑定的 good
	assert.EqualValues(t, 3, entries.Load(), "bad 一次 + good 两次（第二轮复用绑定行）")
	assert.EqualValues(t, 2, probes.Load(), "只有跑通的两轮才走到下游 API")
	assert.EqualValues(t, 1, result.Report.FailedRequests, "失败那一行如实计入失败")
}

// TestCSVRowWithoutRotationKeepsFailing 未配置换行时不该偷偷改用别的行
func TestCSVRowWithoutRotationKeepsFailing(t *testing.T) {
	srv, entries, probes := rowTestServer(t)
	csvPath := writeRowCSV(t, "bad", "good")

	result := RunTask(RunOptions{
		Logger:      logger.NewEmptyLogger(),
		StorageMode: StorageModeMemory,
		NoReport:    true,
		NoPrint:     true,
		NoWait:      true,
		ConfigFunc:  rowBindingConfig(srv.URL, csvPath, true, 0),
	})
	require.NoError(t, result.Error)
	require.NotNil(t, result.Report)

	assert.EqualValues(t, 2, entries.Load(), "两轮各取一行，第二轮取到的是 good")
	assert.EqualValues(t, 1, probes.Load(), "只有第二轮跑通")
	assert.EqualValues(t, 1, result.Report.FailedRequests)
}

// TestCSVRowBoundAcrossIterations 绑定后不再消耗新行
func TestCSVRowBoundAcrossIterations(t *testing.T) {
	srv, entries, probes := rowTestServer(t)
	csvPath := writeRowCSV(t, "r1", "r2", "r3")

	result := RunTask(RunOptions{
		Logger:      logger.NewEmptyLogger(),
		StorageMode: StorageModeMemory,
		NoReport:    true,
		NoPrint:     true,
		NoWait:      true,
		ConfigFunc: func() *config.Config {
			c := rowBindingConfig(srv.URL, csvPath, true, 1)()
			c.Requests = 3
			return c
		},
	})
	require.NoError(t, result.Error)
	require.NotNil(t, result.Report)

	assert.EqualValues(t, 3, entries.Load(), "三轮都复用同一个绑定行")
	assert.EqualValues(t, 3, probes.Load())
	assert.Zero(t, result.Report.FailedRequests)
}

// TestCSVRowExhaustedStopsWorker 不回绕时数据取完即停
func TestCSVRowExhaustedStopsWorker(t *testing.T) {
	srv, entries, _ := rowTestServer(t)
	csvPath := writeRowCSV(t, "only")

	result := RunTask(RunOptions{
		Logger:      logger.NewEmptyLogger(),
		StorageMode: StorageModeMemory,
		NoReport:    true,
		NoPrint:     true,
		NoWait:      true,
		ConfigFunc: func() *config.Config {
			// 不绑定：每轮都取新行，才会遇到数据用尽
			c := rowBindingConfig(srv.URL, csvPath, false, 1)()
			c.Requests = 5
			recycle := false
			c.CSVData.Recycle = &recycle
			return c
		},
	})
	require.NoError(t, result.Error)
	assert.EqualValues(t, 1, entries.Load(), "只有一行且不回绕，跑完一轮即结束")
}
