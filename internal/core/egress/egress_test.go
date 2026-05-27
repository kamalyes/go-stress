/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\core\egress\egress_test.go
 * @Description: 出口治理测试：配置校验、代理轮询与回执环、代理探测
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package egress

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/kamalyes/go-stress/internal/model"
	"github.com/kamalyes/go-stress/internal/repository"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestConfigValidate(t *testing.T) {
	assert.NoError(t, ValidateConfig((*model.EgressConfig)(nil)))
	assert.NoError(t, ValidateConfig(&model.EgressConfig{}))
	require.ErrorContains(t, ValidateConfig(&model.EgressConfig{Mode: "proxy"}), "代理地址")
	require.ErrorContains(t, ValidateConfig(&model.EgressConfig{Mode: "proxy", Proxies: []string{"ftp://x"}}), "不支持的代理协议")
	require.ErrorContains(t, ValidateConfig(&model.EgressConfig{Mode: "weird"}), "出口模式")
	require.ErrorContains(t, ValidateConfig(&model.EgressConfig{Strategy: "random2"}), "代理策略")
	require.ErrorContains(t, ValidateConfig(&model.EgressConfig{SSHJump: &model.EgressSSHJump{}}), "SSH 跳板")
	assert.NoError(t, ValidateConfig(&model.EgressConfig{Mode: "proxy", Proxies: []string{"http://127.0.0.1:8080", "socks5://127.0.0.1:1080"}, Strategy: "round_robin"}))
}

func TestProxyFuncRoundRobinAndReceipts(t *testing.T) {
	ResetReceipts()
	cfg := &model.EgressConfig{Mode: "proxy", Proxies: []string{"http://p1:8080", "http://p2:8080"}, Strategy: "round_robin"}
	proxyFn := ProxyFunc(cfg, "task-1")
	require.NotNil(t, proxyFn)

	req1, _ := http.NewRequest(http.MethodGet, "https://api.example.com/a", nil)
	req2, _ := http.NewRequest(http.MethodGet, "https://api.example.com/b", nil)
	u1, err := proxyFn(req1)
	require.NoError(t, err)
	u2, err := proxyFn(req2)
	require.NoError(t, err)
	assert.Equal(t, "p1:8080", u1.Host)
	assert.Equal(t, "p2:8080", u2.Host)

	receipts := Receipts(10)
	require.Len(t, receipts, 2)
	assert.Equal(t, "task-1", receipts[0].TaskID)
	assert.Equal(t, ModeProxy, receipts[0].Mode)
	assert.Contains(t, receipts[0].Target, "api.example.com")

	// 未配置代理返回 nil，走直连
	assert.Nil(t, ProxyFunc(&model.EgressConfig{Mode: "direct"}, "t"))
	assert.Nil(t, ProxyFunc((*model.EgressConfig)(nil), "t"))
}

func TestReceiptRingCapsAtLimit(t *testing.T) {
	ResetReceipts()
	for i := 0; i < repository.EgressReceiptCapacity+20; i++ {
		Record(model.EgressReceipt{Target: "https://api.example.com", Mode: ModeDirect})
	}
	all := Receipts(0)
	assert.Len(t, all, repository.EgressReceiptCapacity)
	limited := Receipts(5)
	assert.Len(t, limited, 5)
	assert.NotEmpty(t, limited[0].ID)
}

func TestTestProxy(t *testing.T) {
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	}))
	defer target.Close()

	require.NoError(t, TestProxy(context.Background(), target.URL, target.URL, 2*time.Second))
	require.Error(t, TestProxy(context.Background(), "not-a-url", target.URL, time.Second))
	require.Error(t, TestProxy(context.Background(), "http://127.0.0.1:1", target.URL, 300*time.Millisecond))
}
