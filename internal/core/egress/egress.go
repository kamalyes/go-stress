/*
 * @Author: kamalyes 501893067@qq.com
 * @Date: 2026-05-27 00:00:00
 * @LastEditors: kamalyes 501893067@qq.com
 * @LastEditTime: 2026-05-27 00:00:00
 * @FilePath: \go-stress\internal\core\egress\egress.go
 * @Description: 出口治理领域逻辑：代理池轮询/随机选择、策略校验、代理探测与回执记录
 *
 * Copyright (c) 2026 by kamalyes, All Rights Reserved.
 */
package egress

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"
	"time"

	"github.com/kamalyes/go-stress/internal/model"
	"github.com/kamalyes/go-stress/internal/repository"
)

// 出口模式与代理策略
const (
	ModeDirect = "direct"
	ModeProxy  = "proxy"

	StrategyRoundRobin = "round_robin"
	StrategyRandom     = "random"
)

// ValidateConfig 校验出口配置
//
// [EN] Validates an egress policy configuration.
func ValidateConfig(c *model.EgressConfig) error {
	if c == nil {
		return nil
	}
	mode := strings.ToLower(strings.TrimSpace(c.Mode))
	if mode == "" {
		mode = ModeDirect
	}
	if mode != ModeDirect && mode != ModeProxy {
		return fmt.Errorf("出口模式只支持 direct / proxy，收到 %q", c.Mode)
	}
	if mode == ModeProxy {
		if len(c.Proxies) == 0 {
			return fmt.Errorf("proxy 模式需要至少配置一个代理地址")
		}
		for _, proxy := range c.Proxies {
			parsed, err := url.Parse(strings.TrimSpace(proxy))
			if err != nil || parsed.Scheme == "" || parsed.Host == "" {
				return fmt.Errorf("代理地址非法: %q", proxy)
			}
			switch parsed.Scheme {
			case "http", "https", "socks5", "socks5h":
			default:
				return fmt.Errorf("不支持的代理协议 %q", parsed.Scheme)
			}
		}
	}
	strategy := strings.ToLower(strings.TrimSpace(c.Strategy))
	if strategy != "" && strategy != StrategyRoundRobin && strategy != StrategyRandom {
		return fmt.Errorf("代理策略只支持 round_robin / random，收到 %q", c.Strategy)
	}
	if c.SSHJump != nil {
		if strings.TrimSpace(c.SSHJump.Host) == "" || strings.TrimSpace(c.SSHJump.User) == "" {
			return fmt.Errorf("SSH 跳板需要 host 与 user")
		}
	}
	return nil
}

// ProxyFunc 返回按策略选代理的 Proxy 函数；未配置代理时返回 nil 走直连
//
// [EN] Returns an http.Transport Proxy function selecting from the pool; nil means direct.
func ProxyFunc(c *model.EgressConfig, taskID string) func(*http.Request) (*url.URL, error) {
	if c == nil || len(c.Proxies) == 0 {
		return nil
	}
	pool := make([]*url.URL, 0, len(c.Proxies))
	for _, raw := range c.Proxies {
		parsed, err := url.Parse(strings.TrimSpace(raw))
		if err == nil && parsed.Host != "" {
			pool = append(pool, parsed)
		}
	}
	if len(pool) == 0 {
		return nil
	}
	var counter uint64
	strategy := strings.ToLower(strings.TrimSpace(c.Strategy))
	return func(req *http.Request) (*url.URL, error) {
		index := int(atomic.AddUint64(&counter, 1)-1) % len(pool)
		if strategy == StrategyRandom {
			index = int(time.Now().UnixNano()) % len(pool)
		}
		chosen := pool[index]
		Record(model.EgressReceipt{
			TaskID:  taskID,
			Target:  req.URL.String(),
			Mode:    ModeProxy,
			Proxy:   chosen.String(),
			At:      time.Now(),
			Success: true,
		})
		return chosen, nil
	}
}

// Record 记录一条出口回执到默认仓储
//
// [EN] Records an egress receipt into the default store.
func Record(receipt model.EgressReceipt) {
	repository.DefaultEgressReceiptStore().Record(receipt)
}

// Receipts 返回最近 limit 条回执，按时间倒序；limit<=0 返回全部
//
// [EN] Lists recent receipts from the default store in reverse chronological order.
func Receipts(limit int) []model.EgressReceipt {
	return repository.DefaultEgressReceiptStore().List(limit)
}

// ResetReceipts 清空默认回执仓储（测试用）
//
// [EN] Clears the default receipt store for tests.
func ResetReceipts() {
	repository.DefaultEgressReceiptStore().Reset()
}

// TestProxy 校验代理是否可用：通过代理访问一个最小目标（通常是本地或指定探测地址）
//
// [EN] Probes whether the given proxy is reachable by issuing a HEAD request.
func TestProxy(ctx context.Context, proxyURL, probeURL string, timeout time.Duration) error {
	parsed, err := url.Parse(strings.TrimSpace(proxyURL))
	if err != nil || parsed.Host == "" {
		return errors.New("代理地址非法")
	}
	if strings.TrimSpace(probeURL) == "" {
		probeURL = "http://www.gstatic.com/generate_204"
	}
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	transport := &http.Transport{Proxy: http.ProxyURL(parsed)}
	client := &http.Client{Transport: transport, Timeout: timeout}
	req, err := http.NewRequestWithContext(ctx, http.MethodHead, probeURL, nil)
	if err != nil {
		return err
	}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("代理探测失败: %w", err)
	}
	defer resp.Body.Close()
	return nil
}
