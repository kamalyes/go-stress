/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-06-29 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-06-29 00:00:00
 * @FilePath: \go-stress\pkg\executor\transaction_test.go
 * @Description: 业务事务：一轮依赖链走完算一笔，扣掉思考时间，任何一步失败整笔算失败
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package executor

import (
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kamalyes/go-stress/internal/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestTransactionsPerIteration(t *testing.T) {
	var pays atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/login":
			time.Sleep(10 * time.Millisecond)
		case "/order":
			time.Sleep(20 * time.Millisecond)
		case "/pay":
			// 每隔一笔失败一次：这些事务前两步都成功，用户却没办完事
			if pays.Add(1)%2 == 0 {
				http.Error(w, "busy", http.StatusInternalServerError)
				return
			}
		}
		w.WriteHeader(http.StatusOK)
	}))
	t.Cleanup(srv.Close)

	think := &config.ThinkTimeConfig{Delay: 60 * time.Millisecond}
	report := runWithAPIs(t, []config.APIConfig{
		{Name: "login", URL: srv.URL + "/login", Method: http.MethodGet, ThinkTime: think},
		{Name: "order", URL: srv.URL + "/order", Method: http.MethodGet, DependsOn: []string{"login"}},
		{Name: "pay", URL: srv.URL + "/pay", Method: http.MethodGet, DependsOn: []string{"order"}},
	}, 4).result.Report

	txn := report.Transactions
	require.NotNil(t, txn)
	assert.Equal(t, 3, txn.Steps)
	assert.EqualValues(t, 4, txn.Total)
	assert.EqualValues(t, 2, txn.Success)
	assert.EqualValues(t, 2, txn.Failed)
	assert.InDelta(t, 50, txn.SuccessRate, 0.01)
	// 30ms 的请求耗时加少量开销，不含 60ms 思考时间
	assert.GreaterOrEqual(t, txn.AvgMs, 30.0)
	assert.Less(t, txn.AvgMs, 60.0, "事务耗时不应包含思考时间")
	assert.Greater(t, txn.TPS, 0.0)
}

// TestNoTransactionsForSingleAPI 单步场景的事务就是接口本身，不重复输出
func TestNoTransactionsForSingleAPI(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	t.Cleanup(srv.Close)
	report := runWithAPIs(t, []config.APIConfig{{Name: "one", URL: srv.URL, Method: http.MethodGet}}, 3).result.Report
	assert.Nil(t, report.Transactions)
}
